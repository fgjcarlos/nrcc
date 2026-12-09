# Issue #1171 — first admin without the setup token

Branch `feat/1171-setup-window`. Adds an opt-in first-run setup window and an
env-driven admin bootstrap; the setup token keeps working as today.

## Specs

- S1: "let the first admin be created in the browser without the setup token" — when the setup window is open and no users exist, `POST /api/auth/setup` succeeds without `X-Setup-Reset-Token`.
- S2: Window is **off by default** (user decision 2026-12-09). `NRCC_SETUP_WINDOW` (Go duration, e.g. `10m`) turns it on; empty or `0` keeps it off; an invalid value logs a warning and keeps it off. The window starts at boot.
- S3: "After the window, setup without the token returns 401, and setup with the token still works."
- S4: "Once a user exists, setup without the token is refused even if the window is still open."
- S5: "The env bootstrap creates exactly one admin, only when no users exist, and never overwrites an existing account." Variables `NRCC_ADMIN_USERNAME` and `NRCC_ADMIN_PASSWORD` (user decision: in this PR). The password follows the normal password policy and is never logged.
- S6: The UI hides the token field while the window is open (`GET /api/auth/status` reports `setupWindowOpen`); "Every setup path, with or without the token, is audited".
- S7: "README, `docs/operations/docker-stack.md` and `docs/setup-recovery.md` describe the flow." Plus `docs/openapi.yaml` and the env-var reference.

## Tasks

- [x] T1 (S1–S5, S6 audit/status) backend: window parsing, handler, status, env bootstrap, server wiring, OpenAPI, tests — inline — commit: 15866e3, hardening in the last commit
- [x] T2 (S6, S7) frontend setup view + schema regen + docs — inline — commit: 5f68e78
- [x] T3 independent verification (Risk: item 2, auth bootstrap) — gentle-ai-verify: no blocker, S1–S6 pass

## Log

- L1: User (2026-12-09): "Vale, ya tengo el token, afronta esa issue ya que es la unica que hay ahora mismo" (issue #1171).
- L2: Decisions: window "Apagada por defecto" (opt-in via env); env bootstrap "Sí, en este PR". Auto-disable on public exposure dropped: the backend has no exposure-mode concept to key on.
- L3: Full `go test` caught a real bug: on a fresh data dir `GetAllUsers` returns ErrNotExist, so the window never opened; fixed in server.go.
- L4: Verifier advisories applied: status hides the window when the user store is unreadable; ParseWindow rejects values under 1s; added a 20-way concurrent window-setup regression test (exactly one admin). The example env file at the repo root was not updated: the agent file guard blocks access to it.
