package pkg

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestToSdkName(t *testing.T) {
	assert.Equal(t, "stringProp", ToSdkName("string_prop"))
	assert.Equal(t, "stringProp", ToSdkName("string.prop"))
	assert.Equal(t, "stringPropProp", ToSdkName("string.prop.prop"))
	assert.Equal(t, "stringProp", ToSdkName("string-prop"))
}

func TestStartsWithNumber(t *testing.T) {
	assert.True(t, startsWithNumber("1_var"))
	assert.True(t, startsWithNumber("1var"))
	assert.False(t, startsWithNumber("var"))
	assert.False(t, startsWithNumber("var1_var"))
}

func TestGetSingularNameForResource(t *testing.T) {
	t.Run("DoesNotModifyAllowedPluralResourceNames", func(t *testing.T) {
		resources := defaultAllowedPluralResourceNames
		for _, r := range resources {
			assert.Equal(t, r, getSingularNameForResource(r, defaultAllowedPluralResourceNames, DefaultSingularConverter))
		}
	})

	t.Run("WordsThatWillEndWithAVowelIfTrimmed", func(t *testing.T) {
		sandboxesNoun := "Sandboxes"
		sandboxNoun := "Sandbox"
		machinesNoun := "Machines"
		machineNoun := "Machine"

		allowedPluralResources := []string{kubernetesNoun}
		pluralResourcesToHandle := []string{machinesNoun, sandboxesNoun}
		resources := map[string]string{kubernetesNoun: kubernetesNoun, sandboxesNoun: sandboxNoun, machinesNoun: machineNoun}
		for original, renamed := range resources {
			assert.Equal(t, renamed, getSingularNameForResource(original, allowedPluralResources, func(s string) string {
				if slices.Contains(pluralResourcesToHandle, s) {
					return resources[s]
				}
				return DefaultSingularConverter(s)
			}))
		}
	})

	t.Run("KeepsOldBehaviorForWordsEndingWithEs", func(t *testing.T) {
		n := getSingularNameForResource("Volumes", nil, DefaultSingularConverter)
		assert.Equal(t, "Volume", n)
	})
}
