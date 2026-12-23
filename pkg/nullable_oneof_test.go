package pkg

import (
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/pulumi/pulumi/pkg/v3/codegen"
	pschema "github.com/pulumi/pulumi/pkg/v3/codegen/schema"
	"github.com/stretchr/testify/require"
)

func TestNullableOneOf(t *testing.T) {
	ctx := resourceContext{
		pkg:          &pschema.PackageSpec{Name: packageName, Types: map[string]pschema.ComplexTypeSpec{}},
		mod:          "servers",
		visitedTypes: codegen.NewStringSet(),
	}
	null := &openapi3.SchemaRef{Value: &openapi3.Schema{Type: &openapi3.Types{openapi3.TypeNull}}}
	volume := &openapi3.SchemaRef{
		Ref:   componentsSchemaRefPrefix + "Volume",
		Value: openapi3.NewObjectSchema().WithProperty("name", openapi3.NewStringSchema()),
	}
	oneOf := func(refs ...*openapi3.SchemaRef) openapi3.SchemaRef {
		return openapi3.SchemaRef{Value: &openapi3.Schema{OneOf: refs}}
	}

	got, added, err := ctx.propertyTypeSpec("newVolume", oneOf(volume, null))
	require.NoError(t, err)
	require.True(t, added)
	require.Equal(t, &pschema.TypeSpec{Ref: "#/types/fake-package:servers:Volume"}, got)

	reused, added, err := ctx.propertyTypeSpec("newVolume", oneOf(null, volume))
	require.NoError(t, err)
	require.False(t, added)
	require.Equal(t, got, reused)

	composed := &openapi3.SchemaRef{Value: &openapi3.Schema{AllOf: openapi3.SchemaRefs{volume}}}
	got, _, err = ctx.propertyTypeSpec("storage", oneOf(composed, null))
	require.NoError(t, err)
	require.Equal(t, "#/types/fake-package:servers:Storage", got.Ref)
	require.Contains(t, ctx.pkg.Types["fake-package:servers:Storage"].Properties, "name")
	require.Contains(t, ctx.pkg.Types, "fake-package:servers:Volume")

	text := &openapi3.SchemaRef{Value: openapi3.NewStringSchema()}
	got, _, err = ctx.propertyTypeSpec("storage", oneOf(text, null, volume))
	require.NoError(t, err)
	require.Equal(t, []pschema.TypeSpec{{Type: openapi3.TypeString}, *reused}, got.OneOf)

	_, _, err = ctx.propertyTypeSpec("storage", oneOf(null))
	require.ErrorContains(t, err, "no non-null alternatives")
}
