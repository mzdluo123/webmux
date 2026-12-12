# Code Conventions and Common Patterns

Detail moved out of `AGENTS.md`, which has a 10 KiB budget. The short versions in `AGENTS.md` are the rules you need on every change; read this page when you touch the area below.

## Go

- Follow [the Go quality baseline](../go-style.md), based on the Uber Go Style Guide with documented local exceptions.
- New Go code must add no lint warnings. Use the pinned golangci-lint release and `make go-lint`.
- Go uses gofmt.
- Return contextual Go errors and API JSON errors with meaningful HTTP statuses.
  - Services report sentinel error kinds (for example `workspace.ErrConflict`).
  - Only `internal/api/errors.go` maps them to statuses.
- Preserve cancellation and deadlines for PTY writes, and join spawned connection goroutines.
- Protect manager/session state with existing locks. Release locks before blocking network or PTY operations.
- Shared output chunks stay immutable. Exit publication follows PTY drain and process cleanup.

## Commands, launch, and security

- Execute commands as argv, not shell-expanded strings.
- Session creation takes a saved custom launch `configId`, an explicit full `cmd`/`env`, or neither to start the server's default login shell (`configId` is mutually exclusive with `cmd`/`env`).
- A new install seeds ordinary, editable launch configs (`internal/launch/presets.go`, listed in [cli-agents](../cli-agents.md)). Nothing is wrapped implicitly at run time.
  - Loading `.bashrc` requires an explicit command such as `/usr/bin/env bash -ic 'exec -- "$@"' webmux opencode`, the form the presets and hybrid mode accept.
- Preserve authentication and Origin checks on API/WebSocket paths.
- Logs contain operational metadata only. Configuration responses expose public fields only.

## Wire contract

- Backend payloads and `web/src/contracts/schemas.ts` form one contract.
- Every JSON body and frame the controller or hub encodes or decodes is a type in `internal/contract`, converted from service types in `internal/wire`.
- Services emit typed `session.Message` values and leave client-visible JSON encoding to transport projections.
- Keep frame handling in `internal/hub` and `web/src/hooks/terminal/terminal-socket.svelte.ts` (composed by `useTerminal` in `terminal.svelte.ts`) aligned.
- When changing JSON fields, update schemas, contract types, and consumers together.
- Re-record `internal/api/testdata/wire` with `go test ./internal/api -run TestWireSnapshots -update`.

## Frontend

- Frontend files use Vite+ `vp fmt` (Oxfmt) with an 80-column print width, two spaces, semicolons, trailing commas, and Svelte formatting enabled.
- Vite+ `vp lint` (Oxlint) checks JS/TS and Svelte script blocks, with type-aware Promise rules for `.ts` and `.svelte.ts`. Keep `svelte-check --tsgo` for Svelte template and type diagnostics, and ESLint for architecture and template rules.
- TypeScript is strict with `noUncheckedIndexedAccess`. `$lib` aliases `web/src/lib`.
- Follow existing names: PascalCase Svelte components, camelCase TypeScript functions, `*Schema` Zod contracts, `*.svelte.ts` rune-bearing hooks, Go `*_test.go`, and Playwright `*.spec.ts`.
- Before writing UI, look for an existing component in `web/src/lib/components/ui/`, then `web/src/components/`, then the shadcn-svelte registry.
  - Give design-system components a new variant or size instead of restyling them with `class`.
- Run `pnpm --dir web check:arch` before finishing frontend work.
  - The committed baselines are empty, so any violation fails. Fix it rather than adding `eslint-disable`/`jscpd:ignore` or growing a baseline.
  - A baseline is only for adopting a new rule that has existing violations, followed by `pnpm --dir web arch:ratchet` as they are fixed.
  - See [Frontend Architecture Guard](../frontend-architecture.md).
- Icons: use Iconify for new or changed UI icons, preferring the `tabler` collection for visual consistency.
  - Bundle the required icon data locally so icons work without a public icon API.
  - Migrate existing direct icon-library imports when updating the related UI.
  - Icon-only controls must have an accessible name and a visible tooltip. Decorative icons use `aria-hidden="true"`. See [Icons](../design-system.md#icons).
- State and effects, per [Frontend Code Quality](../frontend-style.md):
  - `$state` only for state that drives rendering, and `$derived` for computed values.
  - `$effect` only for side effects with cleanup.
  - Stable business IDs for keyed lists, typed `$props()`, and Svelte 5 event attributes (`onclick`) rather than `on:` directives.
  - Use lifecycle cleanup for sockets, xterm, listeners, and observers.
- Reuse `api.ts` and `ws.ts`. Use their existing request and reconnect conventions.
- Validate HTTP responses, WebSocket JSON, and local settings with Zod before updating state. Derive types with `z.infer`.
  - High-risk request bodies use the optional body schema in `api()` and are validated before any network request.
  - PTY data stays binary, not JSON or decoded text.
- Frontend failures use `APIError`. HTTP 401 triggers `webmux:auth`.

## Development commands

Run from the repository root.

- `pnpm --dir web install --frozen-lockfile`: install locked frontend dependencies.
- Vite+ 1.6.0 is a project-local dependency installed by pnpm; use `pnpm --dir web exec vp`, not a global `vp` installation. pnpm remains the package manager.
- `pnpm --dir web exec vp build`: build the frontend without the separate Svelte type check; use `pnpm --dir web build` for both.
- `make web`: install dependencies, run Svelte/TypeScript checks, and build `web/dist`.
- `make build`: build the frontend first, then the embedded Go executable `bin/webmux`.
- `make build-fast`: local iteration with cached dependencies and embedded assets. Skips type checking and uses faster Brotli compression. Run `make frontend-fast` for the archive alone; use `make build` for a checked, fully compressed binary.
- `make release`: build every release artifact into `bin/`: Linux, macOS and Windows binaries, Windows trays and NSIS installers, deb/rpm packages, `install.sh` and `SHA256SUMS`, then sign it.
  - `VERSION=X.Y.Z-dev.N` builds a development release with versioned file names, signed with `WEBMUX_DEV_SIGNING_KEY` instead of `WEBMUX_RELEASE_SIGNING_KEY`.
- `./bin/webmux --listen 127.0.0.1:7681`: run the backend and embedded production app.
- `pnpm --dir web dev`: run Vite+ at `http://127.0.0.1:5173`.
- `pnpm --dir web check`: check Svelte/TypeScript with `svelte-check --tsgo` without building; warnings fail.
- `pnpm --dir web check:test`: type-check `web/src` and top-level `web/test/*.test.ts` with `svelte-check --tsgo`.
- `make check`: build the frontend, check test types and formatting, run the doc and persistence guards, Oxlint, the architecture guard, `go vet` and `golangci-lint`.
- `make docs-check`: run the documentation/spec size and tree-layout guard (`internal/docguard`).
- `make persistence-check`: run the persistence inventory guard (`TestPersistence*` in `internal/archtest`).
- `make go-lint`: run `golangci-lint` after verifying the pinned release.
- `make test`, `make test-fast`, `make test-go`, `make test-unit`, `make test-browser`, `make test-e2e`, `make test-performance`, `make test-install`, `make cover`, `make cover-go`, `make cover-web`: see [testing](testing.md).
- `make tray`, `make installer`, `make linux-packages`: build the Windows tray, the NSIS installers and the deb/rpm packages (also run by `make release`).
- `pnpm --dir web lint`: run project-local `vp lint --deny-warnings .`, including type-aware Promise rules, on frontend code.
- `pnpm --dir web check:arch`: run the frontend architecture guard (ESLint design-system rules, dependency-cruiser, jscpd, knip, architecture test).
- `pnpm --dir web exec vp fmt .` / `pnpm --dir web exec vp fmt --check .`: apply/check frontend formatting.
- `make format` / `make format-check`: apply/check gofmt and Vite+ formatting on configured repository targets.

Vite+ proxies `/api` and `/ws` to backend port 7681.
Run the backend separately and add `allowed_origins = ["http://127.0.0.1:5173"]` to its development TOML. Otherwise browser write requests are rejected.
Configuration defaults to `~/.config/webmux/config.toml`. `-config`, `-listen`, and `-token` override startup settings.
