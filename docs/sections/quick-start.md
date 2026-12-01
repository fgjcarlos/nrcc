<!--
  Quick start — Docker-first, single command.
  Inlined into docs/index.html as the "Quick start" panel.
-->

The canonical install path is Docker Compose: one `docker-compose.yml`,
one command, one stack. Follow the [canonical Compose bring-up](../operations/docker-stack.md#bring-up)
and [upgrade](../operations/docker-stack.md#upgrade) procedures; use the
[production installer](../production-install-launch-guide.md#bootstrap-installer)
for a managed host install. The full operational procedures are kept there,
not duplicated in this Pages quick-start.

The image is published as
[`ghcr.io/fgjcarlos/nrcc`](https://github.com/fgjcarlos/nrcc/pkgs/container/nrcc)
for `linux/amd64` and `linux/arm64` (on 32-bit ARM, use the
`nrcc-linux-armv7` binary). Tagged builds are
cut from `main`; see the
[Releases](https://github.com/fgjcarlos/nrcc/releases) page for the
latest.
