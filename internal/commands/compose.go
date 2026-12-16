package commands

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
	"unicode"

	"github.com/drblury/hatch/internal/scaffold"
	"github.com/drblury/hatch/internal/serviceconfig"
	"github.com/drblury/hatch/internal/ui"
	"github.com/spf13/cobra"
)

const tailLimit = 96 << 10

// Keep just the useful tail when Docker emits many megabytes of build output.
type composeTail []byte

func (b *composeTail) Write(p []byte) (int, error) {
	n := len(p)
	if n >= tailLimit {
		*b = append((*b)[:0], p[n-tailLimit:]...)
	} else {
		if overflow := len(*b) + n - tailLimit; overflow > 0 {
			*b = (*b)[overflow:]
		}
		*b = append(*b, p...)
	}
	return n, nil
}

func composeOutput(root string, p scaffold.Project, raw []byte) string {
	values, _ := serviceconfig.ReadEnv(filepath.Join(root, ".env"))
	text := string(raw)
	if len(raw) == tailLimit {
		_, tail, _ := strings.Cut(text, "\n")
		text = "… earlier Docker output omitted\n" + tail
	}
	for _, key := range p.Secrets() {
		for _, v := range []string{values[key.Key], os.Getenv(key.Key)} {
			if v != "" {
				text = strings.ReplaceAll(text, v, "[hidden]")
			}
		}
	}
	// Container logs are untrusted terminal input. Preserve line breaks and tabs.
	return strings.TrimSpace(strings.Map(func(r rune) rune {
		if r != '\n' && r != '\t' && unicode.IsControl(r) {
			return -1
		}
		return r
	}, text))
}

// Retry a lost connection during image resolution once. Do not retry
// application startup, health checks, build failures or denied pulls.
func withPullRetry(ctx context.Context, action string, call func() (string, error)) (string, error) {
	out, err := call()
	if err == nil || (action != "up" && action != "deps") || !interruptedImagePull(out) {
		return out, err
	}
	select {
	case <-ctx.Done():
		return "", ctx.Err()
	case <-time.After(2 * time.Second):
		return call()
	}
}

func interruptedImagePull(out string) bool {
	// Multiple images can fail in one attempt. A separate permanent
	// failure needs intervention even if one of the reads timed out.
	for _, stop := range []string{"unauthorized:", "denied:", "manifest unknown", "too many requests", "x509:", "unhealthy"} {
		if strings.Contains(out, stop) {
			return false
		}
	}
	for line := range strings.SplitSeq(out, "\n") {
		if !strings.Contains(line, "docker.io/") || !strings.Contains(line, "failed to resolve reference") {
			continue
		}
		if strings.Contains(line, "connection reset by peer") ||
			strings.Contains(line, "TLS handshake timeout") ||
			strings.Contains(line, "i/o timeout") {
			return true
		}
	}
	return false
}

func executeStack(cmd *cobra.Command, root string, p scaffold.Project, op string, args, env []string) error {
	label := map[string]string{
		"up":   "Building and starting the service",
		"deps": "Starting dependencies",
		"down": "Stopping the stack and keeping data",
	}[op]
	if label != "" {
		if op != "down" && p.HasServices() {
			label += fmt.Sprintf("  ·  %d dependencies", len(p.Dependencies()))
		}
		if ui.AutoLaunch() && !terminalOptions(cmd, false).NoMotion {
			spinner := ui.NewSpinner(label)
			spinner.Start()
			defer spinner.Stop()
		} else {
			cmd.Println(label + "…")
		}
	}
	out, err := withPullRetry(cmd.Context(), op, func() (string, error) {
		proc := exec.CommandContext(cmd.Context(), "docker", args...)
		if proc.Err != nil {
			return "", fmt.Errorf("install Docker Compose to run %s: %w", op, proc.Err)
		}
		proc.Dir, proc.Env = root, env
		var tail composeTail
		proc.Stdout, proc.Stderr = &tail, &tail
		runErr := proc.Run()
		if runErr != nil || label == "" {
			return composeOutput(root, p, tail), runErr
		}
		return "", nil
	})
	if err != nil {
		if out == "" {
			return err
		}
		if hint := composePortHint(op, out); hint != "" {
			return fmt.Errorf("%s\nDocker Compose: %w", hint, err)
		}
		if (op == "up" || op == "deps") && interruptedImagePull(out) {
			return fmt.Errorf("lost the connection to Docker Hub twice. Check your connection, then run hatch stack %s again: %w\n%s", op, err, out)
		}
		return fmt.Errorf("docker compose %s: %w\n%s", op, err, out)
	}
	if out != "" {
		cmd.Println(out)
	}
	return nil
}
