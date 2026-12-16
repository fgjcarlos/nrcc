# Library updates

Goal: tell the operator when an installed npm package (palette node or
library in the Node-RED user dir) has a newer release, show what changed,
and update it from the UI.

Requested by the user on 2026-12-12 while testing the fresh build on the VPS.

## Decisions

- Source of truth for "latest": the npm registry `/<name>/latest` manifest.
  Checked on demand and cached in memory for 6 h (no background polling).
- Release notes: GitHub Releases of the package's repository, only the
  versions newer than the installed one, newest first, each body trimmed.
  No repository on GitHub or no releases → link to the npm page / repository.
  Plain text, never rendered as HTML.
- Update = `npm install <name>@<latest>` followed by a Node-RED restart.
  Admin only, rate-limited like install.
- Default packages (Tessera) can be updated too: boot never downgrades an
  installed version.

## Tasks

- [x] A1 Backend: `GET /api/libraries/updates`, `GET /api/libraries/{name}/changelog`, `POST /api/libraries/{name}/update` + OpenAPI + tests
- [x] A2 Frontend: Libraries page shows "update available", What's new panel, Update button (admin)
- [x] A3 Overview: attention item "N packages can be updated" linking to Libraries
