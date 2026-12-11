#!/usr/bin/env bash
# guard-patch.sh: trusted gate for a codebase-gardener change (codebase-gardener 1.1.0).
set -euo pipefail

usage() {
  cat <<'EOF'
Usage: guard-patch.sh [--base REV] [--patch FILE]

Checks a codebase-gardener change before anyone publishes it. Run a trusted
copy of this script (one the agent could not edit, for example from a fresh
checkout of the base commit) inside the repository. ratchet.sh must sit next
to it: new ratchet baselines are re-counted with it.

  --patch FILE  check FILE, a git diff, by applying it to REV in a temporary
                git worktree; the current checkout is not touched
  (no --patch)  check the working tree against REV, staged, unstaged and
                untracked (not ignored) files included; TMPDIR must then be
                outside the repository
  --base REV    the commit the change is based on (default: HEAD)

Rejects:
  - any path under .github/ or a .git directory, and .gitmodules
  - any path under .garden/, except a new ratchet (.garden/ratchets/NAME.pattern
    plus NAME.tsv, whose counts must equal a fresh count) and, when
    GARDEN_ALLOW_WATCHLIST=1, .garden/watchlist.tsv
  - paths under .husky/, .githooks/ and the prefixes in GARDEN_DENY_PATHS
    (space separated)
  - files named .gitattributes, CODEOWNERS, .pre-commit-config.yaml,
    lefthook.yml, renovate.json and the like, and the files named in
    GARDEN_DENY_NAMES (space separated; default: common lockfiles, which are
    never edited by hand)
  - symlinks (added, changed or deleted), submodules and binary files
  - more than GARDEN_MAX_FILES files (default 25) or more than
    GARDEN_MAX_CHANGED_LINES added plus deleted lines (default 600)

Paths are compared as git reports them (normalized, renames split into a
delete and an add) and without regard to letter case. Changed files that can
change how checks run (package.json, Makefile, tool configs) are accepted
but listed as "NOTE check-config" lines for the reviewer.

Exit status: 0 accepted, 1 rejected, 2 usage or git error.
EOF
}

die() {
  printf 'guard-patch: %s\n' "$*" >&2
  exit 2
}

base=HEAD
patch=""
while [ $# -gt 0 ]; do
  case "$1" in
    --base)
      [ $# -ge 2 ] || die "--base needs a value"
      base=$2
      shift 2
      ;;
    --patch)
      [ $# -ge 2 ] || die "--patch needs a value"
      patch=$2
      shift 2
      ;;
    -h | --help)
      usage
      exit 0
      ;;
    *)
      usage >&2
      exit 2
      ;;
  esac
done

here=$(cd "$(dirname "$0")" && pwd)
max_files=${GARDEN_MAX_FILES:-25}
max_lines=${GARDEN_MAX_CHANGED_LINES:-600}
case "$max_files" in '' | *[!0-9]*) die "GARDEN_MAX_FILES must be a whole number" ;; esac
case "$max_lines" in '' | *[!0-9]*) die "GARDEN_MAX_CHANGED_LINES must be a whole number" ;; esac
deny_names=${GARDEN_DENY_NAMES-package-lock.json npm-shrinkwrap.json pnpm-lock.yaml yarn.lock bun.lock bun.lockb Cargo.lock go.sum poetry.lock uv.lock Pipfile.lock Gemfile.lock composer.lock}
# Always denied: they change who reviews, how git reads files, or which hooks run.
fixed_names=".gitattributes codeowners .pre-commit-config.yaml lefthook.yml lefthook.yaml .lefthook.yml renovate.json renovate.json5 .renovaterc .renovaterc.json"
deny_paths=".husky .githooks ${GARDEN_DENY_PATHS:-}"

repo=$(git rev-parse --show-toplevel 2>/dev/null) || die "not inside a git repository"
base_sha=$(git -C "$repo" rev-parse --verify --quiet "${base}^{commit}") || die "unknown base commit: $base"

tmp=$(mktemp -d "${TMPDIR:-/tmp}/guard-patch.XXXXXX")
cleanup() {
  if [ -d "$tmp/wt" ]; then
    git -C "$repo" worktree remove --force "$tmp/wt" >/dev/null 2>&1 || true
  fi
  rm -rf "$tmp"
  git -C "$repo" worktree prune >/dev/null 2>&1 || true
}
trap cleanup EXIT
trap 'exit 130' INT TERM HUP
# Absolute, so git -C and awk (which reads "x=y/..." as an assignment) never
# misread a relative TMPDIR.
tmp=$(CDPATH='' cd -- "$tmp" && pwd -P)

problems=0
reject() {
  printf 'guard-patch: REJECT %s\n' "$*"
  problems=$((problems + 1))
}

# gitc runs git on the tree under check. In working-tree mode it uses a
# throwaway index, so the real index is never touched.
if [ -n "$patch" ]; then
  [ -f "$patch" ] || die "patch not found: $patch"
  patch_abs=$(cd "$(dirname "$patch")" && pwd)/$(basename "$patch")
  git -C "$repo" -c core.hooksPath=/dev/null worktree add --detach --quiet "$tmp/wt" "$base_sha" ||
    die "cannot create a worktree at $base_sha"
  if ! git -C "$tmp/wt" apply --index --whitespace=nowarn "$patch_abs"; then
    reject "the patch does not apply cleanly to $base_sha (git apply refused it)"
    printf 'guard-patch: REJECTED (%d problem(s))\n' "$problems"
    exit 1
  fi
  work="$tmp/wt"
  gitc() { git -C "$tmp/wt" "$@"; }
else
  # git add -A would sweep the throwaway index into the change under check.
  case "$tmp/" in
    "$repo"/*) die "TMPDIR must be outside the repository without --patch: $tmp" ;;
  esac
  GIT_INDEX_FILE="$tmp/index" git -C "$repo" read-tree "$base_sha"
  GIT_INDEX_FILE="$tmp/index" git -C "$repo" add -A
  work=$repo
  gitc() { GIT_INDEX_FILE="$tmp/index" git -C "$repo" "$@"; }
  # Git 2.54 and newer skip a submodule marked "ignore = all" in git add -A,
  # so its new commit never reaches the throwaway index. Only submodule
  # entries count here: the throwaway index has no skip-worktree bits, so a
  # sparse checkout lists its out-of-cone files as deleted.
  gitc diff --raw -z --no-renames --no-ext-diff --ignore-submodules=dirty >"$tmp/unstaged" ||
    die "git diff (working tree) failed"
fi

# --ignore-submodules=none: diff.ignoreSubmodules or "ignore = all" in
# .gitmodules would otherwise hide a moved submodule from --raw and --numstat.
diff_opts=(diff --cached --no-renames --no-ext-diff --no-textconv --no-color --ignore-submodules=none -z "$base_sha")

lower() {
  printf '%s' "$1" | tr '[:upper:]' '[:lower:]'
}

new_ratchets=()

check_path() {
  local status=$1 path=$2 p name prefix ratchet
  p=$(lower "$path")
  name=${p##*/}
  case "/$p/" in
    */.git/*) reject "$path: .git directories are off limits" ;;
    */.github/*) reject "$path: .github/ (workflows, CODEOWNERS, CI config) is off limits" ;;
  esac
  [ "$name" = .gitmodules ] && reject "$path: .gitmodules is off limits"
  case "$p" in
    .garden/watchlist.tsv)
      [ "${GARDEN_ALLOW_WATCHLIST:-0}" = 1 ] ||
        reject "$path: the watchlist changes only when GARDEN_ALLOW_WATCHLIST=1"
      ;;
    .garden/ratchets/*)
      ratchet=${path#.garden/ratchets/}
      if [ "$status" != A ]; then
        reject "$path: existing ratchet baselines are never changed by the gardener; only new ones are added"
      elif ! printf '%s\n' "$ratchet" | grep -Eq '^[a-z0-9][a-z0-9-]*\.(pattern|tsv)$'; then
        reject "$path: only .garden/ratchets/NAME.pattern and NAME.tsv may be added"
      else
        new_ratchets+=("${ratchet%.*}")
      fi
      ;;
    .garden | .garden/*) reject "$path: .garden/ is off limits" ;;
  esac
  local IFS=' '
  set -f
  for prefix in $deny_paths; do
    prefix=$(lower "${prefix%/}")
    [ -n "$prefix" ] || continue
    case "$p" in
      "$prefix" | "$prefix"/*) reject "$path: under denied path $prefix" ;;
    esac
  done
  for prefix in $fixed_names; do
    [ "$name" = "$prefix" ] && reject "$path: $prefix is off limits"
  done
  for prefix in $deny_names; do
    [ "$name" = "$(lower "$prefix")" ] && reject "$path: $prefix is never edited by hand"
  done
  set +f
  case "$name" in
    package.json | makefile | gnumakefile | justfile | taskfile.yml | *.mk | tsconfig*.json | pyproject.toml | setup.cfg | tox.ini | noxfile.py | \
      .eslintrc* | eslint.config.* | .oxlintrc* | biome.json* | .prettierrc* | prettier.config.* | ruff.toml | .ruff.toml | mypy.ini | .flake8 | \
      .golangci.* | clippy.toml | .rubocop.yml | jest.config.* | vitest.config.* | vite.config.* | playwright.config.* | turbo.json | nx.json | \
      cargo.toml | go.mod | build.gradle* | pom.xml)
      printf 'guard-patch: NOTE check-config %s\n' "$path"
      ;;
  esac
}

# Collect first, so a failing git command stops the script instead of
# looking like an empty change.
gitc "${diff_opts[@]}" --raw >"$tmp/raw" || die "git diff --raw failed"
gitc "${diff_opts[@]}" --numstat >"$tmp/numstat" || die "git diff --numstat failed"

if [ -s "$tmp/unstaged" ]; then
  while IFS= read -r -d '' meta && IFS= read -r -d '' path; do
    # M or T only: a submodule folder a sparse clone never created shows as
    # D, and git add -A stages a real deletion anyway.
    read -r old_mode new_mode _ _ status <<<"${meta#:}"
    case "${status:0:1} $old_mode $new_mode" in
      [MT]\ *160000*) reject "$path: submodules are not allowed" ;;
    esac
  done <"$tmp/unstaged"
fi

files=0
while IFS= read -r -d '' meta && IFS= read -r -d '' path; do
  files=$((files + 1))
  read -r old_mode new_mode _ _ status <<<"${meta#:}"
  case "$old_mode $new_mode" in
    *120000*) reject "$path: symlinks are not allowed" ;;
    *160000*) reject "$path: submodules are not allowed" ;;
  esac
  check_path "${status:0:1}" "$path"
done <"$tmp/raw"

lines=0
while IFS= read -r -d '' record; do
  added=${record%%$'\t'*}
  rest=${record#*$'\t'}
  deleted=${rest%%$'\t'*}
  path=${rest#*$'\t'}
  if [ "$added" = - ] || [ "$deleted" = - ]; then
    reject "$path: binary changes are not allowed"
    continue
  fi
  lines=$((lines + added + deleted))
done <"$tmp/numstat"

[ "$files" -le "$max_files" ] || reject "$files files changed; GARDEN_MAX_FILES is $max_files"
[ "$lines" -le "$max_lines" ] || reject "$lines lines changed; GARDEN_MAX_CHANGED_LINES is $max_lines"

# A new ratchet must come as a pair, and its baseline must equal a fresh count
# of the tree under check: an inflated baseline would let new violations in.
if [ "${#new_ratchets[@]}" -gt 0 ] && [ "$problems" -eq 0 ]; then
  [ -f "$here/ratchet.sh" ] || die "ratchet.sh not found next to guard-patch.sh"
  while IFS= read -r ratchet; do
    if [ ! -f "$work/.garden/ratchets/$ratchet.pattern" ] || [ ! -f "$work/.garden/ratchets/$ratchet.tsv" ]; then
      reject ".garden/ratchets/$ratchet: a new ratchet needs both $ratchet.pattern and $ratchet.tsv"
    else
      rc=0
      (cd "$work" && bash "$here/ratchet.sh" verify "$ratchet") >"$tmp/ratchet.out" 2>&1 || rc=$?
      if [ "$rc" -ne 0 ]; then
        sed 's/^/guard-patch:   /' "$tmp/ratchet.out"
        if [ "$rc" -eq 1 ]; then
          reject ".garden/ratchets/$ratchet.tsv: the baseline does not equal a fresh count (run ratchet.sh init after the last fix)"
        else
          reject ".garden/ratchets/$ratchet: ratchet.sh verify could not count it (exit $rc); check its regex and pathspecs"
        fi
      fi
    fi
  done < <(printf '%s\n' "${new_ratchets[@]}" | LC_ALL=C sort -u)
fi

if [ "$problems" -gt 0 ]; then
  printf 'guard-patch: REJECTED (%d problem(s); %d files, %d changed lines)\n' "$problems" "$files" "$lines"
  exit 1
fi
printf 'guard-patch: OK (%d files, %d changed lines, base %s)\n' "$files" "$lines" "$base_sha"
