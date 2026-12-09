# NRCC environment variable contract

Canonical per-instance contract. One Compose stack reads exactly one
`.env` (or one set of Compose `environment:` values); this document
defines which variables belong to that set, which are bootstrap vs.
runtime, and which are secret-managed.

See [ADR 0003 — Docker-first: one Compose stack per Node-RED](../adr/0003-docker-first-one-stack-per-node-red.md)
for why each stack has its own contract instead of sharing one.

## Enforcement

The contract is pinned by `internal/service/env_contract_test.go`:

- `TestEnvContract_BinaryReadsAllCanonicalNames` — every variable in
  the canonical list must be read by `os.Getenv` somewhere in the
  binary. Catches "documented but unused" drift (the old
  `NRCC_BOOTSTRAP_INTERACTIVE` was one such entry).
- `TestEnvContract_NoUndocumentedBootstrapReads` — every `os.Getenv`
  call in non-test code must be in the canonical list. Catches the
  opposite drift: "code reads X but docs don't say so".

Adding a new variable requires extending both the test list and
`.env.example` in the same commit.

## Layers

Two layers, two restart requirements:

- **Bootstrap** (`NRCC_*`, plus the framework-shaped `PORT`, `DATA_DIR`,
  `JWT_SECRET`, `EDGE_MODE`): read once during `main.go` /
  `runServer()` / `internal/server/server.go` startup. Changing them
  requires restarting the container.
- **Node-RED runtime** (`NODE_RED_*`): resolved by
  `ProcessManager.startLocked` on every `Start()`. Mutable per-start;
  most users keep these pinned in Compose.

Mutable Node-RED environment variables (e.g. credentials consumed by
flow nodes) are owned by NRCC: they live in its persisted store
(secrets AES-GCM encrypted), are managed from the Environment page, and
reach Node-RED through one staged apply. They do not belong in the
stack's `.env` or the Compose file. See
[Precedence](#precedence-node-red-env-seen-by-flows) and the
[operator page](../handbook/operator/environment-variables.md).

## Compose forwarding

The canonical `docker-compose.yml` runs one container with one NRCC
binary supervising one Node-RED process. Docker Compose reads the host
`.env` for **interpolation only**: a value reaches the container only
when the service `environment:` block names it (#888). Each contract
variable has exactly one routing decision, pinned by
`internal/service/compose_env_test.go`:

- **Forwarded** as `"${NAME:-}"`: `JWT_SECRET`, `NRCC_CORS_ORIGINS`,
  `NRCC_CORS_UNSAFE_WILDCARD`, `NRCC_TRUSTED_PROXIES`, `NRCC_TLS`,
  `EDGE_MODE`, `NRCC_METRICS_PUBLIC`, `NRCC_SETUP_WINDOW`,
  `NRCC_ADMIN_USERNAME`, `NRCC_ADMIN_PASSWORD`, `NRCC_BULK_MAX_ENTRIES`,
  `NRCC_BULK_MAX_ENTRY_BYTES`, `NRCC_APPLY_READINESS_TIMEOUT`,
  `NRCC_AI_ENABLED`, `NRCC_AI_PROVIDER`, `NRCC_AI_ENDPOINT`,
  `NRCC_AI_MODEL`, `NRCC_AI_API_KEY`. An unset host
  value reaches the container as the empty string, which every one of
  these readers treats like unset, so the default in the tables below
  applies.
- **Required**: `NRCC_ENCRYPTION_KEY` uses the `:?` form; `docker compose`
  refuses to start without it.
- **Pinned** by the image layout: `PORT=3001`, `DATA_DIR=/data`,
  `NODE_RED_CMD=node-red`, `NODE_RED_USER_DIR=/data`,
  `NODE_RED_SETTINGS=/data/settings.js`. Change the host side with
  `NRCC_HOST_PORT` and `NODE_RED_HOST_PORT` (Compose interpolation only,
  never seen by the binary) instead.
  `NRCC_TAILSCALE_SOCKET=/var/lib/tailscale/tailscaled.sock`, the
  tailscaled LocalAPI socket of the optional `tailscale` service
  ([operator page](../handbook/operator/tailscale-sidecar.md)).
- **Image**: `NRCC_IMAGE_TAG` selects `ghcr.io/fgjcarlos/nrcc:<tag>`
  (Compose interpolation only, never seen by the binary). It takes the
  version without the `v` prefix and defaults to `latest`; the installer
  pins the installed version.
- **Not forwarded**, on purpose. Setting them in `.env` has no effect on
  the canonical stack:

  | Variable | Reason |
  |---|---|
  | `NODE_RED_PORT` | The container port `1880` is fixed by the port mapping; use `NODE_RED_HOST_PORT`. |
  | `NRCC_MANAGE_NODE_RED` | `false` would leave the one-container stack without any Node-RED process. |
  | `NRCC_BACKUP_DIR`, `NRCC_BACKUP_ROOT` | Pinned to the `nrcc_backups` and `nrcc_data` volumes. |
  | `NRCC_RESTIC_*` | Legacy Restic bootstrap inputs; configured settings in the Backups UI take precedence and the canonical stack deliberately does not forward these variables. |
  | `NPM_BIN` | The image ships its own npm. |
  | `NRCC_IMAGE` | Display label only; `NRCC_IMAGE_TAG` selects the image the stack runs. |

  Deployments outside the canonical Compose file (bare binary, custom
  Compose overrides) may still set them; the tables below describe the
  binary behavior.

Every bootstrap value is read once at startup. After editing `.env`,
run `docker compose up -d`: Compose recreates the container with the
new environment. `docker compose restart` reuses the old environment and
does not apply the change.

## Bootstrap variables

| Variable | Default | Purpose | Restart? |
|---|---|---|---|
| `PORT` | `3001` | HTTP server port | yes |
| `DATA_DIR` | `./data` | NRCC config + Node-RED userDir root | yes |
| `JWT_SECRET` | generated/persisted | JWT signing secret. Required in prod. | yes |
| `NRCC_ENCRYPTION_KEY` | none | **Required by the canonical Compose stack**, which refuses to start without it (#664). Encrypts persisted environment secrets and Restic credentials. A bare binary started without it boots, logs a warning, and returns 503 for writes that request encryption. | yes |
| `NRCC_CORS_ORIGINS` | empty (deny all cross-origin requests) | Comma-separated allowed origins | yes |
| `NRCC_CORS_UNSAFE_WILDCARD` | `false` | Exactly `true` answers every origin with `*`, even when origins are set (dev only) | yes |
| `NRCC_TRUSTED_PROXIES` | empty | Comma-separated CIDRs/IPs trusted for forwarded headers; the client is the rightmost `X-Forwarded-For` entry outside this list | yes |
| `NRCC_TLS` | `false` | Mark setup refresh cookies Secure when TLS terminates outside the request path | yes |
| `EDGE_MODE` | `false` | Resource-safe defaults for Pi/NAS (ADR 0002) | yes |
| `NRCC_MANAGE_NODE_RED` | `true` | If `false`, NRCC never starts, stops or restarts Node-RED; use it beside a Node-RED another supervisor owns. If `true`, NRCC refuses to start when another process already binds `NODE_RED_PORT` | yes |
| `NRCC_IMAGE` | `nrcc` | Image label reported by `GET /api/docker/status` inside Docker | yes |
| `NRCC_BACKUP_DIR` | `$DATA_DIR/backups` | Backup storage root | yes |
| `NRCC_BACKUP_ROOT` | `$DATA_DIR` | Restore destination containment root for the restic provider restore endpoint | yes |
| `NRCC_BULK_MAX_ENTRIES` | `1000` | Maximum non-comment records accepted by a bulk environment import | yes |
| `NRCC_BULK_MAX_ENTRY_BYTES` | `8192` | Maximum UTF-8 bytes in one parsed bulk key plus value | yes |
| `NRCC_APPLY_READINESS_TIMEOUT` | `30s` | How long an apply waits for Node-RED to answer after a restart (connection errors and 502/503/504 answers are retried until then), as a Go duration (`45s`, `2m`). Raise it on slow hardware. An invalid or non-positive value stops the server at startup | yes |
| `NRCC_RESTIC_REPO` | empty | Legacy bootstrap repository string. Used only when no persisted Restic configuration exists and a password input is also configured. | yes |
| `NRCC_RESTIC_BINARY` | `restic` (on `PATH`) | Legacy bootstrap path/name for the Restic executable. | yes |
| `NRCC_RESTIC_PASSWORD` | empty | Legacy bootstrap Restic repository password; prefer configuring credentials in Backups > Off-host (Restic). | yes |
| `NRCC_RESTIC_PASSWORD_FILE` | empty | Legacy bootstrap path to a file containing the Restic repository password. | yes |
| `NRCC_RESTIC_CACHE_DIR` | system temporary directory + `/nrcc-restic-cache` | Legacy bootstrap Restic cache directory. | yes |
| `NPM_BIN` | empty | Override the npm binary path the palette manager invokes | yes |
| `NRCC_AI_ENABLED` | `false` | Enable the in-UI AI assistant | yes |
| `NRCC_AI_PROVIDER` | `offline` | AI provider id: `offline`, `openai`, `anthropic`, or `ollama` | yes |
| `NRCC_AI_ENDPOINT` | OpenAI chat completions URL for `openai`, else empty | Custom AI endpoint URL | yes |
| `NRCC_AI_MODEL` | `gpt-4o-mini` | Model id | yes |
| `NRCC_AI_API_KEY` | none | AI provider API key (not used by native Ollama) | yes |
| `NRCC_TAILSCALE_SOCKET` | `/var/lib/tailscale/tailscaled.sock` | Path of the tailscaled LocalAPI unix socket NRCC drives for the Access / VPN page. The canonical Compose stack pins it to the `nrcc_tailscale` volume shared with the optional `tailscale` service | yes |
| `NRCC_METRICS_PUBLIC` | `false` | When `true`, Prometheus `/metrics` is served unauthenticated. Default `false` gates `/metrics` behind the same JWT as other routes (#671); opt out only on a private metrics network. | yes |
| `NRCC_SETUP_WINDOW` | off | Go duration (for example `10m`, maximum `24h`). While no user exists, the first admin can be created without the setup token until the window, which starts at boot, closes (#1171). Empty or `0` keeps it off; an invalid value logs a warning and keeps it off. | yes |
| `NRCC_ADMIN_USERNAME` | none | With `NRCC_ADMIN_PASSWORD`, creates the first admin at boot when no user exists; never changes an existing account (#1171). | yes |
| `NRCC_ADMIN_PASSWORD` | none | Password for `NRCC_ADMIN_USERNAME`; must meet the password policy and is never logged. Remove it from `.env` after the first boot. | yes |

The AI analysis timeout is configured through `timeoutSeconds` in the
persisted `PUT /api/ai/config` settings (default `30`, valid range
`1`–`300`). It affects flow analysis only; provider connection tests
retain their fixed five-second timeout.

AI endpoints must use `https`. A native `ollama` provider may use a literal
private or loopback `http` address only when `allowPrivateHTTP` is enabled in
the same settings; hostnames such as `localhost` are rejected because they can
resolve outside the private ranges.

Before a flow or prompt is sent to an AI provider, NRCC redacts credentials in
JSON keys and inside string values: URL userinfo (`scheme://user:pass@host`),
secret query parameters (`?api_key=`, `&token=`), quoted assignments and
properties in function code (`name = 'v'`, `name: "v"`), `Bearer` tokens,
`Authorization: Basic` credentials and `APIKEY=`-style environment lines
(#1133). Other text is left unchanged.

### Restic bootstrap and persisted configuration

Configure supported repository types in **Backups > Off-host (Restic)**. NRCC
persists settings in the data volume; secret values are encrypted with
`NRCC_ENCRYPTION_KEY` and API responses reveal only whether each credential is
configured. Preserve the same encryption key across restarts, upgrades, and
restores: changing or losing it makes persisted credentials unreadable. Empty
credential fields while editing the same repository preserve saved secrets.

`NRCC_RESTIC_*` is retained only for legacy/bootstrap deployments. If
`<DATA_DIR>/restic_config.json` does not exist, `NRCC_RESTIC_REPO` plus either
`NRCC_RESTIC_PASSWORD` or `NRCC_RESTIC_PASSWORD_FILE` can configure the
bootstrap provider; `NRCC_RESTIC_BINARY` and `NRCC_RESTIC_CACHE_DIR` optionally
select the executable and cache. For a REST repository, the legacy provider
also accepts `RESTIC_REST_USERNAME` and `RESTIC_REST_PASSWORD` as an optional
basic-auth pair; use this only with an HTTPS REST repository. A persisted
configuration takes precedence, even if disabled. These variables are read at
startup. The canonical Compose file intentionally forwards none of them, so
setting them in its host `.env` has no effect; use the UI or explicitly pass
the variables in a non-canonical deployment.

The UI validates these repository forms: local absolute path; SFTP URL
(`sftp://host/absolute/path`, no embedded user credentials, query, or fragment);
S3-compatible endpoint using HTTPS, bucket, access key, and secret key; B2
bucket with account ID and application key; and REST URL using HTTPS (no
embedded credentials, query, or fragment). SFTP can use an optional configured
SSH username, private key, and `known_hosts` content; when configured, all three
are required together and host-key checking is strict. The key and known-hosts
file are written for the Restic invocation only under `/dev/shm` (which must be
tmpfs) and removed afterward. Without configured identity values, SFTP continues
to use the operator-provided SSH environment/configuration. REST supports
optional basic authentication through a username/password pair, only with the
HTTPS URL form. NRCC maps these forms to Restic, but backend availability,
server setup, network reachability, and provider-side credentials remain
operator responsibilities. Do not assume other backend or authentication modes
are configured by NRCC.

Initialize an empty repository and test access in the card before relying on
it. The existing backup scheduler supplies the calendar. Each scheduled backup
creates the ordinary local archive first, then uploads that archive to Restic;
a remote failure does not remove or invalidate the local copy. Retention is
opt-in: if daily, weekly, and monthly counts are all zero (the default), NRCC
runs neither `forget` nor `prune`. Positive counts apply `forget` to NRCC-tagged
snapshots, then prune unreferenced data. Status reports the latest recorded
outcome and live count/size statistics for NRCC-tagged snapshots. Restoring a
remote snapshot uses the existing atomic restore path within the configured
data-volume restore boundary.

## Node-RED runtime variables

Resolved by `internal/service.resolveNodeRedRuntime` (#429). Defaults
keep today's behavior.

| Variable | Default | Purpose |
|---|---|---|
| `NODE_RED_CMD` | `node-red` | Executable to spawn |
| `NODE_RED_PORT` | `1880` | `--port`; start fails if another process already binds it |
| `NODE_RED_USER_DIR` | `<DATA_DIR>` | `--userDir` (flows, settings, lib, node_modules) |
| `NODE_RED_SETTINGS` | `<userDir>/settings.js` | `--settings` path |

## Placeholder rejection

`main.go:resolveJWTSecret` (and the equivalent path for
`NRCC_ENCRYPTION_KEY`) refuse to start when the secret is set to one
of three well-known placeholder values:

```
change-me-in-production
cc-secret-change-in-production
dev-secret-not-for-production
```

This catches the common "I copied `.env.example` and forgot to set a
real secret" mistake. Generate a real secret with
`openssl rand -base64 48` or `head -c 48 /dev/urandom | base64`.

## Precedence (Node-RED env seen by flows)

A flow's `env.get` returns the first layer that defines the name,
highest priority first:

1. **`node-red`**: entries in the `env` list of the `global-config` node
   in `flows.json` that NRCC does not manage (drift)
2. **`dotenv`**: `<DATA_DIR>/.env`
3. **`nrcc`**: the persisted store (`EnvService`, `<DATA_DIR>/config.json`;
   secrets encrypted)
4. **`container`**: the NRCC process environment (OS environ)

`ProcessManager.envForChild` builds the child process environment as
OS environ → NRCC store → dotenv (last write wins). Layer 1 is applied by
Node-RED itself on top of that.

`GET /api/env/effective` returns one row per variable defined in layers
1–3 with its `source` and the lower layers it `shadows` (a `container`
entry is included when the NRCC process environment defines the name).
Container-only variables are not listed, so host values such as
`JWT_SECRET` are never exposed. Values are masked for non-admins;
encrypted values are blank for everyone; container values are always
`********`.

### Staging, mirror and pending restart

- `POST /api/env`, `DELETE /api/env/{key}`, `POST /api/env/bulk`,
  `POST /api/env/import-from-node-red` and `PUT /api/env/dotenv` only
  write NRCC's store or the dotenv file. They never stop, start or
  restart Node-RED and never write `flows.json` while it runs. Their
  bodies report `restarted: false` and `pendingRestart`.
- At every launch (before the child starts) NRCC reconciles the
  `global-config` `env` list with its store: it writes the non-secret
  variables that dotenv does not shadow and removes the entries it
  mirrored earlier that are no longer eligible. The mirrored keys are
  remembered in `<DATA_DIR>/nrcc-env-mirror.json`. Unmanaged entries are
  never touched, nothing is written when nothing changed, and a failure
  is logged without blocking the launch.
- `pendingRestart` is true while Node-RED runs with a different store or
  dotenv than it was launched with (an in-memory hash of the decrypted
  values; never persisted). It is false when stopped or unmanaged.
- `POST /api/env/apply` (admin) restarts Node-RED once when it runs, or
  reconciles the mirror at once when it is stopped. A concurrent backup,
  restore or apply returns `409 APPLY_IN_FLIGHT`; an unmanaged runtime
  returns `503 NODE_RED_SYNC_UNAVAILABLE`. Audit event: `ENV_APPLY`.
- `GET /api/env` and `GET /api/env/effective` are read-only and never
  run a host command (`HostService.Detect` is not on the path). The
  legacy type/encryption migration of the store runs once at startup.

Bootstrap reads only the container layer (OS env / Compose
`environment:` / `.env`). The persisted store is not consulted for
bootstrap values.

## Secrets

Production should source secrets from:

- **Docker Secrets** — mount under `/run/secrets/<name>` and reference
  via `${VAR_FILE}` indirection (compose `_FILE` convention).
- **File-based inputs** — a future `_FILE` pattern for
  `NRCC_ENCRYPTION_KEY` and `NRCC_AI_API_KEY`.

NRCC does not currently read any `*_FILE` variable for these secrets;
it is a known TODO at the bootstrap layer. The legacy
`NRCC_RESTIC_PASSWORD_FILE` bootstrap input is the exception, but it is
not forwarded by the canonical Compose file. Set `JWT_SECRET`,
`NRCC_ENCRYPTION_KEY` and `NRCC_AI_API_KEY` in the stack's own `.env`
(mode `0600`), which the canonical Compose file forwards. Configure Restic
credentials in the Backups UI for the canonical stack.

## Per-stack guarantees

Inside the container every canonical stack uses the same pinned
`PORT`, `NODE_RED_PORT` and `DATA_DIR`. Two stacks on the same host
MUST differ on:

- the Compose project name (`docker compose -p <name>`), which
  namespaces the `nrcc_data`, `nrcc_backups` and `nrcc_node_modules`
  volumes so no state is shared
- `NRCC_HOST_PORT` (host port for the NRCC UI/API)
- `NODE_RED_HOST_PORT` (host port for the Node-RED editor)
- `NRCC_ENCRYPTION_KEY` (independent secret store)
- `JWT_SECRET` (independent auth realm) — when left empty, each stack
  generates its own secret inside its own `/data` volume

The acceptance suite (`scripts/acceptance/docker-stacks.sh`, scenario 2)
resolves both stacks with `docker compose config` and fails when they
share an encryption key or a host port. No runtime preflight detects
this on an operator's host yet; the operator is responsible.

## Validation

- `go test ./internal/service/ -run TestEnvContract` enforces the
  contract against the binary.
- `go test ./internal/service/ -run TestResolveNodeRedRuntime` covers
  the runtime contract end to end.
- Bootstrap values are read once at startup and not currently
  validated centrally; future work should add
  `internal/config/bootstrap.go` with a single typed reader.

## Related

- [.env.example](../../.env.example) — concrete example grouped by layer
- [ADR 0003](../adr/0003-docker-first-one-stack-per-node-red.md) — deployment unit
- [Multi-instance Node-RED](../architecture/multi-instance-node-red.md) — broader model
- #429 — explicit Node-RED runtime (where `resolveNodeRedRuntime` lives)
