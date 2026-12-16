package commands

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/drblury/hatch/internal/dev"
	"github.com/drblury/hatch/internal/scaffold"
	"github.com/drblury/hatch/internal/serviceconfig"
	"github.com/spf13/cobra"
	"golang.org/x/mod/modfile"
)

func NewValidateCmd() *cobra.Command {
	var path string
	var verbose bool
	cmd := &cobra.Command{
		Use: "validate [config-file]", Short: "Validate the effective service environment without connecting",
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) > 0 {
				if cmd.Flags().Changed("config") {
					return errors.New("pass a file path or --config, not both")
				}
				path = args[0]
			} else if !cmd.Flags().Changed("config") {
				if root, err := findProjectRoot(); err == nil {
					path = filepath.Join(root, ".env")
				}
			}
			c, err := effectiveConfig(path, len(args) == 0 && !cmd.Flags().Changed("config"))
			if err != nil {
				return err
			}
			p := c.Protoflow
			cmd.Printf("Configuration valid   ·   %s\n", p.PubSubSystem)
			if verbose {
				cmd.Printf("  Retries       %d  ·  %s to %s\n", p.RetryMaxRetries, p.RetryInitialInterval, p.RetryMaxInterval)
				if p.MetricsEnabled {
					cmd.Printf("  Prometheus    :%d\n", p.MetricsPort)
				}
				if p.WebUIEnabled {
					cmd.Printf("  Dashboard     :%d\n", p.WebUIPort)
				}
				if c.ServerPort != 0 && c.Role != "worker" {
					cmd.Printf("  HTTP API      :%d\n", c.ServerPort)
				}
				if c.Role != "" {
					cmd.Printf("  Process       %s  ·  transactional PostgreSQL\n", c.Role)
					cmd.Printf("  Connections   %d application + %d queue per process\n", c.AppPool, p.PostgresMaxOpenConns)
					cmd.Printf("  SQL limits    %s per statement, %s idle in a transaction\n", p.PostgresTimeouts.Statement, p.PostgresTimeouts.Idle)
					if c.Role != "worker" && c.ServerPort > 0 {
						cmd.Println("  Write retries   keep Idempotency-Key and the request body unchanged")
					}
				}
				cmd.Printf("  Database      %s\n  Key-value     %s\n", c.DB, c.KV)
				cmd.Printf("  MongoDB       %t\n  OTLP          traces=%t metrics=%t logs=%t\n", c.MongoURL != "", c.Tracing, c.OTelMetrics, c.OTelLogs)
			}
			return nil
		},
	}
	cmd.Flags().StringVarP(&path, "config", "c", ".env", "Environment file")
	cmd.Flags().BoolVarP(&verbose, "verbose", "v", false, "Show non-sensitive settings")
	return cmd
}

func effectiveConfig(path string, optional bool) (*serviceconfig.Config, error) {
	defaults := serviceconfig.Defaults{API: true, Telemetry: true, Database: true, Simulator: true}
	p, err := scaffold.LoadProject(filepath.Join(filepath.Dir(path), scaffold.Manifest))
	if err == nil {
		if err = p.Validate(); err != nil {
			return nil, err
		}
		defaults = p.Defaults()
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	return serviceconfig.Load(path, defaults, optional && err == nil)
}

func nativeGo(ctx context.Context, dir string, args ...string) (string, error) {
	proc := exec.CommandContext(ctx, "go", args...)
	proc.Dir = dir
	dev.SetGoEnv(proc)
	data, err := proc.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("go %s: %w\n%s", strings.Join(args, " "), err, data)
	}
	return strings.TrimSpace(string(data)), nil
}

// go-sqlite3 can compile a stub that fails only after launch. Explain the
// local prerequisite before generating keys or bringing up dependencies.
func checkSQLiteBuild(ctx context.Context, dir string) error {
	enabled, err := nativeGo(ctx, dir, "env", "CGO_ENABLED")
	if err != nil {
		return err
	}
	if enabled != "1" {
		return errors.New("SQLite needs CGO_ENABLED=1 and a C compiler. Check go env CGO_ENABLED CC, or run hatch up with Docker Compose")
	}
	return nil
}

func doctorCmd() *cobra.Command {
	var skip, live bool
	cmd := &cobra.Command{
		Use: "doctor", Short: "Check the project, configuration, API contracts and Go tests", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			dir, err := findProjectRoot()
			if err != nil {
				return err
			}
			p, err := scaffold.LoadProject(filepath.Join(dir, scaffold.Manifest))
			if err != nil {
				return err
			}
			plan, err := p.Render()
			if err != nil {
				return fmt.Errorf("invalid %s: %w", scaffold.Manifest, err)
			}
			data, err := os.ReadFile(filepath.Join(dir, "go.mod"))
			if err != nil {
				return err
			}
			if modfile.ModulePath(data) != p.Module {
				return fmt.Errorf("module in go.mod differs from %s", scaffold.Manifest)
			}
			if err = scaffold.CheckWiring(dir, plan); err != nil {
				return err
			}
			cmd.Println("✓ Project recipe, module and registrations")
			hasEvents := false
			if err = scaffold.CheckEvents(dir, plan); errors.Is(err, scaffold.ErrNoEventContract) {
				cmd.Println("  No event contract yet, run hatch events --write to add one")
			} else if err != nil {
				return err
			} else {
				hasEvents = true
				cmd.Println("✓ AsyncAPI event contract")
			}
			var contracts contractSet
			if p.WithAPIWeaver {
				// Older generators didn't link HTTP operations to AsyncAPI.
				// Keep doctor usable during a staged migration.
				_, loadErr := os.Lstat(filepath.Join(dir, "internal", "apicontract", "load.go"))
				switch {
				case loadErr != nil && !errors.Is(loadErr, os.ErrNotExist):
					return loadErr
				case loadErr == nil && hasEvents:
					contracts, err = describeContracts(cmd.Context(), dir, p, plan)
					if err != nil {
						return err
					}
					cmd.Println("✓ OpenAPI indexes, references, schemas and event links")
				default:
					if _, err := indexedAPI(cmd.Context(), dir); err != nil {
						return err
					}
					cmd.Println("✓ OpenAPI indexes, references and schemas")
					cmd.Println("  Older HTTP integration. Use hatch diff to review current event links.")
				}
			}
			c, err := effectiveConfig(filepath.Join(dir, ".env"), true)
			if err != nil {
				return err
			}
			cmd.Printf("✓ Environment (%s)\n", c.Protoflow.PubSubSystem)
			if live {
				if err := showLive(cmd, dir, p, c, 0, false); err != nil {
					return err
				}
				if contracts.HTTP && p.WithInfraEndpoints {
					client, err := projectAPI(cmd.Context(), dir, p)
					if err != nil {
						return err
					}
					if err = contracts.checkLive(cmd.Context(), client); err != nil {
						return err
					}
					cmd.Println("✓ Both contracts match the running service")
				}
			}
			if dev.Workspace(dir) != "off" {
				cmd.Println("  Using this service's go.work. Set GOWORK=off to check the pinned modules.")
			}
			if skip {
				return nil
			}
			if c.Protoflow.PubSubSystem == "sqlite" || p.DB() == "sqlite" {
				if err := checkSQLiteBuild(cmd.Context(), dir); err != nil {
					return err
				}
			}
			if _, err := nativeGo(cmd.Context(), dir, "test", "-mod=readonly", "-count=1", "-timeout=2m", "./..."); err != nil {
				return err
			}
			cmd.Println("✓ Go tests and compilation")
			return nil
		},
	}
	cmd.Flags().BoolVar(&skip, "skip-tests", false, "Skip Go tests and compilation")
	cmd.Flags().BoolVar(&live, "live", false, "Also verify running local HTTP endpoints and dependency ports")
	return cmd
}
