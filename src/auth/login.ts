import express, { type Response, type Router } from "express";
import { rateLimit } from "express-rate-limit";
import { logActivity } from "../logger.js";
import type { HomeboxOAuthProvider, PendingRequest } from "./provider.js";
import { safeEqual, verify } from "./tokens.js";

const MAX_FAILURES = 10;
const FAILURE_WINDOW_MS = 15 * 60 * 1000;

const HTML_ESCAPES: Record<string, string> = { "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" };
const escapeHtml = (value: string) => value.replace(/[&<>"']/g, (c) => HTML_ESCAPES[c]);

interface PageOptions {
  /** A signed PendingRequest, carried through the form. */
  request: string;
  clientName?: string;
  redirectHost: string;
  error?: string;
}

function sendPage(res: Response, status: number, body: string): void {
  // No form-action directive: browsers apply it to the redirect that follows
  // a submit, which would block the trip back to the client.
  res
    .status(status)
    .set({
      "Cache-Control": "no-store",
      "Content-Security-Policy": "default-src 'none'; style-src 'unsafe-inline'; frame-ancestors 'none'",
      "X-Frame-Options": "DENY",
      "Referrer-Policy": "no-referrer",
    })
    .type("html")
    .send(`<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>Sign in to homebox-mcp</title>
<style>
  :root { color-scheme: light dark; }
  body { font: 16px/1.5 system-ui, sans-serif; max-width: 24rem; margin: 3rem auto; padding: 0 1rem; }
  input, button { font: inherit; box-sizing: border-box; width: 100%; padding: .5rem; margin-top: .5rem; }
  .error { color: #c62828; }
</style>
</head>
<body>
<h1>homebox-mcp</h1>
${body}
</body>
</html>`);
}

export function renderLoginPage(res: Response, options: PageOptions, status = 200): void {
  const who = options.clientName ? `<strong>${escapeHtml(options.clientName)}</strong>` : "An application";
  sendPage(
    res,
    status,
    `<p>${who} is asking for access to your Homebox inventory. After signing in you will be sent to
<strong>${escapeHtml(options.redirectHost)}</strong>. Continue only if you expected this.</p>
${options.error ? `<p class="error" role="alert">${escapeHtml(options.error)}</p>` : ""}
<form method="post" action="/login">
<input type="hidden" name="request" value="${escapeHtml(options.request)}">
<label for="token">MCP auth token</label>
<input id="token" name="token" type="password" autocomplete="current-password" required autofocus>
<button type="submit">Sign in</button>
</form>`,
  );
}

/** Handles the sign-in form. Mount at /login. */
export function loginHandler({
  secret,
  key,
  provider,
}: {
  secret: string;
  key: Buffer;
  provider: HomeboxOAuthProvider;
}): Router {
  // Only wrong tokens count. Once over the limit, the right one is refused too.
  const limiter = rateLimit({
    windowMs: FAILURE_WINDOW_MS,
    limit: MAX_FAILURES,
    skipSuccessfulRequests: true,
    requestWasSuccessful: (_req, res) => res.statusCode !== 401,
    validate: { xForwardedForHeader: false, forwardedHeader: false },
    handler: (_req, res) => {
      logActivity("OAuth sign-in blocked", { status: 429 });
      sendPage(res, 429, "<p>Too many failed attempts. Try again in 15 minutes.</p>");
    },
  });
  const router = express.Router();
  router.use(express.urlencoded({ extended: false, limit: "16kb" }));

  router.post("/", limiter, async (req, res) => {
    const request = String(req.body?.request ?? "");
    const pending = verify<PendingRequest>("request", request, key);
    if (!pending) {
      sendPage(res, 400, "<p>This sign-in link is invalid or has expired. Start again from your application.</p>");
      return;
    }

    if (!safeEqual(String(req.body?.token ?? ""), secret)) {
      logActivity("OAuth sign-in failed", { status: 401 });
      const client = await provider.clientsStore.getClient(pending.clientId);
      renderLoginPage(
        res,
        {
          request,
          clientName: client?.client_name,
          redirectHost: new URL(pending.redirectUri).host,
          error: "That token is not correct.",
        },
        401,
      );
      return;
    }

    logActivity("OAuth sign-in succeeded", { status: 302 });
    const target = new URL(pending.redirectUri);
    target.searchParams.set("code", provider.issueCode(pending));
    if (pending.state) target.searchParams.set("state", pending.state);
    res.set("Cache-Control", "no-store").redirect(302, target.href);
  });

  return router;
}
