// Copyright 2026, Cloudy Sky Software.

package reports

import (
	"testing"

	pschema "github.com/pulumi/pulumi/pkg/v3/codegen/schema"
	"github.com/stretchr/testify/require"
)

func TestRecursiveTypeEdges(t *testing.T) {
	ref := pschema.TypeSpec{Ref: "#/types/shared"}
	c := Source{Pkg: &pschema.PackageSpec{Types: map[string]pschema.ComplexTypeSpec{
		"shared": {ObjectTypeSpec: pschema.ObjectTypeSpec{Properties: map[string]pschema.PropertySpec{"self": {TypeSpec: ref}}}},
	}}}
	w := c.newTypeWalker()
	w.visit(pschema.TypeSpec{Items: &pschema.TypeSpec{AdditionalProperties: &pschema.TypeSpec{OneOf: []pschema.TypeSpec{ref, ref, {Ref: "#/types/removed"}}}}})
	require.Equal(t, map[string]bool{"shared": true}, w.seen)
}
