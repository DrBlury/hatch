package commands

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/drblury/hatch/internal/scaffold"
	"github.com/drblury/hatch/internal/serviceconfig"
)

const (
	traceReader   = "PROTOFLOW_OPERATIONS_READ_TOKEN"
	traceOperator = "PROTOFLOW_OPERATIONS_TOKEN"
	traceLimit    = 512
	traceBytes    = 1 << 20
)

var (
	errTraceSettings = errors.New("cannot read the local dashboard settings, run hatch validate and check hatch setup")
	errTraceDisabled = errors.New("trace history is disabled, use a running service generated with --operations read or replay")
	errTraceResponse = errors.New("the local dashboard returned invalid trace metadata, check the service version and dashboard port")
	traceLabel       = regexp.MustCompile(`^[A-Za-z0-9._:@*-]{0,256}$`)
)

type traceClient struct {
	address  string
	id       string
	token    string
	operator string
	private  []string
	client   *http.Client
}

func projectTrace(ctx context.Context, id string) (*traceClient, error) {
	return projectDashboard(ctx, id, "trace")
}

func projectDashboard(ctx context.Context, id, command string) (*traceClient, error) {
	dir, err := findProjectRoot()
	if err != nil {
		return nil, errors.New("run hatch " + command + " inside a generated service")
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, errTraceSettings
	}
	defer func() { _ = root.Close() }()
	recipe, err := readDiffFile(root, scaffold.Manifest)
	if err != nil {
		return nil, errTraceSettings
	}
	p, err := scaffold.DecodeProject(recipe)
	if err != nil || p.Validate() != nil {
		return nil, errTraceSettings
	}
	if command == "interruptions" && !p.Distributed() {
		return nil, errors.New("interruption review requires a running shared or Kubernetes service")
	}
	if command == "deliveries" && (!p.Distributed() || len(p.RecipientNames()) == 0 || p.Operations() == "off" || !p.WebUIEnabled) {
		return nil, errDeliveryUnavailable
	}
	if command == "dlq" && (p.Operations() == "off" || !p.WebUIEnabled || !p.SQLTransport()) {
		return nil, errQueueUnavailable
	}
	if p.Operations() == "off" || !p.WebUIEnabled {
		return nil, errTraceDisabled
	}
	raw, err := readDiffFile(root, ".env")
	if err != nil {
		return nil, errTraceSettings
	}
	values, err := serviceconfig.ParseEnv(".env", bytes.NewReader(raw))
	if err != nil {
		return nil, errTraceSettings
	}
	return newTraceClient(ctx, dir, p, values, id)
}

func newTraceClient(ctx context.Context, dir string, p scaffold.Project, values map[string]string, id string) (*traceClient, error) {
	// A reader doesn't need the server's database, application or replay
	// credentials. Use the same environment precedence for dashboard keys.
	cfg := &serviceconfig.Config{}
	get := func(key, fallback string) string {
		if v, ok := values[key]; ok {
			fallback = v
		}
		return cfg.Value(key, fallback)
	}
	enabled, err := strconv.ParseBool(get("WEBUI_ENABLED", "true"))
	port, portErr := strconv.Atoi(get("WEBUI_PORT", strconv.Itoa(p.Port("dashboard"))))
	if err != nil || portErr != nil || port < 1 || port > 65535 {
		return nil, errTraceSettings
	}
	if !enabled {
		return nil, errTraceDisabled
	}
	reader, operator := get(traceReader, ""), get(traceOperator, "")
	token := reader
	if token == "" && p.Operations() == "replay" {
		token = operator
	}
	if len(token) < 32 || len(token) > 256 || strings.IndexFunc(token, func(r rune) bool { return r < 33 || r > 126 }) >= 0 ||
		token == get("HATCH_API_TOKEN", "") || reader == operator && p.Operations() == "replay" {
		return nil, errTraceSettings
	}
	cfg.Protoflow.HTTPBindHost = get("APP_BIND_HOST", "127.0.0.1")
	cfg = publishedConfig(ctx, dir, cfg)
	client := &traceClient{
		address: scaffold.LoopbackAddress(cfg.Protoflow.HTTPBindHost, port), id: id, token: token,
		client: dashboardHTTPClient(),
	}
	if p.Operations() == "replay" && operator != reader && operator != get("HATCH_API_TOKEN", "") && len(operator) >= 32 && len(operator) <= 256 && strings.IndexFunc(operator, func(r rune) bool { return r < 33 || r > 126 }) < 0 {
		client.operator = operator
	}
	keys := []string{"HATCH_API_TOKEN", traceReader, traceOperator}
	for _, name := range p.RecipientNames() {
		keys = append(keys, serviceconfig.RecipientPrefix(name)+"_TOKEN")
	}
	for _, s := range p.Secrets() {
		keys = append(keys, s.Key)
	}
	for _, key := range keys {
		for _, secret := range []string{values[key], get(key, "")} {
			if secret != "" && !slices.Contains(client.private, secret) {
				client.private = append(client.private, secret)
			}
		}
	}
	if client.sensitive(id) {
		return nil, errors.New("use a non-secret request ID to look up a trace")
	}
	return client, nil
}

func dashboardHTTPClient() *http.Client {
	return &http.Client{
		Timeout:       4 * time.Second,
		Transport:     &http.Transport{DisableKeepAlives: true, DisableCompression: true, MaxResponseHeaderBytes: 32 << 10},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

func (c *traceClient) sensitive(s string) bool {
	for _, secret := range c.private {
		if strings.Contains(s, secret) {
			return true
		}
	}
	return false
}

// Replies are local, bounded and never forwarded verbatim. Dead-letter
// operations are bodyless. Only delivery reviews submit a short JSON object.
func (c *traceClient) dashboard(ctx context.Context, method, path, credential string) ([]byte, int, error) {
	return c.dashboardRequest(ctx, method, path, credential, nil)
}

func (c *traceClient) dashboardRequest(ctx context.Context, method, path, credential string, payload []byte) ([]byte, int, error) {
	return c.dashboardWithReason(ctx, method, path, credential, payload, "")
}

func (c *traceClient) dashboardWithReason(ctx context.Context, method, path, credential string, payload []byte, reason string) ([]byte, int, error) {
	var body io.Reader
	if payload != nil {
		body = bytes.NewReader(payload)
	}
	req, err := http.NewRequestWithContext(ctx, method, "http://"+c.address+path, body)
	if err != nil {
		return nil, 0, errTraceSettings
	}
	if payload != nil {
		req.GetBody = nil
		req.Header.Set("Content-Type", "application/json")
	}
	if reason != "" {
		req.Header.Set("X-Protoflow-Reason", reason)
	}
	req.Header.Set("Authorization", "Bearer "+credential)
	req.Header.Set("Accept", "application/json")
	res, err := c.client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, 0, ctx.Err()
		}
		return nil, 0, errors.New("the local dashboard did not respond, check hatch status")
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusOK {
		return nil, res.StatusCode, nil
	}
	content, _, err := mime.ParseMediaType(res.Header.Get("Content-Type"))
	if err != nil || content != "application/json" || res.ContentLength > traceBytes {
		return nil, res.StatusCode, errTraceResponse
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, traceBytes+1))
	if err != nil && ctx.Err() != nil {
		return nil, res.StatusCode, ctx.Err()
	}
	if err != nil || len(data) > traceBytes {
		return nil, res.StatusCode, errTraceResponse
	}
	return data, res.StatusCode, nil
}

func (c *traceClient) read(ctx context.Context) ([]traceEvent, error) {
	endpoint := "/api/events?limit=" + strconv.Itoa(traceLimit) + "&correlation_id=" + url.QueryEscape(c.id)
	data, status, err := c.dashboard(ctx, http.MethodGet, endpoint, c.token)
	if err != nil {
		return nil, err
	}
	switch status {
	case http.StatusOK:
		return c.decode(data)
	case http.StatusUnauthorized, http.StatusForbidden:
		return nil, errors.New("the dashboard denied trace access, check hatch setup and restart the service after rotating credentials")
	case http.StatusNotFound:
		return nil, errTraceDisabled
	case http.StatusServiceUnavailable, http.StatusTooManyRequests:
		return nil, errors.New("the local dashboard is temporarily unavailable, retry later")
	default:
		return nil, fmt.Errorf("the local dashboard returned HTTP %d", status)
	}
}

// Never pass response text through to the terminal or JSON export. Parse
// the bounded event list individually and keep only dashboard export fields.
func (c *traceClient) decode(data []byte) ([]traceEvent, error) {
	var page struct {
		Capacity int
		Items    json.RawMessage
	}
	if json.Unmarshal(data, &page) != nil || page.Capacity < 1 || page.Capacity > traceLimit {
		return nil, errTraceResponse
	}
	dec := json.NewDecoder(bytes.NewReader(page.Items))
	if tok, err := dec.Token(); err != nil || tok != json.Delim('[') {
		return nil, errTraceResponse
	}
	items := make([]traceEvent, 0)
	var previous uint64
	for dec.More() {
		e := traceEvent{DurationMS: -1}
		if len(items) >= page.Capacity || dec.Decode(&e) != nil || !c.valid(e) {
			return nil, errTraceResponse
		}
		n, err := strconv.ParseUint(e.ID, 10, 64)
		if err != nil || n == 0 || strconv.FormatUint(n, 10) != e.ID || previous != 0 && n >= previous {
			return nil, errTraceResponse
		}
		previous = n
		e.At = e.At.UTC()
		items = append(items, e)
	}
	slices.Reverse(items)
	return items, nil
}

func (c *traceClient) valid(e traceEvent) bool {
	switch e.Kind {
	case "published", "processed", "poisoned", "failed", "replayed":
	default:
		return false
	}
	if e.CorrelationID != c.id || e.At.IsZero() || e.DurationMS < 0 || e.DurationMS > float64(time.Duration(1<<63-1))/float64(time.Millisecond) {
		return false
	}
	for _, s := range []string{e.Instance, e.Handler, e.Topic, e.MessageID} {
		if !traceLabel.MatchString(s) || c.sensitive(s) {
			return false
		}
	}
	return true
}
