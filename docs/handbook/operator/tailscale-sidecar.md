# Tailscale sidecar

> **Quick path:** Enable the optional `tailscale` Compose profile, connect from **Settings → Access / VPN** with an auth key, then use the displayed MagicDNS name or tailnet IP. Keep tailnet ACLs restricted; access to these ports grants access to NRCC and Node-RED.

> **Reach NRCC and Node-RED over your tailnet with no host commands.**
> An optional `tailscale` service in the shipped `docker-compose.yml`
> joins the NRCC network namespace. You connect it to your tailnet from
> **Settings → Access / VPN** with an auth key. The host ports stay bound
> to `127.0.0.1`.

If Tailscale is already installed on the host, you do not need this
page: the host install keeps working. See
[`docker-stack.md`](../../operations/docker-stack.md#with-tailscale-recommended-for-vps)
for the `tailscale serve` route.

## Enable the sidecar

The sidecar is behind the Compose profile `tailscale`, so it never
starts by default. Pick one:

```bash
# One-off
docker compose --profile tailscale up -d

# Persistent: add this line to the stack's .env, then run `docker compose up -d`
COMPOSE_PROFILES=tailscale
```

Pin another Tailscale image with `TAILSCALE_IMAGE_TAG` (default `stable`).
The `nrcc_tailscale` volume and `NRCC_TAILSCALE_SOCKET` are always
present; they stay unused until the profile is on.

## Create an auth key

In the Tailscale admin console, open **Settings → Keys → Generate auth
key**. Recommended options:

| Option | Choice | Why |
|--------|--------|-----|
| Tags | A tag such as `tag:nrcc` | The node is owned by the tag, not by a person, and ACLs can limit what it reaches. The tag must exist in your tailnet policy `tagOwners`. |
| Pre-approved | On | Skips manual device approval when your tailnet requires it. |
| Ephemeral | Off | An ephemeral node is deleted when it goes offline, which breaks recovery after a restart. |
| Reusable | Off | A one-shot key limits the damage if it leaks. |

## Connect from the UI

1. Sign in to NRCC as an **admin** and open **Settings → Access / VPN**.
2. Paste the auth key, optionally set a hostname and ACL tags
   (comma-separated, for example `tag:nrcc`, matching the key's tags).
3. Click **Connect**. The status card shows the backend state, the
   tailnet IP and the MagicDNS name.

NRCC never shows the key again after you save it: the form stays empty and
only reports that a key is stored.

## Reach the stack

From any device on the tailnet, use the MagicDNS name or the tailnet IP
(both are shown on the page):

| Service | URL |
|---------|-----|
| NRCC UI and API | `http://<magicdns-name>:3001` or `http://100.x.y.z:3001` |
| Node-RED editor | `http://<magicdns-name>:1880` or `http://100.x.y.z:1880` |

The traffic is encrypted by WireGuard end to end between tailnet devices.
Nothing is published on the public internet.

## Disconnect versus logout

| Action | Effect | Auth key | Node in the tailnet |
|--------|--------|----------|---------------------|
| **Disconnect** | Stops the tunnel. | Kept (encrypted), so **Connect** works without pasting it again. | Stays registered, shown offline. |
| **Logout** | Logs the node out and forgets the stored key. | Deleted. | Logged out; Tailscale expires or removes the device entry. Connecting again needs a new key. |

## State survives recreation

The node identity lives in the `nrcc_tailscale` volume (`state/`
directory). `docker compose up -d`, `pull` and container recreation keep
it, so the node reconnects on its own. `docker compose down -v` deletes
the volume: the node is registered again on the next **Connect**, and the
old device entry stays in the Tailscale admin console until you remove it.

## Security model

- **The auth key is a credential.** NRCC encrypts it at rest with
  `NRCC_ENCRYPTION_KEY`, never returns it from the API and never logs it.
  Without `NRCC_ENCRYPTION_KEY` the page refuses to store a key
  (`TAILSCALE_ENCRYPTION_KEY_REQUIRED`).
- **Admin only and audited.** Only admins can read the status or change
  the connection. Connect, disconnect and logout are recorded in the
  audit log as `TAILSCALE_CONNECT`, `TAILSCALE_DISCONNECT` and
  `TAILSCALE_LOGOUT`.
- **Exposing NRCC exposes everything it controls.** Anyone who can reach
  the ports on the tailnet can attempt to sign in to NRCC and the
  Node-RED editor, which reach flows, credentials, environment variables,
  logs and backup operations ([ADR 0002](../../adr/0002-edge-mode-defaults-and-exposure-ux.md)).
  Restrict who can reach the tag with tailnet ACLs.
- **Node-RED editor access equals tailnet node control.** NRCC and
  Node-RED run as uid 1000 in the same container, and tailscaled grants
  its local API to a client with the same uid. A flow (for example an
  `exec` node) can therefore drive the tailnet node through the socket.
  Treat Node-RED editor access as control of the node.
- **Tailnet only.** The sidecar does not enable Tailscale Funnel or any
  public exposure.
- **Least privilege.** The sidecar runs as uid 1000 with all capabilities
  dropped, `no-new-privileges`, a read-only root filesystem and userspace
  networking, so it needs no `NET_ADMIN` and no `/dev/net/tun`.

## Troubleshooting

| Symptom | Diagnosis | Fix |
|---------|-----------|-----|
| The page says the sidecar is unavailable (`TAILSCALE_UNAVAILABLE`, 503) | The `tailscale` profile is off, or the container is not running yet | `docker compose --profile tailscale up -d`, then `docker compose --profile tailscale ps tailscale`. The sidecar waits for `nrcc` to be healthy. |
| Still unavailable with the sidecar running | NRCC cannot open `/var/lib/tailscale/tailscaled.sock` | `docker compose logs tailscale`. Recreate with `docker compose --profile tailscale up -d --force-recreate`: the NRCC entrypoint re-owns the volume root for uid 1000 at start. |
| Backend state `NeedsLogin` | No valid key was accepted yet, the key expired, or the node was logged out | Generate a new auth key and **Connect** again. |
| Backend state `NeedsMachineAuth` | The tailnet requires device approval and the key was not pre-approved | Approve the device in the Tailscale admin console, or use a pre-approved key. |
| Connect fails with a tag error (`TAILSCALE_ERROR`, 502: tag not permitted) | The tag is not in `tagOwners`, or the key was not created with that tag | Add the tag to the tailnet policy, create the key with it, and enter the same tags in the form. |
| `TAILSCALE_INVALID_AUTH_KEY` (400) | The value is not a Tailscale auth key | Paste a key that starts with `tskey-` and has no spaces. |
| Connected, but a device cannot open the URL | A tailnet ACL blocks the port | Allow the device to reach the tag on ports 3001 and 1880. |
