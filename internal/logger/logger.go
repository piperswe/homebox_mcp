package logger

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
	"sync"
	"time"
)

var (
	mu     sync.Mutex
	output io.Writer = os.Stderr
)

// SetOutput redirects log output (primarily for tests).
func SetOutput(w io.Writer) {
	mu.Lock()
	defer mu.Unlock()
	output = w
}

// LogActivity writes structured operational logs to stderr so stdout remains
// reserved for the MCP stdio protocol.
func LogActivity(message string, details map[string]any) {
	keys := make([]string, 0, len(details))
	for k, v := range details {
		if v != nil {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)

	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		b, err := json.Marshal(details[k])
		if err != nil {
			b, _ = json.Marshal(fmt.Sprint(details[k]))
		}
		parts = append(parts, fmt.Sprintf("%s=%s", k, string(b)))
	}

	line := fmt.Sprintf("%s INFO homebox-mcp: %s", time.Now().UTC().Format(time.RFC3339Nano), message)
	if len(parts) > 0 {
		line += " " + strings.Join(parts, " ")
	}
	line += "\n"

	mu.Lock()
	defer mu.Unlock()
	_, _ = io.WriteString(output, line)
}
