package gomodule

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

// The Go tool uses this form on an interrupted module archive read,
// after a proxy has already returned the response headers.
const archiveFailure = "go: downloading example.org/store v1.2.3\ngo: shop/internal/kv imports\n\texample.org/store: example.org/store@v1.2.3: read \"https://proxy.golang.org/example.org/store/@v/v1.2.3.zip\": stream error: stream ID 3; INTERNAL_ERROR; received from peer\n"
const tileFailure = "github.com/lithammer/shortuuid/v3@v3.0.7: verifying module: using key sum.golang.org+c987407f: github.com/lithammer/shortuuid/v3@v3.0.7: reading https://sum.golang.org/tile/8/0/x016/842: stream error: stream ID 99; INTERNAL_ERROR; received from peer\r\n"
const lookupFailure = "github.com/nats-io/nats.go@v1.37.0: verifying module: github.com/nats-io/nats.go@v1.37.0: reading https://sum.golang.org/lookup/github.com/nats-io/nats.go@v1.37.0: stream error: stream ID 139; INTERNAL_ERROR; received from peer\n"

func TestTransientDownload(t *testing.T) {
	for _, output := range []string{
		tileFailure, lookupFailure, archiveFailure,
		"go: downloading github.com/nats-io/nats.go v1.37.0\r\ngo: demo imports\r\n\t" + tileFailure + lookupFailure,
		`go: Get "https://proxy.golang.org/example.org/store/@v/v1.0.0.zip": read tcp 127.0.0.1:12->127.0.0.1:80: read: connection reset by peer`,
		"go: reading https://proxy.example.org/cache/example.org/store/@v/v1.0.0.mod: unexpected EOF",
		"go: reading https://proxy.example.org/sumdb/sum.golang.org/tile/8/1/010: i/o timeout",
	} {
		if !transientDownload(output) {
			t.Errorf("missed transient failure: %s", output)
		}
	}
	for _, output := range []string{
		"", "go: downloading example.org/store v1.2.3",
		"stream error: stream ID 139; INTERNAL_ERROR; received from peer",
		`Get "https://example.org/api": unexpected EOF`,
		"go: reading https://sum.golang.org/lookup/module@v1: 404 Not Found",
		"go: reading https://proxy.golang.org/example.org/store/@v/v1.0.0.zip: x509: certificate signed by unknown authority",
		"go: verifying module: invalid signature",
		"go: errors parsing go.mod",
		"fatal: unable to access repository: connection reset by peer",
		tileFailure + "verifying example.org/store@v1.0.0: checksum mismatch",
		"SECURITY ERROR\n" + lookupFailure,
		archiveFailure + "go: module example.org/missing: unknown revision v1.3.0",
		archiveFailure + "checksum mismatch",
		`read "https://example.org/api": unexpected EOF`,
		lookupFailure + "go: module example.org/missing: unknown revision v1.0.0",
		"main.go:20: syntax error\n" + lookupFailure,
		"FAIL\tservice/internal/app\n" + tileFailure,
	} {
		if transientDownload(output) {
			t.Errorf("unexpected retry: %s", output)
		}
	}
}

func TestTidyAttemptLimit(t *testing.T) {
	failed := errors.New("go failed")
	for _, tc := range []struct {
		name    string
		replies []string
		want    string
	}{
		{"recovered", []string{tileFailure, lookupFailure, ""}, ""},
		{"interrupted zip", []string{archiveFailure, ""}, ""},
		{"interrupted then checksum failure", []string{archiveFailure, "checksum mismatch"}, "checksum mismatch"},
		{"exhausted", []string{tileFailure, tileFailure, lookupFailure}, lookupFailure},
		{"permanent", []string{"checksum mismatch"}, "checksum mismatch"},
		{"stop on changed error", []string{lookupFailure, "SECURITY ERROR"}, "SECURITY ERROR"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				attempts := 0
				err := tidy(t.Context(), func() ([]byte, error) {
					if attempts == len(tc.replies) {
						t.Fatal("unexpected extra attempt")
					}
					reply := tc.replies[attempts]
					attempts++
					if reply == "" {
						return nil, nil
					}
					return []byte(reply), failed
				})
				if attempts != len(tc.replies) {
					t.Errorf("got %d attempts", attempts)
				}
				if tc.want == "" {
					if err != nil {
						t.Error(err)
					}
				} else if !errors.Is(err, failed) || !strings.Contains(err.Error(), tc.want) {
					t.Errorf("lost final failure: %v", err)
				}
			})
		})
	}
}

func TestCancellation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		time.AfterFunc(50*time.Millisecond, cancel)
		start := time.Now()
		attempts := 0
		run := func() ([]byte, error) { attempts++; return []byte(tileFailure), errors.New("go failed") }
		if err := tidy(ctx, run); !errors.Is(err, context.Canceled) || time.Since(start) != 50*time.Millisecond {
			t.Fatalf("did not interrupt backoff: %v", err)
		}
		if err := tidy(ctx, run); !errors.Is(err, context.Canceled) || attempts != 1 {
			t.Fatalf("tried running while cancelled: %v (%d attempts)", err, attempts)
		}
	})
}

func TestTidyCommand(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("GOWORK", dir+"/go.work")
	t.Setenv("GOSUMDB", "sum.golang.org")
	t.Setenv("GOPROXY", "https://proxy.example.org")
	t.Setenv("GONOSUMDB", "private.example.org")
	cmd := tidyCommand(t.Context(), dir)
	if cmd.Dir != dir || !slices.Equal(cmd.Args, []string{"go", "mod", "tidy"}) {
		t.Fatal("incorrect tidy invocation")
	}
	env := cmd.Environ()
	for _, setting := range []string{"GOWORK=off", "GOSUMDB=sum.golang.org", "GOPROXY=https://proxy.example.org", "GONOSUMDB=private.example.org"} {
		if !slices.Contains(env, setting) {
			t.Errorf("missing %s", setting)
		}
	}
}

func TestTidyIgnoresParentWorkspace(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("GOWORK", filepath.Join(dir, "missing.work"))
	t.Setenv("GOPROXY", "off")
	for name, body := range map[string]string{
		"go.mod":     "module example.org/service\n\ngo 1.26.0\n",
		"service.go": "package service\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := Tidy(t.Context(), dir); err != nil {
		t.Fatal(err)
	}
}

func TestCancellationDuringAttempt(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	err := tidy(ctx, func() ([]byte, error) {
		cancel()
		return []byte(lookupFailure), errors.New("killed")
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected cancellation: %v", err)
	}
}
