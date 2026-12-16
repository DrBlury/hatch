package scaffold

import (
	"bytes"
	"crypto/rand"
	"errors"
	"fmt"
	"go/format"
	"io/fs"
	"maps"
	"os"
	"path"
	"slices"
	"strings"
	"text/template"
)

// Files is a generation plan. Formatting, conflict checks and index updates all
// run against memory, including during dry runs.
type Files map[string][]byte

func (f Files) Names() []string { return slices.Sorted(maps.Keys(f)) }

func (f Files) render(name string, src []byte, data any) error {
	t, err := template.New(name).Option("missingkey=error").Parse(string(src))
	if err != nil {
		return err
	}
	var b bytes.Buffer
	if err = t.Execute(&b, data); err != nil {
		return err
	}
	return f.create(name, b.Bytes())
}

func (f Files) create(name string, data []byte) error {
	for old := range f {
		if strings.EqualFold(old, name) {
			return fmt.Errorf("%s already exists", old)
		}
	}
	return f.set(name, data)
}

func (f Files) set(name string, data []byte) error {
	if !fs.ValidPath(name) || strings.ContainsAny(name, "\\:") {
		return fmt.Errorf("invalid output path %q", name)
	}
	if strings.HasSuffix(name, ".go") {
		src, err := format.Source(data)
		if err != nil {
			return fmt.Errorf("format %s: %w", name, err)
		}
		data = src
	}
	f[name] = data
	return nil
}

// WriteNew writes only inside a fresh, private staging directory.
func (f Files) WriteNew(dir string) error {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	// Only materialize credentials at the write boundary. A preview or
	// reusable generation plan contains the blank example, never local values.
	if sample, ok := f[".env.example"]; ok && f[Manifest] != nil {
		p, err := DecodeProject(f[Manifest])
		if err != nil {
			return err
		}
		local, _, err := p.localEnvironment(sample, nil, SetupOptions{})
		if err != nil {
			return err
		}
		f = maps.Clone(f)
		f[".env"] = local
	}
	for _, name := range f.Names() {
		if err = root.MkdirAll(path.Dir(name), 0755); err != nil {
			return err
		}
		mode := fs.FileMode(0644)
		if name == ".env" {
			mode = 0600
		}
		out, err := root.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
		if err != nil {
			return err
		}
		_, err = out.Write(f[name])
		if err = errors.Join(err, out.Close()); err != nil {
			return err
		}
	}
	return nil
}

type Change func(Files) error

const readme = "README.md"

// Edit opens only the project sources needed by the operation. Refuse symlinks
// and lost updates, and undo replacements if a later commit fails.
func Edit(dir string, folders []string, dryRun bool, change Change) ([]string, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer func() { _ = root.Close() }()
	before := Files{}
	modes := map[string]fs.FileMode{}
	inputs := []string{Manifest}
	if !slices.Contains(folders, "internal") {
		inputs = append(inputs, eventDir)
	}
	for _, folder := range append(inputs, folders...) {
		err = fs.WalkDir(root.FS(), folder, func(name string, entry fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				if (name == Manifest || name == eventDir || name == ParcelProtoFile || name == ParcelGoFile) && errors.Is(walkErr, fs.ErrNotExist) {
					return nil
				}
				return walkErr
			}
			if entry.IsDir() {
				return nil
			}
			if !entry.Type().IsRegular() {
				return fmt.Errorf("refusing non-regular file %s", name)
			}
			if name != AsyncAPIFile && name != "go.mod" && name != ParcelProtoFile && !slices.Contains([]string{".yaml", ".yml", ".go"}, path.Ext(name)) {
				return nil
			}
			info, err := entry.Info()
			if err != nil {
				return err
			}
			modes[name] = info.Mode().Perm()
			before[name], err = root.ReadFile(name)
			return err
		})
		if err != nil {
			return nil, err
		}
	}
	// A starter guide is optional. Leave deleted, linked and large custom
	// documents alone instead of treating them as required project sources.
	if info, e := root.Lstat(readme); e == nil && info.Mode().IsRegular() && info.Size() <= 1<<20 {
		if data, e := root.ReadFile(readme); e == nil {
			before[readme], modes[readme] = data, info.Mode().Perm()
		}
	}
	plan := maps.Clone(before)
	if err = change(plan); err != nil {
		return nil, err
	}
	var names []string
	for _, name := range plan.Names() {
		if old, ok := before[name]; !ok || !sameGeneratedText(old, plan[name]) {
			names = append(names, name)
		}
	}
	if dryRun || len(names) == 0 {
		return names, nil
	}
	scratch := ".hatch-" + rand.Text()
	if err = root.Mkdir(scratch, 0700); err != nil {
		return nil, err
	}
	defer func() { _ = root.RemoveAll(scratch) }()
	var committed []string
	rollback := func(cause error) error {
		for _, name := range committed {
			if _, exists := before[name]; exists {
				cause = errors.Join(cause, root.Rename(path.Join(scratch, "old", name), name))
			} else {
				cause = errors.Join(cause, root.Remove(name))
			}
		}
		return cause
	}
	for _, name := range names {
		if err = root.MkdirAll(path.Dir(name), 0755); err != nil {
			return nil, err
		}
		stage := path.Join(scratch, "new", name)
		if err = root.MkdirAll(path.Dir(stage), 0700); err != nil {
			return nil, err
		}
		mode := fs.FileMode(0644)
		if old, exists := before[name]; exists {
			mode = modes[name]
			backup := path.Join(scratch, "old", name)
			if err = root.MkdirAll(path.Dir(backup), 0700); err != nil {
				return nil, err
			}
			if err = root.WriteFile(backup, old, mode); err != nil {
				return nil, err
			}
		}
		if err = root.WriteFile(stage, plan[name], mode); err != nil {
			return nil, err
		}
	}
	for _, name := range names {
		stage := path.Join(scratch, "new", name)
		if old, exists := before[name]; exists {
			current, err := root.ReadFile(name)
			if err != nil || !bytes.Equal(old, current) {
				return nil, rollback(fmt.Errorf("%s changed during generation", name))
			}
			if err = root.Rename(stage, name); err != nil {
				return nil, rollback(err)
			}
		} else if err = root.Link(stage, name); err != nil {
			return nil, rollback(err)
		}
		committed = append(committed, name)
	}
	return names, nil
}

// Capture the original bytes before inserting into a generated source. If
// the owner edited it, keep that insertion instead of replacing their file.
type originalSource struct {
	name string
	data []byte
}

func (f Files) record(edit func(*Project), originals ...originalSource) error {
	raw, ok := f[Manifest]
	if !ok {
		return nil
	} // Older projects predate the manifest.
	p, err := DecodeProject(raw)
	if err != nil {
		return fmt.Errorf("%s: %w", Manifest, err)
	}
	managed := f[eventEmbed] != nil || f[AsyncAPIFile] != nil
	var previous Files
	if managed && f[AsyncAPIFile] != nil {
		previous, err = p.Render()
		if err != nil {
			return err
		}
		if !sameGeneratedText(previous[AsyncAPIFile], f[AsyncAPIFile]) {
			return staleEvents()
		}
	}
	edit(&p)
	if err = p.Validate(); err != nil {
		return err
	}
	encoded, err := p.Encode()
	if err != nil {
		return err
	}
	f[Manifest], err = withComments(raw, encoded)
	if err != nil || !managed {
		return err
	}
	next, err := p.Render()
	if err != nil {
		return err
	}
	if err = f.applyEvents(next); err != nil {
		return err
	}
	// Reuse the two renders from the event check. The first handler or
	// collection can also change the runnable examples in the starter guide.
	for _, src := range append(originals, originalSource{readme, f[readme]}) {
		old, fresh := previous[src.name], next[src.name]
		if old == nil || fresh == nil || !sameGeneratedText(src.data, old) || sameGeneratedText(old, fresh) {
			continue
		}
		crlf, lf := []byte("\r\n"), []byte("\n")
		fresh = bytes.ReplaceAll(fresh, crlf, lf)
		if bytes.Contains(src.data, crlf) {
			fresh = bytes.ReplaceAll(fresh, lf, crlf)
		}
		f[src.name] = fresh
	}
	return nil
}

// A Windows checkout may have CRLF line endings even when the committed
// templates use LF. Only normalize for drift checks. The edit transaction
// still compares the original bytes before replacing any file.
func sameGeneratedText(a, b []byte) bool {
	if bytes.Equal(a, b) {
		return true
	}
	crlf, lf := []byte("\r\n"), []byte("\n")
	if !bytes.Contains(a, crlf) && !bytes.Contains(b, crlf) {
		return false
	}
	return bytes.Equal(bytes.ReplaceAll(a, crlf, lf), bytes.ReplaceAll(b, crlf, lf))
}
