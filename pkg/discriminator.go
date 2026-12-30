package pkg

import (
	"fmt"
	"strings"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/pkg/errors"
	"github.com/pulumi/pulumi/pkg/v3/codegen"
)

// getTypeTokensFromTypeUnions returns Pulumi resource type tokens from discriminator mappings,
// oneOf and anyOf definitions.
func (o *OpenAPIContext) getTypeTokensFromTypeUnions(module string, schema openapi3.Schema) ([]string, error) {
	typeTokens := codegen.NewStringSet()

	getTypeTokenFromSchemaRef := func(ref string) string {
		schemaName := strings.TrimPrefix(ref, componentsSchemaRefPrefix)
		dResource := o.Doc.Components.Schemas[schemaName]
		resourceName := getResourceTitleFromRequestSchema(schemaName, dResource)
		return fmt.Sprintf("%s:%s:%s", o.Pkg.Name, module, resourceName)
	}

	hasExplicitTypeMappings := len(schema.Discriminator.Mapping) > 0

	for _, ref := range schema.Discriminator.Mapping {
		typeToken := getTypeTokenFromSchemaRef(ref.Ref)
		typeTokens.Add(typeToken)
	}

	if !hasExplicitTypeMappings && len(schema.OneOf) > 0 {
		for _, ref := range schema.OneOf {
			var typeToken string
			if ref.Ref == "" {
				if ref.Value.Title == "" {
					return nil, errors.Errorf("title is required for discriminated schema with inline properties")
				}
				resourceName := getSingularNameForResource(ref.Value.Title, o.allowedPluralResources, o.singularConverter)
				typeToken = fmt.Sprintf("%s:%s:%s", o.Pkg.Name, module, resourceName)
			} else {
				typeToken = getTypeTokenFromSchemaRef(ref.Ref)
			}
			typeTokens.Add(typeToken)
		}
	}

	if !hasExplicitTypeMappings && len(schema.AnyOf) > 0 {
		for _, ref := range schema.AnyOf {
			var typeToken string
			if ref.Ref == "" {
				if ref.Value.Title == "" {
					return nil, errors.Errorf("title is required for discriminated schema with inline properties")
				}
				resourceName := getSingularNameForResource(ref.Value.Title, o.allowedPluralResources, o.singularConverter)
				typeToken = fmt.Sprintf("%s:%s:%s", o.Pkg.Name, module, resourceName)
			} else {
				typeToken = getTypeTokenFromSchemaRef(ref.Ref)
			}
			typeTokens.Add(typeToken)
		}
	}

	if !typeTokens.Any() {
		return nil, errors.Errorf("generating type tokens for discriminator")
	}

	return typeTokens.SortedValues(), nil
}
