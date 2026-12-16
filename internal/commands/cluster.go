package commands

import (
	"bufio"
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/drblury/hatch/internal/scaffold"
	"github.com/drblury/hatch/internal/serviceconfig"
	"github.com/spf13/cobra"
)

// clusterCmd only prepares local inputs. Never open a Kubernetes client or
// read an existing .env, the parent shell or the current cluster's Secrets.
func clusterCmd() *cobra.Command {
	var initPath, checkPath, kind string
	var machine bool
	var available int32
	cmd := &cobra.Command{
		Use: "cluster", Aliases: []string{"k8s"}, Short: "Plan Kubernetes inputs and check private Secret files offline",
		Long:    "Review the generated chart and its credential names. Create a new private env file outside this service or check one without connecting. The check cannot verify grants, network access, certificates or recipient behavior.",
		Example: "  hatch cluster\n  hatch cluster --budget 64\n  hatch cluster --init ../service.env\n  hatch cluster --check ../service.env\n  hatch cluster --for scaler --init ../scaler.env",
		Args:    cobra.NoArgs, RunE: func(cmd *cobra.Command, args []string) error {
			dir, p, err := currentProject()
			if err != nil {
				return err
			}
			if !p.Kubernetes() {
				return errors.New("this service needs a chart generated with --target kubernetes")
			}
			if !p.WithAPIWeaver && len(p.ConsumerTopics()) == 0 {
				return errors.New("add a handler before deploying, for example hatch add First --type json --consume events.in")
			}
			if cmd.Flags().Changed("budget") {
				return printBudget(cmd, p, int(available), machine)
			}
			spec, err := clusterInputs(p, kind)
			if err != nil {
				return err
			}
			action := "plan"
			switch {
			case cmd.Flags().Changed("init"):
				if err = writeInputs(dir, initPath, spec); err != nil {
					return err
				}
				action = "created"
			case cmd.Flags().Changed("check"):
				if err = checkInputs(p, kind, checkPath, spec.Keys); err != nil {
					return err
				}
				action = "checked"
			}
			if machine {
				return printJSON(cmd, map[string]any{"action": action, "target": p.Target, "secret": spec.Name, "keys": spec.Keys, "generated": spec.Generate, "topics": p.ConsumerTopics(), "scaling": p.ScaleMode(), "chart_defaults": p.ReplicaPlan()})
			}
			cmd.Printf("%s   ·   %s   ·   values hidden\n", p.ProjectName, spec.Name)
			var fill []string
			for _, key := range spec.Keys {
				hint := "supply a value"
				if slices.Contains(spec.Generate, key) {
					hint = "random on --init"
				} else {
					fill = append(fill, key)
				}
				if action == "checked" {
					hint = "present"
				}
				cmd.Printf("  %-36s %s\n", key, hint)
			}
			switch action {
			case "created":
				cmd.Printf("Created a private file. Fill in %s, then run hatch cluster --for %s --check FILE.\n", strings.Join(fill, ", "), kind)
			case "checked":
				cmd.Println("Input checks passed offline. Verify network access, database permissions and trust before installing.")
			default:
				plan := p.ReplicaPlan()
				cmd.Printf("\nChart defaults   ·   %s\n", plan.Summary())
				cmd.Printf("Reserve %d more for rollout surge plus room for terminating pods, operations and any scaler.\n", plan.Surge)
				cmd.Println("Use hatch cluster --budget N to fit a connection limit. Leave room for other clients.")
				cmd.Println("The default 15s SQL and idle transaction limits help release locks held by frozen workers.")
				cmd.Println("Use --init FILE outside the service to prepare this Secret. Keep credentials out of Git.")
				if p.ScaleMode() != "fixed" {
					cmd.Println("KEDA also needs a separate read-only login. See hatch cluster --for scaler.")
				}
				if p.SendsHTTP() {
					cmd.Println("Review the recipient's idempotency contract, then use hatch cluster --for recipient.")
				}
				cmd.Println("Follow deploy/README.md to install. No cluster has been changed.")
			}
			return nil
		},
	}
	f := cmd.Flags()
	f.StringVar(&kind, "for", "service", "Secret role (service, scaler or recipient)")
	f.StringVar(&initPath, "init", "", "Create a new file outside the service with fresh application keys")
	f.StringVar(&checkPath, "check", "", "Check the exact entries for kubectl --from-env-file without showing their values")
	f.BoolVar(&machine, "json", false, "Print a value-free summary as JSON")
	f.Int32Var(&available, "budget", 0, "Estimate Helm settings from PostgreSQL connections available to running and surge pods")
	cmd.MarkFlagsMutuallyExclusive("init", "check", "budget")
	cmd.MarkFlagsMutuallyExclusive("for", "budget")
	complete(cmd, "for", []string{"service", "scaler", "recipient"})
	return cmd
}

func printBudget(cmd *cobra.Command, p scaffold.Project, available int, machine bool) error {
	if available < 1 {
		return errors.New("use --budget with the positive number of database connections reserved for running and surge pods")
	}
	sizing := p.SizeConnections(available)
	if machine {
		return printJSON(cmd, sizing)
	}
	cmd.Printf("PostgreSQL   ·   %d available   ·   %d with chart defaults and surge\n", available, sizing.Default)
	cmd.Println("Exclude terminating pods, the scaler, administration and other clients from the available count.")
	switch {
	case !sizing.Fits:
		cmd.Printf("Allow at least %d connections to keep two slots per deployment and room for rollout. Request more capacity or review availability with your operator.\n", sizing.Minimum)
	case sizing.HelmSet == "":
		cmd.Println("The default pools and replica limits fit this budget.")
	default:
		cmd.Printf("Plan for %d connections including surge. Review this Helm override before deploying.\n  --set %s\n", sizing.Required, sizing.HelmSet)
		if sizing.Queue == 3 {
			cmd.Println("Smaller pools allow one queue transaction per pod at a time. Test throughput and latency.")
		}
		if sizing.Workers < p.ReplicaPlan().MaxWorkers {
			cmd.Println("Fewer workers can increase queue wait time. Monitor the oldest pending message.")
		}
	}
	cmd.Println("Estimate only. No cluster access, file edits or custom Helm values.")
	return nil
}

type clusterSpec struct {
	Name           string
	Keys, Generate []string
}

func clusterInputs(p scaffold.Project, kind string) (clusterSpec, error) {
	switch kind {
	case "service":
		s := clusterSpec{Name: "hatch-service", Keys: p.ClusterSecretKeys()}
		if p.WithAPIWeaver {
			s.Keys = append(s.Keys, "HATCH_API_TOKEN")
			if p.Operations() == "replay" {
				s.Keys = append(s.Keys, "PROTOFLOW_OPERATIONS_TOKEN")
			}
		}
		for _, secret := range p.Secrets() {
			if secret.Rotatable {
				s.Generate = append(s.Generate, secret.Key)
			}
		}
		return s, nil
	case "scaler":
		return clusterSpec{Name: "hatch-scaler", Keys: []string{"KEDA_DATABASE_URL"}}, nil
	case "recipient":
		return clusterSpec{Name: "hatch-recipient", Keys: []string{"HATCH_DELIVERY_URL", "HATCH_DELIVERY_TOKEN"}}, nil
	}
	return clusterSpec{}, errors.New("choose --for service, scaler or recipient")
}

// Walk the actual parent chain. Symlinks and case-insensitive paths must
// not direct a new credential into the service or its source exports.
func outsideService(dir, path string) (string, error) {
	if strings.TrimSpace(path) == "" {
		return "", errors.New("choose a new file outside the service")
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	project, err := os.Stat(dir)
	if err != nil {
		return "", err
	}
	parent, err := filepath.EvalSymlinks(filepath.Dir(abs))
	if err != nil {
		return "", errors.New("choose an existing private directory outside the service")
	}
	for current := parent; ; current = filepath.Dir(current) {
		info, err := os.Stat(current)
		if err != nil {
			return "", err
		}
		if os.SameFile(info, project) {
			return "", errors.New("keep Kubernetes secrets outside this service and outside Git")
		}
		if filepath.Dir(current) == current {
			break
		}
	}
	return filepath.Join(parent, filepath.Base(abs)), nil
}

func writeInputs(dir, path string, spec clusterSpec) error {
	dest, err := outsideService(dir, path)
	if err != nil {
		return err
	}
	var buf bytes.Buffer
	fmt.Fprintf(&buf, "# %s - keep private, supply missing values and use kubectl --from-env-file\n", spec.Name)
	for _, key := range spec.Keys {
		value := ""
		if slices.Contains(spec.Generate, key) {
			var secret [32]byte
			rand.Read(secret[:])
			value = hex.EncodeToString(secret[:])
		}
		fmt.Fprintf(&buf, "%s=%s\n", key, value)
	}
	f, err := os.OpenFile(dest, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if errors.Is(err, fs.ErrExist) {
		return errors.New("file already exists, use --check to verify it or choose a new path")
	}
	if err != nil {
		return err
	}
	_, err = buf.WriteTo(f)
	return errors.Join(err, f.Close())
}

// kubectl treats quotes and inline comments literally and can read a bare
// key from the shell. Accept only unambiguous single-line KEY=value entries.
func clusterValues(path string, keys []string) (map[string]string, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > 256<<10 {
		return nil, errors.New("expected a regular file no larger than 256 KiB")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil || !os.SameFile(info, opened) {
		return nil, errors.New("file changed while checking")
	}
	s := bufio.NewScanner(io.LimitReader(f, (256<<10)+1))
	values := map[string]string{}
	for line := 1; s.Scan(); line++ {
		raw := s.Text()
		if raw == "" || strings.HasPrefix(raw, "#") {
			continue
		}
		key, v, ok := strings.Cut(raw, "=")
		if !ok || !slices.Contains(keys, key) {
			return nil, fmt.Errorf("line %d must be a listed KEY=value, without export or extra keys", line)
		}
		if _, ok = values[key]; ok {
			return nil, fmt.Errorf("duplicate %s", key)
		}
		if v != strings.TrimSpace(v) || strings.ContainsAny(v, "\r\x00") || strings.HasPrefix(v, "'") || strings.HasPrefix(v, "\"") || strings.Contains(v, " #") {
			return nil, fmt.Errorf("use an unquoted %s without leading spaces or inline comments", key)
		}
		values[key] = v
	}
	if err = s.Err(); err != nil {
		return nil, errors.New("could not read a single-line env file")
	}
	for _, key := range keys {
		if values[key] == "" {
			return nil, fmt.Errorf("supply %s before installing", key)
		}
	}
	return values, nil
}

func checkInputs(p scaffold.Project, kind, path string, keys []string) error {
	values, err := clusterValues(path, keys)
	if err != nil {
		return err
	}
	if kind == "recipient" {
		_, err := serviceconfig.ValidateRecipient(values["HATCH_DELIVERY_URL"], values["HATCH_DELIVERY_TOKEN"])
		return err
	}
	if kind == "scaler" {
		if err := serviceconfig.ValidateFile(map[string]string{"HATCH_ROLE": "worker", "HATCH_IN_CLUSTER": "1", "DATABASE_URL": values["KEDA_DATABASE_URL"]},
			serviceconfig.Defaults{Name: p.ProjectName, Distributed: true, DB: "postgres", Transport: "postgres", Metrics: true}); err != nil {
			return errors.New("KEDA_DATABASE_URL needs a PostgreSQL connection with sslmode=verify-full. Use a separate read-only login")
		}
		return nil
	}
	values["HATCH_IN_CLUSTER"] = "1"
	roles := []string{"worker"}
	if p.WithAPIWeaver {
		roles = append(roles, "api")
	}
	for _, role := range roles {
		v := maps.Clone(values)
		v["HATCH_ROLE"] = role
		if role == "worker" && p.WithAPIWeaver {
			delete(v, "HATCH_API_TOKEN")
			delete(v, "PROTOFLOW_OPERATIONS_TOKEN")
		}
		if err := serviceconfig.ValidateFile(v, p.Defaults()); err != nil {
			return fmt.Errorf("%s settings: %w", role, err)
		}
	}
	return nil
}
