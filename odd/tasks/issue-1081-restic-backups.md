# Issue #1081 — Restic off-host backups
Branch: `feat/1081-restic-backups`. Delivery forecast: >400 authored lines; source units should target about 400 authored lines as advisory only.
Risk: items 1, 2, 3 and 5; ask-on-risk only at publication.

## Specs

### S1 — Image and release
- Ship a pinned, checksum-verified `restic` binary in the runtime image, plus a release-time version check.
- Acceptance: The image contains a pinned `restic`, and the release pipeline verifies it.

### S2 — Repository types, encryption, configuration and credentials
- **Backups > Off-host (Restic)** card (admin only):
  - Repository type and URL: local path, SFTP, S3-compatible (endpoint, bucket, access key), B2, REST server.
  - Repository password and backend credentials, stored encrypted with `NRCC_ENCRYPTION_KEY`. The API never returns them.
- **Config precedence**: UI config persisted in the data volume. `NRCC_RESTIC_*` env is kept only as a bootstrap, mirroring the AI config model (env used until a persisted config exists).
- Acceptance: Credentials are encrypted at rest, never returned by the API, and never logged (tests).

### S3 — Admin repository lifecycle
- Provide **Initialize repository** when it is empty, and **Test connection** in the **Backups > Off-host (Restic)** card (admin only).
- Acceptance: An admin can configure, initialize and test a Restic repository from the Backups page, with no environment variables.

### S4 — Schedule, retention and status
- Schedule (reuse the backup scheduler) and retention policy (`forget --keep-daily/weekly/monthly` plus `prune`).
- Status: last run, result, snapshot count, repository size.
- Acceptance: Scheduled Restic backups run with the configured retention, and status is visible in the UI.

### S5 — Snapshot list and atomic restore
- Snapshot list with restore through the existing atomic restore path (#1024).
- Acceptance: Restoring from a Restic snapshot uses the existing atomic restore path.

### S6 — Documentation
- Update `env-contract.md` and the backup docs.

## Tasks

- T1 [done] S1 (runtime/release): ship the pinned checksum-verified binary and release-time version check; route: runtime image/release pipeline; commit: `44095b4` (66 release workflow tests; local linux/amd64 image ran pinned Restic 0.20.0, job-1).
- T2 [done] S2 (encrypted persisted provider/fallback): persist encrypted provider configuration and retain `NRCC_RESTIC_*` as bootstrap until persisted config exists; route: backend config/provider; commit: `962c3b3` (legacy conversion exact test passed in parent; independent env contract: 9 passed).
- T3 [done] S3 (admin lifecycle endpoints): implement admin configure, initialize and test flows; route: backend API; commit: `962c3b3`.
- T4 [done] S4 (scheduler/status): reuse scheduling, apply retention and expose backup status; route: backend scheduler/API; commit: `962c3b3`.
- T5 [done] S5 (atomic restore): list snapshots and restore through #1024's existing atomic path; route: backend restore; commit: `1af9328`.
- T6 [done] S2–S5 (Backups UI): add the admin-only Off-host (Restic) card for configuration, lifecycle, scheduling, status, snapshots and restore; route: frontend Backups page; commit: `4c52c76`.
- T7 [done] S6 (operator docs): update `env-contract.md` and backup documentation; route: docs; commit: `e551642`.

## Log

- L1: Resuelve la issue #1081
- T2 verification note (historical checkpoint): focused tests passed; the independent verifier was offline with a Go-version mismatch. T2 was pending at that checkpoint and is completed per the delivery record below.
- T3 verification note (historical checkpoint): parent-reported behavioral checks passed; parent job-2 exited 0 using the shipped binary. T3 was pending for scoped recheck and commit at that checkpoint and is completed per the delivery record below.
- Delivery record: feature scope S1–S5 and documentation S6 are done. Commit boundaries: T1 `44095b4`; T2–T4 `962c3b3`; T5 `1af9328`; T6 `4c52c76`; T7 docs `e551642`. Total delivery is 3,701 lines before this tracker update; backend T2–T4 exceeds the advisory per-unit line budget. PR shaping is deferred until permission/publication.
- Verification evidence: 66 release workflow tests; local linux/amd64 image ran pinned Restic 0.20.0 (job-1). T2 legacy-conversion exact test passed in parent and independent env-contract suite passed 9 tests. Focused Go Restic/atomic/authz/env suites passed; internal/service full suite with shipped Restic passed (job-9 focused exit 0). Real retention test, including preservation of untagged snapshots, and real archive restore passed. Focused SFTP/initialize/test browser mock passed. TypeScript check passed; final frontend unit suite: 826 passed, 1 skipped; Playwright: 64 passed, 3 skipped; frontend build passed (job-10 before the last type-only fix; worker reran tsc, 68 backup tests, and build after that fix).
- Go suite qualification: the cross-feature full Go suite is not all-green. It failed on the same baseline `TestSaveConfig_WritesExplicitRuntimeSettingsAndRestarts` failure (job-6); job-9 internal/service full run exited 1 only for the handler baseline issue. These are recorded as failures, not passes.
- Coverage limits: no live remote repository or arm64 runtime test; no publication. Commit references above mark the implementation/review boundaries.
