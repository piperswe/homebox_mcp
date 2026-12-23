> This roadmap is forward-looking only. Completed work belongs in the [changelog](CHANGELOG.md).

# Roadmap

## Next

The next four milestones cover automated checks, service reliability, deployment, and printing.

## M1 — Automated checks

Make the checks contributors run locally repeatable for every proposed change.

- [x] GitHub Actions CI: Run dependency installation, type checking, tests, and application and Docker builds on every push and pull request with Node.js 26, and report production dependency audit findings without blocking the build.
- [ ] TypeScript linting: Add an `npm run lint` command and run it in CI to catch unused code and imports.

## M2 — Service reliability

Make the server easier to monitor and more predictable during upstream failures and restarts.

- [ ] Homebox request timeouts: Bound login and API calls with a configurable timeout so callers get a clear error when Homebox is unresponsive.
- [ ] Graceful HTTP shutdown: Stop accepting connections on `SIGTERM` or `SIGINT` and give in-flight calls a bounded grace period before closing MCP transports.
- [ ] HTTP health endpoint: Add and document a lightweight `GET /healthz` endpoint so Docker can check the listener without contacting Homebox or exposing inventory data.
- [ ] Configurable logging: Add stderr log levels and correlate HTTP requests with tool calls so operators can troubleshoot failures without disrupting stdio clients.
- [ ] Homebox compatibility check: Detect unsupported Homebox APIs at startup so operators get an actionable error before their first tool call.

## M3 — Deployment and access controls

Give operators safer deployment defaults and more control over the tools clients can discover.

- [ ] HTTP authentication defaults: Require `MCP_AUTH_TOKEN` for non-loopback HTTP listeners unless operators explicitly opt out, and document the breaking change before rollout.
- [ ] Tool allow and deny lists: Apply exact-name filters at tool registration and reject unknown names at startup so operators can control which tools clients discover.
- [ ] Container hardening: Run the image as the unprivileged `node` user, use `/healthz` for its health check, and add OCI labels so operators can identify the build.
- [ ] Versioned container releases: Publish multi-architecture images for tagged releases with notes on tool and schema changes so operators can deploy a specific version.

## M4 — QR label printing

Help users verify label selections and make better use of their label stock.

- [ ] Label row spacing: Check the QR sheet layout against real label stock and make row pitch configurable if needed so printed labels align with the stock.
- [ ] Starting label position: Let `labels_generate_qr_sheet` start at any position from 1 to 30 so users can reuse partly consumed sheets.
- [ ] Label selection preview: Add a dry run to `labels_generate_qr_sheet` that lists resolved labels and their sources so users can check a batch before printing.
- [ ] Per-source truncation: Identify which locations or tags reached the label limit so users can spot incomplete batches.

## Later

See [ideas and open design questions](docs/IDEAS.md) for exploratory work.
