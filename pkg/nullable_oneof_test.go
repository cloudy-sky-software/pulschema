package pkg

import (
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/pulumi/pulumi/pkg/v3/codegen"
	pschema "github.com/pulumi/pulumi/pkg/v3/codegen/schema"
	"github.com/stretchr/testify/require"
)

// Only propertyTypeSpec exposes the ownership flag used by allOf cleanup.
func TestNullableOneOfTypeOwnership(t *testing.T) {
	ctx := resourceContext{
		pkg:          &pschema.PackageSpec{Name: packageName, Types: map[string]pschema.ComplexTypeSpec{}},
		mod:          "servers",
		visitedTypes: codegen.NewStringSet(),
	}
	ref := openapi3.SchemaRef{Value: &openapi3.Schema{OneOf: openapi3.SchemaRefs{
		{Ref: componentsSchemaRefPrefix + "Volume", Value: openapi3.NewObjectSchema()},
		{Value: &openapi3.Schema{Type: &openapi3.Types{openapi3.TypeNull}}},
	}}}

	_, added, err := ctx.propertyTypeSpec("newVolume", ref)
	require.NoError(t, err)
	require.True(t, added)
	_, added, err = ctx.propertyTypeSpec("backupVolume", ref)
	require.NoError(t, err)
	require.False(t, added, "allOf cleanup must not delete a previously registered type")
}
