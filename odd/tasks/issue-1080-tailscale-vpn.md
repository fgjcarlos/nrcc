# Issue #1080 — managed Tailscale VPN from the NRCC UI

Phase 1 only: optional `tailscale/tailscale` sidecar driven by NRCC through
the tailscaled LocalAPI unix socket, plus an admin-only Access / VPN page.
Branch: `feat/1080-tailscale-vpn`. Phase 2 (WireGuard, Funnel) is out of scope.

## Specs

- S1 — "An optional Tailscale sidecar service in the shipped compose (`tailscale/tailscale`, userspace networking, its own state volume) that shares the NRCC network namespace. The operator never touches the host network config."
- S2 — "An **Access / VPN** page (admin only): paste an auth key (stored encrypted), set the hostname, and Connect. NRCC drives the sidecar through its local API or socket and shows status, tailnet IP, MagicDNS name, and the URLs for NRCC and the Node-RED editor."
- S3 — "Disconnect or logout from the UI, and an optional ACL tag."
- S4 — "An exposure state badge (Local only / Tailnet), per ADR 0002."
- S5 — "Security: the auth key is a credential. It is encrypted at rest, never logged, admin-only and audited. Public exposure stays out of scope."
- S6 — Acceptance: "With the sidecar enabled, an admin can connect the stack to a tailnet from the UI with an auth key, with no host commands."
- S7 — Acceptance: "The UI shows connection status, tailnet IP and access URLs, and survives container recreation (state volume)."
- S8 — Acceptance: "Disconnect works from the UI. The auth key is never returned by the API or written to logs."
- S9 — Acceptance: "Docs cover enabling the sidecar and the security model."

## Design decisions

- Sidecar runs `tailscaled --tun=userspace-networking` directly (no containerboot) as uid 1000
  with `network_mode: service:nrcc`. tailscaled grants LocalAPI write access to a
  non-root peer with its own uid, so the NRCC process (uid 1000) can drive it.
  Inbound tailnet connections are forwarded by netstack to 127.0.0.1:<port> in the shared netns.
- One shared named volume `nrcc_tailscale` at `/var/lib/tailscale` (socket + `state/`),
  chowned to node-red by the NRCC entrypoint. Same trust domain as Node-RED (uid 1000).
- Compose profile `tailscale` keeps the sidecar optional.
- Socket path: `NRCC_TAILSCALE_SOCKET` (default `/var/lib/tailscale/tailscaled.sock`).
- Auth key persisted AES-GCM encrypted in `tailscale-config.json` (0600), write-only via API.

## Tasks

- T1 — S2,S3,S5,S7,S8 — inline — Go service: LocalAPI client, encrypted config, status view, connect/disconnect/logout + tests — commit: pending
- T2 — S2,S3,S5,S8 — inline — handler, admin routes, audit, OpenAPI + regenerated schema, authz tests — commit: pending
- T3 — S2,S3,S4,S7 — inline — frontend Access/VPN page, service, route, nav, command palette, i18n en/es, tests — commit: pending
- T4 — S1,S6,S7,S9 — inline — compose sidecar + entrypoint chown, operator doc, index, env-contract, docker-stack note; sidecar smoke — commit: pending
- T5 — S5,S8,S1 — gentle-ai-verify (Risk: items 2, 5) — independent verification — commit: n/a

## Log

- L1 — User: "Resuelve la issue #1080"
- L2 — Evidence: nrcc process runs as uid 1000 (docker/entrypoint.sh `su node-red`); tailscale `ipnauth.IsReadonlyConn` grants rw to "non-root user matching daemon"; LocalAPI `start` with `AuthKey` registers with the key; `logout` and PATCH `prefs` (`WantRunningSet`) exist; netstack dials 127.0.0.1 for inbound tailnet TCP.
