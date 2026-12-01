# Issue #1082 — Local JavaScript libraries
Source: https://github.com/fgjcarlos/nrcc/issues/1082
Issue implementation and verification tracking.

## Specs

### S1 — Storage and validation (issue, verbatim)
> **Upload** a `.js` file, a folder (browser directory picker) or a `.zip`. NRCC stores it under a managed directory in the data volume (for example `/data/lib/<name>/`), with the entry point auto-detected from `package.json` `main` or `index.js`, or chosen by the operator.
>
> **Validation and safety** (admin only):
> - Reject path traversal, symlinks and absolute paths in archives. Cap the size and file count.
> - Allow only expected extensions (`.js`, `.cjs`, `.mjs`, `.json`, `package.json`).
> - Validate the alias as a JS identifier and reject collisions with existing `functionGlobalContext` keys.
> - Syntax-check entry points before apply, reusing the invalid-JS rejection from #875.

Acceptance: "An admin can upload a JS file, folder or zip and register it under an alias without touching the host or settings.js by hand." "Archives with traversal, symlinks, oversized content or invalid JS are rejected with clear errors and no partial writes."

### S2 — Activation, replacement and removal (issue, verbatim)
> **Register** it with one action. NRCC writes a managed `functionGlobalContext` entry (`<alias>: require('<managed path>')`), so it is usable as `global.get('<alias>')` in Function nodes. Optionally, when the folder has a `package.json`, install it as a local npm dependency (`npm install ./lib/<name>`) and expose it through `functionExternalModules` / the Function node "Modules" tab.
>
> **Manage**: list libraries with alias, entry point, size and last update. Replace them with a new version, or remove them (unregister and delete). Changes go through the existing apply + restart pipeline.

Acceptance: "After apply and restart, a Function node can use the library via `global.get('<alias>')`. For package folders, it can also use the Modules tab." "Replace and remove work and keep settings.js consistent (no orphan `require`)."

### S3 — Admin HTTP contract (issue, verbatim)
> **Validation and safety** (admin only):

The issue specifies admin-only access but does not state a separate HTTP endpoint shape.

### S4 — Libraries UI and operator docs (issue, verbatim)
> A **Local libraries** section, next to the npm library management:

### S5 — Backup and restore (issue, verbatim)
> Libraries live in the data volume, so they are included in backups and restores.

Acceptance: "Libraries are included in backups and restores."

## Tasks

- T1 S1 (storage validation): managed library storage, upload/archive validation and entry-point checks; partially verified (focal tests pass); independent preparation exhausted before tests; backend committed locally for draft review as 5177c46; not independently complete.
- T2 S2 (settings lifecycle and Modules package exposure): service implements global registration and opt-in Modules exposure; partially verified; parent independently passed actual Node-RED 5.0.1 loopback test; alias-isolation/compact-format fix independently passed 39 matching tests (Node-RED skipped because it was not in verifier PATH); separate package-transaction independent proof exhausted before tests; backend committed locally for draft review as 444fbbd, a8e482b, and bee409f; not independently complete.
- T3 S3 (admin HTTP contract/OpenAPI): partially verified; targeted auth/API tests and OpenAPI generation passed; separate independent proof stopped at setup/time limit; backend committed locally for draft review as d9f207c; not independently complete.
- T4 S4 (Libraries UI and operator docs): implemented and committed as ac5a31f, cfc4c1e, and 9dc5074. Branch frontend slice boundary ac5a31f..9dc5074 crossed ~400 cumulative lines (477 lines); each commit was reviewed as a split. Preserve this review-shape decision for publishing.
- T5 S5 (backup/restore and end-to-end coverage): partially verified; base round-trip and legacy archive independently verified; package-adapter offline restore and backup consistency passed targeted tests; separate final independent package proof unavailable; backend committed locally for draft review as 34575dc; not independently complete.
- T6 (chain delivery): route=parent publish; in progress.

## Log

- L1: Human request verbatim: “Resuelve la issue #1082”. Issue: https://github.com/fgjcarlos/nrcc/issues/1082
- L2: Passive tracking exception: this update changes task tracking only; no source edits, commits, or publish. T1/T2/T3/T5 backend changes remain in the worktree and are not marked complete. T4 commits: ac5a31f, cfc4c1e, 9dc5074. The frontend slice boundary ac5a31f..9dc5074 totals 477 cumulative lines (~400); each reviewed split is retained as the publishing review-shape decision.
- L3: T1 focal checks passed; independent preparation exhausted before tests. T2 service implemented global registration plus opt-in Modules exposure; parent independently passed the actual Node-RED 5.0.1 loopback test, and the later alias-isolation/compact-format fix independently passed 39 matching tests; Node-RED was skipped because it was absent from verifier PATH. Separate package-transaction independent proof exhausted before tests. T3 targeted auth/API checks and OpenAPI generation passed; separate independent proof stopped at setup/time limit. T5 base round-trip and legacy archive were independently verified; package-adapter offline restore and backup consistency passed targeted tests; separate final independent package proof was unavailable.
- L4: Frontend: 850 Vitest tests passed and 1 skipped; build, typecheck, and i18n checks passed; initial Playwright run passed 64 with 3 skipped. New browser smoke passed and fixtures were fixed. Backend full suite was green before alias-isolation fix; focused suite after the fix was green.
- L5: At the time of this entry, final full Go rerun (job 10) and final full Playwright run with fixtures (job 11) were background jobs still pending; these results were later recorded in L7.
- L6: Tracking-only validation authorized: verify document structure and run `git diff --check`; no RED/GREEN required.
- L7: Final verification results: after the alias-isolation fix, `go test ./...` (job 10) exited 0. `CI=1 pnpm --dir frontend run test:e2e` (job 11) exited 0 with 65 passed and 3 skipped, including the new local-library smoke. `go run ./tools/langscan .` and `pnpm --dir frontend run lint` (job 13) exited 0; lint reported only warnings in untouched files. The initial language-scanner invocation omitted the repository root and was corrected. T1/T2/T3/T5 remain partially verified; separate independent proofs remain unavailable after verifier setup/time limits (including T2 package transaction, T3 independent proof, and T5 final package proof). Backend changes for T1/T2/T3/T5 remain uncommitted; no PR or push.
- L8: Human explicitly requested “Abre PR” and selected “PRs encadenados a una rama de integración (recomendado)” (`chain_strategy=feature-branch-chain`). Tracking boundaries: integration tracker branch `feat/1082-review` based on `main`; seven ordered child branches, each targeting its immediate parent: `feat/1082-01-apply` (196), `feat/1082-02-ingest` (749), `feat/1082-03-settings` (441), `feat/1082-04-activation` (1805), `feat/1082-05-backups` (208), `feat/1082-06-api` (914), and `feat/1082-07-ui` (477). All are pending review; integration tracker is draft and must not be merged. Larger units keep tests/contracts with the behavior; no repository exception label. T1/T2/T3/T5 backend commits are local for draft review, not independently complete; source hashes: T1 5177c46; T2 444fbbd, a8e482b, bee409f; T3 d9f207c; T5 34575dc. T4 commits unchanged.
