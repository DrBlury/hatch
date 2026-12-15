package commands

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"reflect"
	"regexp"
	"time"

	"github.com/drblury/apiweaver/jsonutil"
	"github.com/drblury/hatch/internal/scaffold"
	"github.com/drblury/protoflow/journal"
	"github.com/spf13/cobra"
)

type exerciseStep struct {
	Command json.RawMessage `json:"command"`
	State   string          `json:"state"`
	Outcome string          `json:"outcome,omitempty"`
	action  string
	digest  string
}

type exerciseResult struct {
	Action      string `json:"action"`
	ID          string `json:"id"`
	Sequence    uint64 `json:"sequence"`
	State       string `json:"state"`
	Outcome     string `json:"outcome,omitempty"`
	Correlation string `json:"correlation_id"`
}

type exerciseReport struct {
	Scenario        string           `json:"scenario"`
	Scope           string           `json:"scope"`
	Path            string           `json:"path"`
	ReadOnly        bool             `json:"read_only"`
	Steps           []exerciseResult `json:"steps"`
	Applied         int              `json:"applied"`
	Rejected        int              `json:"rejected"`
	ReplayChecked   bool             `json:"replay_checked"`
	ConflictChecked bool             `json:"conflict_checked"`
	OK              bool             `json:"ok"`
}

func exerciseCmd() *cobra.Command {
	var scope, check string
	var machine bool
	var timeout time.Duration
	cmd := &cobra.Command{
		Use: "exercise", Short: "Run the scenario and verify every decision, receipt and final state", Args: cobra.NoArgs,
		Long:    "Submit the commands in exercise.json to this local service in a new scope. Check idempotent retry, conflicting key reuse, ordered history and expected.json. The service keeps the records. Use --check to verify an existing run without writing.",
		Example: "  hatch exercise\n  hatch exercise --scope trial-01 --json\n  hatch exercise --check trial-01",
		RunE: func(cmd *cobra.Command, args []string) error {
			if timeout <= 0 {
				return errors.New("--timeout must be positive")
			}
			if cmd.Flags().Changed("check") && check == "" || cmd.Flags().Changed("scope") && scope == "" {
				return errors.New("supply a nonempty scope identifier")
			}
			if check != "" {
				scope = check
			}
			if scope == "" {
				scope = newDemoScope()
			}
			if !operationScope.MatchString(scope) {
				return errors.New("use a 1–64 character scope starting with a letter or digit and containing letters, digits, dot, underscore or hyphen")
			}
			ctx, cancel := context.WithTimeout(cmd.Context(), timeout)
			defer cancel()
			report := exerciseReport{Scope: scope, ReadOnly: check != ""}
			output := cmd.OutOrStdout()
			if machine {
				output = io.Discard
			}
			err := report.run(ctx, output)
			report.OK = err == nil
			if machine {
				if e := printJSON(cmd, report); e != nil {
					return e
				}
			}
			return err
		},
	}
	f := cmd.Flags()
	f.BoolVar(&machine, "json", false, "Print operation IDs, decisions and verification results as JSON")
	f.StringVar(&scope, "scope", "", "Use this new scope instead of a random one")
	f.StringVar(&check, "check", "", "Read and verify a completed exercise by scope without writing")
	f.DurationVar(&timeout, "timeout", 2*time.Minute, "Time budget for the entire exercise")
	cmd.MarkFlagsMutuallyExclusive("check", "scope")
	return cmd
}

func newDemoScope() string { return "demo-" + rand.Text()[:12] }

func readFixture(root *os.Root, name string, dest any) error {
	f, err := root.Open(name)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	const limit = 2 << 20
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() || st.Size() > limit {
		return fmt.Errorf("expected a regular %s under 2 MiB", name)
	}
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil || len(data) > limit || !jsonutil.ValidDocument(data) {
		return fmt.Errorf("use one UTF-8 JSON document with unique fields in %s (maximum 2 MiB)", name)
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	dec.DisallowUnknownFields()
	if err = dec.Decode(dest); err != nil || dec.Decode(new(any)) != io.EOF {
		return fmt.Errorf("check the format of %s", name)
	}
	return nil
}

var labelPattern = regexp.MustCompile(`^[a-z][a-z0-9_]{0,62}$`)

// Validate the complete fixture before the first write. The local recipe
// chooses the collection. A fixture cannot choose a URL, method or headers.
func exerciseFiles(ctx context.Context, dir string, p scaffold.Project) ([]exerciseStep, map[string]any, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = root.Close() }()
	var steps []exerciseStep
	var want map[string]any
	if err = readFixture(root, "exercise.json", &steps); err != nil {
		return nil, nil, err
	}
	if err = readFixture(root, "expected.json", &want); err != nil {
		return nil, nil, err
	}
	if len(steps) < 1 || len(steps) > 100 || want == nil {
		return nil, nil, errors.New("use 1–100 commands and a JSON object in expected.json")
	}
	doc, err := scaffold.ReadOpenAPI(ctx, dir)
	if err != nil {
		return nil, nil, err
	}
	item := doc.Paths.Value(p.ScenarioPath() + "/{scope}/commands")
	if item == nil || item.Post == nil || item.Post.RequestBody == nil || item.Post.RequestBody.Value == nil {
		return nil, nil, errors.New("missing scenario command route")
	}
	media := item.Post.RequestBody.Value.Content["application/json"]
	if media == nil || media.Schema == nil || media.Schema.Value == nil {
		return nil, nil, errors.New("missing scenario command schema")
	}
	for i := range steps {
		step := &steps[i]
		var body map[string]any
		if json.Unmarshal(step.Command, &body) != nil || media.Schema.Value.VisitJSON(body) != nil {
			return nil, nil, fmt.Errorf("command %d in exercise.json does not match the OpenAPI contract", i+1)
		}
		step.action, _ = body["action"].(string)
		step.digest, err = journal.CommandDigest(step.Command)
		if err != nil {
			return nil, nil, fmt.Errorf("cannot fingerprint command %d", i+1)
		}
		validDecision := step.State == "applied" && labelPattern.MatchString(step.Outcome) || step.State == "rejected" && step.Outcome == ""
		if !labelPattern.MatchString(step.action) || !validDecision {
			return nil, nil, fmt.Errorf("check the action, state and expected outcome at step %d", i+1)
		}
	}
	return steps, want, nil
}

func (r *exerciseReport) run(ctx context.Context, out io.Writer) error {
	dir, p, err := currentProject()
	if err != nil {
		return err
	}
	if p.Scenario == "" {
		return errors.New("this service has no scenario. Try hatch scenarios or run hatch smoke")
	}
	r.Scenario = p.Scenario
	set, err := checkContracts(ctx, dir, p)
	if err != nil {
		return err
	}
	steps, want, err := exerciseFiles(ctx, dir, p)
	if err != nil {
		return err
	}
	api, err := projectAPI(ctx, dir, p)
	if err != nil {
		return err
	}
	if api.display(r.Scope) != r.Scope {
		return errors.New("choose a different scope")
	}
	if err = (&smokeReport{}).contracts(ctx, api, &set); err != nil {
		return err
	}
	r.Path = p.ScenarioPath() + "/" + r.Scope
	if _, err = fmt.Fprintf(out, "\n  %s  /  %s\n  %s  ·  %d commands\n\n", p.ScenarioInfo().Title, r.Scope, p.ScenarioTopic(), len(steps)); err != nil {
		return err
	}
	if !r.ReadOnly {
		if err = r.submit(ctx, api, steps); err != nil {
			return fmt.Errorf("exercise %s: %w", r.Scope, err)
		}
	}
	if err = r.verify(ctx, api, steps, want); err != nil {
		return fmt.Errorf("exercise %s: %w", r.Scope, err)
	}
	var summary bytes.Buffer
	for _, step := range r.Steps {
		detail := step.Outcome
		if step.State == "rejected" {
			detail = "rejected as expected"
		}
		fmt.Fprintf(&summary, "  %02d   %-19s   %s\n", step.Sequence, step.Action, detail)
	}
	fmt.Fprintf(&summary, "\n  ✓  %d applied  ·  %d expected rejections  ·  history and final state match\n", r.Applied, r.Rejected)
	if r.ReplayChecked {
		fmt.Fprintln(&summary, "  ✓  Replay returned the original operation")
	}
	if r.ConflictChecked {
		fmt.Fprintln(&summary, "  ✓  Different payload with the same key returned HTTP 409")
	}
	fmt.Fprintf(&summary, "\n  hatch request %s\n  hatch request %s/history\n  hatch exercise --check %s\n", r.Path, r.Path, r.Scope)
	_, err = summary.WriteTo(out)
	return err
}

func (r *exerciseReport) submit(ctx context.Context, api *localAPI, steps []exerciseStep) error {
	if _, err := api.expect(ctx, http.MethodGet, r.Path, "", "", http.StatusNotFound); err != nil {
		return fmt.Errorf("need an unused scope. For an existing exercise try hatch exercise --check %s: %w", r.Scope, err)
	}
	// The schema can describe the shape of the command, but only the service's
	// typed validator knows cross-field rules. Check all of them before writing.
	for i, s := range steps {
		res, err := api.expect(ctx, http.MethodPost, r.Path+"/commands/validate", string(s.Command), "", http.StatusOK)
		if err != nil {
			return fmt.Errorf("command %d failed validation before submission: %w", i+1, err)
		}
		var validation struct {
			Digest string `json:"command_sha256"`
		}
		if json.Unmarshal(res.body, &validation) != nil || validation.Digest != s.digest {
			return fmt.Errorf("command %d differs after decoding at the service. No commands were submitted", i+1)
		}
	}
	for i, s := range steps {
		ref, err := api.exerciseWrite(ctx, r.Path, i, s)
		if err != nil {
			return fmt.Errorf("step %d: %w", i+1, err)
		}
		if i == 0 {
			if err = api.exerciseReplay(ctx, r.Path, ref, s); err != nil {
				return err
			}
			r.ReplayChecked = true
			for _, different := range steps[1:] {
				if different.action == s.action {
					continue
				}
				conflict, err := api.callWithKey(ctx, "POST", r.Path+"/commands", bytes.NewReader(different.Command), "", exerciseKey(0))
				if err != nil {
					return err
				}
				if conflict.code != http.StatusConflict {
					return fmt.Errorf("expected HTTP 409 on conflicting key reuse, got HTTP %d", conflict.code)
				}
				r.ConflictChecked = true
				break
			}
		}
		r.Steps = append(r.Steps, exerciseResult{Sequence: ref.sequence, Correlation: ref.requestID, ID: ref.path[len("/operations/"):]})
	}
	return nil
}

func exerciseKey(index int) string { return fmt.Sprintf("exercise-v1-%03d", index+1) }

func (a *localAPI) exerciseWrite(ctx context.Context, path string, i int, s exerciseStep) (receiptRef, error) {
	reply, err := a.callWithKey(ctx, "POST", path+"/commands", bytes.NewReader(s.Command), "", exerciseKey(i))
	if err != nil {
		return receiptRef{}, err
	}
	if reply.code != http.StatusAccepted {
		return receiptRef{}, fmt.Errorf("expected a new operation, got HTTP %d", reply.code)
	}
	ref, err := a.operation(reply)
	if err != nil {
		return receiptRef{}, err
	}
	if ref.sequence != uint64(i+1) {
		return receiptRef{}, errors.New("another writer used this scope")
	}
	saved, err := a.readReceipt(ctx, ref)
	if err != nil {
		return receiptRef{}, err
	}
	var result exerciseResult
	if json.Unmarshal(saved.body, &result) != nil || result.State != s.State || result.Outcome != s.Outcome {
		return receiptRef{}, fmt.Errorf("unexpected decision, inspect with %s", ref.command())
	}
	return ref, nil
}

func (a *localAPI) exerciseReplay(ctx context.Context, path string, first receiptRef, s exerciseStep) error {
	retry, err := a.callWithKey(ctx, "POST", path+"/commands", bytes.NewReader(s.Command), "", exerciseKey(0))
	if err != nil {
		return err
	}
	ref, err := a.operation(retry)
	if err != nil {
		return err
	}
	if retry.code != http.StatusOK || ref != first {
		return errors.New("idempotent retry did not return the original operation")
	}
	return nil
}

func (r *exerciseReport) verify(ctx context.Context, a *localAPI, steps []exerciseStep, want map[string]any) error {
	saved, err := a.expect(ctx, "GET", r.Path, "", "", http.StatusOK)
	if err != nil {
		return err
	}
	var snapshot struct {
		Accepted, Processed int
		Data                map[string]any
	}
	dec := json.NewDecoder(bytes.NewReader(saved.body))
	dec.UseNumber()
	if dec.Decode(&snapshot) != nil || snapshot.Accepted != len(steps) || snapshot.Processed != len(steps) || !reflect.DeepEqual(snapshot.Data, want) {
		return errors.New("scope counts or final state differ from expected.json")
	}
	history, err := a.expect(ctx, "GET", r.Path+"/history?limit=100", "", "", http.StatusOK)
	if err != nil {
		return err
	}
	var page struct {
		Items []struct {
			exerciseResult
			Scope  string
			Digest string `json:"command_sha256"`
		}
	}
	if json.Unmarshal(history.body, &page) != nil || len(page.Items) != len(steps) {
		return errors.New("incomplete operation history")
	}
	seen := map[string]bool{}
	for i, op := range page.Items {
		s := steps[i]
		if op.Scope != r.Scope || op.Sequence != uint64(i+1) || op.State != s.State || op.Outcome != s.Outcome ||
			!scaffold.ValidRecordID(op.ID) || !scaffold.ValidRequestID(op.Correlation) || seen["id:"+op.ID] || seen["request:"+op.Correlation] ||
			a.display(op.ID) != op.ID || a.display(op.Correlation) != op.Correlation {
			return fmt.Errorf("decision %d does not match the exercise", i+1)
		}
		if op.Digest != s.digest {
			return fmt.Errorf("stored command %d differs from exercise.json", i+1)
		}
		seen["id:"+op.ID], seen["request:"+op.Correlation] = true, true
		op.Action = s.action
		if r.ReadOnly {
			ref := receiptRef{path: "/operations/" + op.ID, requestID: op.Correlation, scope: r.Scope, sequence: op.Sequence}
			res, e := a.readReceipt(ctx, ref)
			if e != nil {
				return e
			}
			var record exerciseResult
			if json.Unmarshal(res.body, &record) != nil || record.State != s.State || record.Outcome != s.Outcome {
				return fmt.Errorf("receipt %d differs from history", i+1)
			}
			r.Steps = append(r.Steps, op.exerciseResult)
		} else {
			if r.Steps[i].ID != op.ID || r.Steps[i].Correlation != op.Correlation {
				return fmt.Errorf("history does not match receipt %d", i+1)
			}
			r.Steps[i] = op.exerciseResult
		}
		if op.State == "applied" {
			r.Applied++
		} else {
			r.Rejected++
		}
	}
	return nil
}
