# Changelog

## Unreleased

## 1.0.0 - 2026-12-02

First stable release. It covers everything since `v1.0.0-rc.1` and keeps the
entries that were already listed for the release candidate. Read **Changed**
first: it lists the behavior changes and what to do about each one.

### Added

- **Restic off-host backups (#1105):** configure, schedule and manage Restic
  repositories from **Backups**, and restore a Restic snapshot through the same
  atomic restore pipeline as a local archive. The image ships a
  checksum-verified Restic. See `docs/operations/backups.md`.
- **Local JavaScript libraries (#1082):** upload a file, folder or ZIP, register
  it as a managed global alias and, for package folders, expose it to the
  Function node Modules tab. Admin API, Libraries UI, backup and restore
  coverage included.
- **Environment variables managed end to end (#1103):** listing variables is now
  side-effect free, `GET /api/env/effective` returns the effective view (Node-RED
  drift > dotenv > NRCC > container) with shadowing and role-aware masking, and
  changes are staged: `POST`/`DELETE /api/env`, bulk import and `PUT` dotenv only
  write the store and report `pendingRestart`; `POST /api/env/apply` restarts
  Node-RED once under the data-dir lock. The page shows drift (one-click Adopt)
  and pending-restart banners instead of importing on mount.
- **Managed Tailscale sidecar (#1080, #1104):** `docker compose --profile tailscale up -d`
  starts a `tailscale/tailscale` userspace-networking service in the nrcc network
  namespace, with its own `nrcc_tailscale` state volume, and the admin-only
  **Settings → Access / VPN** page connects, disconnects or logs out of a tailnet
  with an auth key (encrypted at rest, never returned or logged, audited). No host
  commands and no Funnel. The shipped compose pins the new `NRCC_TAILSCALE_SOCKET`
  (`/var/lib/tailscale/tailscaled.sock`) and the entrypoint hands the volume to
  `node-red`. See `docs/handbook/operator/tailscale-sidecar.md`.
- **Node-RED log viewer (#1086):** administrators get an in-app **Logs** page
  with bounded capture of the managed runtime's output, history and live streaming.
- **Node-RED appearance (#1095):** pick a theme preset or set custom editor
  colors from Editor Theme, with a live preview and a reset to Default.
  Presets install into the user dir before apply when missing.
- **`httpNodeCors` from the Security settings (#1093):** edit origins, methods,
  credentials and allowed headers for http-in endpoints. A hand-written block
  NRCC cannot model is shown read-only and preserved byte for byte. Wildcard
  origins with credentials are refused.
- **AI providers and review-first flow assistant (#1094):** OpenAI-compatible,
  Anthropic and native Ollama providers, an explicit private-HTTP opt-in, a
  configurable 1-300 second analysis timeout, and a Flows assistant (explain,
  suggest, audit, generate) that shows the redacted payload before anything is
  sent and never applies results automatically. Administrators only.
- **Refreshed brand mark (#1083):** the title-block mark replaces the contact
  mark in the app, favicons and docs.
- **Documentation restructured by reader task (#1119, #1123):** Compose setup and
  upgrades are consolidated, the handbook is organized by task, and the Pages
  site has current screenshots, navigation and footer attribution.
- Installing a library now activates it in settings.js: `functionExternalModules`
  is enabled and plain npm libraries are exposed in `functionGlobalContext` under
  their alias (guarded `require`, so a module that fails to load cannot stop
  Node-RED). Uninstall removes the NRCC-managed entry; operator-authored entries
  are preserved. The install `alias` field is no longer ignored.
- Node-RED's stdout and stderr now appear in the NRCC container log
  (`docker logs nrcc`), each line prefixed with `node-red: `, so a failed start
  (for example a syntax error in `settings.js`) explains itself. Previously the
  output was discarded (#1015).

### Changed

Behavior changes first; each says what to do.

- **First-run setup token (#1019, #1023, #1125):** the first administrator now
  needs a one-time setup token, and it is no longer written to the startup log.
  The log prints only the token file path; read the token with
  `docker compose exec -u node-red nrcc cat /data/.nrcc-setup-token` and copy the
  `token` value into the setup form. Scripts that scraped the log must read the
  file instead.
- **Backup download passphrase (#670, #1126):** the `?password=` query parameter
  on `GET /api/backups/{id}/download` is rejected with 400
  `PASSWORD_QUERY_UNSUPPORTED` and no archive is streamed. Send the passphrase in
  the `X-Backup-Password` header instead.
- **Boot refuses to start on a failed restore rollback (#1127):** when an
  interrupted backup restore cannot be rolled back, NRCC stops before Node-RED
  starts (`Cannot start: interrupted restore could not be rolled back: ...`)
  instead of running on a data directory that mixes the old and new backup set.
  Recovery now rolls back every `restore-staging-*` directory (newest first),
  takes the data-dir lock and treats a busy lock as an error; the journals stay
  for the next boot. Fix the cause and restart; see
  `docs/handbook/operator/troubleshooting.md`.
- **`409 RESTORE_PENDING` (#1128):** while a failed restore leaves its
  `restore-staging-*` journal in the data directory, NRCC refuses to create
  backups (manual and scheduled), restore, or apply settings with
  `409 RESTORE_PENDING`, and no longer restarts Node-RED on the mixed tree.
  Provider-snapshot restore, environment apply, local library changes, flow
  reverts and the runtime Start/Restart controls refuse the same way. Restart
  NRCC to let boot recovery roll the restore back.
- **MFA needs a stable `NRCC_ENCRYPTION_KEY` (#1131):** TOTP seeds in `mfa.json`
  (and so in every backup archive) are encrypted with `NRCC_ENCRYPTION_KEY`.
  Enrolment is refused (503 `MFA_ENCRYPTION_KEY_REQUIRED`) while the key is unset.
  Set it before enrolling and keep it stable. Plaintext seeds from
  `v1.0.0-rc.1` keep working and are encrypted on the enrolment's next write; with
  a missing or wrong key, verification fails closed and the stored enrolments are
  left untouched. Losing the key makes seeds unreadable: remove `mfa.json` and
  re-enrol (see the auth-surfaces guide).
- **TOTP codes are single-use (#1130):** an accepted code can no longer be reused
  within its validity window. NRCC records the last accepted time step per
  enrolment (`lastUsedStep` in `mfa.json`, optional so existing files load
  unchanged) and rejects codes at or below it, including the code that confirmed
  enrolment. Wait for the next code after enrolling.
- **Apply readiness waits for the deadline (#1011, #1134):** the readiness probe
  retries with a capped backoff until a 30 s deadline instead of six attempts
  (about 5 s). Set `NRCC_APPLY_READINESS_TIMEOUT` (a Go duration) on slow
  hardware; an invalid value stops the server at startup. A 502, 503 or 504 from
  Node-RED or a proxy is retried until the deadline instead of failing at once
  and rolling back a healthy settings change.
- **`/healthz` reports an exhausted restart budget (#1013):** once the managed
  Node-RED hits the 10-restart limit, `/healthz` returns 503 until a user start
  succeeds. A run of 5 minutes of stable uptime starts a fresh budget, and a
  Restart (UI, apply or env change) clears the flag. Point orchestrator
  healthchecks at `/healthz` knowing 503 means Node-RED is down for good.
- **Restore is atomic, exclusive and complete (#1024):** restore publishes the
  staged tree through a durable swap journal and rolls back a crashed or failed
  swap at boot. Restore, backup creation and apply share one data-dir lock
  (`nrcc-data-op.lock`), so they cannot run at the same time. Archives now carry
  every file NRCC owns (`.env`, `mfa.json`, `.config.runtime.json`, `uploads/`) and
  use manifest version 2; version 1 archives stay restorable. A restore
  reinstalls dependencies when `package.json` changed and confirms readiness
  before reporting success.
- **Interrupted settings apply is rolled back at boot (#1012, #1073):** a runtime
  apply records a `settings.js.pending-apply` marker before writing; at boot NRCC
  restores the snapshot it names before starting Node-RED, and an unmanaged
  Node-RED (`NRCC_MANAGE_NODE_RED=false`) is reloaded afterwards.
- **JSON stores reject unsupported schema versions (#1066):** a data file written
  by a newer schema is refused instead of being read and rewritten. Upgrade NRCC
  rather than downgrading over newer data.
- **Credential changes sign users out (#1020, #1074):** changing your own password
  (`PATCH /api/auth/users/{id}/password`) requires `currentPassword`; a missing or
  wrong value returns 401 `INVALID_PASSWORD` and counts toward the per-user login
  lockout. Every password change and MFA disable revokes all refresh sessions of
  the affected user; the device that made a self-service change gets a fresh
  session. The profile page asks for the current password, and the Users table
  sends admins to their profile to change their own.
- **Roles take effect immediately (#1124):** the access-token check uses the role
  stored for the user instead of the role signed into the token, so a demoted
  administrator loses admin rights on the next request instead of up to 15
  minutes later (a promotion applies the same way).
- **Viewer role restrictions (#1022):** `GET /api/env` masks
  non-encrypted values for non-admins, and `GET /api/flows/export` and
  `POST /api/ai/analyze/flow` require admin.
- **Login lockout is per address (#1021):** six failures lock that username only
  for the address that sent them; a slower limit of 30 failures per username in
  15 minutes still stops guessing from many addresses. MFA verify and the
  current-password check use the same buckets. Behind a trusted proxy, the
  client address is the rightmost `X-Forwarded-For` entry that is not a trusted
  proxy, so a client cannot pick its own bucket. The server logs one warning
  when `X-Forwarded-For` arrives and `NRCC_TRUSTED_PROXIES` is empty; set it if
  you run behind a proxy.
- **`/metrics` requires authentication (#671):** set `NRCC_METRICS_PUBLIC=true`
  to restore the unauthenticated behavior, for example when the metrics port is
  bound to a private network. Documented in `SECURITY.md`.
- **Refresh tokens are hashed (#669):** `sessions.json` no longer stores refresh
  tokens in cleartext. **Upgrade note:** sessions issued by a previous version
  become invalid; affected users sign in once more.
- **No more attaching to a foreign Node-RED (#1018):** with
  `NRCC_MANAGE_NODE_RED=true` (the default), start fails with "node-red port is
  already bound by a foreign process" when another process binds the Node-RED
  port; set `NRCC_MANAGE_NODE_RED=false` to run beside a Node-RED another
  supervisor owns. The `running (external)` status and the `EXTERNAL_NODE_RED`
  error are gone.
- **API success envelopes always carry `data` (#1085):** empty lists are now `[]`
  instead of a missing `data` key, which fixed the Environment Variables page
  showing its load error on an empty list. Error responses are unchanged.
- **Docker image platforms (#1010):** the image is built for `linux/amd64` and
  `linux/arm64` only (builder stages are cross-compiled, not emulated). On
  32-bit ARM, use the `nrcc-linux-armv7` binary.
- **Shutdown grace period (#1027):** the shipped compose sets
  `stop_grace_period: 15s`; keep it when copying the stack. NRCC gives active
  HTTP requests up to 5 seconds before stopping Node-RED.
- Update capability is derived from the managed Node-RED runtime, fails closed
  for unknown versions and unsupported installations, and explains image
  redeploys without suggesting npm as a whole-product upgrade. An update now
  checks it can run before taking its pre-update backup, so a refused update no
  longer evicts the oldest manual backup (#1017).
- Library install and uninstall change settings.js through the apply coordinator
  (snapshot, atomic write, restart, readiness, rollback) while Node-RED runs; a
  stopped runtime stays stopped (#1016).
- Backups are durable before retention runs (#1136): the rewritten archive is
  fsynced before the rename and the backup directory after it, and a failed sync
  fails the backup without pruning older archives.
- Release workflow (#1137, #1009, #1028): the install smoke runs after the image
  push and before the GitHub release is published, and the `release` job needs
  it, so a failing smoke leaves no release. The smoke fetches `docs/install.sh`
  at the released commit instead of `main`. The release is published only after
  the image is pushed, and Trivy blocks it on critical and high findings. See
  `docs/release-packaging.md`.
- Frontend: Tailwind CSS 4 with its Vite integration and daisyUI 5, preserving
  the corporate themes. Styling browser floor: Safari 16.4, Chrome 111,
  Firefox 128.

### Fixed

- Stale API types (#1138): regenerated `frontend/src/shared/api/schema.ts` from
  `docs/openapi.yaml` (adds `/api/libraries/local*`) and added a CI drift check
  that fails when the generated file differs from a fresh `pnpm gen:api`.
- Lost update on the legacy `settings.js` save path (#1135): the revision check
  and the write now run under the data-dir lock, so a concurrent save or a
  library-install fallback gets a busy or revision-mismatch error instead of
  silently overwriting the other change.
- Audit events from signed-in requests now record who acted (#1132): backup
  create, delete, restore and download, environment variable changes, file
  upload and delete, and the update apply were written with an empty `actor`.
  Unauthenticated events (login failures, setup) are unchanged.
- Writes of `settings.js`, `.env`, `backup_config.json` and `backup_events.json`
  are atomic, a torn `backup_events.json` reads as an empty log, and saves keep
  working when `DATA_DIR` is reached through a symlink (#1016).
- Stop during restart backoff is honoured, so an operator Stop or the restore
  quiesce is not undone by a delayed relaunch (#1014), and Node-RED output is
  fully drained before the process wait returns (#1015).
- Expired and revoked refresh sessions are pruned daily (#1025).
- Concurrent session refreshes during authentication bootstrap and API 401
  recovery are coalesced, so a reload no longer signs users out.
- Node-RED CLI version output is normalized so version detection and the
  configuration compatibility gate recognize Node-RED 5 runtimes.
- v1 readiness hardening (#1027): unknown-account logins cost the same as known
  ones, a legacy MFA-scoped refresh cookie no longer shadows the root cookie,
  npm package names with URLs, aliases or file paths are rejected, backup
  summaries no longer decompress payloads, and restarting NRCC does not create a
  duplicate flow version.

### Security

- **Setup token not logged (#1125)** and **MFA seeds encrypted at rest (#1131)**
  and **single-use TOTP codes (#1130)**: see Changed.
- **AI request redaction (#1133):** now covers credentials inside string values:
  URL userinfo (`mqtt://user:pw@host`), secret query parameters (`?api_key=`),
  quoted secrets in function node code, `Basic` and `Bearer` tokens in any
  string, and `APIKEY=` environment lines. Ordinary text is sent unchanged.
- **Content-Security-Policy (#1027):** `script-src` no longer allows
  `'unsafe-inline'`.
- **Harden authentication setup:** an atomic one-time recovery token, guarded
  re-bootstrap, normalized throttling, and TLS-aware cookies.
- **Frontend dependencies:** PostCSS, fflate, Vitest and @vitest/mocker, and
  js-yaml updated to patched releases for five moderate package records; the
  `undici` and `brace-expansion` override floors raised for four HIGH
  advisories; the Tailwind 3 `braces` advisory route removed with the Tailwind 4
  move; the `minimatch` override raised to `>=11.0.7` for GHSA-cf2h-pxjq-68xw
  (dev tooling only, reached through eslint) (#1151).
