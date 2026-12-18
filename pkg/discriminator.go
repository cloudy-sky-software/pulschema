package pkg

import (
	"fmt"
	"strings"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/pulumi/pulumi/pkg/v3/codegen"
)

type opMappingFn func(typeToken string)

func (o *OpenAPIContext) processDiscriminatedSchema(module string, schema openapi3.Schema, opMapping opMappingFn) {
	schemaNames := codegen.NewStringSet()

	for _, ref := range schema.Discriminator.Mapping {
		schemaName := strings.TrimPrefix(ref.Ref, componentsSchemaRefPrefix)
		schemaNames.Add(schemaName)
	}

	if len(schema.OneOf) > 0 {
		for _, ref := range schema.OneOf {
			schemaName := strings.TrimPrefix(ref.Ref, componentsSchemaRefPrefix)
			schemaNames.Add(schemaName)
		}
	}

	if len(schema.AnyOf) > 0 {
		for _, ref := range schema.AnyOf {
			schemaName := strings.TrimPrefix(ref.Ref, componentsSchemaRefPrefix)
			schemaNames.Add(schemaName)
		}
	}

	for _, n := range schemaNames.SortedValues() {
		dResource := o.Doc.Components.Schemas[n]
		resourceName := getResourceTitleFromRequestSchema(n, dResource)
		typeToken := fmt.Sprintf("%s:%s:%s", o.Pkg.Name, module, resourceName)
		opMapping(typeToken)
	}
}
