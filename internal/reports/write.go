// Copyright 2026, Cloudy Sky Software.

package reports

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// Write saves both views of the same conversion in dir.
func (r *ConversionReport) Write(dir string) error {
	if dir == "" {
		dir = "reports"
	}
	if err := os.MkdirAll(dir, 0750); err != nil {
		return err
	}
	err := writeFile(dir, "conversion.json", func(w io.Writer) error {
		encoder := json.NewEncoder(w)
		encoder.SetIndent("", "  ")
		return encoder.Encode(r)
	})
	if err != nil {
		return err
	}
	return writeFile(dir, "conversion.html", r.WriteHTML)
}

// Publish each file only after the full report has been written and closed.
func writeFile(dir, name string, render func(io.Writer) error) error {
	f, err := os.CreateTemp(dir, "."+name+"-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	err = render(f)
	closeErr := f.Close()
	if err != nil {
		return fmt.Errorf("render %s: %w", name, err)
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), filepath.Join(dir, name))
}
