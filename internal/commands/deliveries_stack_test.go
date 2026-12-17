package commands

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/drblury/hatch/internal/gomodule"
	"github.com/drblury/hatch/internal/queues"
	"github.com/drblury/hatch/internal/scaffold"
	"github.com/drblury/hatch/internal/serviceconfig"
)

// One test receiver per trust root. The first store accepts and loses its
// reply. The shipper commits and blocks until the worker dies. A third
// recipient cannot deduplicate. A fourth loses the request before acceptance.
type namedReceiver struct {
	mu                                  sync.Mutex
	name, token, address, ca, key, hash string
	received                            chan struct{}
	posts, checks, effects              int
	canVerifyAbsence                    bool
}

func receiverTLS(t *testing.T, name string) *namedReceiver {
	t.Helper()
	r := &namedReceiver{name: name, token: rand.Text(), received: make(chan struct{})}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	cert := &x509.Certificate{
		SerialNumber: big.NewInt(1), NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		IPAddresses: []net.IP{net.ParseIP("127.0.0.1")}, BasicConstraintsValid: true, IsCA: true,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}, KeyUsage: x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
	}
	crt, err := x509.CreateCertificate(rand.Reader, cert, cert, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	r.ca = filepath.Join(t.TempDir(), "ca.crt")
	if err := os.WriteFile(r.ca, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: crt}), 0600); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) { r.serve(t, w, q) }))
	srv.TLS = &tls.Config{MinVersion: tls.VersionTLS12, Certificates: []tls.Certificate{{Certificate: [][]byte{crt}, PrivateKey: key}}}
	srv.StartTLS()
	t.Cleanup(srv.Close)
	r.address = srv.URL + "/orders"
	return r
}

func (r *namedReceiver) env() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	p := serviceconfig.RecipientPrefix(r.name)
	return []string{p + "_URL=" + r.address, p + "_TOKEN=" + r.token, p + "_CA_FILE=" + r.ca}
}

func (r *namedReceiver) serve(t *testing.T, w http.ResponseWriter, req *http.Request) {
	r.mu.Lock()
	defer r.mu.Unlock()
	key, hash := req.Header.Get("Idempotency-Key"), req.Header.Get("Hatch-Body-SHA256")
	if req.URL.Path != "/orders" || req.Header.Get("Authorization") != "Bearer "+r.token || !strings.HasPrefix(key, "pf1_") || len(hash) != 64 {
		t.Errorf("wrong target, identity or credential for %s", r.name)
		w.WriteHeader(403)
		return
	}
	if r.key != "" && (key != r.key || hash != r.hash) {
		t.Error("identity or body changed on retry")
	}
	if req.Method == "GET" && r.name == "billing" {
		if r.effects != 1 || r.key != key {
			t.Error("looked up a missing effect")
		}
		r.checks++
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"status": "accepted", "key": r.key, "body_sha256": r.hash})
		return
	}
	if req.Method == "GET" && r.name == "fragile" {
		if r.effects != 0 || r.key != key {
			t.Error("checked the wrong delivery")
		}
		r.checks++
		w.Header().Set("Content-Type", "application/json")
		claimed := r.hash
		if !r.canVerifyAbsence {
			claimed = strings.Repeat("0", 64)
		}
		_ = json.NewEncoder(w).Encode(map[string]string{"status": "absent", "key": r.key, "body_sha256": claimed})
		return
	}
	data, err := io.ReadAll(io.LimitReader(req.Body, 4096))
	var object map[string]any
	if req.Method != "POST" || err != nil || fmt.Sprintf("%x", sha256.Sum256(data)) != hash || json.Unmarshal(data, &object) != nil || len(object) != 2 || object["id"] == nil {
		t.Errorf("invalid projection for %s", r.name)
		w.WriteHeader(400)
		return
	}
	if r.name == "billing" {
		if object["quantity"] != float64(7) {
			t.Error("wrong quantity")
		}
	} else if object["sku"] != "station-9" {
		t.Error("wrong sku")
	}
	r.posts++
	r.key, r.hash = key, hash
	if r.posts == 1 && r.name == "fragile" {
		close(r.received)
		panic(http.ErrAbortHandler)
	}
	if r.name != "shipping-us" || r.effects == 0 {
		r.effects++
	}
	if r.posts == 1 {
		close(r.received)
		if r.name == "shipping-us" {
			select {
			case <-req.Context().Done():
			case <-time.After(12 * time.Second):
				t.Error("worker did not lose the in-flight response")
			}
		}
		panic(http.ErrAbortHandler)
	}
	w.WriteHeader(http.StatusAccepted)
}

// Build and use the actual generator, HTTPS clients, operator API and
// PostgreSQL transport. No in-process delivery hooks or test clock.
func TestNamedHTTPSStack(t *testing.T) {
	selected := os.Getenv("HATCH_TEST_STORES")
	if testing.Short() || runtime.GOOS == "windows" || !(selected == "all" || slices.Contains(strings.Split(selected, ","), "postgres")) {
		t.Skip("set HATCH_TEST_STORES=postgres on Linux or macOS with Docker")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Minute)
	defer cancel()
	browser := os.Getenv("HATCH_TEST_DELIVERY_BROWSER")
	script, err := filepath.Abs("../../tests/browser/deliveries.js")
	if err != nil {
		t.Fatal(err)
	}
	t.Chdir(t.TempDir())
	t.Setenv("GOWORK", "off")
	runCLI(t, "init", "dispatch", "--target", "kubernetes", "--template", "minimal", "--with-api", "--operations", "replay", "--set", "sql-max-deliver=2", "--skip-tidy")
	t.Chdir("dispatch")
	runCLI(t, "api", "add-resource", "Order", "--path", "/orders", "--properties", "sku:string:required:nonblank,quantity:uint32:required:min=1", "--publish", "orders.created")
	runCLI(t, "add", "Dispatch", "--type", "json", "--consume", "orders.created", "--publish", "orders.bill,orders.ship,orders.fragile")
	const carrierTopic, paperTopic = "orders.ship.pfsub.carrier", "orders.ship.pfsub.documents"
	runCLI(t, "add", "Charge", "--consume", "orders.bill", "--recipient", "billing", "--delivery-action", "capture-v1", "--delivery-policy", "idempotent", "--delivery-lookup", "--delivery-fields", "id=record.id,quantity=record.data.quantity")
	runCLI(t, "add", "Ship", "--consume", "orders.ship", "--subscription", "carrier", "--recipient", "shipping-us", "--delivery-action", "label-v1", "--delivery-policy", "idempotent", "--delivery-fields", "id=record.id,sku=record.data.sku", "--delivery-attempts", "2")
	runCLI(t, "add", "Documents", "--consume", "orders.ship", "--subscription", "documents", "--recipient", "paper", "--delivery-fields", "id=record.id,sku=record.data.sku")
	runCLI(t, "add", "Fragile", "--consume", "orders.fragile", "--recipient", "fragile", "--delivery-policy", "idempotent", "--delivery-lookup", "--delivery-fields", "id=record.id,sku=record.data.sku")
	runCLI(t, "contracts")
	if err := gomodule.Tidy(ctx, "."); err != nil {
		t.Fatal(err)
	}
	binary := buildGeneratedService(t)
	env := testEnv(t, ".env")
	for _, key := range []string{"HATCH_API_TOKEN", traceReader, traceOperator, "HATCH_DB_PASSWORD"} {
		if len(env[key]) < 24 {
			t.Fatalf("missing generated credential %s", key)
		}
		t.Setenv(key, env[key])
	}
	project := "hatch-recipients-" + strings.ToLower(rand.Text())
	docker := func(ctx context.Context, args ...string) (string, error) {
		c := exec.CommandContext(ctx, "docker", append([]string{"compose", "-p", project}, args...)...)
		c.Env = append(os.Environ(), "HATCH_DB_PORT=0")
		out, err := c.Output()
		return strings.TrimSpace(string(out)), err
	}
	t.Cleanup(func() {
		clean, stop := context.WithTimeout(context.Background(), 90*time.Second)
		defer stop()
		if _, err := docker(clean, "down", "--volumes", "--timeout", "10"); err != nil {
			t.Errorf("cleanup %s: %v", project, err)
		}
	})
	if _, err := withPullRetry(ctx, "up", func() (string, error) {
		return docker(ctx, "up", "--wait", "-d", "--wait-timeout", "120", "database")
	}); err != nil {
		t.Fatalf("private database startup: %v", err)
	}
	host, err := docker(ctx, "port", "database", "5432")
	if err != nil || !strings.HasPrefix(host, "127.0.0.1:") {
		t.Fatalf("local database port: %v", err)
	}
	sql := func(q string) string {
		t.Helper()
		value, err := docker(ctx, "exec", "-T", "database", "psql", "-X", "-v", "ON_ERROR_STOP=1", "-Atq", "-U", "hatch", "-d", "hatch", "-c", q)
		if err != nil {
			t.Fatal(err)
		}
		return value
	}
	billing, shipping, paper, fragile := receiverTLS(t, "billing"), receiverTLS(t, "shipping-us"), receiverTLS(t, "paper"), receiverTLS(t, "fragile")
	peers := []*namedReceiver{billing, shipping, paper, fragile}
	selectedPorts := ports(t)
	t.Setenv("APP_BIND_HOST", "127.0.0.1")
	t.Setenv("WEBUI_ENABLED", "true")
	api := &localAPI{transactional: true, address: scaffold.LoopbackAddress("127.0.0.1", selectedPorts[0]), token: env["HATCH_API_TOKEN"], client: http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{DisableKeepAlives: true}}}
	start := func(extra ...string) *exec.Cmd {
		proc := exec.CommandContext(ctx, binary)
		proc.Env = []string{scenarioRaceOptions, "APP_BIND_HOST=127.0.0.1", "DATABASE_URL=postgres://hatch:" + env["HATCH_DB_PASSWORD"] + "@" + host + "/hatch?sslmode=disable"}
		for i, key := range []string{"APP_SERVER_PORT", "WEBUI_PORT", "METRICS_PORT"} {
			port := strconv.Itoa(selectedPorts[i])
			t.Setenv(key, port)
			proc.Env = append(proc.Env, key+"="+port)
		}
		for _, dest := range peers {
			proc.Env = append(proc.Env, dest.env()...)
		}
		proc.Env = append(proc.Env, extra...)
		if err := proc.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if proc.ProcessState == nil {
				_ = proc.Process.Kill()
				_ = proc.Wait()
			}
			if proc.ProcessState.ExitCode() == 66 {
				t.Error("service reported a race")
			}
		})
		awaitReadiness(t, api, 200)
		return proc
	}
	submit := func() localResponse {
		result, err := api.callWithKey(ctx, "POST", "/orders", strings.NewReader(`{"sku":"station-9","quantity":7}`), "", "first-ship")
		if err != nil || result.code != 201 {
			t.Fatalf("submission: %v HTTP %d", err, result.code)
		}
		return result
	}
	old := start()
	first := submit()
	submission := first.header.Get("Hatch-Submission-ID")
	if !traceIDPattern.MatchString(submission) {
		t.Fatal("missing original correlation ID")
	}
	// Kill after each server has observed its first POST. Otherwise a
	// concurrent TLS handshake could be interrupted before its test case
	// begins. The carrier keeps its reply blocked until the process dies.
	for _, peer := range peers {
		select {
		case <-peer.received:
		case <-time.After(20 * time.Second):
			t.Fatalf("%s never saw the first request", peer.name)
		}
	}
	if old.Process.Kill() != nil || old.Wait() == nil {
		t.Fatal("worker survived its forced exit")
	}
	status, ok := old.ProcessState.Sys().(syscall.WaitStatus)
	if !ok || !status.Signaled() || status.Signal() != syscall.SIGKILL {
		t.Fatal("expected SIGKILL")
	}
	if sql("SELECT state FROM hatch_deliveries WHERE topic='"+carrierTopic+"'") != "sending" {
		t.Fatal("intent did not survive the interrupted POST")
	}
	shipping.mu.Lock()
	shipping.token = rand.Text()
	shipping.mu.Unlock()
	current := start()
	if repeat := submit(); repeat.header.Get("Idempotency-Replayed") != "true" || repeat.header.Get("Location") != first.header.Get("Location") {
		t.Fatal("submission did not preserve the first result")
	}
	wait := func(want string) {
		t.Helper()
		deadline := time.Now().Add(80 * time.Second)
		for {
			value := sql(`SELECT (SELECT count(*) FROM hatch_deliveries WHERE state='accepted'),
    (SELECT count(*) FROM hatch_deliveries WHERE state='held'),
    (SELECT count(*) FROM protoflow.messages),(SELECT count(*) FROM protoflow.dead_letter_queue)`)
			if value == want {
				return
			}
			if time.Now().After(deadline) {
				t.Fatalf("accepted|held|pending|dead = %s, expected %s", value, want)
			}
			time.Sleep(650 * time.Millisecond)
		}
	}
	wait("2|1|0|2")
	// These two effects started on one logical topic. The carrier recovered
	// independently while its sibling is held for an operator's decision.
	var delivered serviceconfig.DeliveryPage
	if json.Unmarshal([]byte(runCLI(t, "deliveries", "list", carrierTopic, "--json", "--correlation-id", submission)), &delivered) != nil ||
		len(delivered.Items) != 1 || delivered.Items[0].State != "accepted" || delivered.Items[0].Attempts != 2 {
		t.Fatal("carrier did not recover independently")
	}
	for _, item := range []struct{ topic, name, action, state string }{{paperTopic, "paper", "confirm", "held"}, {"orders.fragile", "fragile", "retry", "uncertain"}} {
		topic := item.topic
		var pending serviceconfig.DeliveryPage
		if json.Unmarshal([]byte(runCLI(t, "deliveries", "list", topic, "--waiting", "--json")), &pending) != nil || len(pending.Items) != 1 {
			t.Fatal("missing review")
		}
		rec := pending.Items[0]
		if rec.Recipient != item.name || rec.Attempts != 1 || rec.State != item.state {
			t.Fatal("unexpected recipient outcome")
		}
		if topic == paperTopic {
			if rec.ID == delivered.Items[0].ID || rec.Key == delivered.Items[0].Key {
				t.Fatal("a subscription reused another recipient's identity")
			}
			client, err := projectDashboard(ctx, "", "deliveries")
			if err != nil {
				t.Fatal(err)
			}
			payload, _ := json.Marshal(serviceconfig.DeliveryReview{Action: "confirm", Revision: rec.Revision, Ticket: "OPS-48"})
			for _, test := range []struct {
				scope, token string
				want         int
			}{
				{paperTopic, client.token, 403}, {carrierTopic, client.operator, 404}, {"orders.ship", client.operator, 404},
			} {
				_, status, err := client.dashboardRequest(ctx, "POST", deliveriesPath+test.scope+"/"+rec.ID+"/review", test.token, payload)
				if err != nil || status != test.want {
					t.Fatalf("review scope %s returned HTTP %d: %v", test.scope, status, err)
				}
			}
		}
		if item.name == "fragile" {
			// A mismatched digest never authorizes an automatic retry, even
			// with an idempotent recipient. Only supply exact evidence now.
			fragile.mu.Lock()
			uncertain := fragile.effects == 0 && fragile.posts == 1 && fragile.checks > 0
			fragile.canVerifyAbsence = true
			fragile.mu.Unlock()
			if !uncertain {
				t.Fatal("unverified lookup released an automatic resend")
			}
		}
		args := []string{"deliveries", item.action, topic, rec.ID, "--confirm", rec.Revision, "--ticket", "OPS-48", "--json"}
		if topic == paperTopic && browser != "" {
			// The same operator workflow also works with a scoped OIDC
			// session. Keep the browser optional on store-only CI runners.
			stop := func(p *exec.Cmd) {
				t.Helper()
				if p.Process.Kill() != nil || p.Wait() == nil {
					t.Fatal("could not replace test service")
				}
			}
			reviewBrowser(t, ctx, script, browser, fmt.Sprintf("http://127.0.0.1:%d", selectedPorts[1]), "", env[traceReader], submission)
			stop(current)
			login := testOperatorLogin(t, selectedPorts[1], "dispatch", "replay", paperTopic)
			signed := start(login.Env...)
			reviewBrowser(t, ctx, script, browser, login.Origin, login.Issuer, "", submission)
			stop(signed)
			if sql("SELECT count(*) FROM hatch_delivery_events WHERE event='confirmed' AND ticket='OPS-48' AND actor='hatch-riley' AND issuer<>'' AND service='dispatch'") != "1" {
				t.Fatal("scoped browser decision lacked a signed-in identity")
			}
			start()
		} else {
			var reviewed serviceconfig.DeliveryRecord
			if json.Unmarshal([]byte(runCLI(t, args...)), &reviewed) != nil || !reviewed.ManualRetries {
				t.Fatal("review did not set a durable boundary")
			}
		}
		if _, err := execute(t, args...); !errors.Is(err, errDeliveryChanged) {
			t.Fatal("stale review was accepted")
		}
		var page queues.Page
		if json.Unmarshal([]byte(runCLI(t, "dlq", "list", topic, "--json")), &page) != nil || len(page.Items) != 1 {
			t.Fatal("missing original dead letter")
		}
		e := page.Items[0]
		runCLI(t, "dlq", "replay", topic, e.ID, "--confirm", e.Revision)
		if topic == paperTopic {
			wait("3|0|0|1")
		}
	}
	wait("4|0|0|0")
	if sql(`SELECT count(*) FROM hatch_delivery_events WHERE actor<>'' AND ticket='OPS-48' AND event IN ('confirmed','retry_approved')`) != "2" {
		t.Fatal("missing attributed operator actions")
	}
	if sql(`SELECT count(*) FROM hatch_delivery_events WHERE event='matched'`) != "1" {
		t.Fatal("missing confirmed lookup")
	}
	keys := map[string]bool{}
	for _, dest := range peers {
		dest.mu.Lock()
		posts, checks, effects, key := dest.posts, dest.checks, dest.effects, dest.key
		dest.mu.Unlock()
		sends := 1
		if dest == shipping || dest == fragile {
			sends = 2
		}
		// SIGKILL can interrupt the status GET before its transaction commits.
		// Only the matching receipt, POSTs and effects have an exact count.
		if posts != sends || (checks > 0) != (dest == billing || dest == fragile) || effects != 1 || key == "" || keys[key] {
			t.Errorf("%s got %d POSTs, %d checks, %d effects, expected %d POSTs, checks only for billing and fragile, one effect and unique key", dest.name, posts, checks, effects, sends)
		}
		keys[key] = true
	}
}
