package mcpserver

import (
	"bytes"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/piperswe/homebox_mcp/internal/config"
	"github.com/piperswe/homebox_mcp/internal/homebox"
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
}
