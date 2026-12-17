package commands

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"text/tabwriter"

	"github.com/drblury/hatch/internal/scaffold"
	"github.com/getkin/kin-openapi/openapi3"
	"github.com/spf13/cobra"
)

func indexedAPI(ctx context.Context, dir string) (*openapi3.T, error) {
	files, err := scaffold.Edit(dir, scaffold.APIFolders, true, scaffold.Reindex)
	if err != nil {
		return nil, err
	}
	if len(files) > 0 {
		return nil, errors.New("stale API indexes, run hatch api regenerate-indexes")
	}
	return scaffold.ReadOpenAPI(ctx, dir)
}

// A YAML source previews a fresh service. A bundle preserves the producer's
// checked OpenAPI document, including edits made after generation.
func apiDocument(ctx context.Context, from planSource) (*openapi3.T, error) {
	if from.archive() {
		d, err := from.open(ctx)
		if err != nil {
			return nil, err
		}
		return d.API(ctx)
	}
	if from.path == "" {
		dir, p, err := currentProject()
		if err != nil {
			return nil, err
		}
		if !p.WithAPIWeaver {
			return nil, errors.New("this service has no HTTP API")
		}
		return indexedAPI(ctx, dir)
	}
	p, err := from.recipe()
	if err != nil {
		return nil, err
	}
	plan, err := p.Render()
	if err != nil {
		return nil, err
	}
	if !p.WithAPIWeaver {
		return nil, errors.New("this recipe has no HTTP API")
	}
	return plan.OpenAPI(ctx)
}

func apiExportCmd() *cobra.Command {
	var from planSource
	cmd := &cobra.Command{
		Use: "export", Short: "Validate and bundle local OpenAPI files as JSON", Args: cobra.NoArgs,
		Example: "  hatch api export > openapi.json\n  hatch api export --from examples/storefront.yaml",
		RunE: func(cmd *cobra.Command, args []string) error {
			doc, err := apiDocument(cmd.Context(), from)
			if err != nil {
				return err
			}
			return printJSON(cmd, doc)
		},
	}
	from.flags(cmd, "Preview a recipe or read the checked API from a .zip bundle")
	return cmd
}

func terminalField(s string) string {
	return strings.Map(func(r rune) rune {
		if r < 32 || r >= 127 && r < 160 {
			return ' '
		}
		return r
	}, s)
}

func apiRoutesCmd() *cobra.Command {
	var from planSource
	var machine bool
	cmd := &cobra.Command{
		Use: "routes [filter]", Short: "Find HTTP operations, authentication and outgoing events", Args: cobra.MaximumNArgs(1),
		Example: "  hatch api routes\n  hatch api routes orders.created\n  hatch api routes POST --json",
		RunE: func(cmd *cobra.Command, args []string) error {
			doc, err := apiDocument(cmd.Context(), from)
			if err != nil {
				return err
			}
			var query string
			if len(args) > 0 {
				query = strings.ToLower(args[0])
			}
			routes := []scaffold.HTTPRoute{}
			for _, r := range scaffold.HTTPRoutes(doc) {
				fields := strings.Join([]string{r.Method, r.Path, r.OperationID, r.Auth, r.Publishes, r.Summary}, " ")
				if strings.Contains(strings.ToLower(fields), query) {
					routes = append(routes, r)
				}
			}
			if machine {
				return printJSON(cmd, routes)
			}
			if len(routes) == 0 {
				cmd.Println("No matching HTTP operations.")
				return nil
			}
			table := tabwriter.NewWriter(cmd.OutOrStdout(), 0, 4, 3, ' ', 0)
			if _, err = fmt.Fprintln(table, "METHOD\tPATH\tAUTH\tOPERATION\tPUBLISHES"); err != nil {
				return err
			}
			for _, route := range routes {
				topic := route.Publishes
				if topic == "" {
					topic = "—"
				}
				if _, err = fmt.Fprintf(table, "%s\t%s\t%s\t%s\t%s\n", terminalField(route.Method), terminalField(route.Path), terminalField(route.Auth), terminalField(route.OperationID), terminalField(topic)); err != nil {
					return err
				}
			}
			return table.Flush()
		},
	}
	from.flags(cmd, "Preview a recipe or read the checked API from a .zip bundle")
	cmd.Flags().BoolVar(&machine, "json", false, "Print a JSON array")
	return cmd
}

type contractSet struct {
	Project           string `json:"project"`
	HTTP              bool   `json:"http"`
	Routes            int    `json:"routes"`
	Topics            int    `json:"topics"`
	Operations        int    `json:"event_operations"`
	Links             int    `json:"links"`
	Live              bool   `json:"live"`
	openAPI, asyncAPI []byte
}

func contractCount(n int, noun string) string {
	if n != 1 {
		noun += "s"
	}
	return fmt.Sprintf("%d %s", n, noun)
}

func contractsCmd() *cobra.Command {
	var live, machine bool
	var from planSource
	cmd := &cobra.Command{
		Use: "contracts", Short: "Check HTTP routes, event topics and handler registrations together", Args: cobra.NoArgs,
		Example: "  hatch contracts\n  hatch contracts --live --json\n  hatch contracts --from examples/fulfillment.yaml",
		RunE: func(cmd *cobra.Command, args []string) error {
			var dir string
			var p scaffold.Project
			var set contractSet
			var err error
			if from.path == "" {
				dir, p, err = currentProject()
				if err == nil {
					set, err = checkContracts(cmd.Context(), dir, p)
				}
			} else {
				set, err = from.contracts(cmd.Context())
			}
			if err != nil {
				return err
			}
			if live {
				if !p.WithInfraEndpoints || !p.WithAPIWeaver {
					return errors.New("live contracts require an HTTP service with --with-probes, omit --live for an offline check")
				}
				client, err := projectAPI(cmd.Context(), dir, p)
				if err != nil {
					return err
				}
				if err = set.checkLive(cmd.Context(), client); err != nil {
					return err
				}
			}
			if machine {
				return printJSON(cmd, set)
			}
			cmd.Printf("%s   /   CONTRACTS\n", set.Project)
			cmd.Printf("  ✓  AsyncAPI   %s   ·   %s\n", contractCount(set.Topics, "topic"), contractCount(set.Operations, "operation"))
			if set.HTTP {
				cmd.Printf("  ✓  OpenAPI    %s   ·   %s\n", contractCount(set.Routes, "route"), contractCount(set.Links, "linked publisher"))
			}
			if live {
				cmd.Println("  ✓  Both documents match the running service")
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&live, "live", false, "Compare both contracts with the running service without writing data")
	cmd.Flags().BoolVar(&machine, "json", false, "Print a JSON summary")
	from.flags(cmd, "Check a recipe or compare a .zip bundle with a fresh render")
	cmd.MarkFlagsMutuallyExclusive("live", "from")
	return cmd
}

func checkContracts(ctx context.Context, dir string, p scaffold.Project) (contractSet, error) {
	var set contractSet
	plan, err := p.Render()
	if err != nil {
		return set, err
	}
	if dir != "" {
		if err = scaffold.CheckWiring(dir, plan); err != nil {
			return set, err
		}
		if err = scaffold.CheckEvents(dir, plan); err != nil {
			return set, err
		}
	}
	return describeContracts(ctx, dir, p, plan)
}

func describeContracts(ctx context.Context, dir string, p scaffold.Project, plan scaffold.Files) (contractSet, error) {
	set := contractSet{Project: p.ProjectName, HTTP: p.WithAPIWeaver, asyncAPI: plan[scaffold.AsyncAPIFile]}
	var events scaffold.EventReport
	if err := json.Unmarshal(set.asyncAPI, &events); err != nil {
		return set, err
	}
	set.Topics, set.Operations = len(events.Channels), len(events.Operations)
	if !set.HTTP {
		return set, nil
	}
	planned, err := plan.OpenAPI(ctx)
	if err != nil {
		return set, err
	}
	spec := planned
	if dir != "" {
		spec, err = indexedAPI(ctx, dir)
		if err != nil {
			return set, err
		}
		if err = scaffold.CheckHTTPRoutes(scaffold.HTTPRoutes(planned), scaffold.HTTPRoutes(spec)); err != nil {
			return set, fmt.Errorf("%w. For an older service, review hatch diff and the upgrade guide at https://github.com/DrBlury/hatch/blob/main/docs/UPGRADING.md", err)
		}
		if err = scaffold.CheckPayloads(planned, spec); err != nil {
			return set, err
		}
	}
	routes := scaffold.HTTPRoutes(spec)
	if err = scaffold.CheckLinks(routes, set.asyncAPI); err != nil {
		return set, err
	}
	set.Routes = len(routes)
	for _, route := range routes {
		if route.Publishes != "" {
			set.Links++
		}
	}
	set.openAPI, err = spec.MarshalJSON()
	return set, err
}

func (set *contractSet) checkLive(ctx context.Context, client *localAPI) error {
	public := *client
	public.token = ""
	for _, doc := range []struct {
		name, path string
		local      []byte
	}{
		{"OpenAPI", "/info/openapi.json", set.openAPI},
		{"AsyncAPI", "/info/asyncapi.json", set.asyncAPI},
	} {
		got, err := public.expect(ctx, "GET", doc.path, "", "", 200)
		if err != nil {
			return err
		}
		if !sameDocument(doc.local, got.body) {
			return fmt.Errorf("live %s differs from the local contract, check the project and rebuild the running service", doc.name)
		}
	}
	set.Live = true
	return nil
}

// Ignore layout and property order without rounding large integer examples.
func sameDocument(left, right []byte) bool {
	if bytes.Equal(bytes.TrimSpace(left), bytes.TrimSpace(right)) {
		return json.Valid(left)
	}
	if !json.Valid(left) || !json.Valid(right) {
		return false
	}
	decode := func(data []byte) any {
		d := json.NewDecoder(bytes.NewReader(data))
		d.UseNumber()
		var v any
		_ = d.Decode(&v)
		return v
	}
	return reflect.DeepEqual(decode(left), decode(right))
}
