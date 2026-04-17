// Package patch applies YAML overrides onto a base YAML document.
// Keys in the override are deep-merged; scalars and slices replace the base value.
package patch

import (
	"fmt"

	"gopkg.in/yaml.v3"
)

// Apply merges patches on top of base YAML and returns the result.
func Apply(base []byte, patches map[string]interface{}) ([]byte, error) {
	if len(patches) == 0 {
		return base, nil
	}

	var baseMap map[string]interface{}
	if err := yaml.Unmarshal(base, &baseMap); err != nil {
		return nil, fmt.Errorf("parse base yaml: %w", err)
	}
	if baseMap == nil {
		baseMap = make(map[string]interface{})
	}

	merged := deepMerge(baseMap, patches)

	out, err := yaml.Marshal(merged)
	if err != nil {
		return nil, fmt.Errorf("marshal patched yaml: %w", err)
	}
	return out, nil
}

// deepMerge recursively merges override into base.
// Maps are merged key-by-key; all other types replace the base value.
func deepMerge(base, override map[string]interface{}) map[string]interface{} {
	result := make(map[string]interface{}, len(base))
	for k, v := range base {
		result[k] = v
	}
	for k, v := range override {
		if overrideMap, ok := toMap(v); ok {
			if baseMap, ok := toMap(result[k]); ok {
				result[k] = deepMerge(baseMap, overrideMap)
				continue
			}
		}
		result[k] = v
	}
	return result
}

func toMap(v interface{}) (map[string]interface{}, bool) {
	m, ok := v.(map[string]interface{})
	return m, ok
}
