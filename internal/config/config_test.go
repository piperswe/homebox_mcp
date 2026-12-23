package config

import (
	"testing"
)

func TestParsePublicUrl(t *testing.T) {
	cases := []struct {
		raw     string
		wantNil bool
		wantErr bool
		wantStr string
	}{
		{"", true, false, ""},
		{"   ", true, false, ""},
		{"https://mcp.example.com", false, false, "https://mcp.example.com/"},
		{"https://mcp.example.com/", false, false, "https://mcp.example.com/"},
		{"http://localhost:8765", false, false, "http://localhost:8765/"},
		{"http://127.0.0.1:8765", false, false, "http://127.0.0.1:8765/"},
		{"http://mcp.example.com", false, true, ""},
		{"https://mcp.example.com/mcp", false, true, ""},
		{"https://mcp.example.com?a=1", false, true, ""},
		{"https://mcp.example.com#frag", false, true, ""},
		{"not-a-url", false, true, ""},
	}
	for _, tc := range cases {
		u, err := ParsePublicUrl(tc.raw)
		if (err != nil) != tc.wantErr {
			t.Errorf("ParsePublicUrl(%q) err=%v wantErr=%v", tc.raw, err, tc.wantErr)
			continue
		}
		if tc.wantNil && u != nil {
			t.Errorf("ParsePublicUrl(%q) = %v want nil", tc.raw, u)
		}
		if !tc.wantNil && !tc.wantErr && (u == nil || u.String() != tc.wantStr) {
			t.Errorf("ParsePublicUrl(%q) = %v want %q", tc.raw, u, tc.wantStr)
		}
	}
}

func TestAssertOAuthConfig(t *testing.T) {
	pub, _ := ParsePublicUrl("https://mcp.example.com")
	if err := AssertOAuthConfig(MCPConfig{Transport: "stdio"}); err != nil {
		t.Fatalf("unexpected error without public URL: %v", err)
	}
	if err := AssertOAuthConfig(MCPConfig{PublicURL: pub, Transport: "stdio", AuthToken: "1234567890123456"}); err == nil {
		t.Fatal("expected error for stdio with OAuth")
	}
	if err := AssertOAuthConfig(MCPConfig{PublicURL: pub, Transport: "http", AuthToken: "short"}); err == nil {
		t.Fatal("expected error for short auth token")
	}
	if err := AssertOAuthConfig(MCPConfig{PublicURL: pub, Transport: "http", AuthToken: "1234567890123456"}); err != nil {
		t.Fatalf("unexpected error for valid OAuth config: %v", err)
	}
}

func TestFromLookupEnv(t *testing.T) {
	env := map[string]string{
		"READONLY":            "N",
		"MCP_TRANSPORT":       "http",
		"MCP_HTTP_PORT":       "9000",
		"LABEL_BRANDING_TEXT": "",
		"HOMEBOX_URL":         "http://hb:7745///",
	}
	cfg, err := FromLookupEnv(func(k string) (string, bool) {
		v, ok := env[k]
		return v, ok
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.Readonly {
		t.Fatal("expected Readonly=false")
	}
	if cfg.MCP.Transport != "http" || cfg.MCP.HTTPPort != 9000 {
		t.Fatalf("unexpected MCP config: %+v", cfg.MCP)
	}
	if cfg.LabelBrandingText != "" {
		t.Fatalf("expected empty LabelBrandingText, got %q", cfg.LabelBrandingText)
	}
	if cfg.Homebox.URL != "http://hb:7745" || cfg.Homebox.WebURL != "http://hb:7745" {
		t.Fatalf("unexpected URLs: %+v", cfg.Homebox)
	}
}
