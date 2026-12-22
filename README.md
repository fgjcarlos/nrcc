# NRCC — Node-RED Control Center

[![PR Validation](https://github.com/fgjcarlos/nrcc/actions/workflows/pr.yml/badge.svg)](https://github.com/fgjcarlos/nrcc/actions/workflows/pr.yml)
[![License: Apache 2.0](https://img.shields.io/badge/License-Apache_2.0-blue.svg)](LICENSE)

A visual control plane for **one Node-RED 5.x instance**. NRCC reads your
`settings.js`, lets you change it from a UI, shows the diff, validates it,
takes a backup, applies the change and rolls back automatically if Node-RED
does not come back up.

## What it does

- **Configure Node-RED safely** — typed settings, an advanced escape hatch for
  anything else, a redacted diff before every change, transactional apply with
  automatic rollback.
- **Watch the instance** — status, CPU, memory and disk at a glance, live
  logs, restarts.
- **Back up and restore** — scheduled local snapshots, optional encrypted
  off-host copies with Restic.
- **Manage access** — NRCC users and roles with optional MFA, Node-RED
  `adminAuth`, HTTP node and Dashboard authentication.
- **Maintain** — environment variables, npm palette, Node-RED updates.

NRCC does not run several Node-RED instances per stack, orchestrate hosts, or
replace the Node-RED flow editor.

| Node-RED | NRCC behaviour |
| --- | --- |
| `5.x` | Full editing |
| `4.x` | Read-only inspection and migration guidance |
| `6.x` and later | Read-only until verified |

## Quick start (Docker)

```bash
git clone https://github.com/fgjcarlos/nrcc.git && cd nrcc
cp .env.example .env
echo "JWT_SECRET=$(openssl rand -base64 48)"          >> .env
echo "NRCC_ENCRYPTION_KEY=$(openssl rand -base64 48)" >> .env
docker compose up -d
```

- NRCC UI: <http://localhost:3001>
- Node-RED editor: <http://localhost:1880>

On first boot, create the administrator with the one-time setup token:

```bash
docker compose exec -u node-red nrcc cat /data/.nrcc-setup-token
```

Alternatively set `NRCC_SETUP_WINDOW=10m` (create the admin in the browser
without a token while the window is open) or `NRCC_ADMIN_USERNAME` /
`NRCC_ADMIN_PASSWORD` (create it at boot) in `.env`.

Ports bind to `127.0.0.1`. For remote access put a reverse proxy with HTTPS or
a VPN in front of them.

## Configuration

| Variable | Default | Purpose |
| --- | --- | --- |
| `NRCC_ENCRYPTION_KEY` | — | **Required.** Encrypts stored secrets. Keep it across upgrades and restores. |
| `JWT_SECRET` | generated and persisted | Session signing secret |
| `NRCC_HOST_PORT` / `NODE_RED_HOST_PORT` | `3001` / `1880` | Host ports |
| `NRCC_EDITOR_URL` | empty | Address "Open editor" uses, for example behind a reverse proxy |
| `NRCC_CORS_ORIGINS` | empty (deny) | Allowed cross-origin callers |
| `NRCC_TRUSTED_PROXIES` | empty | Proxies trusted for forwarded headers |
| `EDGE_MODE` | `false` | Resource-saving defaults for small devices |
| `NRCC_METRICS_PUBLIC` | `false` | Serve `/metrics` without authentication |

Run `docker compose up -d` after editing `.env`. Every variable is described in
[docs/configuration/env-contract.md](docs/configuration/env-contract.md).

## Data

Everything lives in the `/data` volume: NRCC config and users, Node-RED flows,
credentials and `settings.js`, installed nodes, and `backups/`. A backup
archive contains all of it, and a restore replaces it as one unit.

## Development

Linux only at compile time ([ADR 0004](docs/adr/0004-linux-only-build.md)).
Requires Go 1.27+, Node.js 22+ and pnpm 11+.

```bash
go test ./...                       # backend
cd frontend && pnpm test -- --run   # frontend unit tests
cd frontend && pnpm test:e2e        # Playwright
task up                             # full stack from source (Taskfile.yml)
```

The HTTP API is described in [docs/openapi.yaml](docs/openapi.yaml). See
[CONTRIBUTING.md](.github/CONTRIBUTING.md) and [SECURITY.md](.github/SECURITY.md).

## License

[Apache 2.0](LICENSE)
