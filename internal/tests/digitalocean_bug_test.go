package tests

import (
	"fmt"
	"path/filepath"
	"testing"

	"github.com/cloudy-sky-software/pulschema/pkg"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDigitalOceanBug(t *testing.T) {
	mustReadTestOpenAPIDoc(t, filepath.Join("testdata", "digitalocean_bug_openapi.yml"))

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

	expectedRefTypeToken := getTypeToken("security/v2", "MetaProperties")
	assert.Equal(t, fmt.Sprintf("#/types/%s", expectedRefTypeToken), r.Properties["meta"].Ref)

	ty, ok := testPulumiPkg.Types[expectedRefTypeToken]
	require.True(t, ok)
	require.NotNil(t, ty)
}
