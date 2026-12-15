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

	"github.com/spf13/cobra"
)

func requestCmd() *cobra.Command {
	var data, match string
	var headers, wait bool
	var timeout time.Duration
	cmd := &cobra.Command{
		Use: "request [method] </path>", Short: "Call the local API using its configured port and bearer token",
		Args: cobra.RangeArgs(1, 2), Example: "  hatch request /readyz\n  hatch request POST /orders --wait -i -d '{\"sku\":\"clay\",\"quantity\":3,\"unit_price_cents\":1299}'",
		RunE: func(cmd *cobra.Command, args []string) error {
			method, path := "GET", args[len(args)-1]
			if len(args) == 2 {
				method = strings.ToUpper(args[0])
			}
			if !slices.Contains([]string{"GET", "HEAD", "PUT", "POST", "DELETE", "PATCH"}, method) {
				return errors.New("use GET, HEAD, PUT, POST, DELETE or PATCH")
			}
			if _, err := localPath(path); err != nil {
				return err
			}
			dir, p, err := currentProject()
			if err != nil {
				return err
			}
			if wait && (method != "POST" || !p.Submissions() || path != submissionPath(p)) {
				return errors.New("--wait requires POST to this project's /orders or /examples route")
			}
			if timeout <= 0 {
				return errors.New("--timeout must be positive")
			}
			api, err := projectAPI(cmd.Context(), dir, p)
			if err != nil {
				return err
			}
			var body io.Reader
			if cmd.Flags().Changed("data") {
				body = strings.NewReader(data)
				if data == "-" {
					body = cmd.InOrStdin()
				}
			}
			reply, err := api.call(cmd.Context(), method, path, body, match)
			if err != nil {
				return err
			}
			if wait && reply.code >= 200 && reply.code < 300 {
				if headers {
					api.showHeaders(cmd, reply)
				}
				target, err := reply.recordPath(path)
				if err != nil {
					return err
				}
				ctx, cancel := context.WithTimeout(cmd.Context(), timeout)
				defer cancel()
				reply, err = api.receipt(ctx, target)
				if err != nil {
					return fmt.Errorf("submission accepted, retry hatch request %s: %w", target, err)
				}
			}
			if headers {
				api.showHeaders(cmd, reply)
			}
			return api.printReply(cmd, reply)
		},
	}
	cmd.Flags().StringVarP(&data, "data", "d", "", "JSON body, or - to read from stdin")
	cmd.Flags().StringVar(&match, "if-match", "", "ETag for a conditional update")
	cmd.Flags().BoolVarP(&headers, "include", "i", false, "Show status, request ID, location, ETag, event and content type")
	cmd.Flags().BoolVar(&wait, "wait", false, "Wait for an order or example receipt without repeating the submission")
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

func (a *localAPI) showHeaders(cmd *cobra.Command, r localResponse) {
	cmd.Println(a.display(r.status))
	for _, key := range []string{"X-Request-ID", "Location", "ETag", "Hatch-Event", "Content-Type"} {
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
