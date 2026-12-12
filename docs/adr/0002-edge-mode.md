# ADR 0002 — Edge mode

## Status

Accepted.

## Context

NRCC runs next to Node-RED on small machines: Raspberry Pi boards, NAS
boxes, home labs and industrial gateways. They have little memory and
disk, and nobody watches them closely. The same binary also runs on
ordinary servers, where tighter limits would only get in the way.

## Decision

Edge mode is an explicit opt-in switch:

```bash
EDGE_MODE=true
```

- It is off by default. Unset or unparseable values mean off, so a
  deployment that never sets it behaves exactly as before.
- NRCC never turns it on by itself. Hardware hints (ARM, low memory,
  small disk) may later be used to *suggest* it, never to enable it.
- It changes resource limits only. It never hides settings, disables
  security controls or changes what an operator is allowed to do.
- The UI shows whether it is on, so an operator can tell why limits are
  lower than usual.

What it changes today:

| Area | Default | Edge mode |
| --- | --- | --- |
| Runtime log buffer | 5000 lines / 8 MiB | 500 lines / 1 MiB |

New edge limits (metric history, backup retention, update-check
frequency) follow the same rule: smaller bounded buffers, shown in the
UI, covered by a test that proves the default is unchanged.

## Non-goals

- Exposure helpers (tunnels, VPN status, public URLs). NRCC binds to
  loopback and leaves remote access to a reverse proxy or VPN the
  operator already runs.
- Separate feature sets for edge and non-edge installs.
