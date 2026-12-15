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
			if !slices.Contains(got, key) {
				return fmt.Errorf("%s: %s is missing %q from %s", target.file, target.function, key, Manifest)
			}
		}
	}
	return nil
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
