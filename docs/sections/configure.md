# Configure

NRCC configuration has two distinct lifecycles: catalogued Node-RED `settings.js` values and bootstrap/runtime environment variables. Use their canonical references for defaults and restart behavior rather than inferring it from a summary.

## Quick path

1. Find a Node-RED setting in the [setting catalog](../handbook/configuration/setting-catalog.md), which lists the Node-RED 5.0.6 default and whether the setting requires restart.
2. Review the [apply pipeline](../handbook/configuration/apply-pipeline.md) before applying settings; production applies restart the selected runtime and check readiness.
3. For NRCC bootstrap values, consult the [environment contract](../configuration/env-contract.md). Bootstrap values are read at startup; after changing `.env`, use `docker compose up -d` to recreate the container. `docker compose restart` retains the old environment.
4. For flow-facing Node-RED environment values, use the [Environment page guide](../handbook/operator/environment-variables.md); changes are staged until Apply or the next Node-RED launch.

## Configuration topics

- **Node-RED settings and defaults:** [setting catalog](../handbook/configuration/setting-catalog.md).
- **Security settings:** [auth surfaces](../handbook/security/auth-surfaces.md) and [security overview](security.md).
- **Environment variables:** [NRCC bootstrap contract](../configuration/env-contract.md) and [Node-RED environment operations](../handbook/operator/environment-variables.md).
- **AI:** the `NRCC_AI_*` bootstrap defaults and restart requirement are in the [environment contract](../configuration/env-contract.md#bootstrap-variables); persisted AI settings are managed in NRCC.
- **Backups:** [backup operations](../operations/backups.md).

The legacy [configuration overview](configuration.md) remains available for existing links.

## Next

- [Operate](operate.md) the running stack.
- [Reference](reference.md) API, compatibility, and limits.
