#!/bin/sh
# Post-remove maintainer script for Ze .deb and .rpm packages (AC-6, AC-7).
# Always reloads systemd when running as PID 1; cleans transaction state on
# remove/erase/abort while preserving /etc/ze; removes /etc/ze and
# /var/lib/ze-package only on DEB purge while preserving the ze:ze identity.
set -eu

STATE_DIR="/var/lib/ze-package"
STATE_FILE="/var/lib/ze-package/transaction.json"
CONFIG_DIR="/etc/ze"
VPP_RUN_DIR="/run/ze-vpp"
VPP_LOG_DIR="/var/log/ze-vpp"
VPP_CARDS_DIR="/run/ze-vpp-cards"
SYSTEMD_RUN_DIR="/run/systemd/system"

is_digits() {
  case "${1:-}" in
    ""|*[!0-9]*) return 1 ;;
    *) return 0 ;;
  esac
}

cleanup_state_file() {
  if [ -L "$STATE_FILE" ]; then
    printf '%s\n' "error: refusing to unlink symlinked $STATE_FILE" >&2
    exit 1
  fi
  if [ -e "$STATE_FILE" ]; then
    rm -f "$STATE_FILE"
  fi
}

cleanup_vpp_runtime_dirs() {
  for _dir in "$VPP_RUN_DIR" "$VPP_LOG_DIR" "$VPP_CARDS_DIR"; do
    if [ -L "$_dir" ]; then
      printf '%s\n' "error: refusing to remove symlinked $_dir" >&2
      exit 1
    fi
    if [ -e "$_dir" ]; then
      rm -rf "$_dir"
    fi
  done
}

if [ -d "$SYSTEMD_RUN_DIR" ] && command -v systemctl >/dev/null 2>&1; then
  systemctl daemon-reload >/dev/null 2>&1 || true
fi

arg1="${1:-}"
case "$arg1" in
  remove|0)
    cleanup_state_file
    cleanup_vpp_runtime_dirs
    ;;
  abort-install|abort-upgrade)
    cleanup_state_file
    ;;
  purge)
    if [ -L "$CONFIG_DIR" ]; then
      printf '%s\n' "error: refusing to purge symlinked $CONFIG_DIR" >&2
      exit 1
    fi
    if [ -e "$CONFIG_DIR" ]; then
      rm -rf "$CONFIG_DIR"
    fi
    if [ -L "$STATE_DIR" ]; then
      printf '%s\n' "error: refusing to purge symlinked $STATE_DIR" >&2
      exit 1
    fi
    if [ -e "$STATE_DIR" ]; then
      rm -rf "$STATE_DIR"
    fi
    ;;
  upgrade|failed-upgrade|disappear)
    ;;
  [0-9]*)
    if ! is_digits "$arg1"; then
      printf '%s\n' "error: unsupported postremove argument: $arg1" >&2
      exit 1
    fi
    ;;
  *)
    printf '%s\n' "error: unsupported postremove argument: $arg1" >&2
    exit 1
    ;;
esac
