package dbplan

import _ "embed"

// Source is compiled into both the Hatch CLI and the generated service.
//
//go:embed plan.go
var Source []byte
