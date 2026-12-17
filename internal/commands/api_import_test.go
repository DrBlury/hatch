package commands

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/drblury/hatch/internal/scaffold"
)

func inventorySource(t *testing.T) string {
	t.Helper()
	file, err := filepath.Abs("../../tests/browser/testdata/versioned-inventory.yaml")
	if err != nil {
		t.Fatal(err)
	}
	t.Chdir(t.TempDir())
	return file
}

func TestImportAPISelection(t *testing.T) {
	file := inventorySource(t)
	preview := runCLI(t, "api", "import", file)
	for _, key := range []string{"GET /v2/{tenant}/inventory", "X-Site*", "--accept acceptScan", "409", "authorization"} {
		if !strings.Contains(preview, key) {
			t.Fatalf("missing %s", key)
		}
	}
	var inventory []scaffold.APIImportRoute
	doc := runCLI(t, "api", "import", file, "--json")
	if err := json.Unmarshal([]byte(doc), &inventory); err != nil || len(inventory) != 5 || strings.Contains(strings.ToLower(doc+preview), "private-sentinel") {
		t.Fatal("inventory is incomplete or copied private data")
	}
	for _, extra := range [][]string{{"--operation", "missing"}, {"--operation", "findInventory", "--operation", "GET /v2/{tenant}/inventory"}, {"--operation", "findInventory", "--reply", "recordInventory=202"}, {"--reply", "findInventory=404"}, {"--accept", "findInventory=test.input"}, {"--reply", "recordInventory=202", "--accept", "recordInventory=items.changed"}, {"--auth", "none"}, {"--with-api=false"}} {
		if _, err := execute(t, append([]string{"init", "invalid", "--openapi", file, "--skip-tidy"}, extra...)...); err == nil {
			t.Fatalf("accepted %v", extra)
		}
		if _, err := os.Stat("invalid"); !os.IsNotExist(err) {
			t.Fatal("invalid import changed the filesystem")
		}
	}
	runCLI(t, "init", "limited", "--openapi", file, "--operation", "GET /v2/{tenant}/inventory", "--operation", "recordInventory", "--reply", "recordInventory=202", "--skip-tidy")
	t.Chdir("limited")
	check := func(want int) {
		t.Helper()
		p, err := scaffold.LoadProject("hatch.yaml")
		if err != nil || len(p.Endpoints) != want || p.Endpoints[1].Contract.Status != 202 || !p.Bearer() {
			t.Fatalf("unreviewed selection: %v", err)
		}
		runCLI(t, "contracts")
	}
	check(2)
	runCLI(t, "api", "import", file, "--operation", "clearInventory", "--dry-run")
	check(2)
	runCLI(t, "api", "import", file, "--operation", "clearInventory", "--apply")
	check(3)
	runCLI(t, "api", "import", file, "--operation", "acceptScan", "--accept", "acceptScan=inventory.scans", "--apply")
	check(4)
	if _, err := execute(t, "api", "import", file, "--apply"); err == nil {
		t.Fatal("overwrote a collision")
	}
	check(4)
}

func TestImportedSubscriptions(t *testing.T) {
	file := inventorySource(t)
	const accept = "acceptScan=inventory.scans"
	for _, args := range [][]string{
		{"--subscription", "audit"},
		{"--openapi", file, "--subscription", "audit"},
		{"--openapi", file, "--accept", accept, "--subscription", "audit"},
		{"--openapi", file, "--accept", accept, "--target", "shared", "--subscription", ""},
		{"--openapi", file, "--accept", accept, "--target", "shared", "--subscription", "pfsub"},
		{"--openapi", file, "--accept", accept, "--target", "shared", "--subscription", "Invalid"},
	} {
		if _, err := execute(t, append([]string{"init", "invalid", "--skip-tidy"}, args...)...); err == nil {
			t.Fatalf("accepted %v", args)
		}
		if _, err := os.Stat("invalid"); !os.IsNotExist(err) {
			t.Fatal("invalid subscription created a service")
		}
	}

	for _, target := range []string{"shared", "kubernetes"} {
		t.Run(target, func(t *testing.T) {
			args := []string{"init", "scanner-" + target, "--openapi", file, "--target", target, "--accept", accept, "--subscription", "stock"}
			if testing.Short() {
				args = append(args, "--skip-tidy")
			}
			runCLI(t, args...)
			t.Chdir("scanner-" + target)
			runCLI(t, "add", "Audit", "--consume", "inventory.scans", "--type", "json", "--subscription", "audit")
			p, err := scaffold.LoadProject("hatch.yaml")
			want := []string{"inventory.scans.pfsub.audit", "inventory.scans.pfsub.stock"}
			if err != nil || len(p.Handlers) != 2 || !slices.Equal(p.ConsumerTopics(), want) {
				t.Fatalf("expected two named copies, got %v, %v", p.ConsumerTopics(), err)
			}
			if output := runCLI(t, "contracts"); !strings.Contains(output, "1 linked publisher\n") {
				t.Fatalf("expected one HTTP publisher, got %s", output)
			}
			runCLI(t, "events", "--check")
			if !testing.Short() {
				out := runCLI(t, "try", "inventory.scans", "--example")
				for _, queue := range want {
					if !strings.Contains(out, queue) {
						t.Fatalf("missing delivery to %s in %s", queue, out)
					}
				}
			}
			for _, extra := range [][]string{nil, {"--subscription", "stock"}} {
				if _, err := execute(t, append([]string{"add", "Another", "--consume", "inventory.scans", "--type", "json"}, extra...)...); err == nil {
					t.Fatalf("accepted conflicting consumer %v", extra)
				}
			}
			runCLI(t, "events", "--check")
		})
	}

	runCLI(t, "init", "single", "--openapi", file, "--target", "shared", "--accept", accept, "--skip-tidy")
	t.Chdir("single")
	_, err := execute(t, "add", "Audit", "--consume", "inventory.scans", "--subscription", "audit", "--type", "json")
	if err == nil || !strings.Contains(err.Error(), "inventory.scans already has a plain consumer") || strings.Contains(err.Error(), "pfsub.audit") {
		t.Fatalf("explain the existing plain consumer, got %v", err)
	}
}

// These are calls from the inventory client's original HTTP interface.
// Keep them independent of the importer's own request/example generation.
func TestImportedInventoryClient(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and starts a generated service")
	}
	file := inventorySource(t)
	t.Setenv("GOWORK", "off")
	runCLI(t, "init", "inventory", "--openapi", file, "--accept", "acceptScan=inventory.scans")
	t.Chdir("inventory")
	runCLI(t, "contracts")
	runCLI(t, "doctor")
	token := testEnv(t, ".env")["HATCH_API_TOKEN"]
	if token == "" {
		t.Fatal("missing API credential")
	}
	binary := buildGeneratedService(t)
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	reader, writer := io.Pipe()
	defer func() { _ = reader.Close() }()
	defer func() { _ = writer.Close() }()
	processed := make(chan struct{}, 2)
	go func() {
		scanner := bufio.NewScanner(reader)
		for scanner.Scan() {
			if strings.Contains(scanner.Text(), "Processed Receive1") {
				select {
				case processed <- struct{}{}:
				default:
				}
			}
		}
	}()
	waitProcessed := func() {
		t.Helper()
		select {
		case <-processed:
		case <-time.After(10 * time.Second):
			t.Fatal("no consumer received the imported operation")
		}
	}
	port, stop := startGeneratedService(t, ctx, ".", binary, writer)
	defer stop()
	t.Setenv("APP_SERVER_PORT", port)
	t.Setenv("APP_BIND_HOST", "127.0.0.1")
	runCLI(t, "contracts", "--live")
	client := http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{DisableKeepAlives: true}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	send := func(method, path, body string, want int, headers ...string) (http.Header, string) {
		t.Helper()
		req, err := http.NewRequestWithContext(ctx, method, "http://127.0.0.1:"+port+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+token)
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		for _, pair := range headers {
			name, value, _ := strings.Cut(pair, "=")
			if name == "Host" {
				req.Host = value
			} else if value == "" {
				req.Header.Del(name)
			} else {
				req.Header.Add(name, value)
			}
		}
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = resp.Body.Close() }()
		data, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatal(err)
		}
		if resp.StatusCode != want {
			t.Fatalf("%s %s: got HTTP %d, want %d", method, path, resp.StatusCode, want)
		}
		if strings.Contains(string(data), token) || strings.Contains(string(data), "Private-Sentinel") {
			t.Fatal("private data in response")
		}
		return resp.Header, string(data)
	}
	const site = "X-Site=BER-2"
	const collection = "/v2/berlin/inventory"
	headers, body := send("GET", collection+"?limit=8&tags=glass&tags=green", "", 200, site)
	if headers.Get("X-Page") != "1" || headers.Get("Hatch-Contract") != "preview" || !strings.Contains(body, `"tenant":"berlin"`) || !strings.Contains(body, `"limit":8`) || !strings.Contains(body, `"tags":["glass","green"]`) {
		t.Fatalf("unexpected page: %s", body)
	}
	send("GET", collection, "", 200, site)
	send("GET", collection, "", 400)
	send("GET", collection, "", 400, site, site)
	send("GET", collection+"?limit=101", "", 400, site)
	send("GET", collection+"?limit=4&limit=5", "", 400, site)
	send("GET", collection, "", 401, site, "Authorization=")
	send("GET", collection, "", 501, site, "X-Forwarded-For=192.0.2.1")
	send("GET", collection, "", 501, site, "Host=inventory.example.org")
	send("GET", "/v2/x/inventory", "", 400, site)
	const lot = `{"sku":"AA-8","units":7,"details":{"flags":["L","F"]}}`
	headers, body = send("POST", collection+"?notify=false", lot, 201, site)
	if headers.Get("Hatch-Contract") != "preview" || headers.Get("Hatch-Event") != "" || !strings.Contains(body, `"flags":["L","F"]`) || !strings.Contains(body, `"sku":"AA-8"`) {
		t.Fatalf("unexpected lot: %s", body)
	}
	_, body = send("POST", collection, `{"sku":"AA-8","units":7,"details":{"revision":9223372036854775807}}`, 201, site)
	if !strings.Contains(body, "9223372036854775807") {
		t.Fatal("lost 64-bit identifier precision")
	}
	send("POST", collection, `{"sku":"AA-8","units":7,"details":{"revision":9223372036854775808}}`, 400, site)
	send("POST", collection, `{"sku":"AA-8","units":7,"extra":42}`, 400, site)
	send("POST", collection, `{"sku":"AA-8","units":0}`, 400, site)
	send("POST", collection, `{"sku":"AA-8","units":7,"units":2}`, 400, site)
	send("POST", collection, "", 400, site)
	_, body = send("PATCH", collection+"/AA-8", `{"units":23}`, 200)
	if !strings.Contains(body, `"sku":"AA-8"`) || !strings.Contains(body, `"units":23`) {
		t.Fatal("PATCH response lost path or body fields")
	}
	send("PATCH", collection+"/AA-8", "", 200)
	headers, body = send("DELETE", collection+"/AA-8", "", 204)
	if body != "" || headers.Get("Hatch-Contract") != "preview" {
		t.Fatal("expected an empty 204 preview")
	}
	send("POST", "/v2/berlin/scans", lot, 400, site)
	headers, body = send("POST", "/v2/berlin/scans?notify=true", lot, 202, site)
	if body != "" || headers.Get("Hatch-Event") != "published" || headers.Get("Hatch-Contract") != "" {
		t.Fatal("202 did not acknowledge a real publication")
	}
	waitProcessed()
	if output := runCLI(t, "request", "--operation", "findInventory", "-i", "--param", "path.tenant=berlin", "--param", "header.X-Site=BER-2", "--param", "query.tags=glass", "--param", "query.tags=green", "--omit", "query.limit"); !strings.Contains(output, "Hatch-Contract: preview") || !strings.Contains(output, "X-Page: 1") || strings.Contains(output, "limit") || !strings.Contains(output, "glass") || !strings.Contains(output, "berlin") {
		t.Fatal("request omitted the preview notice")
	}
	if output := runCLI(t, "request", "--operation", "acceptScan", "-i", "--data", lot); !strings.Contains(output, "Hatch-Event: published") {
		t.Fatal("could not publish with the CLI")
	}
	waitProcessed()
}
