package homebox

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/piperswe/homebox_mcp/internal/config"
	"github.com/piperswe/homebox_mcp/internal/logger"
)

// APIError represents a non-2xx HTTP response from the Homebox API.
type APIError struct {
	Status  int
	Path    string
	Body    any
	Message string
}

func (e *APIError) Error() string {
	return e.Message
}

func newAPIError(status int, path string, body any) *APIError {
	return &APIError{
		Status:  status,
		Path:    path,
		Body:    body,
		Message: fmt.Sprintf("Homebox API error %d on %s: %s", status, path, describeBody(body)),
	}
}

func describeBody(body any) string {
	var s string
	if str, ok := body.(string); ok {
		s = str
	} else if b, err := json.Marshal(body); err == nil {
		s = string(b)
	} else {
		s = fmt.Sprint(body)
	}
	if len(s) > 500 {
		return s[:500]
	}
	return s
}

var (
	entityIDPathRe   = regexp.MustCompile(`^/v1/entities/([^/]+)`)
	invalidRouteRe   = regexp.MustCompile(`(?i)invalid route key`)
	bearerPrefixRe   = regexp.MustCompile(`(?i)^Bearer\s+`)
)

func looksLikeUnknownEntityID(status int, body any) bool {
	if status == http.StatusNotFound {
		return true
	}
	if status != http.StatusBadRequest {
		return false
	}
	var msg string
	if s, ok := body.(string); ok {
		msg = s
	} else if b, err := json.Marshal(body); err == nil {
		msg = string(b)
	}
	return invalidRouteRe.MatchString(msg)
}

// BinaryResponse represents a binary API response exposed as native MCP content.
type BinaryResponse struct {
	Kind     string `json:"kind"`
	Data     string `json:"data"`
	MimeType string `json:"mimeType"`
	URI      string `json:"uri"`
}

// RequestOptions configures a single Homebox HTTP request.
type RequestOptions struct {
	Query     url.Values
	Body      any
	Multipart map[string]MultipartPart
	Raw       bool
	Binary    bool
}

// MultipartPart represents either a text field or a file upload in multipart/form-data.
type MultipartPart struct {
	Value    string
	FileName string
	Data     []byte
	IsFile   bool
}

type storedToken struct {
	token     string
	expiresAt time.Time
}

// Client is a thin thread-safe client over the Homebox v1 REST API.
type Client struct {
	cfg        *config.Config
	httpClient *http.Client

	mu    sync.Mutex
	token *storedToken
}

// NewClient constructs a new Homebox API client.
func NewClient(cfg *config.Config) *Client {
	return &Client{
		cfg: cfg,
		httpClient: &http.Client{
			Timeout: 60 * time.Second,
		},
	}
}

func (c *Client) baseURL() string {
	return strings.TrimRight(c.cfg.Homebox.URL, "/")
}

func (c *Client) getToken(ctx context.Context, forceRefresh bool) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if !forceRefresh && c.token != nil && time.Until(c.token.expiresAt) > 30*time.Second {
		return c.token.token, nil
	}

	tok, err := c.login(ctx)
	if err != nil {
		return "", err
	}
	c.token = tok
	return tok.token, nil
}

func (c *Client) clearToken() {
	c.mu.Lock()
	c.token = nil
	c.mu.Unlock()
}

func (c *Client) login(ctx context.Context) (*storedToken, error) {
	if err := c.cfg.AssertHomeboxConfigured(); err != nil {
		return nil, err
	}
	started := time.Now()
	logger.LogActivity("Homebox authentication started", map[string]any{"homebox": c.baseURL()})

	payload, err := json.Marshal(map[string]any{
		"username":     c.cfg.Homebox.Username,
		"password":     c.cfg.Homebox.Password,
		"stayLoggedIn": true,
	})
	if err != nil {
		return nil, err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL()+"/api/v1/users/login", bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")

	res, err := c.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()

	bodyBytes, _ := io.ReadAll(res.Body)
	var data map[string]any
	_ = json.Unmarshal(bodyBytes, &data)
	if data == nil {
		data = map[string]any{}
	}

	if res.StatusCode < 200 || res.StatusCode >= 300 {
		logger.LogActivity("Homebox authentication failed", map[string]any{
			"status":     res.StatusCode,
			"durationMs": time.Since(started).Milliseconds(),
		})
		return nil, newAPIError(res.StatusCode, "/v1/users/login", data)
	}

	// Homebox may prefix the returned token with "Bearer "; strip it so we always add exactly one.
	rawToken, _ := data["token"].(string)
	rawToken = strings.TrimSpace(bearerPrefixRe.ReplaceAllString(rawToken, ""))
	if rawToken == "" {
		return nil, fmt.Errorf("Homebox login returned HTTP %d but no usable token in the response body: %s", res.StatusCode, describeBody(data))
	}

	expiresAt := time.Now().Add(12 * time.Hour)
	if expStr, ok := data["expiresAt"].(string); ok && expStr != "" {
		if parsed, ok := parseFlexibleDate(expStr); ok {
			expiresAt = parsed
		}
	}

	logger.LogActivity("Homebox authentication completed", map[string]any{
		"status":     res.StatusCode,
		"durationMs": time.Since(started).Milliseconds(),
	})
	return &storedToken{token: rawToken, expiresAt: expiresAt}, nil
}

func (c *Client) enrichUnknownEntityIDError(ctx context.Context, err *APIError) *APIError {
	m := entityIDPathRe.FindStringSubmatch(err.Path)
	if len(m) < 2 || !looksLikeUnknownEntityID(err.Status, err.Body) {
		return err
	}
	badID := m[1]

	raw, fetchErr := c.Get(ctx, "/v1/entities", nil)
	if fetchErr != nil {
		return err
	}
	var rawItems []any
	switch v := raw.(type) {
	case []any:
		rawItems = v
	case map[string]any:
		rawItems, _ = v["items"].([]any)
	}

	candidates := make([]IdCandidate, 0, len(rawItems))
	for _, ri := range rawItems {
		item, ok := ri.(map[string]any)
		if !ok {
			continue
		}
		id, ok := item["id"].(string)
		if !ok || id == "" {
			continue
		}
		name, _ := item["name"].(string)
		candidates = append(candidates, IdCandidate{ID: id, Name: name})
	}

	suggestion := FindClosestId(badID, candidates)
	if suggestion == nil {
		return err
	}
	label := fmt.Sprintf("%q", suggestion.ID)
	if suggestion.Name != "" {
		label = fmt.Sprintf("%q (%q)", suggestion.ID, suggestion.Name)
	}
	err.Message += fmt.Sprintf(` -- no entity with id %q exists. Did you mean %s? Use the exact id from items_list/items_get, character-for-character; don't retype it from memory.`, badID, label)
	return err
}

func (c *Client) buildURL(path string, query url.Values) string {
	full := c.baseURL() + "/api" + path
	if len(query) > 0 {
		full += "?" + query.Encode()
	}
	return full
}

// Request executes an authenticated request against the Homebox API.
func (c *Client) Request(ctx context.Context, method, path string, opts RequestOptions) (any, error) {
	return c.attempt(ctx, method, path, opts, true)
}

func (c *Client) attempt(ctx context.Context, method, path string, opts RequestOptions, retryOnAuth bool) (any, error) {
	token, err := c.getToken(ctx, false)
	if err != nil {
		return nil, err
	}

	var bodyReader io.Reader
	var contentType string

	if opts.Multipart != nil {
		var buf bytes.Buffer
		w := multipart.NewWriter(&buf)
		for key, part := range opts.Multipart {
			if part.IsFile {
				fw, err := w.CreateFormFile(key, part.FileName)
				if err != nil {
					return nil, err
				}
				if _, err := fw.Write(part.Data); err != nil {
					return nil, err
				}
			} else {
				if err := w.WriteField(key, part.Value); err != nil {
					return nil, err
				}
			}
		}
		if err := w.Close(); err != nil {
			return nil, err
		}
		bodyReader = &buf
		contentType = w.FormDataContentType()
	} else if opts.Body != nil {
		b, err := json.Marshal(opts.Body)
		if err != nil {
			return nil, err
		}
		bodyReader = bytes.NewReader(b)
		contentType = "application/json"
	}

	req, err := http.NewRequestWithContext(ctx, method, c.buildURL(path, opts.Query), bodyReader)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}

	started := time.Now()
	logger.LogActivity("Homebox API request started", map[string]any{"method": method, "path": path})

	res, err := c.httpClient.Do(req)
	if err != nil {
		logger.LogActivity("Homebox API request failed", map[string]any{
			"method":     method,
			"path":       path,
			"durationMs": time.Since(started).Milliseconds(),
			"error":      err.Error(),
		})
		return nil, err
	}
	defer res.Body.Close()

	logger.LogActivity("Homebox API request completed", map[string]any{
		"method":     method,
		"path":       path,
		"status":     res.StatusCode,
		"durationMs": time.Since(started).Milliseconds(),
	})

	if res.StatusCode == http.StatusUnauthorized && retryOnAuth {
		logger.LogActivity("Homebox token rejected; refreshing and retrying", map[string]any{"method": method, "path": path})
		c.clearToken()
		return c.attempt(ctx, method, path, opts, false)
	}

	if res.StatusCode == http.StatusNoContent {
		return nil, nil
	}

	dataBytes, err := io.ReadAll(res.Body)
	if err != nil {
		return nil, err
	}

	if opts.Raw {
		text := string(dataBytes)
		if res.StatusCode < 200 || res.StatusCode >= 300 {
			return nil, c.enrichUnknownEntityIDError(ctx, newAPIError(res.StatusCode, path, text))
		}
		return text, nil
	}

	if opts.Binary {
		if res.StatusCode < 200 || res.StatusCode >= 300 {
			return nil, c.enrichUnknownEntityIDError(ctx, newAPIError(res.StatusCode, path, string(dataBytes)))
		}
		mimeType := strings.TrimSpace(strings.SplitN(res.Header.Get("Content-Type"), ";", 2)[0])
		if mimeType == "" {
			mimeType = "application/octet-stream"
		}
		return BinaryResponse{
			Kind:     "binary",
			Data:     base64.StdEncoding.EncodeToString(dataBytes),
			MimeType: mimeType,
			URI:      "homebox://api" + path,
		}, nil
	}

	respCT := res.Header.Get("Content-Type")
	var parsed any
	if strings.Contains(respCT, "application/json") {
		if len(bytes.TrimSpace(dataBytes)) > 0 {
			if err := json.Unmarshal(dataBytes, &parsed); err != nil {
				parsed = nil
			}
		}
	} else {
		parsed = string(dataBytes)
	}

	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return nil, c.enrichUnknownEntityIDError(ctx, newAPIError(res.StatusCode, path, parsed))
	}
	return parsed, nil
}

func (c *Client) Get(ctx context.Context, path string, query url.Values) (any, error) {
	return c.Request(ctx, http.MethodGet, path, RequestOptions{Query: query})
}

func (c *Client) GetJSON(ctx context.Context, path string, query url.Values, out any) error {
	val, err := c.Get(ctx, path, query)
	if err != nil {
		return err
	}
	b, err := json.Marshal(val)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, out)
}

func (c *Client) Post(ctx context.Context, path string, body any, query url.Values) (any, error) {
	return c.Request(ctx, http.MethodPost, path, RequestOptions{Body: body, Query: query})
}

func (c *Client) Put(ctx context.Context, path string, body any, query url.Values) (any, error) {
	return c.Request(ctx, http.MethodPut, path, RequestOptions{Body: body, Query: query})
}

func (c *Client) Patch(ctx context.Context, path string, body any, query url.Values) (any, error) {
	return c.Request(ctx, http.MethodPatch, path, RequestOptions{Body: body, Query: query})
}

func (c *Client) Delete(ctx context.Context, path string, query url.Values) (any, error) {
	return c.Request(ctx, http.MethodDelete, path, RequestOptions{Query: query})
}

// IsNotFound reports whether err is a Homebox 404 APIError.
func IsNotFound(err error) bool {
	var apiErr *APIError
	return errors.As(err, &apiErr) && apiErr.Status == http.StatusNotFound
}
