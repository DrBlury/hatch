package scaffold

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"slices"
	"strings"
)

const infoRegistration = "InfoHandler.Register"

// CheckWiring checks the registration points, not whole files. A Go service
// still compiles if a registration is accidentally deleted. Keep allowing
// hand-written business logic, comments and additional handlers.
func CheckWiring(dir string, plan Files) error {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	for _, target := range []struct {
		file     string
		function string
	}{{registry, "RegisterAll"}, {apiHandlers + "/api.go", "Routes"}} {
		src, ok := plan[target.file]
		if !ok {
			continue
		}
		want, err := registrations(target.file, target.function, src)
		if err != nil {
			return err
		}
		actual, err := root.ReadFile(target.file)
		if err != nil {
			return err
		}
		got, err := registrations(target.file, target.function, actual)
		if err != nil {
			return err
		}
		for _, key := range want {
			// Earlier versions mounted each probe separately. Keep checking
			// those routes when opening a project generated before Register.
			if key == infoRegistration && !slices.Contains(got, key) && legacyInfoRoutes(got) {
				continue
			}
			if !slices.Contains(got, key) {
				return fmt.Errorf("%s: %s is missing %q from %s", target.file, target.function, key, Manifest)
			}
		}
	}
	return nil
}

func legacyInfoRoutes(calls []string) bool {
	for _, call := range []string{
		"GET /healthz GetHealthz", "GET /readyz GetReadyz",
		"GET /info/status GetStatus", "GET /info/version GetVersion",
		"GET /info/openapi.html GetOpenAPIHTML", "GET /info/openapi.json GetOpenAPIJSON",
	} {
		if !slices.Contains(calls, call) {
			return false
		}
	}
	return true
}

func infoReceiver(fn *ast.FuncDecl, expr ast.Expr) bool {
	if fn.Recv == nil || len(fn.Recv.List) != 1 || len(fn.Recv.List[0].Names) != 1 {
		return false
	}
	// Both h.Register and h.InfoHandler.Register call the embedded method.
	if embedded, ok := expr.(*ast.SelectorExpr); ok && embedded.Sel.Name == "InfoHandler" {
		expr = embedded.X
	}
	id, ok := expr.(*ast.Ident)
	return ok && id.Name == fn.Recv.List[0].Names[0].Name
}

func registrations(name, method string, source []byte) ([]string, error) {
	file, err := parser.ParseFile(token.NewFileSet(), name, source, parser.SkipObjectResolution)
	if err != nil {
		return nil, err
	}
	var calls []string
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Name.Name != method || fn.Body == nil {
			continue
		}
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			switch f := call.Fun.(type) {
			case *ast.Ident:
				if strings.HasPrefix(f.Name, "Register") {
					calls = append(calls, f.Name)
				}
			case *ast.SelectorExpr:
				switch {
				case method == "Routes" && f.Sel.Name == "Register" && len(call.Args) == 1 && infoReceiver(fn, f.X):
					calls = append(calls, infoRegistration)
				case f.Sel.Name == "Expect":
					for _, arg := range call.Args {
						if topic := literalString(arg); topic != "" {
							calls = append(calls, "subscription "+topic)
						}
					}
				case f.Sel.Name == "HandleFunc" && len(call.Args) == 2:
					if handler, ok := call.Args[1].(*ast.SelectorExpr); ok {
						calls = append(calls, strings.TrimSpace(literalString(call.Args[0])+" "+handler.Sel.Name))
					}
				case strings.HasPrefix(f.Sel.Name, "mount"):
					calls = append(calls, f.Sel.Name)
				}
			}
			return true
		})
		return calls, nil
	}
	return nil, fmt.Errorf("missing %s in %s", method, name)
}
