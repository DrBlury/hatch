package serviceconfig

import (
	"crypto/rand"
	"encoding/json"
	"encoding/pem"
	"maps"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const operatorExample = `{"service":"shipping","origin":"https://ops.example.com","issuer":"https://id.example.com/team","client_id":"ops-console","group_claim":"teams","scopes":["groups"],"grants":[{"service":"shipping","group":"on call","role":"read","topics":["orders"]}]}`

func TestOperatorPolicy(t *testing.T) {
	secret := rand.Text()
	valid, err := ParseOperationsOIDC([]byte(operatorExample), secret, "shipping", "read")
	if err != nil || valid.Grants[0].Group != "on call" || valid.Service != "shipping" || valid.ClientSecret != secret {
		t.Fatal("valid team policy was not retained")
	}
	raw, err := json.Marshal(valid)
	if err != nil || strings.Contains(string(raw), secret) {
		t.Fatal("exposed the client secret")
	}
	replay := strings.ReplaceAll(operatorExample, `"role":"read"`, `"role":"replay"`)
	replay = strings.ReplaceAll(replay, `"group":"on call"`, `"subject":"00u17"`)
	if _, err := ParseOperationsOIDC([]byte(replay), secret, "shipping", "replay"); err != nil {
		t.Fatal(err)
	}
	if _, err := ParseOperationsOIDC([]byte(replay), secret, "shipping", "read"); err == nil {
		t.Fatal("read-only recipe allowed a replay grant")
	}
	if _, err := ParseOperationsOIDC([]byte(operatorExample), secret, "billing", "read"); err == nil {
		t.Fatal("service mismatch")
	}
	if _, err := ParseOperationsOIDC([]byte(operatorExample), secret, "shipping", "off"); err == nil {
		t.Fatal("disabled operations accepted a login")
	}
	for _, bad := range []string{"", " " + secret, "token\nvalue", "ops-console", strings.Repeat("x", maxOIDCSecret+1)} {
		if _, err := ParseOperationsOIDC([]byte(operatorExample), bad, "shipping", "read"); err == nil {
			t.Fatal("invalid secret accepted")
		}
	}
	for index, change := range [][2]string{
		{`"service":"shipping"`, `"service":"billing"`},
		{`"issuer"`, `"Issuer"`}, {`"issuer"`, `"issuer":"https://other.invalid","issuer"`},
		{`"group":`, `"subject":"other","group":`}, {`"group":`, `"group":"other","group":`},
		{`"group":`, `"service":"billing","group":`}, {`"group":"on call"`, `"group":""`},
		{`"role":"read"`, `"role":"admin"`}, {`"role"`, `"unknown":"` + secret + `","role"`},
		{`"group_claim":"teams"`, `"group_claim":"email"`}, {`"groups"`, `"offline_access"`},
		{`"groups"`, `"openid"`}, {`"orders"`, `"orders.*"`}, {`"orders"`, `"orders","*"`},
		{`"orders"`, `"` + secret + `"`}, {`"orders"`, `null`}, {`"orders"`, `""`},
		{`https://ops.example.com`, `http://ops.example.com`}, {`https://ops.example.com`, `https://ops.example.com/`},
		{`https://ops.example.com`, `https://ops.example.com https://b.example.com`},
		{`https://ops.example.com`, `https://OPS.example.com`}, {`https://ops.example.com`, `https://ops.example.com:443`},
		{`https://ops.example.com`, `https://ops.example.com:08443`}, {`https://ops.example.com`, `https://ops..example.com`},
		{`"group":"on call"`, `"group":"\ud800"`},
		{`https://id.example.com/team`, `https://user:` + secret + `@id.example.com`},
		{`https://id.example.com/team`, `https://id.example.com:65536/app`},
		{`https://id.example.com/team`, `https://id.example.com#tenant`},
		{`"client_id"`, `"client_secret":"` + secret + `","client_id"`},
		{`"client_id"`, `"client_id":null,"client_id"`}, {`"group_claim"`, `"groups"`},
	} {
		candidate := strings.Replace(operatorExample, change[0], change[1], 1)
		_, err := ParseOperationsOIDC([]byte(candidate), secret, "shipping", "replay")
		if err == nil || strings.Contains(err.Error(), secret) {
			t.Errorf("accepted or exposed invalid policy %d", index)
		}
	}
	for _, raw := range []string{"[]", operatorExample + "{}", operatorExample + " null", strings.Repeat(" ", maxOIDCPolicy+1) + operatorExample} {
		if _, err := ParseOperationsOIDC([]byte(raw), secret, "shipping", "read"); err == nil {
			t.Errorf("ambiguous or oversized document accepted")
		}
	}
}

func TestOperatorCredentialFilesAndWorkers(t *testing.T) {
	dir := t.TempDir()
	policy, secret, ca := filepath.Join(dir, "config.json"), filepath.Join(dir, "client-secret"), filepath.Join(dir, "ca.crt")
	d := Defaults{Name: "shipping", API: true, Auth: true, Operations: "read", Transport: "postgres", DB: "postgres", Distributed: true, Dashboard: true, Metrics: true}
	v := map[string]string{
		"DATABASE_URL": "postgres://db.example.org/orders?sslmode=verify-full",
		"HATCH_ROLE":   "api", "HATCH_IN_CLUSTER": "1", "HATCH_API_TOKEN": strings.Repeat("a", 48),
		"HATCH_OIDC_CONFIG_FILE": policy, "HATCH_OIDC_CLIENT_SECRET_FILE": secret, "HATCH_OIDC_CA_FILE": ca,
		"HATCH_OIDC_PROXY": "1", "APP_NAME": "different-name",
		"PROTOFLOW_OPERATIONS_TOKEN": strings.Repeat("x", 48), "PROTOFLOW_OPERATIONS_READ_TOKEN": strings.Repeat("y", 48),
	}
	cfg, err := parseValues(v, d, true)
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.OperationsProxy || cfg.OperationsHistory || cfg.Protoflow.OperationsReadToken != "" || cfg.Protoflow.OperationsToken != "" {
		t.Fatal("mixed implicit token and individual login")
	}
	if _, err := cfg.OperationsLogin(); err == nil {
		t.Fatal("missing files enabled operator access")
	}
	write := func(path string, data []byte) {
		t.Helper()
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	write(policy, []byte(operatorExample))
	write(secret, []byte(v["HATCH_API_TOKEN"]))
	if _, err := cfg.OperationsLogin(); err == nil {
		t.Fatal("reused application token")
	}
	client := rand.Text()
	write(secret, []byte(client+"\n"))
	write(ca, []byte("malformed"))
	if _, err := cfg.OperationsLogin(); err == nil {
		t.Fatal("invalid trust bundle accepted")
	}
	issuer := httptest.NewTLSServer(nil)
	defer issuer.Close()
	write(ca, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: issuer.Certificate().Raw}))
	login, err := cfg.OperationsLogin()
	if err != nil || login.RootCAs == nil || login.ClientSecret != client || login.Service != "shipping" {
		t.Fatal("mounted policy lost service binding or roots")
	}
	for _, change := range [][2]string{{"WEBUI_ENABLED", "false"}, {"HATCH_OIDC_PROXY", "yes"}, {"HATCH_ROLE", "worker"}, {"HATCH_OIDC_CONFIG_FILE", "relative"}, {"HATCH_OIDC_CLIENT_SECRET_FILE", ""}, {"HATCH_OIDC_CLIENT_SECRET", client}, {"HATCH_OIDC_CA_FILE", secret}} {
		values := maps.Clone(v)
		values[change[0]] = change[1]
		if err := ValidateFile(values, d); err == nil || strings.Contains(err.Error(), client) {
			t.Errorf("accepted or exposed invalid %s", change[0])
		}
	}
	v["HATCH_ROLE"] = "worker"
	noAPI := d
	noAPI.Auth, noAPI.API = false, false
	only, err := parseValues(v, noAPI, true)
	if err != nil || only.operators == nil || !only.Protoflow.WebUIEnabled || only.OperationsHistory {
		t.Fatal("worker-only console was not enabled")
	}
	for _, key := range []string{"HATCH_OIDC_CONFIG_FILE", "HATCH_OIDC_CLIENT_SECRET_FILE", "HATCH_OIDC_CA_FILE", "HATCH_OIDC_PROXY"} {
		delete(v, key)
	}
	worker, err := parseValues(v, d, true)
	if err != nil || !worker.OperationsHistory || worker.Protoflow.WebUIEnabled || worker.Protoflow.OperationsReadToken != "" || worker.Protoflow.OperationsToken != "" || worker.APIToken != "" {
		t.Fatal("cluster worker inherited console or API credentials")
	}
	v["HATCH_ROLE"] = "api"
	old, err := parseValues(v, d, true)
	if err != nil || old.Protoflow.OperationsReadToken != v["PROTOFLOW_OPERATIONS_READ_TOKEN"] || old.Protoflow.OperationsToken != "" {
		t.Fatal("token-mode API granted write access to a read-only service")
	}
	for _, key := range []string{"HATCH_OIDC_CONFIG_FILE", "HATCH_OIDC_CLIENT_SECRET_FILE", "HATCH_OIDC_CA_FILE", "HATCH_OIDC_PROXY", "HATCH_OIDC_CONFIG", "HATCH_OIDC_CLIENT_SECRET"} {
		blank := maps.Clone(v)
		blank[key] = ""
		if err := ValidateFile(blank, d); err == nil {
			t.Errorf("empty %s silently restored operator token access", key)
		}
	}
}
