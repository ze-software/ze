#!/bin/sh
# Post-remove maintainer script for Ze .deb and .rpm packages (AC-16).
# Reloads systemd when running; never removes /etc/ze or the ze user/group.
set -eu

if [ -d /run/systemd/system ] && command -v systemctl >/dev/null 2>&1; then
  systemctl daemon-reload >/dev/null 2>&1 || true
fi
