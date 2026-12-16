package scaffold

import (
	"fmt"
	"strings"

	"gopkg.in/yaml.v3"
)

// Reindex is also called by hatch add. Keep the public contract and the
// application middleware aligned for endpoints added after initial creation.
func transactionalAPI(f Files) (bool, error) {
	var root struct {
		Enabled bool `yaml:"x-hatch-transactional"`
	}
	if err := yaml.Unmarshal(f["api/api.yml"], &root); err != nil {
		return false, err
	}
	return root.Enabled, nil
}

func describeWrite(file, verb string, op object) (bool, error) {
	if verb == "get" || strings.HasPrefix(file, resources+"scenario/") || strings.HasPrefix(file, resources+"kv/") {
		return false, nil
	}
	params, _ := op["parameters"].([]any)
	for _, raw := range params {
		item, _ := raw.(object)
		name, _ := item["name"].(string)
		if item["in"] == "header" && strings.EqualFold(name, "Idempotency-Key") {
			if item["required"] != true {
				return false, fmt.Errorf("%s needs a required Idempotency-Key header", file)
			}
			return false, nil
		}
	}
	op["parameters"] = append(params, object{
		"in": "header", "name": "Idempotency-Key", "required": true,
		"description": "Use a distinct key for each write. Keep it unchanged with the exact body, path and preconditions for retries.",
		"schema":      object{"type": "string", "pattern": "^[A-Za-z0-9][A-Za-z0-9._:-]{0,127}$"},
	})
	responses, _ := op["responses"].(object)
	if responses == nil {
		return false, fmt.Errorf("missing responses in %s", file)
	}
	if responses["409"] == nil {
		responses["409"] = object{"description": "This key already belongs to a different write."}
	}
	if responses["503"] == nil {
		responses["503"] = object{"description": "Commit could not be confirmed. Retry with the same key and request."}
	}
	for status, raw := range responses {
		if !strings.HasPrefix(status, "2") {
			continue
		}
		v, _ := raw.(object)
		if v == nil {
			continue
		}
		headers, _ := v["headers"].(object)
		if headers == nil {
			headers = object{}
			v["headers"] = headers
		}
		headers["Hatch-Submission-ID"] = object{"description": "Request ID of the first committed write.", "schema": object{"type": "string"}}
		headers["Idempotency-Replayed"] = object{"description": "True when this is the original saved response.", "schema": object{"type": "string", "enum": []string{"true"}}}
	}
	return true, nil
}
