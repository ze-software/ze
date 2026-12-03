#!/bin/sh
# Post-install maintainer script for Ze .deb and .rpm packages (AC-15, A-8).
# Creates the locked system user/group ze and /etc/ze (0700 ze:ze), reloads
# systemd when running, restarts ze.service only on upgrade if already active,
# and prints next steps without starting or enabling the service on fresh install.
set -eu

if ! getent group ze >/dev/null 2>&1; then
  groupadd --system ze
fi

if ! getent passwd ze >/dev/null 2>&1; then
  useradd --system --gid ze --home-dir /etc/ze --no-create-home --shell /usr/sbin/nologin ze
fi

mkdir -p /etc/ze
chown ze:ze /etc/ze
chmod 0700 /etc/ze

is_upgrade=0
case "${1:-}" in
  configure)
    if [ -n "${2:-}" ]; then
      is_upgrade=1
    fi
    ;;
  [0-9]*)
    if [ "$1" -gt 1 ]; then
      is_upgrade=1
    fi
    ;;
esac

if [ -d /run/systemd/system ] && command -v systemctl >/dev/null 2>&1; then
  systemctl daemon-reload
  if [ "$is_upgrade" -eq 1 ] && systemctl is-active --quiet ze.service; then
    systemctl restart ze.service
  fi
fi

printf '%s\n' \
  "Ze is installed. Next steps:" \
  "  1. Initialize configuration: sudo ze init" \
  "  2. Enable and start the service: sudo systemctl enable --now ze.service"
