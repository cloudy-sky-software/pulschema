package pkg

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/google/uuid"

	"github.com/cloudy-sky-software/pulschema/internal/diagnostics"
)

const (
	keywordPost = "post"
	keywordSet  = "set"

	nounPostgres          = "Postgres"
	nounLowerCasePostgres = "postgres"
	nounPosture           = "Posture"
	nounLowerCasePosture  = "posture"
	nounSetting           = "Setting"
	nounLowerCaseSetting  = "setting"
	nounSetup             = "Setup"
	nounLowerCaseSetup    = "setup"

	titleCreate = "Create"
	titleDelete = "Delete"
	titleGet    = "Get"
	titlePatch  = "Patch"
	titlePut    = "Put"

	keywordCreate = "create"
)

func getModuleFromPath(path string, useParentResourceAsModule bool, nameOverrides map[string]string) (string, error) {
	if useParentResourceAsModule {
		parentPath := getParentPath(path)
		parentParts := strings.Split(strings.TrimPrefix(parentPath, pathSeparator), pathSeparator)
		mod := strings.ToLower(parentParts[len(parentParts)-1])
		// Use override if it exists.
		if v, ok := nameOverrides[mod]; ok {
			return v, nil
		}

		if startsWithNumber(mod) {
			return "", fmt.Errorf("module name %s for path %s starts with a number. module name override is required", mod, path)
		}

		return mod, nil
	}

	parts := strings.Split(strings.TrimPrefix(path, pathSeparator), pathSeparator)

	// If the first item in parts is not a version number prefix, then
	// return as-is.
	if !versionRegex.Match([]byte(parts[0])) {
		// Use override if it exists.
		if v, ok := nameOverrides[parts[0]]; ok {
			return v, nil
		}

		if startsWithNumber(parts[0]) {
			return "", fmt.Errorf("module name %s for path %s starts with a number. module name override is required", parts[0], path)
		}

		return strings.ToLower(parts[0]), nil
	}

	// Otherwise, we should use a versioned module.
	mod := strings.ToLower(parts[1]) + pathSeparator + parts[0]

	// Use override if it exists.
	if v, ok := nameOverrides[mod]; ok {
		return v, nil
	}

	if startsWithNumber(mod) {
		return "", fmt.Errorf("module name %s for path %s starts with a number. module name override is required", mod, path)
	}

	return mod, nil
}

func getParentPath(path string) string {
	parts := strings.Split(strings.TrimPrefix(path, pathSeparator), pathSeparator)
	lastPathPart := parts[len(parts)-1]
	if !strings.HasPrefix(lastPathPart, "{") && !strings.HasSuffix(lastPathPart, "}") {
		return path
	}

	// Skip the last path part which contains a path parameter.
	return pathSeparator + strings.Join(parts[0:len(parts)-1], pathSeparator)
}

func getReplacementPlaceholder() string {
	return fmt.Sprintf("{%s}", uuid.New().String())
}

func getResourceTitleFromOperationID(originalOperationID, method string, isSeparatedByTypeSpecNamespace bool) string {
	var replaceKeywords []string

	switch method {
	case http.MethodDelete:
		replaceKeywords = append(replaceKeywords, "delete", "destroy", "remove")
	case http.MethodGet:
		replaceKeywords = append(replaceKeywords, "get", "list", "retrieve", "show")
	case http.MethodPatch:
		replaceKeywords = append(replaceKeywords, "patch", "update")
	case http.MethodPost:
		replaceKeywords = append(replaceKeywords, "add", keywordCreate, keywordPost, "put", keywordSet)
	case http.MethodPut:
		// Multi-word keywords need to be placed ahead of single word
		// ones.
		replaceKeywords = append(replaceKeywords, "add-or-update", "create-or-replace", "add", "upsert", keywordCreate, "put", keywordSet, "update", "replace")
	}

	result := originalOperationID
	operationIDContainsPostgres := strings.Contains(strings.ToLower(result), strings.ToLower(nounPostgres))
	operationIDContainsSettings := strings.Contains(strings.ToLower(result), strings.ToLower(nounSetting))
	operationIDContainsSetup := strings.Contains(strings.ToLower(result), strings.ToLower(nounSetup))
	operationIDContainsPosture := strings.Contains(strings.ToLower(result), strings.ToLower(nounPosture))

	// TypeSpec-generated operations can have an operation ID separated by the namespace
	// the operation is defined in.
	if isSeparatedByTypeSpecNamespace {
		parts := strings.Split(originalOperationID, "_")
		result = parts[len(parts)-1]
	} else if strings.Contains(originalOperationID, "_") {
		parts := strings.Split(originalOperationID, "_")
		result = parts[0]
		for _, p := range parts[1:] {
			result += ToPascalCase(p)
		}
	}

	for _, v := range replaceKeywords {
		if operationIDContainsPostgres && v == keywordPost {
			continue
		}

		placeholders := make(map[string]string)
		if operationIDContainsSettings && v == keywordSet {
			// Add a placeholder for "Setting" (noun) so "set" can be removed.
			p1 := getReplacementPlaceholder()
			p2 := getReplacementPlaceholder()
			placeholders[p1] = nounSetting
			placeholders[p2] = nounLowerCaseSetting

			result = strings.ReplaceAll(result, nounSetting, p1)
			result = strings.ReplaceAll(result, nounLowerCaseSetting, p2)
		}
		if operationIDContainsSetup && v == keywordSet {
			p1 := getReplacementPlaceholder()
			p2 := getReplacementPlaceholder()
			placeholders[p1] = nounSetup
			placeholders[p2] = nounLowerCaseSetup
			// Add a placeholder for "Setup" (noun) so "set" can be removed.
			result = strings.ReplaceAll(result, nounSetup, p1)
			result = strings.ReplaceAll(result, nounLowerCaseSetup, p2)
		}
		if operationIDContainsPosture && v == keywordPost {
			p1 := getReplacementPlaceholder()
			p2 := getReplacementPlaceholder()
			placeholders[p1] = nounPosture
			placeholders[p2] = nounLowerCasePosture
			// Add a placeholder for "Posture" (noun) so "post" can be removed.
			result = strings.ReplaceAll(result, nounPosture, p1)
			result = strings.ReplaceAll(result, nounLowerCasePosture, p2)
		}

		// Now replace the action keyword that matches the HTTP method.
		result = strings.ReplaceAll(result, v, "")
		// ...and its PascalCase equivalent.
		result = strings.ReplaceAll(result, ToPascalCase(v), "")
		// Finally, restore preserved nouns.
		for placeholderID, v := range placeholders {
			result = strings.ReplaceAll(result, placeholderID, v)
		}
	}

	return ToPascalCase(result)
}

func (o *OpenAPIContext) resourceTitle(operationID, method string) string {
	title := getResourceTitleFromOperationID(operationID, method, o.OperationIDsHaveTypeSpecNamespace)
	o.diagnostics.Emitf(diagnostics.Info, "resourceTitle", "converted operation ID %s to resource title %s", operationID, title)
	return title
}

func (o *OpenAPIContext) getResourceTitleFromParentPath(pathItem *openapi3.PathItem) string {
	switch {
	case pathItem.Post != nil:
		return o.resourceTitle(pathItem.Post.OperationID, http.MethodPost)
	case pathItem.Put != nil:
		return o.resourceTitle(pathItem.Put.OperationID, http.MethodPut)
	}

	return ""
}

var replaceKeywords = map[string]string{"POST": titleCreate, "Post": titleCreate, "post": keywordCreate, "DELETE": titleDelete, titleDelete: titleDelete, "PUT": titlePut, titlePut: titlePut, titlePatch: titlePatch, "PATCH": titlePatch, "GET": titleGet, titleGet: titleGet}

func sanitizeResourceTitle(title string) string {
	titleContainsPostgres := strings.Contains(strings.ToLower(title), nounLowerCasePostgres)
	titleContainsPosture := strings.Contains(strings.ToLower(title), nounLowerCasePosture)
	for match, replaceWith := range replaceKeywords {
		if (titleContainsPostgres || titleContainsPosture) && (match == keywordPost || match == "Post") {
			continue
		}

		if strings.Contains(title, match) {
			title = strings.ReplaceAll(title, match, replaceWith)
			break
		}
	}

	return title
}

func getResourceTitleFromRequestSchema(schemaName string, schemaRef *openapi3.SchemaRef) string {
	if schemaRef.Value.Title != "" {
		return ToPascalCase(sanitizeResourceTitle(schemaRef.Value.Title))
	}

	var title string

	if !strings.Contains(schemaName, "_") {
		title = ToPascalCase(schemaName)
	} else {
		parts := strings.Split(schemaName, "_")
		var result strings.Builder
		for _, p := range parts {
			result.WriteString(ToPascalCase(p))
		}

		title = result.String()
	}

	return sanitizeResourceTitle(title)
}

// ensureIDHierarchyInRequestPath ensures that the IDs in the path
// segment following the rules:
//
// 1. parent resource id param should not be called `id`.
//
// 2. the sub-resource, if present, should use `id` if the path
// variable represents an ID.
func ensureIDHierarchyInRequestPath(path string, pathItem *openapi3.PathItem) string {
	segments := strings.Split(path, pathSeparator)
	numSegments := len(segments)

	pathParamTransformationsMap := make(map[string]string)

	updatePathParamNames := func(params openapi3.Parameters) {
		for _, param := range params {
			if param.Value.In != openapi3.ParameterInPath {
				continue
			}

			if transformedName, ok := pathParamTransformationsMap["{"+param.Value.Name+"}"]; ok {
				param.Value.Name = transformedName
			}
		}
	}

	for i, segment := range segments {
		if segment == "" || !strings.Contains(segment, "{") {
			continue
		}

		var transformedParam string

		// Satisfies rule #1.
		if i != numSegments-1 && segment == "id" {
			parentResource := segments[i-1]
			transformedParam = parentResource
			if strings.Contains(parentResource, "_") {
				transformedParam += "_id"
			} else {
				transformedParam += "Id"
			}
		} else if i == numSegments-1 && segment != "id" && strings.Contains(strings.ToLower(segment), "id") {
			// Satisfies rule #2.
			transformedParam = "id"
		}

		if transformedParam == "" {
			continue
		}

		pathParamTransformationsMap[segments[i]] = transformedParam
		segments[i] = "{" + transformedParam + "}"
	}

	if pathItem.Delete != nil && len(pathItem.Delete.Parameters) > 0 {
		updatePathParamNames(pathItem.Delete.Parameters)
	}
	if pathItem.Get != nil && len(pathItem.Get.Parameters) > 0 {
		updatePathParamNames(pathItem.Get.Parameters)
	}
	if pathItem.Patch != nil && len(pathItem.Patch.Parameters) > 0 {
		updatePathParamNames(pathItem.Patch.Parameters)
	}
	if pathItem.Put != nil && len(pathItem.Put.Parameters) > 0 {
		updatePathParamNames(pathItem.Put.Parameters)
	}
	if pathItem.Post != nil && len(pathItem.Post.Parameters) > 0 {
		updatePathParamNames(pathItem.Post.Parameters)
	}

	return strings.Join(segments, pathSeparator)
}
