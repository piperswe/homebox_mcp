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

- **Tool reference validation**: Added automated assertions to catch mismatches in tool names, access levels, and documented counts. The test currently stops before those assertions because its documentation paths are resolved against an invalid base URL.
- **Milestone roadmap**: The root roadmap groups upcoming work by milestone so contributors and operators can see what is planned.
