# ADR 0003 — One NRCC per Node-RED

## Status

Accepted.

## Context

The runtime assumes one process that owns one data directory and one
Node-RED lifecycle (`cmd/nrcc/main.go`, `internal/service/process_linux.go`).
Operators install NRCC in two ways: as a container image, or directly on
a Linux host next to an existing Node-RED. Both must keep the same
boundary so backups, environment variables, logs and restores always
mean "this Node-RED".

## Decision

The deployment unit is **one NRCC binary + one Node-RED process + one
data directory**. It ships in two shapes:

- **Container image** (`ghcr.io/fgjcarlos/nrcc`, reference
  `docker-compose.yml`). The image bundles Node-RED and NRCC supervises
  it as a child process. Ports bind to `127.0.0.1` (`3001` NRCC, `1880`
  Node-RED). This is the reference shape and what the acceptance tests
  exercise.
- **Native Linux service.** The same binary runs under systemd on the
  host. It manages a Node-RED installed on that host, or attaches to
  none when `NRCC_MANAGE_NODE_RED=false`.

Rules for both shapes:

- NRCC never attaches to a Node-RED it did not start. When it manages
  Node-RED and another process already holds the Node-RED port, start
  and restart fail with `ErrForeignListener`.
- NRCC does not reach sibling containers, the Docker socket or remote
  Node-RED instances.
- A second Node-RED on the same host is a second unit: another stack (or
  service) with its own ports and data directory. There is no
  multi-instance flag.

## Consequences

- Backups, environment variables, flows, logs and installed nodes are
  scoped to the unit that owns the data directory. A restore replaces
  that directory as one piece.
- The native shape needs its own installer and service definition; the
  container shape does not change.
- A central console for many Node-RED instances stays out of scope. It
  would need credentials, capability discovery and authorization across
  units, and would compose this unit rather than replace it.

## Related

- ADR 0001 — tenant-ready seams (orthogonal: tenancy, not deployment
  shape).
- ADR 0004 — Linux-only build.
