#!/bin/sh
# Violating fixture: runs go build without use_goroot_go.
set -eu
root=$(cd "$(dirname "$0")/.." && pwd)
(cd "$root" && CGO_ENABLED=0 go build -trimpath -o dist/acp ./cmd/acp)
