## Gardening Report (2026-12-08)

### Scope checked
- Merged PRs #1–#21 (`recent-prs.json`), the last 10 default-branch commits (`recent-commits.tsv`,
  dd4488a..fcae145), `churn.txt`, `reverts.tsv` (empty), `recent-diffs.patch`.
- Fix commits read in full: c2d96a0 (#21, entry points linked last), 892e37b (#13, GOROOT go in build scripts).
- Rule files: none (`AGENTS.md`, `CLAUDE.md`, `GEMINI.md` and `.cursor/rules/` are absent at the repo root).
- Verify path: `scripts/verify.sh`, `.githooks/pre-push`.

### Guardrails (max 2)
1. **Shell scripts that run `go` without the GOROOT helper**: Tier 2, fixed (0 violations on HEAD; guardrail only)
   - **Evidence:** a real bug, threshold 1, occurrences 1. #8 (13217fd) added the GOROOT/PATH mismatch
     handling inline to `scripts/verify.sh` only. `scripts/build-release.sh` and `scripts/build-desktop.sh`
     kept calling `go build` with the wrong go, so builds failed with "compile: version X does not match go
     tool version Y". #13 (892e37b, shipped in #16) moved the logic into `scripts/lib/use-goroot-go.sh`
     and sourced it in all three scripts. Nothing stops the next script that runs `go` from skipping it.
   - **Guardrail:** `scripts/tests/check-goroot-go.sh [dir]`. For each `*.sh` under `scripts/` (skipping
     `scripts/tests/fixtures` and the helper itself) that runs `go build|test|vet|run|install|generate`
     on a non-comment line, the script must source `scripts/lib/use-goroot-go.sh` and call
     `use_goroot_go`. Error: `check-goroot-go: <file> runs go without use_goroot_go; add near the top:`
     followed by the two exact lines to add. Fixtures: `scripts/tests/fixtures/goroot-go/bad/build.sh`
     (must fail) and `.../good/build.sh` (must pass), tested by `scripts/tests/test-check-goroot-go.sh`.
     Both run as `scripts/verify.sh` steps, so the pre-push hook enforces them.
   - **Why not a higher tier:** Tier 1: these are POSIX sh scripts, so no type or architecture can force
     a script to source a helper before calling `go`. A shared wrapper such as `scripts/lib/go.sh` would
     still need this same check to stop direct `go` calls.
   - **Replay proof:** NOT RUN BY ME. In this session Bash is limited to plain `git` commands, so I could
     not run `replay.sh`, the check or its fixture test. `.garden/run/replay.args` asks the host to run:
     `replay.sh --at 892e37b~1 --with scripts/tests/check-goroot-go.sh --with scripts/tests/fixtures/goroot-go/bad/build.sh --with scripts/tests/fixtures/goroot-go/good/build.sh --grep 'runs go without use_goroot_go' -- sh scripts/tests/check-goroot-go.sh`.
     Hand trace of `git show 892e37b~1:scripts/build-release.sh`: line 23 holds
     `(cd "$root" && CGO_ENABLED=0 GOOS=$os GOARCH=$arch go build -trimpath \` and the file never sources
     the helper. The check should therefore print `check-goroot-go: scripts/build-release.sh runs go without
     use_goroot_go` and exit 1. It should flag `build-desktop.sh` and `verify.sh` there too, since neither
     sourced a helper that did not exist yet. Until the host replay passes, treat this guardrail as UNPROVEN.
   - **Blast radius:** HEAD fcae145. A hand-run grep found the go-running scripts: `build-release.sh`,
     `build-desktop.sh` and `verify.sh`. All three source the helper and call `use_goroot_go`, so I expect 0
     violations. Changed files: 4 new files and `scripts/verify.sh` (+4 lines); about 75 lines in total.
   - **Verification:** not run in this session (no permission to execute scripts). The host runs
     `sh scripts/verify.sh --skip-linux --skip-desktop`, which now includes `check-goroot-go.sh` and
     `test-check-goroot-go.sh`.
   - **Status:** working tree only; the host publishes.
   - **Rollback:** delete `scripts/tests/check-goroot-go.sh`, `scripts/tests/test-check-goroot-go.sh` and
     `scripts/tests/fixtures/goroot-go/`, then remove the two `step` lines (and their comment) from
     `scripts/verify.sh`.

### Considered and rejected
- Runtime entry points linked before their hooks (#21, c2d96a0): a real bug, but #21 already ships a
  Tier 1–2 guard (`stage`/`finishLast` in `internal/core/engine.go`, plus
  `TestEntryPointsAreLinkedAfterEverythingElse` and `TestEntryPointReplaceIsAtomic`). Nothing to add.
- `CHANGELOG.md` / `README.md` churn (9 and 7 of 20): docs updates that come with each feature, not a weed.
- `internal/testkit/testkit.go` touched in 4 PRs (#14, #16, #18, #20): each change adds a fixture for its
  own feature. It is not mixed concerns and has no failures attributed to it.
- `internal/commands/table.go`, `describe.go`: 3 touches each, each registering a new command. This is the
  expected extension point, not a hot spot.
- Silent `os.Remove(tmp)` with its error ignored in `swapLink` (#21): a cleanup step on an error path that
  already returns. It is deliberate, and 1 occurrence is below the Tier 2 threshold.

### Rule pruning
- None needed: the repo has no agent rule file. If one is added later, add this row:
  `| Scripts that run go source scripts/lib/use-goroot-go.sh | scripts/tests/check-goroot-go.sh (Tier 2) | #8, #13 | 2026-12-08 |`

### Watchlist
- (Watchlist off; report only.) Weed `go-script-without-goroot-helper`: tier 2, occurrences 1, threshold 1
  (real bug), refs 892e37b, status proposed.
- Weed `ignored-error-on-cleanup-remove`: tier 2, occurrences 1, threshold 2, refs c2d96a0, status watching.
