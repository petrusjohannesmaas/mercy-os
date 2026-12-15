#!/bin/sh
# Prepares a Debian 13 VM for the registry. Run once, as root, from the folder that holds
# this file and mercy-registry.service. Running it again is safe. It leaves the firewall to
# you, because a wrong subnet in nftables.conf would lock you out.
set -eu

cd "$(dirname "$0")"

if ! id mercy-registry >/dev/null 2>&1; then
  useradd --system --user-group --no-create-home --shell /usr/sbin/nologin mercy-registry
fi

install -d -m 0750 -o root -g mercy-registry /etc/mercy-registry
if [ ! -e /etc/mercy-registry/credentials ]; then
  install -m 0640 -o root -g mercy-registry /dev/null /etc/mercy-registry/credentials
fi

install -m 0644 mercy-registry.service /etc/systemd/system/mercy-registry.service
systemctl daemon-reload
systemctl enable mercy-registry

echo "Ready. Next: run 'make deploy VM=root@<this machine>' on your own machine,"
echo "then add a user to /etc/mercy-registry/credentials. The README has the commands."
