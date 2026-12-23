# Changelog

This file records notable changes to homebox-mcp and follows
[Keep a Changelog 1.1.0](https://keepachangelog.com/en/1.1.0/).

## [Unreleased]

### Changed

- **Node.js 26**: The Docker image and documented source-install requirement moved from Node.js 22 to 26, the current LTS line.
- **Dependencies**: Updated all packages, including major upgrades to Zod 4, dotenv 18 and TypeScript 7.

### Security

- **Dependency advisories**: The dependency update clears all findings reported by `npm audit`.

### Added

- **OAuth sign-in**: Setting `MCP_PUBLIC_URL` lets clients such as ChatGPT connect over HTTPS, signing in with `MCP_AUTH_TOKEN`. The static bearer token keeps working.
- **Continuous integration**: GitHub Actions runs type checking, tests and builds on pushes to `main`, version tags and pull requests.
- **Published container images**: Multi-architecture (amd64 and arm64) images are pushed to GitHub Container Registry. `latest` tracks `main`; `v*.*.*` tags publish versioned images.
- **Tool reference validation**: Added automated assertions to catch mismatches in tool names, access levels, and documented counts.
- **Milestone roadmap**: The root roadmap groups upcoming work by milestone so contributors and operators can see what is planned.
