package commands

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/spf13/cobra"
)

// requestCmd intentionally only calls the current service. Never forward a
// credential to a user-provided origin, HTTP proxy or redirect destination.
func requestCmd() *cobra.Command {
	var data, match string
	var headers bool
	cmd := &cobra.Command{
		Use: "request [method] </path>", Short: "Call the local API using its configured port and bearer token",
		Args: cobra.RangeArgs(1, 2), Example: "  hatch request /readyz\n  hatch request POST /orders --data '{\"sku\":\"clay\",\"quantity\":3,\"unit_price_cents\":1299}'",
		RunE: func(cmd *cobra.Command, args []string) error {
			method, path := "GET", args[len(args)-1]
			if len(args) == 2 {
				method = strings.ToUpper(args[0])
			}
			if !slices.Contains([]string{"GET", "HEAD", "PUT", "POST", "DELETE", "PATCH"}, method) {
				return errors.New("use GET, HEAD, PUT, POST, DELETE or PATCH")
			}
			u, err := url.ParseRequestURI(path)
			if err != nil || !strings.HasPrefix(path, "/") || strings.HasPrefix(path, "//") || strings.HasPrefix(u.Path, "//") || strings.Contains(u.Path, `\`) || u.IsAbs() || u.Host != "" {
				return errors.New("use a local path beginning with one slash, such as /orders")
			}
			dir, p, err := currentProject()
			if err != nil {
				return err
			}
			if !p.WithAPIWeaver {
				return errors.New("this service has no HTTP API")
			}
			cfg, err := effectiveConfig(filepath.Join(dir, ".env"), false)
			if err != nil {
				return err
			}
			if cfg.ServerPort == 0 {
				return errors.New("set a fixed API port with hatch setup --port api=8080")
			}
			cfg = publishedConfig(cmd.Context(), dir, cfg)
			u.Scheme, u.Host = "http", localAddress(cfg.Protoflow.HTTPBindHost, cfg.ServerPort)
			var body io.Reader
			if cmd.Flags().Changed("data") {
				body = strings.NewReader(data)
				if data == "-" {
					body = cmd.InOrStdin()
				}
			}
			req, err := http.NewRequestWithContext(cmd.Context(), method, u.String(), body)
			if err != nil {
				return err
			}
			if body != nil {
				req.Header.Set("Content-Type", "application/json")
			}
			if match != "" {
				req.Header.Set("If-Match", match)
			}
			if p.Bearer() {
				req.Header.Set("Authorization", "Bearer "+cfg.APIToken)
			}
			client := http.Client{Timeout: cfg.ServerTimeout + time.Second, Transport: &http.Transport{DisableKeepAlives: true}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
			res, err := client.Do(req)
			if err != nil {
				return fmt.Errorf("local API on port %d did not respond, check hatch dev or hatch up: %w", cfg.ServerPort, err)
			}
			defer func() { _ = res.Body.Close() }()
			if headers {
				cmd.Println(res.Status)
				for _, k := range []string{"Location", "ETag", "Content-Type"} {
					if v := res.Header.Get(k); v != "" {
						cmd.Printf("%s: %s\n", k, v)
					}
				}
				cmd.Println()
			}
			raw, err := io.ReadAll(io.LimitReader(res.Body, (8<<20)+1))
			if err != nil {
				return err
			}
			if len(raw) > 8<<20 {
				return errors.New("response larger than 8 MiB, use an HTTP client for downloads")
			}
			var pretty bytes.Buffer
			if json.Indent(&pretty, raw, "", "  ") == nil {
				raw = pretty.Bytes()
			}
			if len(raw) > 0 {
				cmd.Println(strings.TrimRight(string(raw), "\r\n"))
			}
			if res.StatusCode >= 300 {
				return fmt.Errorf("local API returned %s", res.Status)
			}
			return nil
		},
	}
	cmd.Flags().StringVarP(&data, "data", "d", "", "JSON body, or - to read from stdin")
	cmd.Flags().StringVar(&match, "if-match", "", "ETag for a conditional update")
	cmd.Flags().BoolVarP(&headers, "include", "i", false, "Show response status, Location, ETag and content type")
	return cmd
}
