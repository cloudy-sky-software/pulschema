package tests

import (
	"fmt"
	"path/filepath"
	"testing"

	"github.com/cloudy-sky-software/pulschema/pkg"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestInlinePropertiesCollisionWithAllOf(t *testing.T) {
	mustReadTestOpenAPIDoc(t, filepath.Join("testdata", "inline_properties_openapi.yml"))

	openAPICtx := &pkg.OpenAPIContext{
		Doc: *testOpenAPIDoc,
		Pkg: &testPulumiPkg,
	}

	csharpNamespaces := map[string]string{
		"": providerNamespace,
	}

	_, _, err := openAPICtx.GatherResourcesFromAPI(csharpNamespaces)
	assert.Nil(t, err)

	r := testPulumiPkg.Resources[getTypeToken("security/v2", "SecuritySuppression")]
	require.NotNil(t, r)

	// The `MetaProperties` type is created from the inline properties that `SecuritySuppression`
	// resource uses and must exist in the `types` list even though `scans` uses a ref
	// to another meta properties. The `listSecurityScans` invoke function and the
	// `SecuritySuppression` resource are in the same module `security/v2`.
	expectedRefTypeToken := getTypeToken("security/v2", "MetaProperties")
	assert.Equal(t, fmt.Sprintf("#/types/%s", expectedRefTypeToken), r.Properties["meta"].Ref)

	ty, ok := testPulumiPkg.Types[expectedRefTypeToken]
	require.True(t, ok)
	require.NotNil(t, ty)
}
