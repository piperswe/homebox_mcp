package mcpserver

import (
	"bytes"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/piperswe/homebox_mcp/internal/config"
	"github.com/piperswe/homebox_mcp/internal/homebox"
	"github.com/piperswe/homebox_mcp/internal/logger"
	"github.com/piperswe/homebox_mcp/internal/tools"
)

func TestResultToContent(t *testing.T) {
	if c := ResultToContent(nil); len(c) != 1 || c[0].(*mcp.TextContent).Text != "OK" {
		t.Fatalf("unexpected nil content: %+v", c)
	}
	if c := ResultToContent("hello"); len(c) != 1 || c[0].(*mcp.TextContent).Text != "hello" {
		t.Fatalf("unexpected string content: %+v", c)
	}

	imgData := base64.StdEncoding.EncodeToString([]byte("png-bytes"))
	imgBlock := ResultToContent(homebox.BinaryResponse{
		Kind:     "binary",
		Data:     imgData,
		MimeType: "image/png",
		URI:      "homebox://api/img",
	})
	if _, ok := imgBlock[0].(*mcp.ImageContent); !ok {
		t.Fatalf("expected ImageContent, got %T", imgBlock[0])
	}

	pdfData := base64.StdEncoding.EncodeToString([]byte("%PDF-1.4"))
	tcr := tools.ToolContentResult{
		Kind:  "tool-content",
		Value: map[string]any{"labelCount": 1},
		Binaries: []homebox.BinaryResponse{
			{Kind: "binary", Data: pdfData, MimeType: "application/pdf", URI: "homebox-mcp://labels/qr.pdf"},
		},
	}
	blocks := ResultToContent(tcr)
	if len(blocks) != 2 {
		t.Fatalf("expected 2 blocks, got %d", len(blocks))
	}
	if _, ok := blocks[1].(*mcp.EmbeddedResource); !ok {
		t.Fatalf("expected EmbeddedResource, got %T", blocks[1])
	}
}

func TestHTTPAuthAndInitialize(t *testing.T) {
	cfg := &config.Config{
		Readonly: true,
		MCP: config.MCPConfig{
			Transport:          "http",
			HTTPHost:           "127.0.0.1",
			HTTPPort:           8765,
			HTTPPath:           "/mcp",
			AuthToken:          "super-secret-token-1234",
			HTTPBodyLimitBytes: 1024 * 1024,
		},
	}
	handler := BuildHTTPHandler(NewEnv(cfg))

	// Bad Host header rejected on localhost bind
	req := httptest.NewRequest(http.MethodPost, "/mcp", bytes.NewBufferString(`{}`))
	req.Host = "evil.example.com"
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for bad host, got %d", rec.Code)
	}

	// Missing auth rejected
	req = httptest.NewRequest(http.MethodPost, "/mcp", bytes.NewBufferString(`{}`))
	req.Host = "127.0.0.1:8765"
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 without auth, got %d", rec.Code)
	}

	// Valid initialize request succeeds with JSON response
	initBody := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"test","version":"1.0"}}}`
	req = httptest.NewRequest(http.MethodPost, "/mcp", bytes.NewBufferString(initBody))
	req.Host = "127.0.0.1:8765"
	req.Header.Set("Authorization", "Bearer super-secret-token-1234")
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on initialize, got %d: %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "homebox-mcp") {
		t.Fatalf("expected server name in initialize response, got: %s", rec.Body.String())
	}
	if sid := rec.Header().Get("Mcp-Session-Id"); sid != "" {
		t.Fatalf("expected stateless server not to set Mcp-Session-Id, got %q", sid)
	}

	// Follow-up request with a stale/unknown Mcp-Session-Id succeeds (does not 404).
	listBody := `{"jsonrpc":"2.0","id":2,"method":"tools/list","params":{}}`
	req = httptest.NewRequest(http.MethodPost, "/mcp", bytes.NewBufferString(listBody))
	req.Host = "127.0.0.1:8765"
	req.Header.Set("Authorization", "Bearer super-secret-token-1234")
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	req.Header.Set("Mcp-Session-Id", "stale-session-from-before-restart")
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for tools/list with stale Mcp-Session-Id, got %d: %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"tools"`) {
		t.Fatalf("expected tools list in response, got: %s", rec.Body.String())
	}

	// Follow-up request without Mcp-Session-Id also succeeds.
	req = httptest.NewRequest(http.MethodPost, "/mcp", bytes.NewBufferString(listBody))
	req.Host = "127.0.0.1:8765"
	req.Header.Set("Authorization", "Bearer super-secret-token-1234")
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for tools/list without Mcp-Session-Id, got %d: %s", rec.Code, rec.Body.String())
	}

	// GET and DELETE return 405 Method Not Allowed with Allow: POST in stateless mode.
	for _, method := range []string{http.MethodGet, http.MethodDelete} {
		req = httptest.NewRequest(method, "/mcp", nil)
		req.Host = "127.0.0.1:8765"
		req.Header.Set("Authorization", "Bearer super-secret-token-1234")
		req.Header.Set("Accept", "text/event-stream")
		rec = httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusMethodNotAllowed {
			t.Fatalf("expected 405 for %s in stateless mode, got %d", method, rec.Code)
		}
		if allow := rec.Header().Get("Allow"); allow != "POST" {
			t.Fatalf("expected Allow: POST for %s, got %q", method, allow)
		}
	}
}

func TestStatusRecorderUnwrapSupportsFlush(t *testing.T) {
	inner := httptest.NewRecorder()
	rec := &statusRecorder{ResponseWriter: inner, status: http.StatusOK}
	if err := http.NewResponseController(rec).Flush(); err != nil {
		t.Fatalf("expected Flush via ResponseController to succeed, got: %v", err)
	}
	if !inner.Flushed {
		t.Fatalf("expected underlying ResponseWriter to be flushed")
	}
}

func TestHTTPRequestLoggingAllEndpointsSafe(t *testing.T) {
	var buf bytes.Buffer
	logger.SetOutput(&buf)
	defer logger.SetOutput(os.Stderr)

	publicURL, _ := url.Parse("https://hb.example.com")
	cfg := &config.Config{
		Readonly: true,
		MCP: config.MCPConfig{
			Transport:          "http",
			HTTPHost:           "127.0.0.1",
			HTTPPort:           8765,
			HTTPPath:           "/mcp",
			AuthToken:          "super-secret-token-1234",
			PublicURL:          publicURL,
			HTTPBodyLimitBytes: 1024 * 1024,
		},
	}
	handler := BuildHTTPHandler(NewEnv(cfg))

	// OAuth discovery endpoint (200)
	req := httptest.NewRequest(http.MethodGet, "/.well-known/oauth-authorization-server", nil)
	req.Host = "127.0.0.1:8765"
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on metadata endpoint, got %d", rec.Code)
	}

	// Token endpoint with invalid body (400) — must be logged without leaking secret/code.
	req = httptest.NewRequest(http.MethodPost, "/token?secret=should-not-appear", bytes.NewBufferString("grant_type=authorization_code&code=secret-code-value"))
	req.Host = "127.0.0.1:8765"
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 on /token with missing client_id, got %d", rec.Code)
	}

	// Unknown path /mcp/ (404)
	req = httptest.NewRequest(http.MethodPost, "/mcp/", bytes.NewBufferString(`{}`))
	req.Host = "127.0.0.1:8765"
	req.Header.Set("Authorization", "Bearer top-secret-bearer")
	req.Header.Set("Mcp-Session-Id", "sensitive-session-id")
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 on /mcp/, got %d", rec.Code)
	}

	// Rejected Host header (403)
	req = httptest.NewRequest(http.MethodGet, "/mcp", nil)
	req.Host = "evil.example.com"
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 on invalid host, got %d", rec.Code)
	}

	logs := buf.String()
	for _, want := range []string{
		`path="/.well-known/oauth-authorization-server" status=200`,
		`path="/token" status=401`,
		`path="/mcp/" status=404`,
		`hasAuth=true hasSessionId=true`,
		`path="/mcp" status=403`,
	} {
		if !strings.Contains(logs, want) {
			t.Fatalf("expected log line containing %q, got:\n%s", want, logs)
		}
	}
	for _, secret := range []string{
		"should-not-appear",
		"secret-code-value",
		"top-secret-bearer",
		"sensitive-session-id",
		"super-secret-token-1234",
	} {
		if strings.Contains(logs, secret) {
			t.Fatalf("log output leaked sensitive value %q:\n%s", secret, logs)
		}
	}
}
