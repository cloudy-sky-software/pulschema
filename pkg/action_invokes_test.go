package pkg

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
)

// TestActionInvokes tests if an OpenAPI with "action" endpoint
// paths for resources are converted to action invokes in the
// Pulumi schema.
func TestActionInvokes(t *testing.T) {
	mustReadTestOpenAPIDoc(t, filepath.Join("testdata", "action_invokes.yml"))

	openAPICtx := &OpenAPIContext{
		Doc:                                   *testOpenAPIDoc,
		Pkg:                                   &testPulumiPkg,
		ProcessMutationOnlyResourcesAsInvokes: new(true),
	}

	openAPICtx.AllowedResourcesWithoutReadEndpoint = []string{"fake-package:fakeresource/v2:FakeResource"}

	csharpNamespaces := map[string]string{
		"": providerNamespace,
	}

	_, _, err := openAPICtx.GatherResourcesFromAPI(csharpNamespaces)
	assert.Nil(t, err)

	t.Run("TestRequestSchemaWithSimpleProp", func(t *testing.T) {
		resourceSpec, ok := testPulumiPkg.Resources["fake-package:fakeresource/v2:FakeResource"]
		assert.Truef(t, ok, "Expected to find a resource called FakeResource: %v", testPulumiPkg.Resources)

		// The property simple_prop would have been converted to the SDK name in camelCase.
		assert.Equal(t, "string", resourceSpec.InputProperties["simpleProp"].Type)
	})

	t.Run("TestHasGetInvoke", func(t *testing.T) {
		funcSpec, ok := testPulumiPkg.Functions["fake-package:simpleresource/v2:getSimpleResource"]
		assert.Truef(t, ok, "Expected to find a function called getSimpleResource: %v", testPulumiPkg.Functions)

		assert.Equal(t, "string", funcSpec.ReturnType.TypeSpec.Type)
	})

	t.Run("TestHasActionInvokeWithoutPathParam", func(t *testing.T) {
		funcSpec, ok := testPulumiPkg.Functions["fake-package:fakeresource/v2:executeFakeResourceSnapshot"]
		assert.Truef(t, ok, "Expected to find a function called executeFakeResourceSnapshot: %v", testPulumiPkg.Functions)

		assert.NotNil(t, funcSpec.ReturnType)
		assert.NotNil(t, funcSpec.ReturnType.ObjectTypeSpec)
		assert.Contains(t, funcSpec.ReturnType.ObjectTypeSpec.Properties, "snapshotId")
	})

	t.Run("TestHasActionInvokeWithPathParam", func(t *testing.T) {
		funcSpec, ok := testPulumiPkg.Functions["fake-package:fakeresource/v2:executeFakeResourceAction"]
		assert.Truef(t, ok, "Expected to find a function called executeFakeResourceAction: %v", testPulumiPkg.Functions)

		assert.NotNil(t, funcSpec.Inputs)
		assert.Contains(t, funcSpec.Inputs.Properties, "id")
		assert.Contains(t, funcSpec.Inputs.Properties, "doIt")
		assert.Contains(t, funcSpec.Inputs.Required, "doIt")
		assert.Contains(t, funcSpec.Inputs.Required, "id")
	})
}
