package commands

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"math/big"
	"net"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/drblury/hatch/internal/dbplan"
	"github.com/drblury/hatch/internal/gomodule"
)

func recoveryCredentials(t *testing.T, root string) (string, string) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	cert := &x509.Certificate{
		SerialNumber: big.NewInt(17), NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		DNSNames: []string{"db.recovery"}, IPAddresses: []net.IP{net.ParseIP("127.0.0.1")},
		BasicConstraintsValid: true, IsCA: true, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}, KeyUsage: x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
	}
	crt, err := x509.CreateCertificate(rand.Reader, cert, cert, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	write := func(name, kind string, b []byte) string {
		path := filepath.Join(root, name)
		if err := os.WriteFile(path, pem.EncodeToMemory(&pem.Block{Type: kind, Bytes: b}), 0600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	return write("db.crt", "CERTIFICATE", crt), write("db.key", "EC PRIVATE KEY", der)
}

// TestClusterRecoveryStack starts one disposable PostgreSQL container. No
// local login, network, volume or cluster role is reused. A real dump goes
// to a second database. Both application processes and pools are replaced.
func TestClusterRecoveryStack(t *testing.T) {
	selected := os.Getenv("HATCH_TEST_STORES")
	if testing.Short() || runtime.GOOS == "windows" || !(selected == "all" || slices.Contains(strings.Split(selected, ","), "postgres")) {
		t.Skip("set HATCH_TEST_STORES=postgres on Linux or macOS with Docker")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 6*time.Minute)
	defer cancel()
	fixture, err := os.ReadFile("testdata/recovery_test.go")
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	t.Chdir(root)
	t.Setenv("GOWORK", "off")
	runCLI(t, "init", "escrow", "--target", "kubernetes", "--module", "example.org/escrow", "--template", "minimal", "--with-api", "--with-workflows", "--operations", "replay", "--set", "max-interruptions=3", "--skip-tidy")
	t.Chdir("escrow")
	for _, name := range []string{"billing", "audit"} {
		runCLI(t, "add", strings.ToUpper(name[:1])+name[1:], "--type", "json", "--consume", "orders.paid", "--subscription", name)
	}
	if err = os.WriteFile("recovery_test.go", fixture, 0600); err != nil {
		t.Fatal(err)
	}
	if err = gomodule.Tidy(ctx, "."); err != nil {
		t.Fatal(err)
	}
	ca, key := recoveryCredentials(t, root)
	owner, app, scaler := rand.Text(), rand.Text(), rand.Text()
	checkSecrets := func(output string) {
		t.Helper()
		for _, pw := range []string{owner, app, scaler} {
			if strings.Contains(output, pw) {
				t.Fatal("command leaked database credentials")
			}
		}
	}
	docker := func(input string, args ...string) string {
		t.Helper()
		cmd := exec.CommandContext(ctx, "docker", args...)
		cmd.Env = append(os.Environ(), "POSTGRES_PASSWORD="+owner)
		cmd.Stdin = strings.NewReader(input)
		out, err := cmd.CombinedOutput()
		checkSecrets(string(out))
		if err != nil {
			t.Fatalf("docker %s: %v\n%s", args[0], err, out)
		}
		return strings.TrimSpace(string(out))
	}
	name := "hatch-test-restore-" + strings.ToLower(rand.Text())
	docker("", "create", "--name", name, "-e", "POSTGRES_PASSWORD", "--publish", "127.0.0.1::5432", "postgres:16-alpine", "sh", "-ec",
		"chown postgres /tmp/db.crt /tmp/db.key && chmod 600 /tmp/db.key && exec /usr/local/bin/docker-entrypoint.sh postgres -c ssl=on -c ssl_cert_file=/tmp/db.crt -c ssl_key_file=/tmp/db.key")
	t.Cleanup(func() {
		cleanup, stop := context.WithTimeout(context.Background(), 30*time.Second)
		defer stop()
		if err := exec.CommandContext(cleanup, "docker", "rm", "-fv", name).Run(); err != nil {
			t.Error("remove recovery container", err)
		}
	})
	docker("", "cp", ca, name+":/tmp/db.crt")
	docker("", "cp", key, name+":/tmp/db.key")
	docker("", "start", name)
	via := docker("", "port", name, "5432/tcp")
	if !validTunnel(via) {
		t.Fatal("invalid ephemeral port")
	}
	for deadline := time.Now().Add(time.Minute); ; {
		if exec.CommandContext(ctx, "docker", "exec", name, "pg_isready", "-U", "postgres", "-h", "127.0.0.1").Run() == nil {
			break
		}
		if docker("", "inspect", "-f", "{{.State.Running}}", name) != "true" {
			t.Fatal("PostgreSQL container stopped before readiness")
		}
		if time.Now().After(deadline) || ctx.Err() != nil {
			t.Fatal("PostgreSQL readiness timeout")
		}
		time.Sleep(250 * time.Millisecond)
	}
	sql := func(db, stmt string) string {
		t.Helper()
		return docker(stmt, "exec", "-i", name, "psql", "-v", "ON_ERROR_STOP=1", "-AtXq", "-U", "postgres", "-d", db)
	}
	sql("postgres", fmt.Sprintf("CREATE DATABASE ledger; CREATE ROLE app LOGIN PASSWORD '%s'; CREATE ROLE scaler LOGIN PASSWORD '%s';", app, scaler))
	sql("ledger", `CREATE SCHEMA protoflow;
 CREATE TABLE protoflow.messages (
  id BIGSERIAL PRIMARY KEY,uuid TEXT NOT NULL UNIQUE,topic TEXT NOT NULL,payload BYTEA NOT NULL,metadata JSONB DEFAULT '{}',
  created_at TIMESTAMPTZ DEFAULT NOW(),available_at TIMESTAMPTZ DEFAULT NOW(),locked_until TIMESTAMPTZ,
  retry_count INTEGER DEFAULT 0,status TEXT DEFAULT 'pending');
 INSERT INTO protoflow.messages(uuid,topic,payload) VALUES ('old','carry','{}');
 CREATE TABLE hatch_receipts(id varchar(128) NOT NULL,data BYTEA NOT NULL);
 INSERT INTO hatch_receipts VALUES ('from-legacy','legacy');
 CREATE TABLE account(debit bigint NOT NULL);
 INSERT INTO account VALUES (0);`)
	address := func(role, pw, database string) string {
		return "postgres://" + role + ":" + pw + "@db.recovery:5432/" + database + "?sslmode=verify-full&sslrootcert=/etc/hatch/db/ca.crt"
	}
	private := func(path, contents string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(contents), 0600); err != nil {
			t.Fatal(err)
		}
	}
	control := func(expect bool, cmd string, args ...string) string {
		t.Helper()
		out, err := execute(t, append([]string{"cluster", cmd, "--ca", ca, "--via", via, "--json"}, args...)...)
		checkSecrets(out + fmt.Sprint(err))
		if (err == nil) != expect {
			t.Fatalf("%s success wanted %t: %v\n%s", cmd, expect, err, out)
		}
		return out
	}
	migrate := func(db string) dbplan.Plan {
		t.Helper()
		private("../owner.env", "DATABASE_URL="+address("postgres", owner, db)+"\n")
		var v struct{ Plan dbplan.Plan }
		if err := json.Unmarshal([]byte(control(true, "migrate", "--database-file", "../owner.env")), &v); err != nil || len(v.Plan.Digest) != 64 {
			t.Fatal("invalid plan", err)
		}
		return v.Plan
	}
	apply := func(expect bool, digest string) {
		t.Helper()
		control(expect, "migrate", "--database-file", "../owner.env", "--apply", digest)
	}
	plan := migrate("ledger")
	if plan.Current() || len(plan.Queue.Pending) == 0 || len(plan.Pending) < 2 {
		t.Fatal("missing legacy steps")
	}
	apply(false, strings.Repeat("a", 64))
	apply(false, plan.Digest)
	if sql("ledger", `SELECT to_regclass('protoflow.schema_migrations') IS NULL AND to_regclass('public.hatch_schema_migrations') IS NULL
 AND (SELECT count(*) FROM protoflow.messages WHERE uuid='old' AND status='pending')=1`) != "t" {
		t.Fatal("partial upgrade after missing primary key")
	}
	sql("ledger", "ALTER TABLE hatch_receipts ADD PRIMARY KEY(id)")
	apply(true, migrate("ledger").Digest)
	apply(false, plan.Digest)
	if current := migrate("ledger"); !current.Current() {
		t.Fatal("migration pending after commit")
	}
	t.Log("verified upgrade rollback, protected legacy data and stale digest rejection")
	sql("ledger", runCLI(t, "cluster", "grants", "--role", "app", "--scaler-role", "scaler"))
	sql("ledger", `GRANT SELECT, UPDATE ON account TO app;
 INSERT INTO protoflow.dead_letter_queue(uuid,original_topic,payload,error_message) VALUES ('old-dlq','carry','{}','held');`)
	runCLI(t, "cluster", "--init", "../service.env")
	template, err := os.ReadFile("../service.env")
	if err != nil {
		t.Fatal(err)
	}
	private("../values.yaml", "databaseCA: database-ca\nworker:\n  scaling:\n    mode: idle\n    maxReplicas: 4\n")
	configure := func(db string) {
		private("../service.env", strings.Replace(string(template), "DATABASE_URL=\n", "DATABASE_URL="+address("app", app, db)+"\n", 1))
		private("../scaler.env", "KEDA_DATABASE_URL="+address("scaler", scaler, db)+"\n")
	}
	configure("ledger")
	preflight := func(want string) {
		t.Helper()
		raw := control(want == "", "preflight", "--service-file", "../service.env", "--scaler-file", "../scaler.env", "--values", "../values.yaml", "--database-only")
		var r rolloutReport
		if e := json.Unmarshal([]byte(raw), &r); e != nil {
			t.Fatal("invalid preflight report", e)
		}
		if want == "" && r.Ready && r.Required > 0 && len(r.Checks) > 6 {
			return
		}
		for _, c := range r.Checks {
			if !r.Ready && c.ID == want && !c.OK {
				return
			}
		}
		t.Fatalf("expected preflight failure key %q, got %s", want, raw)
	}
	preflight("")
	private("../service.env", strings.Replace(strings.Replace(string(template), "DATABASE_URL=\n", "DATABASE_URL="+address("app", app, "ledger")+"\n", 1), "db.recovery", "wrong.recovery", 1))
	preflight("database.tls")
	configure("ledger")
	otherCA, _ := recoveryCredentials(t, t.TempDir())
	originalCA := ca
	ca = otherCA
	preflight("database.tls")
	ca = originalCA
	for _, test := range []struct{ breakIt, want, repair string }{
		{"INSERT INTO protoflow.messages(uuid,topic,payload) VALUES ('plain','orders.paid','{}')", "database.cutover", "DELETE FROM protoflow.messages WHERE uuid='plain'"},
		{"INSERT INTO protoflow.dead_letter_queue(uuid,original_topic,payload) VALUES ('legacy','orders.paid.pfsub.billing','{}')", "database.cutover", "DELETE FROM protoflow.dead_letter_queue WHERE uuid='legacy'"},
		{"INSERT INTO protoflow.subscriptions(topic,subscription,queue_name) VALUES ('orders.paid','legacy','orders.paid.pfsub.legacy')", "database.subscriptions", "DELETE FROM protoflow.subscriptions WHERE subscription='legacy'"},
		{"INSERT INTO protoflow.messages(uuid,topic,payload) VALUES ('pending','pf.clock.old','{}')", "database.clock", "DELETE FROM protoflow.messages WHERE uuid='pending'"},
		{"REVOKE UPDATE ON protoflow.messages FROM app", "database.grants", "GRANT UPDATE ON protoflow.messages TO app"},
		{"ALTER ROLE app SET default_transaction_read_only=on", "database.writer", "ALTER ROLE app RESET default_transaction_read_only"},
		{"ALTER ROLE app SET synchronous_commit=off", "database.durability", "ALTER ROLE app RESET synchronous_commit"},
		{"ALTER ROLE app CONNECTION LIMIT 4", "database.capacity", "ALTER ROLE app CONNECTION LIMIT -1"},
		{"GRANT SELECT(payload) ON protoflow.messages TO scaler", "scaler.grants", "REVOKE SELECT(payload) ON protoflow.messages FROM scaler"},
		{"REVOKE SELECT(status) ON protoflow.messages FROM scaler", "scaler.query", "GRANT SELECT(status) ON protoflow.messages TO scaler"},
	} {
		sql("ledger", test.breakIt)
		preflight(test.want)
		sql("ledger", test.repair)
	}
	preflight("")
	private("../database.env", "DATABASE_URL="+address("app", app, "ledger")+"\n")
	control(true, "preflight", "--database-only", "--database-file", "../database.env")
	private("../oidc.yaml", "databaseCA: database-ca\noperations:\n  oidc:\n    enabled: true\n")
	checkOIDC := func(ok bool) {
		raw := control(ok, "preflight", "--database-only", "--database-file", "../database.env", "--values", "../oidc.yaml")
		if !strings.Contains(raw, `"database.sessions"`) {
			t.Fatal("missing session row lock check", raw)
		}
	}
	checkOIDC(false)
	sql("ledger", runCLI(t, "cluster", "grants", "--role", "app", "--oidc"))
	checkOIDC(true)
	sql("ledger", "REVOKE UPDATE(expires_at) ON protoflow.operations_sessions FROM app")
	checkOIDC(false)
	t.Log("verified live writer, TLS hostname, commit durability, connections, OIDC row locks and restricted scaler access")
	run := func(db string) {
		t.Helper()
		uri := "postgres://app:" + app + "@" + via + "/" + db + "?sslmode=verify-full&sslrootcert=" + url.QueryEscape(ca)
		cmd := exec.CommandContext(ctx, "go", "test", "-count=1", "-timeout=1m", "-run", "^TestRecoveryProof$", ".")
		cmd.Env = append(os.Environ(), "DATABASE_URL="+uri, "PHASE="+db)
		output, err := cmd.CombinedOutput()
		checkSecrets(string(output))
		if err != nil {
			t.Fatalf("generated service %s: %v\n%s", db, err, output)
		}
	}
	run("ledger")
	sql("ledger", `UPDATE protoflow.inbox SET created_at=now()-INTERVAL '31 days' WHERE entry_kind='request'`)
	preview := func(active, terminal int64) {
		t.Helper()
		raw := control(true, "retention", "--service-file", "../service.env", "--older-than", "720h")
		var r retentionReport
		if e := json.Unmarshal([]byte(raw), &r); e != nil || r.Inbox != 1 || r.OlderRequests != 1 || r.DeadLetters != 1 || r.Deletions != 0 || r.ActiveWorkflows != active || r.FinishedWorkflows != terminal {
			t.Fatalf("invalid retention preview: %v %s", e, raw)
		}
	}
	preview(2, 0)
	docker("", "exec", name, "pg_dump", "-Fc", "-U", "postgres", "-f", "/tmp/restore.dump", "ledger")
	docker("", "exec", name, "createdb", "-U", "postgres", "restored")
	docker("", "exec", name, "pg_restore", "--exit-on-error", "--single-transaction", "-U", "postgres", "-d", "restored", "/tmp/restore.dump")
	if !migrate("restored").Current() {
		t.Fatal("restored schema not recognized")
	}
	configure("restored")
	preflight("")
	preview(2, 0)
	run("restored")
	preview(0, 2)
	const proof = `SELECT
 (SELECT debit FROM account)=700 AND
 (SELECT count(*) FROM hatch_receipts WHERE id='from-legacy' AND data='legacy')=1 AND
 (SELECT count(*) FROM protoflow.inbox WHERE entry_kind='request')=1 AND
 (SELECT count(*) FROM protoflow.messages WHERE topic='carry' AND status='pending' AND uuid='old')=1 AND
 (SELECT count(*) FROM protoflow.messages WHERE topic='orders.paid.pfsub.billing')=1 AND
 (SELECT count(*) FROM protoflow.messages WHERE topic='orders.paid.pfsub.audit')=1 AND
 (SELECT count(*) FROM protoflow.messages WHERE topic IN ('dispatch.expired','orders.paid','orders.reminder'))=0 AND
 (SELECT count(*) FROM protoflow.messages WHERE topic='dispatch.ready')=1 AND
 (SELECT count(*) FROM protoflow.dead_letter_queue WHERE uuid='old-dlq')=1`
	if sql("restored", proof) != "t" || sql("ledger", "SELECT count(*) FROM protoflow.messages WHERE topic='dispatch.ready'") != "0" {
		t.Fatal("message, receipt, sibling copy, dead letter, join, or debit did not survive restore exactly once")
	}
	t.Log("restored pg_dump into another database, replayed receipt, kept both subscriber copies, canceled timer, completed join once and verified one 700-cent debit")
}
