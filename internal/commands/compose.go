package commands

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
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

func executeStack(cmd *cobra.Command, proc *exec.Cmd, p scaffold.Project, op string) error {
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
	var tail composeTail
	proc.Stdout, proc.Stderr = &tail, &tail
	err := proc.Run()
	if err != nil && proc.Err != nil {
		return fmt.Errorf("install Docker Compose to run %s: %w", op, err)
	}
	if err != nil || label == "" {
		out := composeOutput(proc.Dir, p, tail)
		if err != nil {
			return fmt.Errorf("docker compose %s: %w\n%s", op, err, out)
		}
		if out != "" {
			cmd.Println(out)
		}
	}
	return nil
}
