package commands

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/drblury/hatch/internal/dbplan"
	"github.com/drblury/hatch/internal/scaffold"
	"github.com/lib/pq"
	"github.com/spf13/cobra"
)

type rolloutCheck struct {
	ID     string `json:"id"`
	OK     bool   `json:"ok"`
	Detail string `json:"detail"`
}

type rolloutReport struct {
	Ready     bool           `json:"ready"`
	Scope     string         `json:"scope"`
	Checks    []rolloutCheck `json:"checks"`
	Required  int            `json:"required_connections"`
	Available *int           `json:"available_connections,omitempty"`
	Limit     string         `json:"limit"`
}

func (r *rolloutReport) check(id string, ok bool, good, bad string) {
	detail := good
	if !ok {
		detail = bad
		r.Ready = false
	}
	r.Checks = append(r.Checks, rolloutCheck{id, ok, detail})
}

type rolloutOptions struct {
	liveDatabase
	cluster, namespace, values, scaler string
	reserve                            int
	databaseOnly                       bool
}

type deployValues struct {
	Image            struct{ Repository, Tag, Digest string }
	ImagePullSecrets []struct{ Name string } `yaml:"imagePullSecrets"`
	ExistingSecret   string                  `yaml:"existingSecret"`
	DatabaseCA       string                  `yaml:"databaseCA"`
	Operations       struct {
		OIDC struct {
			Enabled        bool
			ExistingSecret string `yaml:"existingSecret"`
			CA             string
			ProxyName      string `yaml:"proxyName"`
			ProxyNamespace string `yaml:"proxyNamespace"`
		}
	}
	Connections struct{ Application, Queue int }
	API         struct {
		Replicas  int
		TLSSecret string `yaml:"tlsSecret"`
	}
	NetworkPolicy struct{ Enabled bool } `yaml:"networkPolicy"`
	Worker        struct {
		MaxInterruptions int `yaml:"maxInterruptions"`
		Replicas         int
		DeliverySecret   string `yaml:"deliverySecret"`
		DeliveryCA       string `yaml:"deliveryCA"`
		Recipients       map[string]struct{ Secret, CA string }
		Scaling          struct {
			Mode           string
			Max            int    `yaml:"maxReplicas"`
			ExistingSecret string `yaml:"existingSecret"`
		}
	}
}

func loadRollout(p scaffold.Project, path string) (deployValues, error) {
	var v deployValues
	if !p.Kubernetes() {
		v.Connections.Application, v.Connections.Queue = 3, 5
		v.Worker.Replicas = 1
		v.Worker.Scaling.Mode = "fixed"
		if path != "" {
			return v, errors.New("using Helm values requires --target kubernetes")
		}
		return v, nil
	}
	dir, _, err := currentProject()
	if err != nil {
		return v, err
	}
	v, err = readClusterValues(dir, path)
	if err != nil {
		return v, err
	}
	if err = v.checkRoles(p); err != nil {
		return v, err
	}
	return v, checkHelmInputs(dir, p)
}

func (v deployValues) required(p scaffold.Project) int {
	per := v.Connections.Application + v.Connections.Queue
	if !p.Kubernetes() {
		return per
	}
	n := 0
	if p.WithAPIWeaver {
		n += v.API.Replicas + 1
	}
	if len(p.ConsumerTopics()) > 0 {
		workers := v.Worker.Replicas
		if v.Worker.Scaling.Mode != "fixed" {
			workers = v.Worker.Scaling.Max
		}
		n += workers + 1
	}
	return n * per
}

func preflightCmd() *cobra.Command {
	var o rolloutOptions
	cmd := &cobra.Command{
		Use: "preflight", Short: "Check the selected namespace and live PostgreSQL access without changing workloads", Args: cobra.NoArgs,
		Long:    "Use an explicit private service file and Kubernetes context. Checks chart capacity, access, key names, database trust, writer, migrations and grants. Use --database-only for a live database check without a Kubernetes client. No automatic changes.",
		Example: "  hatch cluster preflight --context staging --namespace orders --service-file ../service.env --values ../staging.yaml --ca ../ca.crt\n  hatch cluster preflight --database-only --database-file ../database.env",
		RunE: func(cmd *cobra.Command, args []string) error {
			p, err := o.project()
			if err != nil {
				return err
			}
			v, err := loadRollout(p, o.values)
			if err != nil {
				return err
			}
			if err = o.validate(p, v); err != nil {
				return err
			}
			ctx, cancel := context.WithTimeout(cmd.Context(), o.timeout)
			defer cancel()
			result := o.run(ctx, p, v)
			if o.machine {
				if err = printJSON(cmd, result); err != nil {
					return err
				}
			} else {
				cmd.Printf("Preflight   ·   %s   ·   %s\n", p.ProjectName, result.Scope)
				for _, test := range result.Checks {
					mark := "✓"
					if !test.OK {
						mark = "×"
					}
					cmd.Printf("  %s  %-23s %s\n", mark, test.ID, test.Detail)
				}
				cmd.Println("\n" + result.Limit)
			}
			if !result.Ready {
				return errors.New("preflight incomplete. Resolve failed checks before rollout")
			}
			return nil
		},
	}
	o.bind(cmd)
	cmd.Flags().Lookup("database-file").Usage = "Only DATABASE_URL for the service login, with --database-only"
	flags := cmd.Flags()
	flags.StringVar(&o.cluster, "context", "", "Exact kubeconfig context. No implicit current cluster")
	flags.StringVar(&o.namespace, "namespace", "", "Target namespace")
	flags.StringVar(&o.values, "values", "", "One deployment values override file to apply over deploy/helm/values.yaml")
	flags.StringVar(&o.scaler, "scaler-file", "", "Private hatch cluster --for scaler file for KEDA mode")
	flags.IntVar(&o.reserve, "reserve", 5, "Extra connections to keep free beyond existing clients and rollout surge")
	flags.BoolVar(&o.databaseOnly, "database-only", false, "Skip kubectl entirely and check only the live PostgreSQL connection and settings")
	return cmd
}

func (o *rolloutOptions) validate(p scaffold.Project, v deployValues) error {
	if o.file != "" && !o.databaseOnly {
		return errors.New("use --service-file for Kubernetes preflight. A standalone --database-file needs --database-only")
	}
	if o.reserve < 0 || o.reserve > 1000000 {
		return errors.New("choose --reserve from 0 to 1000000 connections")
	}
	if o.databaseOnly {
		if o.cluster != "" || o.namespace != "" {
			return errors.New("omit --context and --namespace with --database-only")
		}
	} else if !p.Kubernetes() || o.cluster == "" || strings.ContainsAny(o.cluster, "\x00\r\n\t") || !clusterName(o.namespace) {
		return errors.New("select --context and --namespace for Kubernetes or explicitly choose --database-only")
	}
	if !o.databaseOnly && (v.Image.Repository == "" || (v.Image.Tag == "") == (v.Image.Digest == "") || strings.EqualFold(v.Image.Tag, "latest")) {
		return errors.New("set image.repository and either a release tag in image.tag or a sha256 image.digest in --values. For a database check before building, choose --database-only")
	}
	if v.Operations.OIDC.Enabled {
		o.oidc = true
	} else if o.oidc && !o.databaseOnly {
		return errors.New("enable operations.oidc.enabled in the deployment --values to check OIDC inputs")
	}
	if v.Worker.Scaling.Mode != "fixed" && o.scaler == "" {
		return errors.New("this deployment uses KEDA, supply its private --scaler-file")
	}
	return nil
}

func (o rolloutOptions) run(ctx context.Context, p scaffold.Project, v deployValues) rolloutReport {
	r := rolloutReport{Ready: true, Required: v.required(p), Scope: "database only",
		Limit: "This snapshot checks access from this machine. Test pod egress, readiness, failover and restore separately. Existing clients count against capacity."}
	if !o.databaseOnly {
		r.Scope = "Kubernetes and PostgreSQL"
		r.Limit += " Secret checks cover required key names. Helm overrides outside --values are excluded."
		for _, note := range recoveryNotes(p, v.Worker.Scaling.Mode) {
			r.Limit += " " + note
		}
		if o.oidc && p.Operations() == "replay" {
			r.Limit += " Check replay grants separately with hatch cluster --for oidc --check FILE."
		}
		o.namespaceChecks(ctx, p, v, &r)
	}
	ep, err := o.connect(ctx, p, "")
	if err != nil {
		r.check("database.tls", false, "", err.Error())
		return r
	}
	defer func() { _ = ep.conn.Close() }()
	r.check("database.tls", true, "Verified the configured server identity and encrypted session.", "")
	if !o.databaseOnly {
		matches := ep.mountedCA == "" && v.DatabaseCA == "" && o.ca == "" || ep.mountedCA == "/etc/hatch/db/ca.crt" && v.DatabaseCA != "" && o.ca != ""
		r.check("database.mount", matches, "Database trust matches the planned mount.", "Use databaseCA and sslrootcert=/etc/hatch/db/ca.crt together with --ca, or use system trust throughout.")
	}
	err = writable(ctx, ep.conn)
	r.check("database.writer", err == nil, "This session reaches a writable server.", "Use the writer endpoint and a writable session. Check standby status and default_transaction_read_only.")
	o.capacity(ctx, ep.conn, &r, p.Kubernetes())
	o.databaseChecks(ctx, ep, p, &r)
	if o.scaler != "" {
		o.scalerChecks(ctx, ep, p, &r)
	}
	return r
}

func (o rolloutOptions) capacity(ctx context.Context, db *sql.DB, r *rolloutReport, chart bool) {
	const q = `WITH clients AS (
 SELECT count(*) AS total,count(*) FILTER(WHERE usename=current_user) AS by_role,
 count(*) FILTER(WHERE datname=current_database()) AS by_db
 FROM pg_catalog.pg_stat_activity WHERE pid<>pg_backend_pid() AND (backend_type='client backend' OR backend_type IS NULL)
 )
 SELECT LEAST(current_setting('max_connections')::bigint-current_setting('superuser_reserved_connections')::bigint-
 coalesce(current_setting('reserved_connections',true)::bigint,0)-total,
 CASE WHEN rolconnlimit<0 THEN 2147483647 ELSE rolconnlimit-by_role END,
 CASE WHEN datconnlimit<0 THEN 2147483647 ELSE datconnlimit-by_db END),
 current_setting('fsync')='on' AND current_setting('synchronous_commit')<>'off' AND current_setting('full_page_writes')='on',
 NOT (rolsuper OR rolcreaterole OR rolcreatedb OR rolreplication OR rolbypassrls)
 FROM pg_catalog.pg_roles,pg_catalog.pg_database,clients WHERE rolname=current_user AND datname=current_database()`
	var slots int
	var durable, restricted bool
	if err := db.QueryRowContext(ctx, q).Scan(&slots, &durable, &restricted); err != nil {
		r.check("database.capacity", false, "", "Cannot inspect PostgreSQL limits and durability settings.")
		return
	}
	available := max(0, slots-o.reserve)
	r.Available = &available
	r.check("database.durability", durable, "Local durable commit settings are enabled.", "Check fsync, full_page_writes and synchronous_commit on the selected session.")
	r.check("database.role", restricted, "Service login has no administrative role flags.", "Use a dedicated non-administrative service login.")
	detail := fmt.Sprintf("%d available after reserve, %d needed including surge.", available, r.Required)
	hint := " Review the connection pools and allow room for terminating pods."
	if available > 0 && chart {
		hint = fmt.Sprintf(" Try hatch cluster --budget %d with the original chart. Recheck custom replica counts and allow room for terminating pods.", available)
	}
	r.check("database.capacity", available >= r.Required, detail, detail+hint)
}

func (o rolloutOptions) databaseChecks(ctx context.Context, ep databaseEndpoint, p scaffold.Project, r *rolloutReport) {
	plan, err := dbplan.Inspect(ctx, ep.conn, dbProfile(p), ep.target)
	if err != nil || !plan.Current() {
		r.check("database.schema", false, "", "Run hatch cluster migrate to inspect pending upgrades, permissions and schema history.")
		return
	}
	r.check("database.schema", true, "Current queue and application revisions, tables and unique keys.", "")
	checkQueueBindings(ctx, ep.conn, p, r)
	privileges := servicePrivileges(p, o.oidc)
	var missing string
	var tables, grants []string
	for _, req := range privileges {
		for _, grant := range strings.Fields(req.rights) {
			tables = append(tables, req.name)
			grants = append(grants, grant)
		}
	}
	err = ep.conn.QueryRowContext(ctx, `SELECT coalesce((SELECT table_name||' '||priv FROM unnest($1::text[],$2::text[]) x(table_name,priv)
 WHERE NOT coalesce(has_schema_privilege(split_part(table_name,'.',1),'USAGE') AND has_table_privilege(table_name,priv),false)
 ORDER BY table_name,priv LIMIT 1),'')`, pq.Array(tables), pq.Array(grants)).Scan(&missing)
	if err != nil {
		r.check("database.grants", false, "", "Cannot inspect required table grants. Check schema usage and metadata access.")
	} else {
		r.check("database.grants", missing == "", "Required table privileges are present.", "Missing grant on "+missing+". Recheck after granting only the required privileges.")
	}
	if o.oidc {
		var lock bool
		err = ep.conn.QueryRowContext(ctx, "SELECT has_any_column_privilege('protoflow.operations_sessions','UPDATE')").Scan(&lock)
		r.check("database.sessions", err == nil && lock, "The sign-in service can lock expired sessions.", "Grant UPDATE (expires_at) on protoflow.operations_sessions for the session cleanup row lock.")
	}
	sequences := serviceSequences(p)
	var granted bool
	err = ep.conn.QueryRowContext(ctx, `SELECT coalesce(bool_and(coalesce(has_sequence_privilege(seq,'USAGE'),false)),false) FROM unnest($1::text[]) seq`, pq.Array(sequences)).Scan(&granted)
	r.check("database.sequences", err == nil && granted, "Service can allocate queue and ledger IDs.", "Grant USAGE on the queue, activity, audit and delivery event sequences used by this service.")
}

// The catalog is additive. A removed declaration would keep accumulating
// copies in a queue with no consumer. A plain delivery from before cutover
// would be stranded by adding named queues. Compare all names in a single
// snapshot. Custom business topics may still be external outputs.
func checkQueueBindings(ctx context.Context, db *sql.DB, p scaffold.Project, r *rolloutReport) {
	topics, queues := []string{}, []string{}
	for topic, addresses := range p.SubscriptionQueues() {
		for _, q := range addresses {
			topics = append(topics, topic)
			queues = append(queues, q)
		}
	}
	clock := ""
	if p.WithWorkflows {
		clock = "pf.clock." + p.WorkflowScope()
	}
	const query = `WITH desired AS (
 SELECT topic,queue_name FROM unnest($1::text[],$2::text[]) d(topic,queue_name)
 ), missing AS (
 SELECT topic,queue_name FROM desired EXCEPT SELECT topic,queue_name FROM protoflow.subscriptions
 ), occupied AS (
 SELECT topic FROM missing UNION SELECT queue_name FROM missing
 )
 SELECT EXISTS(
  SELECT 1 FROM protoflow.subscriptions s
  WHERE s.queue_name <> s.topic||'.pfsub.'||s.subscription
  OR NOT EXISTS(SELECT 1 FROM desired d WHERE (d.topic,d.queue_name)=(s.topic,s.queue_name))
 ),
 EXISTS(SELECT 1 FROM protoflow.messages WHERE topic IN (SELECT topic FROM occupied)) OR
 EXISTS(SELECT 1 FROM protoflow.dead_letter_queue WHERE original_topic IN (SELECT topic FROM occupied)),
 EXISTS(SELECT 1 FROM protoflow.messages WHERE topic LIKE 'pf.clock.%' AND topic<>$3) OR
 EXISTS(SELECT 1 FROM protoflow.dead_letter_queue WHERE original_topic LIKE 'pf.clock.%' AND original_topic<>$3)`
	var orphaned, pending, otherClock bool
	if err := db.QueryRowContext(ctx, query, pq.Array(topics), pq.Array(queues), clock).Scan(&orphaned, &pending, &otherClock); err != nil {
		r.check("database.bindings", false, "", "Check read access to the subscription catalog, pending messages and dead letters.")
		return
	}
	r.check("database.subscriptions", !orphaned, "All recorded subscriptions have a consumer.", "This database contains a named subscription absent from the service. Restore the consumer or review its migration.")
	r.check("database.cutover", !pending, "No queued or dead work blocks a new subscription.", "Drain or recover the old topic and new addresses before enabling subscriptions. Keep publishers paused during cutover.")
	r.check("database.clock", !otherClock, "No pending deadlines would lose their worker.", "Keep the existing workflow scope enabled until outstanding timers, joins and dead letters are settled.")
}

type dbRight struct{ name, rights string }

func servicePrivileges(p scaffold.Project, oidc bool) []dbRight {
	rights := []dbRight{
		{"protoflow.schema_migrations", "SELECT"}, {"public.hatch_schema_migrations", "SELECT"},
		{"protoflow.messages", "SELECT INSERT UPDATE DELETE"}, {"protoflow.inbox", "SELECT INSERT UPDATE"},
		{"protoflow.dead_letter_queue", "SELECT INSERT"}, {"protoflow.subscriptions", "SELECT"},
		{"public.hatch_records", "SELECT INSERT UPDATE DELETE"}, {"public.hatch_receipts", "SELECT INSERT"},
	}
	if len(p.RecipientNames()) != 0 {
		rights = append(rights, dbRight{"public.hatch_deliveries", "SELECT INSERT UPDATE"}, dbRight{"public.hatch_delivery_events", "SELECT INSERT"})
	}
	if p.Operations() != "off" {
		rights = append(rights, dbRight{"protoflow.activity", "SELECT INSERT DELETE"}, dbRight{"protoflow.operations_audit", "SELECT INSERT"})
	}
	if p.Operations() == "replay" {
		rights = append(rights, dbRight{"protoflow.dead_letter_queue", "DELETE"})
	}
	if oidc {
		rights = append(rights, dbRight{"protoflow.operations_sessions", "SELECT INSERT DELETE"})
	}
	if p.WithWorkflows {
		rights = append(rights, dbRight{"protoflow.workflows", "SELECT INSERT UPDATE"})
	}
	if len(p.SubscriptionQueues()) > 0 {
		rights = append(rights, dbRight{"protoflow.subscriptions", "INSERT"})
	}
	if p.Orders() {
		rights = append(rights, dbRight{"public.hatch_sales", "SELECT INSERT UPDATE"})
	}
	if p.Scenario != "" {
		rights = append(rights, dbRight{"public.protoflow_command_scopes", "SELECT INSERT UPDATE"}, dbRight{"public.protoflow_commands", "SELECT INSERT UPDATE"})
	}
	return rights
}

func (o rolloutOptions) scalerChecks(ctx context.Context, app databaseEndpoint, p scaffold.Project, r *rolloutReport) {
	ep, err := o.connect(ctx, p, o.scaler)
	if err != nil {
		r.check("scaler.tls", false, "", "Check the scaler login, --ca and sslmode=verify-full.")
		return
	}
	defer func() { _ = ep.conn.Close() }()
	same := app.target == ep.target && app.login != ep.login
	r.check("scaler.login", same, "Separate TLS-verified login on the same endpoint.", "Use a distinct scaler login on the same PostgreSQL endpoint and database.")
	if !same {
		return
	}
	tx, err := ep.conn.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		r.check("scaler.query", false, "", "Cannot start a read-only scaler query.")
		return
	}
	defer func() { _ = tx.Rollback() }()
	var excessive bool
	err = tx.QueryRowContext(ctx, `SELECT EXISTS(
 SELECT 1 FROM pg_catalog.pg_class t JOIN pg_catalog.pg_namespace s ON s.oid=t.relnamespace
 JOIN pg_catalog.pg_attribute a ON a.attrelid=t.oid AND a.attnum>0 AND NOT a.attisdropped
 WHERE s.nspname IN ('public','protoflow') AND t.relkind IN ('r','p','v','m')
 AND (has_table_privilege(t.oid,'INSERT,UPDATE,DELETE,TRUNCATE,TRIGGER,REFERENCES')
 OR has_column_privilege(t.oid,a.attnum,'INSERT,UPDATE,REFERENCES')
 OR (has_column_privilege(t.oid,a.attnum,'SELECT')
 AND NOT (s.nspname='protoflow' AND t.relname='messages' AND a.attname IN ('status','topic','available_at')))))
 OR EXISTS(SELECT 1 FROM pg_catalog.pg_roles WHERE rolname=current_user AND
 (rolsuper OR rolcreaterole OR rolcreatedb OR rolreplication OR rolbypassrls))
 OR has_schema_privilege('protoflow','CREATE') OR has_schema_privilege('public','CREATE')`).Scan(&excessive)
	r.check("scaler.grants", err == nil && !excessive, "Only the queue count columns are readable on service tables.", "Limit scaler access to schema usage and SELECT on status, topic and available_at. Remove writes and other table reads.")
	var n int64
	err = tx.QueryRowContext(ctx, p.QueueQuery()).Scan(&n)
	r.check("scaler.query", err == nil && n >= 0, "Generated backlog query succeeded.", "Grant access to the three queue columns and verify the scaler endpoint.")
}
