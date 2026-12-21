#!/bin/sh
# Generate from the producer's locked contract. Namespace the descriptor
# path so the Runner's own api.proto can coexist in the same process.
set -eu
proto=$(cd "${1:?path to module-lazybox}/modules/hub/services/hub/proto" && pwd)
cd "$(dirname "$0")/../services/runner/code"
out=internal/hub
mod=$(go list -m)/$out
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
(cd "$proto" && buf build --as-file-descriptor-set -o "$tmp/contract.bin")
protoc --descriptor_set_in="$tmp/contract.bin" -Ihub="$proto" \
 --go_out="$out" --go_opt="module=$mod,Mhub/api.proto=$mod/wire,Mauthority/hop/v1/policy.proto=$mod/wire/policy" \
 hub/api.proto authority/hop/v1/policy.proto
