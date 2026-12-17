package scaffold

import (
	"bytes"
	"io/fs"
	"strings"
	"text/template"
)

const deployGuide = "deploy/README.md"
const helmInputs = "deploy/helm/templates/_inputs.tpl"

// Keep Helm expressions intact. This renderer only expands the service's
// compile-time choices. Operators own values and secrets at install time.
func (p Project) helmFiles(out Files) error {
	const prefix = "templates/helm/"
	return fs.WalkDir(templates, "templates/helm", func(file string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		name := strings.TrimPrefix(file, prefix)
		src, err := templates.ReadFile(file)
		if err != nil {
			return err
		}
		t, err := template.New(name).Delims("[[", "]]").Option("missingkey=error").Parse(string(src))
		if err != nil {
			return err
		}
		var data bytes.Buffer
		if err = t.Execute(&data, p); err != nil {
			return err
		}
		return out.create("deploy/helm/"+name, data.Bytes())
	})
}

// HelmValuesSchema is the trusted chart schema shipped with Hatch.
func HelmValuesSchema() ([]byte, error) {
	return templates.ReadFile("templates/helm/values.schema.json")
}

// HelmInputs returns the generated consumers, scaler and recipient bindings.
func (p Project) HelmInputs() (string, error) {
	out := Files{}
	err := p.helmFiles(out)
	return string(out[helmInputs]), err
}

// ClusterSecretKeys excludes Compose-only administration passwords. API keys
// are injected only into the API pods.
func (p Project) ClusterSecretKeys() []string {
	keys := []string{"DATABASE_URL"}
	for _, secret := range p.Secrets() {
		apiOnly := secret.Key == "HATCH_API_TOKEN" || p.WithAPIWeaver && secret.Key == "PROTOFLOW_OPERATIONS_TOKEN"
		if secret.Rotatable && !apiOnly {
			keys = append(keys, secret.Key)
		}
	}
	if p.HasKV() {
		keys = append(keys, "KV_URL")
	}
	if p.Tool("mailpit") {
		keys = append(keys, "SMTP_ADDRESS")
	}
	if p.Tool("s3") {
		keys = append(keys, "S3_ENDPOINT", "S3_BUCKET", "S3_REGION", "S3_ACCESS_KEY", "S3_SECRET_KEY")
	}
	return keys
}
