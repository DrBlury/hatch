package scaffold

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/drblury/hatch/internal/serviceconfig"
	"golang.org/x/mod/module"
)

var HandlerKinds = []string{"json", "proto", "cloudevents", "raw"}
var identifier = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]*$`)
var topic = regexp.MustCompile(`^[a-zA-Z0-9_-]+(\.[a-zA-Z0-9_-]+)*$`)

type Handler struct {
	Name             string `yaml:"name" json:"name"`
	Type             string `yaml:"type" json:"type"`
	Consume          string `yaml:"consume" json:"consume"`
	Subscription     string `yaml:"subscription,omitempty" json:"subscription,omitempty"`
	Publish          string `yaml:"publish,omitempty" json:"publish,omitempty"`
	ProtoType        string `yaml:"proto_type,omitempty" json:"proto_type,omitempty"`
	DeliverHTTP      bool   `yaml:"deliver_http,omitempty" json:"deliver_http,omitempty"`
	Recipient        string `yaml:"recipient,omitempty" json:"recipient,omitempty"`
	DeliveryAction   string `yaml:"delivery_action,omitempty" json:"delivery_action,omitempty"`
	DeliveryFields   string `yaml:"delivery_fields,omitempty" json:"delivery_fields,omitempty"`
	DeliveryPolicy   string `yaml:"delivery_policy,omitempty" json:"delivery_policy,omitempty"`
	DeliveryTimeout  string `yaml:"delivery_timeout,omitempty" json:"delivery_timeout,omitempty"`
	DeliveryAttempts int    `yaml:"delivery_attempts,omitempty" json:"delivery_attempts,omitempty"`
	DeliveryLookup   bool   `yaml:"delivery_lookup,omitempty" json:"delivery_lookup,omitempty"`
}

func (h Handler) DeliveryRoute() serviceconfig.DeliveryRoute {
	return serviceconfig.DeliveryRoute{Recipient: h.Recipient, Action: h.DeliveryAction, Fields: h.DeliveryFields, Policy: h.DeliveryPolicy, Timeout: h.DeliveryTimeout, Attempts: h.DeliveryAttempts, Lookup: h.DeliveryLookup}
}

func (h Handler) hasDeliveryOptions() bool {
	return h.DeliveryRoute() != (serviceconfig.DeliveryRoute{})
}

func (h Handler) DeliverySettings() (serviceconfig.DeliveryRoute, error) {
	return h.DeliveryRoute().Resolve()
}
func (h Handler) SendsHTTP() bool { return h.DeliverHTTP || h.Recipient != "" }

// ClearDelivery removes all review-sensitive options when a user changes
// handler type or chooses local processing in the wizard.
func (h *Handler) ClearDelivery() {
	h.DeliverHTTP = false
	h.Recipient, h.DeliveryAction, h.DeliveryFields, h.DeliveryPolicy, h.DeliveryTimeout = "", "", "", "", ""
	h.DeliveryAttempts, h.DeliveryLookup = 0, false
}

func ValidateIdentifier(name string) error {
	if !identifier.MatchString(name) || !token.IsIdentifier(name) || len(name) > 100 || module.CheckFilePath(name) != nil {
		return fmt.Errorf("%q must be a Go identifier starting with a letter", name)
	}
	return nil
}
func (h Handler) Validate() error {
	if err := ValidateIdentifier(h.Name); err != nil {
		return err
	}
	if !slices.Contains(HandlerKinds, h.Type) {
		return fmt.Errorf("unsupported handler type %q (choose %s)", h.Type, strings.Join(HandlerKinds, ", "))
	}
	if h.Recipient != "" {
		if inputs := h.DeliveryInputs(); len(inputs) == 1 && len(inputs[0]) > 255 {
			return fmt.Errorf("keep the named delivery topic within 255 bytes, including any subscription suffix")
		}
		if _, err := h.DeliverySettings(); err != nil {
			return err
		}
	} else if h.hasDeliveryOptions() {
		return fmt.Errorf("set --recipient NAME to use delivery options")
	}
	if h.SendsHTTP() && (h.Type != "json" || h.Publish != "" || h.Routed()) {
		return fmt.Errorf("HTTPS delivery needs one JSON input and no --publish. Forward a copy to a dedicated topic first")
	}
	if err := h.validateTopics(); err != nil {
		return err
	}
	if h.ProtoType != "" && (h.ProtoType != ParcelType || h.Type != "proto") {
		i := strings.LastIndex(h.ProtoType, ".")
		if h.Type != "proto" || i < 1 || module.CheckImportPath(h.ProtoType[:i]) != nil || !token.IsExported(h.ProtoType[i+1:]) || ValidateIdentifier(h.ProtoType[i+1:]) != nil {
			return fmt.Errorf("use --proto-type with a protobuf handler and a qualified message like example.com/orders/gen.Order")
		}
	}
	return nil
}
func (h Handler) Lower() string { return strings.ToLower(h.Name) }
func (h Handler) ProtoPackage() string {
	if h.ProtoType == ParcelType {
		return parcelPackage
	}
	if h.ProtoType == "" {
		return "google.golang.org/protobuf/types/known/structpb"
	}
	return h.ProtoType[:strings.LastIndex(h.ProtoType, ".")]
}
func (h Handler) Message() string {
	if h.ProtoType == ParcelType {
		return ParcelType
	}
	if h.ProtoType == "" {
		return "Struct"
	}
	return h.ProtoType[strings.LastIndex(h.ProtoType, ".")+1:]
}

const registry = "handlers/registry.go"

// Prevent names ending in _test, _linux, _arm64 etc. from triggering the
// Go toolchain's platform and test file selection rules.
func goFile(name, kind string) string {
	name = strings.ToLower(name)
	if strings.ContainsRune(name, '_') {
		name += "_" + kind
	}
	return name + ".go"
}

func literalString(expr ast.Expr) string {
	lit, ok := expr.(*ast.BasicLit)
	if !ok || lit.Kind != token.STRING {
		return ""
	}
	value, _ := strconv.Unquote(lit.Value)
	return value
}

// CloudEvents use a new envelope. Older handlers changed evt.Type in place.
// Other Protoflow handlers have an explicit PublishQueue.
func cloudOutput(fn ast.Expr) string {
	if fn == nil {
		return ""
	}
	var output string
	ast.Inspect(fn, func(n ast.Node) bool {
		if call, ok := n.(*ast.CallExpr); ok && len(call.Args) > 0 {
			if sel, ok := call.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "NewCloudEvent" {
				output = literalString(call.Args[0])
			}
		}
		assign, ok := n.(*ast.AssignStmt)
		if !ok || len(assign.Lhs) != 1 || len(assign.Rhs) != 1 {
			return true
		}
		sel, ok := assign.Lhs[0].(*ast.SelectorExpr)
		if ok && sel.Sel.Name == "Type" {
			output = literalString(assign.Rhs[0])
		}
		return true
	})
	return output
}

type registeredHandler struct {
	name, consume, publish, file, kind, protoType string
}

func registrationKind(expr ast.Expr) string {
	switch typ := expr.(type) {
	case *ast.IndexExpr:
		return registrationKind(typ.X)
	case *ast.IndexListExpr:
		return registrationKind(typ.X)
	case *ast.SelectorExpr:
		return typ.Sel.Name
	case *ast.Ident:
		return typ.Name
	}
	return ""
}

// Compare the import path and message, independent of the local import
// alias. Generated registrations use ProtoHandlerRegistration[*pkg.Type].
func registeredProtoType(expr ast.Expr, file *ast.File) string {
	arg, ok := expr.(*ast.IndexExpr)
	if !ok || registrationKind(arg.X) != "ProtoHandlerRegistration" {
		return ""
	}
	ptr, ok := arg.Index.(*ast.StarExpr)
	if !ok {
		return ""
	}
	sel, ok := ptr.X.(*ast.SelectorExpr)
	if !ok {
		return ""
	}
	pkg, ok := sel.X.(*ast.Ident)
	if !ok {
		return ""
	}
	for _, imp := range file.Imports {
		source := literalString(imp.Path)
		alias := path.Base(source)
		if imp.Name != nil {
			alias = imp.Name.Name
		}
		if alias == pkg.Name {
			return source + "." + sel.Sel.Name
		}
	}
	return ""
}

// Use the same literal registrations for duplicate checks, event documentation
// and drift detection. Dynamic registrations remain application code.
func (f Files) registeredHandlers(reserved string) ([]registeredHandler, error) {
	var found []registeredHandler
	for _, name := range f.Names() {
		if path.Dir(name) != "handlers" || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(token.NewFileSet(), name, f[name], parser.SkipObjectResolution)
		if err != nil {
			return nil, err
		}
		if file.Name.Name != "handlers" {
			return nil, fmt.Errorf("unexpected package in %s", name)
		}
		for _, decl := range file.Decls {
			if fn, ok := decl.(*ast.FuncDecl); ok && fn.Recv == nil && strings.EqualFold(fn.Name.Name, reserved) {
				return nil, fmt.Errorf("%s is already defined in %s", reserved, name)
			}
		}
		ast.Inspect(file, func(n ast.Node) bool {
			if call, ok := n.(*ast.CallExpr); ok {
				if route, routed := routeRegistration(call, name, file); routed {
					found = append(found, route)
					return false
				}
			}
			lit, ok := n.(*ast.CompositeLit)
			if !ok {
				return true
			}
			var in, out, id string
			var cloud bool
			var handler ast.Expr
			for _, elt := range lit.Elts {
				pair, ok := elt.(*ast.KeyValueExpr)
				if !ok {
					continue
				}
				key, ok := pair.Key.(*ast.Ident)
				if !ok {
					continue
				}
				switch key.Name {
				case "ConsumeQueue", "EventType":
					in = literalString(pair.Value)
					cloud = key.Name == "EventType"
				case "PublishQueue":
					out = literalString(pair.Value)
				case "Name":
					id = literalString(pair.Value)
				case "Handler":
					handler = pair.Value
				}
			}
			if in != "" {
				if cloud {
					out = cloudOutput(handler)
				}
				found = append(found, registeredHandler{name: id, consume: in, publish: out, file: name, kind: registrationKind(lit.Type), protoType: registeredProtoType(lit.Type, file)})
			}
			return true
		})
	}
	return found, nil
}

func (h Handler) Add(f Files) error {
	var workloads bool
	if src := f[Manifest]; len(src) > 0 {
		p, err := DecodeProject(src)
		if err != nil {
			return err
		}
		workloads = p.WithWorkflows
	}
	return h.add(f, workloads)
}

func (h Handler) add(f Files, withWorkflows bool) error {
	h.DeliverHTTP = h.SendsHTTP()
	if err := h.Validate(); err != nil {
		return err
	}
	if h.Routed() && f["go.mod"] != nil {
		if err := checkRouteVersion(f["go.mod"]); err != nil {
			return err
		}
	}
	h.Consume, h.Publish = strings.Join(h.Inputs(), ","), strings.Join(h.Outputs(), ",")
	if _, ok := f[registry]; !ok {
		return fmt.Errorf("missing %s, run hatch add inside a generated service", registry)
	}
	regName := "Register" + h.Name
	registered, err := f.registeredHandlers(regName)
	if err != nil {
		return err
	}
	if err := h.checkRouting(registered); err != nil {
		return err
	}
	templateName := h.Type
	if h.Recipient != "" {
		templateName = "recipient"
	}
	tmpl, err := templates.ReadFile("templates/handlers/" + templateName + ".tmpl")
	if err != nil {
		return err
	}
	binding := h
	if h.ProtoType == ParcelType {
		module, e := f.parcelInputs()
		if e != nil {
			return e
		}
		binding = h.parcelBinding(module)
	}
	binding.Consume = strings.Join(h.DeliveryInputs(), ",")
	if err = h.registerSubscriptions(f); err != nil {
		return err
	}
	var deliveryModule string
	if h.DeliverHTTP {
		if h.Recipient != "" && len(f["internal/delivery/routes.go"]) == 0 {
			return fmt.Errorf("named recipients need a current shared or Kubernetes service with internal/delivery/routes.go. Generate from your recipe in a new directory and review changes first")
		}
		deliveryModule, err = f.deliveryModule()
		if err != nil {
			return err
		}
	}
	args := struct {
		Handler
		Parcel         bool
		DeliveryModule string
		Workflows      bool
	}{binding, h.ProtoType == ParcelType, deliveryModule, withWorkflows && !h.SendsHTTP()}
	if err = f.render("handlers/"+goFile(h.Name, "handler"), tmpl, args); err != nil {
		return err
	}
	if err = f.insertBeforeReturn(registry, "RegisterAll", func(fn *ast.FuncDecl) (string, error) {
		params := fn.Type.Params.List
		if len(params) == 0 || len(params[0].Names) == 0 {
			return "", fmt.Errorf("RegisterAll needs a named service argument")
		}
		expect := ""
		if len(params) == 2 && len(params[1].Names) == 1 {
			expect = fmt.Sprintf("%s.Expect(%s)\n", params[1].Names[0].Name, topicLiterals(h.DeliveryInputs()))
		}
		args := params[0].Names[0].Name
		if h.Recipient != "" {
			if expect == "" {
				return "", fmt.Errorf("named recipients need a generated RegisterAll with an application argument")
			}
			args += ", " + params[1].Names[0].Name + ".Deliveries"
		} else if withWorkflows && !h.SendsHTTP() {
			if expect == "" {
				return "", fmt.Errorf("workflow handlers need an application argument in RegisterAll")
			}
			args += ", " + params[1].Names[0].Name + ".Workflows"
		}
		return expect + fmt.Sprintf("if err := %s(%s); err != nil {return err}", regName, args), nil
	}); err != nil {
		return err
	}
	return f.record(func(p *Project) { p.Handlers = append(p.Handlers, h) })
}

// Resolve the actual function and final return, preserving existing code and
// comments. Never fall back to appending to an arbitrary file.
func (f Files) insertBeforeReturn(name, method string, build func(*ast.FuncDecl) (string, error)) error {
	source := f[name]
	set := token.NewFileSet()
	file, err := parser.ParseFile(set, name, source, parser.SkipObjectResolution)
	if err != nil {
		return err
	}
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Name.Name != method || fn.Body == nil || len(fn.Body.List) == 0 {
			continue
		}
		ret, ok := fn.Body.List[len(fn.Body.List)-1].(*ast.ReturnStmt)
		if !ok {
			break
		}
		line, err := build(fn)
		if err != nil {
			return err
		}
		at := set.PositionFor(ret.Pos(), false).Offset
		return f.set(name, []byte(string(source[:at])+line+"\n"+string(source[at:])))
	}
	return fmt.Errorf("could not find a final return in %s in %s", method, name)
}
