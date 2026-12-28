#!/bin/sh
# Run only in a disposable Ubuntu 24.04 container (see RELEASE_GATES.md).
set -eu
[ -f /.dockerenv ] && [ "$(id -u)" = 0 ] || exit 2
# The minimal image runs as root without sudo.
sudo() { "$@"; }
printf '%s\n' 'deb https://packages.microsoft.com/ubuntu/24.04/prod noble main' > /etc/apt/sources.list.d/microsoft-prod.list
check_sources() {
  . /scripts/ci-apt-mirrors.sh
  urls=$(apt-get --print-uris update)
  if printf '%s\n' "$urls" | grep -q 'packages.microsoft.com'; then
    echo 'Unrelated feed still participates in CI package installation' >&2
    exit 1
  fi
  for suite in noble noble-updates noble-security; do
    printf '%s\n' "$urls" | grep -q "/dists/$suite/InRelease" || exit 1
  done
}
# Jobs in Azure and AWS each put a regional mirror first. Preserve the
# image's official alternatives and never empty a regional-only list.
mirrors=/etc/apt/apt-mirrors.txt
official='https://archive.ubuntu.com/ubuntu/ priority:2
https://security.ubuntu.com/ubuntu/ priority:3'
for host in us-east-1.ec2.archive.ubuntu.com azure.archive.ubuntu.com; do
  regional_url="http://$host/ubuntu/ priority:1"
  printf '%s\n' "$regional_url" "$official" > "$mirrors"
  check_sources
  [ "$(cat "$mirrors")" = "$official" ] || exit 1
  printf '%s\n' "$regional_url" > "$mirrors"
  check_sources
  [ "$(cat "$mirrors")" = "$regional_url" ] || exit 1
done
rm "$mirrors"
# Some images keep their Ubuntu sources in a separate one-line format file.
mv /etc/apt/sources.list.d/ubuntu.sources /tmp/ubuntu.sources
printf '%s\n' 'deb http://archive.ubuntu.com/ubuntu noble main' \
  'deb http://archive.ubuntu.com/ubuntu noble-updates main' \
  'deb http://archive.ubuntu.com/ubuntu noble-security main' > /etc/apt/sources.list.d/ubuntu.list
check_sources
# Hosts using the older single-file Ubuntu source layout.
mv /etc/apt/sources.list.d/ubuntu.list /etc/apt/sources.list
check_sources
