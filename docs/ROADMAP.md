- [x] Add a GitHub Actions CI workflow (there is none: no `.github/` directory yet) that runs on every push and pull request with Node.js 26: `npm ci`, `npm run typecheck`, `npm test`, `npm run build` and `docker build .`, the same commands contributors run locally. Add `npm audit --omit=dev` as a non-blocking step.

- [ ] Add a linter (`eslint` with `typescript-eslint`, or `biome`) as `npm run lint`, run it in CI, and fix what it reports. Nothing checks for unused code or imports today beyond `tsc`.

- [x] Check `docs/TOOLS.md` against the tool registry in a test: every `allTools` name appears in the table exactly once with the right Read/Write access, and the "69 tools" counts in `docs/TOOLS.md` and `README.md` match `allTools.length` (69 today, 37 of them write tools). Adding or renaming a tool then fails the test until the docs follow.

- [ ] Add a request timeout to Homebox calls: both `fetch` calls in `src/homebox/client.ts` (login and `request`) have none, so an unresponsive Homebox hangs the tool call until the client gives up. Use `AbortSignal.timeout(HOMEBOX_TIMEOUT_MS)` (new setting, e.g. 30 s default) and return an error that names Homebox as the slow party.

- [ ] Handle `SIGTERM`/`SIGINT` in HTTP mode: stop accepting connections, close open MCP transports, and exit after a bounded grace period, so `docker compose restart` does not cut in-flight tool calls.

- [ ] Add `GET /healthz` (process and listener up; no auth, no Homebox call, no inventory data) for the Docker `HEALTHCHECK`, and document it. Keep it separate from `/mcp`.

- [ ] Harden the Docker image: run the runtime stage as the image's unprivileged `node` user (it runs as root today), add a `HEALTHCHECK` on `/healthz`, and add OCI labels (source, version, revision).

- [ ] Add log levels to `src/logger.ts` (`LOG_LEVEL`: error, warn, info, debug; today every line is hard-coded `INFO`), keep everything on stderr for stdio mode, and add a per-request id to HTTP request and tool-call log lines.

- [ ] Detect an incompatible Homebox at startup: call `/v1/status` once and, if the `entities`/`tags` API this server needs is missing (an archived `items`/`labels` instance), log one clear compatibility error instead of letting the first tool call fail with a bare 404.

- [ ] Refuse to start the HTTP transport on a non-loopback address without `MCP_AUTH_TOKEN` (today it only logs a warning), with an explicit opt-out such as `MCP_ALLOW_UNAUTHENTICATED=Y` for networks protected some other way. Announce it in the README as a breaking change.

- [ ] Add a tool allow/deny list (`MCP_TOOLS_ALLOW` / `MCP_TOOLS_DENY`, exact tool names) applied at registration like `READONLY`, so hidden tools never appear in discovery; reject unknown names at startup.

- [ ] Confirm the QR label sheet's row spacing against real label stock: `src/homebox/labelSheet.ts` reproduces the original script's columns, QR size and footer exactly, but its 40 mm row pitch (30 labels per A4 page) is inferred from a one-row sample. Make `LABEL_ROW_PITCH_MM` configurable if sheets differ.

- [ ] Let `labels_generate_qr_sheet` start the sheet at a given label position (`startAt`, 1-30), so a partly used label sheet can be fed through the printer again.

- [ ] Add a `labels_generate_qr_sheet` dry run (`dryRun: true`) that returns the resolved label list (names, ids, source location/tag) without rendering, so a large location or tag selection can be checked before printing up to `MAX_BULK_ACTION_ITEMS` labels.

- [ ] Report truncation per source in `labels_generate_qr_sheet`: `discoverDescendants` and `itemsWithTag` each stop at `MAX_BULK_ACTION_ITEMS`, but the summary only says `truncated: true` overall; say which location or tag was cut off.

- [ ] Publish a versioned container image for tagged releases (multi-architecture, with release notes listing tool additions, removals and schema changes), so deployments stop building from a `main` checkout.
