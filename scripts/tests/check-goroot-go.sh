#!/bin/sh
# Fail when a shell script under scripts/ runs go (build, test, vet, run, install, generate)
# without first sourcing scripts/lib/use-goroot-go.sh and calling use_goroot_go.
#   sh scripts/tests/check-goroot-go.sh          # scans scripts/
#   sh scripts/tests/check-goroot-go.sh <dir>    # scans <dir> (the fixture test uses this)
# Without it, a GOROOT exported by a version manager while another go is first on PATH breaks the
# build with "compile: version X does not match go tool version Y" (fixed in #13 for the build
# scripts after #8 handled it only in verify.sh). <dir>/tests/fixtures and the helper are skipped.
set -eu

dir=${1:-scripts}
[ -d "$dir" ] || { echo "check-goroot-go: $dir is not a folder" >&2; exit 2; }

bad=0
for f in $(find "$dir" -path "$dir/tests/fixtures" -prune -o -path "$dir/lib/use-goroot-go.sh" -prune \
  -o -type f -name '*.sh' -print | sort); do
  # Comment lines do not run go.
  if ! grep -v '^[[:space:]]*#' "$f" |
    grep -Eq '(^|[^A-Za-z0-9_./$-])go[[:space:]]+(build|test|vet|run|install|generate)([[:space:]]|$)'; then
    continue
  fi
  if grep -Eq '^[[:space:]]*\.[[:space:]]+.*scripts/lib/use-goroot-go\.sh' "$f" &&
    grep -Eq '^[[:space:]]*use_goroot_go([[:space:]]|$)' "$f"; then
    continue
  fi
  echo "check-goroot-go: $f runs go without use_goroot_go; add near the top:" >&2
  echo "  . \"\$root/scripts/lib/use-goroot-go.sh\"" >&2
  echo "  use_goroot_go $(basename "$f" .sh)" >&2
  bad=$((bad + 1))
done
[ "$bad" -eq 0 ] || exit 1
