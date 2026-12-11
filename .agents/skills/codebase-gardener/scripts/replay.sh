#!/usr/bin/env bash
# replay.sh: prove a new check fails on real history (codebase-gardener 1.1.0).
set -euo pipefail

usage() {
  cat <<'EOF'
Usage: replay.sh --at REV [--with PATH]... [--link PATH]... [--grep REGEX]
                 [--check-current] -- CHECK_CMD [ARG...]

Proves that a new check catches the weed: runs CHECK_CMD in a temporary git
worktree checked out at REV and expects it to FAIL there. Use the commit
before a real historical fix (FIX_SHA~1), or HEAD before your own fix.

  --at REV         commit to replay (required)
  --with PATH      copy PATH (file or folder, relative to the repository
                   root) from the current working tree into the replay
                   worktree before running, for example the new check
                   script, its config and its fixtures; repeatable
  --link PATH      symlink PATH from the current checkout instead of copying
                   it, for large dependency folders such as node_modules;
                   repeatable
  --grep REGEX     require the failing output to match REGEX (extended
                   regular expression), so it fails for the right reason
  --check-current  also run CHECK_CMD on the current working tree and
                   require it to PASS there (the fix or ratchet is in place)

CHECK_CMD runs from the root of the replay worktree with REPLAY_SOURCE (the
current checkout) and REPLAY_REV (the replayed commit) in its environment.
The worktree is removed on exit, also after an error or a signal; a check
still running is stopped.

Exit status: 0 PROVEN (the check fails at REV with exit 1-125, and passes on
the current tree with --check-current), 1 UNPROVEN (it passes at REV, fails
without matching --grep, or fails on the current tree), 2 usage or internal
error, or the check could not run or was killed (exit 126 or higher).
Set REPLAY_REQUIRE_GREP=1 to make --grep mandatory.
EOF
}

die() {
  printf 'replay: %s\n' "$*" >&2
  exit 2
}

at=""
grep_re=""
check_current=0
withs=()
links=()
while [ $# -gt 0 ]; do
  case "$1" in
    --at)
      [ $# -ge 2 ] || die "--at needs a value"
      at=$2
      shift 2
      ;;
    --with)
      [ $# -ge 2 ] || die "--with needs a value"
      withs+=("$2")
      shift 2
      ;;
    --link)
      [ $# -ge 2 ] || die "--link needs a value"
      links+=("$2")
      shift 2
      ;;
    --grep)
      [ $# -ge 2 ] || die "--grep needs a value"
      grep_re=$2
      shift 2
      ;;
    --check-current)
      check_current=1
      shift
      ;;
    -h | --help)
      usage
      exit 0
      ;;
    --)
      shift
      break
      ;;
    *)
      usage >&2
      exit 2
      ;;
  esac
done
[ -n "$at" ] || {
  usage >&2
  exit 2
}
[ $# -gt 0 ] || die "missing CHECK_CMD after --"
[ "${REPLAY_REQUIRE_GREP:-0}" != 1 ] || [ -n "$grep_re" ] || die "--grep is required (REPLAY_REQUIRE_GREP=1)"

repo=$(git rev-parse --show-toplevel 2>/dev/null) || die "not inside a git repository"
rev=$(git -C "$repo" rev-parse --verify --quiet "${at}^{commit}") || die "unknown commit: $at"

# A PATH must stay inside the repository: relative, no "..", not .git.
check_rel() {
  local p=$1 lp
  case "$p" in
    '' | /* | . | ./) die "PATH must be a file or folder relative to the repository root: '$p'" ;;
  esac
  lp=$(printf '%s' "$p" | tr '[:upper:]' '[:lower:]')
  case "/$lp/" in
    */../* | */.git/*) die "PATH must not contain '..' or .git: '$p'" ;;
  esac
  [ -e "$repo/$p" ] || die "not found in the working tree: $p"
}

# Refuse to write through a symlinked parent folder of the replayed commit.
check_parents() {
  local p=$1 dir
  dir=$(dirname "$p")
  while [ "$dir" != . ] && [ "$dir" != / ]; do
    [ ! -L "$wt/$dir" ] || die "parent folder is a symlink at $rev: $dir"
    [ ! -e "$wt/$dir" ] || [ -d "$wt/$dir" ] || die "parent is not a folder at $rev: $dir"
    dir=$(dirname "$dir")
  done
}

for p in ${withs[@]+"${withs[@]}"} ${links[@]+"${links[@]}"}; do
  check_rel "$p"
done

tmp=$(mktemp -d "${TMPDIR:-/tmp}/replay.XXXXXX")
wt="$tmp/wt"
pg=""
# stop_group PGID: TERM the process group, give it a moment, then KILL what
# is left, so nothing keeps writing into the worktree being removed.
stop_group() {
  local _
  kill -TERM -- "-$1" >/dev/null 2>&1 || return 0
  for _ in 1 2 3 4 5 6 7 8 9 10; do
    kill -0 -- "-$1" >/dev/null 2>&1 || return 0
    sleep 0.1
  done
  kill -KILL -- "-$1" >/dev/null 2>&1 || true
}
cleanup() {
  if [ -n "$pg" ]; then
    stop_group "$pg"
    wait "$pg" >/dev/null 2>&1 || true
  fi
  if [ -d "$wt" ]; then
    git -C "$repo" worktree remove --force "$wt" >/dev/null 2>&1 || true
  fi
  rm -rf "$tmp"
  git -C "$repo" worktree prune >/dev/null 2>&1 || true
}
trap cleanup EXIT
trap 'exit 130' INT TERM HUP
# Any unexpected failure is an internal error, never UNPROVEN.
set -E
trap 'printf "replay: internal error (line %s)\n" "$LINENO" >&2; exit 2' ERR
# Absolute, so git -C and awk (which reads "x=y/..." as an assignment) never
# misread a relative TMPDIR.
tmp=$(CDPATH='' cd -- "$tmp" && pwd)
wt="$tmp/wt"

git -C "$repo" -c core.hooksPath=/dev/null worktree add --detach --quiet "$wt" "$rev" ||
  die "cannot create a worktree at $rev"
printf 'replay: worktree %s at %s\n' "$wt" "$rev"

for p in ${withs[@]+"${withs[@]}"}; do
  p=${p#./}
  p=${p%/}
  check_parents "$p"
  mkdir -p "$wt/$(dirname "$p")"
  rm -rf "${wt:?}/$p"
  cp -R "$repo/$p" "$wt/$p"
done
for p in ${links[@]+"${links[@]}"}; do
  p=${p#./}
  p=${p%/}
  check_parents "$p"
  mkdir -p "$wt/$(dirname "$p")"
  rm -rf "${wt:?}/$p"
  ln -s "$repo/$p" "$wt/$p"
done

# run_check DIR OUT: runs CHECK_CMD in DIR in its own process group in the
# background, so a signal stops it with everything it started, and sets
# $status. Processes the check leaves behind are stopped too. stdin is
# /dev/null: a background job that read the terminal would stop forever.
run_check() {
  set -m
  (cd "$1" && export REPLAY_SOURCE="$repo" REPLAY_REV="$rev" && exec "${cmd[@]}") </dev/null >"$2" 2>&1 &
  pg=$!
  set +m
  status=0
  wait "$pg" || status=$?
  stop_group "$pg"
  pg=""
}

cmd=("$@")
status=0
run_check "$wt" "$tmp/out"
cat "$tmp/out"

if [ "$status" -ge 126 ]; then
  printf 'replay: ERROR the check could not run or was killed at %s (exit %d)\n' "$rev" "$status"
  exit 2
fi
if [ "$status" -eq 0 ]; then
  printf 'replay: UNPROVEN the check passes at %s\n' "$rev"
  exit 1
fi
if [ -n "$grep_re" ] && ! grep -Eq -- "$grep_re" "$tmp/out"; then
  printf 'replay: UNPROVEN the check fails at %s (exit %d) but its output does not match --grep\n' "$rev" "$status"
  exit 1
fi
printf 'replay: the check fails at %s (exit %d)\n' "$rev" "$status"

if [ "$check_current" = 1 ]; then
  run_check "$repo" "$tmp/current"
  sed 's/^/replay: current | /' "$tmp/current"
  if [ "$status" -ge 126 ]; then
    printf 'replay: ERROR the check could not run or was killed on the current tree (exit %d)\n' "$status"
    exit 2
  fi
  if [ "$status" -ne 0 ]; then
    printf 'replay: UNPROVEN the check does not pass on the current tree (exit %d)\n' "$status"
    exit 1
  fi
  printf 'replay: the check passes on the current tree\n'
fi
printf 'replay: PROVEN\n'
