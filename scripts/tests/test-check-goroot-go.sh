#!/bin/sh
# Fixture test for check-goroot-go.sh: the violating fixture must fail and name its file, the
# valid one must pass.
#   sh scripts/tests/test-check-goroot-go.sh
set -eu
here=$(cd "$(dirname "$0")" && pwd)
check=$here/check-goroot-go.sh
fx=$here/fixtures/goroot-go
out=$(mktemp "${TMPDIR:-/tmp}/check-goroot-go.XXXXXX")
trap 'rm -f "$out"' EXIT

if sh "$check" "$fx/bad" 2>"$out"; then
  echo "FAIL: check-goroot-go passed on $fx/bad" >&2
  exit 1
fi
grep -q "bad/build.sh runs go without use_goroot_go" "$out" || {
  echo "FAIL: message does not name bad/build.sh:" >&2
  cat "$out" >&2
  exit 1
}
sh "$check" "$fx/good" || { echo "FAIL: check-goroot-go failed on $fx/good" >&2; exit 1; }
echo "check-goroot-go fixtures: ok"
