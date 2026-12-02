#!/usr/bin/env bash
#
# Publish the rendered Mac cask and optional Linux formula in one tap commit.
#
# The same commit removes the tap's older `lazybox` formula (the terminal app,
# whose downloads no longer exist): the cask is now `lazybox`, and a formula
# of that name beside it would leave `brew install lazybox` broken.
#
# The bug this guards: on the FIRST release the cask does not yet exist in the
# tap, so it is untracked. `git diff --quiet <path>` ignores untracked files
# and reports "no change", which would silently skip the very first publish —
# the DMG ships but `brew install --cask` finds no cask. We
# stage the file BEFORE diffing the index, so a brand-new cask is a real change.
# A push that loses a race with a concurrent release is rebased and retried
# rather than left as a failed job.
#
# Usage: publish-cask.sh TEMPLATE VERSION SHA256 TAP_URL [CASK_SUBPATH] [FORMULA_FILE]

set -euo pipefail

template="${1:?usage: $0 TEMPLATE VERSION SHA256 TAP_URL [CASK_SUBPATH] [FORMULA_FILE]}"
version="${2:?usage: $0 TEMPLATE VERSION SHA256 TAP_URL [CASK_SUBPATH] [FORMULA_FILE]}"
sha256="${3:?usage: $0 TEMPLATE VERSION SHA256 TAP_URL [CASK_SUBPATH] [FORMULA_FILE]}"
tap_url="${4:?usage: $0 TEMPLATE VERSION SHA256 TAP_URL [CASK_SUBPATH] [FORMULA_FILE]}"
cask_subpath="${5:-Casks/lazybox.rb}"

[ -f "$template" ] || { echo "::error::template not found: $template" >&2; exit 1; }

work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT

rendered="$work/cask.rb"
sed -e "s/__VERSION__/${version}/g" -e "s/__SHA256__/${sha256}/g" "$template" > "$rendered"
echo "----- rendered cask -----"
cat "$rendered"
echo "-------------------------"

tapdir="$work/tap"
git clone "$tap_url" "$tapdir"
git -C "$tapdir" config user.name "lazybox-release-bot"
git -C "$tapdir" config user.email "release-bot@lazybox.ai"

mkdir -p "$(dirname "$tapdir/$cask_subpath")"
cp "$rendered" "$tapdir/$cask_subpath"

# Stage BEFORE diffing so a brand-new (untracked) cask counts as a change.
git -C "$tapdir" add "$cask_subpath"
if [ -n "${6:-}" ]; then
	mkdir -p "$tapdir/Formula"
	cp "$6" "$tapdir/Formula/lazybox-runner.rb"
	git -C "$tapdir" add Formula/lazybox-runner.rb
fi
if [ -e "$tapdir/Formula/lazybox.rb" ]; then
	git -C "$tapdir" rm -q Formula/lazybox.rb
fi
if git -C "$tapdir" diff --cached --quiet; then
	echo "The tap already has ${version} (cask, formula, no older lazybox formula); nothing to publish."
	exit 0
fi
git -C "$tapdir" commit -m "$(basename "$cask_subpath" .rb) ${version}"

# A concurrent release may have pushed between our clone and push; rebase our
# single cask commit onto the advanced tap and retry rather than failing.
for attempt in 1 2 3; do
	if git -C "$tapdir" push; then
		echo "Published cask for ${version}."
		exit 0
	fi
	[ "$attempt" -lt 3 ] || break
	echo "push rejected (attempt ${attempt}/3); rebasing on the remote and retrying…" >&2
	git -C "$tapdir" pull --rebase --no-edit
done

echo "::error::could not push cask for ${version} after 3 attempts" >&2
exit 1
