package commands

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"runtime"
	"slices"
	"strings"

	"github.com/drblury/hatch/internal/scaffold"
	"github.com/drblury/hatch/internal/serviceconfig"
	"github.com/spf13/cobra"
)

const (
	operatorPolicyKey = "HATCH_OIDC_CONFIG"
	operatorClientKey = "HATCH_OIDC_CLIENT_SECRET"
)

// Use separate Secrets. The cluster plan must not generate an alternate
// service-wide bearer credential for an individual-account deployment.
func operatorInputs(p scaffold.Project, kind string) (clusterSpec, error) {
	if !p.Kubernetes() || !p.WebUIEnabled || !slices.Contains([]string{"read", "replay"}, p.Operations()) {
		return clusterSpec{}, errors.New("OIDC needs a Kubernetes target with --operations read or replay")
	}
	if kind == "service-oidc" {
		service, err := clusterInputs(p, "service")
		if err != nil {
			return clusterSpec{}, err
		}
		operatorKey := func(key string) bool { return key == traceReader || key == traceOperator }
		service.Keys = slices.DeleteFunc(service.Keys, operatorKey)
		service.Generate = slices.DeleteFunc(service.Generate, operatorKey)
		return service, nil
	}
	// No unverified user, wildcard, or write entitlement in the starter policy.
	topic := ""
	if topics := p.ConsumerTopics(); len(topics) > 0 {
		topic = topics[0]
	}
	policy := serviceconfig.OperatorLogin{
		Service: p.ProjectName, GroupClaim: "groups",
		Grants: []serviceconfig.OperatorGrant{{Service: p.ProjectName, Group: "", Role: "read", Topics: []string{topic}}},
	}
	template, err := json.Marshal(policy)
	if err != nil {
		return clusterSpec{}, err
	}
	return clusterSpec{Name: "hatch-oidc", Keys: []string{operatorPolicyKey, operatorClientKey}, Template: map[string]string{operatorPolicyKey: string(template)}}, nil
}

// Check the local policy without echoing any identity, endpoint or
// user-supplied topic. Only report physical names from the project.
func checkOperatorInputs(p scaffold.Project, path string, keys []string) ([]string, error) {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || runtime.GOOS != "windows" && info.Mode().Perm()&0077 != 0 {
		return nil, errors.New("keep the OIDC inputs in an owner-only regular file, for example chmod 600")
	}
	values, err := clusterValues(path, keys)
	if err != nil {
		return nil, err
	}
	login, err := serviceconfig.ParseOperationsOIDC([]byte(values[operatorPolicyKey]), values[operatorClientKey], p.ProjectName, p.Operations())
	if err != nil {
		return nil, err
	}
	granted := map[string]bool{}
	for _, grant := range login.Grants {
		if grant.Role == "replay" {
			for _, topic := range grant.Topics {
				granted[topic] = true
			}
		}
	}
	missing := []string{}
	for _, topic := range p.ConsumerTopics() {
		if !granted["*"] && !granted[topic] {
			missing = append(missing, topic)
		}
	}
	return missing, nil
}

const reviewAccessNote = "This service cannot confirm uncertain HTTPS deliveries or authorize a retry. Arrange a review path before sending. Built-in decisions require --operations replay and an authorized operator."

func recoveryNotes(p scaffold.Project, scaling string) []string {
	var notes []string
	if len(p.RecipientNames()) > 0 && p.Operations() != "replay" {
		notes = append(notes, reviewAccessNote)
	}
	if scaling == "idle" && !p.WithAPIWeaver && p.Operations() != "off" {
		notes = append(notes, "Scaling workers to zero stops the console. Held deliveries and dead letters do not wake it. Use queue scaling to keep a worker available for review.")
	}
	return notes
}

func printCoverage(cmd *cobra.Command, p scaffold.Project, missing []string) {
	if p.Operations() != "replay" {
		cmd.Println("Read-only console. Recovery actions are disabled for this service.")
		return
	}
	if len(p.ConsumerTopics()) == 0 {
		return
	}
	if len(missing) == 0 {
		cmd.Println("Every registered input has a replay grant in this file. Test the intended accounts before rollout.")
		return
	}
	list := strings.Join(missing[:min(len(missing), 4)], ", ")
	if len(missing) > 4 {
		list += fmt.Sprintf(" and %d more", len(missing)-4)
	}
	cmd.Printf("No replay grant for %s.\n", list)
	cmd.Println("Nobody in this policy can release holds, replay dead letters or confirm deliveries on those inputs. Keep intentional restrictions. Check the recovery plan with the owning team.")
	if len(missing) > 4 {
		cmd.Println("Add --json for the complete list of uncovered inputs.")
	}
}

func printOperatorInputs(cmd *cobra.Command, action string) {
	if action == "checked" {
		cmd.Println("OIDC policy and secret format passed offline. Verify discovery, the registered callback and real group membership before granting access.")
		return
	}
	if action == "created" {
		cmd.Println("Created a private starting policy. Fill the empty fields and review the first topic.")
	} else {
		cmd.Println("Use --init FILE outside the service to prepare a separate sign-in Secret.")
	}
	cmd.Println("  HATCH_OIDC_CONFIG           One line of JSON with HTTPS origin, issuer and client_id.")
	cmd.Println("                              Set one subject or group on each grant. Start with read access.")
	cmd.Println("  HATCH_OIDC_CLIENT_SECRET    Supply the confidential client's own secret.")
	cmd.Println("Register the exact console origin followed by /api/auth/callback at the provider.")
	cmd.Println("Check the file with hatch cluster --for oidc --check FILE. Also use --oidc on the service Secret.")
	cmd.Println("Set operations.oidc.enabled=true when installing. See deploy/README.md for proxy and CA settings.")
}
