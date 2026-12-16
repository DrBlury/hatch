// Package gomodule resolves dependencies in generated, standalone Go modules.
package gomodule

import (
	"context"
	"fmt"
	"os/exec"
	"regexp"
	"strings"
	"time"
)

// Tidy leaves proxy and checksum policy to the Go tool. Only the enclosing
// workspace is excluded, even when Hatch itself runs inside a go.work tree.
func Tidy(ctx context.Context, dir string) error {
	return tidy(ctx, func() ([]byte, error) {
		return tidyCommand(ctx, dir).CombinedOutput()
	})
}

func tidyCommand(ctx context.Context, dir string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, "go", "mod", "tidy")
	cmd.Dir = dir
	cmd.Env = append(cmd.Environ(), "GOWORK=off")
	return cmd
}

func tidy(ctx context.Context, run func() ([]byte, error)) error {
	const maxAttempts = 3
	for attempt := 1; ; attempt++ {
		if err := ctx.Err(); err != nil {
			return fmt.Errorf("go mod tidy failed: %w", err)
		}
		output, err := run()
		if cause := ctx.Err(); cause != nil {
			return fmt.Errorf("go mod tidy failed: %w", cause)
		}
		if err == nil {
			return nil
		}
		if attempt == maxAttempts || !transientDownload(string(output)) {
			return fmt.Errorf("go mod tidy failed: %w\n%s", err, output)
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("go mod tidy failed: %w", ctx.Err())
		case <-time.After(time.Duration(attempt) * 250 * time.Millisecond):
		}
	}
}

// Limit retries to checksum tiles, lookups and Go module proxy endpoints.
// The Go command distinguishes opening a request (Get) from losing
// an archive mid-transfer (read). A generic network error is insufficient.
var download = regexp.MustCompile(`(?:^|: )(?:reading |Get "|read ")` +
	`(?:https?://sum\.golang\.org/(?:tile|lookup)/` +
	`|https?://[^"\s]+/(?:@v/|@latest|sumdb/[^"/\s]+/(?:tile|lookup)/))` +
	`[^"\s]*"?: (.+)$`)
var temporary = regexp.MustCompile(`^(?:` +
	`stream error: stream ID [0-9]+; (?:INTERNAL_ERROR|REFUSED_STREAM); received from peer` +
	`|(?:read tcp \S+: read: )?connection reset by peer` +
	`|(?:dial tcp \S+: )?i/o timeout|net/http: TLS handshake timeout|unexpected EOF)$`)

// Fail closed on mixed diagnostics. The Go tool can report several module
// failures in one invocation, including a permanent checksum mismatch.
func transientDownload(output string) bool {
	retry := false
	for raw := range strings.SplitSeq(output, "\n") {
		line := strings.TrimSpace(raw)
		switch {
		case strings.Contains(line, "checksum mismatch"), strings.Contains(line, "SECURITY ERROR"):
			return false
		case line == "", strings.HasPrefix(line, "go: downloading "),
			strings.HasPrefix(line, "go: finding module for package "), strings.HasPrefix(line, "go: found "):
			continue
		case strings.HasSuffix(line, " imports"), strings.HasSuffix(line, " tested by"), strings.HasSuffix(line, " requires"):
			continue
		}
		match := download.FindStringSubmatch(line)
		if match == nil || !temporary.MatchString(match[1]) {
			return false
		}
		retry = true
	}
	return retry
}
