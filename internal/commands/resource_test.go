package commands

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// Extend an existing service, including its registry, OpenAPI spec and recipe.
// This uses the same operations as the built-in catalog starter.
func addCatalog(t *testing.T) {
	t.Helper()
	runCLI(t, "add", "Inventory", "--type", "json", "--consume", "products.changed")
	runCLI(t, "api", "add-resource", "Product", "--path", "/products", "--properties", "sku:string:required,title:string:required,price_cents:integer:required,available:boolean", "--publish", "products.changed")
}

type product struct {
	ID       string `json:"id"`
	Revision int    `json:"revision"`
	Data     struct {
		SKU   string `json:"sku"`
		Price int    `json:"price_cents"`
	} `json:"data"`
}

// exerciseCatalog returns a final read and delete check. The Compose test can
// restart the process first to prove that MongoDB persisted the winning edit.
func exerciseCatalog(t *testing.T, client *http.Client, base string) func() {
	t.Helper()
	call := func(method, path, data, etag string, expected int) (http.Header, []byte) {
		t.Helper()
		req, err := http.NewRequestWithContext(t.Context(), method, base+path, strings.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		if data != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		if etag != "" {
			req.Header.Set("If-Match", etag)
		}
		res, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = res.Body.Close() }()
		body, err := io.ReadAll(res.Body)
		if err != nil || res.StatusCode != expected {
			t.Fatalf("%s %s: %v status %d, want %d: %.300s", method, path, err, res.StatusCode, expected, body)
		}
		return res.Header, body
	}
	const valid = `{"sku":"clay","title":"Sculpting clay","price_cents":1299}`
	call("POST", "/products", `{"wrong":true}`, "", 400)
	headers, raw := call("POST", "/products", valid, "", 201)
	path := headers.Get("Location")
	var created product
	if err := json.Unmarshal(raw, &created); err != nil || created.ID == "" || path != "/products/"+created.ID || created.Data.Price != 1299 || headers.Get("ETag") != `"1"` || headers.Get("Hatch-Event") != "published" {
		t.Fatalf("product creation: %v %v %s", err, headers, raw)
	}
	call("PUT", path, `{"sku":"wrong"}`, `"1"`, 400)
	const writes = 40
	statuses := make([]int, writes)
	var group sync.WaitGroup
	for i := range writes {
		group.Go(func() {
			payload := fmt.Sprintf(`{"sku":"clay","title":"Sculpting clay","price_cents":%d}`, 100+i)
			req, err := http.NewRequestWithContext(t.Context(), "PUT", base+path, strings.NewReader(payload))
			if err != nil {
				t.Error(err)
				return
			}
			req.Header.Set("If-Match", `"1"`)
			req.Header.Set("Content-Type", "application/json")
			res, err := client.Do(req)
			if err != nil {
				t.Error(err)
				return
			}
			defer func() { _ = res.Body.Close() }()
			_, _ = io.Copy(io.Discard, res.Body)
			statuses[i] = res.StatusCode
		})
	}
	group.Wait()
	winner := slices.Index(statuses, 200)
	if winner < 0 {
		t.Fatalf("no successful write: %v", statuses)
	}
	for i, status := range statuses {
		if i != winner && status != 412 {
			t.Fatalf("lost update at %d: %v", i, statuses)
		}
	}
	call("DELETE", path, "", `"1"`, 412)
	ids := []string{created.ID}
	for range 7 {
		_, body := call("POST", "/products", valid, "", 201)
		var p product
		if err := json.Unmarshal(body, &p); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, p.ID)
	}
	slices.Sort(ids)
	var seen []string
	cursor := ""
	for range 3 {
		url := "/products?limit=3"
		if cursor != "" {
			url += "&after=" + cursor
		}
		_, raw := call("GET", url, "", "", 200)
		var page struct {
			Items []product
			Next  string
		}
		if err := json.Unmarshal(raw, &page); err != nil || len(page.Items) > 3 {
			t.Fatalf("page %s: %v", raw, err)
		}
		for _, item := range page.Items {
			seen = append(seen, item.ID)
		}
		cursor = page.Next
	}
	if cursor != "" || !slices.Equal(ids, seen) {
		t.Fatalf("unexpected pages: got %v want %v", seen, ids)
	}
	call("GET", "/products?limit=101", "", "", 400)
	return func() {
		t.Helper()
		hdr, body := call("GET", path, "", "", 200)
		var r product
		if err := json.Unmarshal(body, &r); err != nil || hdr.Get("ETag") != `"2"` || r.Revision != 2 || r.Data.Price != 100+winner || r.Data.SKU != "clay" {
			t.Fatalf("winning edit: %v %s", err, body)
		}
		call("DELETE", path, "", `"2"`, 204)
		call("GET", path, "", "", 404)
		call("DELETE", path, "", "*", 412)
	}
}

func awaitNotifications(t *testing.T, client *http.Client, url string, want int) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	var processed int
	for time.Now().Before(deadline) {
		res, err := client.Get(url + "/api/handlers")
		if err != nil {
			t.Fatal(err)
		}
		var stats []struct {
			Name  string
			Stats struct {
				Count int `json:"messages_processed"`
			}
		}
		err = json.NewDecoder(res.Body).Decode(&stats)
		_ = res.Body.Close()
		if err != nil {
			t.Fatal(err)
		}
		for _, s := range stats {
			if s.Name == "inventory" {
				processed = s.Stats.Count
			}
		}
		if processed == want {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("received %d of %d change notifications", processed, want)
}
