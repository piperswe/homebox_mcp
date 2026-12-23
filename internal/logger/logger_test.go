package logger

import (
	"bytes"
	"strings"
	"testing"
)

func TestLogActivity(t *testing.T) {
	var buf bytes.Buffer
	SetOutput(&buf)
	defer func() {
		// restore stderr is fine; just ensure no panic
	}()

	LogActivity("tool call completed", map[string]any{
		"tool":       "items_list",
		"durationMs": 42,
		"ignored":    nil,
	})

	out := buf.String()
	if !strings.Contains(out, "INFO homebox-mcp: tool call completed") {
		t.Fatalf("unexpected log output: %q", out)
	}
	if !strings.Contains(out, `durationMs=42`) || !strings.Contains(out, `tool="items_list"`) {
		t.Fatalf("missing fields in log output: %q", out)
	}
	if strings.Contains(out, "ignored=") {
		t.Fatalf("nil field should be omitted: %q", out)
	}
}
