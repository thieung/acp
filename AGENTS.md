# acp: notes for coding agents

acp is one Go binary (CLI, MCP server, web dashboard) that links agent skills across a fleet of
repos and worktrees, plus a thin macOS app in `desktop/` (Swift). `README.md` is the user guide;
this file is only what an agent needs to change the code safely.

## Commands

| Need | Command | Time |
|---|---|---|
| One test | `go test ./internal/<pkg> -run '<TestName>' -count=1` | 1-5s |
| One package | `go test ./internal/<pkg>` | `commands` ~35s, `core` ~75s (serial, in-process) |
| Lint | `golangci-lint run ./...` (v2, `.golangci.yml`) and `shellcheck install.sh scripts/*.sh scripts/lib/*.sh scripts/tests/*.sh .githooks/pre-push` | <10s |
| Full gate before you say done | `sh scripts/verify.sh --skip-linux --skip-desktop` | ~3 min |
| Everything (what the pre-push hook runs) | `sh scripts/verify.sh` (needs Docker and Xcode tools) | ~6 min |

There is no CI on pull requests: `verify.sh` is the gate. Paste its step lines in your report.

## Map

- `cmd/acp`: entry point only.
- `internal/commands`: argument parsing (`parse.go`), the command table (`table.go`) and one file
  per command. Tests run the real binary as a child process.
- `internal/core`: linking engine, ledger, locks, AgentKit (`ak`) calls. Tests run in-process.
- `internal/scan`: findings and their EN/VI explanations (`catalog_en.json`, `catalog_vi.json`).
- `internal/web`: dashboard server (`kinds.go` lists the actions) and `static/app.js`.
- `internal/testkit`: the disposable fixture (control plane, repo, worktree, fake `ak`/`claude`/`codex`).

## What the checks already enforce

Their failure messages say what to fix, so these need no rule below:
`Args` lookups of undeclared flags (`TestEveryArgsLookupIsDeclared`), `app.js` kinds versus
`kinds.go` and `scan.FixKinds` (`TestDashboardKindsExist`), EN/VI catalog parity
(`TestCatalogsMatch`), a read-only preview for every dashboard mutation, no HTML sinks in `app.js`,
the `acp describe` contract, entry points linked last (`entrypoint_test.go`), unchecked errors
outside tests (errcheck), shell lint (shellcheck).

## Rules

| Rule | Enforced by | Evidence | Last verified |
|---|---|---|---|
| A test that only runs acp and git as child processes uses `testkit.NewParallel` and sets variables with `f.Setenv`. A test that calls env-reading code in-process (anything in `internal/core`, `agentCLIs`, `Main`) or times something uses `testkit.New`, with a comment saying why | text only (Tier 4); Go panics on `t.Setenv` in a parallel test | `internal/commands` went from ~95s to ~30s; `connect_test.go`, `sync_test.go` | 2026-12-21 |
| Drop an error only as `_ = f()` with a comment giving the reason; never add `nolint` or a shellcheck `disable` | errcheck for the first half; text only for suppressions | audit of 2026-12-08 | 2026-12-21 |
| A user-visible change adds an entry under `## Unreleased` in `CHANGELOG.md` | text only (Tier 4) | 18 of the first 27 commits | 2026-12-21 |
| Do not edit `.agents/skills/codebase-gardener/` or `.github/workflows/codebase-gardener.yml`: they are installed as a unit | text only (Tier 4) | #23 | 2026-12-21 |
