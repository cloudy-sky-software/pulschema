// Copyright 2026, Cloudy Sky Software.

package reports

import (
	"crypto/rand"
	_ "embed"
	"encoding/base64"
	"html/template"
	"io"
)

//go:embed report.html
var reportHTML string
var reportTemplate = template.Must(template.New("conversion").Parse(reportHTML))

// WriteHTML renders this conversion without rerunning the generator.
func (r *ConversionReport) WriteHTML(w io.Writer) error {
	nonce := make([]byte, 18)
	if _, err := rand.Read(nonce); err != nil {
		return err
	}
	return reportTemplate.Execute(w, struct {
		*ConversionReport
		Nonce string
	}{r, base64.RawStdEncoding.EncodeToString(nonce)})
}
