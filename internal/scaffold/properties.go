package scaffold

import (
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
)

// Match at least one character outside Unicode White_Space, like
// strings.TrimSpace(s) != "". Spelling out the code points avoids the
// different meanings of \S in JavaScript and Go. Keep the OpenAPI importer
// in internal/studio/web/blueprint.js in sync.
const nonBlankPattern = `[^\u0009-\u000D\u0020\u0085\u00A0\u1680\u2000-\u200A\u2028\u2029\u202F\u205F\u3000]`

// Bounds apply to the value for numbers, Unicode code points for strings and
// the number of items for arrays. Keep each generated example within its own
// bounds, including the examples used by clients and generated Go tests.
func propertySpec(parts []string) (object, any, bool, error) {
	kind := parts[1]
	var required, marked, nonblank bool
	bounds := map[string]string{}
	for _, rule := range parts[2:] {
		switch rule {
		case "nonblank":
			if nonblank || kind != "string" {
				return nil, nil, false, fmt.Errorf("use nonblank once on a string field")
			}
			nonblank = true
		case "required", "true", "optional", "false":
			if marked {
				return nil, nil, false, fmt.Errorf("specify required or optional only once")
			}
			required, marked = rule == "required" || rule == "true", true
		default:
			key, value, found := strings.Cut(rule, "=")
			if !found || (key != "min" && key != "max") || value == "" || bounds[key] != "" {
				return nil, nil, false, fmt.Errorf("use required, optional, nonblank, min=value or max=value once each")
			}
			bounds[key] = value
		}
	}
	prop := object{"type": kind}
	if nonblank {
		if bounds["max"] == "0" {
			return nil, nil, false, fmt.Errorf("nonblank needs room for at least one character")
		}
		prop["pattern"] = nonBlankPattern
	}
	var sample any
	var err error
	switch kind {
	case "integer", "int32", "uint32", "number":
		sample, err = numberSpec(prop, kind, bounds)
	case "string", "array":
		sample, err = sizeSpec(prop, kind, bounds)
	case "boolean", "object":
		if len(bounds) != 0 {
			return nil, nil, false, fmt.Errorf("%s does not support bounds", kind)
		}
		if kind == "boolean" {
			sample = true
		} else {
			sample = object{}
		}
	default:
		return nil, nil, false, fmt.Errorf("unsupported property type %q", kind)
	}
	return prop, sample, required, err
}

func numberSpec(prop object, kind string, bounds map[string]string) (any, error) {
	// The API validator uses float64 for schema limits. Integer bounds must
	// survive a round trip through every generated JSON client.
	const exact = (1 << 53) - 1
	minValue, maxValue := float64(-exact), float64(exact)
	lower, upper := bounds["min"] != "", bounds["max"] != ""
	switch kind {
	case "int32":
		prop["type"], prop["format"] = "integer", "int32"
		minValue, maxValue, lower, upper = math.MinInt32, math.MaxInt32, true, true
	case "uint32":
		prop["type"] = "integer"
		minValue, maxValue, lower, upper = 0, math.MaxUint32, true, true
	case "number":
		minValue, maxValue = -math.MaxFloat64, math.MaxFloat64
	}
	lo, hi := minValue, maxValue
	for _, key := range []string{"min", "max"} {
		raw := bounds[key]
		if raw == "" {
			continue
		}
		var v float64
		var err error
		if kind == "number" {
			v, err = strconv.ParseFloat(raw, 64)
		} else {
			var n int64
			n, err = strconv.ParseInt(raw, 10, 64)
			v = float64(n)
		}
		if err != nil || !json.Valid([]byte(raw)) || v < minValue || v > maxValue {
			return nil, fmt.Errorf("invalid %s for %s", key, kind)
		}
		if key == "min" {
			lo = v
		} else {
			hi = v
		}
	}
	if lo > hi {
		return nil, fmt.Errorf("min exceeds max")
	}
	if kind == "number" {
		if lower {
			prop["minimum"] = lo
		}
		if upper {
			prop["maximum"] = hi
		}
		return max(lo, min(1.5, hi)), nil
	}
	if lower {
		prop["minimum"] = int64(lo)
	}
	if upper {
		prop["maximum"] = int64(hi)
	}
	return int64(max(lo, min(1, hi))), nil
}

func sizeSpec(prop object, kind string, bounds map[string]string) (any, error) {
	// Do not let an untrusted minimum allocate a huge example during import.
	// Maximums do not affect allocation.
	unit, capMin := "Length", 1024
	if kind == "array" {
		unit, capMin = "Items", 64
		prop["items"] = object{"type": "string"}
	}
	lo, hi := 0, math.MaxInt32
	for _, key := range []string{"min", "max"} {
		raw := bounds[key]
		if raw == "" {
			continue
		}
		n, err := strconv.ParseUint(raw, 10, 31)
		if err != nil || !json.Valid([]byte(raw)) {
			return nil, fmt.Errorf("invalid %s for %s", key, kind)
		}
		prop[key+unit] = n
		if key == "min" {
			lo = int(n)
		} else {
			hi = int(n)
		}
	}
	if lo > hi {
		return nil, fmt.Errorf("min exceeds max")
	}
	if lo > capMin {
		return nil, fmt.Errorf("use a %s minimum of at most %d to keep examples small", kind, capMin)
	}
	if kind == "array" {
		items := make([]string, max(lo, min(1, hi)))
		for i := range items {
			items[i] = "example"
		}
		return items, nil
	}
	const value = "example"
	if lo > len(value) {
		return value + strings.Repeat("x", lo-len(value)), nil
	}
	return value[:min(len(value), hi)], nil
}
