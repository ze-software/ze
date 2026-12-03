#!/bin/sh
# Pre-remove maintainer script for Ze .deb and .rpm packages (AC-16).
# Stops and disables ze.service on package removal (deb "$1 = remove",
# rpm "$1 = 0"), leaving the service running across package upgrades so
# postinstall.sh can restart it cleanly after the new files are unpacked.
set -eu

is_remove=0
case "${1:-}" in
  remove|0)
    is_remove=1
    ;;
esac

if [ "$is_remove" -eq 1 ] && [ -d /run/systemd/system ] && command -v systemctl >/dev/null 2>&1; then
  systemctl stop ze.service >/dev/null 2>&1 || true
  systemctl disable ze.service >/dev/null 2>&1 || true
fi
