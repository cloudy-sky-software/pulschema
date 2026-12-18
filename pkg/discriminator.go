package pkg

import (
	"fmt"
	"strings"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/pkg/errors"
	"github.com/pulumi/pulumi/pkg/v3/codegen"
)

type opMappingFn func(typeToken string)

func (o *OpenAPIContext) processDiscriminatedSchema(module string, schema openapi3.Schema, opMapping opMappingFn) error {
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
					return errors.Errorf("title is required for discriminated schema with inline properties")
				}
				resourceName := getSingularNameForResource(ref.Value.Title, o.allowedPluralResources)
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
					return errors.Errorf("title is required for discriminated schema with inline properties")
				}
				resourceName := getSingularNameForResource(ref.Value.Title, o.allowedPluralResources)
				typeToken = fmt.Sprintf("%s:%s:%s", o.Pkg.Name, module, resourceName)
			} else {
				typeToken = getTypeTokenFromSchemaRef(ref.Ref)
			}
			typeTokens.Add(typeToken)
		}
	}

	if !typeTokens.Any() {
		return errors.Errorf("generating type tokens for discriminator")
	}

	for _, t := range typeTokens.SortedValues() {
		opMapping(t)
	}

	return nil
}
