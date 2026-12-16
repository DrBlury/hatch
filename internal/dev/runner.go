// Package dev builds and runs a single project process. It never starts
// Docker, modifies project files, or stops processes it did not launch.
package dev

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/drblury/hatch/internal/queues"
)

type Link struct{ Name, URL string }

// Explorer points to the API documentation of one native build. Check the
// server in the background. Only open a browser for a still-current build.
type Explorer struct {
	Address string
	Ready   func(context.Context) bool
	Open    func() error
}

// Example is the synthetic request offered for this build only. Credentials
// stay inside Send. Never include a response body or transport error in Outcome.
type Example struct {
	Method, Address, Path, Body string
	Send                        func(context.Context) Outcome
	Dashboard                   string
	Read                        func(context.Context, string) ([]queues.Step, error)
}
type Outcome struct {
	Code      int
	RequestID string
	Published bool
}
type Launch struct {
	Links    []Link
	Explorer *Explorer
	Example  *Example
}

type Event struct {
	Links    []Link
	Explorer *Explorer
	Example  *Example
	State    string
	Line     string
	IsError  bool
}

type Options struct {
	Dir     string
	Check   func() (Launch, error)
	Restart <-chan struct{}
	Watch   bool
}

// snapshot watches only inputs that can affect the generated service. Changes
// to log files, database journals or generated executables never cause a loop.
func snapshot(dir string) (string, error) {
	hash := sha256.New()
	paths := append([]string{dir}, linkedModules(dir)...)
	for _, root := range paths {
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			name := d.Name()
			if d.IsDir() {
				if path != root && (strings.HasPrefix(name, ".") || name == "vendor" || name == "bin" || name == "node_modules" || name == "dist" || name == "build") {
					return fs.SkipDir
				}
				return nil
			}
			if !d.Type().IsRegular() || strings.HasSuffix(name, "_test.go") {
				return nil
			}
			switch name {
			case "go.mod", "go.sum":
			case ".env", "go.work", "hatch.yaml":
				if root != dir {
					return nil
				}
			default:
				switch filepath.Ext(name) {
				case ".go", ".html", ".css", ".js", ".yml", ".yaml", ".json", ".proto":
				default:
					return nil
				}
			}
			info, err := d.Info()
			if err != nil {
				return err
			}
			_, _ = fmt.Fprintf(hash, "%s\x00%d\x00%d\n", path, info.Size(), info.ModTime().UnixNano())
			return nil
		})
		if err != nil {
			return "", err
		}
	}
	return string(hash.Sum(nil)), nil
}

type stream struct {
	pending string
	send    func(string)
}

func (s *stream) Write(p []byte) (int, error) {
	s.pending += string(p)
	for {
		line, tail, ok := strings.Cut(s.pending, "\n")
		if !ok {
			break
		}
		s.send(strings.TrimSuffix(line, "\r"))
		s.pending = tail
	}
	if len(s.pending) > 65536 {
		s.flush()
	}
	return len(p), nil
}
func (s *stream) flush() {
	if s.pending != "" {
		s.send(s.pending)
		s.pending = ""
	}
}

type process struct {
	cmd  *exec.Cmd
	done chan struct{}
	err  error
}

func (p *process) stop() error {
	if p == nil {
		return nil
	}
	if runtime.GOOS == "windows" {
		_ = p.cmd.Process.Kill()
	} else {
		_ = p.cmd.Process.Signal(os.Interrupt)
	}
	timer := time.NewTimer(12 * time.Second)
	defer timer.Stop()
	select {
	case <-p.done:
		return nil
	case <-timer.C:
		_ = p.cmd.Process.Kill()
		<-p.done
		return errors.New("service did not stop in 12 seconds and was terminated")
	}
}

func launch(dir, binary string, emit func(Event)) (*process, error) {
	cmd := exec.Command(binary)
	cmd.Dir = dir
	cmd.WaitDelay = 2 * time.Second
	out := &stream{send: func(line string) { emit(Event{Line: line}) }}
	stderr := &stream{send: func(line string) { emit(Event{Line: line, IsError: true}) }}
	cmd.Stdout, cmd.Stderr = out, stderr
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	p := &process{cmd: cmd, done: make(chan struct{})}
	go func() {
		err := cmd.Wait()
		out.flush()
		stderr.flush()
		p.err = err
		close(p.done)
	}()
	return p, nil
}

func available(ctx context.Context, address string) bool {
	var lc net.ListenConfig
	listener, err := lc.Listen(ctx, "tcp", address)
	if err != nil {
		return false
	}
	return listener.Close() == nil
}

// A browser command can still be queued when the child exits.
func (p *process) liveExplorer(target *Explorer) *Explorer {
	if target == nil {
		return nil
	}
	view := *target
	view.Open = func() error {
		select {
		case <-p.done:
			return errors.New("service stopped")
		default:
			return target.Open()
		}
	}
	return &view
}

// Scope the key to this process even before the UI sees the stop event.
func (p *process) whileRunning(sample *Example) *Example {
	if sample == nil || sample.Send == nil {
		return nil
	}
	example := *sample
	example.Send = func(ctx context.Context) Outcome {
		select {
		case <-p.done:
			return Outcome{}
		case <-ctx.Done():
			return Outcome{}
		default:
			return sample.Send(ctx)
		}
	}
	if sample.Read != nil {
		example.Read = func(ctx context.Context, id string) ([]queues.Step, error) {
			select {
			case <-p.done:
				return nil, errors.New("service stopped")
			case <-ctx.Done():
				return nil, ctx.Err()
			default:
				return sample.Read(ctx, id)
			}
		}
	}
	return &example
}

func Run(ctx context.Context, o Options, send func(Event)) (result error) {
	dir, err := os.MkdirTemp("", "hatch-dev-*")
	if err != nil {
		return err
	}
	defer func() { result = errors.Join(result, os.RemoveAll(dir)) }()
	var mu sync.Mutex
	emit := func(e Event) { mu.Lock(); defer mu.Unlock(); send(e) }
	state := func(name, line string) { emit(Event{State: name, Line: line}) }
	report := func(state string, err error) { emit(Event{State: state, Line: err.Error(), IsError: true}) }
	var current *process
	var done <-chan struct{}
	defer func() { result = errors.Join(result, current.stop()) }()
	var generation int
	build := func() error {
		start := time.Now()
		workspace := Workspace(o.Dir)
		if workspace == "off" {
			state("building", "Compiling the service")
		} else {
			state("building", "Compiling with the project's go.work")
		}
		var next Launch
		if o.Check != nil {
			var checkErr error
			next, checkErr = o.Check()
			if checkErr != nil {
				return checkErr
			}
		}
		// Alternate output names. A failed compilation never disturbs the live
		// binary and Windows can keep its current executable open.
		binary := filepath.Join(dir, fmt.Sprintf("service-%d.exe", generation%2))
		cmd := exec.CommandContext(ctx, "go", "build", "-mod=readonly", "-o", binary, ".")
		cmd.WaitDelay = 3 * time.Second
		cmd.Dir = o.Dir
		SetGoEnv(cmd)
		log := &stream{send: func(line string) { emit(Event{Line: line, IsError: true}) }}
		cmd.Stdout, cmd.Stderr = log, log
		err := cmd.Run()
		log.flush()
		if err != nil {
			return fmt.Errorf("compile: %w", err)
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if current != nil {
			state("restarting", "Stopping the previous process")
			if err = current.stop(); err != nil {
				report("stopped", err)
			}
			current, done = nil, nil
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		// During a rebuild this check must happen after stopping the previous
		// process. Never offer to send credentials to an occupied listener.
		if next.Explorer != nil && !available(ctx, next.Explorer.Address) {
			next.Explorer = nil
		}
		if next.Example != nil && !available(ctx, next.Example.Address) {
			next.Example = nil
		} else if sample := next.Example; sample != nil && sample.Read != nil && !available(ctx, sample.Dashboard) {
			sample.Read = nil
		}
		current, err = launch(o.Dir, binary, emit)
		if err != nil {
			return err
		}
		generation++
		done = current.done
		emit(Event{State: "running", Line: fmt.Sprintf("Build %d   ·   %s   ·   PID %d", generation, time.Since(start).Round(time.Millisecond), current.cmd.Process.Pid), Links: next.Links, Explorer: current.liveExplorer(next.Explorer), Example: current.whileRunning(next.Example)})
		return nil
	}
	var ticker *time.Ticker
	var ticks <-chan time.Time
	var signature string
	if o.Watch {
		signature, err = snapshot(o.Dir)
		if err != nil {
			return err
		}
		ticker = time.NewTicker(400 * time.Millisecond)
		defer ticker.Stop()
		ticks = ticker.C
	}
	rebuild := true
	for {
		if ctx.Err() != nil {
			return nil
		}
		if rebuild {
			rebuild = false
			if err = build(); err != nil {
				if ctx.Err() != nil {
					return nil
				}
				if !o.Watch {
					return err
				}
				if current != nil {
					report("last good build", fmt.Errorf("%w. Previous service still running", err))
				} else {
					report("build failed", err)
				}
			}
		}
		select {
		case <-ctx.Done():
			return nil
		case _, ok := <-o.Restart:
			if !ok {
				o.Restart = nil
				continue
			}
			rebuild = true
		case <-ticks:
			next, e := snapshot(o.Dir)
			if e != nil {
				if !errors.Is(e, os.ErrNotExist) {
					report("watch error", e)
				}
				continue
			}
			if next != signature {
				signature = next
				rebuild = true
			}
		case <-done:
			err = current.err
			current, done = nil, nil
			if ctx.Err() != nil {
				return nil
			}
			if !o.Watch {
				return err
			}
			if err != nil {
				report("stopped", fmt.Errorf("service exited: %w", err))
			} else {
				state("stopped", "Service exited. Watching for edits.")
			}
		}
	}
}
