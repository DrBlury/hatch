package commands

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"math/big"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// Keep the TLS front end on localhost and the signed test issuer on
// 127.0.0.1. Host-only console cookies must not reach the provider.
type operatorTestLogin struct {
	Origin, Issuer, Secret string
	Env                    []string
	Client                 *http.Client
	key                    *rsa.PrivateKey
	codes                  sync.Map
}
type operatorTestCode struct{ nonce, challenge string }

func testOperatorLogin(t *testing.T, dashboardPort int, service, role string, topics ...string) *operatorTestLogin {
	t.Helper()
	target, err := url.Parse(fmt.Sprintf("http://127.0.0.1:%d", dashboardPort))
	if err != nil {
		t.Fatal(err)
	}
	proxy := httptest.NewTLSServer(&httputil.ReverseProxy{Rewrite: func(r *httputil.ProxyRequest) {
		r.SetURL(target)
		r.Out.Host = r.In.Host
	}})
	t.Cleanup(proxy.Close)
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	login := &operatorTestLogin{key: key, Secret: rand.Text() + rand.Text(), Origin: strings.Replace(proxy.URL, "127.0.0.1", "localhost", 1)}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /.well-known/openid-configuration", login.discovery)
	mux.HandleFunc("GET /keys", login.keys)
	mux.HandleFunc("GET /authorize", login.authorize)
	mux.HandleFunc("POST /token", login.exchange)
	issuer := httptest.NewTLSServer(mux)
	t.Cleanup(issuer.Close)
	login.Issuer = issuer.URL
	roots := x509.NewCertPool()
	roots.AddCert(issuer.Certificate())
	roots.AddCert(proxy.Certificate())
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	login.Client = &http.Client{Timeout: 8 * time.Second, Jar: jar, Transport: &http.Transport{
		TLSClientConfig: &tls.Config{RootCAs: roots, ServerName: "127.0.0.1", MinVersion: tls.VersionTLS12},
	}, CheckRedirect: func(r *http.Request, via []*http.Request) error {
		origin := r.URL.Scheme + "://" + r.URL.Host
		if len(via) > 4 || r.URL.User != nil || origin != login.Issuer && origin != login.Origin {
			return http.ErrUseLastResponse
		}
		return nil
	}}
	t.Cleanup(login.Client.CloseIdleConnections)
	policy, err := json.Marshal(map[string]any{
		"service": service, "issuer": login.Issuer, "client_id": "test-dashboard", "origin": login.Origin,
		"scopes": []string{"groups"}, "group_claim": "teams",
		"grants": []any{map[string]any{"service": service, "group": "on-call", "role": role, "topics": topics}},
	})
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	for _, file := range []struct {
		env, name string
		data      []byte
	}{
		{"HATCH_OIDC_CONFIG_FILE", "config.json", policy},
		{"HATCH_OIDC_CLIENT_SECRET_FILE", "client-secret", []byte(login.Secret)},
		{"HATCH_OIDC_CA_FILE", "ca.crt", pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: issuer.Certificate().Raw})},
	} {
		path := filepath.Join(dir, file.name)
		if err := os.WriteFile(path, file.data, 0600); err != nil {
			t.Fatal(err)
		}
		login.Env = append(login.Env, file.env+"="+path)
	}
	return login
}

func (l *operatorTestLogin) discovery(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"issuer": l.Issuer, "authorization_endpoint": l.Issuer + "/authorize", "token_endpoint": l.Issuer + "/token", "jwks_uri": l.Issuer + "/keys",
		"id_token_signing_alg_values_supported": []string{"RS256"}, "response_types_supported": []string{"code"}, "code_challenge_methods_supported": []string{"S256"},
		"token_endpoint_auth_methods_supported": []string{"client_secret_basic"},
	})
}

func (l *operatorTestLogin) keys(w http.ResponseWriter, _ *http.Request) {
	encode := base64.RawURLEncoding.EncodeToString
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"keys": []any{map[string]string{
		"kty": "RSA", "alg": "RS256", "kid": "test", "use": "sig", "n": encode(l.key.N.Bytes()), "e": encode(big.NewInt(int64(l.key.E)).Bytes()),
	}}})
}

func (l *operatorTestLogin) authorize(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	callback := l.Origin + "/api/auth/callback"
	if len(r.Cookies()) != 0 || q.Get("client_id") != "test-dashboard" || q.Get("redirect_uri") != callback || q.Get("code_challenge_method") != "S256" ||
		q.Get("scope") != "openid groups" || q.Get("response_type") != "code" || q.Get("state") == "" || q.Get("nonce") == "" || q.Get("code_challenge") == "" {
		http.Error(w, "invalid authorization", 400)
		return
	}
	code := rand.Text()
	l.codes.Store(code, operatorTestCode{nonce: q.Get("nonce"), challenge: q.Get("code_challenge")})
	callback += "?" + url.Values{"code": {code}, "state": {q.Get("state")}, "iss": {l.Issuer}}.Encode()
	http.Redirect(w, r, callback, http.StatusSeeOther)
}

func (l *operatorTestLogin) exchange(w http.ResponseWriter, r *http.Request) {
	user, pass, ok := r.BasicAuth()
	if !ok || user != "test-dashboard" || pass != l.Secret || r.ParseForm() != nil {
		http.Error(w, "invalid client", http.StatusUnauthorized)
		return
	}
	q := r.PostForm
	data, found := l.codes.LoadAndDelete(q.Get("code"))
	entry, _ := data.(operatorTestCode)
	challenge := sha256.Sum256([]byte(q.Get("code_verifier")))
	encode := base64.RawURLEncoding.EncodeToString
	if !found || q.Get("redirect_uri") != l.Origin+"/api/auth/callback" || q.Get("grant_type") != "authorization_code" || encode(challenge[:]) != entry.challenge {
		http.Error(w, "invalid code", 400)
		return
	}
	now := time.Now()
	claims, _ := json.Marshal(map[string]any{
		"sub": "hatch-riley", "iss": l.Issuer, "aud": "test-dashboard", "exp": now.Add(10 * time.Minute).Unix(), "iat": now.Unix(),
		"nonce": entry.nonce, "teams": []string{"on-call", "other"},
	})
	header := []byte(`{"alg":"RS256","kid":"test","typ":"JWT"}`)
	content := encode(header) + "." + encode(claims)
	digest := sha256.Sum256([]byte(content))
	sig, err := rsa.SignPKCS1v15(rand.Reader, l.key, crypto.SHA256, digest[:])
	if err != nil {
		http.Error(w, "test signing failed", 500)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]string{"id_token": content + "." + encode(sig), "access_token": rand.Text(), "token_type": "Bearer"})
}
