package serviceconfig

import _ "embed"

// Source is compiled into both Hatch and every generated service so validate
// and startup agree, even when the project is built without Hatch installed.
//
//go:embed config.go
var Source []byte

//go:embed rules.go
var Rules []byte

//go:embed delivery.go
var Delivery []byte

//go:embed oidc.go
var OIDC []byte
