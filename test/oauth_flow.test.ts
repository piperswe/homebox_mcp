import assert from "node:assert/strict";
import { createHash, randomBytes } from "node:crypto";
import type { Server } from "node:http";
import { after, before, test } from "node:test";

// Set before config.js is first loaded.
const TOKEN = "correct-horse-battery-staple";
const ORIGIN = "http://127.0.0.1:8798";
process.env.MCP_TRANSPORT = "http";
process.env.MCP_HTTP_HOST = "127.0.0.1";
process.env.MCP_HTTP_PORT = "8798";
process.env.MCP_HTTP_PATH = "/mcp";
process.env.MCP_AUTH_TOKEN = TOKEN;
process.env.MCP_PUBLIC_URL = ORIGIN;
process.env.READONLY = "Y";

const { runHttpServer } = await import("../src/mcp/server.js");

const REDIRECT = "https://chatgpt.com/connector/oauth/test";
let server: Server;
before(async () => {
  server = await runHttpServer();
});
after(() => new Promise<void>((done) => server.close(() => done())));

const rpc = (method: string, params: unknown, headers: Record<string, string> = {}) =>
  fetch(`${ORIGIN}/mcp`, {
    method: "POST",
    headers: { "content-type": "application/json", accept: "application/json, text/event-stream", ...headers },
    body: JSON.stringify({ jsonrpc: "2.0", id: 1, method, params }),
  });

const initialize = (bearer?: string) =>
  rpc(
    "initialize",
    { protocolVersion: "2025-06-18", capabilities: {}, clientInfo: { name: "t", version: "0" } },
    bearer ? { authorization: `Bearer ${bearer}` } : {},
  );

const getJson = async (url: string) => (await fetch(url)).json() as Promise<any>;

async function register(): Promise<string> {
  const res = await fetch(`${ORIGIN}/register`, {
    method: "POST",
    headers: { "content-type": "application/json" },
    body: JSON.stringify({ redirect_uris: [REDIRECT], token_endpoint_auth_method: "none", client_name: "ChatGPT" }),
  });
  assert.equal(res.status, 201);
  return ((await res.json()) as any).client_id;
}

function authorizeUrl(clientId: string, challenge: string, resource = `${ORIGIN}/mcp`): string {
  return `${ORIGIN}/authorize?${new URLSearchParams({
    response_type: "code",
    client_id: clientId,
    redirect_uri: REDIRECT,
    code_challenge: challenge,
    code_challenge_method: "S256",
    state: "s1",
    resource,
  })}`;
}

async function getCode() {
  const clientId = await register();
  const verifier = randomBytes(32).toString("base64url");
  const challenge = createHash("sha256").update(verifier).digest("base64url");
  const page = await (await fetch(authorizeUrl(clientId, challenge))).text();
  const request = page.match(/name="request" value="([^"]+)"/)![1];
  const login = await fetch(`${ORIGIN}/login`, {
    method: "POST",
    body: new URLSearchParams({ request, token: TOKEN }),
    redirect: "manual",
  });
  assert.equal(login.status, 302);
  const location = new URL(login.headers.get("location")!);
  assert.equal(location.searchParams.get("state"), "s1");
  return { clientId, verifier, code: location.searchParams.get("code")! };
}

const tokenRequest = (params: Record<string, string>) =>
  fetch(`${ORIGIN}/token`, { method: "POST", body: new URLSearchParams(params) });

const exchange = (grant: { clientId: string; code: string; verifier: string }) =>
  tokenRequest({
    grant_type: "authorization_code",
    client_id: grant.clientId,
    code: grant.code,
    code_verifier: grant.verifier,
    redirect_uri: REDIRECT,
    resource: `${ORIGIN}/mcp`,
  });

test("401 on /mcp carries WWW-Authenticate with resource_metadata", async () => {
  const anonymous = await initialize();
  assert.equal(anonymous.status, 401);
  assert.equal(
    anonymous.headers.get("www-authenticate"),
    `Bearer resource_metadata="${ORIGIN}/.well-known/oauth-protected-resource/mcp"`,
  );
  const bad = await initialize("wrong");
  assert.equal(bad.status, 401);
  assert.ok(bad.headers.get("www-authenticate")!.includes('error="invalid_token"'));
});

test("protected resource and authorization server metadata agree", async () => {
  const resource = await getJson(`${ORIGIN}/.well-known/oauth-protected-resource/mcp`);
  const authServer = await getJson(`${ORIGIN}/.well-known/oauth-authorization-server`);
  assert.equal(resource.resource, `${ORIGIN}/mcp`);
  assert.deepEqual(resource.authorization_servers, [authServer.issuer]);
  assert.deepEqual(authServer.code_challenge_methods_supported, ["S256"]);
  assert.equal(authServer.registration_endpoint, `${ORIGIN}/register`);
});

test("register, authorize, login, token, initialize, tools/list, refresh", async () => {
  const grant = await getCode();
  const res = await exchange(grant);
  assert.equal(res.status, 200);
  const tokens = (await res.json()) as any;

  const init = await initialize(tokens.access_token);
  assert.equal(init.status, 200);
  const session = init.headers.get("mcp-session-id")!;
  const list = await rpc("tools/list", {}, { authorization: `Bearer ${tokens.access_token}`, "mcp-session-id": session });
  assert.ok(((await list.json()) as any).result.tools.length > 0);

  const refreshed = await tokenRequest({
    grant_type: "refresh_token",
    client_id: grant.clientId,
    refresh_token: tokens.refresh_token,
  });
  assert.equal(refreshed.status, 200);
  assert.equal((await initialize(((await refreshed.json()) as any).access_token)).status, 200);
});

test("code_verifier mismatch and code reuse are invalid_grant", async () => {
  const grant = await getCode();
  const mismatch = await exchange({ ...grant, verifier: "x".repeat(43) });
  assert.equal(((await mismatch.json()) as any).error, "invalid_grant");
  assert.equal((await exchange(grant)).status, 200);
  assert.equal(((await (await exchange(grant)).json()) as any).error, "invalid_grant");
});

test("the static MCP_AUTH_TOKEN still works", async () => {
  assert.equal((await initialize(TOKEN)).status, 200);
});

test("a foreign resource parameter is redirected back with an error", async () => {
  const clientId = await register();
  const res = await fetch(authorizeUrl(clientId, "c".repeat(43), "https://evil.example/mcp"), { redirect: "manual" });
  assert.equal(res.status, 302);
  assert.equal(new URL(res.headers.get("location")!).searchParams.get("error"), "invalid_target");
});

test("junk /token requests cannot stop a connected client from refreshing", async () => {
  const grant = await getCode();
  const tokens = (await (await exchange(grant)).json()) as any;
  // Behind a proxy everyone shares one address, so a limit here is a shared lockout.
  for (let i = 0; i < 60; i++) await (await tokenRequest({ grant_type: "refresh_token" })).arrayBuffer();
  const res = await tokenRequest({
    grant_type: "refresh_token",
    client_id: grant.clientId,
    refresh_token: tokens.refresh_token,
  });
  assert.equal(res.status, 200);
});

// Last in the file: it uses up the failed-request allowance for this address.
test("repeated bad credentials on /mcp get 429, without locking out valid ones", async () => {
  const grant = await getCode();
  const tokens = (await (await exchange(grant)).json()) as any;
  let status = 0;
  for (let i = 0; i < 101; i++) {
    const res = await initialize("wrong");
    status = res.status;
    await res.arrayBuffer();
  }
  assert.equal(status, 429);
  assert.equal((await initialize(TOKEN)).status, 200);
  assert.equal((await initialize(tokens.access_token)).status, 200);
});
