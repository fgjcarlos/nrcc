# Issue #1167 — Install the Tessera dashboard package by default
Source: https://github.com/fgjcarlos/nrcc/issues/1167 (enhancement, status:approved)
Branch: feat/1167-tessera-default (local commits only, no push).

## Specs

### S1 — Default install (issue, verbatim)
> When NRCC finds the Node-RED user dir without the package (fresh stack, first management, or after a restore dropped it), NRCC installs the pinned version itself, once, and reports it: a notice on the Libraries page and an audit event, like every other operator-visible change NRCC makes.

Decision (L2): the install runs at boot, before Node-RED starts, under the data-dir lock, with a timeout.

### S2 — Libraries listing (issue, verbatim)
> The Libraries page lists it separately from operator-installed packages, labelled as included with NRCC, showing the installed version next to the version NRCC pins.

> A package the operator did not install should not need admin rights to see.

Decision (L2): its own "Included with NRCC" block.

### S3 — Pinned version (issue, verbatim)
> The version is pinned in code (the same pattern as the theme package spec), so adopting a new Tessera release is a deliberate NRCC change with its own review, not a floating `latest`.

Pinned: `@fgjcarlos/node-red-tessera@0.9.0` (npm `latest` on 2026-12-09; `node-red.version: ">=4.0.0"`, Apache-2.0).

### S4 — Sticky opt-out (issue, verbatim)
> Uninstalling it stays possible but is explicit and sticky: NRCC records the opt-out and does not reinstall it on the next boot. A silent automatic reinstall after a deliberate uninstall would be the worst possible behaviour.

Decision (L2): the opt-out is a file in the data dir, so it travels with backups.

### S5 — Non-fatal failure (issue, verbatim)
> Failure is never fatal to NRCC: if the install cannot run (no network, read-only dir, npm missing), NRCC starts normally, the Libraries page states that the default package could not be installed with the npm error, and the audit log records the attempt.

### S6 — Restore brings it back (issue, verbatim)
> The package is declared where a restore will find it, so the dependency sync of issue #1024 brings it back with the rest of the manifest.

## Tasks

- T1 S1/S3/S4/S5/S6 — Backend: pinned spec, opt-out file, boot ensure under lock, status, audit, uninstall records opt-out, API field; done; route=inline; commit=`bb65ea6`.
- T2 S2/S5 — Frontend Libraries "Included with NRCC" block + notice, OpenAPI/schema, docs; done; route=inline; commit=see L6.

## Log

- L1: User request verbatim: "Resuelve la issues pendientes de nrcc". Only open issue on 2026-12-09: #1167.
- L2: User decisions: install at boot before Node-RED starts (recommended); opt-out stored in a data-dir file (recommended); separate "Included with NRCC" block on Libraries (recommended); delivery = branch + local commits, no push.
- L3: Agent decisions: external mode (`NRCC_MANAGE_NODE_RED=false`) installs nothing, since NRCC does not manage that runtime; an already installed version (any) counts as present, so an operator upgrade is not undone; the boot install uses `npm install --save-exact` because plain npm records `^0.9.0` (verified with npm 11.16.0), which would break the pin on a restore sync; operator installs keep the npm default; npm stderr (last 1 KiB) is appended to install errors so the Libraries page can show it; the boot outcome lives in memory and is shown until the next restart; an explicit reinstall withdraws the opt-out.
- L4: Real checks: npm 11.16.0 `install --save-exact` writes `"@fgjcarlos/node-red-tessera": "0.9.0"`; deleting node_modules and running plain `npm install` (the #1024 restore sync) restores 0.9.0. Disposable `nodered/node-red:5.0.10-24-minimal` with that user dir loads 9 tessera node sets (29 types), all enabled and loaded, no errors.
- L5: Checks: `go vet ./...` + `go test ./...` all ok; golangci-lint v2.14.0 (GOTOOLCHAIN=go1.27.4) 0 issues after fixing 3 gosec findings in new tests; Redocly lint valid with the same 8 pre-existing warnings as main; Vitest 854 passed / 1 skipped; `tsc --noEmit`, i18n check, `vite build` ok; eslint 1 pre-existing warning (FormFields.tsx); langscan exit 0. RED observed for each new Go and Vitest test before the fix; the audit filter test was also proven to fail with the filter removed.
- L6: Slices: T1 `bb65ea6` is 733 authored lines (backend, tests, OpenAPI), past the ~400-line budget; split by area when publishing if a reviewer asks. T2 is the frontend, generated schema and docs commit that follows it. Not pushed (user decision L2). Playwright e2e not run.
- L7: User (2026-12-09): "abre PR" → branch pushed to origin; PR body in /tmp/pr-1167.md; gh not authenticated. Then "Si pasa el CI, mergea y levanta en el vps uka instacia de nodered con esta version." Decisions: merge with --admin if a review is still required; redeploy the existing VPS NRCC (docker compose up -d --build from main, backup the nrcc_nrcc_data volume first) so its managed Node-RED gets Tessera at boot.
