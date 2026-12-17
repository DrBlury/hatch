package scaffold

import (
	"bytes"
	"errors"
	"fmt"
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"regexp"
	"slices"
	"strings"
)

const subscriptionMarker = ".pfsub."

var subscriptionName = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,62}$`)

func validPublishTopic(v string) bool {
	return topic.MatchString(v) && !strings.HasPrefix(v, "pf.clock.") && !strings.Contains(v+".", subscriptionMarker)
}

// Inputs are logical publisher addresses. DeliveryInputs are the queues
// workers compete for, including independently recoverable subscriptions.
func (h Handler) DeliveryInputs() []string {
	queues := h.Inputs()
	if h.Subscription != "" {
		for i, t := range queues {
			queues[i] = t + subscriptionMarker + h.Subscription
		}
	}
	return queues
}

func (h Handler) validateSubscription() error {
	if h.Subscription == "" {
		return nil
	}
	if !subscriptionName.MatchString(h.Subscription) || h.Subscription == "pfsub" {
		return errors.New("use a lowercase --subscription such as billing, starting with a letter, up to 63 letters, digits, underscores or hyphens. The name pfsub is reserved")
	}
	for _, q := range h.DeliveryInputs() {
		if len(q) > 255 {
			return errors.New("keep the topic and .pfsub.<subscription> within 255 bytes")
		}
	}
	return nil
}

func (p Project) SubscriptionQueues() map[string][]string {
	var routes map[string][]string
	for _, h := range p.Handlers {
		if h.Subscription == "" {
			continue
		}
		if routes == nil {
			routes = make(map[string][]string)
		}
		for _, q := range h.DeliveryInputs() {
			logical, _, _ := strings.Cut(q, subscriptionMarker)
			routes[logical] = append(routes[logical], q)
		}
	}
	for _, v := range routes {
		slices.Sort(v)
	}
	return routes
}

func (p Project) validateSubscriptions() error {
	routes := p.SubscriptionQueues()
	if len(routes) == 0 {
		return nil
	}
	if !p.Distributed() {
		return errors.New("independent subscriptions require --target shared or kubernetes")
	}
	inputs := p.ConsumerTopics()
	for name, queues := range routes {
		if len(queues) > 64 {
			return fmt.Errorf("use up to 64 independent subscriptions on %s", name)
		}
		if slices.Contains(inputs, name) {
			return fmt.Errorf("topic %s has a plain consumer. Give every consumer its own subscription, or use a different input", name)
		}
	}
	for _, h := range p.Handlers {
		if h.Subscription != "" {
			if err := h.Validate(); err != nil {
				return fmt.Errorf("handler %q: %w", h.Name, err)
			}
		}
	}
	return nil
}

func (h Handler) registerSubscriptions(f Files) error {
	if h.Subscription == "" {
		return nil
	}
	err := f.insertBeforeReturn(registry, "NamedSubscriptions", func(fn *ast.FuncDecl) (string, error) {
		ret := fn.Body.List[len(fn.Body.List)-1].(*ast.ReturnStmt)
		if len(ret.Results) != 1 || !isRoutesIdent(ret.Results[0]) {
			return "", errors.New("expected return routes")
		}
		var add strings.Builder
		for _, input := range h.Inputs() {
			fmt.Fprintf(&add, "routes[%q]=append(routes[%q],%q)\n", input, input, h.Subscription)
		}
		return add.String(), nil
	})
	if err != nil {
		return fmt.Errorf("independent subscriptions need a current shared or Kubernetes service. Regenerate your recipe separately and review the wiring: %w", err)
	}
	return nil
}

func isRoutesIdent(expr ast.Expr) bool {
	n, ok := expr.(*ast.Ident)
	return ok && n.Name == "routes"
}

// Compare only the generated declaration function, allowing comments,
// formatting, and user-owned code elsewhere in the registry.
func subscriptionDeclaration(raw []byte) (string, error) {
	set := token.NewFileSet()
	f, err := parser.ParseFile(set, registry, raw, parser.SkipObjectResolution)
	if err != nil {
		return "", err
	}
	for _, decl := range f.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Recv != nil || fn.Name.Name != "NamedSubscriptions" {
			continue
		}
		if fn.Body == nil {
			return "", errors.New("missing NamedSubscriptions body")
		}
		var b bytes.Buffer
		if err := format.Node(&b, set, fn.Body); err != nil {
			return "", err
		}
		return b.String(), nil
	}
	return "", nil
}

func checkSubscriptions(plan, actual []byte) error {
	if !bytes.Contains(plan, []byte("NamedSubscriptions")) && !bytes.Contains(actual, []byte("NamedSubscriptions")) {
		return nil
	}
	want, err := subscriptionDeclaration(plan)
	if err != nil {
		return err
	}
	got, err := subscriptionDeclaration(actual)
	if err != nil {
		return err
	}
	if want == got || got == "" && !strings.Contains(want, "append(") {
		return nil
	}
	return fmt.Errorf("%s: NamedSubscriptions differs from %s. Restore the declared subscriptions before admitting traffic", registry, Manifest)
}
