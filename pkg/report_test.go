// Copyright 2026, Cloudy Sky Software.

package pkg

import (
	"bytes"
	"os/exec"
	"regexp"
	"strings"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
	pschema "github.com/pulumi/pulumi/pkg/v3/codegen/schema"
	"github.com/stretchr/testify/require"
)

func TestConversionMappings(t *testing.T) {
	doc, err := openapi3.NewLoader().LoadFromFile("testdata/query_params_openapi.yml")
	require.NoError(t, err)
	doc.Paths.Value("/v1/things").Head = &openapi3.Operation{OperationID: "headThings"}
	spec := &pschema.PackageSpec{Name: "cloud", Resources: map[string]pschema.ResourceSpec{}, Functions: map[string]pschema.FunctionSpec{}, Types: map[string]pschema.ComplexTypeSpec{}}
	report := &ConversionReport{}
	c := OpenAPIContext{Doc: *doc, Pkg: spec, Report: report}
	_, _, err = c.GatherResourcesFromAPI(map[string]string{})
	require.NoError(t, err)
	ops := map[string]OperationReport{}
	for _, op := range report.Operations {
		ops[op.OperationID] = op
		for _, out := range op.Outputs {
			if out.Kind == "resource" {
				require.Contains(t, spec.Resources, out.Token)
			} else {
				require.Contains(t, spec.Functions, out.Token)
			}
			for _, token := range out.Types {
				require.Contains(t, spec.Types, token)
			}
		}
	}
	t.Run("SankeyPaths", func(t *testing.T) { checkSankeyPaths(t, report) })
	require.Len(t, ops, 9)
	require.Equal(t, "skipped", ops["headThings"].Status)
	require.Empty(t, ops["headThings"].Outputs)
	const prefix = "cloud:things/v1:"
	get := ops["getThing"].Outputs
	require.Len(t, get, 2)
	require.Equal(t, ConversionOutput{"resource", prefix + "Thing", []string{prefix + "ThingQueryParams", prefix + "ThingReadQueryParams"}}, get[0])
	require.Equal(t, prefix+"getThing", get[1].Token)
	require.Contains(t, get[1].Types, prefix+"Thing")
	require.Contains(t, ops["listThings"].Outputs[0].Types, prefix+"Thing")
	for _, op := range ops {
		if op.Method == "PUT" {
			require.Len(t, op.Outputs, 1)
			require.Contains(t, op.Outputs[0].Types, "cloud:gizmos/v1:GizmoCreateQueryParams")
			require.Contains(t, op.Outputs[0].Types, "cloud:gizmos/v1:GizmoPutQueryParams")
		}
	}
}

func TestRecursiveTypeEdges(t *testing.T) {
	ref := pschema.TypeSpec{Ref: "#/types/shared"}
	c := OpenAPIContext{Pkg: &pschema.PackageSpec{Types: map[string]pschema.ComplexTypeSpec{
		"shared": {ObjectTypeSpec: pschema.ObjectTypeSpec{Properties: map[string]pschema.PropertySpec{"self": {TypeSpec: ref}}}},
	}}}
	w := c.newTypeWalker()
	w.visit(pschema.TypeSpec{Items: &pschema.TypeSpec{AdditionalProperties: &pschema.TypeSpec{OneOf: []pschema.TypeSpec{ref, ref, {Ref: "#/types/removed"}}}}})
	require.Equal(t, map[string]bool{"shared": true}, w.seen)
}

func TestReportHTML(t *testing.T) {
	const attack = `</script><img src=x onerror=alert(1)>`
	r := NewConversionReport(attack)
	r.Operations = []OperationReport{{Path: attack, Outputs: []ConversionOutput{}}}
	render := func() string {
		var b bytes.Buffer
		require.NoError(t, r.WriteHTML(&b))
		html := b.String()
		require.NotContains(t, html, attack)
		require.Contains(t, html, `\u003c/script\u003e`)
		require.Contains(t, html, `integrity="sha384-`)
		require.Contains(t, html, `crossorigin="anonymous"`)
		require.Contains(t, html, `type:'sankey'`)
		nonce := regexp.MustCompile(`script-src 'nonce-([^']+)'`).FindStringSubmatch(html)
		require.Len(t, nonce, 2)
		require.Equal(t, 2, bytes.Count(b.Bytes(), []byte(`nonce="`+nonce[1]+`"`)))
		return nonce[1]
	}
	require.NotEqual(t, render(), render())
}

func TestReportExclusions(t *testing.T) {
	doc, err := openapi3.NewLoader().LoadFromFile("testdata/action_invokes.yml")
	require.NoError(t, err)
	spec := &pschema.PackageSpec{Name: "cloud"}
	c := OpenAPIContext{Doc: *doc, Pkg: spec, Report: &ConversionReport{}, ExcludedPaths: doc.Paths.InMatchingOrder()}
	_, _, err = c.GatherResourcesFromAPI(map[string]string{})
	require.NoError(t, err)
	require.Len(t, c.Report.Operations, 4)
	for _, op := range c.Report.Operations {
		require.Equal(t, "excluded", op.Status)
		require.NotEmpty(t, op.Reason)
		require.Empty(t, op.Outputs)
	}
}

// Exercise the actual chart builder without a browser or a CDN dependency.
func checkSankeyPaths(t *testing.T, r *ConversionReport) {
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("Node.js is required to run the embedded chart script")
	}
	var b bytes.Buffer
	require.NoError(t, r.WriteHTML(&b))
	_, script, ok := strings.Cut(b.String(), "const operations = ")
	require.True(t, ok)
	builder, _, ok := strings.Cut(script, "const el =")
	require.True(t, ok)
	cmd := exec.Command("node")
	cmd.Stdin = strings.NewReader("const operations = " + builder + `
 const assert = require('node:assert/strict');
 for (const page of [operations, operations.filter(op => op.method === 'GET')]) {
   const {nodes, links} = sankeyData(page);
   const next = node => links.filter(e => e.source === node.id).map(e => nodes.get(e.target));
   for (const op of page) {
     const start = [...nodes.values()].find(n => n.name === op.method+' '+op.path);
     const outputs = start ? next(start) : [];
     assert.equal(outputs.length, op.outputs.length);
     for (const expected of op.outputs) {
       const output = outputs.find(n => n.query === expected.token);
       assert.deepEqual(next(output).map(n => n.name).sort(), expected.types);
     }
   }
 }
 `)
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, string(out))
}
