package commands

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/drblury/hatch/internal/scaffold"
	"github.com/spf13/cobra"
)

type smokeReport struct {
	Project    string   `json:"project"`
	Flow       string   `json:"flow"`
	Checks     []string `json:"checks"`
	RequestID  string   `json:"request_id,omitempty"`
	Receipt    string   `json:"receipt,omitempty"`
	TotalCents int64    `json:"total_cents,omitempty"`
	ElapsedMS  int64    `json:"elapsed_ms"`
	OK         bool     `json:"ok"`
	Error      string   `json:"error,omitempty"`
}

func smokeCmd() *cobra.Command {
	var machine bool
	var timeout time.Duration
	cmd := &cobra.Command{
		Use: "smoke", Args: cobra.NoArgs, Short: "Exercise the live local API with one sample write",
		Long:    "Check the project's event contract and the running service, then exercise one flow. Orders and API services retain one sample receipt. Catalog and cache services create and remove a temporary record. With multiple features, submissions take priority, then catalog, then keys. For a read-only check, use hatch contracts --live.",
		Example: "  hatch smoke\n  hatch smoke --json --timeout 45s",
		RunE: func(cmd *cobra.Command, args []string) error {
			if timeout <= 0 {
				return errors.New("--timeout must be positive")
			}
			start := time.Now()
			ctx, cancel := context.WithTimeout(cmd.Context(), timeout)
			defer cancel()
			var report smokeReport
			err := report.run(ctx)
			report.ElapsedMS = time.Since(start).Milliseconds()
			report.OK = err == nil
			if err != nil {
				report.Error = err.Error()
			}
			if machine {
				if printErr := printJSON(cmd, report); printErr != nil {
					return printErr
				}
			} else {
				report.show(cmd)
			}
			return err
		},
	}
	cmd.Flags().DurationVar(&timeout, "timeout", 30*time.Second, "Time budget including receipt delivery")
	cmd.Flags().BoolVar(&machine, "json", false, "Print a machine-readable result")
	return cmd
}

func (r *smokeReport) show(cmd *cobra.Command) {
	if r.Project == "" || r.Flow == "" {
		return
	}
	cmd.Printf("%s   /   SMOKE TEST   ·   %s\n", r.Project, r.Flow)
	for _, check := range r.Checks {
		cmd.Printf("  ✓  %s\n", check)
	}
	if r.RequestID != "" {
		cmd.Println("  Request ID   " + r.RequestID)
	}
	if r.Receipt != "" {
		cmd.Println("  Receipt      hatch request " + r.Receipt)
	}
	if r.OK {
		cmd.Printf("\n  Passed in %d ms\n", r.ElapsedMS)
	}
}

func submissionPath(p scaffold.Project) string {
	if p.Orders() {
		return "/orders"
	}
	return "/examples"
}

func (r *smokeReport) run(ctx context.Context) error {
	dir, p, err := currentProject()
	if err != nil {
		return err
	}
	r.Project = p.ProjectName
	switch {
	case p.Submissions():
		r.Flow = submissionPath(p)
	case p.Template == "catalog" && p.WithAPIWeaver:
		r.Flow = "/products"
	case p.WithKVAPI:
		r.Flow = "/kv/{key}"
	default:
		return errors.New("no built-in HTTP write flow, use hatch events and hatch try <topic> --example for a local handler")
	}
	set, err := checkContracts(ctx, dir, p)
	if err != nil {
		return err
	}
	r.Checks = append(r.Checks, "Local HTTP routes, event contracts and subscriptions agree")
	api, err := projectAPI(ctx, dir, p)
	if err != nil {
		return err
	}
	if p.WithInfraEndpoints {
		if err = r.contracts(ctx, api, &set); err != nil {
			return err
		}
	}
	switch r.Flow {
	case "/products":
		return r.product(ctx, api)
	case "/kv/{key}":
		return r.key(ctx, api)
	default:
		return r.submit(ctx, api)
	}
}

func (r *smokeReport) contracts(ctx context.Context, a *localAPI, set *contractSet) error {
	// Public probes must work without the service's shared credential.
	public := *a
	public.token = ""
	ready, err := public.expect(ctx, "GET", "/readyz", "", "", 200)
	if err != nil {
		return err
	}
	var state struct{ Status string }
	if json.Unmarshal(ready.body, &state) != nil || state.Status != "ready" {
		return errors.New("the running service is not ready")
	}
	if err = set.checkLive(ctx, a); err != nil {
		return err
	}
	r.Checks = append(r.Checks, "Readiness and both deployed contracts verified")
	return nil
}

func (a *localAPI) expect(ctx context.Context, method, path, data, match string, code int) (localResponse, error) {
	var body io.Reader
	if data != "" {
		body = strings.NewReader(data)
	}
	result, err := a.call(ctx, method, path, body, match)
	if err != nil {
		return result, err
	}
	if err = expectStatus(result, method, path, code); err != nil {
		return result, err
	}
	return result, nil
}

func expectStatus(reply localResponse, method, path string, code int) error {
	if reply.code == code {
		return nil
	}
	hint := ""
	switch reply.code {
	case http.StatusUnauthorized:
		hint = ", check the active .env and restart after rotating credentials"
	case http.StatusServiceUnavailable:
		hint = ", run hatch status --wait 30s and inspect service logs"
	}
	return fmt.Errorf("%s %s returned HTTP %d, expected %d%s", method, path, reply.code, code, hint)
}

func (r *smokeReport) submitted(reply localResponse) error {
	id := reply.header.Get("X-Request-ID")
	if !safeLocalID.MatchString(id) {
		return errors.New("missing or invalid X-Request-ID on the write")
	}
	r.RequestID = id
	return nil
}

func (r *smokeReport) submit(ctx context.Context, a *localAPI) error {
	data, status := `{"name":"Hatch smoke test","description":"Verify the event pipeline"}`, http.StatusCreated
	if r.Flow == "/orders" {
		data, status = `{"sku":"clay","quantity":3,"unit_price_cents":1299}`, http.StatusAccepted
	}
	result, err := a.expect(ctx, "POST", r.Flow, data, "", status)
	if err != nil {
		return err
	}
	if r.Receipt, err = result.recordPath(r.Flow); err != nil {
		return err
	}
	if err = r.submitted(result); err != nil {
		return err
	}
	if result.header.Get("Hatch-Event") != "published" {
		return errors.New("the API did not confirm event publication")
	}
	r.Checks = append(r.Checks, "Sample accepted and event published")
	reply, err := a.receipt(ctx, r.Receipt)
	if err != nil {
		return fmt.Errorf("sample accepted, retry hatch request %s: %w", r.Receipt, err)
	}
	if err = expectStatus(reply, "GET", r.Receipt, 200); err != nil {
		return err
	}
	var receipt struct {
		ID, Name, State, SKU string
		Quantity             int64
		Total                int64  `json:"total_cents"`
		Correlation          string `json:"correlation_id"`
	}
	if json.Unmarshal(reply.body, &receipt) != nil || r.Flow+"/"+receipt.ID != r.Receipt || receipt.Correlation != r.RequestID {
		return errors.New("the receipt does not match the submission ID and request ID")
	}
	if r.Flow == "/orders" {
		if receipt.State != "priced" || receipt.Total != 3897 || receipt.SKU != "clay" || receipt.Quantity != 3 {
			return errors.New("incorrect receipt, expected three clay items totaling 3897 cents")
		}
		r.TotalCents = receipt.Total
		r.Checks = append(r.Checks, "Stored receipt for 3 × 1299 = 3897 cents")
	} else {
		if receipt.State != "processed" || receipt.Name != "Hatch smoke test" {
			return errors.New("unexpected example receipt")
		}
		r.Checks = append(r.Checks, "Example processed and receipt stored")
	}
	r.Checks = append(r.Checks, "APIWeaver request ID matched the Protoflow receipt")
	return nil
}
