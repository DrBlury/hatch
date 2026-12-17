package commands

import (
	"context"
	"database/sql"
	"errors"
	"net"
	"net/url"
	"os"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/drblury/hatch/internal/dbplan"
	"github.com/drblury/hatch/internal/scaffold"
	"github.com/drblury/hatch/internal/serviceconfig"
	"github.com/drblury/protoflow/transport/postgres"
	"github.com/lib/pq"
	"github.com/spf13/cobra"
)

type liveDatabase struct {
	file, service, ca, via string
	machine, oidc          bool
	timeout                time.Duration
}

func (f *liveDatabase) bind(cmd *cobra.Command) {
	flags := cmd.Flags()
	flags.StringVar(&f.service, "service-file", "", "Owner-only env file prepared by hatch cluster --init")
	flags.StringVar(&f.file, "database-file", "", "Separate owner-only file with only DATABASE_URL, e.g. a migration login")
	cmd.MarkFlagsMutuallyExclusive("service-file", "database-file")
	flags.StringVar(&f.ca, "ca", "", "Trusted PostgreSQL CA file on this computer when using a private root")
	flags.StringVar(&f.via, "via", "", "Use an existing loopback TCP tunnel (127.0.0.1:PORT) while verifying the original server name")
	flags.BoolVar(&f.machine, "json", false, "Print a value-free report as JSON")
	flags.BoolVar(&f.oidc, "oidc", false, "Use a service Secret prepared for individual sign-in")
	flags.DurationVar(&f.timeout, "timeout", 45*time.Second, "Deadline for all checks (1s–5m)")
}

func (f liveDatabase) project() (scaffold.Project, error) {
	_, p, err := currentProject()
	if err != nil {
		return p, err
	}
	if !p.Distributed() {
		return p, errors.New("live database checks require a shared or Kubernetes service")
	}
	if f.file == "" && f.service == "" {
		return p, errors.New("supply an explicit private --service-file, or see --help for a dedicated database login")
	}
	if f.timeout < time.Second || f.timeout > 5*time.Minute {
		return p, errors.New("choose --timeout from 1s to 5m")
	}
	if f.oidc && f.file != "" {
		return p, errors.New("use --oidc only with --service-file")
	}
	return p, nil
}

func livePrivateFile(file string) error {
	info, err := os.Lstat(file)
	if err != nil || !info.Mode().IsRegular() || runtime.GOOS != "windows" && info.Mode().Perm()&0077 != 0 {
		return errors.New("use a regular, owner-only input file (chmod 600)")
	}
	return nil
}

func (f liveDatabase) address(p scaffold.Project, scaler string) (string, error) {
	file, key, kind := f.service, "DATABASE_URL", "service"
	if f.oidc {
		kind = "service-oidc"
	}
	if scaler != "" {
		file, key, kind = scaler, "KEDA_DATABASE_URL", "scaler"
	} else if f.file != "" {
		file, kind = f.file, "database"
	}
	if err := livePrivateFile(file); err != nil {
		return "", err
	}
	keys := []string{key}
	if kind != "database" {
		spec, err := clusterInputs(p, kind)
		if err != nil {
			return "", err
		}
		keys = spec.Keys
		if err = checkInputs(p, kind, file, keys); err != nil {
			return "", err
		}
	}
	entries, err := clusterValues(file, keys)
	if err != nil {
		return "", errors.New("check the private file and the exact database keys listed in --help")
	}
	return entries[key], nil
}

type databaseEndpoint struct {
	conn      *sql.DB
	target    string
	login     string
	mountedCA string
}

// pgTunnel changes the TCP address only. The driver still checks the
// certificate against the original hostname and the supplied trust roots.
type pgTunnel string

func (d pgTunnel) Dial(network, addr string) (net.Conn, error) {
	return d.DialTimeout(network, addr, 5*time.Second)
}
func (d pgTunnel) DialTimeout(_, _ string, timeout time.Duration) (net.Conn, error) {
	return net.DialTimeout("tcp", string(d), timeout)
}
func (d pgTunnel) DialContext(ctx context.Context, _, _ string) (net.Conn, error) {
	return (&net.Dialer{Timeout: 5 * time.Second}).DialContext(ctx, "tcp", string(d))
}

func validTunnel(v string) bool {
	h, p, err := net.SplitHostPort(v)
	port, e := strconv.ParseUint(p, 10, 16)
	return err == nil && e == nil && port > 0 && net.ParseIP(h).IsLoopback()
}

func dbProfile(p scaffold.Project) dbplan.Profile {
	return dbplan.Profile{Service: p.ProjectName, Sales: p.Orders(), Journal: p.Scenario != ""}
}

// Constrain live checks to one explicit, TLS-verified PostgreSQL endpoint.
// Neither shell defaults, a second host nor a server-provided error belongs
// in a plan. Allow only the options used for the connection and trust.
func endpointURL(raw string) (*url.URL, error) {
	invalid := errors.New("use a PostgreSQL URL with an explicit login, password, host, database and sslmode=verify-full")
	u, err := url.Parse(raw)
	if err != nil || u.User == nil || u.User.Username() == "" || u.Hostname() == "" || strings.ContainsAny(u.Hostname(), ",/\\ \t\n") || u.Fragment != "" || len(u.Path) < 2 || strings.Contains(u.Path[1:], "/") {
		return nil, invalid
	}
	if pw, _ := u.User.Password(); pw == "" {
		return nil, invalid
	}
	values := map[string]string{"HATCH_ROLE": "worker", "HATCH_IN_CLUSTER": "1", "DATABASE_URL": raw}
	def := serviceconfig.Defaults{Name: "service", Distributed: true, DB: "postgres", Transport: "postgres", Metrics: true}
	if serviceconfig.ValidateFile(values, def) != nil {
		return nil, invalid
	}
	q, err := url.ParseQuery(u.RawQuery)
	if err != nil || q.Get("sslmode") != "verify-full" {
		return nil, invalid
	}
	for k, vals := range q {
		if !slices.Contains([]string{"sslmode", "sslrootcert", "connect_timeout", "application_name"}, k) || len(vals) != 1 || vals[0] == "" {
			return nil, errors.New("live checks allow only sslmode, sslrootcert, application_name and connect_timeout once each")
		}
	}
	if !q.Has("connect_timeout") {
		q.Set("connect_timeout", "5")
	}
	u.RawQuery = q.Encode()
	return u, nil
}

func (f liveDatabase) connect(ctx context.Context, p scaffold.Project, scaler string) (databaseEndpoint, error) {
	var ep databaseEndpoint
	if f.via != "" && !validTunnel(f.via) {
		return ep, errors.New("use an explicit loopback IP and port for --via")
	}
	raw, err := f.address(p, scaler)
	if err != nil {
		return ep, err
	}
	u, err := endpointURL(raw)
	if err != nil {
		return ep, err
	}
	q := u.Query()
	ep.mountedCA = q.Get("sslrootcert")
	if ep.mountedCA != "" && f.ca == "" {
		return ep, errors.New("supply the trusted local --ca for the mounted database root")
	}
	if f.ca != "" {
		info, err := os.Stat(f.ca)
		if err != nil || !info.Mode().IsRegular() || info.Size() < 1 || info.Size() > 1<<20 {
			return ep, errors.New("use a readable --ca PEM file up to 1 MiB")
		}
		q.Set("sslrootcert", f.ca)
	}
	ep.target = strings.ToLower(u.Host) + u.EscapedPath()
	ep.login = u.User.Username()
	u.RawQuery = q.Encode()
	connector, err := liveConnector(u.String())
	if err != nil {
		return ep, err
	}
	if f.via != "" {
		connector.Dialer(pgTunnel(f.via))
	}
	db := sql.OpenDB(connector)
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	var ok bool
	err = db.QueryRowContext(ctx, `SELECT current_user=$1 AND current_database()=$2 AND
 coalesce((SELECT ssl FROM pg_catalog.pg_stat_ssl WHERE pid=pg_backend_pid()),false)`, ep.login, u.Path[1:]).Scan(&ok)
	if err != nil || !ok {
		_ = db.Close()
		return databaseEndpoint{}, errors.New("PostgreSQL connection failed. Check the endpoint, login, TLS server name, CA and optional tunnel")
	}
	ep.conn = db
	return ep, nil
}

// lib/pq can panic on unsupported inherited PostgreSQL environment
// variables. Treat that as a configuration failure without echoing them.
func liveConnector(dsn string) (connector *pq.Connector, err error) {
	failed := errors.New("check PostgreSQL connection options and inherited PG settings")
	defer func() {
		if recover() != nil {
			connector = nil
			err = failed
		}
	}()
	for _, key := range []string{"PGOPTIONS", "PGSERVICE", "PGSERVICEFILE", "PGSSLCERT", "PGSSLKEY", "PGSSLROOTCERT", "PGHOSTADDR", "PGPASSFILE"} {
		if os.Getenv(key) != "" {
			return nil, errors.New("unset " + key + " before using an explicit deployment file")
		}
	}
	c, e := pq.NewConnector(dsn)
	if e != nil {
		return nil, failed
	}
	return c, nil
}

func writable(ctx context.Context, db *sql.DB) error {
	err := postgres.CheckWritable(ctx, db)
	if errors.Is(err, postgres.ErrReadOnly) {
		return errors.New("the selected endpoint is a standby or read-only session. Select the writer")
	}
	if err != nil {
		return errors.New("cannot establish PostgreSQL writer readiness")
	}
	return nil
}

func migrateCmd() *cobra.Command {
	var flags liveDatabase
	var approve string
	cmd := &cobra.Command{
		Use: "migrate", Short: "Review a live database upgrade and apply only its exact digest", Args: cobra.NoArgs,
		Example: "  hatch cluster migrate --database-file ../owner.env --ca ../ca.crt\n  hatch cluster migrate --database-file ../owner.env --ca ../ca.crt --apply <reviewed-digest>",
		Long:    "Read the PostgreSQL schema history and list pending application and queue changes. With --apply, verify the reviewed plan under lock and commit one transaction. Back up the entire database and drain older writers before applying.",
		RunE: func(cmd *cobra.Command, _ []string) error {
			if cmd.Flags().Changed("apply") && len(approve) != 64 {
				return errors.New("pass the exact --apply digest from a fresh migration plan")
			}
			p, err := flags.project()
			if err != nil {
				return err
			}
			ctx, cancel := context.WithTimeout(cmd.Context(), flags.timeout)
			defer cancel()
			ep, err := flags.connect(ctx, p, "")
			if err != nil {
				return err
			}
			defer func() { _ = ep.conn.Close() }()
			if err = writable(ctx, ep.conn); err != nil {
				return err
			}
			profile := dbProfile(p)
			plan, err := dbplan.Inspect(ctx, ep.conn, profile, ep.target)
			if err != nil {
				return errors.New("schema inspection failed. Verify the migration history, selected service, public schema, required tables and grants")
			}
			applied := false
			if approve != "" {
				if approve != plan.Digest {
					return dbplan.ErrPlanChanged
				}
				if !plan.Current() {
					if err = dbplan.Apply(ctx, ep.conn, profile, ep.target, approve); errors.Is(err, dbplan.ErrPlanChanged) {
						return err
					}
					if err != nil {
						return errors.New("upgrade not confirmed. Inspect the migration history and grants before retrying")
					}
					applied = true
				}
			}
			if flags.machine {
				return printJSON(cmd, map[string]any{"applied": applied, "current": applied || plan.Current(), "plan": plan})
			}
			cmd.Printf("PostgreSQL   ·   %s   ·   queue revision %d → %d\n", p.ProjectName, plan.Queue.Current, plan.Queue.Latest)
			for _, s := range plan.Queue.Pending {
				cmd.Printf("  Queue %d   %s   %s\n", s.Version, s.Name, s.SHA256)
			}
			for _, s := range plan.Pending {
				cmd.Printf("  %s %d   %s   %s\n", s.Component, s.Version, s.Name, s.SHA256)
			}
			switch {
			case applied:
				cmd.Println("✓ Committed and verified the queue and application schemas together.")
			case plan.Current():
				cmd.Println("✓ Current. No DDL issued.")
			default:
				cmd.Printf("\nPlan only. Back up and drain old writers. Re-run this command with --apply %s\n", plan.Digest)
			}
			return nil
		},
	}
	flags.bind(cmd)
	cmd.Flags().StringVar(&approve, "apply", "", "Commit exactly the reviewed SHA-256 migration plan")
	return cmd
}

type retentionReport struct {
	postgres.RetentionPreview
	UnsettledDeliveries int64 `json:"unsettled_external_deliveries"`
	DeliveryDecisions   int64 `json:"external_delivery_history"`
	PendingCommands     int64 `json:"pending_commands"`
}

func previewRetention(ctx context.Context, db *sql.DB, p scaffold.Project, age time.Duration) (retentionReport, error) {
	var r retentionReport
	tx, err := db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return r, err
	}
	defer func() { _ = tx.Rollback() }()
	var now time.Time
	if err = tx.QueryRowContext(ctx, "SELECT statement_timestamp()").Scan(&now); err != nil {
		return r, err
	}
	if r.RetentionPreview, err = postgres.PreviewRetention(ctx, tx, "protoflow", now.Add(-age)); err != nil {
		return r, err
	}
	if err = tx.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM public.hatch_deliveries WHERE state<>'accepted'),
 (SELECT count(*) FROM public.hatch_delivery_events)`).Scan(&r.UnsettledDeliveries, &r.DeliveryDecisions); err != nil {
		return r, err
	}
	if p.Scenario != "" {
		if err = tx.QueryRowContext(ctx, "SELECT count(*) FROM public.protoflow_commands WHERE state='pending'").Scan(&r.PendingCommands); err != nil {
			return r, err
		}
	}
	return r, tx.Commit()
}

func retentionCmd() *cobra.Command {
	var flags liveDatabase
	var age time.Duration
	cmd := &cobra.Command{Use: "retention", Short: "Count protected requests, deliveries and workflow state without deleting anything", Args: cobra.NoArgs,
		Example: "  hatch cluster retention --service-file ../service.env --older-than 720h",
		RunE: func(cmd *cobra.Command, _ []string) error {
			if age < time.Second {
				return errors.New("choose a positive --older-than duration of at least one second")
			}
			p, err := flags.project()
			if err != nil {
				return err
			}
			ctx, cancel := context.WithTimeout(cmd.Context(), flags.timeout)
			defer cancel()
			ep, err := flags.connect(ctx, p, "")
			if err != nil {
				return err
			}
			defer func() { _ = ep.conn.Close() }()
			plan, err := dbplan.Inspect(ctx, ep.conn, dbProfile(p), ep.target)
			if err != nil || !plan.Current() {
				return errors.New("verify the selected database and run hatch cluster migrate to inspect the schema first")
			}
			r, err := previewRetention(ctx, ep.conn, p, age)
			if err != nil {
				return errors.New("cannot complete retention preview. Check read grants and query timeout")
			}
			if flags.machine {
				return printJSON(cmd, r)
			}
			cmd.Printf("Protected inbox   ·   %d entries   ·   older than %s\n", r.Inbox, r.Before.Format(time.RFC3339))
			cmd.Printf("  %d requests   ·   %d deliveries   ·   %d legacy identities\n", r.OlderRequests, r.OlderDeliveries, r.OlderUnknown)
			cmd.Printf("Outstanding work   ·   %d pending   ·   %d held or requested   ·   %d dead letters\n", r.Pending, r.Held, r.DeadLetters)
			cmd.Printf("Workflows   ·   %d active   ·   %d terminal   ·   %d pending commands\n", r.ActiveWorkflows, r.FinishedWorkflows, r.PendingCommands)
			cmd.Printf("Operations   ·   %d audit records   ·   %d unsettled external calls   ·   %d delivery history entries\n", r.Audit, r.UnsettledDeliveries, r.DeliveryDecisions)
			cmd.Println("Read-only preview. Nothing deleted. A retry or restore can still need an older identity.")
			return nil
		}}
	flags.bind(cmd)
	cmd.Flags().DurationVar(&age, "older-than", 720*time.Hour, "Age cutoff for protected inbox identities")
	return cmd
}
