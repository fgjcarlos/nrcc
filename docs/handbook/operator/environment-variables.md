# Environment variables for Node-RED

> **Quick path:** Add or edit flow variables on NRCC's Environment page, then use Apply to restart Node-RED once. Values are staged until apply; when Node-RED is stopped, the next start receives them. For NRCC bootstrap variables, use the [environment contract](../../configuration/env-contract.md).

> **One model, managed from NRCC.** You add, edit and delete the
> variables your flows read with `env.get` on the **Environment** page.
> There is no compose edit and no host `.env` change. Changes are
> staged, then delivered to Node-RED together by one apply.

For the NRCC process's own bootstrap variables (`PORT`, `JWT_SECRET`,
`NRCC_*`) see
[`docs/configuration/env-contract.md`](../../configuration/env-contract.md).
This page covers the variables Node-RED receives. The optional
Tailscale sidecar adds `NRCC_TAILSCALE_SOCKET` (an NRCC bootstrap
variable pinned by the shipped compose; Node-RED does not receive it):
see [`tailscale-sidecar.md`](tailscale-sidecar.md).

## Where a variable can come from

A flow sees the first layer that defines a name. Highest priority first:

| # | Source (UI chip) | Where it lives | Who edits it |
|---|------------------|----------------|--------------|
| 1 | **Node-RED** (`node-red`) | `env` list of the `global-config` node in `flows.json` that NRCC does **not** manage | Node-RED editor |
| 2 | **dotenv** (`dotenv`) | `<DATA_DIR>/.env` | Dotenv tab (advanced) |
| 3 | **NRCC** (`nrcc`) | NRCC's store in `<DATA_DIR>/config.json`; secrets are AES-256-GCM encrypted | Environment page |
| 4 | **container** (`container`) | The NRCC process environment (Compose `environment:`) | Compose file |

The Environment page lists one row per variable defined in layers 1–3,
with its effective value, its source and the lower layers it
**overrides** (shown as "shadows"). Container variables appear only as
a shadow of a listed variable. They are never listed on their own, so
host and NRCC secrets such as `JWT_SECRET` stay out of the UI.

An empty installation shows an empty state, not an error.

## Viewing is free of side effects

Opening the page only issues `GET` requests. It never restarts
Node-RED, never writes a file and never runs a host command
(`GET /api/env` and `GET /api/env/effective`).

Masking follows the caller's role:

- Encrypted (secret) values are blank for everyone.
- Container values are always shown as `********`.
- Viewers see every other non-empty value, including shadowed ones, as
  `********`. Admins see dotenv, Node-RED and plain NRCC values.

## Adding, editing and deleting

Use the Environment page (`POST /api/env`, `DELETE /api/env/{key}`,
bulk import). Mark a variable **secret** to store it encrypted;
this needs `NRCC_ENCRYPTION_KEY` (the write is refused with
`ENCRYPTION_KEY_REQUIRED` otherwise).

These operations **stage** the change:

- They write NRCC's store (or the dotenv file) only.
- They never stop, start or restart Node-RED and never write
  `flows.json` while Node-RED runs.
- The response carries `restarted: false` and `pendingRestart`.

## Pending restart and apply

NRCC remembers a fingerprint of the NRCC store and dotenv that the
running Node-RED was launched with. When the current values differ the
page shows **pending restart**. Admins click **Apply**
(`POST /api/env/apply`) to deliver everything with a single restart.
Viewers see the indicator without the button.

- Node-RED running: one restart; the launch writes the changes.
- Node-RED stopped: nothing is pending, the changes are written
  immediately and picked up by the next start.
- Another backup, restore or apply on the same data directory: the
  call is refused with `409 APPLY_IN_FLIGHT`; retry when it finishes.
- NRCC does not manage the Node-RED process
  (`NRCC_MANAGE_NODE_RED=false`): apply is unavailable
  (`503 NODE_RED_SYNC_UNAVAILABLE`) and nothing is ever pending.

Each apply is audited as `ENV_APPLY`.

### How values reach Node-RED

At every launch, before the child process starts, NRCC reconciles the
`global-config` `env` list in `flows.json` with its store:

- Non-secret NRCC variables that dotenv does not shadow are written.
- Entries NRCC mirrored earlier that are no longer eligible (deleted,
  turned secret, or now shadowed by dotenv) are removed. NRCC records
  the keys it mirrored in `<DATA_DIR>/nrcc-env-mirror.json`, so the
  removal survives an NRCC restart.
- Entries NRCC does not manage are never touched.
- Nothing is written when nothing changed. A failure is logged and the
  launch continues.

Secrets are never written to `flows.json`; they reach flows through the
NRCC process environment of the child, from the encrypted store.

## Drift and adopt

An entry added to the `global-config` node from the Node-RED editor is
**drift**: NRCC does not manage it, and it takes precedence over every
other NRCC-owned layer. The page shows a banner such as "3 variables in
Node-RED are not managed by NRCC".

**Adopt** (`POST /api/env/import-from-node-red` with `commit: true`)
copies those entries into NRCC's store so NRCC owns them from then on.
It stages like any other change (no restart). Opening the page never
adopts anything on its own.

If you create an NRCC variable with the same name as a drift entry, the
next launch overwrites the `global-config` value with NRCC's value and
NRCC owns that key from then on (secrets and dotenv-shadowed keys are
never mirrored, so a drift entry with such a name stays untouched).

## Dotenv is the advanced path

The Dotenv tab edits `<DATA_DIR>/.env` as raw text
(`GET`/`PUT /api/env/dotenv`, admin only). It wins over the NRCC store,
and an NRCC variable with the same name is not mirrored while dotenv
defines it. Prefer the Environment page; use dotenv for bulk import or
values you want to keep out of NRCC's store. Saving it stages the change
(pending restart); it does not restart Node-RED.

## Troubleshooting

| Symptom | Diagnosis | Fix |
|---------|-----------|-----|
| "pending restart" never clears | Node-RED is running and the staged values differ from its launch | Click **Apply** (admin), or restart Node-RED |
| A value you set is not what flows see | The row's source is `dotenv` or `node-red` | Edit that layer, or adopt the drift entry |
| Apply returns `409 APPLY_IN_FLIGHT` | A backup, restore or apply holds the data-dir lock | Retry after it finishes |
| Apply returns `503 NODE_RED_SYNC_UNAVAILABLE` | NRCC does not manage Node-RED | Restart that Node-RED yourself |
