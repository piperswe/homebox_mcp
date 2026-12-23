package tools

import (
	"testing"

	"github.com/piperswe/homebox_mcp/internal/config"
	"github.com/piperswe/homebox_mcp/internal/homebox"
)

func TestToolRegistryAndReadonly(t *testing.T) {
	cfg := &config.Config{Readonly: false, MaxBulkActionItems: 500}
	env := &Env{Config: cfg, Homebox: homebox.NewClient(cfg), EntityTypes: &homebox.EntityTypesCache{}}

	all := AllTools(env)
	if len(all) < 40 {
		t.Fatalf("expected >=40 tools, got %d", len(all))
	}
	seen := make(map[string]bool)
	writeCount := 0
	for _, tool := range all {
		if seen[tool.Name] {
			t.Fatalf("duplicate tool name: %s", tool.Name)
		}
		seen[tool.Name] = true
		if tool.Write {
			writeCount++
		}
		if tool.Name == "" || tool.Description == "" || tool.InputSchema == nil {
			t.Fatalf("incomplete tool metadata for %q", tool.Name)
		}
	}
	if writeCount == 0 {
		t.Fatal("expected at least one write tool")
	}

	cfg.Readonly = true
	ro := ActiveTools(env)
	if len(ro) != len(all)-writeCount {
		t.Fatalf("readonly tool count mismatch: got %d want %d", len(ro), len(all)-writeCount)
	}
	for _, tool := range ro {
		if tool.Write {
			t.Fatalf("write tool %q leaked in readonly mode", tool.Name)
		}
	}
}

func TestValidateSafeID(t *testing.T) {
	if err := ValidateSafeID("id", "000-001"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	for _, bad := range []string{"", "../etc", "a/b", "a?b", "a#b", "a b"} {
		if err := ValidateSafeID("id", bad); err == nil {
			t.Fatalf("expected error for %q", bad)
		}
	}
}
