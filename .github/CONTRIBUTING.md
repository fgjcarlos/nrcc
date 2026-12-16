# Contributing to nrcc

Thanks for your interest. This document covers how to get set up locally, what the workflow looks like, and how to send a change. By taking part you agree to follow the [Code of Conduct](CODE_OF_CONDUCT.md).

## Supported platforms

nrcc is **Linux-only at compile time** (see [ADR 0004 — Linux-only build](../docs/adr/0004-linux-only-build.md)). The Go backend uses POSIX-only syscall symbols (`syscall.Flock`, `syscall.Stat_t`, `syscall.O_NOFOLLOW`, …) that don't exist on Windows or macOS, and the rest of the codebase (`/proc/stat`, `syscall.Sysinfo`, lockfiles) is Linux-specific by design.

- **Build & test on Linux** (amd64, arm64) — the only supported path.
- **On macOS or Windows:** use Docker ([ADR 0003](../docs/adr/0003-one-nrcc-per-node-red.md) is the reference deployment anyway). A Linux VM also works.

If `go build ./...` fails on your machine with `undefined: syscall.Flock` or `undefined: syscall.Stat_t`, the build is failing because you're not on Linux — not because of a bug. Either run the build inside the project's Docker image or move to a Linux host.

## Local setup

Requirements:

- Go 1.27+
- Node.js 22+ and pnpm 11+ (npm is intentionally not supported — see [`pnpm-workspace.yaml`](../pnpm-workspace.yaml))
- Node-RED in `$PATH` (`npm install -g node-red`)

Get the code and install frontend dependencies:

```bash
git clone https://github.com/fgjcarlos/nrcc.git
cd nrcc
pnpm install   # resolves the frontend workspace
```

## Running locally

```bash
task up                               # full stack from source in Docker (Taskfile.yml)

# or, natively, two terminals:
cd frontend && pnpm build && cd ..    # go:embed needs frontend/dist
go run .                              # Go backend on :3001 (supervises Node-RED)
cd frontend && pnpm dev               # Vite with HMR on :5173, proxies /api to :3001
```

## Running tests

```bash
task test                             # go test ./... (creates the frontend/dist stub)
cd frontend && pnpm test --run        # Vitest
cd frontend && pnpm lint              # ESLint
cd frontend && pnpm typecheck         # tsc --noEmit
cd frontend && pnpm i18n:check        # no hardcoded JSX copy
cd frontend && pnpm test:e2e          # Playwright against mocked fixtures
```

CI runs the same commands on every PR — see [`.github/workflows/pr.yml`](workflows/pr.yml). A PR that's red locally will be red in CI.

## Workflow

We use trunk-based development against `main` with short-lived branches and squash merges.

1. **Open an issue first** for anything that's not trivial. It's a chance to align on scope before code lands.
2. **Branch from `main`** with a descriptive prefix: `fix/`, `feat/`, `chore/`, `docs/`, `refactor/`, `test/`, `ci/`. Example: `fix/backups-listpaginated-query`.
3. **Write conventional commits** — `type(scope): subject` (e.g. `fix(auth): rotate session on password change`). The PR title follows the same format.
4. **Keep PRs focused.** One concern per PR. If a change starts spreading, split it.
5. **Reference issues** in the PR body (`Refs #N` for related, `Closes #N` for the one you're resolving).
6. **Let CI run.** Backend and frontend gates must be green before review.

## What to include in a PR description

- **Summary**: 1–3 bullets explaining what changed.
- **Why**: the motivation. If it's a bug, link to the issue and explain the root cause.
- **Test plan**: how to verify the change works. For UI changes, mention which page/flow to exercise manually.
- **Out of scope**: anything you noticed but deliberately didn't fix, with a link to the follow-up issue if you opened one.

## Reporting bugs

Open an issue with:

- What you expected to happen
- What actually happened
- Steps to reproduce
- Versions: `nrcc --version`, Node-RED version, OS

If the bug involves backups, configuration, or anything that touches stored state, attach the relevant file from `data/` (with secrets redacted) when possible.

## Code style

- **Go**: idiomatic Go, `gofmt`, `go vet`. The CI lint gate is `golangci-lint run --config=.config/golangci.yml ./...` and it is repo-wide (not a ratchet) — a green CI requires zero findings. Run it locally before pushing: `golangci-lint run --config=.config/golangci.yml ./...`. Tests follow table-driven patterns where useful.
- **TypeScript / React**: feature-folders under `frontend/src/features/`, shared primitives under `frontend/src/shared/`. Avoid `any` — if you reach for it, that's a signal to reshape the type. Tests use Vitest + Testing Library; mocks for `useAuth` go through the helpers in `features/auth/__test-utils__/`.
- **Installer script**: `docs/install.sh` is the canonical POSIX `sh` installer, published at `https://raw.githubusercontent.com/fgjcarlos/nrcc/main/docs/install.sh`. Edit that file directly; the URL is the contract. Keep it portable to `/bin/sh` (no Bash-only syntax).

## Security

If you find a security issue, please **don't open a public issue**. Report it through a [private security advisory](https://github.com/fgjcarlos/nrcc/security/advisories/new) (see [SECURITY.md](SECURITY.md)).

## Language policy

All repository-maintained technical artifacts are written in English:
source code comments, log messages, developer-facing errors, scripts,
configuration examples, API descriptions, CI workflow comments,
documentation, issue and PR templates, and contributor-facing files.

User-visible product copy is the only exception: it lives in the i18n
catalogs under `frontend/src/locales/` (English default, Spanish
translation). `pnpm i18n:check` rejects hardcoded JSX copy.

## License

By contributing, you agree your contributions will be licensed under the [Apache License 2.0](../LICENSE).
