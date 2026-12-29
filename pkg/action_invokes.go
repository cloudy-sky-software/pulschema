package pkg

import (
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/golang/glog"
	"github.com/pulumi/pulumi/pkg/v3/codegen"
	pschema "github.com/pulumi/pulumi/pkg/v3/codegen/schema"

	"github.com/cloudy-sky-software/pulschema/internal/reports"
)

// processActionInvokes looks through the resource
// metadata map to find any type tokens that only
// have a single entry in them. Such type tokens
// will be converted to "action" invokes.
func (o *OpenAPIContext) processActionInvokes() {
	type action struct {
		token, path, method string
	}
	actions := make([]action, 0)
	for tok, m := range o.resourceCRUDMap {
		// If the read endpoint is set, skip it.
		// The type token might already be a
		// GET-based invoke.
		if m.R != nil {
			continue
		}

		// If the provider requests to allows this resource type token
		// to be a valid "resource" without a read endpoint, then skip
		// it.
		if slices.Contains(o.AllowedResourcesWithoutReadEndpoint, tok) {
			continue
		}

		switch {
		case m.C != nil && m.U == nil && m.D == nil && m.P == nil:
			actions = append(actions, action{tok, *m.C, http.MethodPost})
		case m.C == nil && m.U != nil && m.D == nil && m.P == nil:
			actions = append(actions, action{tok, *m.U, http.MethodPatch})
		case m.C == nil && m.U == nil && m.D != nil && m.P == nil:
			actions = append(actions, action{tok, *m.D, http.MethodDelete})
		case m.C == nil && m.U == nil && m.D == nil && m.P != nil:
			actions = append(actions, action{tok, *m.P, http.MethodPut})
		}
	}

	// Convert the type token from a Resource to an invoke.
	// This involves converting the resource spec in the schema
	// to a function spec and also replacing the CRUD metadata
	// for it with the new token name.
	//
	// The token name format for "action" invokes should be:
	// <package>:<module>:execute<ExistingResourceName>
	for _, a := range actions {
		originalTypTok := a.token
		r := o.Pkg.Resources[originalTypTok]
		inputProps := maps.Clone(r.InputProperties)
		requiredInputs := codegen.NewStringSet(r.RequiredInputs...)

		pathItem := o.Doc.Paths.Find(a.path)
		operation := pathItem.GetOperation(a.method)
		// C records the create path, not the HTTP method: gatherResource can
		// assign it from a PUT-only path, where looking up POST returns nil.
		if a.method == http.MethodPost && operation == nil {
			operation = pathItem.Put
		}
		// An action has no resource state to supply the ID or any other
		// path parameter, so callers must pass them explicitly.
		for _, param := range mergeParameters(pathItem.Parameters, operation.Parameters) {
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
			if inputProps == nil {
				inputProps = make(map[string]pschema.PropertySpec)
			}
			inputProps[sdkName] = pschema.PropertySpec{
				Description: param.Value.Description,
				TypeSpec:    pschema.TypeSpec{Type: openapi3.TypeString},
			}
			requiredInputs.Add(sdkName)
		}

		fSpec := pschema.FunctionSpec{
			Description: r.Description,
			Inputs: &pschema.ObjectTypeSpec{
				Properties: inputProps,
				Required:   requiredInputs.SortedValues(),
			},
			ReturnType: &pschema.ReturnTypeSpec{
				ObjectTypeSpec: &pschema.ObjectTypeSpec{
					Properties: r.Properties,
					Required:   r.Required,
				},
			},
		}

		parts := strings.Split(originalTypTok, ":")
		// The last part of the type token is the resource name.
		actionInvokeTypTok := fmt.Sprintf("%s:%s:execute%s", parts[0], parts[1], parts[2])
		reports.Note(o.Report, "actionInvoke", "%s converted to %s", originalTypTok, actionInvokeTypTok)
		glog.Infof("Converting mutation-only resource %s to action invoke %s", originalTypTok, actionInvokeTypTok)

		o.Pkg.Functions[actionInvokeTypTok] = fSpec
		// Copy the metadata map to the new type token.
		o.resourceCRUDMap[actionInvokeTypTok] = o.resourceCRUDMap[originalTypTok]

		// Delete the original type token from both the Pulumi schema spec
		// and the metadata map.
		delete(o.resourceCRUDMap, originalTypTok)
		delete(o.Pkg.Resources, originalTypTok)
	}
}
