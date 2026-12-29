// Copyright 2026, Cloudy Sky Software.

// Command pulschema reports actual OpenAPI conversions.
package main

import (
	"os"

	"github.com/cloudy-sky-software/pulschema/internal/reports/cli"
)

func main() { os.Exit(cli.Run(os.Args[1:])) }
