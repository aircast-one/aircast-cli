# Contributing to aircast-cli

aircast-cli is a Go CLI that bridges traditional MAVLink ground control software
(QGroundControl, Mission Planner, MAVProxy) to the Aircast WebSocket MAVLink proxy
over TCP/UDP. The entry point is `cmd/aircast-cli/main.go`; supporting packages live under
`internal/` (`api`, `auth`, `cli`, `ui`).

This is a standalone Go module inside the `aircast` monorepo tree — it has its own
`go.mod` and does not participate in the parent repo's `go.work`. The justfile sets
`GOWORK=off` for every recipe for this reason; do the same if you run `go` commands
by hand (`GOWORK=off go build ./...`).

## Requirements

- Go version pinned in `go.mod` (`go 1.25.0`). Don't build with a different toolchain.
- [`just`](https://github.com/casey/just) as the task runner — run `just` with no
  arguments to list all recipes.
- `golangci-lint` for linting (`brew install golangci-lint` or see
  https://golangci-lint.run/usage/install/).
- `lefthook` for git hooks — installed and wired up by `just setup-dev`.

## Building and running

```bash
just build          # build ./aircast-cli for the host platform
just run            # connect, with LOG_LEVEL=info
just debug          # connect, with LOG_LEVEL=debug
just trace          # connect, with LOG_LEVEL=trace
just build-target pi   # cross-build: linux|pi|darwin|windows|all
```

A local, gitignored `.env` (see `.env.example`) can set `AIRCAST_*` / `LOG_LEVEL`
overrides for `just run`/`debug`/`trace` — `just` loads it automatically via
`set dotenv-load`.

## Testing

```bash
just test                # go test ./... -v -race
just coverage html       # generate and open an HTML coverage report
```

New behavior needs a test alongside the existing ones in the relevant
`internal/<package>` directory — there's no separate test harness to wire up.

## Before committing

```bash
just pre-commit
```

This runs `golangci-lint run --fix`, `go fmt ./...`, `go mod tidy`, `just build`,
and `just test` in sequence. `just setup-dev` installs `lefthook` and
`golangci-lint` and wires up the git hooks so this runs automatically on commit —
don't bypass it with `--no-verify`.

## Commits and releases

Keep commit messages short and in the imperative (see `git log`: `"chore: migrate
Makefile to justfile"`, `"Add device memory and OpenTelemetry tracing support"`).
This repo takes PRs (see PR #1) as well as direct pushes to `master`.

Releases are cut with `just release <type>` (`patch|minor|major|dev|alpha|rc`) —
it computes the next tag from existing tags and pushes it. Don't tag manually.
