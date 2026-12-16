package commands

import (
	"context"
	"crypto/rand"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// A service generated with both jobs and orders has one receipt store.
// An example job must not be counted as a sale. A paused outgoing route
// must not acknowledge or discard deliveries while its receiver is unset.
func TestSharedDeliveryStack(t *testing.T) {
	selected := os.Getenv("HATCH_TEST_STORES")
	if testing.Short() || !(selected == "all" || slices.Contains(strings.Split(selected, ","), "postgres")) {
		t.Skip("set HATCH_TEST_STORES=postgres to run a private Compose project")
	}
	base := t.TempDir()
	t.Chdir(base)
	runCLI(t, "init", "dispatch", "--target", "kubernetes", "--with-examples", "--set", "sql-max-deliver=1")
	dir := filepath.Join(base, "dispatch")
	t.Chdir(dir)
	runCLI(t, "add", "Notify", "--consume", "notify.due", "--deliver-http")
	project := "hatch-test-" + strings.ToLower(rand.Text())
	docker := func(ctx context.Context, args ...string) (string, error) {
		c := exec.CommandContext(ctx, "docker", append([]string{"compose", "-p", project}, args...)...)
		c.Env = append(os.Environ(), "HATCH_DB_PORT=0")
		c.Dir = dir
		if args[0] == "exec" {
			out, err := c.Output()
			return strings.TrimSpace(string(out)), err
		}
		out, err := c.CombinedOutput()
		return string(out), err
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		defer cancel()
		if _, err := docker(ctx, "down", "--volumes", "--rmi", "local", "--timeout", "10"); err != nil {
			t.Errorf("cleanup %s: %v", project, err)
		}
	})
	if info, err := withPullRetry(t.Context(), "up", func() (string, error) {
		return docker(t.Context(), "up", "--build", "-d", "--wait", "--wait-timeout", "120")
	}); err != nil {
		t.Fatalf("private stack start: %v %s", err, info)
	}
	sql := func(q string) string {
		t.Helper()
		text, err := docker(t.Context(), "exec", "-T", "database", "psql", "-X", "-v", "ON_ERROR_STOP=1", "-Atq", "-U", "hatch", "-d", "hatch", "-c", q)
		if err != nil {
			t.Fatal(err)
		}
		return text
	}
	const price = `'orders.priced','price-1',convert_to('{"id":"invoice-1","sku":"clay","quantity":3,"total_cents":3897,"state":"priced"}','UTF8'),'{}'`
	const insert = `INSERT INTO protoflow.messages(topic,uuid,payload,metadata) VALUES `
	sql(insert + `('example.output','sample-1',convert_to('{"id":"job-1","name":"Beta","state":"processed"}','UTF8'),'{}'),
 ('notify.due','sample-2',convert_to('{"id":"pending"}','UTF8'),'{}'),(` + price + `)`)
	check := func(want string) {
		t.Helper()
		deadline := time.Now().Add(50 * time.Second)
		for {
			counts := sql(`SELECT (SELECT count(*) FROM hatch_receipts),
    (SELECT count(*) FROM hatch_sales),
    (SELECT count(*) FROM hatch_sales WHERE sku='clay' AND orders=1 AND units=3 AND cents=3897),
    (SELECT count(*) FROM protoflow.messages WHERE topic='notify.due' AND retry_count=0 AND locked_until IS NULL),
    (SELECT count(*) FROM protoflow.messages),
    (SELECT count(*) FROM protoflow.dead_letter_queue)`)
			if counts == want {
				return
			}
			if time.Now().After(deadline) {
				t.Fatalf("receipts|SKUs|correct totals|paused|pending|failed = %s, expected %s", counts, want)
			}
			time.Sleep(300 * time.Millisecond)
		}
	}
	check("2|1|1|1|1|0")
	// A committed delivery is acknowledged again with no second effect.
	sql(insert + "(" + price + ")")
	check("2|1|1|1|1|0")
	// New UUID, same receipt ID. Even a second handler execution with a
	// different identity rolls back the increment on the receipt conflict.
	sql(insert + "(" + strings.Replace(price, "price-1", "price-2", 1) + ")")
	check("2|1|1|1|1|1")
	// Same identity, different bytes. Reject it, even with a new receipt ID.
	sql(insert + "(" + strings.Replace(price, "invoice-1", "invoice-2", 1) + ")")
	check("2|1|1|1|1|2")
}
