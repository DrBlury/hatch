//go:build !js || !wasm

package scaffold

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"net"
	"os"
	"path"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"

	"github.com/drblury/hatch/internal/serviceconfig"
)

// SetupOptions is intentionally separate from Runtime. These changes apply
// only to the local .env and never alter the checked-in project recipe.
type SetupOptions struct {
	Ports, Settings, Rotate []string
	// A non-nil list limits an interactive save to the exact keys reviewed.
	// The OS may assign different free port numbers between preview and save.
	ReviewedChanges   []string
	AutoPorts, DryRun bool
}

type SetupResult struct {
	Created     bool
	Changed     []string
	Permissions bool
}

// Configure prepares a clone or amends a local installation. Every proposed
// change is validated before atomically installing the private file.
func (p Project) Configure(dir string, opts SetupOptions) (SetupResult, error) {
	var result SetupResult
	if err := p.Validate(); err != nil {
		return result, err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return result, err
	}
	defer func() { _ = root.Close() }()
	read := func(name string) ([]byte, fs.FileMode, error) {
		info, err := root.Lstat(name)
		if err != nil {
			return nil, 0, err
		}
		if !info.Mode().IsRegular() {
			return nil, 0, fmt.Errorf("refusing non-regular file %s", name)
		}
		data, err := root.ReadFile(name)
		return data, info.Mode().Perm(), err
	}
	before, mode, err := read(".env")
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return result, err
	}
	result.Created = errors.Is(err, fs.ErrNotExist)
	result.Permissions = !result.Created && runtime.GOOS != "windows" && mode != 0600
	sample, _, err := read(".env.example")
	if err != nil {
		return result, err
	}
	if result.Created && len(opts.Rotate) > 0 {
		return result, errors.New("run hatch setup before rotating credentials")
	}
	after, changed, err := p.localEnvironment(sample, before, opts)
	if err != nil {
		return result, err
	}
	result.Changed = changed
	if opts.ReviewedChanges != nil && !slices.Equal(opts.ReviewedChanges, changed) {
		return result, errors.New("the local changes differ from the preview, check available ports and review again")
	}
	if opts.DryRun || (!result.Created && !result.Permissions && bytes.Equal(before, after)) {
		return result, nil
	}
	tmp := ".env.hatch-" + rand.Text()
	f, err := root.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return result, err
	}
	defer func() { _ = root.Remove(tmp) }()
	_, err = f.Write(after)
	if err = errors.Join(err, f.Close()); err != nil {
		return result, err
	}
	if result.Created {
		return result, root.Link(tmp, ".env")
	}
	current, _, err := read(".env")
	if err != nil || !bytes.Equal(before, current) {
		return result, errors.New(".env changed during setup, retry with the latest settings")
	}
	return result, root.Rename(tmp, ".env")
}

func randomHex(n int) string {
	data := make([]byte, n)
	rand.Read(data)
	return hex.EncodeToString(data)
}

func (p Project) localEnvironment(sample, existing []byte, opts SetupOptions) ([]byte, []string, error) {
	defaults, err := serviceconfig.ParseEnv(".env.example", bytes.NewReader(sample))
	if err != nil {
		return nil, nil, err
	}
	p = p.LocalSettings(defaults)
	_, managed := defaults["COMPOSE_PROJECT_NAME"]
	fresh := existing == nil
	if fresh {
		existing = sample
	}
	values, err := serviceconfig.ParseEnv(".env", bytes.NewReader(existing))
	if err != nil {
		return nil, nil, err
	}
	before := maps.Clone(values)
	// A pre-setup service has its own Compose namespace and static credentials.
	// Never silently switch the project or substitute a new password on upgrade.
	if !managed && (len(opts.Rotate)+len(opts.Ports)+len(opts.Settings) > 0 || opts.AutoPorts) {
		return nil, nil, errors.New("this older service has no managed environment, regenerate into a new directory with hatch init --from hatch.yaml")
	}
	for k, v := range defaults {
		if _, ok := values[k]; !ok {
			values[k] = v
		}
	}
	if managed {
		newInstall := strings.TrimSpace(values["COMPOSE_PROJECT_NAME"]) == ""
		if newInstall {
			values["COMPOSE_PROJECT_NAME"] = "hatch-" + strings.ToLower(p.ProjectName) + "-" + randomHex(5)
		}
		secrets := p.Secrets()
		for _, key := range opts.Rotate {
			idx := slices.IndexFunc(secrets, func(s Secret) bool { return s.Key == key })
			if idx < 0 {
				return nil, nil, errors.New("unknown key, use hatch secrets to list managed names")
			}
			if !secrets[idx].Rotatable {
				return nil, nil, fmt.Errorf("%s belongs to infrastructure, rotating it requires a coordinated change at the server", key)
			}
		}
		for _, s := range secrets {
			empty := strings.TrimSpace(values[s.Key]) == ""
			if empty && !s.Rotatable && !newInstall && !fresh {
				return nil, nil, fmt.Errorf("%s is missing for an existing stack, restore it from the .env backup that matches its data volumes", s.Key)
			}
			if empty || slices.Contains(opts.Rotate, s.Key) {
				size := 32
				if s.Key == "S3_SECRET_KEY" {
					size = 20
				}
				values[s.Key] = randomHex(size)
			}
		}
		if err = p.configureLocal(values, opts, fresh || newInstall); err != nil {
			return nil, nil, err
		}
	}
	if err = serviceconfig.ValidateFile(values, p.Defaults()); err != nil {
		return nil, nil, err
	}
	changes := map[string]string{}
	for k, v := range values {
		if old, ok := before[k]; !ok || old != v {
			changes[k] = v
		}
	}
	keys := slices.Sorted(maps.Keys(changes))
	return patchEnv(existing, changes), keys, nil
}

// Patch only managed lines. Keep custom keys, surrounding comments, quoting,
// blank lines, file order and the original line ending style.
func patchEnv(raw []byte, changes map[string]string) []byte {
	if len(changes) == 0 {
		return raw
	}
	sep := "\n"
	if bytes.Contains(raw, []byte("\r\n")) {
		sep = "\r\n"
	}
	lines := strings.Split(string(raw), "\n")
	for i, line := range lines {
		lhs, tail, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		key := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(strings.TrimPrefix(lhs, "\ufeff")), "export "))
		v, ok := changes[key]
		if !ok {
			continue
		}
		_, suffix, _ := serviceconfig.EnvValue(tail)
		if strings.HasPrefix(suffix, "#") {
			suffix = " " + suffix
		}
		lines[i] = lhs + "=" + v + suffix
		delete(changes, key)
	}
	result := strings.Join(lines, "\n")
	for _, key := range slices.Sorted(maps.Keys(changes)) {
		if result != "" && !strings.HasSuffix(result, "\n") {
			result += sep
		}
		result += key + "=" + changes[key] + sep
	}
	return []byte(result)
}

func (p Project) envDefaults() (map[string]string, error) {
	const source = "templates/project/.env.example.tmpl"
	src, err := templates.ReadFile(source)
	if err != nil {
		return nil, err
	}
	f := Files{}
	if err = f.render(".env.example", src, p); err != nil {
		return nil, err
	}
	return serviceconfig.ParseEnv(".env.example", bytes.NewReader(f[".env.example"]))
}

// Compare templates with the old and new port maps. Only rewrite generated
// local addresses. A developer's external URL or file path is never replaced.
func (p Project) configureLocal(values map[string]string, opts SetupOptions, fresh bool) error {
	explicit := maps.Clone(p.Runtime.Ports)
	p.Runtime.Ports = map[string]int{}
	for _, b := range p.Bindings() {
		port, err := strconv.Atoi(values[b.Key])
		if err != nil || port < 0 || port > 65535 {
			return fmt.Errorf("%s: expected a valid port", b.Key)
		}
		p.Runtime.Ports[b.ID] = port
	}
	old, err := p.envDefaults()
	if err != nil {
		return err
	}
	var local Runtime
	if err = local.SetPorts(opts.Ports); err != nil {
		return err
	}
	if err = local.SetOptions(opts.Settings); err != nil {
		return err
	}
	if err = p.applySettings(values, local.Settings); err != nil {
		return err
	}
	maps.Copy(p.Runtime.Ports, local.Ports)
	auto := opts.AutoPorts || (fresh && p.Runtime.AutoPorts)
	if auto || len(local.Ports) > 0 {
		if explicit == nil || opts.AutoPorts {
			explicit = map[string]int{}
		}
		maps.Copy(explicit, local.Ports)
		if auto {
			if err = p.allocatePorts(explicit, values); err != nil {
				return err
			}
		}
		p.Runtime.AutoPorts = false
		if err = p.validatePorts(); err != nil {
			return err
		}
		current, err := p.envDefaults()
		if err != nil {
			return err
		}
		for k, v := range current {
			if old[k] != v && values[k] == old[k] {
				values[k] = v
			}
		}
		for _, b := range p.Bindings() {
			values[b.Key] = strconv.Itoa(p.Port(b.ID))
		}
	}
	return nil
}

func (p Project) applySettings(values, overrides map[string]string) error {
	if len(overrides) == 0 {
		return nil
	}
	if _, ok := overrides["sql-max-deliver"]; ok && p.legacySQL {
		return errors.New("this older service does not read sql-max-deliver, generate a fresh copy from hatch.yaml and compare its configuration before upgrading")
	}
	p.Runtime.Settings = maps.Clone(overrides)
	for _, s := range p.Options() {
		if v, ok := overrides[s.ID]; ok {
			values[s.Key] = v
		} else {
			p.Runtime.Settings[s.ID] = values[s.Key]
		}
	}
	return p.validateSettings()
}

// AddressBusy recognizes a listener collision on POSIX and Winsock.
func AddressBusy(err error) bool {
	// WSAEADDRINUSE is distinct from the POSIX compatibility errno.
	return errors.Is(err, syscall.EADDRINUSE) || runtime.GOOS == "windows" && errors.Is(err, syscall.Errno(10048))
}

// Keep explicit ports fixed. Probe only during installation or a requested
// reallocation, never during preview, validation, or routine restarts.
func (p Project) allocatePorts(fixed map[string]int, values map[string]string) error {
	used := map[int]bool{}
	for _, port := range fixed {
		used[port] = true
	}
	var listeners []net.Listener
	defer func() {
		for _, l := range listeners {
			_ = l.Close()
		}
	}()
	for _, b := range p.Bindings() {
		if _, ok := fixed[b.ID]; ok {
			continue
		}
		// Compose publishes on IPv4. A native service may also need the
		// same port on IPv6, including on an IPv6-only loopback bind.
		var ipv6 bool
		switch b.ID {
		case "api", "dashboard":
			ipv6 = strings.Contains(values["APP_BIND_HOST"], ":")
		case "metrics":
			ipv6 = strings.Contains(values["METRICS_BIND_HOST"], ":")
		}
		port := p.Port(b.ID)
		for attempt := 0; ; attempt++ {
			if attempt > 64 {
				return fmt.Errorf("no free port for %s", b.ID)
			}
			if used[port] {
				port = 0
			}
			l, err := net.Listen("tcp4", "127.0.0.1:"+strconv.Itoa(port))
			if err != nil {
				if port == 0 {
					return fmt.Errorf("cannot allocate a free %s port: %w", b.ID, err)
				}
				port = 0
				continue
			}
			listeners = append(listeners, l)
			port = l.Addr().(*net.TCPAddr).Port
			if used[port] {
				port = 0
				continue
			}
			if ipv6 {
				listener, e := net.Listen("tcp6", net.JoinHostPort("::1", strconv.Itoa(port)))
				if e != nil {
					if !AddressBusy(e) {
						return fmt.Errorf("cannot check %s on IPv6 loopback, check your bind setting: %w", b.ID, e)
					}
					port = 0
					continue
				}
				listeners = append(listeners, listener)
			}
			break
		}
		used[port] = true
		p.Runtime.Ports[b.ID] = port
	}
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
