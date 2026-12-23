import assert from "node:assert/strict";
import type { Server } from "node:http";
import type { AddressInfo } from "node:net";
import { after, before, beforeEach, test } from "node:test";
import { authorizationHandler } from "@modelcontextprotocol/sdk/server/auth/handlers/authorize.js";
import express from "express";
import { loginHandler } from "../src/auth/login.js";
import { createOAuthProvider, type HomeboxOAuthProvider } from "../src/auth/provider.js";
import { deriveKey, sign } from "../src/auth/tokens.js";

const SECRET = "correct-horse-battery-staple";
const resource = new URL("https://mcp.example.com/mcp");
const REDIRECT = "https://chatgpt.com/connector/oauth/abc";
const key = deriveKey(SECRET);

let provider: HomeboxOAuthProvider;
let server: Server;
let base: string;

// A fresh app per test, so failed-attempt counts don't leak between them.
beforeEach(async () => {
  server?.close();
  provider = createOAuthProvider({ secret: SECRET, resource });
  const app = express();
  app.use("/login", loginHandler({ secret: SECRET, key, provider }));
  app.use("/authorize", authorizationHandler({ provider }));
  await new Promise<void>((done) => (server = app.listen(0, "127.0.0.1", () => done())));
  base = `http://127.0.0.1:${(server.address() as AddressInfo).port}`;
});
after(() => server.close());

async function openPage(state = "xyz", clientName = "ChatGPT", extra = "") {
  const client = await provider.clientsStore.registerClient!({
    redirect_uris: [REDIRECT],
    client_name: clientName,
    token_endpoint_auth_method: "none",
  } as any);
  const query = new URLSearchParams({
    response_type: "code",
    client_id: client.client_id,
    code_challenge: "challenge",
    code_challenge_method: "S256",
    state,
  });
  return fetch(`${base}/authorize?${query}${extra}`, { redirect: "manual" });
}

const destination = (html: string) => html.match(/sent to\s*<strong>([^<]*)<\/strong>/)?.[1];

const hidden = (html: string) => html.match(/name="request" value="([^"]+)"/)![1];

const submit = (request: string, token: string) =>
  fetch(`${base}/login`, { method: "POST", body: new URLSearchParams({ request, token }), redirect: "manual" });

test("page shows the redirect host and escapes client name", async () => {
  const res = await openPage('"><script>1</script>', "<img src=x>");
  const html = await res.text();
  assert.equal(res.status, 200);
  assert.equal(destination(html), "chatgpt.com");
  assert.ok(html.includes("&lt;img src=x&gt;"));
  assert.ok(!html.includes("<img") && !html.includes("<script"));
});

test("a foreign resource is refused before any page is shown", async () => {
  const res = await openPage("xyz", "ChatGPT", "&resource=https%3A%2F%2Fevil.example%2Fmcp");
  assert.equal(new URL(res.headers.get("location")!).searchParams.get("error"), "invalid_target");
});

test("headers forbid caching and framing, without restricting form-action", async () => {
  const res = await openPage();
  assert.equal(res.headers.get("cache-control"), "no-store");
  assert.equal(res.headers.get("x-frame-options"), "DENY");
  assert.equal(res.headers.get("referrer-policy"), "no-referrer");
  const csp = res.headers.get("content-security-policy")!;
  assert.ok(csp.includes("frame-ancestors 'none'"));
  // Chrome applies form-action to the redirect that follows, which would block ChatGPT's callback.
  assert.ok(!csp.includes("form-action"));
});

test("wrong token re-renders with 401; the right token then redirects with code and state", async () => {
  const request = hidden(await (await openPage('a b&"<c>')).text());
  const wrong = await submit(request, "nope");
  assert.equal(wrong.status, 401);
  const retryPage = await wrong.text();
  assert.equal(destination(retryPage), "chatgpt.com");

  const right = await submit(hidden(retryPage), SECRET);
  assert.equal(right.status, 302);
  const location = new URL(right.headers.get("location")!);
  assert.equal(location.origin + location.pathname, REDIRECT);
  assert.equal(location.searchParams.get("state"), 'a b&"<c>');
  assert.ok(location.searchParams.get("code"));
});

test("tampered or expired request is 400 with no redirect", async () => {
  const request = hidden(await (await openPage()).text());
  const expired = sign("request", { redirectUri: REDIRECT }, key, -1);
  for (const bad of [`x${request}`, expired, ""]) {
    const res = await submit(bad, SECRET);
    assert.equal(res.status, 400);
    assert.equal(res.headers.get("location"), null);
  }
});

test("after 10 failures in 15 minutes, further attempts get 429", async () => {
  const request = hidden(await (await openPage()).text());
  for (let i = 0; i < 10; i++) assert.equal((await submit(request, "nope")).status, 401);
  assert.equal((await submit(request, "nope")).status, 429);
  assert.equal((await submit(request, SECRET)).status, 429);
});

test("successful sign-ins do not count toward the limit", async () => {
  const request = hidden(await (await openPage()).text());
  for (let i = 0; i < 12; i++) assert.equal((await submit(request, SECRET)).status, 302);
});
