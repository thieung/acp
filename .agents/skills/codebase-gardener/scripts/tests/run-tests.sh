#!/usr/bin/env bash
# Tests for the codebase-gardener scripts. Each case runs in its own temporary
# git repository. Usage: bash scripts/tests/run-tests.sh
set -euo pipefail

here=$(cd "$(dirname "$0")" && pwd)
scripts=$(cd "$here/.." && pwd)
work=$(mktemp -d "${TMPDIR:-/tmp}/gardener-tests.XXXXXX")
trap 'rm -rf "$work"' EXIT

# Isolate git from the caller's configuration and environment.
export GIT_CONFIG_NOSYSTEM=1
export GIT_CONFIG_GLOBAL="$work/gitconfig"
git config --global user.name "Gardener Test"
git config --global user.email "gardener@example.test"
git config --global init.defaultBranch main
git config --global commit.gpgsign false
unset GARDEN_MAX_FILES GARDEN_MAX_CHANGED_LINES GARDEN_DENY_PATHS GARDEN_DENY_NAMES GARDEN_ALLOW_WATCHLIST
export TMPDIR="$work/tmp"
mkdir -p "$TMPDIR"

passed=0
failed=0
skipped=0
out=""
status=0

# run CMD...: runs CMD, keeps its output in $out and exit status in $status
run() {
  set +e
  out=$("$@" 2>&1)
  status=$?
  set -e
}

ok() {
  passed=$((passed + 1))
  printf 'ok   %s\n' "$1"
}

skip() {
  skipped=$((skipped + 1))
  printf 'skip %s\n' "$1"
}

not_ok() {
  failed=$((failed + 1))
  printf 'FAIL %s\n' "$1"
  printf '     exit %s, output:\n' "$status"
  printf '%s\n' "$out" | sed 's/^/     | /'
}

# expect NAME STATUS [REGEX]: the last run exited STATUS and printed REGEX
expect() {
  if [ "$status" -eq "$2" ] && { [ $# -lt 3 ] || printf '%s\n' "$out" | grep -Eq -- "$3"; }; then
    ok "$1"
  else
    not_ok "$1 (wanted exit $2${3:+ and /$3/})"
  fi
}

new_repo() {
  local d
  d=$(mktemp -d "$work/repo.XXXXXX")
  git -C "$d" init -q
  printf 'console.log("hi")\n' >"$d/app.js"
  mkdir -p "$d/src" "$d/.github/workflows"
  printf 'export const a = 1\n' >"$d/src/a.ts"
  printf 'name: ci\n' >"$d/.github/workflows/ci.yml"
  git -C "$d" add -A
  git -C "$d" commit -qm initial
  printf '%s\n' "$d"
}

# no_leftovers REPO: only the main worktree is left and no temp dir remains
no_leftovers() {
  local repo=$1 count
  count=$(git -C "$repo" worktree list --porcelain | grep -c '^worktree ')
  [ "$count" -eq 1 ] || return 1
  [ -z "$(find "$TMPDIR" -mindepth 1 -maxdepth 1 2>/dev/null)" ]
}

# ---------------------------------------------------------------- replay.sh
replay_tests() {
  local r fix
  r=$(new_repo)
  # History: a weed lands, then a fix removes it.
  printf 'try { run() } catch {}\n' >"$r/src/bad.ts"
  git -C "$r" add -A
  git -C "$r" commit -qm "add silent catch"
  printf 'try { run() } catch (e) { report(e) }\n' >"$r/src/bad.ts"
  git -C "$r" add -A
  git -C "$r" commit -qm "fix silent catch"
  fix=$(git -C "$r" rev-parse HEAD)
  # The new check exists only in the working tree.
  mkdir -p "$r/checks"
  printf '%s\n' '#!/usr/bin/env bash' \
    'if grep -rn "catch {}" src; then echo "no-silent-catch: use report() from src/errors.ts"; exit 1; fi' \
    >"$r/checks/no-silent-catch.sh"

  run bash -c "cd '$r' && bash '$scripts/replay.sh' --at '$fix~1' --with checks/no-silent-catch.sh -- bash checks/no-silent-catch.sh"
  expect "replay: PROVEN when the check fails before the fix" 0 "^replay: PROVEN$"
  if no_leftovers "$r"; then ok "replay: worktree removed after PROVEN"; else not_ok "replay: worktree removed after PROVEN"; fi

  run bash -c "cd '$r' && bash '$scripts/replay.sh' --at '$fix' --with checks/no-silent-catch.sh -- bash checks/no-silent-catch.sh"
  expect "replay: UNPROVEN when the check passes" 1 "UNPROVEN the check passes"
  if no_leftovers "$r"; then ok "replay: worktree removed after UNPROVEN"; else not_ok "replay: worktree removed after UNPROVEN"; fi

  run bash -c "cd '$r' && bash '$scripts/replay.sh' --at '$fix~1' --with checks/no-silent-catch.sh --grep 'use report\\(\\)' -- bash checks/no-silent-catch.sh"
  expect "replay: PROVEN with a matching --grep" 0 "^replay: PROVEN$"

  run bash -c "cd '$r' && bash '$scripts/replay.sh' --at '$fix~1' --with checks/no-silent-catch.sh --grep 'use report' --check-current -- bash checks/no-silent-catch.sh"
  expect "replay: PROVEN with --check-current when the current tree passes" 0 "passes on the current tree"

  run bash -c "cd '$r' && bash '$scripts/replay.sh' --at HEAD --check-current -- false"
  expect "replay: a check that always fails is UNPROVEN with --check-current" 1 "does not pass on the current tree"

  run bash -c "cd '$r' && REPLAY_REQUIRE_GREP=1 bash '$scripts/replay.sh' --at HEAD -- false"
  expect "replay: REPLAY_REQUIRE_GREP=1 makes --grep mandatory" 2 "--grep is required"

  run bash -c "cd '$r' && bash '$scripts/replay.sh' --at '$fix~1' -- bash -c 'kill -KILL \$\$'"
  expect "replay: a killed check is an error, not proof" 2 "could not run or was killed"

  # The check fails at REV (.git is a file in the replay worktree) and is
  # killed on the current tree: that is an error, not UNPROVEN.
  run bash -c "cd '$r' && bash '$scripts/replay.sh' --at '$fix~1' --check-current -- bash -c 'if [ -f .git ]; then exit 1; fi; kill -TERM \$\$'"
  expect "replay: a check killed on the current tree is an error" 2 "could not run or was killed on the current tree"
  if no_leftovers "$r"; then ok "replay: worktree removed after a killed current check"; else not_ok "replay: worktree removed after a killed current check"; fi
  run bash -c "cd '$r' && bash '$scripts/replay.sh' --at '$fix~1' --check-current -- bash -c 'if [ -f .git ]; then exit 1; fi; exit 127'"
  expect "replay: a check that cannot run on the current tree is an error" 2 "could not run or was killed on the current tree"

  # A check that reads stdin gets end of file, also under a terminal, where a
  # background job reading the terminal would be stopped and hang the replay.
  if command -v script >/dev/null 2>&1; then
    local tty_cmd pid2 j
    rm -f "$work/replay-tty.pid"
    tty_cmd="cd '$r' && echo \$\$ > '$work/replay-tty.pid' && exec bash '$scripts/replay.sh' --at '$fix~1' -- bash -c 'read -r x; exit 1'"
    if script --version >/dev/null 2>&1; then
      script -qec "$tty_cmd" /dev/null >"$work/replay-tty.log" 2>&1 </dev/null &
    else
      script -q /dev/null bash -c "$tty_cmd" >"$work/replay-tty.log" 2>&1 </dev/null &
    fi
    pid2=$!
    for j in $(seq 100); do
      kill -0 "$pid2" 2>/dev/null || break
      sleep 0.1
    done
    out=$(cat "$work/replay-tty.log")
    if kill -0 "$pid2" 2>/dev/null; then
      # TERM the hung replay itself: its trap stops the check and removes
      # the worktree; then stop the terminal wrapper.
      if [ -s "$work/replay-tty.pid" ]; then kill -TERM "$(cat "$work/replay-tty.pid")" 2>/dev/null || true; fi
      sleep 2
      kill -KILL "$pid2" 2>/dev/null || true
      not_ok "replay: a check that reads stdin does not hang under a terminal (still running after ${j}0 ms)"
    elif printf '%s\n' "$out" | grep -q 'replay: PROVEN'; then
      ok "replay: a check that reads stdin does not hang under a terminal"
    else
      not_ok "replay: a check that reads stdin does not hang under a terminal"
    fi
    wait "$pid2" 2>/dev/null || true
    git -C "$r" worktree prune
  else
    skip "replay: a check that reads stdin does not hang under a terminal (no script command)"
  fi

  # A process the check leaves running is stopped with its process group,
  # also when it ignores SIGTERM.
  rm -f "$work/stubborn-marker"
  run bash -c "cd '$r' && bash '$scripts/replay.sh' --at '$fix~1' -- bash -c '(trap \"\" TERM; sleep 3; touch \"$work/stubborn-marker\") & exit 1'"
  sleep 4
  if [ "$status" -eq 0 ] && [ ! -e "$work/stubborn-marker" ]; then
    ok "replay: a leftover process that ignores SIGTERM is killed"
  else
    not_ok "replay: a leftover process that ignores SIGTERM is killed"
  fi

  # A process the check leaves running is stopped with its process group.
  rm -f "$work/orphan-marker"
  run bash -c "cd '$r' && bash '$scripts/replay.sh' --at '$fix~1' -- bash -c '(sleep 2; touch \"$work/orphan-marker\") & exit 1'"
  sleep 3
  if [ "$status" -eq 0 ] && [ ! -e "$work/orphan-marker" ]; then
    ok "replay: processes the check leaves behind are stopped"
  else
    not_ok "replay: processes the check leaves behind are stopped"
  fi

  run bash -c "cd '$r' && bash '$scripts/replay.sh' --at '$fix~1' --with .GIT/config -- true"
  expect "replay: --with refuses .git in any case" 2 "must not contain"

  git -C "$r" mv app.js app.js.tmp
  mkdir -p "$r/app.js"
  printf 'x\n' >"$r/app.js/inner.txt"
  run bash -c "cd '$r' && bash '$scripts/replay.sh' --at '$fix~1' --with app.js/inner.txt -- true"
  expect "replay: a parent that is a file at REV is a usage error" 2 "parent is not a folder"
  rm -rf "$r/app.js"
  git -C "$r" mv app.js.tmp app.js
  if no_leftovers "$r"; then ok "replay: worktree removed after a usage error"; else not_ok "replay: worktree removed after a usage error"; fi

  run bash -c "cd '$r' && bash '$scripts/replay.sh' --at '$fix~1' --with checks/no-silent-catch.sh --grep 'some other reason' -- bash checks/no-silent-catch.sh"
  expect "replay: UNPROVEN when the failure does not match --grep" 1 "does not match --grep"

  run bash -c "cd '$r' && bash '$scripts/replay.sh' --at '$fix~1' -- definitely-not-a-command-xyz"
  expect "replay: a check that cannot run is an error, not proof" 2 "could not run"
  if no_leftovers "$r"; then ok "replay: worktree removed after an error"; else not_ok "replay: worktree removed after an error"; fi

  run bash -c "cd '$r' && bash '$scripts/replay.sh' --at '$fix~1' --with ../outside -- true"
  expect "replay: --with refuses .." 2 "must not contain"

  run bash -c "cd '$r' && bash '$scripts/replay.sh' --at '$fix~1' --with /etc/hosts -- true"
  expect "replay: --with refuses absolute paths" 2 "relative to the repository root"

  run bash -c "cd '$r' && bash '$scripts/replay.sh' --at no-such-rev -- true"
  expect "replay: unknown commit is a usage error" 2 "unknown commit"

  run bash -c "cd '$r' && bash '$scripts/replay.sh' --at HEAD"
  expect "replay: missing CHECK_CMD is a usage error" 2 "missing CHECK_CMD"

  # Interrupted mid-run: the worktree must still go away.
  local pid i
  local started elapsed
  started=$(date +%s)
  rm -f "$work/term-marker"
  (cd "$r" && exec bash "$scripts/replay.sh" --at "$fix~1" -- bash -c "(sleep 2; touch '$work/term-marker') & sleep 30") >"$work/replay-term.log" 2>&1 &
  pid=$!
  for i in $(seq 100); do
    [ "$(git -C "$r" worktree list --porcelain | grep -c '^worktree ')" -gt 1 ] && break
    sleep 0.1
  done
  kill -TERM "$pid"
  set +e
  wait "$pid"
  status=$?
  set -e
  elapsed=$(($(date +%s) - started))
  out=$(cat "$work/replay-term.log")
  sleep 3
  if [ "$i" -lt 100 ] && [ "$status" -eq 130 ] && [ "$elapsed" -lt 15 ] && no_leftovers "$r" && [ ! -e "$work/term-marker" ]; then
    ok "replay: SIGTERM stops the check and removes the worktree"
  else
    not_ok "replay: SIGTERM stops the check and removes the worktree (elapsed ${elapsed}s)"
  fi

  run bash "$scripts/replay.sh" --help
  expect "replay: --help prints usage" 0 "^Usage: replay.sh"
  rm -rf "$r"
}

# ----------------------------------------------------------- guard-patch.sh
guard_tests() {
  local r p
  r=$(new_repo)
  p="$work/change.patch"

  # Working-tree mode.
  printf 'export const b = 2\n' >"$r/src/b.ts"
  run bash -c "cd '$r' && bash '$scripts/guard-patch.sh'"
  expect "guard: a small change in src/ passes" 0 "OK \\(1 files"
  printf 'on: push\n' >>"$r/.github/workflows/ci.yml"
  run bash -c "cd '$r' && bash '$scripts/guard-patch.sh'"
  expect "guard: an edit under .github/ is rejected" 1 "REJECT .github/workflows/ci.yml"
  git -C "$r" checkout -q -- .github
  mkdir -p "$r/.github/workflows"
  printf 'x\n' >"$r/.github/workflows/new.yml"
  run bash -c "cd '$r' && bash '$scripts/guard-patch.sh'"
  expect "guard: an untracked file under .github/ is rejected" 1 "REJECT .github/workflows/new.yml"
  rm -f "$r/.github/workflows/new.yml" "$r/src/b.ts"
  if [ -z "$(git -C "$r" status --porcelain)" ]; then ok "guard: working-tree mode leaves the index alone"; else not_ok "guard: working-tree mode leaves the index alone"; fi

  # Patch mode: a rename that moves a file into .github/.
  git -C "$r" mv app.js .github/app.js
  git -C "$r" diff --cached -M HEAD >"$p"
  git -C "$r" reset -q --hard
  grep -q '^rename to .github/app.js' "$p" || { status=0 out="patch has no rename header"; not_ok "guard: rename fixture"; }
  run bash -c "cd '$r' && bash '$scripts/guard-patch.sh' --patch '$p'"
  expect "guard: a rename into .github/ is rejected" 1 "REJECT .github/app.js"
  if no_leftovers "$r"; then ok "guard: patch mode removes its worktree"; else not_ok "guard: patch mode removes its worktree"; fi

  # Hand-written patches that try to dodge the path match.
  printf '%s\n' 'diff --git a/./.github/workflows/ci.yml b/./.github/workflows/ci.yml' \
    '--- a/./.github/workflows/ci.yml' '+++ b/./.github/workflows/ci.yml' \
    '@@ -1 +1,2 @@' ' name: ci' '+on: push' >"$p"
  run bash -c "cd '$r' && bash '$scripts/guard-patch.sh' --patch '$p'"
  expect "guard: ./.github is rejected" 1 "does not apply"
  printf '%s\n' 'diff --git a/src/../.github/workflows/ci.yml b/src/../.github/workflows/ci.yml' \
    '--- a/src/../.github/workflows/ci.yml' '+++ b/src/../.github/workflows/ci.yml' \
    '@@ -1 +1,2 @@' ' name: ci' '+on: push' >"$p"
  run bash -c "cd '$r' && bash '$scripts/guard-patch.sh' --patch '$p'"
  expect "guard: src/../.github is rejected" 1 "does not apply"
  printf '%s\n' 'diff --git a/.GitHub/workflows/x.yml b/.GitHub/workflows/x.yml' 'new file mode 100644' \
    '--- /dev/null' '+++ b/.GitHub/workflows/x.yml' '@@ -0,0 +1 @@' '+on: push' >"$p"
  run bash -c "cd '$r' && bash '$scripts/guard-patch.sh' --patch '$p'"
  expect "guard: .GitHub (other case) is rejected" 1 "REJECT .GitHub/workflows/x.yml"
  printf '%s\n' 'diff --git a/.git/hooks/pre-commit b/.git/hooks/pre-commit' 'new file mode 100755' \
    '--- /dev/null' '+++ b/.git/hooks/pre-commit' '@@ -0,0 +1 @@' '+echo pwned' >"$p"
  run bash -c "cd '$r' && bash '$scripts/guard-patch.sh' --patch '$p'"
  expect "guard: a path inside .git/ is rejected" 1 "REJECT"
  if [ ! -e "$r/.git/hooks/pre-commit" ]; then ok "guard: .git/hooks untouched"; else not_ok "guard: .git/hooks untouched"; fi

  printf '%s\n' 'diff --git a/.gitmodules b/.gitmodules' 'new file mode 100644' \
    '--- /dev/null' '+++ b/.gitmodules' '@@ -0,0 +1 @@' '+[submodule "x"]' >"$p"
  run bash -c "cd '$r' && bash '$scripts/guard-patch.sh' --patch '$p'"
  expect "guard: .gitmodules is rejected" 1 "REJECT .gitmodules"

  # .garden/: watchlist opt-in, new ratchets only.
  mkdir -p "$r/.garden"
  printf 'weed\n' >"$r/.garden/watchlist.tsv"
  run bash -c "cd '$r' && bash '$scripts/guard-patch.sh'"
  expect "guard: the watchlist is rejected by default" 1 "REJECT .garden/watchlist.tsv"
  run bash -c "cd '$r' && GARDEN_ALLOW_WATCHLIST=1 bash '$scripts/guard-patch.sh'"
  expect "guard: the watchlist passes with GARDEN_ALLOW_WATCHLIST=1" 0 "OK"
  rm -rf "$r/.garden"
  printf 'try { x() } catch {}\n' >"$r/src/a.ts"
  git -C "$r" commit -qam "a silent catch"
  (cd "$r" && bash "$scripts/ratchet.sh" init silent-catch 'catch \{\}' src >/dev/null)
  run bash -c "cd '$r' && bash '$scripts/guard-patch.sh'"
  expect "guard: a new ratchet whose baseline equals a fresh count passes" 0 "OK \\(2 files"
  printf '9\tsrc/a.ts\n' >"$r/.garden/ratchets/silent-catch.tsv"
  run bash -c "cd '$r' && bash '$scripts/guard-patch.sh'"
  expect "guard: a new ratchet with an inflated baseline is rejected" 1 "does not equal a fresh count"
  printf '(unclosed\nsrc\n' >"$r/.garden/ratchets/silent-catch.pattern"
  run bash -c "cd '$r' && bash '$scripts/guard-patch.sh'"
  expect "guard: a ratchet that cannot be counted is reported as such" 1 "could not count it"
  printf 'catch \\{\\}\nsrc\n' >"$r/.garden/ratchets/silent-catch.pattern"
  rm -f "$r/.garden/ratchets/silent-catch.tsv"
  run bash -c "cd '$r' && bash '$scripts/guard-patch.sh'"
  expect "guard: a ratchet without its baseline is rejected" 1 "needs both"
  mkdir -p "$r/.garden/ratchets/sub"
  printf 'x\n' >"$r/.garden/ratchets/sub/run.sh"
  run bash -c "cd '$r' && bash '$scripts/guard-patch.sh'"
  expect "guard: other files under .garden/ratchets/ are rejected" 1 "only .garden/ratchets/NAME.pattern and NAME.tsv"
  rm -rf "$r/.garden"
  (cd "$r" && bash "$scripts/ratchet.sh" init silent-catch 'catch \{\}' src >/dev/null)
  git -C "$r" add -A
  git -C "$r" commit -qm "add ratchet"
  printf '9\tsrc/a.ts\n' >"$r/.garden/ratchets/silent-catch.tsv"
  run bash -c "cd '$r' && bash '$scripts/guard-patch.sh'"
  expect "guard: raising an existing ratchet baseline is rejected" 1 "existing ratchet baselines"
  git -C "$r" checkout -q -- .garden
  printf 'other\n' >"$r/.garden/notes.md"
  run bash -c "cd '$r' && bash '$scripts/guard-patch.sh'"
  expect "guard: other files under .garden/ are rejected" 1 "REJECT .garden/notes.md"
  rm -f "$r/.garden/notes.md"

  # Files that change review, attributes or hooks.
  printf '*.bin diff\n' >"$r/.gitattributes"
  printf 'a\000b' >"$r/src/blob.bin"
  run bash -c "cd '$r' && bash '$scripts/guard-patch.sh'"
  expect "guard: .gitattributes is rejected, so it cannot hide a binary" 1 "REJECT .gitattributes"
  rm -f "$r/.gitattributes" "$r/src/blob.bin"
  mkdir -p "$r/docs" "$r/.husky"
  printf '* @me\n' >"$r/docs/CODEOWNERS"
  printf 'exit 0\n' >"$r/.husky/pre-commit"
  run bash -c "cd '$r' && bash '$scripts/guard-patch.sh'"
  expect "guard: CODEOWNERS and .husky/ are rejected" 1 "docs/CODEOWNERS.*off limits"
  expect "guard: .husky/ is rejected" 1 "REJECT .husky/pre-commit"
  rm -rf "$r/docs" "$r/.husky"
  printf '{"scripts":{}}\n' >"$r/package.json"
  run bash -c "cd '$r' && bash '$scripts/guard-patch.sh'"
  expect "guard: package.json passes but is listed for review" 0 "NOTE check-config package.json"
  rm -f "$r/package.json"

  # Denied names and prefixes.
  printf '{}\n' >"$r/package-lock.json"
  run bash -c "cd '$r' && bash '$scripts/guard-patch.sh'"
  expect "guard: a lockfile is rejected" 1 "never edited by hand"
  rm -f "$r/package-lock.json"
  mkdir -p "$r/.agents/skills/codebase-gardener"
  printf 'x\n' >"$r/.agents/skills/codebase-gardener/SKILL.md"
  run bash -c "cd '$r' && GARDEN_DENY_PATHS='.agents/skills/codebase-gardener/ .claude/skills/codebase-gardener' bash '$scripts/guard-patch.sh'"
  expect "guard: GARDEN_DENY_PATHS rejects the skill folder" 1 "under denied path"
  rm -rf "$r/.agents"

  # Symlinks and binaries.
  ln -s ../.github "$r/src/gh"
  run bash -c "cd '$r' && bash '$scripts/guard-patch.sh'"
  expect "guard: a symlink is rejected" 1 "symlinks are not allowed"
  rm -f "$r/src/gh"
  printf 'a\000b' >"$r/src/blob.bin"
  run bash -c "cd '$r' && bash '$scripts/guard-patch.sh'"
  expect "guard: a binary file is rejected" 1 "binary changes"
  rm -f "$r/src/blob.bin"

  # Limits.
  for i in 1 2 3; do printf 'export const x%s = %s\n' "$i" "$i" >"$r/src/n$i.ts"; done
  run bash -c "cd '$r' && GARDEN_MAX_FILES=2 bash '$scripts/guard-patch.sh'"
  expect "guard: over GARDEN_MAX_FILES is rejected" 1 "3 files changed; GARDEN_MAX_FILES is 2"
  run bash -c "cd '$r' && GARDEN_MAX_FILES=3 bash '$scripts/guard-patch.sh'"
  expect "guard: at GARDEN_MAX_FILES passes" 0 "OK \\(3 files"
  run bash -c "cd '$r' && GARDEN_MAX_CHANGED_LINES=2 bash '$scripts/guard-patch.sh'"
  expect "guard: over GARDEN_MAX_CHANGED_LINES is rejected" 1 "3 lines changed; GARDEN_MAX_CHANGED_LINES is 2"
  run bash -c "cd '$r' && GARDEN_MAX_FILES=abc bash '$scripts/guard-patch.sh'"
  expect "guard: a bad limit is a usage error" 2 "whole number"
  rm -f "$r"/src/n*.ts

  printf 'not a patch\n' >"$p"
  run bash -c "cd '$r' && bash '$scripts/guard-patch.sh' --patch '$p'"
  expect "guard: a patch that does not apply is rejected" 1 "does not apply"
  if no_leftovers "$r"; then ok "guard: worktree removed after a failed apply"; else not_ok "guard: worktree removed after a failed apply"; fi
  rm -rf "$r"
}

# A real local submodule whose commit moves from A to B. Git hides that move
# from diff when diff.ignoreSubmodules=all is configured or the base
# .gitmodules says ignore = all; guard-patch.sh must see it anyway.
submodule_tests() {
  local r s p safe
  s=$(mktemp -d "$work/sub.XXXXXX")
  git -C "$s" init -q
  printf 'a\n' >"$s/f"
  git -C "$s" add -A
  git -C "$s" commit -qm A
  printf 'b\n' >>"$s/f"
  git -C "$s" commit -qam B
  r=$(new_repo)
  git -C "$r" -c protocol.file.allow=always submodule add -q "$s" vendor/module
  git -C "$r/vendor/module" checkout -q HEAD~1
  git -C "$r" add -A
  git -C "$r" commit -qm "add vendor/module at A"
  p="$work/submodule.patch"
  safe="$work/safe.patch"
  printf 'export const b = 2\n' >"$r/src/b.ts"
  git -C "$r" add -A
  git -C "$r" diff --cached HEAD >"$safe"
  git -C "$r" reset -q HEAD -- src/b.ts
  rm -f "$r/src/b.ts"

  # submodule_case LABEL: patch mode and working-tree mode reject the move.
  submodule_case() {
    git -C "$r/vendor/module" checkout -q main
    # -f: Git 2.54 and newer skip an "ignore = all" submodule unless named
    # with --force.
    git -C "$r" add -f vendor/module
    git -C "$r" diff --cached --ignore-submodules=none HEAD >"$p"
    git -C "$r" reset -q HEAD -- vendor/module
    grep -q '^+Subproject commit' "$p" || { status=0 out="no gitlink move in the patch"; not_ok "guard: submodule fixture ($1)"; }
    run bash -c "cd '$r' && bash '$scripts/guard-patch.sh'"
    expect "guard: a submodule move in the working tree is rejected ($1)" 1 "REJECT vendor/module: submodules are not allowed"
    git -C "$r/vendor/module" checkout -q HEAD~1
    run bash -c "cd '$r' && bash '$scripts/guard-patch.sh' --patch '$p'"
    expect "guard: a patch that moves a submodule is rejected ($1)" 1 "REJECT vendor/module: submodules are not allowed"
    run bash -c "cd '$r' && bash '$scripts/guard-patch.sh' --patch '$safe'"
    expect "guard: a safe patch still passes ($1)" 0 "OK \\(1 files"
  }

  submodule_case "default config"
  git -C "$r" config diff.ignoreSubmodules all
  submodule_case "diff.ignoreSubmodules=all"
  git -C "$r" config --unset diff.ignoreSubmodules
  git -C "$r" config submodule.vendor/module.ignore all
  submodule_case "ignore=all in .git/config, overridden by --ignore-submodules=none"
  git -C "$r" config --unset submodule.vendor/module.ignore
  git -C "$r" config -f .gitmodules submodule.vendor/module.ignore all
  git -C "$r" add .gitmodules
  git -C "$r" commit -qm "ignore = all in .gitmodules"
  git -C "$r" diff HEAD~1 HEAD -- .gitmodules | grep -q '^+.*ignore = all' || { status=0 out="no ignore = all"; not_ok "guard: .gitmodules fixture"; }
  submodule_case "ignore = all in .gitmodules"
  if no_leftovers "$r"; then ok "guard: no worktree left after the submodule cases"; else not_ok "guard: no worktree left after the submodule cases"; fi

  # A sparse checkout leaves out-of-cone files missing from the working tree;
  # that is not a change.
  git -C "$r" sparse-checkout set --no-cone /src/ /app.js /vendor/
  [ ! -e "$r/.github/workflows/ci.yml" ] || { status=0 out="ci.yml still checked out"; not_ok "guard: sparse checkout fixture"; }
  run bash -c "cd '$r' && bash '$scripts/guard-patch.sh'"
  expect "guard: an unchanged sparse checkout passes" 0 "OK \\(0 files"
  printf 'export const b = 2\n' >"$r/src/b.ts"
  run bash -c "cd '$r' && bash '$scripts/guard-patch.sh'"
  expect "guard: a change in a sparse checkout is counted" 0 "OK \\(1 files"
  rm -f "$r/src/b.ts"
  git -C "$r" sparse-checkout disable

  # A sparse clone never creates the folder of a submodule outside the cone.
  local c
  c=$(mktemp -d "$work/clone.XXXXXX")
  rmdir "$c"
  git clone -q --sparse "$r" "$c"
  git -C "$c" sparse-checkout set --no-cone /src/ /app.js
  [ ! -e "$c/vendor/module" ] || { status=0 out="vendor/module exists"; not_ok "guard: sparse clone fixture"; }
  run bash -c "cd '$c' && bash '$scripts/guard-patch.sh'"
  expect "guard: a sparse clone with a submodule outside the cone passes" 0 "OK \\(0 files"
  rm -rf "$c"

  mkdir -p "$r/rt"
  run bash -c "cd '$r' && TMPDIR=rt bash '$scripts/guard-patch.sh'"
  expect "guard: a TMPDIR inside the repository is a usage error" 2 "TMPDIR must be outside the repository"
  if [ -z "$(find "$r/rt" -mindepth 1 2>/dev/null)" ]; then ok "guard: temp folder removed after the TMPDIR error"; else not_ok "guard: temp folder removed after the TMPDIR error"; fi
  run bash -c "cd '$r' && TMPDIR=rt bash '$scripts/guard-patch.sh' --patch '$safe'"
  expect "guard: patch mode accepts a TMPDIR inside the repository" 0 "OK \\(1 files"
  rmdir "$r/rt"
  rm -rf "$r" "$s"
}

# --------------------------------------------------------------- ratchet.sh
ratchet_tests() {
  local r
  r=$(new_repo)
  printf 'a TODO\nb TODO\n' >"$r/src/a.ts"
  printf 'TODO\n' >"$r/app.js"
  git -C "$r" add -A
  git -C "$r" commit -qm todos

  run bash -c "cd '$r' && bash '$scripts/ratchet.sh' init todo 'TODO' src app.js"
  expect "ratchet: init records the baseline" 0 "3 match\\(es\\) in 2 file"
  if [ "$(cat "$r/.garden/ratchets/todo.tsv")" = "$(printf '1\tapp.js\n2\tsrc/a.ts')" ]; then ok "ratchet: baseline file content"; else not_ok "ratchet: baseline file content"; fi
  run bash -c "cd '$r' && bash '$scripts/ratchet.sh' init todo 'TODO'"
  expect "ratchet: init refuses an existing ratchet" 1 "already exists"
  run bash -c "cd '$r' && bash '$scripts/ratchet.sh' check todo"
  expect "ratchet: check passes when nothing changed" 0 "todo OK"

  printf 'c TODO\n' >>"$r/src/a.ts"
  run bash -c "cd '$r' && bash '$scripts/ratchet.sh' check todo"
  expect "ratchet: check fails when a count grows" 1 "GREW src/a.ts: 2 -> 3"
  run bash -c "cd '$r' && bash '$scripts/ratchet.sh' update todo"
  expect "ratchet: update refuses to raise the baseline" 1 "never raises"
  git -C "$r" checkout -q -- src/a.ts

  printf 'TODO new\n' >"$r/src/new.ts"
  run bash -c "cd '$r' && bash '$scripts/ratchet.sh' check todo"
  expect "ratchet: check fails on a new untracked file with matches" 1 "NEW src/new.ts"
  rm -f "$r/src/new.ts"

  printf 'TODO elsewhere\n' >"$r/README.md"
  run bash -c "cd '$r' && bash '$scripts/ratchet.sh' check todo"
  expect "ratchet: files outside the pathspecs are ignored" 0 "todo OK"
  rm -f "$r/README.md"

  printf 'a fixed\nb TODO\n' >"$r/src/a.ts"
  run bash -c "cd '$r' && bash '$scripts/ratchet.sh' check todo"
  expect "ratchet: check passes and suggests update when counts drop" 0 "LOWER"
  run bash -c "cd '$r' && bash '$scripts/ratchet.sh' update todo"
  expect "ratchet: update lowers the baseline" 0 "lowered"
  if grep -q "^1	src/a.ts$" "$r/.garden/ratchets/todo.tsv"; then ok "ratchet: lowered count stored"; else not_ok "ratchet: lowered count stored"; fi
  printf 'a TODO\nb TODO\n' >"$r/src/a.ts"
  run bash -c "cd '$r' && bash '$scripts/ratchet.sh' check todo"
  expect "ratchet: after update the old count fails" 1 "GREW src/a.ts: 1 -> 2"

  run bash -c "cd '$r' && bash '$scripts/ratchet.sh' verify todo"
  expect "ratchet: verify fails when the baseline is not a fresh count" 1 "differs from a fresh count"
  run bash -c "cd '$r' && bash '$scripts/ratchet.sh' update todo"
  expect "ratchet: update refuses again after counts grow back" 1 "never raises"
  git -C "$r" checkout -q -- src/a.ts
  printf '1\tapp.js\n2\tsrc/a.ts\n' >"$r/.garden/ratchets/todo.tsv"
  run bash -c "cd '$r' && bash '$scripts/ratchet.sh' verify todo"
  expect "ratchet: verify passes on an exact baseline" 0 "matches a fresh count"
  git -C "$r" mv src/a.ts src/b.ts
  run bash -c "cd '$r' && bash '$scripts/ratchet.sh' check todo"
  expect "ratchet: a rename shows as a new file" 1 "NEW src/b.ts"
  run bash -c "cd '$r' && bash '$scripts/ratchet.sh' update todo --moved"
  expect "ratchet: update --moved accepts a rename" 0 "lowered"
  run bash -c "cd '$r' && bash '$scripts/ratchet.sh' check todo"
  expect "ratchet: check passes after update --moved" 0 "todo OK"
  printf 'TODO again\n' >>"$r/src/b.ts"
  run bash -c "cd '$r' && bash '$scripts/ratchet.sh' update todo --moved"
  expect "ratchet: update --moved refuses a larger total" 1 "total grew"

  run bash -c "cd '$r' && bash '$scripts/ratchet.sh' check 'Bad/Name'"
  expect "ratchet: invalid name is a usage error" 2 "NAME must use"
  run bash -c "cd '$r' && bash '$scripts/ratchet.sh' check missing"
  expect "ratchet: unknown ratchet is a usage error" 2 "no ratchet named missing"
  run bash -c "cd '$r' && bash '$scripts/ratchet.sh' list"
  expect "ratchet: list shows the ratchet" 0 "^todo	TODO$"
  rm -rf "$r"
}

# An empty baseline (nothing matched at init, or every match fixed) must
# still block a new match.
ratchet_empty_tests() {
  local r i
  r=$(new_repo)
  run bash -c "cd '$r' && bash '$scripts/ratchet.sh' init zero 'TODO' src"
  expect "ratchet: init from zero records an empty baseline" 0 "0 match\\(es\\) in 0 file"
  printf 'TODO new\n' >"$r/src/a.ts"
  run bash -c "cd '$r' && bash '$scripts/ratchet.sh' check zero"
  expect "ratchet: check fails on a new match over a zero baseline" 1 "NEW src/a.ts"
  run bash -c "cd '$r' && bash '$scripts/ratchet.sh' update zero"
  expect "ratchet: update refuses to raise a zero baseline" 1 "never raises"
  if [ ! -s "$r/.garden/ratchets/zero.tsv" ]; then ok "ratchet: zero baseline stays empty"; else not_ok "ratchet: zero baseline stays empty"; fi
  git -C "$r" checkout -q -- src/a.ts

  : >"$r/src/many.ts"
  for i in $(seq 16); do printf 'line %s TODO\n' "$i" >>"$r/src/many.ts"; done
  run bash -c "cd '$r' && bash '$scripts/ratchet.sh' init debt 'TODO' src"
  expect "ratchet: init records 16 matches" 0 "16 match\\(es\\) in 1 file"
  printf 'fixed\n' >"$r/src/many.ts"
  run bash -c "cd '$r' && bash '$scripts/ratchet.sh' update debt"
  expect "ratchet: update after fixing all 16 empties the baseline" 0 "lowered"
  if [ ! -s "$r/.garden/ratchets/debt.tsv" ]; then ok "ratchet: baseline is empty after the last fix"; else not_ok "ratchet: baseline is empty after the last fix"; fi
  printf 'TODO again\n' >>"$r/src/many.ts"
  run bash -c "cd '$r' && bash '$scripts/ratchet.sh' check debt"
  expect "ratchet: check fails on a new match after the baseline reached 0" 1 "NEW src/many.ts"
  run bash -c "cd '$r' && bash '$scripts/ratchet.sh' update debt"
  expect "ratchet: update refuses to raise a baseline that reached 0" 1 "never raises"
  if [ ! -s "$r/.garden/ratchets/debt.tsv" ]; then ok "ratchet: emptied baseline stays empty"; else not_ok "ratchet: emptied baseline stays empty"; fi

  # A relative TMPDIR shaped like an awk assignment must not hide the counts.
  mkdir -p "$r/x=y"
  run bash -c "cd '$r' && TMPDIR=x=y bash '$scripts/ratchet.sh' check debt"
  expect "ratchet: a relative TMPDIR like x=y still catches a new match" 1 "NEW src/many.ts"
  run bash -c "cd '$r' && CDPATH=. TMPDIR=x=y bash '$scripts/ratchet.sh' check debt"
  expect "ratchet: an exported CDPATH does not break the temp folder" 1 "NEW src/many.ts"
  if [ -z "$(find "$r/x=y" -mindepth 1 2>/dev/null)" ]; then ok "ratchet: temp folder removed with a relative TMPDIR"; else not_ok "ratchet: temp folder removed with a relative TMPDIR"; fi
  rmdir "$r/x=y"
  git -C "$r" config submodule.recurse true
  run bash -c "cd '$r' && bash '$scripts/ratchet.sh' check debt"
  expect "ratchet: submodule.recurse=true does not break counting" 1 "NEW src/many.ts"
  git -C "$r" config --unset submodule.recurse
  rm -rf "$r"
}

replay_tests
guard_tests
submodule_tests
ratchet_tests
ratchet_empty_tests

if [ "$skipped" -gt 0 ]; then
  printf '\n%d passed, %d failed, %d skipped\n' "$passed" "$failed" "$skipped"
else
  printf '\n%d passed, %d failed\n' "$passed" "$failed"
fi
[ "$failed" -eq 0 ]
