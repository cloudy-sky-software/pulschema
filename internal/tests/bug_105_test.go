package tests

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/cloudy-sky-software/pulschema/pkg"
)

// Test to ensure resources with discriminated request body types
// are generated with unique resource names if there is a collision.
func TestBug104(t *testing.T) {
	mustReadTestOpenAPIDoc(t, filepath.Join("testdata", "bug_105_openapi.yml"))

	openAPICtx := &pkg.OpenAPIContext{
		Doc: *testOpenAPIDoc,
		Pkg: &testPulumiPkg,
	}

	csharpNamespaces := map[string]string{
		"": providerNamespace,
	}

	providerMetadata, _, err := openAPICtx.GatherResourcesFromAPI(csharpNamespaces)
	assert.Nil(t, err)
	assert.NotNil(t, providerMetadata)

	_, ok := testPulumiPkg.Resources["fake-package:droplets/v2:DropletAction"]
	assert.False(t, ok, "Resource DropletAction should not exist")
}
