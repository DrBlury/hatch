// Package dbplan owns the forward-only application and queue upgrade.
// Hatch and the generated binary compile the same migration implementation.
package dbplan

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/drblury/protoflow/journal"
	"github.com/drblury/protoflow/transport/postgres"
)

// Profile binds a migration to one service and the tables it needs.
type Profile struct {
	Service string `json:"service"`
	Sales   bool   `json:"sales"`
	Journal bool   `json:"journal"`
}

type Step struct {
	Component string `json:"component"`
	Version   int    `json:"version"`
	Name      string `json:"name"`
	SHA256    string `json:"sha256"`
}

type Plan struct {
	Profile Profile             `json:"profile"`
	Queue   postgres.SchemaPlan `json:"queue"`
	Pending []Step              `json:"pending"`
	Digest  string              `json:"digest"`
}

func (p Plan) Current() bool { return len(p.Pending) == 0 && len(p.Queue.Pending) == 0 }

type migration struct {
	Step
	ddl string
}

func newMigration(component string, version int, name, ddl string) migration {
	ddl = strings.ReplaceAll(ddl, "\r\n", "\n")
	return migration{Step{component, version, name, fmt.Sprintf("%x", sha256.Sum256([]byte(ddl)))}, ddl}
}

// Published SQL and ordering within a component are immutable. Optional
// components can be added without changing checksums for existing services.
func steps(p Profile) []migration {
	items := []migration{
		newMigration("storage", 1, "receipts and records", baseDDL),
		newMigration("storage", 2, "HTTPS delivery ledger", deliveryDDL),
	}
	if p.Sales {
		items = append(items, newMigration("sales", 1, "order totals", salesDDL))
	}
	if p.Journal {
		items = append(items, newMigration("journal", 1, "command history", journal.SchemaSQL()))
	}
	return items
}

const baseDDL = `CREATE TABLE IF NOT EXISTS public.hatch_schema_migrations (
 service text NOT NULL,
 component text NOT NULL,
 version integer NOT NULL,
 name text NOT NULL,
 sha256 text NOT NULL,
 applied_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 PRIMARY KEY(component,version)
);
CREATE TABLE IF NOT EXISTS public.hatch_receipts (
 id varchar(128) PRIMARY KEY,
 data bytea NOT NULL
);
CREATE TABLE IF NOT EXISTS public.hatch_records (
 collection varchar(100) NOT NULL,
 id varchar(128) NOT NULL,
 revision bigint NOT NULL,
 data bytea NOT NULL,
 PRIMARY KEY(collection,id)
);`

const salesDDL = `CREATE TABLE IF NOT EXISTS public.hatch_sales (
 sku varchar(80) PRIMARY KEY,
 orders bigint NOT NULL,
 units bigint NOT NULL,
 cents bigint NOT NULL
);`

// Keep this ledger together with the inbox and queue during upgrades and
// restores. Only digests and operational metadata belong here. Never expire
// reviewable intents.
const deliveryDDL = `CREATE TABLE IF NOT EXISTS hatch_deliveries (
 id CHAR(64) PRIMARY KEY,
 topic TEXT NOT NULL, recipient TEXT NOT NULL, action TEXT NOT NULL, policy TEXT NOT NULL,
 provider_key TEXT UNIQUE NOT NULL, body_sha256 CHAR(64) NOT NULL,
 binding_sha256 CHAR(64) NOT NULL, correlation_sha256 TEXT NOT NULL,
 state TEXT NOT NULL CHECK(state IN ('sending','uncertain','held','approved','accepted')),
 attempts INTEGER NOT NULL CHECK(attempts>0), http_status INTEGER NOT NULL,
 manual_retries BOOLEAN NOT NULL,
 revision CHAR(64) NOT NULL, updated_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp()
);
CREATE INDEX IF NOT EXISTS hatch_delivery_recent ON hatch_deliveries(topic,updated_at DESC,id);
CREATE INDEX IF NOT EXISTS hatch_delivery_waiting ON hatch_deliveries(topic,updated_at DESC,id) WHERE state<>'accepted';
CREATE INDEX IF NOT EXISTS hatch_delivery_correlation ON hatch_deliveries(topic,correlation_sha256);
CREATE TABLE IF NOT EXISTS hatch_delivery_events (
 sequence BIGSERIAL PRIMARY KEY, delivery_id CHAR(64) NOT NULL REFERENCES hatch_deliveries(id),
 event TEXT NOT NULL, state TEXT NOT NULL, revision CHAR(64) UNIQUE NOT NULL,
 attempts INTEGER NOT NULL, http_status INTEGER NOT NULL, at TIMESTAMPTZ NOT NULL,
 actor TEXT NOT NULL, issuer TEXT NOT NULL, service TEXT NOT NULL, ticket TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS hatch_delivery_history ON hatch_delivery_events(delivery_id,sequence DESC);`

func readSteps(ctx context.Context, db postgres.SQL, p Profile) (map[string]int, error) {
	applied := map[string]int{}
	var present bool
	if err := db.QueryRowContext(ctx, "SELECT pg_catalog.to_regclass('public.hatch_schema_migrations') IS NOT NULL").Scan(&present); err != nil || !present {
		return applied, err
	}
	rows, err := db.QueryContext(ctx, "SELECT service,component,version,name,sha256 FROM public.hatch_schema_migrations ORDER BY component,version")
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	known := make(map[Step]bool)
	for _, m := range steps(p) {
		known[m.Step] = true
	}
	for rows.Next() {
		var rec Step
		var service string
		if err = rows.Scan(&service, &rec.Component, &rec.Version, &rec.Name, &rec.SHA256); err != nil {
			return nil, err
		}
		if service != p.Service || !known[rec] || rec.Version != applied[rec.Component]+1 {
			return nil, errors.New("schema history is incompatible with this service, component set or build")
		}
		applied[rec.Component] = rec.Version
	}
	return applied, rows.Err()
}

func tables(p Profile) []postgres.TableCheck {
	t := func(name, cols string, keys ...string) postgres.TableCheck {
		return postgres.TableCheck{Name: name, Columns: strings.Fields(cols), Unique: keys}
	}
	checks := []postgres.TableCheck{
		t("hatch_schema_migrations", "service component version name sha256 applied_at", "component,version"),
		t("hatch_receipts", "id data", "id"),
		t("hatch_records", "collection id revision data", "collection,id"),
		t("hatch_deliveries", "id topic recipient action policy provider_key body_sha256 binding_sha256 correlation_sha256 state attempts http_status manual_retries revision updated_at", "id", "provider_key"),
		t("hatch_delivery_events", "sequence delivery_id event state revision attempts http_status at actor issuer service ticket", "sequence", "revision"),
	}
	if p.Sales {
		checks = append(checks, t("hatch_sales", "sku orders units cents", "sku"))
	}
	if p.Journal {
		checks = append(checks,
			t("protoflow_command_scopes", "topic scope accepted processed projection", "topic,scope"),
			t("protoflow_commands", "topic scope position id key_hash payload correlation_id state outcome reason attempts retry_ms accepted_ms decided_ms", "topic,id", "topic,scope,key_hash", "topic,scope,position"))
	}
	return checks
}

// Inspect reads metadata and validates existing history. Target identifies
// the reviewed endpoint without serializing any host, login or credential.
func Inspect(ctx context.Context, db postgres.SQL, p Profile, target string) (Plan, error) {
	plan := Plan{Profile: p, Pending: []Step{}}
	var database, role string
	var correct bool
	if err := db.QueryRowContext(ctx, `SELECT current_database(),current_user,
 coalesce(current_schema()='public',false)`).Scan(&database, &role, &correct); err != nil {
		return plan, err
	}
	if !correct || p.Service == "" {
		return plan, errors.New("use a dedicated database with public as the application schema")
	}
	var err error
	plan.Queue, err = postgres.InspectSchema(ctx, db, "protoflow")
	if err != nil {
		return plan, err
	}
	applied, err := readSteps(ctx, db, p)
	if err != nil {
		return plan, err
	}
	for _, m := range steps(p) {
		if applied[m.Component] < m.Version {
			plan.Pending = append(plan.Pending, m.Step)
		}
	}
	if len(plan.Queue.Pending) == 0 {
		if err = postgres.VerifySchema(ctx, db, "protoflow"); err != nil {
			return plan, err
		}
	}
	if len(plan.Pending) == 0 {
		if err = postgres.VerifyTables(ctx, db, "public", tables(p)); err != nil {
			return plan, err
		}
	}
	body, err := json.Marshal([]any{"hatch.migration/v1", plan, target, database, role})
	if err != nil {
		return plan, err
	}
	plan.Digest = fmt.Sprintf("%x", sha256.Sum256(body))
	return plan, nil
}

// Apply rechecks the digest under the same advisory locks as the original
// application and journal bootstraps. One commit covers the entire upgrade.
func Apply(ctx context.Context, db *sql.DB, p Profile, target, digest string) error {
	if len(digest) != 64 {
		return errors.New("review the migration digest before applying")
	}
	tx, err := (postgres.TransactionTimeouts{}).BeginWrite(ctx, db, sql.LevelReadCommitted)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	for _, lock := range []string{"SELECT pg_catalog.pg_advisory_xact_lock(1742026115)", "SELECT pg_catalog.pg_advisory_xact_lock(1742026114)", "SELECT pg_catalog.pg_advisory_xact_lock(713611904,pg_catalog.hashtext('protoflow'))"} {
		if _, err = tx.ExecContext(ctx, lock); err != nil {
			return err
		}
	}
	plan, err := Inspect(ctx, tx, p, target)
	if err != nil {
		return err
	}
	if plan.Digest != digest {
		return ErrPlanChanged
	}
	if _, err = tx.ExecContext(ctx, "SET LOCAL search_path TO public"); err != nil {
		return err
	}
	if err = postgres.MigrateTx(ctx, tx, "protoflow"); err != nil {
		return err
	}
	if err = applySteps(ctx, tx, plan); err != nil {
		return err
	}
	current, err := Inspect(ctx, tx, p, target)
	if err != nil {
		return err
	}
	if !current.Current() {
		return ErrPlanChanged
	}
	return tx.Commit()
}

var ErrPlanChanged = errors.New("migration plan changed, review the target and current revisions again")

func applySteps(ctx context.Context, tx *sql.Tx, plan Plan) error {
	ddl := map[Step]string{}
	for _, m := range steps(plan.Profile) {
		ddl[m.Step] = m.ddl
	}
	for _, step := range plan.Pending {
		if _, err := tx.ExecContext(ctx, ddl[step]); err != nil {
			return fmt.Errorf("applying %s revision %d: %w", step.Component, step.Version, err)
		}
		var inserted int
		if err := tx.QueryRowContext(ctx, `INSERT INTO public.hatch_schema_migrations(service,component,version,name,sha256)
  VALUES($1,$2,$3,$4,$5) RETURNING version`, plan.Profile.Service, step.Component, step.Version, step.Name, step.SHA256).Scan(&inserted); err != nil {
			return err
		}
		if inserted != step.Version {
			return ErrPlanChanged
		}
	}
	return nil
}

// Ensure preserves automatic bootstrap for development. Require mode
// permits no implicit migrations, including on an empty database.
func Ensure(ctx context.Context, db *sql.DB, p Profile, require bool) error {
	if err := postgres.CheckWritable(ctx, db); err != nil {
		return err
	}
	for range 3 {
		plan, err := Inspect(ctx, db, p, "")
		if err != nil {
			return err
		}
		if plan.Current() {
			return nil
		}
		if require {
			return errors.New("database migration pending, run hatch cluster migrate before starting replicas")
		}
		if err = Apply(ctx, db, p, "", plan.Digest); !errors.Is(err, ErrPlanChanged) {
			return err
		}
	}
	return ErrPlanChanged
}
