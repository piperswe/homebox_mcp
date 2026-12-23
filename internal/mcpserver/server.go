package mcpserver

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/piperswe/homebox_mcp/internal/auth"
	"github.com/piperswe/homebox_mcp/internal/config"
	"github.com/piperswe/homebox_mcp/internal/homebox"
	"github.com/piperswe/homebox_mcp/internal/logger"
	"github.com/piperswe/homebox_mcp/internal/tools"
)

const (
	ServerName    = "homebox-mcp"
	ServerVersion = "0.1.0"
)

// ResultToContent converts a tool handler return value into MCP content blocks.
func ResultToContent(result any) []mcp.Content {
	if result == nil {
		return []mcp.Content{&mcp.TextContent{Text: "OK"}}
	}
	if s, ok := result.(string); ok {
		return []mcp.Content{&mcp.TextContent{Text: s}}
	}
	if tcr, ok := result.(tools.ToolContentResult); ok {
		return toolContentToBlocks(tcr)
	}
	if tcr, ok := result.(*tools.ToolContentResult); ok && tcr != nil {
		return toolContentToBlocks(*tcr)
	}
	if bin, ok := result.(homebox.BinaryResponse); ok {
		return binaryToBlocks(bin)
	}
	if bin, ok := result.(*homebox.BinaryResponse); ok && bin != nil {
		return binaryToBlocks(*bin)
	}
	b, err := json.MarshalIndent(result, "", "  ")
	if err != nil {
		return []mcp.Content{&mcp.TextContent{Text: fmt.Sprint(result)}}
	}
	return []mcp.Content{&mcp.TextContent{Text: string(b)}}
}

func toolContentToBlocks(tcr tools.ToolContentResult) []mcp.Content {
	b, err := json.MarshalIndent(tcr.Value, "", "  ")
	text := string(b)
	if err != nil {
		text = fmt.Sprint(tcr.Value)
	}
	blocks := make([]mcp.Content, 0, 1+len(tcr.Binaries))
	blocks = append(blocks, &mcp.TextContent{Text: text})
	for _, bin := range tcr.Binaries {
		blocks = append(blocks, binaryToBlocks(bin)...)
	}
	return blocks
}

func binaryToBlocks(bin homebox.BinaryResponse) []mcp.Content {
	raw, _ := base64.StdEncoding.DecodeString(bin.Data)
	if strings.HasPrefix(bin.MimeType, "image/") {
		return []mcp.Content{&mcp.ImageContent{
			Data:     raw,
			MIMEType: bin.MimeType,
		}}
	}
	return []mcp.Content{&mcp.EmbeddedResource{
		Resource: &mcp.ResourceContents{
			URI:      bin.URI,
			MIMEType: bin.MimeType,
			Blob:     raw,
		},
	}}
}

// BuildServer creates an MCP server instance registered with all active tools.
func BuildServer(env *tools.Env) *mcp.Server {
	server := mcp.NewServer(&mcp.Implementation{
		Name:    ServerName,
		Version: ServerVersion,
	}, nil)

	for _, t := range tools.ActiveTools(env) {
		tool := t
		desc := tool.Description
		if tool.Write {
			desc = "[write] " + desc
		}
		server.AddTool(&mcp.Tool{
			Name:        tool.Name,
			Title:       tool.Name,
			Description: desc,
			InputSchema: tool.InputSchema,
		}, func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			started := time.Now()
			logger.LogActivity("tool call started", map[string]any{"tool": tool.Name, "write": tool.Write})

			args := make(map[string]any)
			if req != nil && req.Params != nil && len(req.Params.Arguments) > 0 {
				if err := json.Unmarshal(req.Params.Arguments, &args); err != nil {
					msg := fmt.Sprintf("invalid arguments: %v", err)
					logger.LogActivity("tool call failed", map[string]any{
						"tool":       tool.Name,
						"durationMs": time.Since(started).Milliseconds(),
						"error":      msg,
					})
					return &mcp.CallToolResult{
						Content: []mcp.Content{&mcp.TextContent{Text: "Error: " + msg}},
						IsError: true,
					}, nil
				}
			}

			result, err := tool.Handler(ctx, args)
			if err != nil {
				msg := err.Error()
				logger.LogActivity("tool call failed", map[string]any{
					"tool":       tool.Name,
					"durationMs": time.Since(started).Milliseconds(),
					"error":      msg,
				})
				return &mcp.CallToolResult{
					Content: []mcp.Content{&mcp.TextContent{Text: "Error: " + msg}},
					IsError: true,
				}, nil
			}

			logger.LogActivity("tool call completed", map[string]any{
				"tool":       tool.Name,
				"durationMs": time.Since(started).Milliseconds(),
			})
			return &mcp.CallToolResult{
				Content: ResultToContent(result),
			}, nil
		})
	}

	return server
}

// NewEnv initializes shared runtime dependencies for tool handlers.
func NewEnv(cfg *config.Config) *tools.Env {
	return &tools.Env{
		Config:      cfg,
		Homebox:     homebox.NewClient(cfg),
		EntityTypes: &homebox.EntityTypesCache{},
	}
}

// Run starts the MCP server on the configured transport (stdio or http).
func Run(ctx context.Context, cfg *config.Config) error {
	if err := config.AssertOAuthConfig(cfg.MCP); err != nil {
		return err
	}
	env := NewEnv(cfg)

	if cfg.MCP.Transport == "http" {
		return runHTTP(ctx, env)
	}

	server := BuildServer(env)
	logger.LogActivity("MCP server ready", map[string]any{
		"transport": "stdio",
		"tools":     len(tools.ActiveTools(env)),
		"readonly":  cfg.Readonly,
	})
	return server.Run(ctx, &mcp.StdioTransport{})
}

func isLocalhostBind(host string) bool {
	return host == "127.0.0.1" || host == "localhost" || host == "::1"
}

func hostHeaderMiddleware(allowedHosts []string, next http.Handler) http.Handler {
	allowed := make(map[string]bool, len(allowedHosts))
	for _, h := range allowedHosts {
		allowed[strings.ToLower(h)] = true
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host := r.Host
		if h, _, err := net.SplitHostPort(host); err == nil {
			host = h
		}
		if !allowed[strings.ToLower(strings.Trim(host, "[]"))] {
			http.Error(w, "Invalid Host header", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// BuildHTTPHandler constructs the full HTTP mux (Streamable HTTP MCP endpoint,
// auth middleware, failure rate limiter, and optional OAuth routes).
func BuildHTTPHandler(env *tools.Env) http.Handler {
	cfg := env.Config
	mcpCfg := cfg.MCP

	if mcpCfg.AuthToken == "" {
		fmt.Fprintln(os.Stderr,
			"homebox-mcp: WARNING MCP_AUTH_TOKEN is not set. This MCP HTTP endpoint has "+
				"no authentication — anyone who can reach it can drive every tool this "+
				"server exposes (Homebox reads, and writes unless READONLY=Y). Set "+
				"MCP_AUTH_TOKEN unless the network path here is otherwise fully trusted.")
	}

	mux := http.NewServeMux()

	var oauthProvider *auth.Provider
	var oauthChallenge string
	if mcpCfg.PublicURL != nil {
		resourceURL, _ := url.Parse(strings.TrimRight(mcpCfg.PublicURL.String(), "/") + mcpCfg.HTTPPath)
		oauthProvider = auth.NewProvider(mcpCfg.AuthToken, resourceURL)
		auth.MountRoutes(mux, mcpCfg.PublicURL, resourceURL, ServerName, oauthProvider)
		oauthChallenge = fmt.Sprintf(`resource_metadata="%s"`, auth.ProtectedResourceMetadataURL(resourceURL))
	}

	isAuthorized := func(provided string) bool {
		if mcpCfg.AuthToken == "" {
			return true
		}
		if auth.SafeEqual(provided, "Bearer "+mcpCfg.AuthToken) {
			return true
		}
		if oauthProvider != nil {
			if tok := auth.ExtractBearerToken(provided); tok != "" {
				if _, err := oauthProvider.VerifyAccessToken(tok); err == nil {
					return true
				}
			}
		}
		return false
	}

	failureLimiter := auth.NewFailureLimiter(100, 15*time.Minute)

	mcpHandler := mcp.NewStreamableHTTPHandler(func(_ *http.Request) *mcp.Server {
		return BuildServer(env)
	}, &mcp.StreamableHTTPOptions{
		Stateless:                  true,
		JSONResponse:               true,
		MaxRequestBodyBytes:        mcpCfg.HTTPBodyLimitBytes,
		DisableLocalhostProtection: true,
	})

	protectedMCP := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		provided := r.Header.Get("Authorization")
		if !isAuthorized(provided) {
			if failureLimiter.Blocked() {
				logger.LogActivity("MCP request blocked", map[string]any{
					"method": r.Method,
					"path":   mcpCfg.HTTPPath,
					"status": http.StatusTooManyRequests,
				})
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusTooManyRequests)
				_ = json.NewEncoder(w).Encode(map[string]string{"error": "too_many_requests"})
				return
			}
			failureLimiter.RecordFailure()
			logger.LogActivity("MCP request rejected", map[string]any{
				"method": r.Method,
				"path":   mcpCfg.HTTPPath,
				"status": http.StatusUnauthorized,
			})
			if oauthChallenge != "" {
				errPart := ""
				if provided != "" {
					errPart = `error="invalid_token", `
				}
				w.Header().Set("WWW-Authenticate", "Bearer "+errPart+oauthChallenge)
			}
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUnauthorized)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": "unauthorized"})
			return
		}

		started := time.Now()
		logger.LogActivity("MCP request received", map[string]any{"method": r.Method, "path": mcpCfg.HTTPPath})
		rw := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		mcpHandler.ServeHTTP(rw, r)
		logger.LogActivity("MCP request completed", map[string]any{
			"method":     r.Method,
			"path":       mcpCfg.HTTPPath,
			"status":     rw.status,
			"durationMs": time.Since(started).Milliseconds(),
		})
	})

	mux.Handle(mcpCfg.HTTPPath, protectedMCP)

	var handler http.Handler = mux
	if isLocalhostBind(mcpCfg.HTTPHost) {
		allowed := []string{"localhost", "127.0.0.1", "::1"}
		if mcpCfg.PublicURL != nil {
			allowed = append(allowed, mcpCfg.PublicURL.Hostname())
		}
		handler = hostHeaderMiddleware(allowed, handler)
	} else if mcpCfg.HTTPHost == "0.0.0.0" || mcpCfg.HTTPHost == "::" {
		fmt.Fprintf(os.Stderr,
			"Warning: Server is binding to %s without DNS rebinding protection. "+
				"Consider using the allowedHosts option to restrict allowed hosts, "+
				"or use authentication to protect your server.\n", mcpCfg.HTTPHost)
	}

	return requestLoggingMiddleware(handler)
}

func requestLoggingMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		started := time.Now()
		rw := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rw, r)
		logger.LogActivity("HTTP request", map[string]any{
			"method":       r.Method,
			"path":         r.URL.Path,
			"status":       rw.status,
			"durationMs":   time.Since(started).Milliseconds(),
			"hasAuth":      r.Header.Get("Authorization") != "",
			"hasSessionId": r.Header.Get("Mcp-Session-Id") != "",
		})
	})
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(code int) {
	r.status = code
	r.ResponseWriter.WriteHeader(code)
}

func (r *statusRecorder) Unwrap() http.ResponseWriter {
	return r.ResponseWriter
}

func runHTTP(ctx context.Context, env *tools.Env) error {
	mcpCfg := env.Config.MCP
	addr := net.JoinHostPort(mcpCfg.HTTPHost, fmt.Sprintf("%d", mcpCfg.HTTPPort))
	srv := &http.Server{
		Addr:              addr,
		Handler:           BuildHTTPHandler(env),
		ReadHeaderTimeout: 10 * time.Second,
	}

	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}

	authState := "off"
	if mcpCfg.AuthToken != "" {
		authState = "on"
	}
	oauthState := "off"
	if mcpCfg.PublicURL != nil {
		oauthState = "on"
	}
	logger.LogActivity("MCP server ready", map[string]any{
		"transport": "http",
		"address":   addr + mcpCfg.HTTPPath,
		"tools":     len(tools.ActiveTools(env)),
		"readonly":  env.Config.Readonly,
		"auth":      authState,
		"oauth":     oauthState,
	})

	errCh := make(chan error, 1)
	go func() {
		if err := srv.Serve(ln); err != nil && err != http.ErrServerClosed {
			errCh <- err
		}
		close(errCh)
	}()

	select {
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		return srv.Shutdown(shutdownCtx)
	case err := <-errCh:
		return err
	}
}
