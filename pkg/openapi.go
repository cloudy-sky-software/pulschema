// Copyright 2022, Cloudy Sky Software.

package pkg

import (
	"fmt"
	"maps"
	"math"
	"net/http"
	"regexp"
	"slices"
	"strings"

	"github.com/getkin/kin-openapi/openapi3"

	"github.com/pkg/errors"

	dotnetgen "github.com/pulumi/pulumi-dotnet/pulumi-language-dotnet/v3/codegen"
	"github.com/pulumi/pulumi/pkg/v3/codegen"
	pschema "github.com/pulumi/pulumi/pkg/v3/codegen/schema"

	"github.com/pulumi/pulumi/sdk/v3/go/common/util/contract"

	"github.com/cloudy-sky-software/pulschema/internal/diagnostics"
	"github.com/cloudy-sky-software/pulschema/internal/reports"
	"github.com/cloudy-sky-software/pulschema/pkg/exclusions"
)

const (
	componentsSchemaRefPrefix = "#/components/schemas/"
	typesSchemaRefPrefix      = "#/types/"
	jsonMimeType              = "application/json"
	plainTextMimeType         = "text/plain"
	pathSeparator             = "/"

	propertyName   = "name"
	languageCSharp = "csharp"

	pulumiAnyType = "pulumi.json#/Any"

	extensionEnumVarNames = "x-enum-varnames"
)

var versionRegex = regexp.MustCompile("v[0-9]+[a-z0-9]*")

// defaultEmptySchemaDoNotMutate is used to identify GET endpoints
// with no response schema. Do not mutate.
var defaultEmptySchemaDoNotMutate = openapi3.NewSchema()

// ConversionReport is the diagnostic output of GatherResourcesFromAPI.
type ConversionReport = reports.ConversionReport

// OpenAPIContext represents an OpenAPI spec from which a Pulumi package
// spec can be extracted.
type OpenAPIContext struct {
	// ReportOutputDir receives conversion.json and conversion.html. An empty
	// value defaults to reports/ relative to the working directory.
	ReportOutputDir string
	// Report contains the latest conversion diagnostics and schema mappings.
	Report *ConversionReport
	// Doc is the parsed, validated OpenAPI spec.
	Doc openapi3.T
	// Pkg is the Pulumi schema spec.
	Pkg *pschema.PackageSpec

	// ExcludedPaths is a slice of API endpoint paths that should be skipped.
	// DEPRECATED: Use Exclusions for more flexible path exclusion with pattern
	// matching and HTTP method targeting. This field is maintained for backward
	// compatibility and will be converted to Exclusion objects internally.
	ExcludedPaths []string

	// Exclusions is a slice of exclusion rules supporting pattern matching
	// (exact, wildcard, regex) and HTTP method targeting.
	// Example:
	//   {Method: "GET", PathPattern: "/debug/*", PatternType: "wildcard"}
	//   {PathPattern: "/internal/**", PatternType: "wildcard"}
	//   {PathPattern: "^/api/v[0-9]+/test/.*", PatternType: "regex"}
	Exclusions []exclusions.Exclusion
	// UseParentResourceAsModule indicates whether an endpoint
	// operation's parent resource should be used as the module
	// for a resource rather than using the root path of the
	// endpoint.
	// For example, when extracting a resource for the endpoint
	// `/rootResource/v1/subResource`, with this set to `true`,
	// the `subResource` will be under the module `subResource`
	// instead of `rootResource` module. This is useful to avoid
	// conflicts arising from properties named similarly in different
	// resource that are actually different despite their names.
	//
	// Another example is `rootResource/v1/subResource/{id}/secondResource`.
	// The resource called `secondResource` will be in a module called
	// `subResource` instead of a module called `rootResource`.
	UseParentResourceAsModule bool

	// OperationIDsHaveTypeSpecNamespace indicates if the API operation IDs
	// are separated by the TypeSpec namespace they were defined in.
	OperationIDsHaveTypeSpecNamespace bool

	// TypeSpecNamespaceSeparator is the separator used in the operationId value.
	TypeSpecNamespaceSeparator string

	// AllowedPluralResources is a slice of resource names that should not
	// be converted to their singular version.
	AllowedPluralResources []string

	// AllowedResourcesWithoutReadEndpoint is a slice of resource type
	// tokens that won't fail the Read provider method due to a lack
	// of an endpoint that can be used to read the resource.
	AllowedResourcesWithoutReadEndpoint []string

	// ModuleNameOverrides is a map of overrides for module names used
	// in Pulumi type tokens.
	// https://www.pulumi.com/docs/iac/concepts/resources/names/#types
	ModuleNameOverrides map[string]string

	// ProcessMutationOnlyEndpointsAsInvokes causes resource type tokens
	// that are deemed to only have a mutation endpoint to be converted
	// to invokes (aka Pulumi functions) instead of resources.
	ProcessMutationOnlyResourcesAsInvokes *bool

	// SingularResourceNameConverter returns the singular name
	// for a given resource name.
	SingularResourceNameConverter *singularConverter

	// ˆˆ PUBLIC OPTIONS ˆˆ
	//
	// ˇˇ LOCALS ˇˇ

	diagnostics diagnostics.Engine

	// resourceCRUDMap is a map of the Pulumi resource type
	// token to its CRUD endpoints.
	resourceCRUDMap map[string]*CRUDOperationsMap
	// queryWrappers tracks generated per-operation containers only when reporting.
	queryWrappers map[string]bool
	origins       *reports.Origins
	// exclusionEvaluator evaluates which endpoints should
	// be excluded.
	exclusionEvaluator *exclusions.ExclusionEvaluator
	// autoNameMap is a map of the resource type token
	// and the property that can be auto-named.
	autoNameMap  map[string]string
	visitedTypes codegen.StringSet
	// sdkToAPINameMap is a map of Pulumi type tokens whose
	// property names have been overridden to be camelCase
	// instead of the name used by the provider API.
	// Providers must consult this map in order to map
	// SDK names to their proper API names before calling
	// the provider API.
	sdkToAPINameMap map[string]string
	// apiToSDKNameMap is the inverse of sdkToAPINameMap.
	apiToSDKNameMap map[string]string
	// pathParamNameMap holds the original path param name
	// to the SDK name used in the Pulumi schema. This can
	// be used by providers to look-up the value for a path
	// param in the inputs map.
	pathParamNameMap       map[string]string
	allowedPluralResources []string
	singularConverter      singularConverter
}

type duplicateEnumError struct {
	msg string
}

func (d *duplicateEnumError) Error() string {
	return d.msg
}

// GatherResourcesFromAPI gathers resources from API endpoints and writes
// JSON and HTML conversion reports to ReportOutputDir (default: reports/).
// The goal is to extract resources and map their corresponding CRUD
// operations.
//
//   - The "create" operation (denoted by a Post request) determines the schema
//     for the resource.
//   - The "read" operation (denoted by a Get request) determines the schema
//     for "invokes" or "resource get's".
//   - The "update" operation (denoted by a Patch request) determines the schema
//     for resource updates. The Patch request schema is used to determine
//     which properties can be patched when changes are detected in Diff() vs.
//     which ones will force a resource replacement.
func (o *OpenAPIContext) GatherResourcesFromAPI(csharpNamespaces map[string]string) (*ProviderMetadata, openapi3.T, error) {
	if o.Report == nil {
		o.Report = reports.NewConversionReport(o.Pkg.Name)
	} else {
		*o.Report = *reports.NewConversionReport(o.Pkg.Name)
	}
	o.diagnostics = diagnostics.Engine{}
	o.diagnostics.Register(diagnostics.Glog, reports.Sink(o.Report))
	o.origins = reports.IndexOrigins(&o.Doc)
	defer func() { o.origins = nil }()
	o.queryWrappers = map[string]bool{}
	metadata, doc, err := o.gatherResourcesFromAPI(csharpNamespaces)
	if err != nil {
		o.Report.Errors = append(o.Report.Errors, err.Error())
	} else {
		o.finishReport()
	}
	if writeErr := o.Report.Write(o.ReportOutputDir); writeErr != nil {
		if err != nil {
			return nil, doc, fmt.Errorf("%w; writing conversion report: %w", err, writeErr)
		}
		return nil, doc, fmt.Errorf("writing conversion report: %w", writeErr)
	}
	return metadata, doc, err
}

func (o *OpenAPIContext) gatherResourcesFromAPI(csharpNamespaces map[string]string) (*ProviderMetadata, openapi3.T, error) {
	evaluator, err := exclusions.NewExclusionEvaluator(o.Exclusions, o.ExcludedPaths)
	if err != nil {
		return nil, o.Doc, errors.Wrap(err, "failed to initialize exclusion evaluator")
	}
	o.exclusionEvaluator = evaluator

	if evaluator.Count() > 0 {
		o.diagnostics.Debugf(1, "exclusionRules", "Loaded %d exclusion rules", evaluator.Count())
	}

	o.resourceCRUDMap = make(map[string]*CRUDOperationsMap)
	o.autoNameMap = make(map[string]string)
	o.visitedTypes = codegen.NewStringSet()
	o.sdkToAPINameMap = make(map[string]string)
	o.apiToSDKNameMap = make(map[string]string)
	o.pathParamNameMap = make(map[string]string)

	o.allowedPluralResources = slices.Concat(o.AllowedPluralResources, defaultAllowedPluralResourceNames)

	if o.SingularResourceNameConverter != nil {
		o.singularConverter = *o.SingularResourceNameConverter
	} else {
		o.singularConverter = defaultSingularConverter
	}

	for _, path := range o.Doc.Paths.InMatchingOrder() {
		pathItem := o.Doc.Paths.Find(path)
		if pathItem == nil {
			return nil, o.Doc, errors.Errorf("path item for path %s not found", path)
		}

		// Capture the iteration variable `path` because we use its pointer
		// in the crudMap.
		currentPath := path
		parentPath := getParentPath(currentPath)
		parentPathItem := o.Doc.Paths.Find(parentPath)

		module, err := getModuleFromPath(currentPath, o.UseParentResourceAsModule, o.ModuleNameOverrides)
		if err != nil {
			return nil, o.Doc, fmt.Errorf("generate module from path: %w", err)
		}

		// Check each HTTP method for this path
		methods := []string{}
		if pathItem.Get != nil {
			methods = append(methods, http.MethodGet)
		}
		if pathItem.Post != nil {
			methods = append(methods, http.MethodPost)
		}
		if pathItem.Put != nil {
			methods = append(methods, http.MethodPut)
		}
		if pathItem.Patch != nil {
			methods = append(methods, http.MethodPatch)
		}
		if pathItem.Delete != nil {
			methods = append(methods, "DELETE")
		}

		// Skip this entire path if ALL methods are excluded
		allMethodsExcluded := len(methods) > 0 && allExcluded(o.exclusionEvaluator, methods, path)
		if allMethodsExcluded {
			o.diagnostics.Debugf(2, "excludeOperation", "Excluding all methods for path %s", path)
			continue
		}

		if _, ok := csharpNamespaces[module]; !ok {
			csharpNamespaces[module] = moduleToPascalCase(module)
		}

		o.diagnostics.Debugf(3, "processPath", "Processing path %s as %s", path, currentPath)

		if pathItem.Get != nil {
			if o.exclusionEvaluator.ShouldExclude("GET", path) {
				o.diagnostics.Debugf(2, "excludeOperation", "Excluding GET %s", path)
				continue
			}

			contract.Assertf(pathItem.Get.OperationID != "", "operationId is missing for path GET %s", currentPath)

			o.diagnostics.Debugf(3, "parentPath", "GET: Parent path for %s is %s", currentPath, parentPath)

			// GET endpoints may not have a response body at all.
			// For example, ad-hoc actions like restarting a VM or
			// initiating a backup may return 204 No Content.
			var respType *openapi3.MediaType
			statusOkResp := pathItem.Get.Responses.Status(200)
			if statusOkResp != nil && statusOkResp.Value != nil && statusOkResp.Value.Content != nil {
				respType = statusOkResp.Value.Content.Get(jsonMimeType)
				// If the JSON mime type is not defined, try to check for the text/plain
				// response type.
				if respType == nil || respType.Schema == nil || respType.Schema.Value == nil {
					respType = statusOkResp.Value.Content.Get(plainTextMimeType)
				}
			}
			if respType == nil || respType.Schema == nil || respType.Schema.Value == nil {
				o.diagnostics.Emitf(diagnostics.Note, "emptyResponse", "GET %s: using an empty response schema", path)
				// Create an empty response type.
				respType = openapi3.NewMediaType().WithSchema(defaultEmptySchemaDoNotMutate)
			}

			setReadOperationMapping := func(tok string) {
				if existing, ok := o.resourceCRUDMap[tok]; ok {
					existing.R = &currentPath
				} else {
					o.resourceCRUDMap[tok] = &CRUDOperationsMap{
						R: &currentPath,
					}
				}
			}

			resourceType := respType.Schema.Value

			// Use the type and operationID as a hint to determine if this GET endpoint returns a single resource
			// or a list of resources.
			if !resourceType.Type.Is(openapi3.TypeArray) && !strings.Contains(strings.ToLower(pathItem.Get.OperationID), "list") {
				// If there is a discriminator then we should set this operation
				// as the read endpoint for each of the types in the mapping.
				if resourceType.Discriminator != nil {
					for _, ref := range resourceType.Discriminator.Mapping {
						schemaName := strings.TrimPrefix(ref.Ref, componentsSchemaRefPrefix)
						dResource := o.Doc.Components.Schemas[schemaName]
						title := getResourceTitleFromRequestSchema(schemaName, dResource)
						typeToken := fmt.Sprintf("%s:%s:%s", o.Pkg.Name, module, title)
						setReadOperationMapping(typeToken)

						funcName := "get" + dResource.Value.Title
						funcTypeToken := o.Pkg.Name + ":" + module + ":" + funcName
						getterFuncSpec := o.genGetFunc(*pathItem, *dResource, module, funcName)
						o.Pkg.Functions[funcTypeToken] = getterFuncSpec
						setReadOperationMapping(funcTypeToken)
					}
				} else {
					resourceName := o.resourceTitle(pathItem.Get.OperationID, http.MethodGet)
					resourceName = getSingularNameForResource(resourceName, o.allowedPluralResources, o.singularConverter)

					// The resource needs to be read from the cloud provider API,
					// so we should map this "read" endpoint for this resource.
					// This is in addition to separately adding the "get" function
					// too.
					typeToken := fmt.Sprintf("%s:%s:%s", o.Pkg.Name, module, resourceName)
					setReadOperationMapping(typeToken)

					funcName := "get" + resourceName
					funcTypeToken := o.Pkg.Name + ":" + module + ":" + funcName
					getterFuncSpec := o.genGetFunc(*pathItem, *respType.Schema, module, funcName)
					o.Pkg.Functions[funcTypeToken] = getterFuncSpec
					setReadOperationMapping(funcTypeToken)
				}
			}

			// Add the API operation as a list* function.
			if resourceType.Type.Is(openapi3.TypeArray) || strings.Contains(strings.ToLower(pathItem.Get.OperationID), "list") {
				funcName := "list" + o.resourceTitle(pathItem.Get.OperationID, http.MethodGet)
				funcTypeToken := o.Pkg.Name + ":" + module + ":" + funcName
				funcSpec, err := o.genListFunc(*pathItem, *respType.Schema, module, funcName)
				if err != nil {
					return nil, o.Doc, errors.Wrap(err, "generating list function")
				}

				o.Pkg.Functions[funcTypeToken] = *funcSpec
				setReadOperationMapping(funcTypeToken)
			}
		}

		if pathItem.Patch != nil {
			if o.exclusionEvaluator.ShouldExclude("PATCH", path) {
				o.diagnostics.Debugf(2, "excludeOperation", "Excluding PATCH %s", path)
				continue
			}

			contract.Assertf(pathItem.Patch.OperationID != "", "operationId is missing for path PATCH %s", currentPath)

			o.diagnostics.Debugf(3, "parentPath", "PATCH: Parent path for %s is %s", currentPath, parentPath)

			jsonReq := pathItem.Patch.RequestBody.Value.Content.Get(jsonMimeType)
			if jsonReq == nil {
				contract.Failf("Path %s does not support %s media type", currentPath, jsonMimeType)
			}
			if jsonReq.Schema.Value == nil {
				contract.Failf("Path %s has no schema definition for Patch method", currentPath)
			}

			setUpdateOperationMapping := func(tok string) {
				if existing, ok := o.resourceCRUDMap[tok]; ok {
					existing.U = &currentPath
				} else {
					o.resourceCRUDMap[tok] = &CRUDOperationsMap{
						U: &currentPath,
					}
				}
			}

			resourceType := jsonReq.Schema.Value

			if resourceType.Discriminator != nil {
				typeTokens, err := o.getTypeTokensFromTypeUnions(module, *resourceType)
				if err != nil {
					return nil, o.Doc, fmt.Errorf("processing discriminator (path: %s; method: %s): %w", currentPath, http.MethodPatch, err)
				}

				for _, t := range typeTokens {
					setUpdateOperationMapping(t)
				}
			} else {
				// Sometimes the PATCH endpoint's operation ID doesn't exactly
				// line-up with the POST endpoint and so this ends up generating
				// a new type token that doesn't have any other endpoints mapped
				// to it. To avoid this, we try to use the parent path's operation
				// ID as the source for the resource name.

				// The parent path should only be used if the current path ends with
				// a path param.
				var resourceName string
				if strings.HasSuffix(currentPath, "}") && parentPathItem != nil {
					resourceName = o.getResourceTitleFromParentPath(parentPathItem)
				}

				if resourceName == "" {
					resourceName = o.resourceTitle(pathItem.Patch.OperationID, http.MethodPatch)
				}

				resourceName = getSingularNameForResource(resourceName, o.allowedPluralResources, o.singularConverter)
				typeToken := fmt.Sprintf("%s:%s:%s", o.Pkg.Name, module, resourceName)
				setUpdateOperationMapping(typeToken)
			}
		}

		if pathItem.Put != nil {
			if o.exclusionEvaluator.ShouldExclude("PUT", path) {
				o.diagnostics.Debugf(2, "excludeOperation", "Excluding PUT %s", path)
				continue
			}

			contract.Assertf(pathItem.Put.OperationID != "", "operationId is missing for path PUT %s", currentPath)

			o.diagnostics.Debugf(3, "parentPath", "PUT: Parent path for %s is %s", currentPath, parentPath)

			var jsonReq *openapi3.MediaType
			if pathItem.Put.RequestBody != nil {
				jsonReq = pathItem.Put.RequestBody.Value.Content.Get(jsonMimeType)
				if jsonReq == nil {
					contract.Failf("Path %s does not support %s media type", currentPath, jsonMimeType)
				}
			}

			setPutOperationMapping := func(tok string) {
				if existing, ok := o.resourceCRUDMap[tok]; ok {
					existing.P = &currentPath
				} else {
					o.resourceCRUDMap[tok] = &CRUDOperationsMap{
						P: &currentPath,
					}
				}
			}

			var resourceType *openapi3.Schema
			if jsonReq != nil && jsonReq.Schema.Value != nil {
				resourceType = jsonReq.Schema.Value
			} else if jsonReq != nil {
				contract.Failf("Path %s has no schema definition for Put method but has a json media type", currentPath)
			}

			if resourceType != nil && resourceType.Discriminator != nil {
				typeTokens, err := o.getTypeTokensFromTypeUnions(module, *resourceType)
				if err != nil {
					return nil, o.Doc, fmt.Errorf("processing discriminator (path: %s; method: %s): %w", currentPath, http.MethodPut, err)
				}

				for _, t := range typeTokens {
					setPutOperationMapping(t)
				}
			} else {
				resourceName := o.resourceTitle(pathItem.Put.OperationID, http.MethodPut)
				resourceName = getSingularNameForResource(resourceName, o.allowedPluralResources, o.singularConverter)
				typeToken := fmt.Sprintf("%s:%s:%s", o.Pkg.Name, module, resourceName)
				setPutOperationMapping(typeToken)
			}
		}

		if pathItem.Delete != nil {
			if o.exclusionEvaluator.ShouldExclude("DELETE", path) {
				o.diagnostics.Debugf(2, "excludeOperation", "Excluding DELETE %s", path)
				continue
			}

			contract.Assertf(pathItem.Delete.OperationID != "", "operationId is missing for path DELETE %s", currentPath)

			o.diagnostics.Debugf(3, "parentPath", "DELETE: Parent path for %s is %s", currentPath, parentPath)

			setDeleteOperationMapping := func(tok string) {
				if existing, ok := o.resourceCRUDMap[tok]; ok {
					existing.D = &currentPath
				} else {
					o.resourceCRUDMap[tok] = &CRUDOperationsMap{
						D: &currentPath,
					}
				}
			}

			if pathItem.Delete.RequestBody != nil {
				jsonReq := pathItem.Delete.RequestBody.Value.Content.Get(jsonMimeType)
				if jsonReq == nil {
					contract.Failf("Path %s does not support %s media type", currentPath, jsonMimeType)
				}
				if jsonReq.Schema.Value == nil {
					contract.Failf("Path %s has no schema definition for Delete method", currentPath)
				}

				resourceType := jsonReq.Schema.Value

				if resourceType.Discriminator != nil {
					typeTokens, err := o.getTypeTokensFromTypeUnions(module, *resourceType)
					if err != nil {
						return nil, o.Doc, fmt.Errorf("processing discriminator (path: %s; method: %s): %w", currentPath, http.MethodDelete, err)
					}

					for _, t := range typeTokens {
						setDeleteOperationMapping(t)
					}
				} else {
					resourceName := o.resourceTitle(pathItem.Delete.OperationID, http.MethodDelete)
					resourceName = getSingularNameForResource(resourceName, o.allowedPluralResources, o.singularConverter)
					typeToken := fmt.Sprintf("%s:%s:%s", o.Pkg.Name, module, resourceName)
					setDeleteOperationMapping(typeToken)
				}
			} else {
				resourceName := o.resourceTitle(pathItem.Delete.OperationID, http.MethodDelete)
				resourceName = getSingularNameForResource(resourceName, o.allowedPluralResources, o.singularConverter)
				typeToken := fmt.Sprintf("%s:%s:%s", o.Pkg.Name, module, resourceName)
				setDeleteOperationMapping(typeToken)
			}
		}

		if pathItem.Post == nil && pathItem.Put == nil {
			continue
		}

		if o.exclusionEvaluator.ShouldExclude("POST", path) {
			o.diagnostics.Debugf(2, "excludeOperation", "Excluding POST %s", path)
			continue
		}

		if pathItem.Post != nil {
			contract.Assertf(pathItem.Post.OperationID != "", "operationId is missing for path POST %s", currentPath)
		} else if pathItem.Put != nil {
			contract.Assertf(pathItem.Put.OperationID != "", "operationId is missing for path PUT %s", currentPath)

			var parentPathItem *openapi3.PathItem
			// Because of the way parent path is calculated
			// for endpoints, the current path item might
			// actually be the parent.
			if parentPath != currentPath {
				// The parent path endpoint may not actually exist
				// in the API spec sometimes.
				parentPathItem = o.Doc.Paths.Find(parentPath)
			}

			if parentPathItem != nil && parentPathItem.Post != nil {
				continue
			}
		}

		var jsonReq *openapi3.MediaType
		if pathItem.Post != nil && pathItem.Post.RequestBody != nil {
			jsonReq = pathItem.Post.RequestBody.Value.Content.Get(jsonMimeType)
			if jsonReq == nil {
				contract.Failf("Path %s does not support %s media type", currentPath, jsonMimeType)
			}
			if jsonReq.Schema.Value == nil {
				return nil, o.Doc, errors.Errorf("path %s has no request body schema for post method", currentPath)
			}
		} else if pathItem.Put != nil && pathItem.Put.RequestBody != nil {
			jsonReq = pathItem.Put.RequestBody.Value.Content.Get(jsonMimeType)
			if jsonReq == nil {
				contract.Failf("Path %s does not support %s media type", currentPath, jsonMimeType)
			}
			if jsonReq.Schema.Value == nil {
				return nil, o.Doc, errors.Errorf("path %s has no request body schema for put method", currentPath)
			}
		} else {
			jsonReq = openapi3.NewMediaType().WithSchema(openapi3.NewSchema())
		}

		// 201 and 202 status codes contain provisional response bodies.
		// For example, DigitalOcean responds with 202 for a request
		// to provision Floating IPs that may not be fully
		// provisioned yet.
		responseCodes := []int{200, 201, 202}
		var statusCodeOkResp *openapi3.ResponseRef
		for _, code := range responseCodes {
			if pathItem.Post != nil {
				statusCodeOkResp = pathItem.Post.Responses.Status(code)
			} else if pathItem.Put != nil {
				statusCodeOkResp = pathItem.Put.Responses.Status(code)
			}

			// Stop looking for response body schema if we found
			// one already.
			if statusCodeOkResp != nil {
				break
			}
		}

		var resourceResponseType *openapi3.Schema
		if statusCodeOkResp != nil {
			jsonResp := statusCodeOkResp.Value.Content.Get(jsonMimeType)
			if jsonResp != nil {
				// TODO: Looks like kin-openapi isn't automatically resolving
				// the ref for response schemas unlike request schemas. Bug?
				if jsonResp.Schema.Ref != "" && jsonResp.Schema.Value == nil {
					v, err := o.Doc.Components.Schemas.JSONLookup(strings.TrimPrefix(jsonResp.Schema.Ref, componentsSchemaRefPrefix))
					if err != nil {
						return nil, o.Doc, err
					}
					resourceResponseType = v.(*openapi3.Schema)
				} else {
					resourceResponseType = jsonResp.Schema.Value
				}
			}
		}

		var resourceName string
		var parameters openapi3.Parameters
		if pathItem.Post != nil {
			resourceName = o.resourceTitle(pathItem.Post.OperationID, http.MethodPost)
			resourceName = getSingularNameForResource(resourceName, o.allowedPluralResources, o.singularConverter)
			parameters = mergeParameters(pathItem.Parameters, pathItem.Post.Parameters)
		} else if pathItem.Put != nil {
			resourceName = o.resourceTitle(pathItem.Put.OperationID, http.MethodPut)
			resourceName = getSingularNameForResource(resourceName, o.allowedPluralResources, o.singularConverter)
			parameters = mergeParameters(pathItem.Parameters, pathItem.Put.Parameters)
		}

		resourceRequestType := jsonReq.Schema.Value
		if err := o.gatherResource(currentPath, resourceName, *resourceRequestType, resourceResponseType, parameters, module); err != nil {
			return nil, o.Doc, errors.Wrapf(err, "generating resource for api path %s", currentPath)
		}
	}

	if err := o.addQueryParamsToResources(); err != nil {
		return nil, o.Doc, errors.Wrap(err, "adding query params to resources")
	}

	if o.ProcessMutationOnlyResourcesAsInvokes != nil && *o.ProcessMutationOnlyResourcesAsInvokes {
		o.diagnostics.Emitf(diagnostics.Info, "actionScan", "Will look for and convert mutation-only resource type tokens as invokes...")
		o.processActionInvokes()
	}

	return &ProviderMetadata{
		AllowedResourcesWithoutReadEndpoint: o.AllowedResourcesWithoutReadEndpoint,
		APIToSDKNameMap:                     o.apiToSDKNameMap,
		AutoNameMap:                         o.autoNameMap,
		PathParamNameMap:                    o.pathParamNameMap,
		ResourceCRUDMap:                     o.resourceCRUDMap,
		SDKToAPINameMap:                     o.sdkToAPINameMap,
	}, o.Doc, nil
}

// Adapt the provider metadata to the reporting package without exposing
// the converter's internal state or changing the metadata format.
func (o *OpenAPIContext) finishReport() {
	source := reports.Source{
		Paths:         o.Doc.Paths,
		Pkg:           o.Pkg,
		ShouldExclude: o.exclusionEvaluator.ShouldExclude,
		QueryWrappers: o.queryWrappers,
		Mappings:      make(map[string][]reports.Endpoint, len(o.resourceCRUDMap)),
	}
	for token, crud := range o.resourceCRUDMap {
		createMethod := http.MethodPost
		if crud.C != nil && o.Doc.Paths.Find(*crud.C).Post == nil {
			createMethod = http.MethodPut
		}
		source.Mappings[token] = []reports.Endpoint{
			{Path: crud.C, Method: createMethod, Role: QueryParamsOpCreate},
			{Path: crud.R, Method: http.MethodGet, Role: QueryParamsOpRead},
			{Path: crud.U, Method: http.MethodPatch, Role: QueryParamsOpUpdate},
			{Path: crud.P, Method: http.MethodPut, Role: QueryParamsOpPut},
			{Path: crud.D, Method: http.MethodDelete, Role: QueryParamsOpDelete},
		}
	}
	source.Finish(o.Report)
	o.Report.Types = o.origins.Final(o.Pkg.Types)
}

// genListFunc returns a function spec for a GET API endpoint that returns a list of objects.
// The item type can have a discriminator in the schema. This method will return a type
// that will refer to an output type that uses the discriminator properties to correctly
// type the output result.
func (o *OpenAPIContext) genListFunc(pathItem openapi3.PathItem, returnTypeSchema openapi3.SchemaRef, module, funcName string) (*pschema.FunctionSpec, error) {
	parentName := ToPascalCase(funcName)
	funcPkgCtx := &resourceContext{
		origins:           o.origins,
		diagnostics:       o.diagnostics,
		mod:               module,
		pkg:               o.Pkg,
		openapiComponents: *o.Doc.Components,
		visitedTypes:      o.visitedTypes,
		sdkToAPINameMap:   o.sdkToAPINameMap,
		apiToSDKNameMap:   o.apiToSDKNameMap,
		pathParamMap:      o.pathParamNameMap,
		resourceName:      o.resourceTitle(pathItem.Get.OperationID, http.MethodGet),
	}

	requiredInputs := codegen.NewStringSet()
	inputProps := make(map[string]pschema.PropertySpec)

	parameters := mergeParameters(pathItem.Parameters, pathItem.Get.Parameters)
	for _, param := range parameters {
		if param.Value.In != openapi3.ParameterInPath {
			continue
		}

		paramName := param.Value.Name
		sdkName := ToSdkName(paramName)

		if sdkName != paramName {
			addNameOverride(sdkName, paramName, o.sdkToAPINameMap)
			addNameOverride(paramName, sdkName, o.apiToSDKNameMap)
			addNameOverride(paramName, sdkName, o.pathParamNameMap)
		}

		inputProps[sdkName] = pschema.PropertySpec{
			Description: param.Value.Description,
			TypeSpec:    pschema.TypeSpec{Type: openapi3.TypeString},
		}
		requiredInputs.Add(sdkName)
	}

	queryParamsType, hasRequiredQueryParams, err := o.genQueryParamsType(module, parentName+"QueryParams", parameters)
	if err != nil {
		return nil, errors.Wrap(err, "generating query params type")
	}
	inputProps[QueryParamsPropName] = pschema.PropertySpec{
		Description: "Query params to send with the API request.",
		TypeSpec:    *queryParamsType,
	}
	if hasRequiredQueryParams {
		requiredInputs.Add(QueryParamsPropName)
	}

	outputPropType, _, err := funcPkgCtx.propertyTypeSpec(parentName, returnTypeSchema)
	if err != nil {
		return nil, errors.Wrap(err, "generating property type spec for response schema")
	}

	// Rename the output type if it's the same as the func name.
	// This can happen if the response type schema uses an allOf
	// definition because there is no single authoritative type
	// to use as the name of the resulting type, so the resulting
	// type is named using the parent name, which would be the
	// function name in this case.
	if outputPropType.Ref != "" {
		actualTypeTok := strings.TrimPrefix(outputPropType.Ref, typesSchemaRefPrefix)
		tokParts := strings.Split(actualTypeTok, ":")
		actualTypeName := tokParts[2]

		if strings.EqualFold(actualTypeName, funcName) {
			newTypeName := actualTypeName + "Items"
			outputType := funcPkgCtx.pkg.Types[actualTypeTok]
			tokParts[2] = newTypeName
			newTypeTok := strings.Join(tokParts, ":")
			funcPkgCtx.pkg.Types[newTypeTok] = outputType

			delete(funcPkgCtx.pkg.Types, actualTypeTok)
			o.origins.Rename(actualTypeTok, newTypeTok)

			outputPropType.Ref = typesSchemaRefPrefix + newTypeTok
		}
	}

	returnType := &pschema.ReturnTypeSpec{}
	if outputPropType.Ref != "" {
		returnType.TypeSpec = outputPropType
	} else {
		returnType.ObjectTypeSpec = &pschema.ObjectTypeSpec{
			Properties: map[string]pschema.PropertySpec{
				"items": {
					TypeSpec: *outputPropType,
				},
			},
			Required: []string{"items"},
		}
	}

	return &pschema.FunctionSpec{
		Description: pathItem.Description,
		Inputs: &pschema.ObjectTypeSpec{
			Properties: inputProps,
			Required:   requiredInputs.SortedValues(),
		},
		ReturnType: returnType,
	}, nil
}

// genGetFunc returns a function spec for a GET API endpoint that returns a single object.
// The single object can have a discriminator in the schema. This method will return a type
// that will refer to an output type that uses the discriminator properties to correctly
// type the output result.
func (o *OpenAPIContext) genGetFunc(pathItem openapi3.PathItem, returnTypeSchema openapi3.SchemaRef, module, funcName string) pschema.FunctionSpec {
	parentName := ToPascalCase(funcName)
	funcPkgCtx := &resourceContext{
		origins:           o.origins,
		diagnostics:       o.diagnostics,
		mod:               module,
		pkg:               o.Pkg,
		openapiComponents: *o.Doc.Components,
		visitedTypes:      o.visitedTypes,
		sdkToAPINameMap:   o.sdkToAPINameMap,
		apiToSDKNameMap:   o.apiToSDKNameMap,
		pathParamMap:      o.pathParamNameMap,
		resourceName:      o.resourceTitle(pathItem.Get.OperationID, http.MethodGet),
	}

	requiredInputs := codegen.NewStringSet()
	inputProps := make(map[string]pschema.PropertySpec)

	parameters := mergeParameters(pathItem.Parameters, pathItem.Get.Parameters)

	for _, param := range parameters {
		if param.Value.In != openapi3.ParameterInPath {
			continue
		}

		paramName := param.Value.Name
		sdkName := ToSdkName(paramName)

		if sdkName != paramName {
			addNameOverride(sdkName, paramName, o.sdkToAPINameMap)
			addNameOverride(paramName, sdkName, o.apiToSDKNameMap)
			addNameOverride(paramName, sdkName, o.pathParamNameMap)
		}

		inputProps[sdkName] = pschema.PropertySpec{
			Description: param.Value.Description,
			TypeSpec:    pschema.TypeSpec{Type: openapi3.TypeString},
		}
		requiredInputs.Add(sdkName)
	}

	queryParamsType, hasRequiredQueryParams, err := o.genQueryParamsType(module, parentName+"QueryParams", parameters)
	if err != nil {
		panic(err)
	}
	inputProps[QueryParamsPropName] = pschema.PropertySpec{
		Description: "Query params to send with the API request.",
		TypeSpec:    *queryParamsType,
	}
	if hasRequiredQueryParams {
		requiredInputs.Add(QueryParamsPropName)
	}

	if returnTypeSchema.Value == nil || returnTypeSchema.Value == defaultEmptySchemaDoNotMutate {
		return pschema.FunctionSpec{
			Description: pathItem.Description,
			Inputs: &pschema.ObjectTypeSpec{
				Properties: inputProps,
				Required:   requiredInputs.SortedValues(),
			},
		}
	}

	outputPropType, _, err := funcPkgCtx.propertyTypeSpec(parentName, returnTypeSchema)
	if err != nil {
		panic(err)
	}

	return pschema.FunctionSpec{
		Description: pathItem.Description,
		Inputs: &pschema.ObjectTypeSpec{
			Properties: inputProps,
			Required:   requiredInputs.SortedValues(),
		},
		ReturnType: &pschema.ReturnTypeSpec{
			TypeSpec: outputPropType,
		},
	}
}

// gatherResource generates a resource spec from a POST API endpoint schema and
// adds it to the Pulumi schema spec.
func (o *OpenAPIContext) gatherResource(
	apiPath string,
	resourceName string,
	resourceRequestType openapi3.Schema,
	resourceResponseType *openapi3.Schema,
	parameters openapi3.Parameters,
	module string) error {

	addRequiredPathParams := func(typeToken string) {
		resourceSpec := o.Pkg.Resources[typeToken]

		// If this endpoint path has path parameters,
		// then those should be required inputs too.
		for _, param := range parameters {
			if param.Value.In != openapi3.ParameterInPath {
				continue
			}

			paramName := param.Value.Name
			sdkName := ToSdkName(paramName)

			if sdkName != paramName {
				addNameOverride(sdkName, paramName, o.sdkToAPINameMap)
				addNameOverride(paramName, sdkName, o.apiToSDKNameMap)
				addNameOverride(paramName, sdkName, o.pathParamNameMap)
			}

			resourceSpec.InputProperties[sdkName] = pschema.PropertySpec{
				Description: param.Value.Description,
				TypeSpec:    pschema.TypeSpec{Type: openapi3.TypeString},
			}
		}

		o.Pkg.Resources[typeToken] = resourceSpec
	}

	if resourceRequestType.Discriminator != nil {
		for discriminatedValue, mappingRef := range resourceRequestType.Discriminator.Mapping {
			schemaName := strings.TrimPrefix(mappingRef.Ref, componentsSchemaRefPrefix)
			typeSchema, ok := o.Doc.Components.Schemas[schemaName]
			if !ok {
				return errors.Errorf("%s not found in api schemas for discriminated type in path %s", schemaName, apiPath)
			}

			var resourceTypeToken *string
			var err error
			// Don't prefix the parent name since this resource
			// will already be scoped under a module.
			discriminatedResourceName := ToPascalCase(discriminatedValue)
			if resourceResponseType != nil && resourceResponseType.Discriminator != nil {
				responseSchemaRef := resourceResponseType.Discriminator.Mapping[discriminatedValue]
				responseSchemaName := strings.TrimPrefix(responseSchemaRef.Ref, componentsSchemaRefPrefix)
				responseTypeSchema, ok := o.Doc.Components.Schemas[responseSchemaName]
				if !ok {
					return errors.Errorf("response schema type %s not found", responseSchemaName)
				}
				resourceTypeToken, err = o.gatherResourceProperties(discriminatedResourceName, *typeSchema.Value, responseTypeSchema.Value, apiPath, module)
			} else {
				resourceTypeToken, err = o.gatherResourceProperties(discriminatedResourceName, *typeSchema.Value, resourceResponseType, apiPath, module)
			}

			if err != nil {
				return errors.Wrapf(err, "gathering resource from api path %s", apiPath)
			}

			addRequiredPathParams(*resourceTypeToken)
		}

		return nil
	}

	if len(resourceRequestType.OneOf) > 0 {
		o.diagnostics.Emitf(diagnostics.Info, "oneOfFallback",
			"OneOf definition missing discriminator. Will treat it as AllOf for resource %s. All input properties will be optional.", resourceName)
		schemaRefs := resourceRequestType.OneOf
		for _, schemaRef := range schemaRefs {
			schemaRef.Value.Required = nil
		}
		resourceRequestType.AllOf = schemaRefs
	}

	resourceTypeToken, err := o.gatherResourceProperties(resourceName, resourceRequestType, resourceResponseType, apiPath, module)

	if err != nil {
		return errors.Wrapf(err, "gathering resource from api path %s", apiPath)
	}

	addRequiredPathParams(*resourceTypeToken)

	return nil
}

// gatherResourceProperties generates a resource spec's input and output properties
// based on its API schema. Returns the Pulumi type token for the newly-added resource.
func (o *OpenAPIContext) gatherResourceProperties(resourceName string, requestBodySchema openapi3.Schema, responseBodySchema *openapi3.Schema, apiPath, module string) (*string, error) {
	pkgCtx := &resourceContext{
		origins:           o.origins,
		diagnostics:       o.diagnostics,
		mod:               module,
		pkg:               o.Pkg,
		resourceName:      resourceName,
		openapiComponents: *o.Doc.Components,
		visitedTypes:      o.visitedTypes,
		sdkToAPINameMap:   o.sdkToAPINameMap,
		apiToSDKNameMap:   o.apiToSDKNameMap,
		pathParamMap:      o.pathParamNameMap,
	}

	inputProperties := make(map[string]pschema.PropertySpec)
	properties := make(map[string]pschema.PropertySpec)
	requiredInputs := codegen.NewStringSet()
	requiredOutputs := codegen.NewStringSet()
	typeToken := fmt.Sprintf("%s:%s:%s", o.Pkg.Name, module, resourceName)

	for propName, prop := range requestBodySchema.Properties {
		var propSpec pschema.PropertySpec

		if prop.Value.AdditionalProperties.Schema != nil {
			typeSpec, err := pkgCtx.genAdditionalPropertiesTypeSpec("", propName, prop.Value.Description, *prop.Value.AdditionalProperties.Schema)
			if err != nil {
				return nil, errors.Wrapf(err, "generating additional properties type spec for %s in request body schema", propName)
			}
			propSpec = pschema.PropertySpec{
				TypeSpec: *typeSpec,
			}
		} else if prop.Value.AdditionalProperties.Has != nil && *prop.Value.AdditionalProperties.Has {
			propSpec = pschema.PropertySpec{
				TypeSpec: pschema.TypeSpec{
					Type: openapi3.TypeObject,
					AdditionalProperties: &pschema.TypeSpec{
						Ref: pulumiAnyType,
					},
				},
			}
		} else {
			propSpec = pkgCtx.genPropertySpec(ToPascalCase(propName), *prop)
		}

		sdkName := ToSdkName(propName)
		if sdkName != propName {
			addNameOverride(sdkName, propName, o.sdkToAPINameMap)
			addNameOverride(propName, sdkName, o.apiToSDKNameMap)
		}

		// Skip read-only properties and `id` properties as direct inputs for resources.
		if !prop.Value.ReadOnly && sdkName != "id" {
			inputProperties[sdkName] = propSpec
		}

		// - All input properties must also be available as output
		// properties.
		// - Don't add `id` to the output properties since Pulumi
		// automatically adds that via `CustomResource` which
		// is what all resources in the SDK will extend.
		if sdkName != "id" {
			properties[sdkName] = propSpec
		}
	}

	if responseBodySchema != nil {
		if len(responseBodySchema.AllOf) > 0 {
			allOfProps, _, err := pkgCtx.genPropertiesFromAllOf(resourceName, responseBodySchema.AllOf)
			if err != nil {
				return nil, errors.Wrapf(err, "generating properties from response type allOf definition (resource %s, path: %s)", resourceName, apiPath)
			}
			for k, v := range allOfProps {
				if k == "id" {
					continue
				}
				properties[k] = v
				// TODO: Should we add these properties to the required outputs as well?
			}
		}

		for propName, prop := range responseBodySchema.Properties {
			var propSpec pschema.PropertySpec

			if prop.Value.AdditionalProperties.Schema != nil {
				typeSpec, err := pkgCtx.genAdditionalPropertiesTypeSpec("", propName, prop.Value.Description, *prop.Value.AdditionalProperties.Schema)
				if err != nil {
					return nil, errors.Wrapf(err, "generating additional properties for %s in response body schema", propName)
				}
				propSpec = pschema.PropertySpec{
					TypeSpec: *typeSpec,
				}
			} else if prop.Value.AdditionalProperties.Has != nil && *prop.Value.AdditionalProperties.Has {
				propSpec = pschema.PropertySpec{
					TypeSpec: pschema.TypeSpec{
						Type: openapi3.TypeObject,
						AdditionalProperties: &pschema.TypeSpec{
							Ref: pulumiAnyType,
						},
					},
				}
			} else {
				propSpec = pkgCtx.genPropertySpec(ToPascalCase(propName), *prop)
			}

			sdkName := ToSdkName(propName)
			if sdkName != propName {
				addNameOverride(sdkName, propName, o.sdkToAPINameMap)
				addNameOverride(propName, sdkName, o.apiToSDKNameMap)
			}

			// If the cloud API nests the response inside a property
			// using the name of the resource, it'll certainly cause
			// a failure in generating the .NET SDK but we don't set
			// the Pulumi languageOverride for them because it doesn't
			// make sense from an end-user perspective to nest the output
			// inside another property. It lends to a bad dev UX.
			// So providers should actually pluck the nested property
			// in both the OpenAPI spec, as well as in the provider
			// callbacks.
			//
			// For example, say, you have a resource called `Database`
			// and the response from the API looks like this:
			// ```json
			// {
			//   "database":{...}
			// }
			// ```
			// If left unmodified, then the Pulumi resource would
			// have an output property called `database` in addition
			// to all the input properties also being outputs.
			// That means, the user would get this:
			// ```typescript
			// const db = new Database("db", {someProp:""}); <-- someProp could be an input
			// db.database.someProp; <-- someProp is returned by the API in response to create the resource, which is normal.
			// db.someProp; <-- input property again accessible as output.
			// ```

			// Don't add `id` to the output properties since Pulumi
			// automatically adds that via `CustomResource` which
			// is what all resources in the SDK will extend.
			if sdkName != "id" {
				properties[sdkName] = propSpec
			}
		}
	}

	// Create a set of required inputs for this resource.
	// Filter out required props that are marked as read-only.
	for _, requiredProp := range requestBodySchema.Required {
		propSchema := requestBodySchema.Properties[requiredProp]

		// If the required property's schema is not found,
		// it's likely that the OpenAPI doc lists the
		// required props that belong to some referenced
		// type that's accidentally listed in the top-level
		// required properties. The referenced type would
		// (or should) have this property already,
		// so ignore it.
		if propSchema == nil {
			o.diagnostics.Emitf(diagnostics.Warning, "missingProperty",
				"Schema not found for required property: %s (type: %s)", requiredProp, resourceName)
			continue
		}

		// `name` property is not strictly required as Pulumi can auto-name it
		// based on the Pulumi resource name.
		if propSchema.Value.ReadOnly {
			continue
		}

		if requiredProp == propertyName {
			if autoNameProp, ok := o.autoNameMap[typeToken]; ok && autoNameProp != requiredProp {
				return nil, errors.Errorf("auto-name prop already exists for resource %s (existing: %s, new: %s)", typeToken, autoNameProp, requiredProp)
			}
			o.autoNameMap[typeToken] = propertyName

			continue
		}

		sdkName := ToSdkName(requiredProp)
		if sdkName != requiredProp {
			addNameOverride(sdkName, requiredProp, o.sdkToAPINameMap)
			addNameOverride(requiredProp, sdkName, o.apiToSDKNameMap)
		}

		requiredInputs.Add(sdkName)
	}

	// Create a set of required outputs.
	// Use the `Required` property of the request body schema,
	// instead of `requiredInputs` sorted set because the `Required`
	// properties in the OpenAPI spec could all be marked as
	// read-only in which case, they wouldn't have been
	// added to the `requiredInputs` set.
	for _, requiredProp := range requestBodySchema.Required {
		sdkName := ToSdkName(requiredProp)
		if sdkName != requiredProp {
			addNameOverride(sdkName, requiredProp, o.sdkToAPINameMap)
			addNameOverride(requiredProp, sdkName, o.apiToSDKNameMap)
		}
		requiredOutputs.Add(sdkName)
	}
	// If there is a response body schema, then add its required
	// properties as well.
	if responseBodySchema != nil {
		for _, requiredProp := range responseBodySchema.Required {
			if requiredProp == "id" {
				continue
			}
			sdkName := ToSdkName(requiredProp)
			if sdkName != requiredProp {
				addNameOverride(sdkName, requiredProp, o.sdkToAPINameMap)
				addNameOverride(requiredProp, sdkName, o.apiToSDKNameMap)
			}
			requiredOutputs.Add(sdkName)
		}
	}

	if len(requestBodySchema.AllOf) > 0 {
		parentName := ToPascalCase(resourceName)
		var types []pschema.TypeSpec
		newlyAddedTypes := codegen.NewStringSet()
		for _, schemaRef := range requestBodySchema.AllOf {
			if schemaRef == nil || (!schemaRef.Value.Type.Is(openapi3.TypeObject) && len(schemaRef.Value.AllOf) == 0) {
				continue
			}

			typ, newlyAddedType, err := pkgCtx.propertyTypeSpec(parentName, *schemaRef)
			if err != nil {
				return nil, errors.Wrapf(err, "generating property type spec from allOf schema for %s", resourceName)
			}
			if newlyAddedType {
				newlyAddedTypes.Add(typ.Ref)
			}
			types = append(types, *typ)
		}

		// Now that all of the types have been added to schema's Types,
		// gather all of their properties and smash them together into
		// a new type and get rid of those top-level ones.
		for _, t := range types {
			refTypeTok := strings.TrimPrefix(t.Ref, "#/types/")
			refType := pkgCtx.pkg.Types[refTypeTok]

			for name, propSpec := range refType.Properties {
				if name == "id" {
					continue
				}

				inputProperties[name] = propSpec
				// Only add the input property as output,
				// if we didn't already add it when the
				// response body schema was processed.
				if _, ok := properties[name]; !ok {
					properties[name] = propSpec
				}
			}

			for _, r := range refType.Required {
				if requiredInputs.Has(r) || r == "id" {
					continue
				}
				requiredInputs.Add(r)
			}

			if newlyAddedTypes.Has(t.Ref) {
				o.diagnostics.Debugf(4, "deleteSyntheticType", "Deleting synthetic type %s generated from allOf definition for request body %s", refTypeTok, parentName)
				pkgCtx.visitedTypes.Delete(refTypeTok)
				delete(pkgCtx.pkg.Types, refTypeTok)
				pkgCtx.origins.Forget(refTypeTok)
			}
		}
	}

	if existing, ok := o.resourceCRUDMap[typeToken]; ok {
		existing.C = &apiPath
	} else {
		o.resourceCRUDMap[typeToken] = &CRUDOperationsMap{
			C: &apiPath,
		}
	}

	o.Pkg.Resources[typeToken] = pschema.ResourceSpec{
		ObjectTypeSpec: pschema.ObjectTypeSpec{
			Description: requestBodySchema.Description,
			Type:        openapi3.TypeObject,
			Properties:  properties,
			Required:    requiredOutputs.SortedValues(),
		},
		InputProperties: inputProperties,
		RequiredInputs:  requiredInputs.SortedValues(),
	}

	return &typeToken, nil
}

// genPropertySpec returns a property spec from a schema ref.
// The type spec of the returned property spec can be any of
// the supported types in Pulumi, including ref's to other types
// within the schema. In the case of ref's to other types, those
// other types are automatically added to the Pulumi schema spec's
// `Types` property.
func (ctx *resourceContext) genPropertySpec(propName string, p openapi3.SchemaRef) pschema.PropertySpec {
	propertySpec := pschema.PropertySpec{
		Description: p.Value.Description,
	}

	if p.Value.Default != nil && !p.Value.Type.Is(openapi3.TypeArray) {
		// Pulumi only supports int32's at the time of this writing.
		if v, ok := p.Value.Default.(float64); ok && v <= math.MaxInt32 {
			propertySpec.Default = p.Value.Default
		} else if !ok {
			propertySpec.Default = p.Value.Default
		}
	}

	// Is this property marked as a secret?
	if isSecret, ok := p.Value.Extensions[ExtSecretProp]; ok {
		propertySpec.Secret = isSecret.(bool)
	}

	languageName := strings.ToUpper(propName[:1]) + propName[1:]
	if languageName == ctx.resourceName {
		// .NET does not allow properties to be the same as the enclosing class - so special case these.
		propertySpec.Language = map[string]pschema.RawMessage{
			languageCSharp: rawMessage(dotnetgen.CSharpPropertyInfo{
				Name: languageName + "Value",
			}),
		}
	} else if strings.HasPrefix(propName, "$") {
		// JSONSchema type includes `$ref` and `$schema` properties,
		// and $ is an invalid character in the generated names.
		// Replace them with `Ref` and `Schema`.
		propertySpec.Language = map[string]pschema.RawMessage{
			languageCSharp: rawMessage(dotnetgen.CSharpPropertyInfo{
				Name: strings.ToUpper(propName[1:2]) + propName[2:],
			}),
		}
	}

	typeSpec, _, err := ctx.propertyTypeSpec(propName, p)
	if err != nil {
		contract.Failf("Failed to generate type spec (resource: %s, prop %s): %v", ctx.resourceName, propName, err)
	}

	propertySpec.TypeSpec = *typeSpec

	return propertySpec
}

// collidesWithComponentSchema reports whether typName matches the
// Pulumi type name derived from any component schema.
func (ctx *resourceContext) collidesWithComponentSchema(typName string) bool {
	for name := range ctx.openapiComponents.Schemas {
		candidate := sanitizeResourceTitle(ToPascalCase(name))
		if candidate == typName {
			return true
		}
	}

	return false
}

// propertyTypeSpec returns a Pulumi property type spec and
// a flag that indicates if the type ref was previously
// encountered.
func (ctx *resourceContext) propertyTypeSpec(parentName string, propSchema openapi3.SchemaRef) (*pschema.TypeSpec, bool, error) {
	spec, added, err := ctx.convertPropertyType(parentName, propSchema)
	if err == nil && spec != nil {
		if tok, ok := strings.CutPrefix(spec.Ref, typesSchemaRefPrefix); ok {
			ctx.origins.Observe(tok, propSchema)
		}
	}
	return spec, added, err
}

func (ctx *resourceContext) convertPropertyType(parentName string, propSchema openapi3.SchemaRef) (*pschema.TypeSpec, bool, error) {
	// References to other type definitions as long as the type is not an array.
	// Arrays and enums will be handled later in this method.
	if propSchema.Ref != "" && !propSchema.Value.Type.Includes(openapi3.TypeArray) && len(propSchema.Value.Enum) == 0 {
		schemaName := strings.TrimPrefix(propSchema.Ref, componentsSchemaRefPrefix)
		typName := ToPascalCase(schemaName)
		typName = sanitizeResourceTitle(typName)
		tok := fmt.Sprintf("%s:%s:%s", ctx.pkg.Name, ctx.mod, typName)

		typeSchema := propSchema

		// If the ref is for a simple property type, just
		// return a TypeSpec for that type.
		// Properties can refer to reusable schema types
		// which are actually just simple types.
		if !typeSchema.Value.Type.IsEmpty() && !typeSchema.Value.Type.Includes(openapi3.TypeObject) &&
			len(typeSchema.Value.Properties) == 0 &&
			len(typeSchema.Value.OneOf) == 0 &&
			len(typeSchema.Value.AllOf) == 0 {
			return &pschema.TypeSpec{
				Type: typeSchema.Value.Type.Slice()[0],
			}, false, nil
		}

		newType := !ctx.visitedTypes.Has(tok)

		if newType {
			ctx.visitedTypes.Add(tok)

			specs, requiredSpecs, err := ctx.genProperties(typName, *typeSchema.Value)
			if err != nil {
				return nil, false, errors.Wrapf(err, "generating properties for %s", typName)
			}

			ctx.pkg.Types[tok] = pschema.ComplexTypeSpec{
				ObjectTypeSpec: pschema.ObjectTypeSpec{
					Description: typeSchema.Value.Description,
					Type:        openapi3.TypeObject,
					Properties:  specs,
					Required:    requiredSpecs.SortedValues(),
				},
			}
		}

		referencedTypeName := fmt.Sprintf("#/types/%s", tok)
		return &pschema.TypeSpec{Ref: referencedTypeName}, newType, nil
	}

	// Inline properties.
	if len(propSchema.Value.Properties) > 0 {
		typName := parentName + "Properties"
		tok := fmt.Sprintf("%s:%s:%s", ctx.pkg.Name, ctx.mod, typName)
		specs, requiredSpecs, err := ctx.genProperties(typName, *propSchema.Value)
		if err != nil {
			return nil, false, err
		}

		// Add the generated type to visited types,
		// so that other properties that use the
		// same type in an allOf definition,
		// don't delete it.
		ctx.visitedTypes.Add(tok)

		ctx.pkg.Types[tok] = pschema.ComplexTypeSpec{
			ObjectTypeSpec: pschema.ObjectTypeSpec{
				Description: propSchema.Value.Description,
				Type:        openapi3.TypeObject,
				Properties:  specs,
				Required:    requiredSpecs.SortedValues(),
			},
		}
		referencedTypeName := fmt.Sprintf("#/types/%s", tok)
		return &pschema.TypeSpec{Ref: referencedTypeName}, true, nil
	}

	// Union types.
	if len(propSchema.Value.OneOf) > 0 {
		var types []pschema.TypeSpec
		var newlyAdded bool
		for _, schemaRef := range propSchema.Value.OneOf {
			if schemaRef.Value.Type.Is(openapi3.TypeNull) {
				continue
			}

			typ, added, err := ctx.propertyTypeSpec(parentName, *schemaRef)
			if err != nil {
				return nil, false, err
			}
			types = append(types, *typ)
			newlyAdded = added
		}

		// Pulumi unions require at least two alternatives after removing null.
		switch len(types) {
		case 0:
			return nil, false, errors.Errorf("oneOf for %s has no non-null alternatives", parentName)
		case 1:
			return &types[0], newlyAdded, nil
		}

		var discriminator *pschema.DiscriminatorSpec
		if propSchema.Value.Discriminator != nil {
			discriminator = &pschema.DiscriminatorSpec{
				PropertyName: ToSdkName(propSchema.Value.Discriminator.PropertyName),
			}

			mapping := make(map[string]string)
			for discriminatorProperyValue, apiSchemaRef := range propSchema.Value.Discriminator.Mapping {
				resourceTypeName := strings.TrimPrefix(apiSchemaRef.Ref, "#/components/schemas/")
				resourceTypeName = ToPascalCase(resourceTypeName)
				for _, typeSpec := range types {
					if !strings.Contains(typeSpec.Ref, resourceTypeName) {
						continue
					}
					mapping[discriminatorProperyValue] = typeSpec.Ref
				}
			}
			discriminator.Mapping = mapping
		}

		return &pschema.TypeSpec{
			OneOf:         types,
			Discriminator: discriminator,
		}, true, nil
	}

	if len(propSchema.Value.AllOf) > 0 {
		properties, requiredPropSpecs, err := ctx.genPropertiesFromAllOf(parentName, propSchema.Value.AllOf)
		if err != nil {
			return nil, false, errors.Wrap(err, "generating properties from allOf schema definition")
		}

		typName := ToPascalCase(parentName)
		tok := fmt.Sprintf("%s:%s:%s", ctx.pkg.Name, ctx.mod, typName)

		// Avoid reusing the name of a real component schema.
		if ctx.collidesWithComponentSchema(typName) || ctx.visitedTypes.Has(tok) {
			typName = ToPascalCase(ctx.resourceName) + typName
			tok = fmt.Sprintf("%s:%s:%s", ctx.pkg.Name, ctx.mod, typName)
		}

		ctx.pkg.Types[tok] = pschema.ComplexTypeSpec{
			ObjectTypeSpec: pschema.ObjectTypeSpec{
				Description: propSchema.Value.Description,
				Type:        openapi3.TypeObject,
				Properties:  properties,
				Required:    requiredPropSpecs.SortedValues(),
			},
		}

		return &pschema.TypeSpec{
			Ref: fmt.Sprintf("#/types/%s", tok),
		}, true, nil
	}

	if len(propSchema.Value.Enum) > 0 {
		enum, err := ctx.genEnumType(parentName, *propSchema.Value)
		if err != nil {
			return nil, false, errors.Wrapf(err, "generating enum for %s", parentName)
		}

		if enum != nil {
			return enum, true, nil
		}
	}

	valType := propSchema.Value.Type
	if valType == nil && len(propSchema.Value.AnyOf) == 1 {
		valType = propSchema.Value.AnyOf[0].Value.Type
	}

	if len(propSchema.Value.AnyOf) > 1 {
		unionTypes := make([]pschema.TypeSpec, 0, len(propSchema.Value.AnyOf))
		for _, schemaRef := range propSchema.Value.AnyOf {
			typeSpec, _, err := ctx.propertyTypeSpec(parentName, *schemaRef)
			if err != nil {
				return nil, false, errors.Wrap(err, "generating type spec from anyOf definition")
			}
			unionTypes = append(unionTypes, *typeSpec)
		}
		return &pschema.TypeSpec{OneOf: unionTypes}, false, nil
	}

	// All other types.
	switch {
	case valType.Includes(openapi3.TypeInteger):
		return &pschema.TypeSpec{Type: openapi3.TypeInteger}, false, nil
	case valType.Includes(openapi3.TypeString):
		return &pschema.TypeSpec{Type: openapi3.TypeString}, false, nil
	case valType.Includes(openapi3.TypeBoolean):
		return &pschema.TypeSpec{Type: openapi3.TypeBoolean}, false, nil
	case valType.Includes(openapi3.TypeNumber):
		return &pschema.TypeSpec{Type: openapi3.TypeNumber}, false, nil
	case valType.Includes(openapi3.TypeObject):
		return &pschema.TypeSpec{Ref: pulumiAnyType}, false, nil
	case valType.Includes(openapi3.TypeArray):
		var elementType *pschema.TypeSpec
		if propSchema.Value.Items != nil {
			var err error
			elementType, _, err = ctx.propertyTypeSpec(parentName+"Item", *propSchema.Value.Items)
			if err != nil {
				return nil, false, errors.Wrapf(err, "generating array item type (parentName: %s)", parentName)
			}
		} else {
			ctx.diagnostics.Debugf(3, "arrayFallback",
				"Array item type not specified for %s. Falling back to string items.", parentName)
			elementType = &pschema.TypeSpec{Type: openapi3.TypeString}
		}

		return &pschema.TypeSpec{
			Type:  openapi3.TypeArray,
			Items: elementType,
		}, true, nil
	}

	return nil, false, errors.Errorf("failed to generate property types for %+v", *propSchema.Value)
}

func (ctx *resourceContext) genAdditionalPropertiesTypeSpec(parentName, sdkName, description string, typeSchema openapi3.SchemaRef) (*pschema.TypeSpec, error) {
	if len(typeSchema.Value.Properties) == 0 {
		typeSpec, _, err := ctx.propertyTypeSpec(ToPascalCase(sdkName), typeSchema)
		if err != nil {
			return nil, errors.Wrapf(err, "generating type spec for property with additional properties: %s (parentName: %s)", sdkName, parentName)
		}

		return &pschema.TypeSpec{
			Type:                 openapi3.TypeObject,
			AdditionalProperties: typeSpec,
		}, nil
	}

	propertiesSpecs, requiredProps, err := ctx.genProperties(sdkName, *typeSchema.Value)
	if err != nil {
		return nil, errors.Wrapf(err, "generating additional properties type spec for %s (parentName: %s)", sdkName, parentName)
	}

	typName := parentName + ToPascalCase(sdkName) + "Properties"
	tok := fmt.Sprintf("%s:%s:%s", ctx.pkg.Name, ctx.mod, typName)
	ctx.origins.Observe(tok, typeSchema)
	ctx.pkg.Types[tok] = pschema.ComplexTypeSpec{
		ObjectTypeSpec: pschema.ObjectTypeSpec{
			Description: description,
			Type:        openapi3.TypeObject,
			Properties:  propertiesSpecs,
			Required:    requiredProps.SortedValues(),
		},
	}
	referencedTypeName := fmt.Sprintf("#/types/%s", tok)

	return &pschema.TypeSpec{
		Type: openapi3.TypeObject,
		AdditionalProperties: &pschema.TypeSpec{
			Ref: referencedTypeName,
		},
	}, nil
}

// genProperties returns a map of the property names and their corresponding
// property type spec and the required properties as a sorted set.
func (ctx *resourceContext) genProperties(parentName string, typeSchema openapi3.Schema) (map[string]pschema.PropertySpec, codegen.StringSet, error) {
	specs := map[string]pschema.PropertySpec{}
	requiredSpecs := codegen.NewStringSet()

	for _, name := range slices.Sorted(maps.Keys(typeSchema.Properties)) {
		value := typeSchema.Properties[name]
		sdkName := ToSdkName(name)

		if sdkName != name {
			addNameOverride(sdkName, name, ctx.sdkToAPINameMap)
			addNameOverride(name, sdkName, ctx.apiToSDKNameMap)
		}

		var typeSpec *pschema.TypeSpec
		var err error

		if value.Value.AdditionalProperties.Schema != nil {
			typeSpec, err = ctx.genAdditionalPropertiesTypeSpec(parentName, sdkName, value.Value.Description, *value.Value.AdditionalProperties.Schema)
		} else if value.Value.AdditionalProperties.Has != nil && *value.Value.AdditionalProperties.Has {
			typeSpec = &pschema.TypeSpec{
				Type: openapi3.TypeObject,
				AdditionalProperties: &pschema.TypeSpec{
					Ref: pulumiAnyType,
				},
			}
		} else {
			typeSpec, _, err = ctx.propertyTypeSpec(parentName+ToPascalCase(name), *value)
			if err != nil {
				return nil, nil, errors.Wrapf(err, "property %s", name)
			}
		}

		propertySpec := pschema.PropertySpec{
			Description: value.Value.Description,
			TypeSpec:    *typeSpec,
		}

		// .NET does not allow properties to be the same as the enclosing class - so special case these.
		if ToPascalCase(sdkName) == parentName {
			propertySpec.Language = map[string]pschema.RawMessage{
				languageCSharp: rawMessage(dotnetgen.CSharpPropertyInfo{
					Name: ToPascalCase(sdkName) + "Value",
				}),
			}
		}

		// Don't set default values for array-type properties
		// since Pulumi doesn't support it and also it isn't
		// very helpful anyway for arrays.
		if value.Value.Default != nil && !value.Value.Type.Is(openapi3.TypeArray) {
			// Pulumi only supports int32's at the time of this writing.
			if v, ok := value.Value.Default.(float64); ok && v <= math.MaxInt32 {
				propertySpec.Default = value.Value.Default
			} else if !ok {
				propertySpec.Default = value.Value.Default
			}
		}

		// Is this property marked as a secret?
		if isSecret, ok := value.Value.Extensions[ExtSecretProp]; ok {
			propertySpec.Secret = isSecret.(bool)
		}

		specs[sdkName] = propertySpec
	}

	for _, name := range typeSchema.Required {
		sdkName := ToSdkName(name)
		if sdkName != name {
			addNameOverride(sdkName, name, ctx.sdkToAPINameMap)
			addNameOverride(name, sdkName, ctx.apiToSDKNameMap)
		}
		if _, has := specs[sdkName]; has {
			requiredSpecs.Add(sdkName)
		}
	}

	if len(typeSchema.AllOf) > 0 {
		return ctx.genPropertiesFromAllOf(parentName, typeSchema.AllOf)
	}

	return specs, requiredSpecs, nil
}

// genPropertiesFromAllOf returns a map of property names and their corresponding
// property type spec gathered from a type's allOf schema.
func (ctx *resourceContext) genPropertiesFromAllOf(parentName string, allOf openapi3.SchemaRefs) (map[string]pschema.PropertySpec, codegen.StringSet, error) {
	var types []pschema.TypeSpec
	newlyAddedTypes := codegen.NewStringSet()

	for _, schemaRef := range allOf {
		if schemaRef.Ref == "" && !schemaRef.Value.Type.Is(openapi3.TypeObject) {
			ctx.diagnostics.Emitf(diagnostics.Warning, "invalidAllOf",
				"Prop type %s uses allOf schema but one of the schema refs is invalid", parentName)
			continue
		}

		typ, newlyAddedType, err := ctx.propertyTypeSpec(parentName, *schemaRef)
		if err != nil {
			return nil, nil, errors.Wrapf(err, "generating type spec for each ref in allof schema for %s", parentName)
		}

		if newlyAddedType {
			newlyAddedTypes.Add(typ.Ref)
		}

		types = append(types, *typ)
	}

	// Now that all of the types have been added to schema's Types,
	// gather all of their properties and smash them together into
	// a new type.
	properties := make(map[string]pschema.PropertySpec)
	requiredSpecs := codegen.NewStringSet()
	for _, t := range types {
		refTypeTok := strings.TrimPrefix(t.Ref, "#/types/")
		refType := ctx.pkg.Types[refTypeTok]

		maps.Copy(properties, refType.Properties)

		for _, r := range refType.Required {
			if requiredSpecs.Has(r) {
				continue
			}
			requiredSpecs.Add(r)
		}

		// Only delete type refs newly added from this
		// allOf definition.
		if newlyAddedTypes.Has(t.Ref) {
			ctx.diagnostics.Debugf(4, "deleteSyntheticType", "Deleting synthetic type %s generated from allOf definition for %s", refTypeTok, parentName)
			ctx.visitedTypes.Delete(refTypeTok)
			delete(ctx.pkg.Types, refTypeTok)
			ctx.origins.Forget(refTypeTok)
		}
	}

	return properties, requiredSpecs, nil
}

func (ctx *resourceContext) getStringEnumValues(enumName string, rawEnumValues []any, extensions map[string]any) ([]pschema.EnumValueSpec, codegen.StringSet) {
	enums := make([]pschema.EnumValueSpec, 0, len(rawEnumValues))
	names := codegen.NewStringSet()
	hasEnumVarNames := false
	extensionVarNames := make([]string, 0)

	if v, ok := extensions[extensionEnumVarNames]; ok {
		if varNames, ok := v.([]any); ok {
			hasEnumVarNames = ok

			for _, a := range varNames {
				s := a.(string)
				names.Add(s)
				extensionVarNames = append(extensionVarNames, s)
			}

			ctx.diagnostics.Emitf(diagnostics.Info, "enumNames", "Using enum var names from extension %s: %v", extensionEnumVarNames, extensionVarNames)
		}
	}

	for i, val := range rawEnumValues {
		var enumItemName string
		if !hasEnumVarNames {
			name := ToPascalCase(val.(string))
			if names.Has(name) {
				continue
			}

			// Use the original name when adding to the set of unique
			// enum values.
			names.Add(name)

			// Override the name of the enum member
			// if it collides with the enum type's name.
			enumItemName = name
			if enumItemName == enumName {
				enumItemName += "_"
			}
		} else {
			enumItemName = extensionVarNames[i]
		}

		enumVal := pschema.EnumValueSpec{
			Value: val,
			Name:  enumItemName,
		}
		enums = append(enums, enumVal)
	}

	return enums, names
}

func (ctx *resourceContext) getIntegerEnumValues(rawEnumValues []any, extensions map[string]any) ([]pschema.EnumValueSpec, codegen.StringSet) {
	enums := make([]pschema.EnumValueSpec, 0, len(rawEnumValues))
	names := codegen.NewStringSet()
	hasEnumVarNames := false
	extensionVarNames := make([]string, 0)

	if v, ok := extensions[extensionEnumVarNames]; ok {
		if varNames, ok := v.([]any); ok {
			hasEnumVarNames = ok

			for _, a := range varNames {
				s := a.(string)
				names.Add(s)
				extensionVarNames = append(extensionVarNames, s)
			}

			ctx.diagnostics.Emitf(diagnostics.Info, "enumNames", "Using enum var names from extension %s: %v", extensionEnumVarNames, extensionVarNames)
		}
	}

	for i, val := range rawEnumValues {
		var name string
		if !hasEnumVarNames {
			name = fmt.Sprintf("%v", val)
			names.Add(name)
		} else {
			name = extensionVarNames[i]
		}

		enumVal := pschema.EnumValueSpec{
			Value: val,
			Name:  name,
		}
		enums = append(enums, enumVal)
	}

	return enums, names
}

// genEnumType generates the enum type for a given schema.
func (ctx *resourceContext) genEnumType(enumName string, propSchema openapi3.Schema) (*pschema.TypeSpec, error) {
	if len(propSchema.Type.Slice()) == 0 {
		return nil, errors.Errorf("enum property %q does not have a type", enumName)
	}

	typName := ToPascalCase(enumName)
	tok := fmt.Sprintf("%s:%s:%s", ctx.pkg.Name, ctx.mod, typName)

	enumSpec := &pschema.ComplexTypeSpec{
		ObjectTypeSpec: pschema.ObjectTypeSpec{
			Description: propSchema.Description,
			Type:        propSchema.Type.Slice()[0],
		},
	}

	var names codegen.StringSet

	switch {
	case propSchema.Type.Includes(openapi3.TypeString):
		enumSpec.Enum, names = ctx.getStringEnumValues(enumName, propSchema.Enum, propSchema.Extensions)
	case propSchema.Type.Includes(openapi3.TypeInteger):
		enumSpec.Enum, names = ctx.getIntegerEnumValues(propSchema.Enum, propSchema.Extensions)
	default:
		return nil, errors.Errorf("cannot handle enum values of type %s", propSchema.Type)
	}

	referencedTypeName := fmt.Sprintf("#/types/%s", tok)

	// Make sure that the type name we composed doesn't clash with another type
	// already defined in the schema earlier. The same enum does show up in multiple
	// places of specs.
	if other, ok := ctx.pkg.Types[tok]; ok {
		if len(other.Enum) == 0 {
			// The other type is not an enum, so we should
			// distinguish this type as an enum.
			return ctx.genEnumType(enumName+"Enum", propSchema)
		}

		same := len(enumSpec.Enum) == len(other.Enum)
		for _, val := range other.Enum {
			same = same && names.Has(val.Name)
		}

		if !same {
			if !strings.HasPrefix(typName, ctx.resourceName) {
				// Since the values are not the same and the type
				// is not already prefixed with the resource name,
				// we'll just use a unique name for it.
				return ctx.genEnumType(ctx.resourceName+enumName, propSchema)
			}

			// If we got here, it means that this enum type
			// has different values than the one that we
			// already processed _and_ is already prefixed
			// with the resource name.
			msg := fmt.Sprintf("duplicate enum with different values %q: %+v vs. %+v", tok, enumSpec.Enum, other.Enum)
			return nil, &duplicateEnumError{msg: msg}
		}

		return &pschema.TypeSpec{
			Ref: referencedTypeName,
		}, nil
	}

	ctx.diagnostics.Emitf(diagnostics.Info, "saveEnum", "Saving enum type %s", tok)
	ctx.pkg.Types[tok] = *enumSpec

	return &pschema.TypeSpec{
		Ref: referencedTypeName,
	}, nil
}

// allExcluded checks if all methods for a path are excluded
func allExcluded(evaluator *exclusions.ExclusionEvaluator, methods []string, path string) bool {
	for _, method := range methods {
		if !evaluator.ShouldExclude(method, path) {
			return false
		}
	}
	return true
}
