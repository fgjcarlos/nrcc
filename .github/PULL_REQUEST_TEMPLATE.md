## What and why

<!-- What does this PR change, and why? Link the issue: "Closes #123" -->

## How to test

<!-- Steps a reviewer can follow: page, action, expected result. -->

## Screenshots

<!-- For UI changes: before / after, dark and light theme. Delete if not applicable. -->

## Checklist

- [ ] `go test ./...` passes
- [ ] `cd frontend && pnpm typecheck && pnpm lint && pnpm test --run && pnpm i18n:check` passes
- [ ] New user-visible copy is in both `en` and `es` catalogs
- [ ] Docs updated if behavior, configuration or the API changed (`docs/openapi.yaml` + `pnpm gen:api`)
- [ ] Checked dark and light themes and a narrow (phone) screen, if UI changed
- [ ] If an AI agent wrote part of this, I have reviewed and tested it myself
