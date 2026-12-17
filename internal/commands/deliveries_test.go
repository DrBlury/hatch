package commands

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/drblury/hatch/internal/queues"
	"github.com/drblury/hatch/internal/serviceconfig"
)

func TestNamedRecipientEdits(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	runCLI(t, "init", "parcels", "--template", "minimal", "--with-api", "--target", "kubernetes", "--operations", "replay", "--skip-tidy")
	t.Chdir("parcels")
	reject := func(args ...string) {
		t.Helper()
		out, err := execute(t, args...)
		traceSafe(t, out, err)
		if err == nil {
			t.Fatalf("expected invalid %v", args)
		}
	}
	for _, args := range [][]string{
		{"--delivery-lookup"}, {"--delivery-fields", "id=id"}, {"--delivery-policy", "review"},
		{"--recipient", ""}, {"--recipient", "bad.name"}, {"--recipient", "billing", "--deliver-http=false"},
		{"--recipient", "billing", "--delivery-attempts", "0"}, {"--recipient", "billing", "--delivery-attempts", "2"},
		{"--recipient", "billing", "--delivery-fields", ""}, {"--recipient", "billing", "--delivery-fields", "id=order.id,id=user.id"},
	} {
		reject(append([]string{"add", "Bill", "--consume", "orders.in"}, args...)...)
	}
	reject("add", "Bill", "--recipient", "billing", "--consume", strings.Repeat("x", 257))
	bill := []string{"add", "Bill", "--consume", "orders.in", "--subscription", "accounting", "--recipient", "billing", "--delivery-action", "capture-v1", "--delivery-fields", "id=order.id,total=price.cents", "--delivery-policy", "idempotent", "--delivery-attempts", "3", "--delivery-timeout", "900ms", "--delivery-lookup"}
	runCLI(t, append(bill, "--dry-run")...)
	if _, err := os.Stat("handlers/bill.go"); !os.IsNotExist(err) {
		t.Fatal("preview edited handlers")
	}
	runCLI(t, bill...)
	if out := runCLI(t, "cluster", "--for", "recipient"); !strings.Contains(out, "HATCH_DELIVERY_BILLING_TOKEN") {
		t.Fatal("ambiguous Secret with one recipient")
	}
	runCLI(t, "add", "Dispatch", "--consume", "orders.in", "--subscription", "carrier", "--recipient", "shipping-us")
	runCLI(t, "add", "Refund", "--consume", "orders.refund", "--recipient", "billing", "--delivery-action", "refund-v1")
	reject("cluster", "--for", "recipient")
	reject("cluster", "--recipient", "missing")
	reject("cluster", "--recipient", "billing", "--for", "service")
	reject("cluster", "--recipient", "billing", "--budget", "50")
	runCLI(t, "add", "Notify", "--consume", "orders.done", "--deliver-http")
	if out := runCLI(t, "cluster", "--for", "recipient"); !strings.Contains(out, "HATCH_DELIVERY_TOKEN") {
		t.Fatal("shared endpoint no longer available")
	}
	runCLI(t, "contracts")
	_, p, err := currentProject()
	if err != nil || !p.LegacyDelivery() || !slices.Equal(p.RecipientNames(), []string{"billing", "shipping-us"}) {
		t.Fatal("unexpected recipient inventory", err)
	}
	var summary struct {
		Secret           string
		Keys, Recipients []string
	}
	if err = json.Unmarshal([]byte(runCLI(t, "cluster", "--recipient", "shipping-us", "--json")), &summary); err != nil || summary.Secret != "hatch-recipient-shipping-us" ||
		!slices.Equal(summary.Recipients, p.RecipientNames()) || !slices.Equal(summary.Keys, []string{"HATCH_DELIVERY_SHIPPING_US_URL", "HATCH_DELIVERY_SHIPPING_US_TOKEN"}) {
		t.Fatal("incorrect worker inputs")
	}
	file := filepath.Join(dir, "carrier.env")
	runCLI(t, "cluster", "--recipient", "shipping-us", "--init", file)
	reject("cluster", "--recipient", "shipping-us", "--check", file)
	write := func(endpoint string) {
		t.Helper()
		if err := os.WriteFile(file, []byte("HATCH_DELIVERY_SHIPPING_US_URL="+endpoint+"\nHATCH_DELIVERY_SHIPPING_US_TOKEN=private-value\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("http://ship.test/forbidden")
	reject("cluster", "--recipient", "shipping-us", "--check", file)
	write("https://ship.test/send")
	reject("cluster", "--recipient", "billing", "--check", file)
	safe := runCLI(t, "cluster", "--recipient", "shipping-us", "--check", file)
	traceSafe(t, safe, nil)
	for name, terms := range map[string][]string{
		"README.md":                         {"orders.in.pfsub.carrier", "shipping-us", "HATCH_DELIVERY_BILLING_TOKEN", "capture-v1", "orders.done"},
		"deploy/README.md":                  {"hatch cluster --recipient shipping-us", "worker.recipients.shipping-us.ca", "hatch cluster --for recipient"},
		"handlers/bill.go":                  {"orders.in.pfsub.accounting", "billing", "capture-v1", "900ms", "price.cents"},
		"deploy/helm/templates/_inputs.tpl": {"billing,shipping-us", "hatch-recipient"},
	} {
		data, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		for _, term := range terms {
			if !strings.Contains(string(data), term) {
				t.Errorf("missing %q in %s", term, name)
			}
		}
	}
	t.Run("worker credentials", checkRecipientChart)
}

func checkRecipientChart(t *testing.T) {
	if _, err := exec.LookPath("helm"); err != nil {
		t.Skip("install Helm for rendered credential checks")
	}
	render := func(ok bool, overrides ...string) string {
		t.Helper()
		args := []string{"template", "parcels", "deploy/helm", "--set", "image.repository=registry.example/team,image.tag=v1"}
		for _, opt := range overrides {
			args = append(args, "--set", opt)
		}
		out, err := exec.CommandContext(t.Context(), "helm", args...).CombinedOutput()
		if (err == nil) != ok {
			t.Fatalf("unexpected chart result for %q: %v", overrides, err)
		}
		return string(out)
	}
	output := render(true, "worker.recipients.shipping-us.ca=carrier-roots", "worker.recipients.billing.secret=new-billing")
	var api, worker string
	for _, doc := range strings.Split(output, "\n---") {
		if !strings.Contains(doc, "kind: Deployment\n") {
			continue
		}
		if strings.Contains(doc, "name: parcels-worker\n") {
			worker = doc
		}
		if strings.Contains(doc, "name: parcels-api\n") {
			api = doc
		}
	}
	if api == "" || worker == "" {
		t.Fatal("missing API or worker")
	}
	for _, term := range []string{"HATCH_DELIVERY_BILLING_TOKEN", "HATCH_DELIVERY_SHIPPING_US_TOKEN", "HATCH_DELIVERY_TOKEN"} {
		if strings.Count(worker, "name: "+term+"\n") != 1 {
			t.Errorf("expected exactly one worker binding for %s", term)
		}
	}
	for _, term := range []string{"HATCH_DELIVERY_", "carrier-roots", "new-billing", "hatch-recipient-shipping-us", "/etc/hatch/recipients/shipping-us/ca.crt"} {
		if !strings.Contains(worker, term) || strings.Contains(api, term) {
			t.Errorf("wrong scope for %s", term)
		}
	}
	if strings.Contains(worker, "HATCH_DELIVERY_BILLING_CA_FILE") || strings.Contains(worker, "hatch-recipient-billing") {
		t.Fatal("billing used an unrequested CA or Secret")
	}
	for _, bad := range []string{
		"worker.recipients.other.secret=other", "worker.recipients.billing.secret=hatch-recipient",
		"worker.recipients.billing.secret=hatch-recipient-shipping-us", "worker.recipients.billing.secret=hatch-service",
		"worker.recipients.billing.secret=hatch-scaler", "worker.recipients.billing.secret=api-tls,api.tlsSecret=api-tls",
		"worker.recipients.billing.token=untrusted", "worker.recipients.billing.ca=UPPER",
	} {
		render(false, bad)
	}
}

func TestDeliveryCLI(t *testing.T) {
	topic := "orders.ship.pfsub.carrier"
	key := func(ch string) string { return strings.Repeat(ch, 64) }
	record := serviceconfig.DeliveryRecord{
		ID: key("a"), Revision: key("b"), Topic: topic, Recipient: "carrier", Action: "label-v1", Policy: "review", ManualRetries: true,
		Key: "pf1_" + key("c"), SHA256: key("d"), CorrelationHash: fmt.Sprintf("%x", sha256.Sum256([]byte(traceTestID))),
		State: "held", Attempts: 1, Updated: time.Now().UTC(),
	}
	latest := serviceconfig.DeliveryEvent{At: record.Updated, State: record.State, Event: "unconfirmed", Attempts: record.Attempts}
	var posts atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		base := deliveriesPath + topic
		w.Header().Set("Content-Type", "application/json")
		if r.Method == "POST" {
			posts.Add(1)
			var decision serviceconfig.DeliveryReview
			if r.URL.Path != base+"/"+record.ID+"/review" || r.Header.Get("Authorization") != "Bearer "+traceTestOperator ||
				r.Header.Get("Content-Type") != "application/json" || json.NewDecoder(r.Body).Decode(&decision) != nil || !decision.Valid() || decision.Revision != record.Revision {
				t.Error("unexpected review submission")
				http.Error(w, "private-value", 400)
				return
			}
			next := record
			next.Revision = key("1")
			next.State = "approved"
			if decision.Action == "confirm" {
				next.State = "accepted"
			}
			switch decision.Ticket {
			case "DENIED":
				http.Error(w, "private-value", http.StatusForbidden)
				return
			case "STALE":
				http.Error(w, "private-value", http.StatusPreconditionFailed)
				return
			case "TIMEOUT":
				panic(http.ErrAbortHandler)
			case "DRIFT":
				next.Action = "untrusted"
			}
			_ = json.NewEncoder(w).Encode(next)
			return
		}
		if r.Method != "GET" || r.Header.Get("Authorization") != "Bearer "+traceTestReader || r.ContentLength != 0 {
			t.Error("wrong read credential or method")
		}
		switch r.URL.Path {
		case base:
			q := r.URL.Query()
			if q.Get("correlation_sha256") != record.CorrelationHash || strings.Contains(r.URL.RawQuery, traceTestID) || q.Get("waiting") != "true" {
				t.Error("incorrect lookup filter")
			}
			out := record
			switch q.Get("offset") {
			case "1":
				out.Topic = "someone.else"
			case "2":
				out.Action = traceTestAPI
			case "3":
				out.State = "accepted"
			case "4":
				out.CorrelationHash = ""
			case "5":
				out.Action = "\x1b[31m"
			case "6":
				w.Header().Set("Content-Type", "text/html")
				_, _ = io.WriteString(w, "private-value")
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"topic": topic, "items": []serviceconfig.DeliveryRecord{out}, "unexpected": "private-value"})
		case base + "/" + record.ID:
			_ = json.NewEncoder(w).Encode(serviceconfig.DeliveryDetail{Record: record, History: []serviceconfig.DeliveryEvent{latest}})
		default:
			http.Error(w, "private-value", 404)
		}
	}))
	t.Cleanup(server.Close)
	t.Chdir(t.TempDir())
	runCLI(t, "init", "supply", "--template", "minimal", "--target", "shared", "--operations", "replay", "--skip-tidy")
	t.Chdir("supply")
	runCLI(t, "add", "Carrier", "--consume", "orders.ship", "--subscription", "carrier", "--recipient", "carrier")
	t.Setenv("WEBUI_PORT", strings.TrimPrefix(server.URL, "http://127.0.0.1:"))
	t.Setenv("APP_BIND_HOST", "127.0.0.1")
	t.Setenv("WEBUI_ENABLED", "true")
	t.Setenv(traceReader, traceTestReader)
	t.Setenv(traceOperator, traceTestOperator)
	t.Setenv("HATCH_API_TOKEN", traceTestAPI)
	t.Setenv("HATCH_DELIVERY_CARRIER_TOKEN", "private-value")
	list := []string{"deliveries", "list", topic, "--json", "--waiting", "--correlation-id", traceTestID}
	page := runCLI(t, list...)
	traceSafe(t, page, nil)
	if !strings.Contains(page, record.ID) || strings.Contains(page, traceTestID) {
		t.Fatal("missing or unsafe delivery lookup")
	}
	for i := 1; i <= 6; i++ {
		out, err := execute(t, append(list, "--offset", fmt.Sprint(i))...)
		traceSafe(t, out, err)
		if !errors.Is(err, errDeliveryMetadata) {
			t.Errorf("accepted malformed result %d: %v", i, err)
		}
	}
	shown := runCLI(t, "deliveries", "show", topic, record.ID)
	if !strings.Contains(shown, record.Revision) || !strings.Contains(shown, record.Key) {
		t.Error("missing revision or recipient key")
	}
	args := []string{"deliveries", "retry", topic, record.ID, "--confirm", record.Revision, "--ticket"}
	for _, ticket := range []string{"private-value", traceTestOperator, "arbitrary notes", ""} {
		out, err := execute(t, append(args, ticket)...)
		traceSafe(t, out, err)
		if err == nil {
			t.Error("accepted a secret or invalid ticket")
		}
	}
	if _, err := execute(t, "deliveries", "confirm", topic, record.ID, "--confirm", key("f"), "--ticket", "OPS-1"); !errors.Is(err, errDeliveryChanged) {
		t.Error("missing stale revision protection")
	}
	if posts.Load() != 0 {
		t.Fatal("review submitted without adequate evidence")
	}
	for ticket, want := range map[string]error{"DENIED": errQueueDenied, "STALE": errDeliveryChanged, "TIMEOUT": errDeliveryUnknown, "DRIFT": errDeliveryUnknown} {
		out, err := execute(t, append(args, ticket)...)
		traceSafe(t, out, err)
		if !errors.Is(err, want) {
			t.Errorf("wrong result for %q: %v", ticket, err)
		}
	}
	if out := runCLI(t, append(args, "OPS-48")...); !strings.Contains(out, "approved") {
		t.Error("retry approval missing")
	}
	if out := runCLI(t, "deliveries", "confirm", topic, record.ID, "--confirm", record.Revision, "--ticket", "OPS-48", "--json"); !strings.Contains(out, "accepted") {
		t.Error("confirmed acceptance missing")
	}
	t.Setenv(traceOperator, "")
	if _, err := execute(t, append(args, "OPS-48")...); !errors.Is(err, queues.ErrReadOnly) {
		t.Error("reader granted review access")
	}
	if posts.Load() != 6 {
		t.Error("lost response caused an automatic resend or review was submitted with read access")
	}
}
