package commands

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/drblury/hatch/internal/scaffold"
)

func TestGitHubPreview(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("PATH", t.TempDir()) // No Git, gh, Go or network for either preview.
	for _, args := range [][]string{
		{"--github", ""}, {"--github", "https://github.com/acme/demo"}, {"--github", "acme/."},
		{"--github", "acme/../demo"}, {"--github", "a/b.git"}, {"--github", "a/b\n"},
		{"--github", "--force/main"}, {"--github-visibility", "public"},
		{"--github", "acme/demo", "--github-visibility", "internal"},
	} {
		if _, err := execute(t, append([]string{"init", "demo", "--dry-run"}, args...)...); err == nil {
			t.Errorf("accepted %q", args)
		}
	}
	out := runCLI(t, "init", "demo", "--profile", "full", "--github", "acme/demo", "--dry-run")
	_, plan, ok := strings.Cut(out, "GitHub   /")
	if !ok || !strings.Contains(plan, "private") || !strings.Contains(plan, ".env.example") ||
		strings.Contains(plan, "\n  .env\n") || !strings.Contains(plan, ".github/workflows/ci.yml") ||
		!strings.Contains(plan, "go.sum") {
		t.Fatal(out)
	}
	if _, err := execute(t, "init", "demo", "--github", "acme/demo", "--skip-tidy"); err == nil {
		t.Fatal("skipped dependencies for first push")
	}
	if items, err := os.ReadDir("."); err != nil || len(items) > 0 {
		t.Fatalf("preview created files: %v, %v", items, err)
	}
	runCLI(t, "init", "demo", "--template", "catalog", "--skip-tidy")
	t.Chdir("demo")
	writeGitHubFixture(t, ".env.example", "private-test-value")
	writeGitHubFixture(t, ".env", "private-test-value")
	writeGitHubFixture(t, "orders.db", "private-test-value")
	for _, args := range [][]string{{}, {"--dry-run"}} {
		out = runCLI(t, append([]string{"github", "acme/demo", "--visibility", "public"}, args...)...)
		if strings.Contains(out, "private-test-value") || !strings.Contains(out, "Generated baseline") || !strings.Contains(out, "--visibility public --publish") {
			t.Fatal(out)
		}
	}
	for _, args := range [][]string{{"--resume", strings.Repeat("a", 32)}, {"--publish", "--resume", ""}, {"--publish", "--dry-run"}} {
		if _, err := execute(t, append([]string{"github", "acme/demo"}, args...)...); err == nil {
			t.Errorf("accepted %q", args)
		}
	}
	for _, name := range []string{"manual.go", "handlers/registry.go", "go.mod"} {
		writeGitHubFixture(t, name, "private-test-value")
		_, err := execute(t, "github", "acme/demo")
		if !errors.Is(err, errGitHubDrift) || strings.Contains(err.Error(), "private-test-value") {
			t.Fatalf("failed to protect %s: %v", name, err)
		}
		if name == "manual.go" {
			if err = os.Remove(name); err != nil {
				t.Fatal(err)
			}
		} else {
			// Validate each changed file independently.
			p, err := scaffold.LoadProject(scaffold.Manifest)
			if err != nil {
				t.Fatal(err)
			}
			baseline, err := p.Render()
			if err != nil {
				t.Fatal(err)
			}
			writeGitHubFixture(t, name, string(baseline[name]))
		}
	}
}

func TestGitHubAllowlist(t *testing.T) {
	for _, name := range []string{".env", ".env.local", "data.db", "../hatch.yaml", "internal/.git/config.go", "credentials.txt", "handlers/key.pem", ".github/workflows/other.yml", "contracts/shipping/v1/other.proto", "contracts/shipping/v1/other.go"} {
		if allowedGitHubPath(name) {
			t.Errorf("accepted %s", name)
		}
	}
	for _, name := range append(scaffold.StarterNames(), scaffold.ScenarioNames()...) {
		var p scaffold.Project
		var err error
		if slices.Contains(scaffold.ScenarioNames(), name) {
			p, err = scaffold.ScenarioProject(name, "local")
		} else {
			p, err = scaffold.Preset(name)
		}
		if err != nil {
			t.Fatal(err)
		}
		p.ProjectName, p.Module = "worker", "example.com/worker"
		p.Runtime.Secrets = []string{"SESSION_KEY"}
		generated, err := p.Render()
		if err != nil {
			t.Fatal(err)
		}
		plan, err := githubBaseline(p, generated)
		if err != nil || len(plan)+1 != len(generated) || plan[".env"] != nil {
			t.Fatalf("%s: %v", name, err)
		}
		generated[".env.example"] = []byte("SESSION_KEY=do-not-share\n")
		if _, err = githubBaseline(p, generated); err == nil {
			t.Fatalf("%s: allowed a non-blank secret", name)
		}
	}
}

func writeGitHubFixture(t *testing.T, name, body string) {
	t.Helper()
	if err := os.WriteFile(name, []byte(body), 0700); err != nil {
		t.Fatal(err)
	}
}

// The only destination is a disposable local bare repository. PATH replaces
// gh, go and the git transport. The real Git processes allow file transport only.
func githubFixture(t *testing.T, owner, visibility string) func(...string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("POSIX test doubles")
	}
	git, err := exec.LookPath("git")
	if err != nil {
		t.Skip("requires local Git")
	}
	home := t.TempDir()
	t.Chdir(home)
	run := func(args ...string) string {
		t.Helper()
		c := exec.CommandContext(t.Context(), git, args...)
		c.Dir = home
		c.Env = []string{"PATH=/usr/bin:/bin", "HOME=" + home, "GIT_CONFIG_GLOBAL=" + os.DevNull, "GIT_CONFIG_NOSYSTEM=1", "GIT_ALLOW_PROTOCOL=file"}
		out, err := c.CombinedOutput()
		if err != nil {
			t.Fatalf("local git %v: %v\n%s", args, err, out)
		}
		return string(out)
	}
	run("init", "--bare", "--template=", "--initial-branch=main", "target.git")
	run("init", "--template=", "--initial-branch=main")
	writeGitHubFixture(t, "keep", "staged in parent")
	run("add", "keep")
	index, err := os.ReadFile(".git/index")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		actual, err := os.ReadFile(filepath.Join(home, ".git", "index"))
		if err != nil || !bytes.Equal(index, actual) {
			t.Error("changed the parent index")
		}
		if _, err = os.Stat(filepath.Join(home, "demo", ".git")); !errors.Is(err, os.ErrNotExist) {
			t.Error("modified the project checkout")
		}
	})
	tools := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("GH_TOKEN", "")
	t.Setenv("GITHUB_TOKEN", "")
	t.Setenv("GH_HOST", "unexpected.invalid")
	t.Setenv("GH_REPO", "other/repo")
	t.Setenv("GIT_DIR", filepath.Join(home, ".git"))
	t.Setenv("GIT_INDEX_FILE", filepath.Join(home, ".git", "index"))
	t.Setenv("GIT_CONFIG_COUNT", "1")
	t.Setenv("GIT_CONFIG_KEY_0", "url.https://unexpected.invalid/.insteadOf")
	t.Setenv("GIT_CONFIG_VALUE_0", "https://github.com/")
	t.Setenv("REAL_GIT", git)
	t.Setenv("OWNER", owner)
	t.Setenv("VISIBILITY", visibility)
	t.Setenv("REMOTE_ID", "82")
	t.Setenv("PATH", tools+":/usr/bin:/bin")
	writeGitHubFixture(t, filepath.Join(tools, "go"), `#!/bin/sh
set -eu
[ "$*" = "mod tidy" ] && [ "$GOWORK" = off ] || exit 1
echo "test module checksum" > go.sum
# An unexpected file appearing between rendering and staging must stay out.
echo "private-test-value" > extra-local-file.txt
`)
	writeGitHubFixture(t, filepath.Join(tools, "gh"), `#!/bin/sh
set -eu
[ "$GH_HOST" = github.com ] && [ -z "${GH_REPO-}" ] || exit 1
case "$*" in
  "api --hostname github.com user")
    echo '{"id":26,"login":"alice"}'
    exit 0 ;;
  "api --hostname github.com --method POST "*)
    [ ! -f "$HOME/created" ] || { echo private-test-value >&2; exit 1; }
    echo "$*" > "$HOME/created" ;;
  "api --hostname github.com repos/$OWNER/demo")
    [ -f "$HOME/created" ] || exit 1 ;;
  *) exit 1 ;;
esac
printf '{"id":%s,"full_name":"%s/demo","visibility":"%s"}\n' "$REMOTE_ID" "$OWNER" "$VISIBILITY"
`)
	writeGitHubFixture(t, filepath.Join(tools, "git"), `#!/bin/sh
set -eu
[ -z "${GIT_DIR-}${GIT_INDEX_FILE-}${GIT_CONFIG_COUNT-}" ] && [ "$GIT_ALLOW_PROTOCOL" = https ] || exit 1
case "$PWD" in */hatch-github-*) ;; *) exit 1 ;; esac
export GIT_ALLOW_PROTOCOL=file
case " $* " in
  *" ls-remote --refs https://github.com/$OWNER/demo.git ")
    exec "$REAL_GIT" ls-remote --refs "$HOME/target.git" ;;
  *" push https://github.com/$OWNER/demo.git HEAD:refs/heads/main ")
    [ ! -f "$HOME/fail" ] || { echo private-test-value >&2; exit 1; }
    exec "$REAL_GIT" push "$HOME/target.git" HEAD:refs/heads/main ;;
  *" init "*|*" update-index --add -- "*|*" commit "*|*" rev-parse "*) exec "$REAL_GIT" "$@" ;;
  *) exit 1 ;;
esac
`)
	return run
}

func TestGitHubInitPublish(t *testing.T) {
	run := githubFixture(t, "alice", "private")
	out := runCLI(t, "init", "demo", "--scenario", "inventory", "--profile", "local", "--transport", "sqlite",
		"--operations", "replay", "--secret", "SESSION_KEY", "--github", "alice/demo")
	if !strings.Contains(out, "Published https://github.com/alice/demo on main (private)") {
		t.Fatal(out)
	}
	assertGitHubCommit(t, run, "user/repos", "true")
	sample := run("--git-dir=target.git", "show", "main:.env.example")
	for _, key := range []string{"HATCH_API_TOKEN", "PROTOFLOW_OPERATIONS_TOKEN", "PROTOFLOW_OPERATIONS_READ_TOKEN", "COMPOSE_PROJECT_NAME"} {
		if !strings.Contains(sample, "\n"+key+"=\n") {
			t.Errorf("missing blank %s in the published environment template", key)
		}
	}
}

func assertGitHubCommit(t *testing.T, run func(...string) string, endpoint, private string) {
	t.Helper()
	created, err := os.ReadFile(filepath.Join(os.Getenv("HOME"), "created"))
	if err != nil || !strings.Contains(string(created), "POST "+endpoint+" --raw-field name=demo --field private="+private+" --field auto_init=false") {
		t.Fatalf("unexpected API call %s (%v)", created, err)
	}
	files := strings.Fields(run("--git-dir=target.git", "ls-tree", "-r", "--name-only", "main"))
	for _, wanted := range []string{"go.sum", "go.mod", "hatch.yaml", ".env.example", ".github/workflows/ci.yml"} {
		if !slices.Contains(files, wanted) {
			t.Errorf("missing %s", wanted)
		}
	}
	for _, forbidden := range []string{".env", ".env.live", "extra-local-file.txt", "data.db", "secret.pem", "keep"} {
		if slices.Contains(files, forbidden) {
			t.Errorf("leaked %s", forbidden)
		}
	}
	sample := run("--git-dir=target.git", "show", "main:.env.example")
	if !strings.Contains(sample, "\nSESSION_KEY=\n") || strings.Contains(sample, "private-test-value") {
		t.Fatal("unsafe environment example")
	}
	if email := strings.TrimSpace(run("--git-dir=target.git", "log", "-1", "--format=%ae", "main")); email != "26+alice@users.noreply.github.com" {
		t.Errorf("author identity: %s", email)
	}
}

func TestGitHubResume(t *testing.T) {
	run := githubFixture(t, "acme", "public")
	writeGitHubFixture(t, "fail", "")
	out, err := execute(t, "init", "demo", "--template", "minimal", "--secret", "SESSION_KEY", "--github", "acme/demo", "--github-visibility", "public")
	if err == nil || strings.Contains(out+err.Error(), "private-test-value") {
		t.Fatalf("failed push: %s, %v", out, err)
	}
	_, code, found := strings.Cut(err.Error(), "--resume ")
	if !found || !githubResume.MatchString(code) {
		t.Fatal(err)
	}
	if err = os.Remove("fail"); err != nil {
		t.Fatal(err)
	}
	t.Chdir("demo")
	for _, name := range []string{".env", ".env.example", ".env.live", "data.db", "secret.pem"} {
		writeGitHubFixture(t, name, "private-test-value")
	}
	args := []string{"github", "acme/demo", "--visibility", "public", "--publish"}
	writeGitHubFixture(t, "go.sum", "private-test-value")
	if _, err = execute(t, args...); err == nil || !strings.Contains(err.Error(), "module files differ") {
		t.Fatalf("ignored a locally edited lockfile: %v", err)
	}
	writeGitHubFixture(t, "go.sum", "test module checksum\n")
	if _, err = execute(t, args...); err == nil || !strings.Contains(err.Error(), "Existing repositories") {
		t.Fatalf("reused an existing repository: %v", err)
	}
	args = append(args, "--resume", code)
	t.Setenv("REMOTE_ID", "83")
	if _, err = execute(t, args...); err == nil || !strings.Contains(err.Error(), "recovery code") {
		t.Fatalf("resumed against another repository: %v", err)
	}
	t.Setenv("REMOTE_ID", "82")
	t.Setenv("VISIBILITY", "private")
	if _, err = execute(t, args...); err == nil || !strings.Contains(err.Error(), "visibility") {
		t.Fatalf("changed visibility: %v", err)
	}
	t.Setenv("VISIBILITY", "public")
	runCLI(t, args...)
	assertGitHubCommit(t, run, "orgs/acme/repos", "false")
	if _, err = execute(t, args...); err == nil || !strings.Contains(err.Error(), "no longer empty") {
		t.Fatalf("overwrote a nonempty repository: %v", err)
	}
}

func TestGitHubRecoveryBindsContent(t *testing.T) {
	g := githubOptions{repo: "acme/demo", visibility: "private"}
	code := g.recoveryCode(42, []byte("first tree"))
	if code == g.recoveryCode(42, []byte("changed tree")) {
		t.Fatal("a different generated service reused the recovery code")
	}
	g.visibility = "public"
	if code == g.recoveryCode(42, []byte("first tree")) {
		t.Fatal("a private recovery code allowed a public first push")
	}
}
