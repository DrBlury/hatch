package commands

import (
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/drblury/hatch/internal/scaffold"
	"github.com/drblury/hatch/internal/serviceconfig"
)

func TestRequestReusesConsoleExample(t *testing.T) {
	t.Chdir(t.TempDir())
	runCLI(t, "init", "local", "--profile", "local", "--skip-tidy")
	t.Chdir("local")
	_, project, err := currentProject()
	if err != nil {
		t.Fatal(err)
	}
	example := project.FirstRequest()
	var writes atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writes.Add(1)
		data, e := io.ReadAll(r.Body)
		if e != nil || r.Method != example.Method || r.URL.Path != example.Path || string(data) != example.Body {
			t.Error("wrong sample")
		}
		w.WriteHeader(202)
	}))
	defer server.Close()
	runCLI(t, "setup", "--port", "api="+strings.TrimPrefix(server.URL, "http://127.0.0.1:"))
	for _, cmd := range [][]string{{"POST", "/orders", "--data", "{}"}, {"POST", "/other"}, {"POST", "/orders?x=1"}, {"GET", "/orders"}} {
		if _, err := execute(t, append([]string{"request", "--sample"}, cmd...)...); err == nil {
			t.Fatal("unreviewed target accepted")
		}
	}
	if writes.Load() != 0 {
		t.Fatal("sent invalid request")
	}
	runCLI(t, "request", "POST", "/orders", "--sample")
	if writes.Load() != 1 {
		t.Fatal("expected one submission")
	}
}

func TestDevSQLitePreflight(t *testing.T) {
	t.Setenv("CGO_ENABLED", "0")
	if err := checkSQLiteBuild(t.Context(), t.TempDir()); err == nil || !strings.Contains(err.Error(), "go env CGO_ENABLED CC") {
		t.Fatalf("no helpful error for disabled CGO: %v", err)
	}
}

func TestDevExampleFollowsAsReader(t *testing.T) {
	p, err := scaffold.Preset("orders")
	if err != nil {
		t.Fatal(err)
	}
	p.Runtime.Operations = "replay"
	p.Runtime.Auth = "bearer"
	p.WebUIEnabled = true
	var hits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.URL.Path != "/api/events" || r.URL.Query().Get("correlation_id") != traceTestID || r.Method != "GET" || r.Header.Get("Authorization") != "Bearer "+traceTestReader {
			t.Error("dashboard read sent wrong request")
			w.WriteHeader(401)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, tracePage(traceLast, traceFirst))
	}))
	defer server.Close()
	c := &serviceconfig.Config{ServerPort: 8080, APIToken: traceTestAPI}
	c.Protoflow.WebUIEnabled = true
	c.Protoflow.WebUIPort = server.Listener.Addr().(*net.TCPAddr).Port
	c.Protoflow.OperationsReadToken = traceTestReader
	c.Protoflow.OperationsToken = traceTestOperator
	sample := devExample(p, c)
	if sample == nil || sample.Read == nil || hits.Load() != 0 {
		t.Fatal("missing or automatic request")
	}
	rows, err := sample.Read(t.Context(), traceTestID)
	if err != nil || len(rows) != 2 || rows[1].Kind != "failed" || strings.Contains(fmt.Sprint(rows), "private-value") {
		t.Fatal("unexpected dashboard response")
	}
	for _, bad := range []string{"", traceTestAPI, traceTestOperator} {
		c.Protoflow.OperationsReadToken = bad
		if devExample(p, c).Read != nil {
			t.Fatal("dashboard read requires its own key")
		}
	}
	c.Protoflow.OperationsReadToken = traceTestReader
	p.Runtime.Operations = "off"
	if devExample(p, c).Read != nil || hits.Load() != 1 {
		t.Fatal("disabled operations should not poll")
	}
}

func TestDevExample(t *testing.T) {
	p, err := scaffold.Preset("minimal")
	if err != nil {
		t.Fatal(err)
	}
	c := &serviceconfig.Config{}
	c.ServerPort = 8080
	if devExample(p, c) != nil {
		t.Fatal("no application API")
	}
	p.WithAPIWeaver = true
	p.Runtime.Auth = "bearer"
	p.Resources = []scaffold.Resource{{Name: "Ticket", Path: "/tickets", Properties: "hours:integer:required:min=7"}}
	if devExample(p, c) != nil {
		t.Fatal("missing bearer key")
	}
	c.APIToken = strings.Repeat("secret", 8)
	const id = "01JGWYYHQWGBQX0A184W5QJB5V"
	var hits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := hits.Add(1)
		data, err := io.ReadAll(r.Body)
		if err != nil || r.Method != "POST" || r.URL.Path != "/tickets" || r.Header.Get("Authorization") != "Bearer "+c.APIToken || string(data) != `{"hours":7}` || r.Header.Get("Content-Type") != "application/json" {
			t.Error("did not send the reviewed request")
			w.WriteHeader(400)
			return
		}
		switch n {
		case 1:
			w.Header().Set("X-Request-ID", id)
			w.Header().Set("Hatch-Event", "published")
			w.WriteHeader(201)
		case 2:
			w.Header().Set("X-Request-ID", c.APIToken)
			w.Header().Set("Location", "/other")
			w.WriteHeader(307)
		case 3:
			w.Header().Add("X-Request-ID", id)
			w.Header().Add("X-Request-ID", id)
			w.WriteHeader(403)
		default:
			t.Error("unexpected request")
		}
		_, _ = fmt.Fprint(w, "private ", c.APIToken)
	}))
	defer server.Close()
	c.ServerPort = server.Listener.Addr().(*net.TCPAddr).Port
	example := devExample(p, c)
	if example == nil || example.Address != server.Listener.Addr().String() || example.Path != "/tickets" || example.Body != `{"hours":7}` || strings.Contains(fmt.Sprint(example), c.APIToken) || hits.Load() != 0 {
		t.Fatal("unsafe or incomplete preview")
	}
	for i, code := range []int{201, 307, 403} {
		result := example.Send(t.Context())
		if result.Code != code || result.Published != (i == 0) || (i == 0 && result.RequestID != id) || (i > 0 && result.RequestID != "") || hits.Load() != int32(i+1) || strings.Contains(fmt.Sprint(result), c.APIToken) {
			t.Fatalf("unexpected result on request %d", i)
		}
	}
	c.Protoflow.HTTPBindHost = "::"
	if !strings.HasPrefix(devExample(p, c).Address, "[::1]:") {
		t.Fatal("expected local IPv6")
	}
	c.ServerPort = 0
	if devExample(p, c) != nil {
		t.Fatal("ephemeral port")
	}
	c.ServerPort = 8080
	p.Scenario = "warehouse"
	if devExample(p, c) != nil {
		t.Fatal("a scenario needs a separate command")
	}
}
