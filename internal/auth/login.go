package auth

import (
	"fmt"
	"html"
	"net/http"
	"net/url"
	"time"

	"github.com/piperswe/homebox_mcp/internal/logger"
)

const (
	loginMaxFailures   = 10
	loginFailureWindow = 15 * time.Minute
)

// PageOptions configures the OAuth sign-in HTML page.
type PageOptions struct {
	Request      string
	ClientName   string
	RedirectHost string
	Error        string
}

func sendHTMLPage(w http.ResponseWriter, status int, body string) {
	w.Header().Set("Cache-Control", "no-store")
	// No form-action directive: browsers apply it to the redirect following submit.
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; frame-ancestors 'none'")
	w.Header().Set("X-Frame-Options", "DENY")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_, _ = fmt.Fprintf(w, `<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>Sign in to homebox-mcp</title>
<style>
  :root { color-scheme: light dark; }
  body { font: 16px/1.5 system-ui, sans-serif; max-width: 24rem; margin: 3rem auto; padding: 0 1rem; }
  input, button { font: inherit; box-sizing: border-box; width: 100%%; padding: .5rem; margin-top: .5rem; }
  .error { color: #c62828; }
</style>
</head>
<body>
<h1>homebox-mcp</h1>
%s
</body>
</html>`, body)
}

// RenderLoginPage renders the OAuth sign-in form.
func RenderLoginPage(w http.ResponseWriter, opts PageOptions, status int) {
	who := "An application"
	if opts.ClientName != "" {
		who = fmt.Sprintf("<strong>%s</strong>", html.EscapeString(opts.ClientName))
	}
	errBlock := ""
	if opts.Error != "" {
		errBlock = fmt.Sprintf(`<p class="error" role="alert">%s</p>`, html.EscapeString(opts.Error))
	}
	body := fmt.Sprintf(`<p>%s is asking for access to your Homebox inventory. After signing in you will be sent to
<strong>%s</strong>. Continue only if you expected this.</p>
%s
<form method="post" action="/login">
<input type="hidden" name="request" value="%s">
<label for="token">MCP auth token</label>
<input id="token" name="token" type="password" autocomplete="current-password" required autofocus>
<button type="submit">Sign in</button>
</form>`, who, html.EscapeString(opts.RedirectHost), errBlock, html.EscapeString(opts.Request))
	sendHTMLPage(w, status, body)
}

// LoginHandler returns an http.Handler for POST /login.
func LoginHandler(secret string, key []byte, provider *Provider) http.Handler {
	limiter := NewFailureLimiter(loginMaxFailures, loginFailureWindow)

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if limiter.Blocked() {
			logger.LogActivity("OAuth sign-in blocked", map[string]any{"status": http.StatusTooManyRequests})
			sendHTMLPage(w, http.StatusTooManyRequests, "<p>Too many failed attempts. Try again in 15 minutes.</p>")
			return
		}

		r.Body = http.MaxBytesReader(w, r.Body, 16*1024)
		if err := r.ParseForm(); err != nil {
			sendHTMLPage(w, http.StatusBadRequest, "<p>Invalid form submission.</p>")
			return
		}

		reqToken := r.PostFormValue("request")
		pending, ok := provider.VerifyPendingRequest(reqToken)
		if !ok {
			sendHTMLPage(w, http.StatusBadRequest, "<p>This sign-in link is invalid or has expired. Start again from your application.</p>")
			return
		}

		if !SafeEqual(r.PostFormValue("token"), secret) {
			limiter.RecordFailure()
			logger.LogActivity("OAuth sign-in failed", map[string]any{"status": http.StatusUnauthorized})
			client, _ := provider.GetClient(pending.ClientID)
			clientName := ""
			if client != nil {
				clientName = client.ClientName
			}
			redirectURL, _ := url.Parse(pending.RedirectURI)
			redirectHost := ""
			if redirectURL != nil {
				redirectHost = redirectURL.Host
			}
			RenderLoginPage(w, PageOptions{
				Request:      reqToken,
				ClientName:   clientName,
				RedirectHost: redirectHost,
				Error:        "That token is not correct.",
			}, http.StatusUnauthorized)
			return
		}

		logger.LogActivity("OAuth sign-in succeeded", map[string]any{"status": http.StatusFound})
		target, err := url.Parse(pending.RedirectURI)
		if err != nil {
			sendHTMLPage(w, http.StatusBadRequest, "<p>Invalid redirect URI.</p>")
			return
		}
		q := target.Query()
		q.Set("code", provider.IssueCode(*pending))
		if pending.State != "" {
			q.Set("state", pending.State)
		}
		target.RawQuery = q.Encode()
		w.Header().Set("Cache-Control", "no-store")
		http.Redirect(w, r, target.String(), http.StatusFound)
	})
}
