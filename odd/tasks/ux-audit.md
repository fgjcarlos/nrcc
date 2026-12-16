# UX audit — forms, toggles and feedback

Date: 2026-12-12. Scope: every page, fixture data, desktop dark.
Driver: the operator sees whole forms whether a feature is on or off
(Restic is the worst case) and actions do not always say what happened.

## Target pattern

1. **Summary first.** A feature shows one row: name, status chip
   (On / Off / Needs setup / Error), the two or three facts that matter
   (repository, last run, next run) and one primary action
   (Enable / Configure / Edit).
2. **Forms live in a side sheet.** Enable or Configure opens a right-hand
   sheet with the form, its own Save / Cancel, validation and pending state.
   Closing with unsaved changes asks first. Full-width on mobile.
3. **Every action answers.** Pending state on the button; on success a
   toast that names what changed (and "Node-RED restarts" when it does);
   on failure a toast or inline alert with the server's message, never a
   generic "failed". One helper for all of it.

## Findings

### F1 — Forms always open (pattern problem)
- [x] Backups › Off-host (Restic): raw checkbox, every field, Save,
      Initialize, Test, status lines and retention all visible while
      disabled. Restore confirm is an inline div posing as a dialog.
      → summary row + "Set up Restic" sheet; Initialize/Test inside the
      sheet; restore through the shared Dialog.
- [x] Backups › Schedule and Retention: two always-open forms with Save
      buttons at the bottom of the page. → summary ("Daily at 02:00 ·
      keep 10/30/5") + Edit sheet.
- [x] Configuration › TLS & Secrets: key/cert/CA fields shown whatever
      "Require HTTPS" says; CORS fields likewise. → reveal or sheet.
- [x] Configuration › Logging: the console and internal handlers each
      show "Enable Metrics" / audit with identical labels; only the small
      heading tells them apart.
- [x] Security › each auth surface: inline "Edit ▾" disclosure pushes the
      list down. → same sheet as the rest, for consistency.
- [x] Profile › password: always-open form. → "Change password" sheet.
- [x] Libraries › local upload form always open. → "Add local package"
      sheet.

### F2 — Feedback missing or inconsistent
- [ ] Three styles coexist: toasts, inline `role=status` lines, and a
      small green "Saved" (Backups schedule — fixed). → toasts for results, inline
      only for field validation.
- [x] Restic actions show a generic "Action failed" and drop the server
      message.
- [x] Local libraries upload/remove: inline text only, no toast.
- [x] Updates check/apply: toasts already existed; they now say what
      the check found and keep the server reason on failure.
- [x] `useConfigurationActions`: hard-coded English toast
      ("settings.js saved").
- [x] Profile password: error inline, success unclear.

### F3 — Copy and i18n
- [x] 31 hard-coded English `label="…"` in feature components
      (Configuration: "Disable Editor", "Require HTTPS", "Private Key
      Path", "Allow Node Installation", …): untranslated in Spanish.

### F4 — Smaller
- [x] Configuration shows "Loading curated presets…" forever when the
      runtime is read-only (fixture) — not a product bug: `/api/presets`
      is mounted (admin-only); only the e2e fixture leaves it unmocked.
- [ ] Restic status as four plain lines ("Last run: Never" …) instead of
      the label/value layout used elsewhere.

## Plan (one PR each)
1. [x] `Sheet` primitive (focus trap, Esc, unsaved-changes guard, mobile
   full-screen) + `notify` helper (success / warning / error with server
   message). Tests.
2. [x] Restic → summary + sheet (the reported case).
3. [x] Backups schedule and retention → summary + sheet.
4. [x] Security surfaces and Profile → sheet.
5. [x] Configuration: conditional TLS/CORS fields, Logging labels, i18n of
   the 31 labels.
6. [x] Remaining feedback gaps (libraries local, updates).
