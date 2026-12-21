#!/bin/sh
# Offline regeneration uses the committed message descriptor. To refresh it,
# update contracts/hub.revision and pass a module-lazybox checkout.
set -eu
producer=${1-}
if [ -n "$producer" ]; then producer=$(cd "$producer" && pwd); fi
cd "$(dirname "$0")/.."
root=$PWD
buf=$root/node_modules/.bin/buf
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
image=$root/contracts/hub.binpb
if [ -n "$producer" ]; then
    revision=$(cat contracts/hub.revision)
    source=$revision:modules/hub/services/hub/proto
    mkdir -p "$tmp/hub" "$tmp/authority/hop/v1"
    # Namespace the input before compilation. Both services use api.proto.
    git -C "$producer" show "$source/api.proto" > "$tmp/hub/api.proto"
    for file in buf.yaml buf.lock authority/hop/v1/policy.proto; do
        git -C "$producer" show "$source/$file" > "$tmp/$file"
    done
    # Message selection excludes the service-only hop policy extensions.
    (cd "$tmp" && "$buf" build --as-file-descriptor-set --exclude-source-info \
        --type lazybox.hub.v1.CreateEnrollmentTokenRequest --type lazybox.hub.v1.CreateEnrollmentTokenResponse \
        --type lazybox.hub.v1.ListRunnersRequest --type lazybox.hub.v1.ListRunnersResponse \
        --type lazybox.hub.v1.EnrollRequest --type lazybox.hub.v1.EnrollResponse \
        --type lazybox.hub.v1.HeartbeatRequest --type lazybox.hub.v1.HeartbeatResponse \
        --type lazybox.hub.v1.RunnerStatement -o "$image")
fi
cd services/runner/code
mod=$(go list -m)/internal/hub/wire
# The Runner's go.mod pins the generator. Buf is pinned by package-lock.json.
cat > "$tmp/generate.yaml" <<YAML
version: v2
plugins:
  - local: [go, run, google.golang.org/protobuf/cmd/protoc-gen-go]
    out: internal/hub/wire
    opt: ["module=$mod", "Mhub/api.proto=$mod"]
YAML
"$buf" generate "$image" --clean --path hub/api.proto --template "$tmp/generate.yaml"
