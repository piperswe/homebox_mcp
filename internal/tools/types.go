package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"

	"github.com/piperswe/homebox_mcp/internal/config"
	"github.com/piperswe/homebox_mcp/internal/homebox"
)

// SafeIDRe matches a plain Homebox resource ID (UUID or asset ID like "000-001").
var SafeIDRe = regexp.MustCompile(`^[A-Za-z0-9-]+$`)

// ValidateSafeID rejects malformed or path-injection IDs.
func ValidateSafeID(name, id string) error {
	if id == "" || !SafeIDRe.MatchString(id) {
		return fmt.Errorf("%s must be a plain Homebox ID (letters, digits, '-'), with no path separators", name)
	}
	return nil
}

// ToolContentResult carries a JSON value alongside binary MCP content blocks.
type ToolContentResult struct {
	Kind     string                   `json:"kind"`
	Value    any                      `json:"value"`
	Binaries []homebox.BinaryResponse `json:"binaries"`
}

// Env holds the shared dependencies passed to tool handlers.
type Env struct {
	Config      *config.Config
	Homebox     *homebox.Client
	EntityTypes *homebox.EntityTypesCache
}

// ToolDef defines a single MCP tool with its JSON Schema and handler.
type ToolDef struct {
	Name        string
	Description string
	Write       bool
	InputSchema map[string]any
	Handler     func(ctx context.Context, args map[string]any) (any, error)
}

func schemaObj(props map[string]any, required ...string) map[string]any {
	if props == nil {
		props = map[string]any{}
	}
	s := map[string]any{
		"type":       "object",
		"properties": props,
	}
	if len(required) > 0 {
		s["required"] = required
	}
	return s
}

func propStr(desc string) map[string]any {
	p := map[string]any{"type": "string"}
	if desc != "" {
		p["description"] = desc
	}
	return p
}

func propSafeID(desc string) map[string]any {
	p := map[string]any{
		"type":      "string",
		"minLength": 1,
		"pattern":   `^[A-Za-z0-9-]+$`,
	}
	if desc != "" {
		p["description"] = desc
	}
	return p
}

func propNullableSafeID(desc string) map[string]any {
	p := map[string]any{
		"type":    []string{"string", "null"},
		"pattern": `^[A-Za-z0-9-]+$`,
	}
	if desc != "" {
		p["description"] = desc
	}
	return p
}

func propNum(desc string) map[string]any {
	p := map[string]any{"type": "number"}
	if desc != "" {
		p["description"] = desc
	}
	return p
}

func propInt(desc string, minVal, maxVal *int) map[string]any {
	p := map[string]any{"type": "integer"}
	if desc != "" {
		p["description"] = desc
	}
	if minVal != nil {
		p["minimum"] = *minVal
	}
	if maxVal != nil {
		p["maximum"] = *maxVal
	}
	return p
}

func propBool(desc string) map[string]any {
	p := map[string]any{"type": "boolean"}
	if desc != "" {
		p["description"] = desc
	}
	return p
}

func propEnum(values []string, desc string) map[string]any {
	p := map[string]any{
		"type": "string",
		"enum": values,
	}
	if desc != "" {
		p["description"] = desc
	}
	return p
}

func propStrArray(desc string, maxItems int) map[string]any {
	p := map[string]any{
		"type":  "array",
		"items": map[string]any{"type": "string"},
	}
	if desc != "" {
		p["description"] = desc
	}
	if maxItems > 0 {
		p["maxItems"] = maxItems
	}
	return p
}

func intPtr(v int) *int { return &v }

func getString(args map[string]any, key string) (string, bool) {
	v, ok := args[key]
	if !ok || v == nil {
		return "", false
	}
	s, ok := v.(string)
	return s, ok
}

func getBool(args map[string]any, key string) (bool, bool) {
	v, ok := args[key]
	if !ok || v == nil {
		return false, false
	}
	b, ok := v.(bool)
	return b, ok
}

func getInt(args map[string]any, key string) (int, bool) {
	v, ok := args[key]
	if !ok || v == nil {
		return 0, false
	}
	switch n := v.(type) {
	case float64:
		return int(n), true
	case int:
		return n, true
	case json.Number:
		i, err := n.Int64()
		if err == nil {
			return int(i), true
		}
	}
	return 0, false
}

func getStringSlice(args map[string]any, key string) []string {
	v, ok := args[key]
	if !ok || v == nil {
		return nil
	}
	switch arr := v.(type) {
	case []string:
		return arr
	case []any:
		out := make([]string, 0, len(arr))
		for _, elem := range arr {
			if s, ok := elem.(string); ok {
				out = append(out, s)
			}
		}
		return out
	}
	return nil
}

func requireSafeID(args map[string]any, key string) (string, error) {
	s, _ := getString(args, key)
	if err := ValidateSafeID(key, s); err != nil {
		return "", err
	}
	return s, nil
}

func optionalSafeID(args map[string]any, key string) (string, error) {
	v, exists := args[key]
	if !exists || v == nil {
		return "", nil
	}
	s, ok := v.(string)
	if !ok {
		return "", fmt.Errorf("%s must be a string", key)
	}
	if err := ValidateSafeID(key, s); err != nil {
		return "", err
	}
	return s, nil
}

func copyWithoutKeys(args map[string]any, omit ...string) map[string]any {
	omitSet := make(map[string]bool, len(omit))
	for _, k := range omit {
		omitSet[k] = true
	}
	out := make(map[string]any, len(args))
	for k, v := range args {
		if !omitSet[k] {
			out[k] = v
		}
	}
	return out
}
