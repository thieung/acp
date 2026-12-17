#!/usr/bin/env bash
# ratchet.sh: block new violations without a mass fix (codebase-gardener 1.1.0).
set -euo pipefail

usage() {
  cat <<'EOF'
Usage:
  ratchet.sh init NAME REGEX [PATHSPEC...]  record today's counts as the baseline
  ratchet.sh check NAME                     fail when any file has more matches
                                            than its baseline
  ratchet.sh update NAME [--moved]          lower the baseline to today's counts
                                            (refuses when any count grew; with
                                            --moved, after a rename, accepts
                                            per-file moves while the total
                                            does not grow)
  ratchet.sh verify NAME                    fail unless the baseline equals
                                            today's counts exactly (for a new
                                            ratchet; guard-patch.sh uses it)
  ratchet.sh list                           list the ratchets

A ratchet counts the lines matching REGEX (extended regular expression, as
in git grep -E) in each file of the repository, tracked and untracked but not
ignored, limited to PATHSPEC (default: the whole repository; .garden/ is
always left out). Run it from inside the repository; PATHSPECs are relative
to the repository root. Keep REGEX to POSIX ERE (no \b, \s or \d): GNU and
BSD greps differ on those extensions. Untracked files count too, so keep
build output in .gitignore.

Files, committed with the change:
  .garden/ratchets/NAME.pattern  line 1: REGEX; next lines: one PATHSPEC each
  .garden/ratchets/NAME.tsv      baseline, one "COUNT<TAB>PATH" line per file

check passes while every count stays at or below its baseline, so existing
violations can be fixed over time while new ones fail. update is for humans
and agent-owned runs; a host-published run never changes an existing
baseline. NAME uses a-z, 0-9 and dashes.

Exit status: 0 ok, 1 a count grew (check, update), the baseline differs
(verify) or the ratchet exists (init), 2 usage or git error.
EOF
}

die() {
  printf 'ratchet: %s\n' "$*" >&2
  exit 2
}

[ $# -ge 1 ] || {
  usage >&2
  exit 2
}
cmd=$1
shift
case "$cmd" in
  -h | --help)
    usage
    exit 0
    ;;
esac

repo=$(git rev-parse --show-toplevel 2>/dev/null) || die "not inside a git repository"
dir="$repo/.garden/ratchets"

tmp=$(mktemp -d "${TMPDIR:-/tmp}/ratchet.XXXXXX")
trap 'rm -rf "$tmp"' EXIT
trap 'exit 130' INT TERM HUP
# Absolute, so git -C and awk (which reads "x=y/..." as an assignment) never
# misread a relative TMPDIR.
tmp=$(CDPATH='' cd -- "$tmp" && pwd)

valid_name() {
  case "$1" in
    '' | -* | *[!a-z0-9-]*) die "NAME must use a-z, 0-9 and dashes: '$1'" ;;
  esac
}

# count REGEX PATHSPEC... > "COUNT<TAB>PATH" lines sorted by path
count() {
  local regex=$1 status
  shift
  [ $# -gt 0 ] || set -- .
  # --no-recurse-submodules: submodule.recurse=true would make git grep refuse
  # --untracked.
  set +e
  git -C "$repo" grep --no-recurse-submodules --untracked -z -c -E -e "$regex" -- "$@" ':(exclude).garden' >"$tmp/grep"
  status=$?
  set -e
  [ "$status" -le 1 ] || die "git grep failed (exit $status)"
  while IFS= read -r -d '' path && IFS= read -r n; do
    case "$path" in
      *$'\t'* | *$'\n'*) die "cannot track a path with a tab or newline: $path" ;;
    esac
    printf '%s\t%s\n' "$n" "$path"
  done <"$tmp/grep" | LC_ALL=C sort -t "$(printf '\t')" -k2,2
}

load() {
  local name=$1
  valid_name "$name"
  [ -f "$dir/$name.pattern" ] && [ -f "$dir/$name.tsv" ] || die "no ratchet named $name (run init first)"
  pattern_file="$dir/$name.pattern"
  baseline="$dir/$name.tsv"
  regex=$(sed -n 1p "$pattern_file")
  pathspecs=()
  while IFS= read -r spec; do
    [ -n "$spec" ] && pathspecs+=("$spec")
  done < <(sed -n '2,$p' "$pattern_file")
}

# compare BASELINE CURRENT: prints GREW/NEW/LOWER lines; exit 1 when any grew.
# The files are told apart by name, not by NR == FNR: an empty baseline has no
# records, and NR == FNR would then read CURRENT as the baseline.
compare() {
  awk -F '\t' '
    FILENAME == ARGV[1] { base[$2] = $1; next }
    {
      old = ($2 in base) ? base[$2] : 0
      if ($1 + 0 > old + 0) {
        if ($2 in base) printf "ratchet: GREW %s: %d -> %d\n", $2, old, $1
        else printf "ratchet: NEW %s: %d match(es), baseline has none\n", $2, $1
        grew = 1
      } else if ($1 + 0 < old + 0) lower = 1
      seen[$2] = 1
    }
    END {
      for (p in base) if (!(p in seen) && base[p] > 0) lower = 1
      if (lower) print "ratchet: LOWER some counts dropped; run update to tighten the baseline"
      exit (grew ? 1 : 0)
    }
  ' "$1" "$2"
}

case "$cmd" in
  init)
    [ $# -ge 2 ] || die "usage: init NAME REGEX [PATHSPEC...]"
    name=$1
    regex=$2
    shift 2
    valid_name "$name"
    [ -n "$regex" ] || die "REGEX must not be empty"
    case "$regex" in *$'\n'*) die "REGEX must be one line" ;; esac
    if [ -e "$dir/$name.pattern" ] || [ -e "$dir/$name.tsv" ]; then
      printf 'ratchet: %s already exists; use check or update\n' "$name"
      exit 1
    fi
    mkdir -p "$dir"
    count "$regex" "$@" >"$tmp/current"
    {
      printf '%s\n' "$regex"
      [ $# -eq 0 ] || printf '%s\n' "$@"
    } >"$tmp/pattern"
    mv "$tmp/pattern" "$dir/$name.pattern"
    mv "$tmp/current" "$dir/$name.tsv"
    total=$(awk -F '\t' '{ s += $1 } END { print s + 0 }' "$dir/$name.tsv")
    files=$(wc -l <"$dir/$name.tsv" | tr -d ' ')
    printf 'ratchet: %s baseline: %d match(es) in %d file(s)\n' "$name" "$total" "$files"
    ;;
  check)
    [ $# -eq 1 ] || die "usage: check NAME"
    load "$1"
    count "$regex" ${pathspecs[@]+"${pathspecs[@]}"} >"$tmp/current"
    if compare "$baseline" "$tmp/current"; then
      printf 'ratchet: %s OK\n' "$1"
    else
      printf 'ratchet: %s FAILED: new violations; fix them (do not raise the baseline)\n' "$1"
      exit 1
    fi
    ;;
  update)
    [ $# -eq 1 ] || { [ $# -eq 2 ] && [ "$2" = --moved ]; } || die "usage: update NAME [--moved]"
    load "$1"
    count "$regex" ${pathspecs[@]+"${pathspecs[@]}"} >"$tmp/current"
    if [ "${2:-}" = --moved ]; then
      old_total=$(awk -F '\t' '{ s += $1 } END { print s + 0 }' "$baseline")
      new_total=$(awk -F '\t' '{ s += $1 } END { print s + 0 }' "$tmp/current")
      if [ "$new_total" -gt "$old_total" ]; then
        printf 'ratchet: %s not updated: the total grew from %d to %d\n' "$1" "$old_total" "$new_total"
        exit 1
      fi
    elif ! compare "$baseline" "$tmp/current"; then
      printf 'ratchet: %s not updated: a count grew, and update never raises the baseline (after a rename, use --moved)\n' "$1"
      exit 1
    fi
    mv "$tmp/current" "$baseline"
    printf 'ratchet: %s baseline lowered to today'"'"'s counts\n' "$1"
    ;;
  verify)
    [ $# -eq 1 ] || die "usage: verify NAME"
    load "$1"
    count "$regex" ${pathspecs[@]+"${pathspecs[@]}"} >"$tmp/current"
    if cmp -s "$baseline" "$tmp/current"; then
      printf 'ratchet: %s baseline matches a fresh count\n' "$1"
    else
      printf 'ratchet: %s baseline differs from a fresh count:\n' "$1"
      diff "$baseline" "$tmp/current" | sed -n '1,40p' || true
      exit 1
    fi
    ;;
  list)
    [ -d "$dir" ] || exit 0
    for f in "$dir"/*.pattern; do
      [ -e "$f" ] || continue
      n=$(basename "$f" .pattern)
      printf '%s\t%s\n' "$n" "$(sed -n 1p "$f")"
    done
    ;;
  *)
    usage >&2
    exit 2
    ;;
esac
