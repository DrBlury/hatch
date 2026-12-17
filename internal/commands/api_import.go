package commands

import (
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"

	"github.com/drblury/hatch/internal/scaffold"
	"github.com/spf13/cobra"
)

type importOptions struct {
	file                        string
	operations, replies, topics []string
}

func (o *importOptions) flags(cmd *cobra.Command) {
	f := cmd.Flags()
	f.StringArrayVar(&o.operations, "operation", nil, "Select an operation ID or 'METHOD /path' (repeat to select several)")
	f.StringArrayVar(&o.replies, "reply", nil, "Preview a declared success status, e.g. recordInventory=201 (repeatable)")
	f.StringArrayVar(&o.topics, "accept", nil, "Publish a real JSON envelope on a declared 202, e.g. acceptScan=inventory.scans (repeatable)")
}

func (o importOptions) read(cmd *cobra.Command) ([]scaffold.APIImportRoute, error) {
	input := cmd.InOrStdin()
	if o.file != "-" {
		st, err := os.Stat(o.file)
		if err != nil || !st.Mode().IsRegular() {
			return nil, errors.New("choose a local OpenAPI file or - for stdin")
		}
		f, err := os.Open(o.file)
		if err != nil {
			return nil, errors.New("could not open the OpenAPI file")
		}
		defer func() { _ = f.Close() }()
		input = f
	}
	raw, err := io.ReadAll(io.LimitReader(input, scaffold.MaxOpenAPIImport+1))
	if err != nil {
		return nil, errors.New("could not read the OpenAPI document")
	}
	return scaffold.ReadAPIRoutes(raw)
}

// Select only by IDs or exact method/path pairs from the reviewed inventory.
// Missing selectors, disabled rows and duplicate IDs must never silently
// broaden or narrow the set of imported operations.
func (o importOptions) selectRoutes(routes []scaffold.APIImportRoute) ([]scaffold.Endpoint, error) {
	byKey := map[string]bool{}
	for _, name := range o.operations {
		var matches []string
		for _, r := range routes {
			if name == r.Key() || r.Endpoint != nil && r.Endpoint.OperationID == name {
				matches = append(matches, r.Key())
			}
		}
		if len(matches) != 1 || byKey[matches[0]] {
			return nil, errors.New("each --operation must match one distinct ID or 'METHOD /path' from hatch api import")
		}
		byKey[matches[0]] = true
	}
	var endpoints []scaffold.Endpoint
	ids := map[string]int{}
	names := map[string]bool{}
	for _, r := range routes {
		if len(byKey) > 0 && !byKey[r.Key()] {
			continue
		}
		if r.Endpoint == nil {
			return nil, fmt.Errorf("%s: %s. Choose supported routes explicitly with --operation", r.Key(), r.Reason)
		}
		name := strings.ToLower(r.Endpoint.Name)
		if names[name] {
			return nil, errors.New("choose operation IDs with distinct Go handler names, ignoring case")
		}
		names[name] = true
		ids[r.Endpoint.OperationID] = len(endpoints)
		e := *r.Endpoint
		contract := *e.Contract
		e.Contract = &contract
		endpoints = append(endpoints, e)
	}
	if len(endpoints) == 0 || len(endpoints) > 32 {
		return nil, errors.New("choose 1 to 32 supported operations with --operation")
	}
	configured := map[string]bool{}
	configure := func(option string, queue bool) error {
		id, value, found := strings.Cut(option, "=")
		i, selected := ids[id]
		if !selected || !found || value == "" || configured[id] {
			return errors.New("use exactly one --reply ID=STATUS or --accept ID=TOPIC per configured operation and select that ID")
		}
		configured[id] = true
		e := &endpoints[i]
		c := e.Contract
		if queue {
			c.Status = 202
			if !c.CanAccept(e.Method) {
				return fmt.Errorf("%s: --accept needs a required JSON object on POST, PUT or PATCH and a 202 with no headers and either an empty or matching body", id)
			}
			if !scaffold.ValidRouteTopic(value) {
				return errors.New("choose one --accept topic with up to 128 letters, digits, dots, underscores or hyphens")
			}
			e.Publish = value
		} else {
			status, err := strconv.Atoi(value)
			if err != nil || status < 200 || status > 299 || !slices.ContainsFunc(c.Responses, func(r scaffold.RouteResponse) bool { return r.Status == value }) {
				return fmt.Errorf("%s: choose one of its declared 2xx responses for --reply", id)
			}
			c.Status = status
		}
		return nil
	}
	for _, raw := range o.replies {
		if err := configure(raw, false); err != nil {
			return nil, err
		}
	}
	for _, raw := range o.topics {
		if err := configure(raw, true); err != nil {
			return nil, err
		}
	}
	return endpoints, nil
}

func (o importOptions) project(cmd *cobra.Command, subscription string) (scaffold.Project, error) {
	p, err := scaffold.Preset("minimal")
	if err != nil {
		return p, err
	}
	routes, err := o.read(cmd)
	if err != nil {
		return p, err
	}
	p.Endpoints, err = o.selectRoutes(routes)
	if err != nil {
		return p, err
	}
	p.WithAPIWeaver, p.WithInfraEndpoints, p.Runtime.Auth = true, true, "bearer"
	p.WebUIEnabled, p.Runtime.Operations = true, "read"
	// Group accepted operations by logical topic before assigning the first
	// physical subscription. Multiple operations can share a destination.
	p.AddRouteHandlers(p.Endpoints)
	for i := range p.Handlers {
		p.Handlers[i].Subscription = subscription
	}
	explainImport(cmd, routes, p.Endpoints)
	return p, nil
}

func explainImport(cmd *cobra.Command, routes []scaffold.APIImportRoute, endpoints []scaffold.Endpoint) {
	cmd.Println("Hatch uses bearer access. Review tenant permissions and authorization before serving real data.")
	shown := map[string]bool{}
	for _, r := range routes {
		if !slices.ContainsFunc(endpoints, func(e scaffold.Endpoint) bool { return e.Method == r.Method && e.Path == r.Path }) {
			continue
		}
		for _, note := range r.Notes {
			if !shown[note] {
				cmd.Printf("  %s\n", note)
				shown[note] = true
			}
		}
	}
	for _, e := range endpoints {
		if e.Publish != "" {
			cmd.Printf("  %s   ·   real HTTP 202 publication to %s\n", e.OperationID, e.Publish)
		} else {
			cmd.Printf("  %s   ·   synthetic HTTP %d on local loopback. Other clients and distributed targets receive 501 until you implement it.\n", e.OperationID, e.Contract.Status)
		}
	}
}

func inventory(cmd *cobra.Command, routes []scaffold.APIImportRoute) {
	cmd.Println("Review operations before importing. No servers, credentials, samples, defaults or remote actions are copied.")
	for _, r := range routes {
		e := r.Endpoint
		if e == nil {
			cmd.Printf("  %s   ·   unavailable   ·   %s\n", r.Key(), r.Reason)
			continue
		}
		c := *e.Contract
		var input, status []string
		for _, param := range c.Parameters {
			suffix := ""
			if param.Required {
				suffix = "*"
			}
			input = append(input, param.In+" "+param.Name+suffix)
		}
		if c.RequiresKey {
			input = append(input, "header Idempotency-Key*")
		}
		if c.Body != nil {
			body := "JSON"
			if c.Body.Required {
				body += "*"
			}
			input = append(input, body)
		}
		for _, reply := range c.Responses {
			value := reply.Status
			if reply.Schema != nil {
				value += " " + reply.Schema.Type
			}
			status = append(status, value)
		}
		cmd.Printf("  %s   ·   %s   ·   preview %d\n", r.Key(), e.OperationID, c.Status)
		if len(input) > 0 {
			cmd.Printf("    Inputs    %s\n", strings.Join(input, ", "))
		}
		cmd.Printf("    Replies   %s\n", strings.Join(status, ", "))
		c.Status = 202
		if c.CanAccept(e.Method) {
			cmd.Printf("    Optional queue   --accept %s=your.topic\n", e.OperationID)
		}
		for _, note := range r.Notes {
			cmd.Printf("    %s\n", note)
		}
	}
	cmd.Println("  * required. Local previews return synthetic data. Shared and Kubernetes previews return 501.")
	cmd.Println("  Start with hatch init my-service --openapi FILE or review changes here with hatch api import FILE --dry-run.")
}

func apiImportCmd() *cobra.Command {
	var o importOptions
	var apply, dry, jsonOutput bool
	cmd := &cobra.Command{
		Use: "import FILE", Short: "Review an OpenAPI file or add selected operations to this service",
		Args: cobra.ExactArgs(1),
		Example: `  hatch api import inventory.yaml
  hatch api import inventory.yaml --operation findInventory --dry-run
  hatch api import inventory.yaml --operation findInventory --apply`,
		RunE: func(cmd *cobra.Command, args []string) error {
			o.file = args[0]
			routes, err := o.read(cmd)
			if err != nil {
				return err
			}
			if !apply && !dry && len(o.operations)+len(o.replies)+len(o.topics) == 0 {
				if jsonOutput {
					return printJSON(cmd, routes)
				}
				inventory(cmd, routes)
				return nil
			}
			endpoints, err := o.selectRoutes(routes)
			if err != nil {
				return err
			}
			if jsonOutput {
				return printJSON(cmd, endpoints)
			}
			explainImport(cmd, routes, endpoints)
			if !apply && !dry {
				return nil
			}
			if len(o.topics) > 0 {
				cmd.Println("  On an in-process channel Hatch adds a JSON handler if needed. Other transports use your configured consumers.")
			}
			return editProject(cmd, []string{"api", "handlers", "internal"}, dry, scaffold.AddAPIRoutes(endpoints))
		},
	}
	o.flags(cmd)
	cmd.Flags().BoolVar(&apply, "apply", false, "Add the selected operations to this bearer-protected Hatch API")
	cmd.Flags().BoolVar(&dry, "dry-run", false, "Validate and preview the edits to this service")
	cmd.Flags().BoolVar(&jsonOutput, "json", false, "Print the reviewed inventory or normalized selection as JSON")
	cmd.MarkFlagsMutuallyExclusive("apply", "dry-run", "json")
	return cmd
}
