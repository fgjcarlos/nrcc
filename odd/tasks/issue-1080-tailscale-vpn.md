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
- API (admin only, `docs/openapi.yaml` tag `Access`, generated types in `frontend/src/shared/api/schema.ts`):
  `GET /api/access/tailscale` → `TailscaleStatus`; `POST /api/access/tailscale/connect` body
  `{authKey?, hostname?, tags?}`; `POST .../disconnect` (stop, keep key); `POST .../logout` (logout, forget key).
  All return `TailscaleStatus` in the success envelope. Error codes: `TAILSCALE_UNAVAILABLE` (503),
  `TAILSCALE_ENCRYPTION_KEY_REQUIRED` (503), `TAILSCALE_INVALID_AUTH_KEY` / `TAILSCALE_AUTH_KEY_REQUIRED` /
  `TAILSCALE_INVALID_HOSTNAME` / `TAILSCALE_INVALID_TAG` (400), `TAILSCALE_ERROR` (502).
  `TailscaleStatus`: `available, connected, exposure (local|tailnet), backendState?, hostname?, dnsName?,
  tailnetIPs[], urls?{nrcc,nodeRed}, health?[], configuredHostname?, tags[], authKeyConfigured`.
- Frontend (T3): admin-only route `settings/access` (App.tsx `routeElement(..., 'admin')`), admin block in
  `Sidebar.tsx`, `adminOnly` entry in `CommandPalette.tsx`, service in the style of
  `features/configuration/services/aiService.ts`, i18n en/es (user copy may be Spanish/English via catalogs).
  Page: exposure badge (Local only / Tailnet) with the ADR 0002 warning that exposing NRCC or Node-RED exposes
  flows, credentials, environment variables, logs and backup operations; sidecar-unavailable state explaining the
  `tailscale` compose profile; form (password-type auth key input never prefilled, "key stored" hint when
  `authKeyConfigured`, hostname, comma-separated ACL tags); Connect / Disconnect / Logout (logout confirms);
  status card with backend state, tailnet IPs, MagicDNS name, links to NRCC and Node-RED URLs; health messages.
- Compose (T4): service `tailscale` with `profiles: ["tailscale"]`, image `tailscale/tailscale:${TAILSCALE_IMAGE_TAG:-stable}`,
  `network_mode: service:nrcc`, `depends_on: nrcc: condition: service_healthy`, `user: "1000:1000"`,
  `entrypoint: ["tailscaled", "--tun=userspace-networking", "--statedir=/var/lib/tailscale/state", "--socket=/var/lib/tailscale/tailscaled.sock"]`,
  volume `nrcc_tailscale:/var/lib/tailscale`, `cap_drop: [ALL]`, `no-new-privileges`, `read_only: true` + tmpfs `/tmp`,
  `restart: unless-stopped`. The `nrcc` service always mounts `nrcc_tailscale:/var/lib/tailscale` and pins
  `NRCC_TAILSCALE_SOCKET: "/var/lib/tailscale/tailscaled.sock"`; `docker/entrypoint.sh` chowns `/var/lib/tailscale`
  (non-recursive is enough) to node-red before dropping privileges. Enabling: `COMPOSE_PROFILES=tailscale` in `.env`
  or `docker compose --profile tailscale up -d`. Security model to document: auth key encrypted with
  NRCC_ENCRYPTION_KEY, never returned or logged, admin-only and audited (TAILSCALE_CONNECT/DISCONNECT/LOGOUT);
  anything running as uid 1000 in the nrcc container (NRCC and Node-RED flows, e.g. exec nodes) can drive the
  tailnet node through the socket, so Node-RED editor access is equivalent to tailnet node control; tailnet only,
  no Funnel/public exposure; ACL tags recommended; host ports stay bound to 127.0.0.1.

## Tasks

- T1 — S2,S3,S5,S7,S8 — inline — Go service: LocalAPI client, encrypted config, status view, connect/disconnect/logout + tests — commit: a3a2164
- T2 — S2,S3,S5,S8 — inline — handler, admin routes, audit, OpenAPI + regenerated schema, authz tests — commit: 150723b
- T3 — S2,S3,S4,S7 — worker — frontend Access/VPN page, service, route, nav, command palette, i18n en/es, tests — commit: dda8c0d
- T4 — S1,S6,S7,S9 — worker — compose sidecar + entrypoint chown, operator doc, index, env-contract, docker-stack note; sidecar smoke — commit: 30a09dd
- T5 — S5,S8,S1 — gentle-ai-verify (Risk: items 2, 5) — independent verification — commit: 10e282a (A1 fix), lint fix

## Log

- L1 — User: "Resuelve la issue #1080"
- L2 — Evidence: nrcc process runs as uid 1000 (docker/entrypoint.sh `su node-red`); tailscale `ipnauth.IsReadonlyConn` grants rw to "non-root user matching daemon"; LocalAPI `start` with `AuthKey` registers with the key; `logout` and PATCH `prefs` (`WantRunningSet`) exist; netstack dials 127.0.0.1 for inbound tailnet TCP.
- L3 — Slice note: T1 (a3a2164) and T2 (150723b) exceed ~400 lines each mostly through tests, OpenAPI and the generated `schema.ts`; kept as backend service and API slices.
- L4 — Sidecar smoke (tailscale/tailscale:stable 1.104.7, compose flags, read_only): uid 1000 GET status → NeedsLogin; PATCH prefs uid 1000 → 200; uid 1001 → 403 "prefs write access denied".
- L5 — Verify: no blockers. A1 (audit meta recorded unvalidated hostname/tags) fixed in 10e282a with regression test. S6/S7 live join and recreation unverified (need a real auth key).
- L6 — Checks: frontend 836 passed/1 skipped; golangci-lint v2.14.0 (go1.27.4) 0 issues; go test ./... has one failure, TestSaveConfig_WritesExplicitRuntimeSettingsAndRestarts, which also fails on base c96e508 (environment-dependent Node-RED version). .env.example not updated: blocked by the sensitive-path policy.
- L7 — Live stack (built from branch, profile tailscale): volume chowned to node-red, socket and state created by uid 1000 tailscaled, recreate kept the volume; node in NeedsLogin (no key yet). d30b483 made TestSaveConfig_WritesExplicitRuntimeSettingsAndRestarts hermetic (host Docker Node-RED container won detection).
- L8 — User: "da por echo este paso, lo realizare al finalizar todas las issues" — live tailnet connect (S6) and recreation with a connected node (S7) deferred to the user after all issues.
