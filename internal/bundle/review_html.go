package bundle

import (
	"bytes"
	_ "embed"
	"html/template"
)

//go:embed review.html
var reviewPage string

var reviewTemplate = template.Must(template.New("review").Parse(reviewPage))

// HTML produces a self-contained, script-free copy of the complete displayed
// report. Identifiers come from checked but untrusted documents. Keep them in
// escaped text contexts and never include a ZIP path or session URL.
func (r Comparison) HTML() (string, error) {
	var buf bytes.Buffer
	if err := reviewTemplate.Execute(&buf, r); err != nil {
		return "", err
	}
	return buf.String(), nil
}
