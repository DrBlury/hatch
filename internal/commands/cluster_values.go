package commands

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/drblury/hatch/internal/scaffold"
	"github.com/santhosh-tekuri/jsonschema/v6"
	"gopkg.in/yaml.v3"
)

// The bundled schema is trusted. Never resolve a reference supplied by a
// chart in the working directory, fetch resources or evaluate templates.
var chartSchema = sync.OnceValues(func() (*jsonschema.Schema, error) {
	data, err := scaffold.HelmValuesSchema()
	if err != nil {
		return nil, err
	}
	schema, err := jsonschema.UnmarshalJSON(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	builder := jsonschema.NewCompiler()
	const id = "hatch-values.json"
	if err = builder.AddResource(id, schema); err != nil {
		return nil, err
	}
	return builder.Compile(id)
})

func mergeValues(settings, overlay map[string]any) {
	for k, v := range overlay {
		a, object := settings[k].(map[string]any)
		b, patch := v.(map[string]any)
		if object && patch {
			mergeValues(a, b)
		} else {
			settings[k] = v
		}
	}
}

func readOverlay(file string, settings map[string]any) error {
	info, err := os.Lstat(file)
	if err != nil || !info.Mode().IsRegular() || info.Size() > 1<<20 {
		return errors.New("use a regular Helm values file up to 1 MiB")
	}
	raw, err := os.ReadFile(file)
	if err != nil {
		return errors.New("cannot read Helm values")
	}
	decoder := yaml.NewDecoder(bytes.NewReader(raw))
	var doc yaml.Node
	invalid := errors.New("use a single Helm values mapping with unique keys, without YAML aliases, nulls or custom tags")
	if decoder.Decode(&doc) != nil || len(doc.Content) != 1 || doc.Content[0].Kind != yaml.MappingNode || decoder.Decode(new(yaml.Node)) != io.EOF {
		return invalid
	}
	if !plainValues(doc.Content[0], 0) {
		return invalid
	}
	var values map[string]any
	if doc.Decode(&values) != nil {
		return invalid
	}
	mergeValues(settings, values)
	return nil
}

func plainValues(n *yaml.Node, depth int) bool {
	if depth > 20 || n.Kind == yaml.AliasNode || n.Anchor != "" || n.Style&yaml.TaggedStyle != 0 {
		return false
	}
	switch n.ShortTag() {
	case "!!map", "!!seq", "!!str", "!!bool", "!!int":
	default:
		return false
	}
	for i, child := range n.Content {
		if n.Kind == yaml.MappingNode && i%2 == 0 && child.ShortTag() != "!!str" {
			return false
		}
		if !plainValues(child, depth+1) {
			return false
		}
	}
	return true
}

func readClusterValues(dir, override string) (deployValues, error) {
	var v deployValues
	values := map[string]any{}
	if err := readOverlay(filepath.Join(dir, "deploy", "helm", "values.yaml"), values); err != nil {
		return v, err
	}
	if override != "" {
		if err := readOverlay(override, values); err != nil {
			return v, err
		}
	}
	body, err := json.Marshal(values)
	if err != nil {
		return v, errors.New("invalid Helm values")
	}
	schema, err := chartSchema()
	if err != nil {
		return v, errors.New("cannot compile Hatch's bundled chart schema")
	}
	data, err := jsonschema.UnmarshalJSON(bytes.NewReader(body))
	if err != nil {
		return v, errors.New("invalid Helm values")
	}
	if err = schema.Validate(data); err != nil {
		// The validator's raw error can include supplied data or a mistyped key.
		area := "the top-level values"
		var e *jsonschema.ValidationError
		if errors.As(err, &e) {
			for len(e.Causes) > 0 {
				e = e.Causes[0]
			}
			if len(e.InstanceLocation) > 0 && slices.Contains([]string{"api", "operations", "worker", "connections", "transactions", "image", "networkPolicy", "existingSecret", "databaseCA", "imagePullSecrets"}, e.InstanceLocation[0]) {
				area = e.InstanceLocation[0]
			}
		}
		return v, fmt.Errorf("check %s in the merged Helm values against deploy/helm/values.schema.json", area)
	}
	raw, err := yaml.Marshal(values)
	if err != nil || yaml.Unmarshal(raw, &v) != nil {
		return v, errors.New("cannot read the final deployment values")
	}
	return v, nil
}

func (v deployValues) checkRoles(p scaffold.Project) error {
	w, sso := v.Worker, v.Operations.OIDC
	if w.Scaling.Mode != "fixed" && len(p.ConsumerTopics()) == 0 {
		return errors.New("queue scaling requires a worker input")
	}
	if !p.WithAPIWeaver && len(p.ConsumerTopics()) == 0 {
		return errors.New("add a handler before checking a Kubernetes rollout")
	}
	if !p.WithAPIWeaver && v.API.TLSSecret != "" {
		return errors.New("API TLS requires an HTTP API")
	}
	if w.MaxInterruptions > 0 && p.Operations() != "replay" {
		return errors.New("worker.maxInterruptions requires replay access to review and release a hold")
	}
	if sso.Enabled && p.Operations() == "off" {
		return errors.New("enable operations on this service before selecting OIDC")
	}
	if !sso.Enabled && (sso.CA != "" || sso.ProxyNamespace != "" || sso.ProxyName != "") {
		return errors.New("enable OIDC before configuring the console proxy or trust root")
	}
	if (sso.ProxyNamespace == "") != (sso.ProxyName == "") || sso.ProxyName != "" && !v.NetworkPolicy.Enabled {
		return errors.New("configure both OIDC proxy selectors and enable networkPolicy")
	}
	if !p.LegacyDelivery() && w.DeliverySecret == "" && w.DeliveryCA != "" {
		return errors.New("worker.deliveryCA requires a configured delivery")
	}
	if w.DeliverySecret != "" && len(p.ConsumerTopics()) == 0 {
		return errors.New("a delivery needs a registered worker")
	}
	names := p.RecipientNames()
	for name := range w.Recipients {
		if !slices.Contains(names, name) {
			return errors.New("worker.recipients contains a destination absent from the service")
		}
	}
	secrets := []string{v.ExistingSecret, v.API.TLSSecret}
	for _, pull := range v.ImagePullSecrets {
		secrets = append(secrets, pull.Name)
	}
	if sso.Enabled {
		secrets = append(secrets, sso.ExistingSecret)
	}
	// Reserve the scaler name through a fixed first installation, too.
	secrets = append(secrets, w.Scaling.ExistingSecret)
	if w.DeliverySecret != "" {
		secrets = append(secrets, w.DeliverySecret)
	} else if p.LegacyDelivery() {
		secrets = append(secrets, "hatch-recipient")
	}
	for _, name := range names {
		secret := w.Recipients[name].Secret
		if secret == "" {
			secret = "hatch-recipient-" + name
		}
		secrets = append(secrets, secret)
	}
	for i, secret := range secrets {
		if secret != "" && slices.Contains(secrets[:i], secret) {
			return errors.New("use separate Kubernetes Secrets for image pulls, application access, TLS, scaling, OIDC and each delivery")
		}
	}
	return nil
}

// Check the connection shape to avoid certifying an obsolete scaler query
// or stale recipient mounts after a handler has changed.
func checkHelmInputs(dir string, p scaffold.Project) error {
	expected, err := p.HelmInputs()
	if err != nil {
		return err
	}
	path := filepath.Join(dir, "deploy", "helm", "templates", "_inputs.tpl")
	info, err := os.Lstat(path)
	if err == nil && info.Mode().IsRegular() && info.Size() < 1<<20 {
		actual, err := os.ReadFile(path)
		if err == nil && strings.TrimSpace(strings.ReplaceAll(string(actual), "\r\n", "\n")) == strings.TrimSpace(expected) {
			return nil
		}
	}
	return errors.New("deploy/helm/templates/_inputs.tpl differs from the registered consumers. Review the generated chart and custom routing before rollout")
}
