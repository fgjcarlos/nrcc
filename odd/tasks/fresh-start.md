# Fresh start — clean repo for the first release

Objective: strip everything that is not product, drop the AI and Tailscale
features, regroup the UI, add npm distribution and automated releases, then
re-publish the clean tree as a single initial commit.

Branch: `chore/fresh-start`. Safety net: local tag `archive/pre-reset` and
`../nrcc-archive/` (full-history git bundle + untracked notes/audits).

Decisions (user, 2026-12-12): remove AI and Tailscale; keep Restic and MFA;
history will be discarded at the end (orphan commit / new repo).

## Tasks

- [x] T1 Remove AI feature (backend service/handler/routes/env, frontend, docs, OpenAPI)
- [x] T2 Remove Tailscale feature (sidecar, socket env, service/handler, frontend, docs)
- [x] T3 Remove process/agent artefacts (odd/ except this file, openspec, auditoria, .sdd, .atl, .agents, .pi, .impeccable, skills-lock.json)
- [x] T4 Remove styleguide route/feature and non-essential CI workflows/scripts
- [x] T5a Prune long-form docs, rewrite README (old docs readable via `git show archive/pre-reset:<path>`)
- [x] T5b Final operator docs, Pages landing (`docs/index.html`), ADR 0002/0003 refresh, strip `#NNN` references, reset CHANGELOG (after T6–T9)
- [x] T6a Tessera look: palette, radii and Inter type remapped onto the existing ds-* / daisyUI tokens (both themes)
- [x] T6b Navigation in 5 sections (Resumen, Configuración, Backups, Node-RED, Admin) with section tabs
- [x] T7 Overview, direction A (user pick 2026-12-12; mockups at ~/projects/nrcc-mockups): StatTile with sparkline (port of tessera Stat), attention list with actions, 14-day backup strip + "restorable to", security checks, recent activity
- [ ] T8 npm distribution (launcher + per-platform packages, `nrcc service install`)
- [ ] T9 release-please + unified release pipeline (dry run only)
- [ ] T10 Orphan commit / clean repo publication (ask user first)

## Notes

- T8 follow-up: add the native install to README and the Pages landing (`#install`); `docs/install.sh` (Docker installer) only works once a release exists.
- Portless detection still exists in bootstrap (`internal/model/bootstrap.go`); decide whether it stays now that exposure helpers are out of scope (ADR 0002).
- `internal/handler` tests take ~8 min; worth profiling before release CI.
