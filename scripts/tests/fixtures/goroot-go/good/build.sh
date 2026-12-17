#!/bin/sh
# Valid fixture: sources the helper before running go build. A comment that says go build is fine.
set -eu
root=$(cd "$(dirname "$0")/.." && pwd)
. "$root/scripts/lib/use-goroot-go.sh"
use_goroot_go build
(cd "$root" && CGO_ENABLED=0 go build -trimpath -o dist/acp ./cmd/acp)
