#!/bin/sh
# CI only: make apt independent of the region GitHub ran this job in.
#
# The ubuntu-24.04 image resolves packages through /etc/apt/apt-mirrors.txt.
# Both EC2 and Azure regional mirrors have exhausted the browser install
# deadline. Even successful transfers can be too slow for a per-request
# timeout to help. Keep the image's main mirrors and their priorities.
set -eu
list=/etc/apt/apt-mirrors.txt
regional='(ec2|azure)\.archive\.ubuntu\.com'
if [ -f "$list" ] && grep -Eq "$regional" "$list" && grep -Ev "$regional" "$list" | grep -Eq '^https?://'; then
  sudo sed -Ei "/$regional/d" "$list"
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
