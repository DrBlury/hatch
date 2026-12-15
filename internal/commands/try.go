package commands

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/drblury/hatch/internal/ui"
	"github.com/spf13/cobra"
)

func tryCmd() *cobra.Command {
	var data string
	var cloud bool
	cmd := &cobra.Command{
		Use: "try <topic>", Short: "Run one message through your handlers on a local channel", Args: cobra.ExactArgs(1),
		Long:    "Run the project's Go code with a temporary in-memory transport and store. Custom handlers can still have their own side effects.",
		Example: "  hatch try jobs.in --data '{\"id\":\"demo\",\"message\":\"hello\"}'\n  hatch try payments.new --cloudevent < payment.json",
		RunE: func(cmd *cobra.Command, args []string) error {
			root, err := findProjectRoot()
			if err != nil {
				return err
			}
			if _, err = os.Stat(filepath.Join(root, "cmd", "try", "main.go")); err != nil {
				return fmt.Errorf("this project has no local event runner: %w", err)
			}
			input := cmd.InOrStdin()
			if cmd.Flags().Changed("data") {
				input = strings.NewReader(data)
			} else if ui.Interactive() {
				return errors.New("pass --data or pipe a payload to hatch try")
			}
			run := []string{"run", "-mod=readonly", "./cmd/try"}
			if cloud {
				run = append(run, "-cloudevent")
			}
			proc := exec.CommandContext(cmd.Context(), "go", append(run, "--", args[0])...)
			proc.Dir = root
			proc.Env = append(os.Environ(), "GOWORK=off")
			proc.Stdin = input
			proc.Stdout = cmd.OutOrStdout()
			proc.Stderr = cmd.ErrOrStderr()
			return proc.Run()
		},
	}
	cmd.Flags().StringVar(&data, "data", "", "Payload (defaults to standard input)")
	cmd.Flags().BoolVar(&cloud, "cloudevent", false, "Wrap a JSON payload as a CloudEvent")
	return cmd
}
