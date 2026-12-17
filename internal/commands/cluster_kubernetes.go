package commands

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strings"

	"github.com/drblury/hatch/internal/scaffold"
)

var clusterLabel = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)

func clusterName(name string) bool { return clusterLabel.MatchString(name) }

// Only constant read requests and self-access reviews are constructed here.
// Keep kubectl diagnostics out of reports, including any external auth output.
func (o rolloutOptions) kubectl(ctx context.Context, args ...string) (string, error) {
	flags := []string{"--context=" + o.cluster, "--namespace=" + o.namespace, "--request-timeout=8s"}
	cmd := exec.CommandContext(ctx, "kubectl", append(flags, args...)...)
	data, err := cmd.Output()
	if err != nil || len(data) > 1<<20 {
		return "", errors.New("cannot verify the selected Kubernetes context or permission")
	}
	return strings.TrimSpace(string(data)), nil
}

func (o rolloutOptions) namespaceChecks(ctx context.Context, p scaffold.Project, v deployValues, r *rolloutReport) {
	if _, err := exec.LookPath("kubectl"); err != nil {
		r.check("kubernetes.client", false, "", "Install kubectl or select --database-only.")
		return
	}
	phase, err := o.kubectl(ctx, "get", "namespace", o.namespace, "-o", "jsonpath={.status.phase}")
	ok := err == nil && phase == "Active"
	r.check("kubernetes.namespace", ok, "Selected namespace is active.", "Check the context, namespace, credentials and permission to read the namespace.")
	if !ok {
		return
	}
	o.authorized(ctx, r, "deployments.apps")
	if p.WithAPIWeaver || v.Operations.OIDC.ProxyName != "" {
		o.authorized(ctx, r, "services")
	}
	if p.WithAPIWeaver && v.API.Replicas > 1 || len(p.ConsumerTopics()) > 0 && v.Worker.Scaling.Mode == "fixed" && v.Worker.Replicas > 1 {
		o.authorized(ctx, r, "poddisruptionbudgets.policy")
	}
	if v.NetworkPolicy.Enabled {
		o.authorized(ctx, r, "networkpolicies.networking.k8s.io")
	}
	for _, secret := range v.ImagePullSecrets {
		const tmpl = `go-template={{.type}}{{range $key,$value := .data}}{{if $value}} {{$key}}{{end}}{{end}}`
		out, e := o.kubectl(ctx, "get", "secret", secret.Name, "-o", tmpl)
		fields := strings.Fields(out)
		valid := e == nil && len(fields) > 1 && (fields[0] == "kubernetes.io/dockerconfigjson" && slices.Contains(fields[1:], ".dockerconfigjson") || fields[0] == "kubernetes.io/dockercfg" && slices.Contains(fields[1:], ".dockercfg"))
		r.check("kubernetes.imagePullSecret", valid, "Found the registry Secret "+secret.Name+".", "Check the image pull Secret "+secret.Name+", type and required data key in this namespace.")
	}
	kind := "service"
	if o.oidc {
		kind = "service-oidc"
	}
	o.secret(ctx, p, r, kind, v.ExistingSecret)
	if o.oidc {
		o.secret(ctx, p, r, "oidc", v.Operations.OIDC.ExistingSecret)
		o.checkCA(ctx, r, v.Operations.OIDC.CA, false)
	}
	if v.API.TLSSecret != "" {
		o.secretKeys(ctx, r, v.API.TLSSecret, []string{"tls.crt", "tls.key"})
	}
	if v.DatabaseCA != "" {
		o.checkCA(ctx, r, v.DatabaseCA, true)
	}
	if p.LegacyDelivery() || v.Worker.DeliverySecret != "" {
		name := v.Worker.DeliverySecret
		if name == "" {
			name = "hatch-recipient"
		}
		o.secret(ctx, p, r, "recipient", name)
		o.checkCA(ctx, r, v.Worker.DeliveryCA, false)
	}
	for _, recipient := range p.RecipientNames() {
		spec, err := recipientInputs(p, recipient)
		if err != nil {
			r.check("recipient", false, "", "Check named recipient settings.")
			continue
		}
		settings := v.Worker.Recipients[recipient]
		if settings.Secret != "" {
			spec.Name = settings.Secret
		}
		o.secretKeys(ctx, r, spec.Name, spec.Keys)
		o.checkCA(ctx, r, settings.CA, false)
	}
	if v.Worker.Scaling.Mode != "fixed" {
		o.secret(ctx, p, r, "scaler", v.Worker.Scaling.ExistingSecret)
		o.checkKEDA(ctx, r)
	}
}

func (o rolloutOptions) authorized(ctx context.Context, r *rolloutReport, resource string) {
	out, err := o.kubectl(ctx, "auth", "can-i", "create", resource)
	r.check("kubernetes.access", err == nil && out == "yes", "Can create "+resource+".", "Check create permission for "+resource+".")
}

func (o rolloutOptions) secret(ctx context.Context, p scaffold.Project, r *rolloutReport, kind, name string) {
	spec, err := clusterInputs(p, kind)
	if err != nil {
		r.check("kubernetes.secret", false, "", "Check the Secret role and release values.")
		return
	}
	o.secretKeys(ctx, r, name, spec.Keys)
}

func (o rolloutOptions) secretKeys(ctx context.Context, r *rolloutReport, name string, keys []string) {
	if !clusterName(name) {
		r.check("kubernetes.secret", false, "", "Use a valid Secret name in deployment values.")
		return
	}
	// List only names with a nonempty value. No secret value enters Hatch.
	const template = `go-template={{range $key,$value := .data}}{{if $value}}{{$key}}{{"\n"}}{{end}}{{end}}`
	out, err := o.kubectl(ctx, "get", "secret", name, "-o", template)
	found := strings.Fields(out)
	ok := err == nil
	for _, key := range keys {
		ok = ok && slices.Contains(found, key)
	}
	if o.oidc && slices.Contains(keys, "DATABASE_URL") && (slices.Contains(found, traceReader) || slices.Contains(found, traceOperator)) {
		ok = false
	}
	r.check("kubernetes.secret", ok, "Found required keys in "+name+".", "Check key names, nonempty values, role separation and get access for "+name+".")
}

func (o rolloutOptions) checkCA(ctx context.Context, r *rolloutReport, name string, database bool) {
	if name == "" {
		return
	}
	if !clusterName(name) {
		r.check("kubernetes.ca", false, "", "Use a valid CA ConfigMap name.")
		return
	}
	out, err := o.kubectl(ctx, "get", "configmap", name, "-o", `jsonpath={.data.ca\.crt}`)
	ok := err == nil && strings.Contains(out, "-----BEGIN CERTIFICATE-----")
	if database {
		info, statErr := os.Stat(o.ca)
		if statErr != nil || !info.Mode().IsRegular() || info.Size() > 1<<20 {
			ok = false
		} else {
			local, readErr := os.ReadFile(o.ca)
			ok = ok && readErr == nil && bytes.Equal(bytes.TrimSpace(local), []byte(out))
		}
	}
	r.check("kubernetes.ca", ok, "Found the CA in "+name+".", "Check the ca.crt key and trusted contents of "+name+". Use the same database CA as --ca.")
}

func (o rolloutOptions) checkKEDA(ctx context.Context, r *rolloutReport) {
	for _, resource := range []string{"scaledobjects.keda.sh", "triggerauthentications.keda.sh"} {
		status, err := o.kubectl(ctx, "get", "customresourcedefinition", resource, "-o", `jsonpath={.status.conditions[?(@.type=="Established")].status}`)
		r.check("keda.api", err == nil && status == "True", "Found "+resource+".", "Verify "+resource+" is installed and readable, or use fixed replicas.")
		o.authorized(ctx, r, resource)
	}
	status, err := o.kubectl(ctx, "get", "apiservice", "v1beta1.external.metrics.k8s.io", "-o", `jsonpath={.status.conditions[?(@.type=="Available")].status}`)
	r.check("keda.metrics", err == nil && status == "True", "External metrics API is available.", "Check access to the external metrics API and the KEDA installation.")
}
