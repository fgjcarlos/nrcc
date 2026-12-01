# Troubleshooting

> **Quick path:** Find the matching symptom, run its diagnosis, apply the fix, and verify. For a known recurring scenario, follow the [operator playbook](playbook.md); for a complete recovery procedure, see [Operate](../../sections/operate.md).

> **Symptom → diagnosis → fix → verification.** This page is the
> diagnosis layer between the [playbook](playbook.md) (which
> solves recurring scenarios) and the [`../glossary.md`](../glossary.md)
> (which defines terms). Use it when the symptom does not match
> one of the playbook's eight scenarios.

## How to use this page

1. Find the symptom in the index.
2. Run the diagnosis command.
3. Apply the fix.
4. Run the verification command.
5. If the fix does not stick, follow the postmortem pointer.

The index is sorted by the layer of the stack the symptom lives
in:

- **Browser** — the operator sees the symptom in the UI.
- **NRCC** — the operator sees it in the audit log or the JSON
  API.
- **Node-RED** — the operator sees it on the Node-RED side
  (`/healthz`, editor, dashboard).

## Browser-layer symptoms

### The structured UI shows "Cannot reach NRCC"

**Diagnosis.**

```
curl -sI http://<nrcc-host>:8080/healthz
```

If the request times out, NRCC is unreachable from the browser's
network. If it returns `200 OK`, the issue is between the browser
and NRCC (often a reverse proxy). A `503 Service Unavailable` means
NRCC is up but the Node-RED it manages crashed repeatedly and NRCC
gave up restarting it; see
[`/healthz` returns 503](#healthz-returns-503).

**Fix.**

- NRCC unreachable: `docker ps | grep nrcc` and `docker logs
  <nrcc> --tail 50`.
- Reverse proxy: check the proxy logs for the request and the
  NRCC response.

**Verification.** The browser banner turns green within the next
poll (typically 5 seconds).

### `/healthz` returns 503

NRCC restarts a crashed Node-RED with backoff, up to 10 times. Only
crashes close together count: once Node-RED has run for 5 minutes,
its next crash starts a fresh budget. When the budget is spent, NRCC
logs `node-red crashed 10 times — giving up automatic restarts` and
`/healthz` returns 503, so Docker marks the container unhealthy.

**Fix.** Read `docker logs <nrcc>` for the crash cause, fix it, then
start or restart Node-RED from the NRCC UI. The first successful
manual start or restart returns `/healthz` to 200. If the log shows
`node-red auto-restart failed`, NRCC could not launch Node-RED at
all (for example, a missing binary); `/healthz` also returns 503.

### The structured UI shows "Audit log full"

**Diagnosis.** Same as
[playbook scenario 5](playbook.md#scenario-5-audit-log-fills-the-disk).

### A typed form field is missing

**Diagnosis.** The field is unmanaged. See
[`playbook § scenario 8`](playbook.md#scenario-8-operator-cannot-find-a-settingsjs-field).

## NRCC-layer symptoms

### The audit log shows `apply.failure` with `failure_stage=validate`

**Diagnosis.**

```
docker exec -it <nrcc> tail -n 1 /data/audit.jsonl | jq
```

Look at `.cause`. The pipeline rejected the proposed content.
See
[`../configuration/apply-pipeline.md § failure modes`](../configuration/apply-pipeline.md#failure-modes-and-what-the-operator-sees).

**Fix.** Per
[`playbook § scenario 2`](playbook.md#scenario-2-apply-pipeline-refuses-with-failure_stagevalidate).

### The audit log shows `apply.failure` with `failure_stage=backup`

**Diagnosis.** Disk full or backup directory not mounted.

```
df -h /data
mount | grep /data
```

**Fix.** Free disk or mount the backup directory. Re-apply.

### The audit log shows `apply.failure` with `failure_stage=write`

**Diagnosis.** `AtomicWriteSettings` failed. Almost always a
disk-full or permission error.

**Fix.** Same as the backup failure above. Re-apply.

### The audit log shows `apply.failure` with `failure_stage=audit`

**Diagnosis.** Audit hook failed (panic or disk full on the
audit log itself).

**Fix.** Per
[`playbook § scenario 5`](playbook.md#scenario-5-audit-log-fills-the-disk)
and
[`playbook § scenario 7`](playbook.md#scenario-7-applysuccess-is-missing-from-the-audit-log).

### NRCC returns `503 Service Unavailable` for every endpoint

**Diagnosis.**

```
docker logs <nrcc> --tail 100 | grep -iE "panic|fatal|migration"
```

**Fix.**

- Migration failure: `docker exec -it <nrcc> nrcc migrate
  status` and consult the error.
- Panic: capture the stack trace and open an issue.

### NRCC exits at boot with "interrupted restore could not be rolled back"

A backup restore died while publishing its files, and the next boot could
not undo it. NRCC refuses to start (and does not start Node-RED) because the
data directory may mix files from the old and the new backup set.

**Diagnosis.** The fatal line names the `restore-staging-*` directory and the
cause (a read-only or full volume, an unreadable file, or "another restore,
backup or apply is in progress" when a second NRCC process holds the data
directory lock).

```
docker logs <nrcc> --tail 100 | grep "interrupted restore"
ls <data-dir> | grep restore-staging-
```

A lock failure names the lock file (`nrcc-data-op.lock`) instead of a staging
directory. With a container restart policy (`restart: unless-stopped` and
similar), NRCC keeps restarting and failing the same way until the cause is
fixed.

**Fix.** Remove the cause (free space, fix permissions, stop the other
process) and start NRCC again: every `restore-staging-*` directory is rolled
back on boot, newest first. Do not delete the directories by hand; their
journals are what puts the previous files back.

## Node-RED-layer symptoms

### The editor returns `401 Unauthorized` for everyone

**Diagnosis.** `adminAuth` changed; the bcrypt hash is wrong;
or `adminAuth` was removed and the default open-editor state
takes over (which would be `200 OK`, not `401`).

**Fix.** Per
[`playbook § scenario 1`](playbook.md#scenario-1-locked-out-of-the-editor-after-a-adminauth-edit).

### The editor returns `404 Not Found`

**Diagnosis.** `httpAdminRoot` is set to `false`, or
`disableEditor` is `true`, or the wrong port is configured.

```
curl -sI http://<host>:1880/ | head -1
```

**Fix.** Reset the affected field through the NRCC UI. Restart
Node-RED.

### Node-RED logs `Error: Cannot find module 'X'`

**Diagnosis.** An `npm install` was run outside of NRCC; the
resulting `package.json` was overwritten by the next NRCC edit
because the unmanaged `nodesDir` was preserved but the
managed `functionGlobalContext` was not.

**Fix.** Re-install the module inside the NRCC-controlled
directory. Operators should not run `npm install` against
`~/.node-red` directly; that path is managed by NRCC.

### Node-RED logs `Error: EACCES: permission denied`

**Diagnosis.** The container is running as a non-root user but
the mounted volume is owned by root.

**Fix.** Chown the mounted volume to the container's UID:GID.
The recommended UID is `1000` (the Node-RED default).

### Node-RED readiness probe fails after a restart

**Diagnosis.**

```
docker logs <nrcc> --tail 200 | grep "node-red:" | grep -iE "ready|listen|error"
```

Common causes:

- The port is wrong (`uiPort` mismatch).
- The `httpNodeRoot` collides with a static path.
- `credentialSecret` was changed without rotating
  `credentials.json`.

**Fix.** Per
[`playbook § scenario 3`](playbook.md#scenario-3-node-red-does-not-come-back-after-a-restart).

### Runtime apply recovery failed

**Diagnosis.** The audit contains `apply.rollback.failed`; inspect
`apply_rollback_stage`, `apply_rollback_action`, and
`apply_rollback_error`. Recovery can fail while restoring bytes or
structured state, restarting the selected runtime, or checking
readiness. A failed recovery is not evidence that the previous
configuration is usable.

**Fix.** Stop further applies. Inspect the active `settings.js`,
structured configuration, backup identified by the audit event,
and the same runtime authority's logs. Restore the known-good state
using the deployment's documented, authority-specific procedure,
then verify its actual readiness endpoint before resuming applies.
Do not edit or delete referenced TLS key/certificate files as part
of settings recovery; they are not in the apply write-set. If the
runtime remains unavailable, escalate with the audit events and
logs for operator intervention.

**Verification.** Confirm restored settings and structured fields,
then probe the selected Node-RED admin endpoint and confirm the
matching runtime is ready. The failed apply remains a failure even
if manual recovery succeeds.

### Backups, restores and applies return `409 RESTORE_PENDING`

**Diagnosis.** A restore failed while publishing files and its
immediate rollback failed too (for example the volume was full or
failing), so the data directory may hold a mix of the old and the new
set. The `restore-staging-*` directory in the data directory is the
journal that lets NRCC finish the rollback. Until it is recovered, NRCC
refuses to create backups (manual and scheduled), restore, and apply
settings, and it leaves Node-RED stopped instead of restarting it on the
mixed tree. The same `409 RESTORE_PENDING` answers these operations: remote
(provider) snapshot restore, environment apply, local library register and
remove, flow version revert, and **Start** / **Restart** of Node-RED from the
runtime controls. The scheduler shows "automatic backup skipped" and does not
write an archive, so older good backups are not pruned.

**Fix.** Fix the underlying cause (free disk space, check the volume),
then restart NRCC. Boot recovery rolls the interrupted restore back to
the previous set. Do not delete the `restore-staging-*` directory by
hand: it holds the previous version of every file the restore replaced.

**Verification.** After the restart the `restore-staging-*` directory is
gone and a new backup or apply succeeds.

## Cross-layer symptoms

### Two operators see different revisions for the same file

**Diagnosis.** Operator A and Operator B loaded the editor at
different times; the underlying `settings.js` changed between
their loads.

```
docker exec -it <nrcc> sha256sum /data/settings.js
```

**Fix.** The structured UI forces a re-fetch when the revision
in memory does not match the revision on disk. The operator who
edited last is correct; the other operator must refresh.

### A `flows.json` change disappeared after a Node-RED restart

**Diagnosis.** NRCC does not touch `flows.json`. The change
disappeared because Node-RED rejected the file at startup
(`flows.json` could not parse).

**Fix.** This is a Node-RED issue, not an NRCC one. Open the
Node-RED log, find the parse error, fix the file in the editor.

### Secret rotation

NRCC uses three secrets:

- `JWT_SECRET` — signs the operator's cookie.
- `DATA_ENCRYPTION_KEY` — encrypts the user store.
- `credentialSecret` (Node-RED) — encrypts Node-RED
  `credentials.json`.

Each has a different rotation policy:

- `JWT_SECRET`: rotating it logs every operator out once. Plan
  for the brief outage. Re-login is automatic on next request.
- `DATA_ENCRYPTION_KEY`: rotating it locks out every operator and
  the NRCC refuses to boot. Re-encrypt the user store first;
  see the migration guide in
  [`../governance/ownership.md`](../governance/ownership.md).
- `credentialSecret`: rotating it invalidates every stored
  Node-RED credential. Re-issue credentials before rotating.

## Related

- [`playbook.md`](playbook.md) — the eight recurring scenarios.
- [`support-matrix.md`](support-matrix.md) — what NRCC
  guarantees.
- [`../configuration/apply-pipeline.md`](../configuration/apply-pipeline.md)
  — the audit log shape.
- [`../security/auth-surfaces.md`](../security/auth-surfaces.md)
  — per-surface failure attribution.
