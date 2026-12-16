package scaffold

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
)

// Field is the structured counterpart of the compact properties list.
// Only rules are stored in the recipe. No source requests or example values
// are retained. The same definition supplies the HTTP and event documents.
type Field struct {
	Name     string   `yaml:"name" json:"name"`
	Type     string   `yaml:"type" json:"type"`
	Required bool     `yaml:"required,omitempty" json:"required,omitempty"`
	Nonblank bool     `yaml:"nonblank,omitempty" json:"nonblank,omitempty"`
	Min      string   `yaml:"min,omitempty" json:"min,omitempty"`
	Max      string   `yaml:"max,omitempty" json:"max,omitempty"`
	Choices  []string `yaml:"choices,omitempty" json:"choices,omitempty"`
	Fields   []Field  `yaml:"fields,omitempty" json:"fields,omitempty"`
}

const (
	maxFieldDepth   = 5
	maxFields       = 64
	maxFieldExample = 56 << 10
)

var fieldChoice = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_. -]{0,62}[A-Za-z0-9_.-]$|^[A-Za-z0-9]$`)

// fieldObject validates a tree before it becomes part of a project, including
// plans from handwritten YAML. Bound both the tree and its expanded example.
// An array of arrays via a nested field can otherwise expand exponentially.
func fieldObject(fields []Field, depth int, left *int) (object, object, error) {
	if depth > maxFieldDepth || len(fields) == 0 || len(fields) > 32 || len(fields) > *left {
		return nil, nil, fmt.Errorf("use 1 to 32 fields per object, up to %d total across %d levels", maxFields, maxFieldDepth)
	}
	*left -= len(fields)
	props, values := object{}, object{}
	var required []string
	size := 2
	for _, f := range fields {
		if len(f.Name) > 80 || !identifier.MatchString(f.Name) || f.Name == "constructor" || f.Name == "prototype" {
			return nil, nil, fmt.Errorf("use a field name starting with a letter, up to 80 letters, digits or underscores")
		}
		if _, ok := props[f.Name]; ok {
			return nil, nil, fmt.Errorf("duplicate field %s", f.Name)
		}
		prop, example, err := f.generate(depth, left)
		if err != nil {
			return nil, nil, fmt.Errorf("field %s: %w", f.Name, err)
		}
		data, err := json.Marshal(example)
		if err != nil {
			return nil, nil, err
		}
		size += len(f.Name) + 4 + len(data)
		if size > maxFieldExample {
			return nil, nil, fmt.Errorf("reduce the minimum lengths or item counts to keep the generated example under 56 KiB")
		}
		props[f.Name], values[f.Name] = prop, example
		if f.Required {
			required = append(required, f.Name)
		}
	}
	schema := object{"type": "object", "properties": props, "additionalProperties": false}
	if len(required) > 0 {
		schema["required"] = required
	}
	return schema, values, nil
}

func (f Field) generate(depth int, left *int) (object, any, error) {
	kind := f.Type
	if kind == "objects" {
		kind = "array"
	}
	parts := []string{f.Name, kind}
	if f.Nonblank {
		parts = append(parts, "nonblank")
	}
	if len(f.Min) > 30 || len(f.Max) > 30 {
		return nil, nil, fmt.Errorf("use bounds up to 30 characters")
	}
	if f.Min != "" {
		parts = append(parts, "min="+f.Min)
	}
	if f.Max != "" {
		parts = append(parts, "max="+f.Max)
	}
	prop, example, _, err := propertySpec(parts)
	if err != nil {
		return nil, nil, err
	}
	if f.Choices != nil {
		if kind != "string" || len(f.Choices) == 0 || len(f.Choices) > 32 {
			return nil, nil, fmt.Errorf("use 1 to 32 choices on a text field")
		}
		minLen, _ := strconv.Atoi(f.Min)
		maxLen, _ := strconv.Atoi(f.Max)
		seen := map[string]bool{}
		for _, choice := range f.Choices {
			if !fieldChoice.MatchString(choice) || seen[choice] || len(choice) < minLen || (f.Max != "" && len(choice) > maxLen) {
				return nil, nil, fmt.Errorf("use distinct short text choices within the field length limits")
			}
			seen[choice] = true
		}
		prop["enum"] = f.Choices
		example = f.Choices[0]
	}
	if f.Type == "objects" || f.Fields != nil {
		if f.Type != "object" && f.Type != "objects" {
			return nil, nil, fmt.Errorf("only objects and lists of objects can have fields")
		}
		nested, sample, err := fieldObject(f.Fields, depth+1, left)
		if err != nil {
			return nil, nil, err
		}
		if f.Type == "object" {
			return nested, sample, nil
		}
		items := make([]object, len(example.([]string)))
		data, err := json.Marshal(sample)
		if err != nil {
			return nil, nil, err
		}
		if len(items)*(len(data)+1) > maxFieldExample {
			return nil, nil, fmt.Errorf("reduce the minimum item count to keep the generated example under 56 KiB")
		}
		for i := range items {
			items[i] = sample
		}
		prop["items"] = nested
		example = items
	}
	return prop, example, nil
}
