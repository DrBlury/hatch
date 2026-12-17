//go:build !js || !wasm

package serviceconfig

import (
	"bytes"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/netip"
	"net/url"
	"os"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// OperatorLogin is the validated policy for this service only. The client
// secret and optional private roots come from separate mounted files.
type OperatorLogin struct {
	Service      string          `json:"service"`
	Origin       string          `json:"origin"`
	Issuer       string          `json:"issuer"`
	ClientID     string          `json:"client_id"`
	GroupClaim   string          `json:"group_claim,omitempty"`
	Scopes       []string        `json:"scopes,omitempty"`
	Grants       []OperatorGrant `json:"grants"`
	ClientSecret string          `json:"-" yaml:"-"`
	RootCAs      *x509.CertPool  `json:"-" yaml:"-"`
}

type OperatorGrant struct {
	Service string   `json:"service"`
	Subject string   `json:"subject,omitempty"`
	Group   string   `json:"group"`
	Role    string   `json:"role"`
	Topics  []string `json:"topics"`
}

const (
	maxOIDCPolicy = 60 << 10
	maxOIDCSecret = 4096
)

var errPolicy = errors.New("HATCH_OIDC_CONFIG needs one JSON object with exact, unique policy and grant fields")

// Go's standard JSON decoder also accepts mixed-case aliases and duplicate
// keys. Refuse ambiguous policies before decoding into typed values.
func policyObject(data []byte, keys ...string) (map[string]json.RawMessage, error) {
	d := json.NewDecoder(bytes.NewReader(data))
	if first, err := d.Token(); err != nil || first != json.Delim('{') {
		return nil, errPolicy
	}
	seen := make(map[string]json.RawMessage, len(keys))
	for d.More() {
		key, err := d.Token()
		name, ok := key.(string)
		if err != nil || !ok || !slices.Contains(keys, name) || seen[name] != nil {
			return nil, errPolicy
		}
		var raw json.RawMessage
		if d.Decode(&raw) != nil || string(raw) == "null" {
			return nil, errPolicy
		}
		seen[name] = raw
	}
	if last, err := d.Token(); err != nil || last != json.Delim('}') {
		return nil, errPolicy
	}
	if _, err := d.Token(); err != io.EOF {
		return nil, errPolicy
	}
	return seen, nil
}

func decodeOperatorPolicy(data []byte, p *OperatorLogin) error {
	if len(data) > maxOIDCPolicy || !utf8.Valid(data) {
		return errPolicy
	}
	object, err := policyObject(data, "service", "issuer", "origin", "client_id", "group_claim", "scopes", "grants")
	if err != nil {
		return err
	}
	var grants []json.RawMessage
	if json.Unmarshal(object["grants"], &grants) != nil || len(grants) == 0 {
		return errors.New("HATCH_OIDC_CONFIG requires at least one grant")
	}
	for _, grant := range grants {
		if _, err := policyObject(grant, "service", "subject", "group", "role", "topics"); err != nil {
			return err
		}
	}
	if json.Unmarshal(data, p) != nil {
		return errPolicy
	}
	return nil
}

// ParseOperationsOIDC is also used by hatch cluster --for oidc --check.
// Never put raw JSON, the client secret or provider values into diagnostics.
func ParseOperationsOIDC(data []byte, secret, service, mode string) (*OperatorLogin, error) {
	var cfg OperatorLogin
	if err := decodeOperatorPolicy(data, &cfg); err != nil {
		return nil, err
	}
	if mode != "read" && mode != "replay" {
		return nil, errors.New("enable --operations read or replay before using OIDC")
	}
	if cfg.Service != service || !operatorID(service, 128) || service == "*" {
		return nil, errors.New("OIDC service must equal the generated project name")
	}
	if !httpsEndpoint(cfg.Origin, true) {
		return nil, errors.New("OIDC origin needs the lowercase HTTPS browser origin without a path, trailing slash or default port")
	}
	if !httpsEndpoint(cfg.Issuer, false) {
		return nil, errors.New("OIDC issuer needs its exact HTTPS URL without credentials, query or fragment")
	}
	if !operatorID(cfg.ClientID, 256) {
		return nil, errors.New("supply the OIDC client_id for a confidential web client")
	}
	if !operatorID(secret, maxOIDCSecret) || secret == cfg.ClientID || secret == cfg.Service || secret == cfg.Origin || secret == cfg.Issuer {
		return nil, errors.New("supply a dedicated HATCH_OIDC_CLIENT_SECRET with no whitespace")
	}
	if cfg.GroupClaim == "" {
		cfg.GroupClaim = "groups"
	}
	if !operatorID(cfg.GroupClaim, 256) || cfg.GroupClaim == secret || slices.Contains([]string{"aud", "iss", "azp", "sub", "nonce", "name", "email", "preferred_username", "scope"}, cfg.GroupClaim) {
		return nil, errors.New("use a provider-managed OIDC group_claim")
	}
	for _, scope := range cfg.Scopes {
		if !operatorID(scope, 256) || scope == secret || scope == "openid" || scope == "offline_access" || strings.ContainsAny(scope, "\\\"") {
			return nil, errors.New("OIDC scopes must contain additional scope names only. Omit openid and offline_access")
		}
	}
	for i, g := range cfg.Grants {
		if err := g.validate(service, mode, secret); err != nil {
			return nil, fmt.Errorf("OIDC grant %d: %w", i+1, err)
		}
	}
	cfg.ClientSecret = secret
	return &cfg, nil
}

func operatorID(s string, max int) bool {
	return s != "" && len(s) <= max && strings.IndexFunc(s, func(r rune) bool { return r < 33 || r > 126 }) < 0
}

func httpsEndpoint(raw string, origin bool) bool {
	if !operatorID(raw, 1024) || !strings.HasPrefix(raw, "https://") || strings.ContainsAny(raw, "?#\\") {
		return false
	}
	u, err := url.Parse(raw)
	if err != nil || u.User != nil || !ValidOrigins("https://"+u.Host) {
		return false
	}
	host := u.Hostname()
	addr, err := netip.ParseAddr(host)
	if err != nil {
		if len(host) > 253 {
			return false
		}
		for label := range strings.SplitSeq(host, ".") {
			if label == "" || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
				return false
			}
		}
	}
	if !origin {
		return true
	}
	// Browsers normalize host case, IP addresses and the HTTPS default port
	// before sending Origin. Require that exact form for same-origin checks.
	port := u.Port()
	return raw == "https://"+u.Host && host == strings.ToLower(host) && (!addr.IsValid() || addr.String() == host) &&
		port != "443" && !strings.HasPrefix(port, "0")
}

func (g OperatorGrant) validate(service, mode, secret string) error {
	if g.Service != service {
		return errors.New("use the generated service name on every grant")
	}
	if g.Role != "read" && (g.Role != "replay" || mode != "replay") {
		return errors.New("use read, or replay only for a service generated with --operations replay")
	}
	if (g.Subject == "") == (g.Group == "") || g.Subject != "" && !operatorID(g.Subject, 255) ||
		len(g.Group) > 256 || strings.TrimSpace(g.Group) != g.Group || strings.IndexFunc(g.Group, unicode.IsControl) >= 0 ||
		strings.ContainsRune(g.Group, utf8.RuneError) || g.Group == secret || g.Subject == secret {
		return errors.New("select exactly one subject or provider-managed group")
	}
	if len(g.Topics) == 0 {
		return errors.New("name at least one physical topic")
	}
	for _, topic := range g.Topics {
		if !operatorID(topic, 256) || topic == secret || strings.Contains(topic, "*") && (topic != "*" || len(g.Topics) != 1) {
			return errors.New("use exact topic names or one explicit * for all topics")
		}
	}
	return nil
}

// OperationsLogin reads only explicitly mounted files. ValidateFile and
// FromValues never open a credential path supplied by a project.
func (c *Config) OperationsLogin() (*OperatorLogin, error) {
	f := c.operators
	if f == nil {
		return nil, nil
	}
	config, err := operatorFile(f.config, maxOIDCPolicy)
	if err != nil {
		return nil, errors.New("check HATCH_OIDC_CONFIG_FILE, expected a readable policy up to 60 KiB")
	}
	raw, err := operatorFile(f.secret, maxOIDCSecret+2)
	if err != nil {
		return nil, errors.New("check HATCH_OIDC_CLIENT_SECRET_FILE, expected a readable client secret")
	}
	secret := strings.TrimSuffix(strings.TrimSuffix(string(raw), "\n"), "\r")
	if secret != "" && (secret == c.APIToken || secret == c.Value("PROTOFLOW_OPERATIONS_READ_TOKEN", "") || secret == c.Value("PROTOFLOW_OPERATIONS_TOKEN", "")) {
		return nil, errors.New("use separate credentials for OIDC, the application and operator access")
	}
	login, err := ParseOperationsOIDC(config, secret, f.service, f.role)
	if err != nil {
		return nil, err
	}
	if f.ca != "" {
		roots := x509.NewCertPool()
		bundle, err := operatorFile(f.ca, 1<<20)
		if err != nil || bytes.Contains(bundle, []byte("PRIVATE KEY")) || !roots.AppendCertsFromPEM(bundle) {
			return nil, errors.New("HATCH_OIDC_CA_FILE must be a readable PEM trust bundle without private keys")
		}
		login.RootCAs = roots
	}
	return login, nil
}

// Kubernetes projected volumes use symlinks. Follow to a regular file and
// verify that it has not changed between inspection and opening.
func operatorFile(path string, limit int64) ([]byte, error) {
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > limit {
		return nil, errors.New("invalid operator file")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	opened, err := f.Stat()
	if err != nil || !os.SameFile(info, opened) {
		return nil, errors.New("operator file changed")
	}
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil || int64(len(data)) > limit {
		return nil, errors.New("invalid operator file size")
	}
	return data, nil
}
