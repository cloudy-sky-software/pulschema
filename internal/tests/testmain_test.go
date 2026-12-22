package tests

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/stretchr/testify/assert"

	pschema "github.com/pulumi/pulumi/pkg/v3/codegen/schema"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/contract"
)

const (
	packageName       = "fake-package"
	providerNamespace = "Provider"
	languageCSharp    = "csharp"
)

var testOpenAPIDocBytes []byte
var testOpenAPIDoc *openapi3.T

func TestMain(m *testing.M) {
	m.Run()
}

func rawMessage(v interface{}) pschema.RawMessage {
	var out bytes.Buffer
	encoder := json.NewEncoder(&out)
	encoder.SetEscapeHTML(false)
	err := encoder.Encode(v)
	contract.Assertf(err == nil, "failed to serialize message to JSON")
	return out.Bytes()
}

var testPulumiPkg = pschema.PackageSpec{
	Name:        packageName,
	Description: "A Pulumi package for creating and managing FakeCloud resources.",
	DisplayName: "FakePackage",
	License:     "Apache-2.0",
	Keywords: []string{
		"pulumi",
		packageName,
		"category/cloud",
		"kind/native",
	},
	Homepage:   "https://cloudysky.software",
	Publisher:  "Cloudy Sky Software",
	Repository: "https://github.com/cloudy-sky-software/pulumi-fakecloud",

	Config: pschema.ConfigSpec{
		Variables: map[string]pschema.PropertySpec{
			"apiKey": {
				Description: "The API key",
				TypeSpec:    pschema.TypeSpec{Type: openapi3.TypeString},
				Language: map[string]pschema.RawMessage{
					languageCSharp: rawMessage(map[string]interface{}{
						"propertyName": "ApiKey",
					}),
				},
				Secret: true,
			},
		},
	},

	Provider: &pschema.ResourceSpec{
		ObjectTypeSpec: pschema.ObjectTypeSpec{
			Description: "The provider type for the FakeCloud package.",
			Type:        openapi3.TypeObject,
		},
		InputProperties: map[string]pschema.PropertySpec{
			"apiKey": {
				DefaultInfo: &pschema.DefaultSpec{
					Environment: []string{
						"FAKECLOUD_APIKEY",
					},
				},
				Description: "The FakeCloud API key.",
				TypeSpec:    pschema.TypeSpec{Type: openapi3.TypeString},
				Language: map[string]pschema.RawMessage{
					languageCSharp: rawMessage(map[string]interface{}{
						"propertyName": "ApiKey",
					}),
				},
				Secret: true,
			},
		},
	},

	PluginDownloadURL: "github://api.github.com/cloudy-sky-software/pulumi-fake-cloud",
	Types:             map[string]pschema.ComplexTypeSpec{},
	Resources:         map[string]pschema.ResourceSpec{},
	Functions:         map[string]pschema.FunctionSpec{},
	Language:          map[string]pschema.RawMessage{},
}

func mustReadTestOpenAPIDoc(t *testing.T, path string) {
	t.Helper()

	assert.NotEmpty(t, path, "Path to an OpenAPI spec file is required")

	b, err := os.ReadFile(path)
	if err != nil {
		fmt.Println("Failed reading openapi.yml:")
		panic(err)
	}

	testOpenAPIDocBytes = b

	doc, err := openapi3.NewLoader().LoadFromData(testOpenAPIDocBytes)
	if err != nil {
		fmt.Println("Failed to load openapi.yml:")
		panic(err)
	}

	ctx := context.Background()

	if err := doc.Validate(ctx, openapi3.DisableExamplesValidation()); err != nil {
		fmt.Println("OpenAPI spec failed validation:")
		panic(err)
	}

	testOpenAPIDoc = doc
}

func getTypeToken(mod, resource string) string {
	return fmt.Sprintf("%s:%s:%s", packageName, mod, resource)
}
