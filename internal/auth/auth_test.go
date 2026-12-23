package auth

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
)

func TestSafeEqualAndTokens(t *testing.T) {
	if !SafeEqual("secret", "secret") {
		t.Fatal("expected equal")
	}
	if SafeEqual("secret", "secre") || SafeEqual("secret", "secrex") {
		t.Fatal("expected not equal")
	}

	key := []byte("0123456789abcdef0123456789abcdef")
	ttl := int64(60)
	tok := Sign(TokenAccess, map[string]any{"client": "c1", "resource": "https://mcp.example.com/mcp"}, key, &ttl)
	data, ok := Verify(TokenAccess, tok, key)
	if !ok || data["client"] != "c1" {
		t.Fatalf("expected valid token, got ok=%v data=%v", ok, data)
	}
	if _, ok := Verify(TokenRefresh, tok, key); ok {
		t.Fatal("expected wrong token type to fail")
	}
	if _, ok := Verify(TokenAccess, tok+"x", key); ok {
		t.Fatal("expected tampered token to fail")
	}
	expiredTTL := int64(-1)
	expired := Sign(TokenAccess, map[string]any{"client": "c1"}, key, &expiredTTL)
	if _, ok := Verify(TokenAccess, expired, key); ok {
		t.Fatal("expected expired token to fail")
	}
}

func TestOAuthEndToEndFlow(t *testing.T) {
	issuer, _ := url.Parse("https://mcp.example.com/")
	resource, _ := url.Parse("https://mcp.example.com/mcp")
	secret := "test-oauth-secret-123456"
	provider := NewProvider(secret, resource)

	mux := http.NewServeMux()
	MountRoutes(mux, issuer, resource, "homebox-mcp", provider)

	// 1. Metadata discovery
	req := httptest.NewRequest(http.MethodGet, "/.well-known/oauth-authorization-server", nil)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("metadata status %d", rec.Code)
	}

	// 2. Dynamic client registration
	regBody := `{"redirect_uris":["https://client.example.com/cb"],"client_name":"Test Client"}`
	req = httptest.NewRequest(http.MethodPost, "/register", strings.NewReader(regBody))
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("register status %d: %s", rec.Code, rec.Body.String())
	}
	var client ClientInfo
	if err := json.Unmarshal(rec.Body.Bytes(), &client); err != nil {
		t.Fatalf("decode client: %v", err)
	}

	// 3. PKCE S256
	verifier := "test-verifier-string-abcdefghijklmnopqrstuvwxyz"
	sum := sha256.Sum256([]byte(verifier))
	challenge := base64.RawURLEncoding.EncodeToString(sum[:])

	// 4. GET /authorize
	authURL := "/authorize?response_type=code&client_id=" + url.QueryEscape(client.ClientID) +
		"&redirect_uri=" + url.QueryEscape("https://client.example.com/cb") +
		"&code_challenge=" + url.QueryEscape(challenge) +
		"&code_challenge_method=S256&state=xyz"
	req = httptest.NewRequest(http.MethodGet, authURL, nil)
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("authorize status %d: %s", rec.Code, rec.Body.String())
	}
	re := regexp.MustCompile(`name="request" value="([^"]+)"`)
	m := re.FindStringSubmatch(rec.Body.String())
	if len(m) < 2 {
		t.Fatalf("missing request hidden input in login page: %s", rec.Body.String())
	}
	reqToken := m[1]

	// 5. Wrong password -> 401
	form := url.Values{"request": {reqToken}, "token": {"wrong"}}
	req = httptest.NewRequest(http.MethodPost, "/login", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 on wrong token, got %d", rec.Code)
	}

	// 6. Right password -> 302 with code
	form = url.Values{"request": {reqToken}, "token": {secret}}
	req = httptest.NewRequest(http.MethodPost, "/login", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusFound {
		t.Fatalf("expected 302 on valid login, got %d: %s", rec.Code, rec.Body.String())
	}
	loc, _ := url.Parse(rec.Header().Get("Location"))
	code := loc.Query().Get("code")
	if code == "" || loc.Query().Get("state") != "xyz" {
		t.Fatalf("unexpected redirect location: %s", loc.String())
	}

	// 7. Exchange code for tokens
	tokForm := url.Values{
		"grant_type":    {"authorization_code"},
		"code":          {code},
		"code_verifier": {verifier},
		"redirect_uri":  {"https://client.example.com/cb"},
		"client_id":     {client.ClientID},
		"client_secret": {client.ClientSecret},
	}
	req = httptest.NewRequest(http.MethodPost, "/token", strings.NewReader(tokForm.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("token exchange status %d: %s", rec.Code, rec.Body.String())
	}
	var toks TokenResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &toks); err != nil {
		t.Fatalf("decode tokens: %v", err)
	}

	// 8. Verify access token
	if _, err := provider.VerifyAccessToken(toks.AccessToken); err != nil {
		t.Fatalf("verify access token failed: %v", err)
	}

	// 9. Refresh token exchange
	refForm := url.Values{
		"grant_type":    {"refresh_token"},
		"refresh_token": {toks.RefreshToken},
		"client_id":     {client.ClientID},
		"client_secret": {client.ClientSecret},
	}
	req = httptest.NewRequest(http.MethodPost, "/token", strings.NewReader(refForm.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("refresh status %d: %s", rec.Code, rec.Body.String())
	}
}
