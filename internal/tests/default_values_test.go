package tests

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/getkin/kin-openapi/openapi3"

	"github.com/cloudy-sky-software/pulschema/pkg"
)

func TestDefaultValues(t *testing.T) {
	mustReadTestOpenAPIDoc(t, filepath.Join("testdata", "default_values.yml"))

	openAPICtx := &pkg.OpenAPIContext{
		Doc: *testOpenAPIDoc,
		Pkg: &testPulumiPkg,
	}

	csharpNamespaces := map[string]string{
		"": providerNamespace,
	}

	_, _, err := openAPICtx.GatherResourcesFromAPI(csharpNamespaces)
	assert.Nil(t, err)

	resourceSpec, ok := testPulumiPkg.Resources["fake-package:fakeresource/v2:FakeResource"]
	assert.Truef(t, ok, "Expected to find a resource called FakeResource: %v", testPulumiPkg.Resources)

	// integerProp's type should NOT have a default value in the
	// Pulumi schema spec because it's too large for int32, which
	// is what Pulumi supports at the time of this writing.
	integerProp := resourceSpec.InputProperties["integerProp"]
	assert.Equal(t, openapi3.TypeInteger, integerProp.Type)
	assert.Nil(t, integerProp.Default)

	boolProp := resourceSpec.InputProperties["boolProp"]
	assert.Equal(t, openapi3.TypeBoolean, boolProp.Type)
	assert.Equal(t, true, boolProp.Default)

	// The output prop `anotherProp` should have a default value
	// since its integer value is well within the max for an
	// int32.
	anotherIntProp := resourceSpec.Properties["anotherIntegerProp"]
	assert.Equal(t, openapi3.TypeInteger, anotherIntProp.Type)
	assert.Equal(t, float64(2), anotherIntProp.Default)

}
