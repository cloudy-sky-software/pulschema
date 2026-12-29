// Copyright 2026, Cloudy Sky Software.

package reports_test

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
	pschema "github.com/pulumi/pulumi/pkg/v3/codegen/schema"
	"github.com/stretchr/testify/require"

	"github.com/cloudy-sky-software/pulschema/internal/reports"
	"github.com/cloudy-sky-software/pulschema/pkg"
	"github.com/cloudy-sky-software/pulschema/pkg/exclusions"
)

const (
	testPackageName = "cloud"
	inlineKind      = "inline"
)

func TestConversionMappings(t *testing.T) {
	doc, err := openapi3.NewLoader().LoadFromFile("../../pkg/testdata/query_params_openapi.yml")
	require.NoError(t, err)
	doc.Paths.Value("/v1/things").Head = &openapi3.Operation{OperationID: "headThings"}
	spec := &pschema.PackageSpec{Name: testPackageName, Resources: map[string]pschema.ResourceSpec{}, Functions: map[string]pschema.FunctionSpec{}, Types: map[string]pschema.ComplexTypeSpec{}}
	report := &pkg.ConversionReport{}
	c := pkg.OpenAPIContext{Doc: *doc, Pkg: spec, Report: report, ReportOutputDir: t.TempDir()}
	_, _, err = c.GatherResourcesFromAPI(map[string]string{})
	require.NoError(t, err)
	ops := map[string]reports.OperationReport{}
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
	origins := originsByToken(report)
	require.Len(t, origins, len(spec.Types))
	require.Equal(t, []reports.Origin{{Kind: "component", Location: "#/components/schemas/thing"}}, origins[prefix+"Thing"])
	require.Equal(t, []reports.Origin{{Kind: "generated"}}, origins[prefix+"ThingQueryParams"])
	require.Equal(t, []reports.Origin{{Kind: inlineKind, Location: "#/paths/~1v1~1things/get/parameters/1/schema"}}, origins[prefix+"ListThingsQueryParamsSort"])
	get := ops["getThing"].Outputs
	require.Len(t, get, 2)
	require.Equal(t, reports.ConversionOutput{"resource", prefix + "Thing", []string{prefix + "ThingQueryParams", prefix + "ThingReadQueryParams"}}, get[0])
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

func TestReportHTML(t *testing.T) {
	const attack = `</script><img src=x onerror=alert(1)>`
	r := reports.NewConversionReport(attack)
	r.Diagnostics = []reports.Diagnostic{{Code: attack, Level: "warning", Message: attack}}
	r.Types = []reports.TypeOrigin{{Token: attack, Sources: []reports.Origin{{Kind: inlineKind, Location: attack}}}}
	r.Operations = []reports.OperationReport{{Path: attack, Outputs: []reports.ConversionOutput{}}}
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
	doc, err := openapi3.NewLoader().LoadFromFile("../../pkg/testdata/action_invokes.yml")
	require.NoError(t, err)
	spec := &pschema.PackageSpec{Name: testPackageName}
	c := pkg.OpenAPIContext{Doc: *doc, Pkg: spec, ReportOutputDir: t.TempDir(), ExcludedPaths: doc.Paths.InMatchingOrder()}
	_, _, err = c.GatherResourcesFromAPI(map[string]string{})
	require.NoError(t, err)
	require.Len(t, c.Report.Operations, 4)
	require.Len(t, c.Report.Diagnostics, 5)
	first := c.Report.Diagnostics[0]
	require.Equal(t, "exclusionRules", first.Code)
	require.EqualValues(t, 1, first.Verbosity)
	for _, event := range c.Report.Diagnostics[1:] {
		require.Equal(t, "excludeOperation", event.Code)
		require.Equal(t, "debug", event.Level)
		require.EqualValues(t, 2, event.Verbosity)
	}
	for _, op := range c.Report.Operations {
		require.Equal(t, "excluded", op.Status)
		require.NotEmpty(t, op.Reason)
		require.Empty(t, op.Outputs)
	}
}

// Exercise the actual chart builder without a browser or a CDN dependency.
func checkSankeyPaths(t *testing.T, r *pkg.ConversionReport) {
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
   const expected = page.flatMap(op=>op.outputs.map(out=>[out.kind,out.token,op.method+' '+op.path]));
   const actual = links.map(link=>{
     const from = nodes.get(link.source), to = nodes.get(link.target);
     assert.equal(from.depth, 0);
     assert.equal(to.depth, 1);
     return [from.kind, from.name, to.name];
   });
   assert.deepEqual(actual.sort(), expected.sort());
   assert.equal(nodes.size, new Set(links.flatMap(l=>[l.source,l.target])).size);
   assert.equal([...nodes.values()].filter(n=>n.name==='cloud:things/v1:Thing').length,1);
 }
 `)
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, string(out))
}

func TestProviderReportFiles(t *testing.T) {
	doc, err := openapi3.NewLoader().LoadFromFile("../../pkg/testdata/action_invokes.yml")
	require.NoError(t, err)
	t.Chdir(t.TempDir())
	spec := &pschema.PackageSpec{Name: "sample", Resources: map[string]pschema.ResourceSpec{}, Functions: map[string]pschema.FunctionSpec{}, Types: map[string]pschema.ComplexTypeSpec{}}
	ctx := pkg.OpenAPIContext{Doc: *doc, Pkg: spec, ProcessMutationOnlyResourcesAsInvokes: new(true)}
	read := func(dir string) string {
		t.Helper()
		b, err := os.ReadFile(filepath.Join(dir, "conversion.json"))
		require.NoError(t, err)
		var report pkg.ConversionReport
		require.NoError(t, json.Unmarshal(b, &report))
		require.Equal(t, ctx.Report, &report)
		html, err := os.ReadFile(filepath.Join(dir, "conversion.html"))
		require.NoError(t, err)
		return string(html)
	}
	_, _, err = ctx.GatherResourcesFromAPI(map[string]string{})
	require.NoError(t, err)
	const action = "sample:fakeresource/v2:executeFakeResourceAction"
	require.Contains(t, read("reports"), action)
	require.Empty(t, ctx.Report.Errors)
	require.Len(t, ctx.Report.Operations, 4)
	require.NotEmpty(t, ctx.Report.Diagnostics)
	require.Equal(t, "actionInvoke", ctx.Report.Diagnostics[len(ctx.Report.Diagnostics)-1].Code)
	require.Equal(t, action, ctx.Report.Operations[3].Outputs[0].Token)
	require.Equal(t, "invoke", ctx.Report.Operations[3].Outputs[0].Kind)

	ctx.ReportOutputDir = filepath.Join("build", "nested")
	ctx.ExcludedPaths = doc.Paths.InMatchingOrder()
	_, _, err = ctx.GatherResourcesFromAPI(map[string]string{})
	require.NoError(t, err)
	require.Contains(t, read(ctx.ReportOutputDir), "excluded")
	require.Equal(t, "excluded", ctx.Report.Operations[0].Status)

	ctx.Exclusions = []exclusions.Exclusion{{PathPattern: "[", PatternType: exclusions.PatternTypeRegex}}
	_, _, err = ctx.GatherResourcesFromAPI(map[string]string{})
	require.Error(t, err)
	require.Contains(t, read(ctx.ReportOutputDir), "failed to initialize exclusion evaluator")
	require.Empty(t, ctx.Report.Operations)
	require.NotEmpty(t, ctx.Report.Errors)

	ctx.Exclusions = nil
	ctx.ReportOutputDir = filepath.Join("reports", "conversion.json")
	_, _, err = ctx.GatherResourcesFromAPI(map[string]string{})
	require.ErrorContains(t, err, "writing conversion report")
}

func TestReportSinkResetsBetweenConversions(t *testing.T) {
	ctx := pkg.OpenAPIContext{ReportOutputDir: t.TempDir(), ProcessMutationOnlyResourcesAsInvokes: new(true)}
	for i := 0; i < 2; i++ {
		doc, err := openapi3.NewLoader().LoadFromFile("../../pkg/testdata/action_invokes.yml")
		require.NoError(t, err)
		// Include a report-only note alongside the action logs.
		doc.Paths.Value("/v2/simpleResource").Get.Responses = openapi3.NewResponses()
		ctx.Doc = *doc
		ctx.Pkg = &pschema.PackageSpec{
			Name: "sample", Resources: map[string]pschema.ResourceSpec{},
			Functions: map[string]pschema.FunctionSpec{}, Types: map[string]pschema.ComplexTypeSpec{},
		}
		_, _, err = ctx.GatherResourcesFromAPI(map[string]string{})
		require.NoError(t, err)
		counts := map[string]int{}
		for _, d := range ctx.Report.Diagnostics {
			counts[d.Code]++
		}
		require.Equal(t, 3, counts["actionInvoke"])
		require.Equal(t, 1, counts["emptyResponse"])
		require.Equal(t, 1, counts["actionScan"])
		require.Equal(t, 4, counts["processPath"])
	}
}

func originsByToken(r *pkg.ConversionReport) map[string][]reports.Origin {
	result := map[string][]reports.Origin{}
	for _, typ := range r.Types {
		result[typ.Token] = typ.Sources
	}
	return result
}

func TestInlineOriginsAndCollisions(t *testing.T) {
	doc, err := openapi3.NewLoader().LoadFromFile("../../internal/tests/testdata/inline_properties_openapi.yml")
	require.NoError(t, err)
	spec := &pschema.PackageSpec{Name: testPackageName, Resources: map[string]pschema.ResourceSpec{}, Functions: map[string]pschema.FunctionSpec{}, Types: map[string]pschema.ComplexTypeSpec{"cloud:index:Existing": {}}}
	ctx := pkg.OpenAPIContext{Doc: *doc, Pkg: spec, ReportOutputDir: t.TempDir()}
	_, _, err = ctx.GatherResourcesFromAPI(map[string]string{})
	require.NoError(t, err)
	origins := originsByToken(ctx.Report)
	require.Len(t, origins, len(spec.Types))
	const prefix = "cloud:security/v2:"
	require.Equal(t, []reports.Origin{{Kind: "unknown"}}, origins["cloud:index:Existing"])
	require.Equal(t, []reports.Origin{{Kind: "component", Location: "#/components/schemas/meta_properties"}, {Kind: inlineKind, Location: "#/components/schemas/suppressed_resource_root/properties/meta"}}, origins[prefix+"MetaProperties"])
	require.Equal(t, []reports.Origin{{Kind: inlineKind, Location: "#/components/schemas/page_links/properties/pages"}}, origins[prefix+"PageLinksPagesProperties"])
	require.Equal(t, []reports.Origin{{Kind: inlineKind, Location: "#/components/responses/scans/content/application~1json/schema"}}, origins[prefix+"ListSecurityScansItems"])
	require.NotContains(t, origins, prefix+"ListSecurityScans")
}

func TestGeneratorLogOrder(t *testing.T) {
	doc, err := openapi3.NewLoader().LoadFromFile("../../internal/tests/testdata/inline_properties_openapi.yml")
	require.NoError(t, err)
	ctx := pkg.OpenAPIContext{Doc: *doc, ReportOutputDir: t.TempDir(), Pkg: &pschema.PackageSpec{
		Name: testPackageName, Resources: map[string]pschema.ResourceSpec{}, Functions: map[string]pschema.FunctionSpec{}, Types: map[string]pschema.ComplexTypeSpec{},
	}}
	_, _, err = ctx.GatherResourcesFromAPI(map[string]string{})
	require.NoError(t, err)
	data, err := os.ReadFile(filepath.Join(ctx.ReportOutputDir, "conversion.json"))
	require.NoError(t, err)
	var result pkg.ConversionReport
	require.NoError(t, json.Unmarshal(data, &result))
	var codes []string
	html, err := os.ReadFile(filepath.Join(ctx.ReportOutputDir, "conversion.html"))
	require.NoError(t, err)
	remaining := string(html)
	for _, event := range result.Diagnostics {
		codes = append(codes, event.Code)
		var found bool
		_, remaining, found = strings.Cut(remaining, `<code class="message">`+event.Message+`</code>`)
		require.True(t, found, "HTML missing or reordered: %s", event.Message)
	}
	// Naming runs twice for the list operation; keep both events, but do not
	// double-log the warning or the synthetic types removed during conversion.
	const title = "resourceTitle"
	const removed = "deleteSyntheticType"
	require.Equal(t, []string{"processPath", title, "processPath", "parentPath", title, title, "saveEnum", "invalidAllOf", removed, removed, removed}, codes)
	require.Equal(t, "warning", result.Diagnostics[7].Level)
	require.EqualValues(t, 4, result.Diagnostics[8].Verbosity)
}
