// Copyright 2026, Cloudy Sky Software.

// Package reports maps completed conversions to JSON and HTML diagnostics.
package reports

import (
	"cmp"
	"maps"
	"net/http"
	"slices"
	"strings"

	"github.com/getkin/kin-openapi/openapi3"
	pschema "github.com/pulumi/pulumi/pkg/v3/codegen/schema"

	"github.com/cloudy-sky-software/pulschema/internal/diagnostics"
)

// ConversionReport describes one completed GatherResourcesFromAPI run.
type ConversionReport struct {
	Version     int               `json:"version"`
	Package     string            `json:"package"`
	Operations  []OperationReport `json:"operations"`
	Types       []TypeOrigin      `json:"types"`
	Diagnostics []Diagnostic      `json:"diagnostics"`
	Errors      []string          `json:"errors"`
}

type Diagnostic struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

type OperationReport struct {
	Method      string             `json:"method"`
	Path        string             `json:"path"`
	OperationID string             `json:"operationId"`
	Status      string             `json:"status"`
	Reason      string             `json:"reason,omitempty"`
	Outputs     []ConversionOutput `json:"outputs"`
}

// ConversionOutput keeps type edges attached to the specific resource or invoke.
type ConversionOutput struct {
	Kind  string   `json:"kind"`
	Token string   `json:"token"`
	Types []string `json:"types"`
}

func NewConversionReport(name string) *ConversionReport {
	return &ConversionReport{Version: 1, Types: []TypeOrigin{}, Package: name, Operations: []OperationReport{}, Diagnostics: []Diagnostic{}, Errors: []string{}}
}

// Sink collects events without changing the version 1 report format.
func Sink(r *ConversionReport) func(diagnostics.Event) {
	return func(event diagnostics.Event) {
		r.Diagnostics = append(r.Diagnostics, Diagnostic{Code: event.Code, Message: event.Message})
	}
}

// Source contains the final schema and endpoint assignments, independent of
// the converter's mutable state and provider metadata format.
type Source struct {
	Paths         *openapi3.Paths
	Pkg           *pschema.PackageSpec
	ShouldExclude func(method, path string) bool
	QueryWrappers map[string]bool
	Mappings      map[string][]Endpoint
}

// Endpoint identifies a CRUD role on one generated token.
type Endpoint struct {
	Path   *string
	Method string
	Role   string
}

// Finish joins final CRUD metadata (including rewritten actions) to schema
// entries. Metadata alone may describe a resource that was never emitted.
func (o *Source) Finish(r *ConversionReport) {
	byEndpoint := map[string]*OperationReport{}
	for _, path := range slices.Sorted(maps.Keys(o.Paths.Map())) {
		operations := o.Paths.Value(path).Operations()
		for _, method := range slices.Sorted(maps.Keys(operations)) {
			op := &OperationReport{
				Method: method, Path: path, OperationID: operations[method].OperationID,
				Outputs: []ConversionOutput{}, Status: "skipped",
			}
			switch method {
			case http.MethodGet, http.MethodPut, http.MethodPost, http.MethodPatch, http.MethodDelete:
				op.Reason = "No final resource or invoke mapped to this operation"
				if o.ShouldExclude(method, path) {
					op.Status = "excluded"
					op.Reason = "Matched an exclusion rule"
				}
			default:
				op.Reason = "Unsupported HTTP method"
			}
			byEndpoint[method+" "+path] = op
		}
	}
	for _, token := range slices.Sorted(maps.Keys(o.Mappings)) {
		o.mapOutputs(token, byEndpoint)
	}
	for _, key := range slices.Sorted(maps.Keys(byEndpoint)) {
		r.Operations = append(r.Operations, *byEndpoint[key])
	}
	slices.SortFunc(r.Diagnostics, func(a, b Diagnostic) int {
		return cmp.Or(cmp.Compare(a.Code, b.Code), cmp.Compare(a.Message, b.Message))
	})
}

func (o *Source) mapOutputs(token string, byEndpoint map[string]*OperationReport) {
	// PUT may fill both C and P. Merge its query parameter branches.
	roles := map[*OperationReport][]string{}
	for _, slot := range o.Mappings[token] {
		if slot.Path != nil {
			if op := byEndpoint[slot.Method+" "+*slot.Path]; op != nil {
				roles[op] = append(roles[op], slot.Role)
			}
		}
	}
	for op, role := range roles {
		if res, ok := o.Pkg.Resources[token]; ok {
			t := o.newTypeWalker()
			t.properties(res.InputProperties, role)
			t.properties(res.Properties, role)
			op.add("resource", token, t)
		}
		if fn, ok := o.Pkg.Functions[token]; ok {
			t := o.newTypeWalker()
			if fn.Inputs != nil {
				t.properties(fn.Inputs.Properties, nil)
			}
			if out := fn.ReturnType; out != nil {
				if out.ObjectTypeSpec != nil {
					t.properties(out.ObjectTypeSpec.Properties, nil)
				}
				if out.TypeSpec != nil {
					t.visit(*out.TypeSpec)
				}
			}
			op.add("invoke", token, t)
		}
	}
}

func (op *OperationReport) add(kind, token string, t *typeWalker) {
	op.Status = "converted"
	op.Reason = ""
	types := slices.AppendSeq([]string{}, maps.Keys(t.seen))
	slices.Sort(types)
	op.Outputs = append(op.Outputs, ConversionOutput{kind, token, types})
}

// Follow local references per output, not globally: shared and recursive types
// must appear once for each consumer, regardless of generation order.
type typeWalker struct {
	ctx  *Source
	seen map[string]bool
}

func (o *Source) newTypeWalker() *typeWalker { return &typeWalker{o, map[string]bool{}} }

func (t *typeWalker) properties(props map[string]pschema.PropertySpec, roles []string) {
	for name, p := range props {
		if name == "queryParams" && roles != nil {
			token := strings.TrimPrefix(p.Ref, "#/types/")
			if wrapper, ok := t.ctx.Pkg.Types[token]; ok && t.ctx.QueryWrappers[token] {
				t.seen[token] = true
				for _, role := range roles {
					t.visit(wrapper.Properties[role].TypeSpec)
				}
				continue
			}
		}
		t.visit(p.TypeSpec)
	}
}

func (t *typeWalker) visit(s pschema.TypeSpec) {
	if token, ok := strings.CutPrefix(s.Ref, "#/types/"); ok && !t.seen[token] {
		if typ, exists := t.ctx.Pkg.Types[token]; exists {
			t.seen[token] = true
			t.properties(typ.Properties, nil)
		}
	}
	if s.Items != nil {
		t.visit(*s.Items)
	}
	if s.AdditionalProperties != nil {
		t.visit(*s.AdditionalProperties)
	}
	for _, choice := range s.OneOf {
		t.visit(choice)
	}
}
