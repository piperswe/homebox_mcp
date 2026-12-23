import { createHmac, timingSafeEqual } from "node:crypto";

export type TokenType = "client" | "request" | "access" | "refresh";

/** Constant-time string compare that tolerates differing lengths (Node's
 * timingSafeEqual throws on a length mismatch instead of just returning
 * false), so a secret check doesn't leak the expected length via comparison
 * time or an uncaught exception. */
export function safeEqual(a: string, b: string): boolean {
  const bufA = Buffer.from(a);
  const bufB = Buffer.from(b);
  if (bufA.length !== bufB.length) {
    timingSafeEqual(bufA, bufA);
    return false;
  }
  return timingSafeEqual(bufA, bufB);
}

/** The signing key is derived from MCP_AUTH_TOKEN, so rotating that token
 * invalidates everything previously signed. */
export function deriveKey(secret: string): Buffer {
  return createHmac("sha256", secret).update("homebox-mcp oauth signing key v1").digest();
}

export function mac(value: string, key: Buffer): string {
  return createHmac("sha256", key).update(value).digest("base64url");
}

export function sign(type: TokenType, data: object, key: Buffer, ttlSeconds?: number): string {
  const exp = ttlSeconds === undefined ? undefined : Math.floor(Date.now() / 1000) + ttlSeconds;
  const payload = Buffer.from(JSON.stringify({ ...data, t: type, exp })).toString("base64url");
  return `${payload}.${mac(payload, key)}`;
}

/** Returns the signed data, or undefined if the token is forged, expired or
 * of another type. */
export function verify<T>(type: TokenType, token: string, key: Buffer): (T & { exp?: number }) | undefined {
  const [payload, signature, ...rest] = token.split(".");
  if (!payload || !signature || rest.length || !safeEqual(signature, mac(payload, key))) return undefined;
  const data = JSON.parse(Buffer.from(payload, "base64url").toString());
  if (data.t !== type) return undefined;
  if (data.exp !== undefined && data.exp <= Date.now() / 1000) return undefined;
  return data;
}
