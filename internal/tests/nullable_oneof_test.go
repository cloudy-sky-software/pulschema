package tests

import (
	"path/filepath"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/stretchr/testify/require"

	pschema "github.com/pulumi/pulumi/pkg/v3/codegen/schema"

	pulschemaPkg "github.com/cloudy-sky-software/pulschema/pkg"
)

func nullableOneOfContext(t *testing.T) *pulschemaPkg.OpenAPIContext {
	t.Helper()
	mustReadTestOpenAPIDoc(t, filepath.Join("testdata", "nullable_oneof_openapi.yml"))
	pkg := testPulumiPkg
	pkg.Types = map[string]pschema.ComplexTypeSpec{}
	pkg.Resources = map[string]pschema.ResourceSpec{}
	pkg.Functions = map[string]pschema.FunctionSpec{}
	return &pulschemaPkg.OpenAPIContext{Doc: *testOpenAPIDoc, Pkg: &pkg}
}

func TestNullableOneOf(t *testing.T) {
	ctx := nullableOneOfContext(t)
	_, _, err := ctx.GatherResourcesFromAPI(map[string]string{"": providerNamespace})
	require.NoError(t, err)
	require.Len(t, ctx.Pkg.Resources, 1)
	for _, server := range ctx.Pkg.Resources {
		inputs := server.InputProperties
		volume := inputs["newVolume"].TypeSpec
		require.NotEmpty(t, volume.Ref)
		require.Empty(t, volume.OneOf)
		require.Equal(t, volume, inputs["backupVolume"].TypeSpec)
		require.Contains(t, typeFromRef(t, ctx.Pkg, volume.Ref).Properties, "name")

		storage := inputs["storage"].TypeSpec
		require.Empty(t, storage.OneOf)
		require.Contains(t, typeFromRef(t, ctx.Pkg, storage.Ref).Properties, "name")
		require.Equal(t, []pschema.TypeSpec{{Type: "string"}, volume}, inputs["source"].OneOf)
	}
}

func TestNullOnlyOneOf(t *testing.T) {
	ctx := nullableOneOfContext(t)
	// A response map propagates conversion errors through the public API.
	values := openapi3.NewObjectSchema()
	values.AdditionalProperties.Schema = &openapi3.SchemaRef{Value: &openapi3.Schema{
		OneOf: openapi3.SchemaRefs{{Value: &openapi3.Schema{Type: &openapi3.Types{openapi3.TypeNull}}}},
	}}
	ctx.Doc.Components.Schemas["Server"].Value.WithProperty("values", values)
	_, _, err := ctx.GatherResourcesFromAPI(map[string]string{"": providerNamespace})
	require.ErrorContains(t, err, "no non-null alternatives")
}
