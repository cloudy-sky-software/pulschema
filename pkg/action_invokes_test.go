package pkg

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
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

	metadata, _, err := openAPICtx.GatherResourcesFromAPI(csharpNamespaces)
	require.NoError(t, err)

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

		require.NotNil(t, funcSpec.Inputs)
		assert.Equal(t, "The ID to pass to this action.", funcSpec.Inputs.Properties["id"].Description)
		assert.Equal(t, "string", funcSpec.Inputs.Properties["parentId"].Type)
		assert.Equal(t, "parentId", metadata.PathParamNameMap["parent_id"])
		assert.Contains(t, funcSpec.Inputs.Properties, "doIt")
		assert.Contains(t, funcSpec.Inputs.Required, "doIt")
		assert.Contains(t, funcSpec.Inputs.Required, "id")
		assert.Contains(t, funcSpec.Inputs.Required, "parentId")
	})

	t.Run("TestHasBodylessDeleteInvokeWithPathParam", func(t *testing.T) {
		const token = "fake-package:fakeresource/v2:executeFakeResourceSnapshotItem"
		funcSpec, ok := testPulumiPkg.Functions[token]
		require.True(t, ok)
		require.NotNil(t, funcSpec.Inputs)
		assert.Equal(t, "string", funcSpec.Inputs.Properties["snapshotId"].Type)
		assert.Equal(t, []string{"snapshotId"}, funcSpec.Inputs.Required)
		path := "/v2/fakeResource/snapshot/{snapshot_id}"
		assert.Equal(t, &CRUDOperationsMap{D: &path}, metadata.ResourceCRUDMap[token])
	})
}
