#!/bin/sh
# CI only: make apt independent of the region GitHub ran this job in.
#
# The ubuntu-24.04 image resolves packages through /etc/apt/apt-mirrors.txt.
# In GitHub's AWS region its first entry is a regional EC2 mirror
# (us-east-1.ec2.archive.ubuntu.com). When that mirror degrades, every
# package waits out a 30-second timeout and a job spends its whole timeout
# installing a browser (observed 2026-12-08: three attempts in a row, while
# jobs in the Azure region installed in two minutes). The main mirrors the
# image lists after it are kept, so this removes only the regional one, and
# bounds how long apt waits on any mirror.
set -eu
list=/etc/apt/apt-mirrors.txt
regional='ec2\.archive\.ubuntu\.com'
if [ -f "$list" ] && grep -q "$regional" "$list" && grep -qv "$regional" "$list"; then
  sudo sed -i "/$regional/d" "$list"
fi
# These disposable jobs install only Ubuntu packages. An unrelated feed
# returning 403 must not block isolation setup or Playwright's apt update.
# Select the image's Ubuntu source, keeping its mirrors and signing policy.
source_file=sources.list
for candidate in sources.list.d/ubuntu.sources sources.list.d/ubuntu.list; do
  if [ -s "/etc/apt/$candidate" ]; then
    source_file=$candidate
    break
  fi
done
sudo mkdir -p /etc/apt/lazybox-empty.d
{
  printf 'Dir::Etc::sourcelist "%s";\nDir::Etc::sourceparts "lazybox-empty.d";\n' "$source_file"
  printf 'Acquire::Retries "3";\nAcquire::http::Timeout "15";\nAcquire::https::Timeout "15";\n'
} |
  sudo tee /etc/apt/apt.conf.d/80-lazybox-ci >/dev/null
[ ! -f "$list" ] || cat "$list"
