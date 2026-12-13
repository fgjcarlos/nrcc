# Config tabs + unified update chip

Redesign /configuration (Ajustes de Node-RED) per artboard design/ajustes-node-red/01-tabs-unificadas.html
and add a global update indicator per 04-avisos-actualizacion.html. Artboards 02 and 03 are alternatives not chosen.

## Specs

- S1: Configuration page shows one panel at a time: "Presets curados" and the settings.js editor become tabs of the same tablist (separated from the form tabs), instead of blocks always visible under every tab. User words: "los dips de preset curados y para abajo. Siempre están presentes, aunque cambies de tab. Esto es bastante complicado de ver para el usuario. Demasiada información."
- S2: The configuration header shows compact stat cards like the overview page ("No tiene tantos divs chulos como en resumen"): Node-RED version, config source, editable/read-only + revision, pending changes.
- S3: A header chip signals pending updates for both Node-RED and libraries: "Que marque que hay una actualización pendiente, tanto de no de red ... pero de las bibliotecas y librerías. Eso sí que debería aparecer arriba, con un chip o algo." Clicking lists each source and links to its page.
- S4: Badges with counts in the sidebar (Node-RED section) and in the Node-RED sub-navigation (Bibliotecas, Actualizaciones). Admin only (those pages are admin-only).
- S5: Tabs and the active panel sit inside one card; the change circuit is a compact card in a right column (steps + Review/Discard) from ~1024px (lg), per artboard 01. User: "Para mi sigue igual, no se corresponde con los wireframes".
- S6: Each form tab shows a count badge of its pending changes (e.g. "Básico 2"), and a visual divider separates form tabs (Básico, TLS, Logging, Tema) from tool tabs (Presets, settings.js), per artboard 01.
- S7: Configuration status tiles are compact (value ~18px, lower height) instead of the overview StatTile size, per artboard 01.
- S8: Configuration form fields render as rows: label (with settings key) on the left, input in the middle, field status chip (pending / restart) on the right; stacked on narrow screens. Per artboard 01.

## Tasks

- T1 (S1, S2) inline — config page tabs + stat cards — commit: 5d59433
- T2 (S3, S4) inline — unified update chip + nav badges — commit: 73f03b7
- T3 (S5, S6, S7) worker — card layout, side circuit, tab badges + divider, compact tiles — commit: pending
- T4 (S8) worker — form fields as rows — commit: pending

## Log

- L1: "Bien implementa eso, me gusta" — after the proposal recommending artboard 01 (tabs unificadas) and the user's earlier choice "Chip unificado + badge en sidebar" (artboard 04).
- L2: Original request: "La de configuración me falta mucho ... Arriba aparecen tres tabs ... la que está peor de todos es la de ajustes de nodo de red, ya que luego tiene otros sub-tabs más abajo. Luego los dips de preset curados y para abajo. Siempre están presentes, aunque cambies de tab ... No hay ningún chip arriba. Que marque que hay una actualización pendiente ..."
- L3: Design: design/ajustes-node-red/ (01 chosen + 04; 02, 03 alternatives).
- L4: T1 done in 5d59433 (177/177 configuration tests, tsc clean). Commit size ~1075 lines, of which ~530 are design/ artboards and system board (generated wireframes, not app code); slice boundary noted for the PR. Form-vs-tool tab divider from artboard 01 skipped (shared Tabs has no separator support).
- L5: T2 delegated to gentle-ai-worker (context backstop).
- L6: T2 done in 73f03b7: usePendingUpdates (admin-gated, shared libraries cache via useLibraryUpdates), header chip with menu + signature-keyed dismissal, CountBadge in sidebar and section nav. tsc clean; vitest 104 files / 872 passed, 1 skipped (pre-existing); eslint 0 errors, 1 pre-existing warning (FormFields.tsx).
- L7: Parent review: CountBadge black-on-#92400e was ~2.7:1 in light theme; switched to bg-warning/text-warning-content in 9f56fe4. Full suite 872 passed, 1 skipped; tsc clean; eslint 0 errors (1 pre-existing warning FormFields.tsx:169); vite build ok.
- L8: PR https://github.com/fgjcarlos/nrcc/pull/19 opened; VPS container nrcc-nrcc-1 rebuilt from the branch (healthy, new bundle served on :3001). go test ./... ok; vitest 872 passed/1 skipped; typecheck, lint (0 errors), i18n:check ok after 78a5ea2.
- L9: CI on PR #19 green (12/12) after 38de0f8 fixed the a11y e2e that still clicked the removed settings.js disclosure; local a11y spec 24/24.
- L10: User screenshot at ~1220px showed tiles 2x2 and circuit strip above tabs (below xl). Fixed in ffb61d0: tiles 4 cols from md, circuit after the form in DOM, tab labels localized (configuration:tabs.*). Layout-order test RED on old code, GREEN now. VPS redeployed (index-BGHOGrK4.js); CI 12/12 green.
- L11: "Para mi sigue igual, no se corresponde con los wireframes: http://100.68.15.2:8080/1eGLKglVu7FSPelw7A4ijl2JPoRRiLaF/d/ajustes-node-red/" — user selected all four fidelity fixes: "Tarjeta + circuito compacto a la derecha", "Badge de cambios en tabs + divisor", "Tarjetas de estado compactas", "Campos en filas (etiqueta | input | chip)". Added S5-S8, T3, T4.
- L12: "Le falta el fondo mas oscuro, los colores de las letras etc" — user chose "En toda la app" for the dark base. Removed the layout surface panel, primary-ink field labels, base inputs, success tone for editable, solid review button. Unit 884 ok; a11y e2e dark+light 16/16.
