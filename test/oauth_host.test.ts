import assert from "node:assert/strict";
import { request, type Server } from "node:http";
import { after, before, test } from "node:test";

// The reverse proxy / tunnel case: bound to loopback, addressed by public name.
process.env.MCP_TRANSPORT = "http";
process.env.MCP_HTTP_HOST = "127.0.0.1";
process.env.MCP_HTTP_PORT = "8797";
process.env.MCP_AUTH_TOKEN = "correct-horse-battery-staple";
process.env.MCP_PUBLIC_URL = "https://mcp.example.com";
process.env.READONLY = "Y";

const { runHttpServer } = await import("../src/mcp/server.js");

let server: Server;
before(async () => {
  server = await runHttpServer();
});
after(() => new Promise<void>((done) => server.close(() => done())));

// node:http rather than fetch, which refuses to override Host.
const get = (host: string) =>
  new Promise<number>((resolve, reject) => {
    request(
      {
        host: "127.0.0.1",
        port: 8797,
        path: "/.well-known/oauth-authorization-server",
        // A proxy adds this; the SDK's rate limiters must not complain about it.
        headers: { host, "x-forwarded-for": "203.0.113.5" },
      },
      (res) => {
        res.resume();
        resolve(res.statusCode!);
      },
    )
      .on("error", reject)
      .end();
  });

test("requests for the public host name are accepted on a loopback bind", async () => {
  assert.equal(await get("mcp.example.com"), 200);
  assert.equal(await get("localhost"), 200);
  assert.equal(await get("evil.example"), 403);
});
