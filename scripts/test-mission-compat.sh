#!/bin/sh
# Exercise the startup fence with an independent, immutable old reader.
set -eu
root=$(git rev-parse --show-toplevel)
fixture=$(mktemp -d)
trap 'rm -rf "$fixture"' EXIT
if [ -z "${LAZYBOX_TEST_R0_RUNNER:-}" ]; then
  fence_revision=a002577b4d630f65e53592151d71c407af9fecfd
  if ! git -C "$root" cat-file -e "$fence_revision^{commit}"; then
    if [ "${CI:-}" != true ]; then
      echo 'The fence-release commit is missing. Supply LAZYBOX_TEST_R0_RUNNER or fetch the release history.' >&2
      exit 1
    fi
    git -C "$root" fetch --no-tags --depth=1 origin "$fence_revision"
  fi
  git -C "$root" archive -o "$fixture/reader.tar" "$fence_revision" services/runner/code
  tar -xf "$fixture/reader.tar" -C "$fixture"
  LAZYBOX_TEST_R0_RUNNER="$fixture/runner-r0"
  (cd "$fixture/services/runner/code" && go build -p "${GO_BUILD_JOBS:-1}" -o "$LAZYBOX_TEST_R0_RUNNER" .)
fi
export LAZYBOX_TEST_R0_RUNNER
test -x "$LAZYBOX_TEST_R0_RUNNER"
cd "$root/services/runner/code"
node "$root/scripts/go-test-guard.mjs" -p=1 -count=1 -run '^TestPlannedQuiesceFencesAndDrainsOnlyMissionResources$' ./internal/transport
