# Changelog

## Unreleased

- **Fix — stale API types (#1138):** regenerated
  `frontend/src/shared/api/schema.ts` from `docs/openapi.yaml` (adds
  `/api/libraries/local*`) and added a CI drift check to the frontend job that
  fails when the generated file differs from a fresh `pnpm gen:api`.
- **Security — MFA seeds encrypted at rest (#1131):** TOTP seeds in `mfa.json`
  (and so in every backup archive) are now encrypted with `NRCC_ENCRYPTION_KEY`.
  Enrolment is refused while the key is unset. Plaintext seeds from
  `v1.0.0-rc.1` keep working and are encrypted on the enrolment's next write; with a
  missing or wrong key, verification fails closed and the stored enrolments are left
  untouched. Losing the key makes seeds unreadable: remove `mfa.json` and re-enrol
  (see the auth-surfaces guide).
- **Security — operator-facing behavior change:** the first-run setup token is
  no longer written to the startup log (#1125). The log now prints only the
  token file path; read the token with
  `docker compose exec -u node-red nrcc cat /data/.nrcc-setup-token` and copy the `token`
  value into the setup form. Setup docs, the setup form copy (en/es) and the
  acceptance scripts read the file instead of the log.
- **Security — TOTP replay (#1130):** an accepted TOTP code can no longer be
  reused within its validity window. NRCC records the last accepted time step per
  enrolment (`lastUsedStep` in `mfa.json`, optional so existing files load
  unchanged) and rejects codes at or below it, including the code that confirmed
  enrolment; the check and its write are atomic, so concurrent logins with the
  same code cannot both succeed. Wait for the next code after enrolling.
- Release workflow (#1137): the install smoke now runs after the image push and before
  the GitHub release is published, and the `release` job needs it, so a failing smoke
  leaves no release. The smoke fetches `docs/install.sh` at the released commit
  instead of `main`. See `docs/release-packaging.md`.
- Backups are now durable before retention runs (#1136): the rewritten archive is fsynced before the rename and the
  backup directory after it, and a failed sync fails the backup
  without pruning older archives. See `docs/operations/backups.md`.
- Apply readiness probe keeps retrying when Node-RED or a proxy answers 502, 503 or
  504 until the readiness deadline, instead of failing on the first such answer and
  rolling back a healthy settings change (#1134).
- **Security:** AI request redaction now covers credentials inside string
  values (#1133): URL userinfo (`mqtt://user:pw@host`), secret query parameters
  (`?api_key=`), quoted secrets in function node code, `Basic` and `Bearer`
  tokens in any string, and `APIKEY=` environment lines.
  Ordinary text is sent unchanged.
- Audit events from signed-in requests now record who acted (#1132): backup
  create, delete, restore and download, environment variable changes, file
  upload and delete, and the update apply were written with an empty `actor`.
  The audit log now fills it from the caller's session; unauthenticated events
  (login failures, setup) are unchanged.
- Fixed a lost update on the legacy `settings.js` save path (#1135): the revision
  check and the write now run under the data-dir lock, so a concurrent save or a
  library-install fallback gets a busy or revision-mismatch error instead of
  silently overwriting the other change.
- **Behavior change:** boot now stops, before Node-RED starts, when an
  interrupted backup restore cannot be rolled back (`Cannot start: interrupted
  restore could not be rolled back: ...`), instead of logging and running on a
  data directory that mixes the old and new backup set. Recovery now rolls back
  every `restore-staging-*` directory (newest first), takes the data-dir lock
  and treats a busy lock as an error; the journals stay for the next boot. See
  `docs/handbook/operator/troubleshooting.md` (#1127).
- **Security — breaking change for API clients (#1126):** the deprecated
  `?password=` query parameter on `GET /api/backups/{id}/download` is now
  rejected with 400 `PASSWORD_QUERY_UNSUPPORTED` (no archive is streamed);
  send the passphrase in the `X-Backup-Password` header instead.
- **Security:** role changes now take effect immediately. The access-token check
  uses the role stored for the user instead of the role signed into the token, so
  a demoted administrator loses admin rights on the next request instead of
  keeping them for up to 15 minutes (a promotion applies the same way) (#1124).
- Optional managed Tailscale sidecar (#1080): `docker compose --profile tailscale up -d`
  starts a `tailscale/tailscale` userspace-networking service in the nrcc network
  namespace, with its own `nrcc_tailscale` state volume, and the admin-only
  **Settings → Access / VPN** page connects, disconnects or logs out of a tailnet
  with an auth key (encrypted at rest, never returned or logged, audited). No host
  commands and no Funnel. The shipped compose pins the new `NRCC_TAILSCALE_SOCKET`
  (`/var/lib/tailscale/tailscaled.sock`) and the entrypoint hands the volume to
  `node-red`. See `docs/handbook/operator/tailscale-sidecar.md`.
- **Security — behavior change:** failed logins no longer lock an account
  everywhere. Six failures lock that username only for the address that sent
  them; a slower limit of 30 failures per username in 15 minutes still stops
  guessing from many addresses. MFA verify and the current-password check of
  a password change use the same buckets. Behind a trusted proxy, the client
  address is now the rightmost `X-Forwarded-For` entry that is not a trusted
  proxy, so a client can no longer pick its own rate-limit bucket. The server
  logs one warning when `X-Forwarded-For` arrives and `NRCC_TRUSTED_PROXIES`
  is empty (#1021).
- **Security — behavior change:** changing your own password
  (`PATCH /api/auth/users/{id}/password`) now requires `currentPassword`; a
  missing or wrong value returns 401 `INVALID_PASSWORD`, and wrong values count
  toward the per-user login lockout. Every password change and every MFA
  disable now revokes all refresh sessions of the affected user, so a stolen
  refresh cookie stops working; the device that made a self-service change gets
  a fresh session. The profile page asks for the current password, and the
  Users table sends admins to their profile to change their own password (#1020).
- **Behavior change:** NRCC no longer attaches to a Node-RED it did not
  start. With `NRCC_MANAGE_NODE_RED=true` (the default), start now fails with
  "node-red port is already bound by a foreign process" when another process
  binds the Node-RED port; set `NRCC_MANAGE_NODE_RED=false` to run beside a
  Node-RED another supervisor owns. The broken attach mode marked the runtime
  running without a process, so a later stop did nothing and a start crashed.
  The `running (external)` status and the `EXTERNAL_NODE_RED` error are gone.
- Node-RED's stdout and stderr now appear in the NRCC container log
  (`docker logs nrcc`), each line prefixed with `node-red: `, so a failed start
  (for example a syntax error in `settings.js`) explains itself. Previously the
  output was discarded.
- Installing a library now activates it in settings.js: `functionExternalModules`
  is enabled and plain npm libraries are exposed in `functionGlobalContext` under
  their alias (guarded `require`, so a module that fails to load cannot stop
  Node-RED). Uninstall removes the NRCC-managed entry; operator-authored entries
  are preserved. The install `alias` field is no longer ignored.
- Align the frontend on Tailwind CSS 4 with its Vite integration and daisyUI 5,
  preserving the corporate themes and setting the styling browser floor to Safari
  16.4, Chrome 111, and Firefox 128. The Tailwind 3 braces advisory route is removed.
- **Security — frontend dependencies:** updated PostCSS, fflate, Vitest and
  @vitest/mocker, and js-yaml to patched releases for five moderate package
  records. The separate HIGH advisory affecting `braces` remains unresolved.
- **Security — frontend dependencies:** raised the `undici` and
  `brace-expansion` override floors to address four HIGH advisories.
  The separate HIGH advisory affecting `braces` remains unresolved.
- **Security — frontend dependencies:** raised the `minimatch` override to
  `>=11.0.7` for GHSA-cf2h-pxjq-68xw (dev tooling only, reached through eslint).
- Derive update capability from the managed Node-RED runtime, fail closed for
  unknown versions and unsupported installations, and explain image redeploys
  without suggesting npm as a whole-product upgrade.
- Coalesce session refreshes during authentication bootstrap and API 401 recovery,
  preventing concurrent refresh-cookie rotation from signing users out on reload.
- Normalize Node-RED CLI version output so version detection and the existing
  configuration compatibility gate recognize Node-RED 5 runtimes.
- Harden authentication setup with an atomic one-time recovery token,
  guarded re-bootstrap, normalized throttling, and TLS-aware cookies.
- **Security — refresh tokens (#669):** `sessions.json` no longer stores
  refresh tokens in cleartext. The persisted session id is now
  `sha256(token)`; the raw token is returned to the client and never
  written to disk. Validation and revocation hash the incoming token
  and compare with `subtle.ConstantTimeCompare`. **Upgrade note:** any
  sessions issued by a previous version become invalid; affected users
  will be signed out and must re-authenticate once. This is a one-time
  forced re-login.
- **Security — `/metrics` (#671):** the Prometheus endpoint now requires
  authentication by default. Set `NRCC_METRICS_PUBLIC=true` to opt back
  into the previous unauthenticated behaviour (e.g. when the metrics
  port is bound to a private network). Documented in `SECURITY.md`.
- **Security — backup encryption password (#670):** the passphrase used
  to wrap a backup archive is no longer accepted as a `?password=…`
  query parameter (which would have landed in proxy access logs and
  browser history). Pass it in the `X-Backup-Password` request header
  instead. The query-parameter form is still accepted for one release
  cycle and emits a deprecation warning in the server log.
- **Fix — failed restore rollback (#1128):** while a failed restore left its
  `restore-staging-*` journal in the data directory, NRCC now refuses to create
  backups (manual and scheduled), restore, or apply settings with
  `409 RESTORE_PENDING`, and no longer restarts Node-RED on the mixed tree.
  Provider-snapshot restore, environment apply, local library changes, flow
  reverts and the runtime Start/Restart controls refuse the same way.
  Restart NRCC to let boot recovery roll the restore back.
  instead. The query-parameter form is rejected with 400 (#1126).
