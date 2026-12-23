import assert from "node:assert/strict";
import { test } from "node:test";

process.env.MCP_PUBLIC_URL = "";
const { parsePublicUrl, assertOAuthConfig } = await import("../src/config.js");

test("unset or empty is undefined; a trailing slash is accepted", () => {
  assert.equal(parsePublicUrl(undefined), undefined);
  assert.equal(parsePublicUrl("  "), undefined);
  assert.equal(parsePublicUrl("https://mcp.example.com/")?.href, "https://mcp.example.com/");
  assert.equal(parsePublicUrl("http://localhost:8765")?.origin, "http://localhost:8765");
});

test("rejects a path, query, fragment, credentials, or plain http on a public host", () => {
  for (const raw of [
    "https://example.com/mcp",
    "https://example.com/?a=1",
    "https://example.com/#x",
    "https://user:pass@example.com",
    "http://mcp.example.com",
    "not a url",
  ]) {
    assert.throws(() => parsePublicUrl(raw), /MCP_PUBLIC_URL/, raw);
  }
});

test("startup fails with a short token or with stdio transport", () => {
  const publicUrl = new URL("https://mcp.example.com");
  const ok = { publicUrl, transport: "http" as const, authToken: "0123456789abcdef" };
  assert.doesNotThrow(() => assertOAuthConfig(ok));
  assert.throws(() => assertOAuthConfig({ ...ok, authToken: "0123456789abcde" }), /MCP_AUTH_TOKEN/);
  assert.throws(() => assertOAuthConfig({ ...ok, transport: "stdio" }), /MCP_TRANSPORT/);
  assert.doesNotThrow(() => assertOAuthConfig({ publicUrl: undefined, transport: "stdio", authToken: "" }));
});
