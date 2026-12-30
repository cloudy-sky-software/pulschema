package pkg

import (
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
	sandboxesNoun := "Sandboxes"
	sandboxNoun := "Sandbox"

	t.Run("DoesNotModifyAllowedPluralResourceNames", func(t *testing.T) {
		resources := defaultAllowedPluralResourceNames
		for _, r := range resources {
			assert.Equal(t, r, getSingularNameForResource(r, defaultAllowedPluralResourceNames, defaultSingularConverter))
		}
	})

	t.Run("WordsThatWillEndWithAVowelIfTrimmed", func(t *testing.T) {
		allowedPluralResources := []string{kubernetesNoun}
		resources := map[string]string{kubernetesNoun: kubernetesNoun, sandboxesNoun: sandboxNoun, "Machines": "Machine", "Volumes": "Volume"}
		for original, renamed := range resources {
			assert.Equal(t, renamed, getSingularNameForResource(original, allowedPluralResources, func(s string) string {
				if s == sandboxesNoun {
					return sandboxNoun
				}
				return defaultSingularConverter(s)
			}))
		}
	})
}
