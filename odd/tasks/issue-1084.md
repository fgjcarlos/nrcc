# Issue #1084 — Restructure documentation by reader task and refresh GitHub Pages
Objective: Restructure NRCC documentation by reader task and refresh GitHub Pages.
Branch: `docs/issue-1084-reader-tasks`; Risk: item 5 (Pages freshness CI workflow); ask-on-risk if publishing. Checks: `node scripts/check-pages-links.mjs`, `node --test docs/sections/*.test.mjs`, `go run ./tools/langscan`. Forecast: >400 reviewable local slices.

## Specs

### S1 — Information architecture (issue, verbatim)
> **Restructure by reader task**, with short, scannable pages:
> 1. **Start**: what NRCC is, requirements, quick start (one compose path).
> 2. **Operate**: upgrade, backups/restore, recovery, remote access/VPN, logs.
> 3. **Configure**: settings by section (Node-RED settings, security, env vars, AI, backups), each with what it does, defaults and when a restart is needed.
> 4. **Security**: auth surfaces, exposure model, hardening.
> 5. **Reference**: env contract, API (OpenAPI), compatibility, limitations.
> 6. **Contribute**: architecture, ADRs, contributing, release process. History and specs stay out of the operator path.

Acceptance: "The docs follow the Start / Operate / Configure / Security / Reference / Contribute structure, with no duplicated procedures."

### S2 — Writing and duplication (issue, verbatim)
> Writing rules:
> - One topic per page, with a "TL;DR / steps" block first and details after.
> - No duplicated procedures: link to the single source.
> - Short sentences, and code blocks the reader can copy and paste.

Acceptance: "Each operator page starts with a short summary or steps block." The no-duplication clause also applies to S1.

### S3 — GitHub Pages visual design and navigation (issue, verbatim)
> **GitHub Pages refresh**:
> - Apply the new design system and brand mark (after #1083 merges).
> - Navigation mirrors the sections above.
> - Replace screenshots with the current UI, in both themes.
> - Keep `pages-freshness.yml` and the section tests (`docs/sections/*.test.mjs`) passing, and update them for the new structure.

Acceptance: "GitHub Pages uses the new design and brand mark, with navigation matching the structure and current screenshots."

### S4 — Screenshots (issue, verbatim)
> - Replace screenshots with the current UI, in both themes.

Acceptance: S3 requires current screenshots in both themes. Capture the real current app; keep captures fresh with the Pages freshness check.

### S5 — Checks (issue, verbatim)
> - Keep `pages-freshness.yml` and the section tests (`docs/sections/*.test.mjs`) passing, and update them for the new structure.

Acceptance: "Link checks (`scripts/check-pages-links.mjs`), Pages tests and the language policy pass."

## Tasks

- T1 S1/S2 — Core README and install/upgrade canonicalization; done; route=bounded writer; commit=`1d0c6ba`.
- T2 S1/S2 — Six public task source pages and operator-doc summaries/canonical links; done; route=bounded writer; commit=`eb4e2be`.
- T3 S3/S5 — Pages navigation/brand and test updates; applies the existing implementation, not competing artboards; done; route=bounded writer; commit=`f837616`.
- T4 S4/S5 — Real current-app captures in both themes and freshness; done; route=bounded writer; commit=`1e9afe2`.

## Log

- L1: User request verbatim: `Resuelve la issue #1084`
- L2: #1083 merged at `b1da6a2`.
- L3: T1 completed: canonical Compose and upgrade guidance. Two Pages test files passed; 31 links checked; structural check passed with 6 assertions. No behavioral RED applies to passive documentation.
- L4: T2 completed: task navigation and operator quick paths. Two Pages test files passed; 31 HTML links checked. Markdown link coverage remains a known gap to address in T3. No behavioral RED applies to passive documentation.
- L5: T3 completed: Pages checks first reproduced missing routes/404s (RED), then passed with 58 links checked, the mark and both section test files; workflow scans passed. An independent verifier confirmed fragments and roadmap preservation. Focused skip-link contrast improved from 2.90:1 to 5.66:1; Playwright at 1280px and 360px verified keyboard navigation without overflow. Palette/padding feedback remains advisory and is not confirmed as a defect. Language scan exited 0 with 36 unrelated findings. Local slice boundaries: T1–T2, 255 lines; T3, 378 lines. Ask-on-risk if publishing.
- L6: T4 completed; final local slice: 113 authored changes. Real Vite Overview from synthetic fixtures captured in light and dark at 1440x1000; worker RED from placeholders, then GREEN. 61 strict links, 3 Node test files, and language scan passed (exit 0 with 36 unrelated findings). Independent commit-bound workflow verification included negative probes and confirmed distinct WebPs. Parent headless Chromium decoded both at 1440px and 390px without horizontal overflow; original-vs-WebP SSIM: 0.997648/0.997814. The verifier could not replay Vite in its isolated copy (dependencies unavailable; protected paths were not read). Actual remote Actions/Pages rollout was not run; nothing was remotely published.
