package commands

import (
	"github.com/drblury/hatch/internal/scaffold"
	"github.com/drblury/hatch/internal/ui"
	"github.com/spf13/cobra"
)

func NewAPICmd() *cobra.Command {
	cmd := &cobra.Command{Use: "api", Short: "Manage HTTP routes and OpenAPI contracts"}
	cmd.AddCommand(apiImportCmd(), apiRoutesCmd(), apiExportCmd(), resourceCmd(), NewAPIAddEndpointCmd(), NewAPIGenerateSchemaCmd(), NewAPIRegenerateIndexesCmd())
	return cmd
}

func resourceCmd() *cobra.Command {
	var r scaffold.Resource
	var dry, interactive bool
	cmd := &cobra.Command{
		Use: "add-resource [name]", Short: "Generate a stored resource with five HTTP operations and optional change events",
		Args:    cobra.MaximumNArgs(1),
		Example: "  hatch api add-resource Ticket --path /tickets --properties title:string:required,closed:boolean --publish tickets.changed",
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) > 0 {
				r.Name = args[0]
			}
			if interactive || (len(args) == 0 && !cmd.Flags().Changed("interactive") && ui.Interactive()) {
				var err error
				r, err = ui.Resource(r, terminalOptions(cmd, dry))
				if err != nil {
					return err
				}
			}
			return editProject(cmd, []string{"api", "internal"}, dry, r.Add)
		},
	}
	f := cmd.Flags()
	f.BoolVarP(&interactive, "interactive", "i", false, "Open the collection wizard")
	f.StringVar(&r.Path, "path", "", "Collection route (default /<name>s)")
	f.StringVarP(&r.Properties, "properties", "p", "", "Comma-separated name:type[:required][:nonblank][:min=N][:max=N] fields, e.g. sku:string:required:nonblank,units:uint32:min=1")
	f.StringVar(&r.Publish, "publish", "", "Publish create, update and delete notifications to this topic")
	f.BoolVar(&dry, "dry-run", false, "Preview changes")
	return cmd
}

func NewAPIAddEndpointCmd() *cobra.Command {
	var e scaffold.Endpoint
	var dry bool
	cmd := &cobra.Command{
		Use: "add-endpoint <name>", Short: "Add an OpenAPI operation and mount its Go handler", Args: cobra.ExactArgs(1),
		Example: "  hatch api add-endpoint Ticket --method post --path /tickets --request Ticket --publish tickets.in\n  hatch api add-endpoint Ticket --path '/tickets/{id}'",
		RunE: func(cmd *cobra.Command, args []string) error {
			e.Name = args[0]
			return editProject(cmd, scaffold.APIFolders, dry, e.Add)
		},
	}
	f := cmd.Flags()
	f.StringVarP(&e.Method, "method", "m", "get", "HTTP method (get, post, put, delete, patch)")
	f.StringVarP(&e.Path, "path", "p", "", "Route with optional {id} parameters")
	f.StringVarP(&e.OperationID, "operation-id", "o", "", "Unique Go identifier for the operation")
	f.StringVarP(&e.Tag, "tag", "t", "", "OpenAPI tag")
	f.StringVarP(&e.Summary, "summary", "s", "", "Summary")
	f.StringVarP(&e.Description, "description", "d", "", "Description")
	f.BoolVar(&e.RequestBody, "request-body", false, "Require a JSON object")
	f.StringVar(&e.Request, "request", "", "Request schema name")
	f.StringVarP(&e.Response, "response", "r", "", "Response schema name")
	f.StringVar(&e.Publish, "publish", "", "Publish the JSON request to this topic")
	f.BoolVar(&dry, "dry-run", false, "Preview changes")
	return cmd
}

func NewAPIGenerateSchemaCmd() *cobra.Command {
	var s scaffold.Schema
	var dry bool
	cmd := &cobra.Command{
		Use: "generate-schema <name>", Short: "Define a reusable JSON object in OpenAPI", Args: cobra.ExactArgs(1),
		Example: "  hatch api generate-schema Ticket --type requests --properties id:string:required,amount:integer",
		RunE: func(cmd *cobra.Command, args []string) error {
			s.Name = args[0]
			return editProject(cmd, scaffold.APIFolders, dry, s.Add)
		},
	}
	f := cmd.Flags()
	f.StringVarP(&s.Type, "type", "t", "types", "Schema folder (types, requests, responses, errors)")
	f.StringVarP(&s.Properties, "properties", "p", "", "Comma-separated name:type[:required][:nonblank][:min=N][:max=N] fields, e.g. sku:string:required:nonblank,units:uint32:min=1")
	f.BoolVar(&dry, "dry-run", false, "Preview changes")
	return cmd
}

func NewAPIRegenerateIndexesCmd() *cobra.Command {
	var dry bool
	cmd := &cobra.Command{
		Use: "regenerate-indexes", Short: "Rebuild resource and schema indexes from local YAML", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return editProject(cmd, scaffold.APIFolders, dry, scaffold.Reindex)
		},
	}
	cmd.Flags().BoolVar(&dry, "dry-run", false, "Preview changes")
	return cmd
}
