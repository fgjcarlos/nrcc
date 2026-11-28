# Issue #1079 — Manage environment variables end to end from NRCC
Source: https://github.com/fgjcarlos/nrcc/issues/1079 (`status:approved`). Branch `feat/1079-env-end-to-end` (worktree `/tmp/nrcc-1079`).
Risk: item 2 (viewer masking, secrets at rest), item 3 (env mutation endpoints stop restarting; requested), item 4 (pre-launch flows.json reconcile inside the process start path).

## Specs

### S1 — Acceptance criteria (verbatim)
- [ ] The page lists the effective variables with source and shadowing info. An empty state renders as empty, never as an error.
- [ ] Adding, editing or deleting a variable needs no host or compose changes and reaches Node-RED after one apply.
- [ ] Opening the page does not restart Node-RED or write anything.
- [ ] `GET /api/env` does not shell out per request (test or benchmark).
- [ ] Sensitive values stay encrypted at rest and masked for viewers.

### S2 — Proposed solution (verbatim)
- **One list, all layers**: a single table showing every variable Node-RED will actually receive, with its effective value (masked when sensitive), its source (NRCC, dotenv, Node-RED global config, container env) and any value it shadows.
- **NRCC owns persistence**: adding or editing a variable writes it to NRCC's store, encrypted when marked sensitive. There are no compose edits or host `.env` changes, and no need to know about `/data/.env`. Keep the dotenv editor as an "advanced/import" path.
- **No side effects on view**: drop the automatic import on mount. Detect drift instead (for example "3 variables in Node-RED are not managed by NRCC") and offer a one-click adopt.
- **Batched apply**: changes are staged and applied together with a single Node-RED restart, through the existing apply pipeline, with a "pending restart" indicator.
- **Performance**: cache `HostService.Detect()` (TTL or on demand) so listing env vars does not shell out.
- **Docs**: update `docs/configuration/env-contract.md` and the operator guide to describe the single model.

### S3 — Backend contract (design decisions derived from S1/S2; parent-owned)
Layers and precedence, highest first, as seen by a flow's `env.get`:
1. `node-red` — Node-RED global-config `env` entries in flows.json that NRCC does **not** manage (drift).
2. `dotenv` — `<dataDir>/.env`.
3. `nrcc` — NRCC store (`EnvVars` in the config store; secrets AES-GCM encrypted).
4. `container` — the NRCC process environment (`os.Environ()`).

Rules:
- **Mirror**: at every Node-RED launch (ProcessManager start path, before the child is spawned, while Node-RED is down) NRCC reconciles the global-config `env` mirror from its store: upsert every non-secret NRCC variable that is **not** shadowed by a dotenv key; remove keys NRCC mirrored before that are no longer eligible (deleted, became secret, or now shadowed by dotenv). Remember mirrored keys in a sidecar file in dataDir so removals survive an NRCC restart. Unmanaged global-config entries are never touched. The reconcile must be a no-op (no write) when nothing changes, best effort (log and keep launching on failure), and must reuse the existing flock-protected flows.json writer.
- **Staging**: `POST /api/env`, `DELETE /api/env/{key}`, `POST /api/env/bulk` (commit), `POST /api/env/import-from-node-red` (commit = adopt) and `PUT /api/env/dotenv` only write NRCC's store / the dotenv file. They never stop, start or restart Node-RED, and never write flows.json while Node-RED runs. When Node-RED is not running, they may reconcile the mirror immediately. Their success bodies keep `message` and `restarted` (now always `false`) and add `pendingRestart: boolean`. Errors keep existing codes (`ENCRYPTION_KEY_REQUIRED` 503, `INVALID_*` 400, `ENV_ERROR` 500, `NODE_RED_SYNC_UNAVAILABLE` 503).
- **Pending restart**: ProcessManager records a fingerprint (hash only, in memory) of the decrypted NRCC store + dotenv map at each launch. `pendingRestart = runtime running && fingerprint(current) != launch fingerprint`. False when stopped or unmanaged.
- **Apply**: new `POST /api/env/apply` (admin). Takes the data-dir operation lock (busy → 409 `APPLY_IN_FLIGHT`). Running → one `ProcessManager.Restart` (the launch reconciles the mirror) → `{message, restarted: true, pendingRestart: false}`. Not running → reconcile mirror now → `{restarted: false, pendingRestart: false}`. Management disabled → 503 `NODE_RED_SYNC_UNAVAILABLE`. Audit `ENV_APPLY`.
- **Effective list**: new `GET /api/env/effective` (any authenticated role, read-only, no writes, no exec) returns:
  ```json
  {
    "variables": [{
      "key": "API_URL", "value": "https://x", "type": "string", "description": "…",
      "encrypted": false, "source": "dotenv", "managed": true,
      "shadows": [{ "source": "nrcc", "value": "https://y", "encrypted": false }]
    }],
    "unmanaged": ["FOO", "BAR"],
    "pendingRestart": false,
    "runtime": "running"
  }
  ```
  - `variables`: one row per key present in layers 1–3, sorted by key; `source` = highest layer that defines it; `shadows` = lower layers that also define it (highest first, may be empty, includes a `container` entry when the NRCC process env defines the key). Container-only keys are **not** listed (avoids exposing host/NRCC secrets such as `JWT_SECRET`).
  - `managed` = key exists in the NRCC store. `type`/`description` come from the NRCC entry when managed; otherwise `type: "string"`.
  - `unmanaged` = keys of layer-1 entries (drift), sorted; `[]` when none.
  - `runtime`: `running` | `stopped` | `unmanaged`.
  - Masking: encrypted NRCC values are `""` for everyone. Container values are always `"********"`. For non-admin roles (and missing claims) every other non-empty value, including shadows, is `"********"`. Admins see dotenv, node-red and plain NRCC values.
  - Empty everything → `variables: []`, `unmanaged: []`.
- **GET /api/env**: unchanged shape, but side-effect free (the type/encryption migration moves to a one-time startup step) and reads the store without `decorateConfig` / `HostService.Detect()`. Same for `GET /api/env/effective`. A test proves zero `execCommand`/`execLookPath` calls per request.
- `HostService.Detect()` is not given a global cache (its other callers need fresh host status); the env read paths stop calling it instead. This satisfies S1 "does not shell out" — deviation from the S2 wording is deliberate and documented.

### S4 — Frontend contract
- Remove the automatic import on mount. Opening the page performs only GET requests.
- Table backed by `GET /api/env/effective`: key, value (secret masked with show/hide as today), type, source chip (NRCC / dotenv / Node-RED / container), "overrides" info listing shadowed sources+values, description, actions. Edit/delete only for managed (`nrcc`) keys and admins.
- Drift banner when `unmanaged.length > 0`: "N variables in Node-RED are not managed by NRCC" with a one-click **Adopt** (calls import-from-node-red commit; no restart) — admins only.
- Pending banner when `pendingRestart`: "pending restart" indicator with **Apply** (POST `/env/apply`, single restart) — admins only; viewers see the indicator without the button.
- Empty state renders `EmptyState`, never `ErrorState`.
- Dotenv tab stays, labelled as advanced/import; saving it stages (pending restart) instead of restarting.
- All copy i18n en/es (including the currently hardcoded toasts in `useEnvVarsActions.ts`).
- OpenAPI documents `/api/env/effective`, `/api/env/apply`, `/api/env/bulk` and the new `pendingRestart` field; regenerate `schema.ts` with `npm run gen:api`.

## Tasks

- T1 [x] S1, S3 (backend): service + handler + routes + authz walk + startup migration + Go tests + `docs/configuration/env-contract.md` + operator guide; worker; commits b317317 (service), a3a3daf (handler/routes/docs).
- T2 [x] S1, S4 (frontend + OpenAPI): view, banners, i18n, unit tests, e2e specs, `docs/openapi.yaml`, regenerated `schema.ts`; worker; commit b5ab7d5.
- T3 [x] S1–S4: integration checks (go test, vitest, tsc, build, redocly) and independent risk verification; verifier; no blockers.

## Log

- L1: Resuelve la issue #1079
- L2: Issue body is quoted verbatim in S1/S2. Labels: enhancement, status:approved, area: backend, area: frontend.
- L3: Exploration findings: GET /api/env writes (env migration in `EnvService.List`, `env_linux.go:149-197`) and shells out (`configSvc.Get` → `decorateConfig` → `HostService.Detect`); every POST/DELETE stops/starts Node-RED (`handler/env.go` `withManagedNodeRedStopped`); `PutDotenv` restarts without the handler lock; sources are only `nrcc|node-red`; `/api/env/bulk` missing from OpenAPI; toasts hardcoded English; e2e `frontend/e2e/stack.spec.ts:786` encodes the auto-import and must change.
- L4: T2 worker done: tsc 0, vitest 101 files / 822 passed (1 skipped), build 0, i18n:check 0, lint 0, redocly valid (7 warnings, not new content), mocked Playwright smoke /environment 1 passed + responsive 4 passed. Stack e2e edits unexecuted (needs docker stack). Deviations: Add/Bulk hidden for viewers; Resync removed (Adopt replaces it); `docs/i18n-coverage.md` needs regeneration by parent; `pendingRestart` optional on bulk/import schemas pending backend shape.
- L5: T1 worker done: build/vet/golangci-lint (internal) clean, service+server tests ok, handler only the known pre-existing `TestSaveConfig_WritesExplicitRuntimeSettingsAndRestarts`. Deviations: DELETE always 200 with body (OpenAPI aligned by parent, 204 removed); unmanaged runtime (no ProcessManager) stages to store only, pending false, apply 503; immediate mirror failure while staging is logged, launch retries; zero-exec test at service level. Parent regenerated schema.ts and docs/i18n-coverage.md; integration job-1 and independent verifier launched.
- L6: Independent verifier: S1 bullets and S3/S4 rules met, no blockers (`go test -race` service/handler env, server authz OK; regenerated schema identical). Applied its suggestions: `restarted` on bulk/import results, `description` required on EffectiveEnvVar (fixtures updated), stale lock comment, durable probe `TestReconcileMirror_NeverMirrorsSecretsOrLegacySecretType`, operator note on NRCC/drift name collisions. Advisories left open: A2 legacy `type:secret, encrypted:false` entry shown plaintext to admins by `GET /api/env` (pre-existing), A3 no encryption without `NRCC_ENCRYPTION_KEY` (pre-existing), A4 fingerprint error reads as not pending, A5 reconcile outside the data-dir lock can overlap a backup.
- L7: Integration (job-1): vitest 101 files / 822 passed, 1 skipped; build 0; redocly valid (7 pre-existing warnings); go vet 0; `go test ./...` only the known pre-existing `TestSaveConfig_WritesExplicitRuntimeSettingsAndRestarts` (5.0.10 vs 5.0.6). After the verifier fixes: tsc 0, env-vars vitest 45 passed, `TestReconcileMirror*` ok, redocly valid. C1 alone passes `go vet ./internal/...`. Not run: stack e2e (`frontend/e2e/stack.spec.ts`, needs docker stack); no live Node-RED check.
- L8: Slice boundary: 3 work-unit commits, ~3.6k authored lines (b317317 service ~1.26k incl. ~480 test lines; a3a3daf handler/docs; b5ab7d5 frontend/OpenAPI incl. generated schema). Above the 400-line budget per slice; delivery shape (single PR vs chained) is the maintainer's choice. Nothing pushed.
