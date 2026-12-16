package commands

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/drblury/hatch/internal/gomodule"
	"github.com/drblury/hatch/internal/scaffold"
	"github.com/spf13/cobra"
	"golang.org/x/mod/modfile"
)

// Every Git operation runs in a private, disposable directory. Git cannot
// discover an enclosing checkout, inherit its index or rewrite the destination.
type githubStage struct {
	ctx context.Context
	dir string
}

func (s githubStage) run(tool string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(s.ctx, tool, args...)
	cmd.Dir = s.dir
	for _, pair := range cmd.Environ() {
		key, _, _ := strings.Cut(pair, "=")
		key = strings.ToUpper(key)
		if strings.HasPrefix(key, "GIT_") || (strings.HasPrefix(key, "GH_") && key != "GH_CONFIG_DIR" && key != "GH_TOKEN") {
			continue
		}
		cmd.Env = append(cmd.Env, pair)
	}
	cmd.Env = append(cmd.Env, "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+os.DevNull,
		"GIT_TERMINAL_PROMPT=0", "GIT_ALLOW_PROTOCOL=https", "GIT_CEILING_DIRECTORIES="+filepath.Dir(s.dir),
		"GIT_LITERAL_PATHSPECS=1", "GH_HOST=github.com", "GH_PROMPT_DISABLED=1", "GH_NO_UPDATE_NOTIFIER=1")
	// Never echo output from a failed credential helper, transport or API call.
	return cmd.Output()
}

func (s githubStage) git(args ...string) ([]byte, error) {
	flags := []string{"-c", "core.hooksPath=" + filepath.Join(s.dir, ".no-hooks"),
		"-c", "credential.helper=", "-c", "credential.https://github.com.helper=!gh auth git-credential",
		"-c", "http.followRedirects=false"}
	return s.run("git", append(flags, args...)...)
}

func (s githubStage) api(target any, args ...string) error {
	out, err := s.run("gh", append([]string{"api", "--hostname", "github.com"}, args...)...)
	if err != nil {
		return err
	}
	return json.Unmarshal(out, target)
}

// Resolve dependencies from freshly rendered sources. No local go.mod, go.sum
// or other file becomes part of the commit, even for a resumed upload.
func (s githubStage) prepare(plan scaffold.Files, local *os.Root) error {
	root, err := os.OpenRoot(s.dir)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	for name, body := range plan {
		if err = root.MkdirAll(filepath.Dir(name), 0700); err != nil {
			return err
		}
		if err = root.WriteFile(name, body, 0600); err != nil {
			return err
		}
	}
	if err = gomodule.Tidy(s.ctx, s.dir); err != nil {
		return errors.New("go mod tidy failed for the generated baseline, check module access")
	}
	if _, err = root.Lstat(".git"); !errors.Is(err, os.ErrNotExist) {
		return errors.New("unexpected repository in the temporary directory")
	}
	// Recheck file types and contents after running the external Go tool.
	// A directory substituted for a file could otherwise stage a whole tree.
	for name, body := range plan {
		if name == "go.mod" {
			continue
		}
		current, err := readDiffFile(root, name)
		if err != nil || !bytes.Equal(current, body) {
			return errors.New("the generated files changed before staging")
		}
	}
	for _, name := range []string{"go.mod", "go.sum"} {
		generated, err := readDiffFile(root, name)
		if err != nil || len(generated) == 0 {
			return errors.New("go mod tidy did not produce both module files")
		}
		if name == "go.mod" {
			resolved, err := modfile.Parse(name, generated, nil)
			if err != nil || resolved.Module == nil || len(resolved.Replace) != 0 ||
				resolved.Module.Mod.Path != modfile.ModulePath(plan[name]) {
				return errors.New("unexpected module configuration in generated baseline")
			}
		}
		if local != nil {
			actual, err := readDiffFile(local, name)
			if err != nil || !sameSource(actual, generated) {
				return errors.New("module files differ from the generated baseline. Review go mod tidy -diff before publishing or use Git directly")
			}
		}
	}
	if _, err = s.git("init", "--template=", "--initial-branch=main"); err != nil {
		return errors.New("could not initialize the temporary repository, check your Git installation")
	}
	names := append(plan.Names(), "go.sum")
	// Every path is known. update-index handles literal generated files even
	// if the project binary's ignore rule happens to match a source filename.
	if _, err = s.git(append([]string{"update-index", "--add", "--"}, names...)...); err != nil {
		return errors.New("could not stage the generated baseline")
	}
	return nil
}

type githubRepository struct {
	ID         uint64
	Name       string `json:"full_name"`
	Visibility string
}

func (g githubOptions) matches(repo githubRepository) bool {
	return repo.ID > 0 && strings.EqualFold(repo.Name, g.repo) && repo.Visibility == g.visibility
}

// The recovery code is a content check, not an access token. A recreated
// repository with the same name, a different visibility or changed bytes
// must never turn a failed first push into an update to another repository.
func (g githubOptions) recoveryCode(id uint64, tree []byte) string {
	digest := sha256.Sum256(fmt.Appendf(nil, "%s:%s:%d:%s", strings.ToLower(g.repo), g.visibility, id, tree))
	return fmt.Sprintf("%x", digest[:16])
}

func (g githubOptions) publish(cmd *cobra.Command, plan scaffold.Files, local *os.Root) error {
	for _, tool := range []string{"git", "gh"} {
		if _, err := exec.LookPath(tool); err != nil {
			return fmt.Errorf("install %s and sign in with gh auth login before publishing", tool)
		}
	}
	ctx, cancel := context.WithTimeout(cmd.Context(), 5*time.Minute)
	defer cancel()
	dir, err := os.MkdirTemp("", "hatch-github-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	stage := githubStage{ctx: ctx, dir: dir}
	cmd.Printf("Preparing the generated baseline for %s (%s). Local edits and credentials stay local.\n", g.repo, g.visibility)
	if err = stage.prepare(plan, local); err != nil {
		return err
	}
	var user struct {
		ID    uint64
		Login string
	}
	if err = stage.api(&user, "user"); err != nil || user.ID == 0 || !githubOwner.MatchString(user.Login) {
		return errors.New("cannot identify the GitHub account. Check gh auth status --hostname github.com")
	}
	// Use GitHub's no-reply address, never a personal email from local config.
	address := fmt.Sprintf("%d+%s@users.noreply.github.com", user.ID, user.Login)
	if _, err = stage.git("-c", "user.name="+user.Login, "-c", "user.email="+address,
		"commit", "-m", "Create service with Hatch"); err != nil {
		return errors.New("could not create the initial commit in the temporary repository")
	}
	tree, err := stage.git("rev-parse", "HEAD^{tree}")
	if err != nil || len(bytes.TrimSpace(tree)) == 0 {
		return errors.New("cannot verify the initial commit")
	}
	var created githubRepository
	if g.resume == "" {
		owner, name, _ := strings.Cut(g.repo, "/")
		endpoint := "user/repos"
		if !strings.EqualFold(owner, user.Login) {
			endpoint = "orgs/" + owner + "/repos"
		}
		if err = stage.api(&created, "--method", "POST", endpoint, "--raw-field", "name="+name,
			"--field", fmt.Sprintf("private=%t", g.visibility == "private"), "--field", "auto_init=false"); err != nil ||
			!g.matches(created) {
			return errors.New("could not confirm creation of a new GitHub repository. Check the name, visibility and permissions. Existing repositories are never reused")
		}
	}

	var current githubRepository
	err = stage.api(&current, "repos/"+g.repo)
	if err != nil || !g.matches(current) || (created.ID != 0 && created.ID != current.ID) {
		if created.ID != 0 {
			return g.interrupted(created.ID, tree)
		}
		return errors.New("could not confirm the original GitHub repository and visibility")
	}
	if g.resume != "" && g.resume != g.recoveryCode(current.ID, tree) {
		return errors.New("the recovery code does not match this repository and generated baseline")
	}
	remote := "https://github.com/" + g.repo
	refs, err := stage.git("ls-remote", "--refs", remote+".git")
	if err != nil {
		return g.interrupted(current.ID, tree)
	}
	if len(bytes.TrimSpace(refs)) != 0 {
		return errors.New("the GitHub repository is no longer empty. Inspect it before continuing with Git directly")
	}
	if _, err = stage.git("push", remote+".git", "HEAD:refs/heads/main"); err != nil {
		return g.interrupted(current.ID, tree)
	}
	cmd.Printf("Published %s on main (%s).\n  Clone for ongoing work with gh repo clone %s in a separate directory.\n", remote, g.visibility, g.repo)
	return nil
}

func (g githubOptions) interrupted(id uint64, tree []byte) error {
	return fmt.Errorf("could not confirm the first push. Inspect https://github.com/%s and check permissions for contents and workflows. If the repository is empty, retry from the service directory with:\n  %s --resume %s",
		g.repo, g.publishCommand(), g.recoveryCode(id, tree))
}
