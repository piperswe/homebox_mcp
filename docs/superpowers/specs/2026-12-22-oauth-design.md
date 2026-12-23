# OAuth sign-in for ChatGPT

## Intent

Let this server be added to ChatGPT over HTTPS. The server handles sign-in
itself, and the sign-in page asks for `MCP_AUTH_TOKEN`.

## Goals

- ChatGPT can discover, register, sign in and call tools using only the server's
  public URL.
- Existing clients that send `Authorization: Bearer <MCP_AUTH_TOKEN>` keep
  working.

## Non-goals

- TLS. A reverse proxy or tunnel provides HTTPS.
- Multiple users, per-client permissions or scopes. Every signed-in client has
  the same access, limited by `READONLY` and the Homebox account.
- External identity providers.

## Approaches

Who handles sign-in:

1. **This server (chosen).** Nothing else to run; we maintain the security code.
2. An external identity provider. Less code here, more setup for the operator.
3. An authenticating proxy. No code, but depends on having a suitable proxy.

Where OAuth state lives (builder's call):

1. **Signed tokens, nothing stored (chosen).** Client registrations, access
   tokens and refresh tokens are signed with a key derived from
   `MCP_AUTH_TOKEN`. Sign-ins survive restarts without a file or Docker volume.
   One client cannot be revoked on its own, and a reused refresh token is not
   detected, which falls short of OAuth 2.1's rule for public clients. Changing
   `MCP_AUTH_TOKEN` signs everything out.
2. A state file. Allows per-client revocation and refresh-token reuse detection,
   but needs a writable volume and more code.

## Design

- **Turning it on:** a new `MCP_PUBLIC_URL` (for example
  `https://homebox-mcp.example.com`, origin only). Unset means current behaviour.
  When set, startup fails unless the transport is `http`, the URL is HTTPS
  (localhost excepted) and `MCP_AUTH_TOKEN` is at least 16 characters.
- **Endpoints:** the MCP SDK's auth router supplies discovery metadata, dynamic
  client registration, `/authorize` and `/token`, with PKCE (S256) and rate
  limits.
- **Sign-in page:** one password field for `MCP_AUTH_TOKEN`. It shows where you
  will be redirected, so an unexpected client is visible. It cannot be framed,
  is not cached, and limits failed attempts.
- **Codes and tokens:** authorization codes are single-use, expire in a few
  minutes and are held in memory. Access tokens last 1 hour, refresh tokens 30
  days and are renewed on each use.
- **`/mcp`:** accepts either the static token or a valid access token. A `401`
  includes `WWW-Authenticate` pointing to the discovery metadata.
- **Redirect URIs:** any HTTPS or loopback address a client registers.
- **Docs:** README, `.env.example` and architecture guide.

## Testing

Automated tests run the whole flow over HTTP: discovery, registration, sign-in
with a wrong and a right token, code exchange, tool listing, refresh, and
rejection of tampered, expired and reused credentials.

Adding it to the real ChatGPT needs a public HTTPS deployment, so that check is
the operator's.
