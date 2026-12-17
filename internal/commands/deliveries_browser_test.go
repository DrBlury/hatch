package commands

import (
	"context"
	"os/exec"
	"strings"
	"testing"
)

// Use one fresh browser context for each authorization mode. Keep the
// throwaway key out of command arguments and browser launch variables.
func reviewBrowser(t *testing.T, ctx context.Context, script, engine, origin, issuer, reader, submission string) {
	t.Helper()
	cmd := exec.CommandContext(ctx, "node", script, engine, origin, issuer, submission)
	filtered := []string{}
	for _, pair := range cmd.Environ() {
		key, _, _ := strings.Cut(pair, "=")
		switch key {
		case traceReader, traceOperator, "HATCH_API_TOKEN", "HATCH_DB_PASSWORD":
			continue
		}
		filtered = append(filtered, pair)
	}
	cmd.Env = filtered
	cmd.Stdin = strings.NewReader(reader)
	if out, err := cmd.CombinedOutput(); err != nil {
		if engine == "webkit" && cmd.ProcessState != nil && cmd.ProcessState.ExitCode() == 12 {
			t.Log("WebKit requires the normal login home and default keychain. Testing Chromium instead.")
			reviewBrowser(t, ctx, script, "chromium", origin, issuer, reader, submission)
			return
		}
		t.Fatalf("delivery browser %s: %v\n%s", engine, err, out)
	}
}
