package apicontract

import _ "embed"

// Source is copied into HTTP services so the CLI and the running service
// resolve local OpenAPI references with the same rules.
//
//go:embed load.go
var Source []byte
