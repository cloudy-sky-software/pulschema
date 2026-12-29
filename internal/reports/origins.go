// Copyright 2026, Cloudy Sky Software.

package reports

import (
	"cmp"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/getkin/kin-openapi/openapi3"
	pschema "github.com/pulumi/pulumi/pkg/v3/codegen/schema"
)

// TypeOrigin lists distinct observed sources, not a guessed canonical owner.
type TypeOrigin struct {
	Token   string   `json:"token"`
	Sources []Origin `json:"sources"`
}

type Origin struct {
	Kind     string `json:"kind"`
	Location string `json:"location,omitempty"`
}

// Origins tracks schema identities before conversion mutates the document.
// The converter copies SchemaRef values but keeps their Value pointers.
type Origins struct {
	locations map[*openapi3.Schema][]string
	tokens    map[string]map[Origin]bool
}

func pointer(path, key string) string {
	return path + "/" + strings.ReplaceAll(strings.ReplaceAll(key, "~", "~0"), "/", "~1")
}

func IndexOrigins(doc *openapi3.T) *Origins {
	o := &Origins{locations: map[*openapi3.Schema][]string{}, tokens: map[string]map[Origin]bool{}}
	active := map[*openapi3.Schema]bool{}
	var schema func(string, *openapi3.SchemaRef)
	schema = func(path string, ref *openapi3.SchemaRef) {
		// Do not descend through a reference: the defining location is indexed
		// separately, not under every place that consumes the schema.
		if ref == nil || ref.Ref != "" || ref.Value == nil || active[ref.Value] {
			return
		}
		s := ref.Value
		active[s] = true
		defer delete(active, s)
		o.locations[s] = append(o.locations[s], path)
		for k, v := range s.Properties {
			schema(pointer(path+"/properties", k), v)
		}
		schema(path+"/items", s.Items)
		schema(path+"/additionalProperties", s.AdditionalProperties.Schema)
		for key, children := range map[string]openapi3.SchemaRefs{"oneOf": s.OneOf, "allOf": s.AllOf, "anyOf": s.AnyOf} {
			for i, child := range children {
				schema(path+"/"+key+"/"+strconv.Itoa(i), child)
			}
		}
	}
	content := func(path string, c openapi3.Content) {
		for mime, m := range c {
			if m != nil {
				schema(pointer(path+"/content", mime)+"/schema", m.Schema)
			}
		}
	}
	param := func(path string, p *openapi3.ParameterRef) {
		if p != nil && p.Ref == "" && p.Value != nil {
			schema(path+"/schema", p.Value.Schema)
		}
	}
	params := func(path string, list openapi3.Parameters) {
		for i, p := range list {
			param(path+"/parameters/"+strconv.Itoa(i), p)
		}
	}
	request := func(path string, r *openapi3.RequestBodyRef) {
		if r != nil && r.Ref == "" && r.Value != nil {
			content(path, r.Value.Content)
		}
	}
	response := func(path string, r *openapi3.ResponseRef) {
		if r != nil && r.Ref == "" && r.Value != nil {
			content(path, r.Value.Content)
		}
	}
	if c := doc.Components; c != nil {
		for k, v := range c.Schemas {
			schema(pointer("#/components/schemas", k), v)
		}
		for k, v := range c.Parameters {
			param(pointer("#/components/parameters", k), v)
		}
		for k, v := range c.RequestBodies {
			request(pointer("#/components/requestBodies", k), v)
		}
		for k, v := range c.Responses {
			response(pointer("#/components/responses", k), v)
		}
	}
	for path, item := range doc.Paths.Map() {
		if item == nil || item.Ref != "" {
			continue
		}
		base := pointer("#/paths", path)
		params(base, item.Parameters)
		for method, op := range item.Operations() {
			p := base + "/" + strings.ToLower(method)
			params(p, op.Parameters)
			request(p+"/requestBody", op.RequestBody)
			if op.Responses != nil {
				for status, r := range op.Responses.Map() {
					response(pointer(p+"/responses", status), r)
				}
			}
		}
	}
	return o
}

func (o *Origins) add(token string, origin Origin) {
	if o.tokens[token] == nil {
		o.tokens[token] = map[Origin]bool{}
	}
	o.tokens[token][origin] = true
}

func (o *Origins) Observe(token string, ref openapi3.SchemaRef) {
	if o == nil {
		return
	}
	if ref.Ref != "" {
		kind := "ref"
		if name, ok := strings.CutPrefix(ref.Ref, "#/components/schemas/"); ok && name != "" && !strings.Contains(name, "/") {
			kind = "component"
		}
		o.add(token, Origin{kind, ref.Ref})
		return
	}
	paths := o.locations[ref.Value]
	if len(paths) == 0 {
		o.add(token, Origin{Kind: "unknown"})
	}
	for _, path := range paths {
		o.add(token, Origin{"inline", path})
	}
}

func (o *Origins) Generated(token string) {
	if o != nil {
		o.add(token, Origin{Kind: "generated"})
	}
}

func (o *Origins) Rename(from, to string) {
	if o != nil && from != to {
		for origin := range o.tokens[from] {
			o.add(to, origin)
		}
		delete(o.tokens, from)
	}
}

func (o *Origins) Forget(token string) {
	if o != nil {
		delete(o.tokens, token)
	}
}

// Only list surviving tokens, including types without any known source.
func (o *Origins) Final(types map[string]pschema.ComplexTypeSpec) []TypeOrigin {
	result := make([]TypeOrigin, 0, len(types))
	for _, token := range slices.Sorted(maps.Keys(types)) {
		sources := slices.SortedFunc(maps.Keys(o.tokens[token]), func(a, b Origin) int { return cmp.Or(cmp.Compare(a.Kind, b.Kind), cmp.Compare(a.Location, b.Location)) })
		if len(sources) == 0 {
			sources = []Origin{{Kind: "unknown"}}
		}
		result = append(result, TypeOrigin{token, sources})
	}
	return result
}
