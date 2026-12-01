<!--
  Screenshots — capture provenance and freshness policy.
  Inlined in docs/index.html as the current Overview in light and dark themes.
-->

The Pages captures show the real current NRCC interface in both themes.
They use synthetic Playwright fixture data, not a live installation or
private environment. The `data-freshness-stamp="issue-1084"` attribute
records the capture slice; the Pages freshness check rejects untracked
stamps and placeholders.

- **Capture process.** Run the frontend with `npm run dev -- --host
  127.0.0.1 --port 4173`, then use Playwright Chromium with local API
  routes fulfilled from `frontend/src/test/msw/fixtures.ts` and
  `frontend/e2e/helpers.ts`. Set `PLAYWRIGHT_BROWSERS_PATH` to an isolated
  browser cache. Capture `/overview` with `cc-theme` set to `light` and
  `dark`; write WebP files to `docs/assets/screenshots/overview-light.webp`
  and `overview-dark.webp`.
- **Replacement policy.** When the app's public Overview changes, recapture
  both themes, update the tracked files and image dimensions in
  `docs/index.html`, and keep the `issue-1084` provenance stamp until a new
  named capture slice replaces it.
- **Fixture boundary.** Captures communicate layout and real UI states only;
  values are synthetic and must not be interpreted as a production system's
  health or configuration.
