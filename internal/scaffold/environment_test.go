package scaffold

import (
	"bytes"
	"encoding/hex"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/drblury/hatch/internal/serviceconfig"
)

func profileProject(t *testing.T, id string) Project {
	t.Helper()
	p, err := Preset("orders")
	if err != nil {
		t.Fatal(err)
	}
	p.ProjectName, p.Module = "bakery", "example.org/test/bakery"
	if err = p.ApplyProfile(id); err != nil {
		t.Fatal(err)
	}
	p.Runtime.Secrets = []string{"SESSION_KEY", "COOKIE_SALT"}
	return p
}

func renderProfile(t *testing.T, p Project) Files {
	t.Helper()
	f, err := p.Render()
	if err != nil {
		t.Fatal(err)
	}
	return f
}
func readLocal(t *testing.T, dir string) map[string]string {
	t.Helper()
	v, err := serviceconfig.ReadEnv(filepath.Join(dir, ".env"))
	if err != nil {
		t.Fatal(err)
	}
	return v
}
func readEnvBytes(t *testing.T, dir string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, ".env"))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestPrivateEnvironmentAtInstallationOnly(t *testing.T) {
	for _, id := range IDs(Profiles) {
		t.Run(id, func(t *testing.T) {
			p := profileProject(t, id)
			f := renderProfile(t, p)
			sample := bytes.Clone(f[".env.example"])
			if !bytes.Equal(sample, f[".env"]) {
				t.Fatal("preview materialized credentials")
			}
			blank, err := serviceconfig.ParseEnv("sample", bytes.NewReader(sample))
			if err != nil {
				t.Fatal(err)
			}
			seen := map[string]bool{}
			for range 2 {
				dir := t.TempDir()
				if err := f.WriteNew(dir); err != nil {
					t.Fatal(err)
				}
				v := readLocal(t, dir)
				if !strings.HasPrefix(v["COMPOSE_PROJECT_NAME"], "hatch-bakery-") || seen[v["COMPOSE_PROJECT_NAME"]] {
					t.Fatal("Compose namespace was reused")
				}
				seen[v["COMPOSE_PROJECT_NAME"]] = true
				for _, s := range p.Secrets() {
					key := s.Key
					if val, ok := blank[key]; !ok || val != "" {
						t.Fatalf("%s needs an empty placeholder", key)
					}
					data, err := hex.DecodeString(v[key])
					if err != nil || len(data) < 20 || seen[v[key]] {
						t.Fatalf("%s missing, short or reused", key)
					}
					seen[v[key]] = true
					for name, b := range f {
						if bytes.Contains(b, []byte(v[key])) {
							t.Fatalf("private %s in %s", key, name)
						}
					}
				}
				for _, name := range []string{".gitignore", ".dockerignore"} {
					if !bytes.Contains(f[name], []byte("\n.env\n")) || !bytes.Contains(f[name], []byte("\n.env.*\n")) {
						t.Fatalf("%s does not protect credentials", name)
					}
				}
				info, err := os.Stat(filepath.Join(dir, ".env"))
				if err != nil || runtime.GOOS != "windows" && info.Mode().Perm() != 0600 {
					t.Fatal("local environment is not private")
				}
				before := readEnvBytes(t, dir)
				result, err := p.Configure(dir, SetupOptions{})
				if err != nil || result.Created || len(result.Changed) != 0 || !bytes.Equal(before, readEnvBytes(t, dir)) {
					t.Fatalf("second setup changed data: %v %v", result, err)
				}
			}
			if !bytes.Equal(f[".env"], sample) || !bytes.Equal(f[".env.example"], sample) {
				t.Fatal("plan mutated")
			}
		})
	}
}

func TestSetupRotationAndProtection(t *testing.T) {
	p := profileProject(t, "backend")
	dir := t.TempDir()
	if err := renderProfile(t, p).WriteNew(dir); err != nil {
		t.Fatal(err)
	}
	before := readLocal(t, dir)
	file := filepath.Join(dir, ".env")
	doc := strings.ReplaceAll(string(readEnvBytes(t, dir)), "\n", "\r\n")
	doc = strings.Replace(doc, "SESSION_KEY="+before["SESSION_KEY"], "export SESSION_KEY='old # secret'  # owner's note # keep this", 1)
	doc += "\r\nCUSTOM=\"a # b\" # private\r\n"
	if err := os.WriteFile(file, []byte(doc), 0600); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"HATCH_DB_PASSWORD", "HATCH_BROKER_PASSWORD", "HATCH_KV_PASSWORD", "UNKNOWN_SECRET"} {
		if _, err := p.Configure(dir, SetupOptions{Rotate: []string{"SESSION_KEY", key}}); err == nil {
			t.Fatalf("rotated protected %s", key)
		}
	}
	opts := SetupOptions{Rotate: []string{"HATCH_API_TOKEN", "SESSION_KEY"}, DryRun: true}
	r, err := p.Configure(dir, opts)
	if err != nil || !slices.Equal(r.Changed, opts.Rotate) || !bytes.Equal([]byte(doc), readEnvBytes(t, dir)) {
		t.Fatalf("unexpected preview: %+v %v", r, err)
	}
	opts.DryRun = false
	if _, err = p.Configure(dir, opts); err != nil {
		t.Fatal(err)
	}
	after := readLocal(t, dir)
	for key, value := range before {
		if (after[key] == value) == slices.Contains(opts.Rotate, key) {
			t.Fatalf("unexpected update to %s", key)
		}
	}
	text := string(readEnvBytes(t, dir))
	if strings.Contains(text, "old # secret") || !strings.Contains(text, "  # owner's note # keep this\r\n") || !strings.HasSuffix(text, "CUSTOM=\"a # b\" # private\r\n") {
		t.Fatal("lost formatting or kept an old secret")
	}
	lost := strings.Replace(text, after["HATCH_DB_PASSWORD"], "", 1)
	if err = os.WriteFile(file, []byte(lost), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = p.Configure(dir, SetupOptions{}); err == nil || !strings.Contains(err.Error(), "restore") || !bytes.Equal(readEnvBytes(t, dir), []byte(lost)) {
		t.Fatal("replaced existing database credentials")
	}
}

func TestCloneBootstrapAndFileSafety(t *testing.T) {
	p := profileProject(t, "backend")
	dir := t.TempDir()
	f := renderProfile(t, p)
	for _, name := range []string{Manifest, ".env.example"} {
		if err := os.WriteFile(filepath.Join(dir, name), f[name], 0644); err != nil {
			t.Fatal(err)
		}
	}
	env := filepath.Join(dir, ".env")
	if _, err := p.Configure(dir, SetupOptions{Rotate: []string{"SESSION_KEY"}}); err == nil {
		t.Fatal("rotation created an environment")
	}
	planned, err := p.Configure(dir, SetupOptions{DryRun: true})
	if err != nil || !planned.Created || !slices.Contains(planned.Changed, "HATCH_API_TOKEN") {
		t.Fatalf("preview %+v: %v", planned, err)
	}
	if _, err = os.Stat(env); !os.IsNotExist(err) {
		t.Fatal("dry run wrote a file")
	}
	t.Setenv("PUB_SUB_SYSTEM", "unrelated")
	t.Setenv("HATCH_API_TOKEN", "invalid-parent-value")
	result, err := p.Configure(dir, SetupOptions{})
	if err != nil || !result.Created {
		t.Fatalf("clone setup: %v", err)
	}
	if readLocal(t, dir)["PUB_SUB_SYSTEM"] != "nats-jetstream" {
		t.Fatal("inherited process overrides")
	}
	if runtime.GOOS == "windows" {
		return
	}
	if err = os.Chmod(env, 0644); err != nil {
		t.Fatal(err)
	}
	before := readEnvBytes(t, dir)
	result, err = p.Configure(dir, SetupOptions{})
	if err != nil || !result.Permissions || !bytes.Equal(before, readEnvBytes(t, dir)) {
		t.Fatal("failed to restore permissions")
	}
	info, err := os.Stat(env)
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatal("wrong permission")
	}
	outside := filepath.Join(t.TempDir(), "independent")
	if err = os.Rename(env, outside); err != nil {
		t.Fatal(err)
	}
	if err = os.Symlink(outside, env); err != nil {
		t.Fatal(err)
	}
	if _, err = p.Configure(dir, SetupOptions{Rotate: []string{"SESSION_KEY"}}); err == nil {
		t.Fatal("followed symlink")
	}
	data, err := os.ReadFile(outside)
	if err != nil || !bytes.Equal(data, before) {
		t.Fatal("modified destination")
	}
}

func TestAutomaticAndFixedPorts(t *testing.T) {
	p := profileProject(t, "backend")
	dir := t.TempDir()
	f := renderProfile(t, p)
	sample, _ := serviceconfig.ParseEnv("example", bytes.NewReader(f[".env.example"]))
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()
	busy := ln.Addr().(*net.TCPAddr).Port
	sample["APP_SERVER_PORT"] = strconv.Itoa(busy)
	sample["DATABASE_URL"] = "postgres://custom@external.example.org:5432/remote"
	if err := p.configureLocal(sample, SetupOptions{AutoPorts: true, Ports: []string{"db=5544", "kv=6380", "broker=4522"}}, false); err != nil {
		t.Fatal(err)
	}
	if sample["APP_SERVER_PORT"] == strconv.Itoa(busy) || sample["DATABASE_URL"] != "postgres://custom@external.example.org:5432/remote" || sample["NATS_URL"] != "nats://hatch@localhost:4522" || !strings.Contains(sample["KV_URL"], ":6380") {
		t.Fatal("busy port, external URL or service endpoint was not handled")
	}
	if err = f.WriteNew(dir); err != nil {
		t.Fatal(err)
	}
	original := readLocal(t, dir)
	opts := SetupOptions{Ports: []string{"broker=4611", "db=5543", "api=8182"}, Settings: []string{"level=debug", "nats-ack-wait=48s", "nats-max-deliver=7"}}
	if _, err = p.Configure(dir, opts); err != nil {
		t.Fatal(err)
	}
	next := readLocal(t, dir)
	if next["APP_SERVER_PORT"] != "8182" || !strings.Contains(next["DATABASE_URL"], ":5543/") || next["LOGGER_LEVEL"] != "debug" || next["NATS_MAX_DELIVER"] != "7" || next["NATS_ACK_WAIT"] != "48s" {
		t.Fatal("setup failed to apply overrides")
	}
	for _, s := range p.Secrets() {
		if original[s.Key] != next[s.Key] {
			t.Fatal("reconfiguring changed", s.Key)
		}
	}
	before := readEnvBytes(t, dir)
	for i, bad := range []SetupOptions{
		{Ports: []string{"api=1234", "kv=1234"}}, {Ports: []string{"unknown=8082"}}, {Ports: []string{"db=-1"}},
		{Settings: []string{"timeout=0s"}}, {Settings: []string{"unsupported=test"}}, {Settings: []string{"level=warn\nCUSTOM=oops"}},
		{Settings: []string{"nats-group=outside # change"}}, {Settings: []string{"nats-stream=company.events"}}, {Settings: []string{"nats-max-deliver=0"}},
	} {
		if _, err = p.Configure(dir, bad); err == nil || !bytes.Equal(before, readEnvBytes(t, dir)) {
			t.Fatalf("invalid override %d accepted or wrote file", i)
		}
	}
}

func TestAutomaticPortsIPv6(t *testing.T) {
	ln, err := net.Listen("tcp6", "[::1]:0")
	if err != nil {
		t.Skipf("IPv6 loopback unavailable: %v", err)
	}
	defer func() { _ = ln.Close() }()
	busy := strconv.Itoa(ln.Addr().(*net.TCPAddr).Port)
	p := profileProject(t, "backend")
	f := renderProfile(t, p)
	for _, tc := range []struct{ key, bind string }{{"APP_SERVER_PORT", "APP_BIND_HOST"}, {"WEBUI_PORT", "APP_BIND_HOST"}, {"METRICS_PORT", "METRICS_BIND_HOST"}} {
		sample, err := serviceconfig.ParseEnv("example", bytes.NewReader(f[".env.example"]))
		if err != nil {
			t.Fatal(err)
		}
		sample[tc.bind] = "::1"
		sample[tc.key] = busy
		if err = p.configureLocal(sample, SetupOptions{AutoPorts: true}, false); err != nil {
			t.Fatal(err)
		}
		if sample[tc.key] == busy {
			t.Errorf("%s reused an active IPv6 port", tc.key)
		}
	}
}

func TestReviewedSettingsGuard(t *testing.T) {
	p := profileProject(t, "backend")
	dir := t.TempDir()
	if err := renderProfile(t, p).WriteNew(dir); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, ".env")
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	opts := SetupOptions{Settings: []string{"level=debug"}, ReviewedChanges: []string{}}
	if _, err = p.Configure(dir, opts); err == nil || !strings.Contains(err.Error(), "differ from the preview") {
		t.Fatalf("unreviewed changes accepted: %v", err)
	}
	if after, e := os.ReadFile(path); e != nil || !bytes.Equal(before, after) {
		t.Fatal("unreviewed save modified the environment")
	}
	opts.ReviewedChanges = []string{"LOGGER_LEVEL"}
	if _, err = p.Configure(dir, opts); err != nil {
		t.Fatal(err)
	}
}

func TestInvalidRuntimeChoices(t *testing.T) {
	for _, name := range []string{"PASSWORD", "HATCH_API_TOKEN", "APP_KEY=canary", "COMPOSE_PROJECT_KEY", "AWS_ACCESS_KEY", "EXAMPLE\n_KEY", "app_token", "foo", "SESSION_KEY"} {
		p := profileProject(t, "backend")
		p.Runtime.Secrets = append(p.Runtime.Secrets, name)
		if err := p.Validate(); err == nil || strings.Contains(fmt.Sprint(err), "canary") {
			t.Fatalf("invalid secret name permitted or printed")
		}
	}
	for _, args := range [][]string{{"retries=-1"}, {"body-limit=9999999999"}, {"timeout=25h"}, {"retry-max=100ms"}, {"log=raw"}, {"bind=example.org"}, {"nats-stream=foo.bar"}, {"kafka-offset=oldest"}} {
		p := profileProject(t, "backend")
		if err := p.Runtime.SetOptions(args); err == nil && p.Validate() == nil {
			t.Fatalf("accepted %v", args)
		}
	}
}
