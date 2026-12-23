import "dotenv/config";

function parseBoolYN(name: string, fallback: "Y" | "N"): boolean {
  const raw = (process.env[name] ?? fallback).trim().toUpperCase();
  if (raw === "Y" || raw === "YES" || raw === "TRUE" || raw === "1") return true;
  if (raw === "N" || raw === "NO" || raw === "FALSE" || raw === "0") return false;
  throw new Error(`Environment variable ${name} must be Y or N, got: ${raw}`);
}

function parseTransport(name: string, fallback: "stdio" | "http"): "stdio" | "http" {
  const raw = (process.env[name] ?? fallback).trim().toLowerCase();
  if (raw === "stdio" || raw === "http") return raw;
  throw new Error(`Environment variable ${name} must be "stdio" or "http", got: ${raw}`);
}

function parsePort(name: string, fallback: number): number {
  const raw = (process.env[name] ?? "").trim();
  if (!raw) return fallback;
  const port = Number.parseInt(raw, 10);
  if (!Number.isInteger(port) || port < 1 || port > 65535 || String(port) !== raw) {
    throw new Error(`Environment variable ${name} must be a port number (1-65535), got: ${raw}`);
  }
  return port;
}

function parsePositiveInt(name: string, fallback: number): number {
  const raw = (process.env[name] ?? "").trim();
  if (!raw) return fallback;
  const value = Number.parseInt(raw, 10);
  if (!Number.isInteger(value) || value < 1 || String(value) !== raw) {
    throw new Error(`Environment variable ${name} must be a positive integer, got: ${raw}`);
  }
  return value;
}

/** The origin clients reach this server at. Setting it turns OAuth on. */
export function parsePublicUrl(raw: string | undefined): URL | undefined {
  const value = (raw ?? "").trim();
  if (!value) return undefined;
  const fail = () =>
    new Error(
      `Environment variable MCP_PUBLIC_URL must be an HTTPS origin with no path, e.g. https://mcp.example.com, got: ${value}`,
    );
  if (!URL.canParse(value)) throw fail();
  const url = new URL(value);
  const local = url.protocol === "http:" && (url.hostname === "localhost" || url.hostname === "127.0.0.1");
  if ((url.protocol !== "https:" && !local) || url.href !== `${url.origin}/`) throw fail();
  return url;
}

// The auth token is both the sign-in password and the source of the signing key.
const MIN_OAUTH_TOKEN_LENGTH = 16;

export function assertOAuthConfig(mcp: {
  publicUrl: URL | undefined;
  transport: "stdio" | "http";
  authToken: string;
}): void {
  if (!mcp.publicUrl) return;
  if (mcp.transport !== "http") {
    throw new Error("MCP_PUBLIC_URL (OAuth) requires MCP_TRANSPORT=http.");
  }
  if (mcp.authToken.length < MIN_OAUTH_TOKEN_LENGTH) {
    throw new Error(
      `MCP_PUBLIC_URL (OAuth) requires MCP_AUTH_TOKEN of at least ${MIN_OAUTH_TOKEN_LENGTH} characters.`,
    );
  }
}

export const config = {
  readonly: parseBoolYN("READONLY", "Y"),
  homebox: {
    url: (process.env.HOMEBOX_URL ?? "http://localhost:7745").replace(/\/+$/, ""),
    username: process.env.HOMEBOX_USERNAME ?? "",
    password: process.env.HOMEBOX_PASSWORD ?? "",
    // The human-facing web UI base URL, used only to build clickable item/
    // location links (QR codes on printed labels). Defaults to `url` itself
    // since most self-hosted setups serve the web UI and API from the same
    // origin; set this separately when they differ (e.g. a reverse proxy
    // that fronts the web UI on a different host/port than the raw API).
    webUrl: (process.env.HOMEBOX_WEB_URL ?? process.env.HOMEBOX_URL ?? "http://localhost:7745").replace(
      /\/+$/,
      "",
    ),
  },
  // Text printed under every QR label after the 🛠️ ("🛠️ luisriverag"), as the
  // original label script did. Unset keeps that default; set it to an empty
  // value to print only the emoji. A tool call's brandingText overrides it.
  labelBrandingText: (process.env.LABEL_BRANDING_TEXT ?? "luisriverag").trim(),
  // Ceiling for tools that discover and then modify/upload to an a-priori
  // unknown number of items (actions_tag_subtree, actions_attach_photo_by_tag).
  // Without one, a single call against a large inventory (or an accidentally
  // shallow/broad root) could fire hundreds of writes with no way for the
  // caller to see it coming. The tool reports how many matched vs. the cap
  // rather than silently truncating.
  maxBulkActionItems: parsePositiveInt("MAX_BULK_ACTION_ITEMS", 500),
  // Defaults to stdio (a client spawns this process and pipes its
  // stdin/stdout directly, for local/CLI-managed use). "http" instead
  // serves MCP over Streamable HTTP as an always-on service — for a
  // client on a different host/container, or the Docker image (which
  // sets this to "http" itself). See README.md, "Running as an HTTP
  // service".
  mcp: {
    transport: parseTransport("MCP_TRANSPORT", "stdio"),
    httpHost: process.env.MCP_HTTP_HOST ?? "0.0.0.0",
    httpPort: parsePort("MCP_HTTP_PORT", 8765),
    httpPath: process.env.MCP_HTTP_PATH ?? "/mcp",
    // Required in practice whenever transport is "http": every request
    // must carry a matching `Authorization: Bearer <this>` header,
    // checked with a constant-time compare. Leave unset only if the
    // network path here is deliberately trusted on its own — an unset
    // token on an otherwise reachable port lets anyone who can reach it
    // drive every tool this server exposes.
    authToken: process.env.MCP_AUTH_TOKEN ?? "",
    // Set to enable OAuth sign-in (for clients such as ChatGPT). See
    // README.md, "Connect ChatGPT".
    publicUrl: parsePublicUrl(process.env.MCP_PUBLIC_URL),
    // Express's JSON body parser defaults to 100KB. A real photo upload
    // (items_attachment_add, actions_attach_photo_by_tag) or a non-trivial
    // CSV import (items_import) is base64-encoded inside that same
    // JSON-RPC request body over the http transport, and blows through
    // that default long before the tool handler runs, failing with an
    // opaque 413 instead of a clean tool error.
    httpBodyLimitBytes: parsePositiveInt("MCP_HTTP_BODY_LIMIT_BYTES", 10 * 1024 * 1024),
  },
};

export function assertHomeboxConfigured(): void {
  if (!config.homebox.username || !config.homebox.password) {
    throw new Error(
      "HOMEBOX_USERNAME and HOMEBOX_PASSWORD must be set in the environment (see .env.example).",
    );
  }
}
