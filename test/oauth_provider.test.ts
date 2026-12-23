import assert from "node:assert/strict";
import { scryptSync } from "node:crypto";
import { test } from "node:test";
import { InvalidClientMetadataError, InvalidGrantError, InvalidTokenError } from "@modelcontextprotocol/sdk/server/auth/errors.js";
import { createOAuthProvider, type HomeboxOAuthProvider } from "../src/auth/provider.js";
import { deriveKey, sign, verify } from "../src/auth/tokens.js";

const SECRET = "correct-horse-battery-staple";
const resource = new URL("https://mcp.example.com/mcp");
const REDIRECT = "https://chatgpt.com/connector/oauth/abc";
const make = (secret = SECRET) => createOAuthProvider({ secret, resource });

const register = (provider: HomeboxOAuthProvider, extra: Record<string, unknown> = {}) =>
  provider.clientsStore.registerClient!({
    redirect_uris: [REDIRECT],
    token_endpoint_auth_method: "none",
    ...extra,
  } as any);

const pending = (clientId: string) => ({
  clientId,
  redirectUri: REDIRECT,
  codeChallenge: "challenge",
  resource: resource.href,
});

test("verify rejects tampered, expired, wrong-type and other-key tokens", () => {
  const key = deriveKey(SECRET);
  const token = sign("access", { a: 1 }, key, 60);
  assert.equal(verify<{ a: number }>("access", token, key)?.a, 1);
  const [, mac] = token.split(".");
  const forged = `${Buffer.from(JSON.stringify({ t: "access", a: 2 })).toString("base64url")}.${mac}`;
  assert.equal(verify("access", forged, key), undefined);
  assert.equal(verify("access", "garbage", key), undefined);
  assert.equal(verify("refresh", token, key), undefined);
  assert.equal(verify("access", token, deriveKey("another-secret-entirely")), undefined);
  assert.equal(verify("access", sign("access", {}, key, -1), key), undefined);
});

test("a registered client is recovered by a new provider instance", async () => {
  const client = await register(make());
  const found = await make().clientsStore.getClient(client.client_id);
  assert.deepEqual(found?.redirect_uris, [REDIRECT]);
  assert.equal(await make("another-secret-entirely").clientsStore.getClient(client.client_id), undefined);
});

test("registration rejects a non-HTTPS, non-loopback redirect URI", async () => {
  await assert.rejects(async () => register(make(), { redirect_uris: ["http://evil.example/cb"] }), InvalidClientMetadataError);
  await register(make(), { redirect_uris: ["http://localhost:1234/cb", "http://127.0.0.1/cb"] });
});

test("registration caps size", async () => {
  for (const extra of [
    { redirect_uris: Array(6).fill(REDIRECT) },
    { redirect_uris: [`https://example.com/${"a".repeat(513)}`] },
    { client_name: "n".repeat(101) },
  ]) {
    await assert.rejects(async () => register(make(), extra), InvalidClientMetadataError);
  }
});

test("a confidential client's secret survives a restart and is not inside client_id", async () => {
  const client = await register(make(), { token_endpoint_auth_method: "client_secret_post" });
  assert.ok(client.client_secret);
  const found = await make().clientsStore.getClient(client.client_id);
  assert.equal(found?.client_secret, client.client_secret);
  const payload = Buffer.from(client.client_id.split(".")[0], "base64url").toString();
  assert.ok(!payload.includes(client.client_secret!));
});

test("a code works once, only for its client and redirect_uri, and expires after 5 minutes", async (t) => {
  t.mock.timers.enable({ apis: ["Date"], now: 1_000_000 });
  const provider = make();
  const client = await register(provider);
  const other = await register(provider, { client_name: "other" });

  const code = provider.issueCode(pending(client.client_id));
  assert.equal(await provider.challengeForAuthorizationCode(client, code), "challenge");
  await assert.rejects(provider.challengeForAuthorizationCode(other, code), InvalidGrantError);
  await assert.rejects(provider.exchangeAuthorizationCode(other, code), InvalidGrantError);
  await assert.rejects(
    provider.exchangeAuthorizationCode(client, code, undefined, "https://evil.example/cb"),
    InvalidGrantError,
  );
  const tokens = await provider.exchangeAuthorizationCode(client, code, undefined, REDIRECT);
  assert.equal(tokens.expires_in, 3600);
  const info = await provider.verifyAccessToken(tokens.access_token);
  assert.equal(info.expiresAt, 1000 + 3600);
  await assert.rejects(provider.exchangeAuthorizationCode(client, code), InvalidGrantError);

  const late = provider.issueCode(pending(client.client_id));
  t.mock.timers.tick(5 * 60 * 1000 + 1000);
  await assert.rejects(provider.exchangeAuthorizationCode(client, late), InvalidGrantError);
});

test("refresh returns a new access and refresh token; another client's refresh token is rejected", async (t) => {
  t.mock.timers.enable({ apis: ["Date"], now: 1_000_000 });
  const provider = make();
  const client = await register(provider);
  const other = await register(provider, { client_name: "other" });
  const first = await provider.exchangeAuthorizationCode(client, provider.issueCode(pending(client.client_id)));
  await assert.rejects(provider.exchangeRefreshToken(other, first.refresh_token!), InvalidGrantError);
  t.mock.timers.tick(1000);
  const second = await make().exchangeRefreshToken(client, first.refresh_token!);
  assert.notEqual(second.access_token, first.access_token);
  assert.notEqual(second.refresh_token, first.refresh_token);
  t.mock.timers.tick(30 * 24 * 60 * 60 * 1000 + 1000);
  await assert.rejects(provider.exchangeRefreshToken(client, second.refresh_token!), InvalidGrantError);
});

test("verifyAccessToken rejects a refresh token and a token signed under a different secret", async () => {
  const provider = make();
  const client = await register(provider);
  const tokens = await provider.exchangeAuthorizationCode(client, provider.issueCode(pending(client.client_id)));
  await assert.rejects(provider.verifyAccessToken(tokens.refresh_token!), InvalidTokenError);
  await assert.rejects(make("another-secret-entirely").verifyAccessToken(tokens.access_token), InvalidTokenError);
  await assert.rejects(
    createOAuthProvider({ secret: SECRET, resource: new URL("https://other.example.com/mcp") }).verifyAccessToken(tokens.access_token),
    InvalidTokenError,
  );
});

test("the signing key is derived slowly, so a signed client_id is poor material for guessing the token", () => {
  // /register hands anyone a signature made with this key.
  const expected = scryptSync(SECRET, "homebox-mcp oauth signing key v1", 32, {
    N: 2 ** 17,
    r: 8,
    p: 1,
    maxmem: 256 * 1024 * 1024,
  });
  assert.deepEqual(deriveKey(SECRET), expected);
});

test("a client that asks for Basic auth, or names no method, is told to use client_secret_post", async () => {
  // Basic is what an unstated method means, and the SDK's token endpoint only reads the body.
  for (const method of [undefined, "client_secret_basic"]) {
    const client = await register(make(), { token_endpoint_auth_method: method });
    assert.equal(client.token_endpoint_auth_method, "client_secret_post");
    assert.ok(client.client_secret);
    assert.equal((await make().clientsStore.getClient(client.client_id))?.token_endpoint_auth_method, "client_secret_post");
  }
});
