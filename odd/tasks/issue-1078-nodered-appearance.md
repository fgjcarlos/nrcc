# Issue #1078 — Node-RED appearance (theme presets and custom colors)
Source: https://github.com/fgjcarlos/nrcc/issues/1078
Base: origin/main (270c090). Local implementation only; no push, no PR. Branch: feat/1078-nodered-appearance.

## Specs

S1 — Theme preset (issue, verbatim):
> **Theme preset**: a picker for the themes of `@node-red-contrib-themes/theme-collection` (dark, dracula, monokai, nord, solarized, ...). NRCC installs the package in the Node-RED user dir (`/data`) when it is missing and writes `editorTheme.theme: "<name>"`. Theme names are validated against `[a-z0-9-]` and the package's known list.

Acceptance: "The operator can select a theme preset. The package is installed when missing, and the editor shows the theme after apply and restart."

Verified facts (implementation research, 2026-11-28):
- NRCC runs Node-RED 5.0.10 (`Dockerfile`). `@node-red-contrib-themes/theme-collection@5.0.1` requires `node-red >=5.0` and registers one `node-red-theme` plugin per directory under `themes/`. Pin the install to `@node-red-contrib-themes/theme-collection@5.0.1`.
- The package's known list (5.0.1) has 36 names, exactly: `aurora`, `cobalt2`, `dark-modern`, `dracula`, `espresso-libre`, `github-dark`, `github-dark-default`, `github-dark-dimmed`, `midnight-red`, `monoindustrial`, `monokai`, `monokai-dimmed`, `night-owl`, `noctis`, `noctis-azureus`, `noctis-bordo`, `noctis-minimus`, `noctis-obscuro`, `noctis-sereno`, `noctis-uva`, `noctis-viola`, `oceanic-next`, `oled`, `one-dark-pro`, `one-dark-pro-darker`, `railscasts-extended`, `selenized-dark`, `selenized-light`, `solarized-dark`, `solarized-light`, `tokyo-night`, `tokyo-night-light`, `tokyo-night-storm`, `totallyinformation`, `zenburn`, `zendesk-garden`. (There is no `dark` or `nord` in 5.0.1; the issue's names were examples.)
- The settings key is `editorTheme: { theme: "<name>" }` (package README). The package README also says to leave `codeEditor.options.theme` unset so the theme's Monaco theme applies; surface that as a hint in the UI, do not change codeEditor behavior.

S2 — Custom colors (issue, verbatim):
> **Custom colors**: a small set of color pickers (header background/text, accent/primary, workspace background, sidebar). NRCC generates a CSS file in the data volume (for example `/data/nrcc-theme.css`) and points `editorTheme.page.css` at it. Values are validated as hex colors before writing, and a live preview swatch is shown in the form. Optionally include an "environment banner" color for prod and staging.

Acceptance: "The operator can set custom colors, which are persisted as a CSS file in the data volume and referenced by `page.css`. They survive container recreation."

Verified facts:
- Node-RED 5.0.10 `@node-red/editor-api/lib/editor/theme.js` treats `editorTheme.page.css` as a file path (string or array): `serveFile` does `fs.statSync(file)` and serves it under `theme/css/<basename>`; a missing file is silently skipped. Theme-plugin CSS is concatenated BEFORE `page.css`, so custom colors override a preset. Use an absolute path.
- Node-RED 5 styles use CSS custom properties on `:root` (e.g. `--red-ui-header-background`, `--red-ui-header-text-color`, `--red-ui-header-menu-color`, `--red-ui-view-background`, `--red-ui-primary-background`, `--red-ui-deploy-button-background`, `--red-ui-text-color-link`, `--red-ui-node-selected-color`), so the generated CSS overrides variables, plus one rule for the banner.

S3 — Validation (issue, verbatim): "Invalid theme names and colors are rejected before writing."

S4 — Default (issue, verbatim): 'Choosing "Default" removes `theme` and the generated `page.css` entry.' Acceptance: "Resetting to Default removes the theme and generated CSS references."

S5 — Catalog, docs, tests, no regression (issue, verbatim): "Both modes go through the existing apply + restart pipeline (`editorTheme` is `RestartRequired: true` in `nodered_compatibility.go:45`)." "Add an `editorTheme.theme` catalog/doc entry and round-trip tests (parse and render) for both keys." Acceptance: "Round-trip tests cover `editorTheme.theme` and `page.css`. Existing editorTheme keys are preserved (no regression of #707/#723)."

S6 — UI and copy (issue, verbatim): "Add a **Node-RED appearance** section in Configuration > Editor Theme with two complementary modes" ... "All copy goes through i18n (en/es)."

S7 — Contract (design decision; both workers code against it, do not deviate).
- Theme preset lives in the existing untyped map: `NodeRedConfig.EditorTheme["theme"]` (string). Absent or `""` = Default.
- Custom colors are an NRCC-managed top-level field on `model.NodeRedConfig` (it is not a Node-RED key, so a raw settings.js reconcile keeps it from the store):
  ```go
  // EditorColorsConfig drives the NRCC-generated editor stylesheet
  // (issue #1078). Empty fields fall back to the editor's own colors.
  type EditorColorsConfig struct {
  	HeaderBackground    string `json:"headerBackground,omitempty"`
  	HeaderText          string `json:"headerText,omitempty"`
  	Accent              string `json:"accent,omitempty"`
  	WorkspaceBackground string `json:"workspaceBackground,omitempty"`
  	SidebarBackground   string `json:"sidebarBackground,omitempty"`
  	EnvironmentBanner   string `json:"environmentBanner,omitempty"`
  }
  // on NodeRedConfig, after EditorTheme:
  EditorColors *EditorColorsConfig `json:"editorColors,omitempty"`
  ```
  `nil` or all fields empty = Default (no generated CSS).
- Colors: each non-empty value must match `^#([0-9a-fA-F]{3}|[0-9a-fA-F]{6})$`.
- Generated stylesheet path: `<absolute dataDir>/nrcc-theme.css`. The backend owns `editorTheme.page.css` membership of that path: on render it removes the generated path from any `page.css` it receives (string or array, so round-tripped values never duplicate it) and appends it only when colors are active. Operator-provided `page.css` entries are kept in order. One remaining entry renders as a string, several as an array.
- Default = frontend sends no `theme` key and no `editorColors` (or `null`). The backend then renders no `theme:` line, no generated `page.css` entry, and deletes `<dataDir>/nrcc-theme.css` if present.

## Tasks

- T1 [S1-S5, S7] Backend (`gentle-ai-worker`, parallel with T2): model field, validation in `ConfigService.Validate`, `theme:` render, `page.css` merge in `renderSettings`, stylesheet write/remove synced with Save / structured commit / RestoreStructured, theme package install before apply in `ApplyCoordinator.Apply`, catalog doc prose, Go tests. Commit: 93ae52c.
- T2 [S1-S4, S6, S7] Frontend + API doc (`gentle-ai-worker`, parallel with T1): types, form fields, transformers, Node-RED appearance section with preset picker, color pickers, preview swatch and reset, i18n en/es, field labels, `docs/openapi.yaml` + regenerated `schema.ts`, Vitest tests. Commit: a539b75.
- T3 [S1-S7] Verify (`gentle-ai-verify`, Risk: item 3 — shared editorTheme renderer used by existing keys; item 5 — runtime npm install into the Node-RED user dir): full Go + frontend suites, lint, and a disposable Node-RED 5.0.10 container check of `theme` + `page.css` serving. Done (L3, L5, L7). Commit: n/a.

## Log

L1 (user, 2026-11-28): "Resuelve la issue #1078"
L2 (parent): Exploration handoff mapped `renderEditorThemeBlock` (`internal/service/config.go:1522`), `renderSettings` (`:1025`), `ConfigService.Validate` (`:824`), `commitStructured` (`:271`), `ApplyCoordinator.stageStructured` (`apply_coordinator.go:224`), `NpmPackageManager.Install` (`packagemanager.go:136`, workdir = dataDir as in `library.go:366`), `EditorThemeSettings.tsx`, `configTransformers.ts:196-290`, `shared/types/index.ts:169-182,338,453-473`, catalog doc `docs/handbook/configuration/setting-catalog.md:54,215-220`.
L3 (parent, evidence): Disposable `nodered/node-red:5.0.10-24-minimal` container with `/data/settings.js` `editorTheme: { theme: "dracula", page: { css: "/data/nrcc-theme.css" } }` after `npm install @node-red-contrib-themes/theme-collection@5.0.1` in `/data`: log `Node-RED Contrib Theme Collection version: v5.0.1`; editor index links `theme/css/dracula.min.css` then `theme/css/nrcc-theme.css` (custom CSS after the preset); `GET /theme/css/nrcc-theme.css` serves the file verbatim; dracula CSS 29693 bytes. Confirms S1/S2 settings semantics and that an absolute data-volume path works.
L4 (T1/T2 workers): Backend and frontend implemented test-first per S7. Worker-reported: Go service tests pass; `internal/handler` `TestSaveConfig_WritesExplicitRuntimeSettingsAndRestarts` fails with `RuntimeVersion:5.0.10 … want 5.0.6` on base 270c090 too (pre-existing, unrelated). Frontend 807 tests pass, typecheck 0, lint 0 errors. Local golangci-lint v2.12.2 cannot load go 1.27.4 modules. Parent passed the request ctx into the runtime-path install (`apply_runtime.go`).
L5 (T3 verifier, PASS with findings): (1) unknown live themes became unsavable on raw apply and structured saves; (2) stylesheet written on restore without revalidation; (3) single-element `page.css` arrays normalised to a string when NRCC adds nothing; (4) preview "Deploy" hardcoded; advisories: stylesheet/store drift on raw applies and boot recovery, install failure reported as validate stage.
L6 (parent decision): Fixed (1) by keeping a theme that is already live (third-party plugin) and rejecting only a newly selected unknown name (`validateEditorThemeChange` in Save and commitStructured; raw reconcile accepts any string; no collection install for unknown names; the UI keeps the live name as an extra option). Fixed (2) by validating in `syncEditorStylesheet`, (3) by returning `page.css` untouched when NRCC has nothing to add or remove, (4) via i18n `previewDeploy`; preview banner moved under the header to match the generated CSS. Advisories left as documented limits.
L7 (parent, final checks after L6 fixes): `go vet ./...` clean; `go test ./...` all packages ok except the pre-existing `internal/handler` `TestSaveConfig_WritesExplicitRuntimeSettingsAndRestarts` (env reports Node-RED 5.0.10, test wants 5.0.6; fails on base too). Frontend `npm test -- --run`: 100 files, 809 passed, 1 skipped; typecheck 0; lint 0 errors (1 pre-existing warning `FormFields.tsx:169`); `i18n:check` `[]`. golangci-lint v2.14.0 (built with go1.27.4) on `./internal/service/... ./internal/model/...`: only 3 pre-existing G703 in untouched `apply_atomic.go`; new test-file G304/G301 fixed.
L8 (slice boundary): 93ae52c backend (841 lines, ~480 of them tests) and a539b75 frontend+API schema (659 lines, 19 generated) exceed the ~400-line slice; each is one behavior with its tests, so they stay whole. Delivery shape (one PR or two chained) is the user's call at publish time. No push, no PR.
L9 (parent): Published as https://github.com/fgjcarlos/nrcc/pull/1095 (single PR, base main, Closes #1078).
L10 (parent): CI golangci-lint failed with G703 on apply_atomic.go:153,154,172 (taint now reaches those sinks via the stylesheet write); annotated the sinks (apply_atomic.go, apply_atomic_linux.go, editor_appearance.go). Local golangci-lint v2.14.0 on ./...: 0 issues.
