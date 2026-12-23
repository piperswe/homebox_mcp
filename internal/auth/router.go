package auth

import (
	"encoding/json"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
)

// ProtectedResourceMetadataURL returns the RFC 9728 metadata URL for resource.
func ProtectedResourceMetadataURL(resource *url.URL) string {
	origin := resource.Scheme + "://" + resource.Host
	p := strings.TrimRight(resource.Path, "/")
	if p == "" {
		return origin + "/.well-known/oauth-protected-resource"
	}
	return origin + "/.well-known/oauth-protected-resource" + p
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeOAuthError(w http.ResponseWriter, err error) {
	if oe, ok := AsOAuthError(err); ok {
		status := oe.Status
		if status == 0 {
			status = http.StatusBadRequest
		}
		writeJSON(w, status, oe)
		return
	}
	writeJSON(w, http.StatusBadRequest, OAuthError{Code: "invalid_request", Description: err.Error()})
}

// MountRoutes registers OAuth 2.0 discovery, registration, authorization, login,
// and token endpoints on mux.
func MountRoutes(mux *http.ServeMux, issuerURL, resourceURL *url.URL, resourceName string, provider *Provider) {
	issuer := strings.TrimRight(issuerURL.String(), "/")
	resourcePath := strings.TrimRight(resourceURL.Path, "/")

	authLimiter := NewFailureLimiter(100, 15*time.Minute)
	regLimiter := NewFailureLimiter(20, 15*time.Minute)

	// RFC 9728 Protected Resource Metadata
	prmHandler := func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"resource":              resourceURL.String(),
			"authorization_servers": []string{issuer},
			"resource_name":         resourceName,
		})
	}
	mux.HandleFunc("/.well-known/oauth-protected-resource", prmHandler)
	if resourcePath != "" {
		mux.HandleFunc("/.well-known/oauth-protected-resource"+resourcePath, prmHandler)
	}

	// RFC 8414 Authorization Server Metadata
	mux.HandleFunc("/.well-known/oauth-authorization-server", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"issuer":                                issuer,
			"authorization_endpoint":                issuer + "/authorize",
			"token_endpoint":                        issuer + "/token",
			"registration_endpoint":                 issuer + "/register",
			"response_types_supported":              []string{"code"},
			"grant_types_supported":                 []string{"authorization_code", "refresh_token"},
			"code_challenge_methods_supported":      []string{"S256"},
			"token_endpoint_auth_methods_supported": []string{"client_secret_post", "none"},
		})
	})

	// RFC 7591 Dynamic Client Registration
	mux.HandleFunc("/register", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if !regLimiter.Allow() {
			writeJSON(w, http.StatusTooManyRequests, OAuthError{Code: "too_many_requests"})
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 64*1024)
		var meta ClientMetadata
		if err := json.NewDecoder(r.Body).Decode(&meta); err != nil {
			writeJSON(w, http.StatusBadRequest, OAuthError{Code: "invalid_client_metadata", Description: "Invalid JSON body"})
			return
		}
		info, err := provider.RegisterClient(meta)
		if err != nil {
			writeOAuthError(w, err)
			return
		}
		writeJSON(w, http.StatusCreated, info)
	})

	// Authorization Endpoint
	mux.HandleFunc("/authorize", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if !authLimiter.Allow() {
			writeJSON(w, http.StatusTooManyRequests, OAuthError{Code: "too_many_requests"})
			return
		}
		q := r.URL.Query()
		clientID := q.Get("client_id")
		client, ok := provider.GetClient(clientID)
		if !ok {
			writeJSON(w, http.StatusBadRequest, OAuthError{Code: "invalid_client", Description: "Unknown client_id"})
			return
		}

		redirectURI := q.Get("redirect_uri")
		if redirectURI == "" {
			if len(client.RedirectURIs) == 1 {
				redirectURI = client.RedirectURIs[0]
			} else {
				writeJSON(w, http.StatusBadRequest, OAuthError{Code: "invalid_request", Description: "redirect_uri is required"})
				return
			}
		} else if !slices.Contains(client.RedirectURIs, redirectURI) {
			writeJSON(w, http.StatusBadRequest, OAuthError{Code: "invalid_request", Description: "Unregistered redirect_uri"})
			return
		}

		if q.Get("response_type") != "code" {
			writeJSON(w, http.StatusBadRequest, OAuthError{Code: "unsupported_response_type", Description: "Only response_type=code is supported"})
			return
		}
		codeChallenge := q.Get("code_challenge")
		if codeChallenge == "" || q.Get("code_challenge_method") != "S256" {
			writeJSON(w, http.StatusBadRequest, OAuthError{Code: "invalid_request", Description: "PKCE S256 code_challenge is required"})
			return
		}
		if requested := q.Get("resource"); requested != "" && requested != resourceURL.String() {
			writeJSON(w, http.StatusBadRequest, OAuthError{Code: "invalid_target", Description: "Unknown resource"})
			return
		}

		pending := PendingRequest{
			ClientID:      client.ClientID,
			RedirectURI:   redirectURI,
			CodeChallenge: codeChallenge,
			Resource:      resourceURL.String(),
			State:         q.Get("state"),
		}
		ru, _ := url.Parse(redirectURI)
		redirectHost := ""
		if ru != nil {
			redirectHost = ru.Host
		}
		RenderLoginPage(w, PageOptions{
			Request:      provider.SignPendingRequest(pending),
			ClientName:   client.ClientName,
			RedirectHost: redirectHost,
		}, http.StatusOK)
	})

	// Sign-in form submission
	mux.Handle("/login", LoginHandler(provider.Secret, provider.Key, provider))

	// Token Endpoint (no shared rate limit: codes/tokens cannot be guessed and
	// a shared limit would let a stranger stop connected clients refreshing).
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		r.Body = http.MaxBytesReader(w, r.Body, 64*1024)
		if err := r.ParseForm(); err != nil {
			writeJSON(w, http.StatusBadRequest, OAuthError{Code: "invalid_request", Description: "Invalid form body"})
			return
		}

		clientID := r.PostFormValue("client_id")
		client, ok := provider.GetClient(clientID)
		if !ok {
			writeJSON(w, http.StatusUnauthorized, OAuthError{Code: "invalid_client", Description: "Unknown client_id"})
			return
		}
		if client.TokenEndpointAuthMethod != "none" {
			providedSecret := r.PostFormValue("client_secret")
			if !SafeEqual(providedSecret, client.ClientSecret) {
				writeJSON(w, http.StatusUnauthorized, OAuthError{Code: "invalid_client", Description: "Invalid client_secret"})
				return
			}
		}

		grantType := r.PostFormValue("grant_type")
		switch grantType {
		case "authorization_code":
			tok, err := provider.ExchangeAuthorizationCode(
				client,
				r.PostFormValue("code"),
				r.PostFormValue("code_verifier"),
				r.PostFormValue("redirect_uri"),
				r.PostFormValue("resource"),
			)
			if err != nil {
				writeOAuthError(w, err)
				return
			}
			writeJSON(w, http.StatusOK, tok)
		case "refresh_token":
			tok, err := provider.ExchangeRefreshToken(
				client,
				r.PostFormValue("refresh_token"),
				r.PostFormValue("resource"),
			)
			if err != nil {
				writeOAuthError(w, err)
				return
			}
			writeJSON(w, http.StatusOK, tok)
		default:
			writeJSON(w, http.StatusBadRequest, OAuthError{Code: "unsupported_grant_type", Description: "Unsupported grant_type"})
		}
	})
}
