// Copyright 2026, Cloudy Sky Software.

// Package cli runs the conversion report command.
package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"github.com/getkin/kin-openapi/openapi3"
	pschema "github.com/pulumi/pulumi/pkg/v3/codegen/schema"

	"github.com/cloudy-sky-software/pulschema/internal/reports"
	"github.com/cloudy-sky-software/pulschema/pkg"
)

// Run executes the command and returns its exit code.
func Run(args []string) int {
	flags := flag.NewFlagSet("pulschema", flag.ContinueOnError)
	name := flags.String("package", "provider", "Pulumi package name")
	actions := flags.Bool("actions", false, "convert mutation-only resources to invokes")
	report := flags.String("report", "", "JSON report destination")
	html := flags.String("html", "", "HTML report destination")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	input := flags.Arg(0)
	if flags.NArg() != 1 || *name == "" || (*report == "" && *html == "") || sameFile(*report, *html) || sameFile(input, *report) || sameFile(input, *html) {
		fmt.Fprintln(os.Stderr, "Usage: pulschema -report result.json [-html result.html] [-package name] [-actions] spec.yaml (use distinct files)")
		return 2
	}
	r := reports.NewConversionReport(*name)
	status := 0
	if err := convert(input, r, actions); err != nil {
		fmt.Fprintln(os.Stderr, err)
		r.Errors = append(r.Errors, err.Error())
		status = 1
	}
	if *report != "" {
		b, err := json.MarshalIndent(r, "", "  ")
		if err == nil {
			err = os.WriteFile(*report, append(b, '\n'), 0600)
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			status = 1
		}
	}
	if *html != "" {
		var b bytes.Buffer
		err := r.WriteHTML(&b)
		if err == nil {
			err = os.WriteFile(*html, b.Bytes(), 0600)
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			status = 1
		}
	}
	return status
}

func sameFile(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	x, _ := os.Stat(a)
	y, _ := os.Stat(b)
	pa, _ := filepath.Abs(a)
	pb, _ := filepath.Abs(b)
	return pa == pb || (x != nil && y != nil && os.SameFile(x, y))
}

// The converter uses contract assertions for some unsupported schemas. At
// the CLI boundary turn those failures into diagnostics, never partial flows.
func convert(path string, report *pkg.ConversionReport, actions *bool) (err error) {
	defer func() {
		if v := recover(); v != nil {
			err = fmt.Errorf("conversion failed: %v", v)
		}
	}()
	doc, err := openapi3.NewLoader().LoadFromFile(path)
	if err != nil {
		return err
	}
	if err := doc.Validate(context.Background()); err != nil {
		return err
	}
	if doc.Components == nil {
		doc.Components = &openapi3.Components{}
	}
	spec := &pschema.PackageSpec{
		Name:      report.Package,
		Resources: map[string]pschema.ResourceSpec{},
		Functions: map[string]pschema.FunctionSpec{},
		Types:     map[string]pschema.ComplexTypeSpec{},
	}
	c := pkg.OpenAPIContext{Doc: *doc, Pkg: spec, Report: report, ProcessMutationOnlyResourcesAsInvokes: actions}
	_, _, err = c.GatherResourcesFromAPI(map[string]string{})
	return err
}
