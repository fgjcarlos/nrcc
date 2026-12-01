# Operate

Use these canonical runbooks for routine work and recovery. Each procedure stays in one detailed source; this page is the task map.

## Quick path

- **Deploy or upgrade:** [Docker stack](../operations/docker-stack.md#bring-up) · [upgrade](../operations/docker-stack.md#upgrade)
- **Back up or restore:** [backup and recovery guidance](../operations/backups.md) and its [Docker-stack restore path](../operations/docker-stack.md#restore)
- **Recover access:** [setup and administrator recovery](../setup-recovery.md)
- **Reach the stack privately:** [Tailscale sidecar](../handbook/operator/tailscale-sidecar.md) or [host Tailscale](../operations/docker-stack.md#with-tailscale-recommended-for-vps)
- **Inspect logs or diagnose symptoms:** [Docker logs](../operations/docker-stack.md#logs) · [troubleshooting](../handbook/operator/troubleshooting.md) · [operator playbook](../handbook/operator/playbook.md)

## Task guides

- [Support matrix](../handbook/operator/support-matrix.md) — supported runtimes and deployment boundaries.
- [Environment variables for Node-RED](../handbook/operator/environment-variables.md) — stage values and apply them to the running runtime.
- [Off-host Restic backups](../operations/backups.md) — configure, verify, schedule, and restore remote copies.
- [Recovery](recovery.md) — Pages overview; the detailed recovery runbooks remain at the links above.

## Next

- [Configure](configure.md) settings and restart-sensitive values.
- [Security](security.md) auth boundaries and exposure.
