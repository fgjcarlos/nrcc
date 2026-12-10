# QA mobile modal stack: drawer scroll lock, stacked Escape, palette scroll

Objective: fix three owner-approved QA findings (run `nrcc-20261209t213943`, commit 6761b73) in
one short PR: lock document scroll for the mobile nav drawer, make Escape dismiss only the
top-most open modal, and scroll the command palette's active option into view.
Branch: `fix/qa-mobile-modal-stack`. Delivery: single PR (`single-pr`). Test runner: Vitest
(`pnpm test --run`) + Playwright (`pnpm test:e2e`).

## Specs

- **S1 — Drawer scroll lock.** Card text: "Give `NavDrawer` the same scroll lock the shared
  `Dialog` applies — reuse, don't duplicate, if a shared lock helper falls out naturally."
  QA expected: "The drawer is a modal (role=dialog, aria-modal=true), so the page behind it does
  not scroll; the wheel/swipe gesture leaves the page where it was and closing the drawer shows
  the same content." Observable: `window.scrollY` stays `0` after a 600px wheel gesture on the
  scrim while the drawer is open.
- **S2 — Stacked Escape, top-most wins.** Card text: "Make Escape dismiss only the top-most open
  modal (a top-most-wins rule in the shared path), keeping every single-modal Escape behaviour
  intact: one open modal still closes on Escape, `escapeDisabled` still wins, focus restore still
  works." QA expected: "Only the top modal dismisses: the command palette closes and the
  navigation drawer stays open, so the user can continue navigating from where they were."
- **S3 — Palette scroll.** Card text: "Scroll the palette's active option into view as the
  selection moves (arrow keys and every other selection path)." QA expected: "The active option
  stays inside the scrollable listbox (aria-activedescendant target visible), so the user can see
  which command Enter will run."
- **S4 — Specs fail at base, pass on branch.** Card text: "The three attached specs, placed in the
  Playwright testDir (`frontend/e2e`, `playwright.config.ts:15`) with the `login` helper import
  fixed to the repo's convention, pass on the branch and fail on `main` (QA replayed them 2/2 on
  6761b73)."
- **S5 — Existing Escape tests stay green.** Card text: "Existing single-modal Escape tests stay
  green (`RestartConfirmationModal.test.tsx`, `ReviewChangesPanel.test.tsx`,
  `ConfigurationView.test.tsx`) — update expectations only where they encode the all-modals-close
  behaviour, never delete."
- **S6 — Full gate green.** Card text: "Full gate green, including the frontend suite and the e2e
  run." Gate command is the one in the card's "Setup / gate / delivery" section.
- **S7 — Delivery.** Card text: "One short PR, conventional commit, no AI attribution, open without
  merging; reference the QA run id and the three finding cards in the PR body."
- **S8 — Test evidence.** Card text: "Run `stoa-test-integrity --red \"<the focused e2e invocation
  for the three specs>\"` and paste the output under **Test evidence**, alongside the full gate
  output."
- **S9 — CI outside the gate.** Card text: "CI also runs what the gate skips (race,
  golangci-lint, OpenAPI lint, drift and guard checks): verify with `gh pr checks <n>` before
  handing over."
- **S10 — Out of scope.** Card text: "Any QA finding not in this card; redesigning the modal system
  beyond top-most-wins; desktop-only polish."
- **S11 — Review round 1, global Ctrl+K (reopened by the reviewer).** "Gate the palette's Ctrl+K
  toggle while another modal layer is open, or align registry order with visual stacking (palette z
  above the dialog), then re-verify the drawer+palette spec." Acceptance: with a shared Dialog open
  (overlay `z-[100]`) Ctrl+K must not open the palette behind it (`z-[70]`), and one Escape must
  still close the visible dialog; a mobile drawer (`z-50`) must remain a legitimate stack so the
  palette still opens over it.
- **S12 — Review round 1, scroll-lock release order.** "Refcount or restore only while the current
  value is still `hidden`; the line 9 `unwind in order` comment overstates the guarantee."
  Acceptance: an out-of-order release keeps the page locked while a lock survives, and the last
  release restores the pre-lock values.
- **S13 — Review round 1, second Escape.** "Add a second Escape + drawer-hidden assertion so a
  stale-token cleanup regression (lower modal permanently un-escapable) cannot pass green."

## Tasks

| ID | Spec | Route | Status | Evidence |
| --- | --- | --- | --- | --- |
| T1 | S1,S2,S3,S4 | inline | done | `frontend/e2e/stoa-qa/{drawer-scroll-lock,stacked-escape,palette-focus-visible}.spec.ts`; RED on 6761b73 (3 failed) |
| T2 | S1 | inline | done | `useScrollLock` shared hook; `useScrollLock.test.ts`; `AppShell.test.tsx` drawer lock test |
| T3 | S2 | inline | done | top-most registry in `useModalKeyboard.ts`; `useModalKeyboard.test.ts` + `AppShell.test.tsx` |
| T4 | S3 | inline | done | `CommandPalette.tsx` active-option effect; `CommandPalette.test.tsx` |
| T5 | S5,S6 | inline | done | focused Vitest + full gate |
| T6 | S4,S8 | inline | done | `stoa-test-integrity --red` output pasted in PR |
| T7 | S7,S9 | inline | done | PR opened, `gh pr checks` verified |
| T8 | S11 | inline | done | `8b1a528`: `layerZIndex` + `hasOpenModalLayerAbove`; palette gate; `CommandPalette.test.tsx` + `e2e/stoa-qa/palette-under-dialog.spec.ts` |
| T9 | S12 | inline | done | `1f5a8c7`: refcounted `useScrollLock`; out-of-order test in `useScrollLock.test.tsx` |
| T10 | S13 | inline | done | `f73064c`: second Escape in `stacked-escape.spec.ts`; mutation probe released the wrong layer and the new assertion failed |

## Log

- **L1 (user, verbatim):** "work kanban task t_9e1dc4a7"
- **L2:** Card `t_9e1dc4a7` says "The three Playwright specs are attached to this card" but
  `kanban_attachments` returns `[]` for this card and for the three triage cards
  (`t_e6299d97`, `t_6a531a41`, `t_94855dde`); their attachment dirs are empty. The specs were
  located at the QA run's own replay directory:
  `/opt/data/stoa/qa/runs/nrcc-20261209t213943/replays/*.spec.ts` (paths recorded in each
  `finding-*.json` as `.../frontend/e2e/stoa-qa/*.spec.ts`). Same run id, same commit, same three
  findings — used as the attached specs.
- **L3:** Spec import fixed from `'../helpers'` (QA wrote them in an `e2e/stoa-qa/` subdir) to
  `'./helpers'` for flat placement in `frontend/e2e/`, matching the repo convention
  (`responsive.spec.ts`, `a11y-keyboard.spec.ts`, `security-center.spec.ts`).
- **L4 (lead, 2026-12-09):** the three specs were attached late. Verified byte-identical to the
  replays named in L2 (`diff` clean, all three). Placement per the lead: QA replayed them from
  `frontend/e2e/stoa-qa/<name>.spec.ts`, so they live there now with their original
  `'../helpers'` import — L3's flat placement and import rewrite are reverted.
- **L5:** Two edits to `drawer-scroll-lock.spec.ts`, both to make the assertion able to fail, not
  to weaken it; the other two specs are byte-identical to the attachments.
  1. *Settle one animation frame before asserting.* Measured on the base code: right after
     `mouse.wheel` `window.scrollY` is `0`, and one animation frame later it is `562` (3/3 rounds).
     The attached `expect.poll` samples immediately, so it resolved on the pre-scroll value and
     passed on the bug (`stoa-test-integrity --red` reported the spec green at base 6761b73).
     Replace it with an explicit one-frame settle plus `expect(...).toBe(0)`.
  2. *Wait for the "Signed in." toast to clear before clicking the menu button.* At 390px sonner's
     toast is full width and covers the menu button; Playwright retries the click through its exit
     animation and leaves the document `8px` down, which the assertion then reports. With the
     toast cleared the same click leaves `0` and the base run still fails on the wheel scroll
     (`562`), so the wait does not hide the bug.
- **L6 (close):** PR https://github.com/fgjcarlos/nrcc/pull/1173 (open, not merged).
  - `stoa-test-integrity`: 0 BLOCK, 0 WARN.
  - `--red` e2e: 3 passed on branch / 3 failed at base 6761b7380 (`562`, `1282`, element not found).
  - `--red` unit: 24 passed on branch / 6 failed + 16 passed at base (the one base-passing test pins
    single-modal Escape, which must not change).
  - Full gate: go vet/build clean, 15 Go packages ok, lint 0 errors (1 pre-existing warning in
    `FormFields.tsx`), tsc clean, vitest 866 passed | 1 skipped (108 files).
  - Full e2e: 68 passed, 3 skipped (pre-existing `a11y-keyboard.spec.ts` conditional skips).
  - `gh pr checks 1173`: 19 pass, 1 skipping (Trivy), 0 pending, 0 failing — includes
    Backend Go race, Frontend Node 22 (lint, API schema drift, typecheck, tests, guards,
    appearance, e2e smoke, build), golangci-lint, OpenAPI, Release policy, pnpm audit.
  - Known, out of scope: at 390px the sonner toast is full width and covers the header menu button
    for its lifetime, so the first tap after signing in lands on the toast. Not one of the three
    approved findings; no toast placement change in this PR.
- **L7 (reviewer, round 1, verbatim):** "`frontend/src/shared/hooks/useModalKeyboard.ts:111` [major] — Ctrl+K is global and ungated: with a shared Dialog open (overlay z-[100]) the palette opens behind it at z-[70] but registers later, so it becomes the open-order top-most and the first Escape closes the invisible palette while the visible dialog needs a second press (base closed it in one). Gate the palette's Ctrl+K toggle while another modal layer is open, or align registry order with visual stacking (palette z above the dialog), then re-verify the drawer+palette spec.
  `frontend/src/shared/hooks/useScrollLock.ts:19` [minor] — snapshot restore assumes LIFO release; out-of-order close can unlock behind the surviving modal and later re-apply a stale "hidden" permanently. Refcount or restore only while the current value is still "hidden"; the line 9 "unwind in order" comment overstates the guarantee.
  `frontend/e2e/stoa-qa/stacked-escape.spec.ts:23` [minor] — add a second Escape + drawer-hidden assertion so a stale-token cleanup regression (lower modal permanently un-escapable) cannot pass green; current behaviour verified correct by reviewer probe."
- **L8 (round 1 fixes):**
  - Gate: the registry now stores each layer's z-index (`MODAL_LAYER_Z_INDEX`: drawer 50, palette 70, dialog 100) and the palette only opens the shortcut path when `hasOpenModalLayerAbove(palette)` is false. Gating on *any* layer was rejected after `AppShell.test.tsx` (palette opens over the drawer) went red: the drawer is a legitimate stack, so the rule is visual stacking, not "no other modal".
  - Scroll lock: reference-counted; commit `1f5a8c7`. Out-of-order test in `useScrollLock.test.tsx` failed at base with `expected 'auto' to be 'hidden'`.
  - Second Escape: commit `f73064c`; proven by a temporary mutation that released the wrong layer — `> 28 | await expect(drawer).toBeHidden()` failed with the mutant, spec passes with the real cleanup.
  - RED (focused commands): e2e `cd frontend && ./node_modules/.bin/playwright test e2e/stoa-qa` → 4 passed on branch, 4 failed at base 6761b7380 (`562`, `1282`, palette visible under dialog at spec line 24, drawer absent); unit → 26 passed on branch, 7 failed + 16 passed at base. `stoa-test-integrity`: 0 BLOCK, 0 WARN.
  - Gate: go vet/build clean, 15 packages ok, lint 0 errors (1 pre-existing `FormFields.tsx` warning), tsc clean, vitest 108 files / 868 passed / 1 skipped. Full e2e: 69 passed, 3 skipped (pre-existing conditionals).
  - Observed but out of scope: `ReviewChangesPanel.tsx` is a z-[100] modal surface with its own keydown that does not use `useModalKeyboard`, so it is not in the registry; the palette could still be opened behind it. Not one of the three findings and the card says not to rewrite it unless the shared fix requires it.
