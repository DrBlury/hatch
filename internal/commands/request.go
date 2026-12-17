package commands

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/drblury/hatch/internal/scaffold"
	"github.com/spf13/cobra"
)

func checkLocalOperation(ctx context.Context, dir string, req scaffold.RequestExample) error {
	if req.Operation == "" {
		return nil
	}
	doc, err := scaffold.ReadOpenAPI(ctx, dir)
	if err != nil {
		return err
	}
	return scaffold.CheckOperationTargets(scaffold.HTTPRoutes(doc), req)
}

func requestCmd() *cobra.Command {
	var data, match, key, operation string
	var headers, wait, sample bool
	var params, omit []string
	var timeout time.Duration
	cmd := &cobra.Command{
		Use: "request [method] [/path]", Short: "Call the local API using its configured port and bearer token",
		Args: cobra.MaximumNArgs(2),
		Example: `  hatch request /readyz
  hatch request --operation findInventory --param path.tenant=berlin --param header.X-Site=BER --omit query.limit -i
  hatch request POST /orders --sample -i
  hatch request POST /orders --wait -i -d '{"sku":"clay","quantity":3,"unit_price_cents":1299}'
  hatch request POST /warehouses/east/commands --key demo-1 --wait -i -d '{"action":"receive","receipt_id":"IN-51","items":[{"sku":"HUB-4","quantity":20}]}'`,
		RunE: func(cmd *cobra.Command, args []string) error {
			if (len(args) == 0) == (operation == "") {
				return errors.New("choose a local path or --operation ID")
			}
			if operation == "" && len(params)+len(omit) > 0 {
				return errors.New("--param and --omit require --operation ID")
			}
			if cmd.Flags().Changed("data") && slices.Contains(omit, "body") {
				return errors.New("choose --data or --omit body")
			}
			dir, p, err := currentProject()
			if err != nil {
				return err
			}
			method, path := "GET", ""
			var extra map[string]string
			var body io.Reader
			if operation != "" {
				req, err := p.OperationWithParams(operation, params, omit)
				if err != nil {
					return err
				}
				if err = checkLocalOperation(cmd.Context(), dir, req); err != nil {
					return err
				}
				method, path, extra = req.Method, req.Path, req.Headers
				if req.Body != "" {
					body = strings.NewReader(req.Body)
				}
			} else {
				path = args[len(args)-1]
				if len(args) == 2 {
					method = strings.ToUpper(args[0])
				}
			}
			if !slices.Contains([]string{"GET", "HEAD", "PUT", "POST", "DELETE", "PATCH"}, method) {
				return errors.New("use GET, HEAD, PUT, POST, DELETE or PATCH")
			}
			if _, err := localPath(path); err != nil {
				return err
			}
			command := method == http.MethodPost && commandScope(p.ScenarioPath(), path) != ""
			transactional := p.Distributed() && transactionalWrite(p.WithKVAPI, p.ScenarioPath(), method, path)
			if p.Distributed() && cmd.Flags().Changed("key") && (!transactional || key == "") {
				return errors.New("--key requires a nonempty key and a transactional write. Key-value requests and command validation do not store results")
			}
			if cmd.Flags().Changed("key") && (!command && !transactional || key == "") {
				return errors.New("--key requires a nonempty key and POST to this project's /{collection}/{scope}/commands route")
			}
			if transactional && !command && !sample && key == "" {
				return errors.New("use --key with a new submission ID such as write-1. Reuse the same key and request on a retry")
			}
			if wait && !command && (method != http.MethodPost || !p.Submissions() || path != p.SubmissionPath()) {
				return errors.New("--wait requires POST to this project's order, example or scoped command route")
			}
			if timeout <= 0 {
				return errors.New("--timeout must be positive")
			}
			if sample {
				if cmd.Flags().Changed("data") {
					return errors.New("choose --sample or --data")
				}
				first := p.FirstRequest()
				if first.Body == "" || first.Method != method || first.Path != path {
					return errors.New("--sample only sends the generated example to its original method and path. Check your service README or supply --data")
				}
				if err = checkLocalOperation(cmd.Context(), dir, first); err != nil {
					return err
				}
				body = strings.NewReader(first.Body)
				extra = first.Headers
			}
			api, err := projectAPI(cmd.Context(), dir, p)
			if err != nil {
				return err
			}
			if cmd.Flags().Changed("data") {
				body = strings.NewReader(data)
				if data == "-" {
					body = cmd.InOrStdin()
				}
			}
			reply, err := api.callWithHeaders(cmd.Context(), method, path, body, match, key, extra)
			if err != nil {
				return err
			}
			var ref receiptRef
			if (wait || command) && reply.code >= 200 && reply.code < 300 {
				if command {
					ref, err = api.operation(reply)
				} else {
					ref, err = api.submission(reply, path, true)
				}
				if err != nil {
					return err
				}
			}
			if wait && ref.path != "" {
				if headers {
					api.showHeaders(cmd, reply)
				}
				ctx, cancel := context.WithTimeout(cmd.Context(), timeout)
				defer cancel()
				reply, err = api.readReceipt(ctx, ref)
				if err != nil {
					return fmt.Errorf("submission accepted: %w", err)
				}
			}
			if headers {
				var names []string
				if operation != "" {
					names = p.ContractResponseHeaders()
				}
				api.showHeaders(cmd, reply, names...)
			}
			return api.printReply(cmd, reply)
		},
	}
	cmd.Flags().StringArrayVarP(&params, "param", "p", nil, "Supply a public imported parameter (path.NAME, query.NAME or header.NAME)=VALUE. Repeat query lists")
	cmd.Flags().StringArrayVar(&omit, "omit", nil, "Omit an optional query.NAME, header.NAME or body from an imported example")
	cmd.Flags().StringVar(&operation, "operation", "", "Send the synthetic request for this imported operation ID, including any write")
	cmd.Flags().StringVarP(&data, "data", "d", "", "JSON body, or - to read from stdin")
	cmd.Flags().BoolVar(&sample, "sample", false, "Send the synthetic body for the first request shown in the project README")
	cmd.MarkFlagsMutuallyExclusive("operation", "sample")
	cmd.Flags().StringVar(&match, "if-match", "", "ETag for a conditional update")
	cmd.Flags().StringVar(&key, "key", "", "Idempotency-Key for a command or distributed write. Reuse only for the same request")
	cmd.Flags().BoolVarP(&headers, "include", "i", false, "Show status, request and submission IDs, replay, location, ETag, event and content type")
	cmd.Flags().BoolVar(&wait, "wait", false, "Wait for an order, example or operation receipt without repeating the submission")
	cmd.Flags().DurationVar(&timeout, "timeout", 30*time.Second, "Maximum time to poll for the receipt with --wait")
	return cmd
}

func (a *localAPI) display(text string) string {
	if a.token != "" {
		text = strings.ReplaceAll(text, a.token, "[redacted]")
	}
	return strings.Map(func(r rune) rune {
		if r != '\n' && r != '\t' && (r < 32 || r >= 127 && r <= 159) {
			return -1
		}
		return r
	}, text)
}

func (a *localAPI) showHeaders(cmd *cobra.Command, r localResponse, extra ...string) {
	cmd.Println(a.display(r.status))
	names := []string{"X-Request-ID", "Hatch-Submission-ID", "Idempotency-Replayed", "Location", "ETag", "Hatch-Event", "Hatch-Contract", "Content-Type"}
	for _, key := range append(names, extra...) {
		if value := r.header.Get(key); value != "" {
			cmd.Printf("%s: %s\n", key, a.display(value))
		}
	}
	cmd.Println()
}

func (a *localAPI) printReply(cmd *cobra.Command, r localResponse) error {
	var pretty bytes.Buffer
	raw := r.body
	if json.Indent(&pretty, raw, "", "  ") == nil {
		raw = pretty.Bytes()
	}
	if len(raw) > 0 {
		cmd.Println(a.display(strings.TrimRight(string(raw), "\r\n")))
	}
	if r.code >= http.StatusMultipleChoices {
		return fmt.Errorf("local API returned %s", a.display(r.status))
	}
	return nil
}
