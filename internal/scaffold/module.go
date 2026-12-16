package scaffold

import (
	_ "embed"
	"slices"
	"strings"
)

// These are Go tool keywords, vendor and the standard library's root
// packages. Keep the list available without running Go on the user's machine.
//
//go:embed reserved-modules.txt
var reservedModules string

var ReservedModules = strings.Fields(reservedModules)

// DefaultModule keeps ordinary names short. A service called log or time
// needs a separate import path to avoid conflicting with the standard library.
func DefaultModule(name string) string {
	if slices.Contains(ReservedModules, name) {
		return "example.com/" + name + "-service"
	}
	return name
}
