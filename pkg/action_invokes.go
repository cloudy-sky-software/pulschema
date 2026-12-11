package pkg

import (
	"fmt"
	"slices"
	"strings"

	"github.com/golang/glog"
	pschema "github.com/pulumi/pulumi/pkg/v3/codegen/schema"
)

// processActionInvokes looks through the resource
// metadata map to find any type tokens that only
// have a single entry in them. Such type tokens
// will be converted to "action" invokes.
func (o *OpenAPIContext) processActionInvokes() {
	pulTypToks := make([]string, 0)
	for tok, m := range o.resourceCRUDMap {
		// If the read endpoint is set, skip it.
		// The type token might already be a
		// GET-based invoke.
		if m.R != nil {
			continue
		}

		// If the provider requests to allows this resource type token
		// to be a valid "resource" without a read endpoint, then skip
		// it.
		if slices.Contains(o.AllowedResourcesWithoutReadEndpoint, tok) {
			continue
		}

		// TODO: The endpoint might have path params that need to be
		// collected and added to the required inputs slice since
		// a resource doesn't require path params as inputs
		// when the path param refers to its own ID but
		// the action invoke is an atomic operation which
		// needs the ID as an input.
		switch {
		case m.C != nil && m.U == nil && m.D == nil && m.P == nil:
			fallthrough
		case m.C == nil && m.U != nil && m.D == nil && m.P == nil:
			fallthrough
		case m.C == nil && m.U == nil && m.D != nil && m.P == nil:
			fallthrough
		case m.C == nil && m.U == nil && m.D == nil && m.P != nil:
			pulTypToks = append(pulTypToks, tok)
		}
	}

	if len(pulTypToks) > 0 {
		glog.Infof("Found mutation-only resource type tokens to convert to invokes: %v", pulTypToks)
	}

	// Convert the type token from a Resource to an invoke.
	// This involves converting the resource spec in the schema
	// to a function spec and also replacing the CRUD metadata
	// for it with the new token name.
	//
	// The token name format for "action" invokes should be:
	// <package>:<module>:execute<ExistingResourceName>
	for _, originalTypTok := range pulTypToks {
		r := o.Pkg.Resources[originalTypTok]

		fSpec := pschema.FunctionSpec{
			Description: r.Description,
			Inputs: &pschema.ObjectTypeSpec{
				Properties: r.InputProperties,
				Required:   r.RequiredInputs,
			},
			ReturnType: &pschema.ReturnTypeSpec{
				ObjectTypeSpec: &pschema.ObjectTypeSpec{
					Properties: r.Properties,
					Required:   r.Required,
				},
			},
		}

		parts := strings.Split(originalTypTok, ":")
		// The last part of the type token is the resource name.
		actionInvokeTypTok := fmt.Sprintf("%s:%s:execute%s", parts[0], parts[1], parts[2])
		glog.Infof("Converting mutation-only resource %s to action invoke %s", originalTypTok, actionInvokeTypTok)

		o.Pkg.Functions[actionInvokeTypTok] = fSpec
		// Copy the metadata map to the new type token.
		o.resourceCRUDMap[actionInvokeTypTok] = o.resourceCRUDMap[originalTypTok]

		// Delete the original type token from both the Pulumi schema spec
		// and the metadata map.
		delete(o.resourceCRUDMap, originalTypTok)
		delete(o.Pkg.Resources, originalTypTok)
	}
}
