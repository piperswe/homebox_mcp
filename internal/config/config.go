package config

import (
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"

	"github.com/joho/godotenv"
)

const (
	DefaultHomeboxURL        = "http://localhost:7745"
	DefaultLabelBrandingText = "luisriverag"
	DefaultMaxBulkActions    = 500
	DefaultHTTPHost          = "0.0.0.0"
	DefaultHTTPPort          = 8765
	DefaultHTTPPath          = "/mcp"
	DefaultHTTPBodyLimit     = 10 * 1024 * 1024
	MinOAuthTokenLength      = 16
)

// HomeboxConfig holds connection settings for the Homebox REST API and web UI.
type HomeboxConfig struct {
	URL      string
	WebURL   string
	Username string
	Password string
}

// MCPConfig holds transport and HTTP/OAuth settings for the MCP server.
type MCPConfig struct {
	Transport          string
	HTTPHost           string
	HTTPPort           int
	HTTPPath           string
	AuthToken          string
	PublicURL          *url.URL
	HTTPBodyLimitBytes int64
}

// Config is the full runtime configuration loaded from the environment.
type Config struct {
	Readonly           bool
	Homebox            HomeboxConfig
	LabelBrandingText  string
	MaxBulkActionItems int
	MCP                MCPConfig
}

// Load loads .env (if present, without overriding existing env vars) and parses
// all runtime configuration from environment variables.
func Load() (*Config, error) {
	_ = godotenv.Load()
	return FromLookupEnv(os.LookupEnv)
}

// FromGetenv parses configuration using the supplied lookup function.
func FromGetenv(getenv func(string) string) (*Config, error) {
	return FromLookupEnv(func(key string) (string, bool) {
		v := getenv(key)
		return v, v != ""
	})
}

// FromLookupEnv parses configuration using a lookup function that distinguishes
// unset variables from explicitly empty ones.
func FromLookupEnv(lookup func(string) (string, bool)) (*Config, error) {
	getenv := func(key string) string {
		v, _ := lookup(key)
		return v
	}
	readonly, err := parseBoolYN(getenv, "READONLY", "Y")
	if err != nil {
		return nil, err
	}

	transport, err := parseTransport(getenv, "MCP_TRANSPORT", "stdio")
	if err != nil {
		return nil, err
	}

	httpPort, err := parsePort(getenv, "MCP_HTTP_PORT", DefaultHTTPPort)
	if err != nil {
		return nil, err
	}

	maxBulk, err := parsePositiveInt(getenv, "MAX_BULK_ACTION_ITEMS", DefaultMaxBulkActions)
	if err != nil {
		return nil, err
	}

	bodyLimit, err := parsePositiveInt(getenv, "MCP_HTTP_BODY_LIMIT_BYTES", DefaultHTTPBodyLimit)
	if err != nil {
		return nil, err
	}

	publicURL, err := ParsePublicUrl(getenv("MCP_PUBLIC_URL"))
	if err != nil {
		return nil, err
	}

	hbURL := getenv("HOMEBOX_URL")
	if hbURL == "" {
		hbURL = DefaultHomeboxURL
	}
	hbURL = strings.TrimRight(hbURL, "/")

	hbWebURL := getenv("HOMEBOX_WEB_URL")
	if hbWebURL == "" {
		hbWebURL = hbURL
	}
	hbWebURL = strings.TrimRight(hbWebURL, "/")

	// Distinguish unset from explicitly empty for LABEL_BRANDING_TEXT.
	branding := DefaultLabelBrandingText
	if raw, ok := lookup("LABEL_BRANDING_TEXT"); ok {
		branding = strings.TrimSpace(raw)
	}

	httpHost := getenv("MCP_HTTP_HOST")
	if httpHost == "" {
		httpHost = DefaultHTTPHost
	}

	httpPath := getenv("MCP_HTTP_PATH")
	if httpPath == "" {
		httpPath = DefaultHTTPPath
	}

	return &Config{
		Readonly: readonly,
		Homebox: HomeboxConfig{
			URL:      hbURL,
			WebURL:   hbWebURL,
			Username: getenv("HOMEBOX_USERNAME"),
			Password: getenv("HOMEBOX_PASSWORD"),
		},
		LabelBrandingText:  branding,
		MaxBulkActionItems: maxBulk,
		MCP: MCPConfig{
			Transport:          transport,
			HTTPHost:           httpHost,
			HTTPPort:           httpPort,
			HTTPPath:           httpPath,
			AuthToken:          getenv("MCP_AUTH_TOKEN"),
			PublicURL:          publicURL,
			HTTPBodyLimitBytes: int64(bodyLimit),
		},
	}, nil
}

// ParsePublicUrl validates MCP_PUBLIC_URL: an HTTPS origin (or HTTP localhost /
// 127.0.0.1 for development) with no path, query, or fragment.
func ParsePublicUrl(raw string) (*url.URL, error) {
	value := strings.TrimSpace(raw)
	if value == "" {
		return nil, nil
	}
	fail := func() (*url.URL, error) {
		return nil, fmt.Errorf(
			"Environment variable MCP_PUBLIC_URL must be an HTTPS origin with no path, e.g. https://mcp.example.com, got: %s",
			value,
		)
	}
	u, err := url.Parse(value)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return fail()
	}
	hostname := u.Hostname()
	local := u.Scheme == "http" && (hostname == "localhost" || hostname == "127.0.0.1")
	if u.Scheme != "https" && !local {
		return fail()
	}
	origin := u.Scheme + "://" + u.Host
	if u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") || (value != origin && value != origin+"/") {
		return fail()
	}
	return &url.URL{Scheme: u.Scheme, Host: u.Host, Path: "/"}, nil
}

// AssertOAuthConfig validates OAuth-related MCP settings.
func AssertOAuthConfig(mcp MCPConfig) error {
	if mcp.PublicURL == nil {
		return nil
	}
	if mcp.Transport != "http" {
		return fmt.Errorf("MCP_PUBLIC_URL (OAuth) requires MCP_TRANSPORT=http.")
	}
	if len(mcp.AuthToken) < MinOAuthTokenLength {
		return fmt.Errorf("MCP_PUBLIC_URL (OAuth) requires MCP_AUTH_TOKEN of at least %d characters.", MinOAuthTokenLength)
	}
	return nil
}

// AssertHomeboxConfigured ensures Homebox credentials are set.
func (c *Config) AssertHomeboxConfigured() error {
	if c.Homebox.Username == "" || c.Homebox.Password == "" {
		return fmt.Errorf("HOMEBOX_USERNAME and HOMEBOX_PASSWORD must be set in the environment (see .env.example).")
	}
	return nil
}

func parseBoolYN(getenv func(string) string, name, fallback string) (bool, error) {
	raw := getenv(name)
	if raw == "" {
		raw = fallback
	}
	norm := strings.ToUpper(strings.TrimSpace(raw))
	switch norm {
	case "Y", "YES", "TRUE", "1":
		return true, nil
	case "N", "NO", "FALSE", "0":
		return false, nil
	default:
		return false, fmt.Errorf("Environment variable %s must be Y or N, got: %s", name, norm)
	}
}

func parseTransport(getenv func(string) string, name, fallback string) (string, error) {
	raw := getenv(name)
	if raw == "" {
		raw = fallback
	}
	norm := strings.ToLower(strings.TrimSpace(raw))
	if norm == "stdio" || norm == "http" {
		return norm, nil
	}
	return "", fmt.Errorf(`Environment variable %s must be "stdio" or "http", got: %s`, name, norm)
}

func parsePort(getenv func(string) string, name string, fallback int) (int, error) {
	raw := strings.TrimSpace(getenv(name))
	if raw == "" {
		return fallback, nil
	}
	port, err := strconv.Atoi(raw)
	if err != nil || port < 1 || port > 65535 || strconv.Itoa(port) != raw {
		return 0, fmt.Errorf("Environment variable %s must be a port number (1-65535), got: %s", name, raw)
	}
	return port, nil
}

func parsePositiveInt(getenv func(string) string, name string, fallback int) (int, error) {
	raw := strings.TrimSpace(getenv(name))
	if raw == "" {
		return fallback, nil
	}
	value, err := strconv.Atoi(raw)
	if err != nil || value < 1 || strconv.Itoa(value) != raw {
		return 0, fmt.Errorf("Environment variable %s must be a positive integer, got: %s", name, raw)
	}
	return value, nil
}
