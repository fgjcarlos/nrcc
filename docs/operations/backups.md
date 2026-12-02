# Off-host Restic backups

Use the admin **Backups > Off-host (Restic)** panel to copy NRCC's local backup archives into an encrypted Restic repository. Local archives remain the primary backup artifact and continue to follow the existing local backup policy; a remote upload failure does not delete or invalidate one.

## Configure and verify

1. Open **Backups > Off-host (Restic)** as an administrator and enable/configure the repository.
2. Select one of the supported repository forms:
   - **Local**: an absolute filesystem path.
   - **SFTP**: `sftp://host/absolute/path`. Do not include a username/password, query, or fragment in the URL. You may optionally provide an SSH username, private key, and `known_hosts` content together; when configured, NRCC requires all three and enforces strict host-key verification. The identity files are kept only for the Restic invocation under `/dev/shm` (which must be tmpfs), then removed. If you leave all three unset, NRCC continues to use the operator's external SSH configuration/environment.
   - **S3-compatible**: HTTPS endpoint, bucket, access key, and secret key.
   - **B2**: bucket, account ID, and application key.
   - **REST**: HTTPS URL without embedded credentials, query, or fragment. Basic authentication is optional; provide both username and password, or neither.
3. Enter the repository password and, where required, backend credentials. For REST basic authentication, use the optional username/password pair. Save the configuration.
4. For an empty repository, choose **Initialize repository** once. Then choose **Test connection** to confirm NRCC can read it.

NRCC validates and maps the forms above to Restic. The configured backend must be reachable and correctly set up; provider accounts, endpoint behavior, server-side permissions, network access, and any backend-side requirements are the operator's responsibility. This guide makes no claims about backend or authentication forms beyond the ones NRCC exposes and validates.

## Encryption and key preservation

NRCC encrypts saved repository passwords and backend credentials, and the TOTP seeds in `mfa.json` (so backup archives carry ciphertext only, #1131), using `NRCC_ENCRYPTION_KEY`; API responses never return credential values. Preserve the same key securely across container recreation, upgrades, and data-volume recovery. If it is lost or changed, persisted credentials cannot be decrypted, and users with MFA enrolled cannot sign in until an administrator removes `mfa.json` and they re-enrol (see [auth surfaces](../handbook/security/auth-surfaces.md)). When editing the same repository target, leaving a secret field empty retains its current saved value, including the SFTP username, private key, and `known_hosts` content or REST authentication pair. The target is determined by repository type and repository/endpoint/bucket fields. Changing any of those fields is a replacement: empty credential fields then do not carry over the previous target's credentials; provide credentials for the new target as needed.

## Scheduling, local copies, and retention

There is no separate Restic calendar. NRCC reuses the existing backup scheduler and its configured schedule. When a scheduled (or manually triggered) backup runs, NRCC first writes the normal local archive under `<DATA_DIR>/backups/`, then uploads that archive to the configured Restic repository. A failed remote push is recorded separately; it does not roll back or remove the local archive. Local archives continue to be managed by the local backup policy regardless of remote retention settings.

A local archive is reported as created only after the published file and its directory entry have been flushed to disk (fsync). Local retention pruning runs only after that point, so a power loss right after a backup cannot leave a truncated newest archive next to an already-deleted older one. If the flush fails, the backup returns an error, the new archive is removed, and no older archive is pruned.

Restic retention is opt-in and is independent of the local archive policy. Set any positive daily, weekly, or monthly keep count to enable remote retention. When all three counts are zero (the default), NRCC runs neither `forget` nor `prune`, so it never removes remote snapshots through retention. When enabled, `forget` is scoped to snapshots tagged `nrcc` and groups them together regardless of the archive paths (including legacy paths), followed by `prune` to reclaim unreferenced data. Treat the `nrcc`-tagged snapshots in each repository as one retention stream: only one NRCC deployment should manage that tagged stream per repository. Other untagged snapshots are not subject to NRCC's `forget` policy.

## Status and restore

The Restic status area reports the latest recorded remote/local backup outcome and the live number and raw-data size of NRCC-tagged remote snapshots, along with configured retention counts. A remote repository must be readable to obtain live snapshot statistics. A remote push or retention failure does not mean the local archive was lost; inspect the local Backups list and status separately.

Choose a Restic snapshot from the Backups page to restore it. Restic restore is handled through NRCC's existing atomic restore path and remains constrained to the configured data-volume restore boundary. Follow the UI's restore confirmation and restart guidance; do not restore directly over a live data directory with a separate Restic command.

## Legacy environment bootstrap

`NRCC_RESTIC_REPO`, `NRCC_RESTIC_PASSWORD` or `NRCC_RESTIC_PASSWORD_FILE`, `NRCC_RESTIC_BINARY`, and `NRCC_RESTIC_CACHE_DIR` are retained for legacy deployments. The repository and one password input are needed to activate that bootstrap. Bootstrap settings are read at startup and are used only when no persisted `<DATA_DIR>/restic_config.json` exists; a persisted configuration takes precedence even when disabled. The canonical `docker-compose.yml` forwards none of these variables, so putting them in the stack's `.env` does nothing. For the canonical stack, use the Backups UI instead. See the complete [environment variable contract](../configuration/env-contract.md#restic-bootstrap-and-persisted-configuration).
