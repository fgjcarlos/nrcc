# Start

NRCC is a visual control plane for one Node-RED 5.x instance per stack. It helps operators review, validate, back up, and apply settings changes without hand-editing `settings.js`.

## Quick path

1. Use Docker Compose (Docker 24+ and Compose required) for the canonical deployment.
2. Follow the [Compose bring-up procedure](../operations/docker-stack.md#bring-up); it covers secrets, first login, and health verification.
3. For managed host setup or the static Linux binary, see the [production install guide](../production-install-launch-guide.md).

The Compose procedure is the single source for deployment commands. The [legacy Pages quick-start](quick-start.md) remains available for existing links.

## Before you start

NRCC's canonical deployment is one NRCC process supervising one Node-RED 5.x process in a Compose stack. Node-RED 4.x and future major versions are read-only; see the [support matrix](../handbook/operator/support-matrix.md). Requirements and supported install forms are detailed in the [production install guide](../production-install-launch-guide.md).

## Next

- [Operate](operate.md) the running stack.
- [Configure](configure.md) Node-RED settings and NRCC environment.
- [Security](security.md) surfaces and exposure guidance.
