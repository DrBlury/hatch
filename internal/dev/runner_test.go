package dev

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestExplorerBelongsToOneProcess(t *testing.T) {
	p := &process{done: make(chan struct{})}
	calls := 0
	link := p.liveExplorer(&Explorer{Open: func() error { calls++; return nil }})
	if e := link.Open(); e != nil || calls != 1 {
		t.Fatal("active process cannot open its explorer")
	}
	close(p.done)
	if e := link.Open(); e == nil || calls != 1 {
		t.Fatal("opened a link after process exit")
	}
}

func TestExampleBelongsToOneProcess(t *testing.T) {
	ctx := t.Context()
	var lc net.ListenConfig
	listener, err := lc.Listen(ctx, "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = listener.Close() }()
	if available(ctx, listener.Addr().String()) {
		t.Fatal("address already in use should disable console requests")
	}
	calls := 0
	source := &Example{Send: func(context.Context) Outcome { calls++; return Outcome{Code: 201} }}
	proc := &process{done: make(chan struct{})}
	example := proc.whileRunning(source)
	cancelled, stop := context.WithCancel(ctx)
	stop()
	if example.Send(cancelled).Code != 0 || example.Send(ctx).Code != 201 {
		t.Fatal("unexpected response")
	}
	close(proc.done)
	if example.Send(ctx).Code != 0 || calls != 1 {
		t.Fatal("late submit reached a stopped process")
	}
}

// A listener proves that the previous binary is still serving requests when
// the next version fails to compile. It also lets us check shutdown on Windows.
func TestRebuildAndStop(t *testing.T) {
	if testing.Short() {
		t.Skip("starts a real Go process")
	}
	dir := t.TempDir()
	write := func(name, data string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", "module example.com/fixture\n\ngo 1.26\n")
	const fixture = `package main
 import ("fmt"; "net")
 func main() {
  listener,err:=net.Listen("tcp","127.0.0.1:0")
  if err!=nil { panic(err) }
  fmt.Println("ready",listener.Addr())
  for {
   c,err:=listener.Accept()
   if err!=nil {return}
   fmt.Fprint(c,%q)
   c.Close()
  }
 }
 `
	write("main.go", fmt.Sprintf(fixture, "first"))
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	events := make(chan Event, 32)
	restarts := make(chan struct{}, 1)
	result := make(chan error, 1)
	go func() {
		result <- Run(ctx, Options{Dir: dir, Watch: true, Restart: restarts}, func(e Event) {
			select {
			case events <- e:
			case <-ctx.Done():
			}
		})
		close(events)
	}()
	defer func() {
		cancel()
		if err := <-result; err != nil {
			t.Error(err)
		}
	}()
	wait := func(state, prefix string) string {
		t.Helper()
		for e := range events {
			t.Log(e.State, e.Line)
			if e.State == state && strings.HasPrefix(e.Line, prefix) {
				return strings.TrimPrefix(e.Line, prefix)
			}
		}
		t.Fatalf("service stopped before %q %q", state, prefix)
		return ""
	}
	probe := func(address, want string) {
		t.Helper()
		c, err := net.DialTimeout("tcp", address, 3*time.Second)
		if want == "" && err != nil {
			return
		}
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = c.Close() }()
		if err := c.SetReadDeadline(time.Now().Add(3 * time.Second)); err != nil {
			t.Fatal(err)
		}
		b, err := io.ReadAll(c)
		if err != nil || want == "" || string(b) != want {
			t.Fatalf("got %q (%v), want %q", b, err, want)
		}
	}
	first := wait("", "ready ")
	probe(first, "first")
	write("main.go", "package main\nfunc incomplete(\n")
	wait("last good build", "")
	probe(first, "first")
	write("main.go", fmt.Sprintf(fixture, "second"))
	second := wait("", "ready ")
	probe(second, "second")
	if second != first {
		probe(first, "")
	}
	restarts <- struct{}{}
	third := wait("", "ready ")
	probe(third, "second")
	cancel()
	for range events {
	}
	probe(third, "")
}

func TestSnapshotIgnoresOutputs(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, ".git"), 0755); err != nil {
		t.Fatal(err)
	}
	signature := func() string {
		t.Helper()
		result, err := snapshot(dir)
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	old := signature()
	for _, name := range []string{"records.db", "out.log", ".git/state.json", "sample_test.go", ".env", "config.go", "openapi.yml", "events.proto"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("sample"), 0600); err != nil {
			t.Fatal(err)
		}
		next := signature()
		expect := name == ".env" || name == "config.go" || name == "openapi.yml" || name == "events.proto"
		if (old != next) != expect {
			t.Errorf("%s changed signature: %t", name, old != next)
		}
		old = next
	}
}

func TestCheckStopsOneShotBuild(t *testing.T) {
	invalid := errors.New("bad config")
	if err := Run(t.Context(), Options{Check: func() (Launch, error) { return Launch{}, invalid }}, func(Event) {}); !errors.Is(err, invalid) {
		t.Fatalf("unexpected result: %v", err)
	}
}
