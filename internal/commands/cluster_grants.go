package commands

import (
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/drblury/hatch/internal/scaffold"
	"github.com/lib/pq"
	"github.com/spf13/cobra"
)

var roleName = regexp.MustCompile(`^[a-z_][a-z0-9_]{0,62}$`)

func applicationRole(name string) bool {
	return roleName.MatchString(name) && !strings.HasPrefix(name, "pg_") && name != "public" && name != "postgres"
}

// Use the same lists as preflight. Only validated role identifiers ever
// come from the command line. No server, environment or Helm data is read.
func grantPlan(p scaffold.Project, role, scaler string, oidc bool) (string, error) {
	if !p.Distributed() {
		return "", errors.New("configure shared or Kubernetes PostgreSQL before planning grants")
	}
	if !applicationRole(role) || scaler != "" && (!applicationRole(scaler) || scaler == role) {
		return "", errors.New("use distinct lowercase --role and optional --scaler-role login names with letters, digits and underscores. Choose dedicated application roles")
	}
	if scaler != "" && (!p.Kubernetes() || len(p.ConsumerTopics()) == 0) {
		return "", errors.New("a scaler role requires a Kubernetes service with a worker")
	}
	if oidc {
		if _, err := operatorInputs(p, "service-oidc"); err != nil {
			return "", err
		}
	}
	app := pq.QuoteIdentifier(role)
	var b strings.Builder
	b.WriteString("-- Review in the intended database after migration. Roles must already exist and have CONNECT.\n")
	b.WriteString("-- This adds grants. Check inherited rights, existing privileges and your own tables separately.\nBEGIN;\n")
	fmt.Fprintf(&b, "GRANT USAGE ON SCHEMA public, protoflow TO %s;\n", app)
	grant := func(rights, table string) { fmt.Fprintf(&b, "GRANT %s ON TABLE %s TO %s;\n", rights, table, app) }
	for _, r := range servicePrivileges(p, oidc) {
		grant(strings.Join(strings.Fields(r.rights), ", "), r.name)
	}
	if oidc {
		b.WriteString("-- PostgreSQL requires UPDATE on a column for the expired session row lock.\n")
		grant("UPDATE (expires_at)", "protoflow.operations_sessions")
	}
	for _, seq := range serviceSequences(p) {
		fmt.Fprintf(&b, "GRANT USAGE ON SEQUENCE %s TO %s;\n", seq, app)
	}
	// A count can still include history for a feature disabled in this
	// deployment. Limit that access to the columns needed by the preview.
	if !p.WithWorkflows || p.Operations() == "off" || len(p.RecipientNames()) == 0 {
		b.WriteString("-- Retention counts for optional components, including old records.\n")
		if !p.WithWorkflows {
			grant("SELECT (state)", "protoflow.workflows")
		}
		if p.Operations() == "off" {
			grant("SELECT (id)", "protoflow.operations_audit")
		}
		if len(p.RecipientNames()) == 0 {
			grant("SELECT (state)", "public.hatch_deliveries")
			grant("SELECT (sequence)", "public.hatch_delivery_events")
		}
	}
	if scaler != "" {
		name := pq.QuoteIdentifier(scaler)
		b.WriteString("-- KEDA reads only the backlog columns.\n")
		fmt.Fprintf(&b, "GRANT USAGE ON SCHEMA protoflow TO %s;\nGRANT SELECT (topic, status, available_at) ON TABLE protoflow.messages TO %s;\n", name, name)
	}
	b.WriteString("COMMIT;\n")
	return b.String(), nil
}

func serviceSequences(p scaffold.Project) []string {
	names := []string{"protoflow.messages_id_seq", "protoflow.dead_letter_queue_id_seq"}
	if len(p.RecipientNames()) != 0 {
		names = append(names, "public.hatch_delivery_events_sequence_seq")
	}
	if p.Operations() != "off" {
		names = append(names, "protoflow.operations_audit_id_seq", "protoflow.activity_id_seq")
	}
	return names
}

func grantsCmd() *cobra.Command {
	var app, scaler string
	var oidc bool
	cmd := &cobra.Command{
		Use: "grants", Short: "Print reviewable PostgreSQL grants for existing service and scaler logins",
		Long:    "Print SQL only, without connecting. Review it after migrating the service. It covers the generated runtime, record store and retention counts. Add rights for custom tables separately. It creates no users and never revokes existing privileges.",
		Example: "  hatch cluster grants --role orders_app > ../grants.sql\n  hatch cluster grants --role orders_app --scaler-role orders_scaler --oidc",
		Args:    cobra.NoArgs, RunE: func(cmd *cobra.Command, _ []string) error {
			_, p, err := currentProject()
			if err != nil {
				return err
			}
			if cmd.Flags().Changed("scaler-role") && scaler == "" {
				return errors.New("supply a name for --scaler-role")
			}
			sql, err := grantPlan(p, app, scaler, oidc)
			if err != nil {
				return err
			}
			_, err = fmt.Fprint(cmd.OutOrStdout(), sql)
			return err
		},
	}
	cmd.Flags().StringVar(&app, "role", "", "Existing service login")
	cmd.Flags().StringVar(&scaler, "scaler-role", "", "Optional separate KEDA login")
	cmd.Flags().BoolVar(&oidc, "oidc", false, "Include the operator sign-in session table")
	return cmd
}
