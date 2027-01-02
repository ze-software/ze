#!/bin/sh
# Pre-remove maintainer script for Ze .deb and .rpm packages (AC-6, AC-7).
# Stops and disables ze.service on package removal (deb "$1 = remove",
# rpm "$1 = 0"), respecting admin /dev/null masks and leaving the service
# running across package upgrades so postinstall can restart it cleanly once.
set -eu

ETC_UNIT="/etc/systemd/system/ze.service"
SYSTEMD_RUN_DIR="/run/systemd/system"
VPP_CARD_HELPER="/usr/lib/ze/vpp-cards"
ZE_BIN="/usr/bin/ze"

is_digits() {
  case "${1:-}" in
    ""|*[!0-9]*) return 1 ;;
    *) return 0 ;;
  esac
}

is_unit_masked() {
  if [ -L "$ETC_UNIT" ]; then
    _unit_target="$(readlink "$ETC_UNIT" 2>/dev/null || true)"
    if [ "$_unit_target" = "/dev/null" ]; then
      return 0
    fi
  fi
  _load_state="$(systemctl show --property=LoadState --value ze.service 2>/dev/null || true)"
  _load_state="${_load_state#LoadState=}"
  if [ "$_load_state" = "masked" ]; then
    return 0
  fi
  return 1
}

arg1="${1:-}"
is_remove=0

case "$arg1" in
  remove)
    is_remove=1
    ;;
  upgrade|failed-upgrade|deconfigure)
    is_remove=0
    ;;
  [0-9]*)
    if ! is_digits "$arg1"; then
      printf '%s\n' "error: unsupported preremove argument: $arg1" >&2
      exit 1
    fi
    if [ "$arg1" -eq 0 ]; then
      is_remove=1
    fi
    ;;
  *)
    printf '%s\n' "error: unsupported preremove argument: $arg1" >&2
    exit 1
    ;;
esac

if [ "$is_remove" -eq 1 ] && [ -d "$SYSTEMD_RUN_DIR" ] && command -v systemctl >/dev/null 2>&1; then
  for _vpp_unit in $(systemctl list-units --plain --no-legend --state=active,activating 'ze-vpp@*.service' 2>/dev/null | awk '{print $1}'); do
    if [ -n "$_vpp_unit" ]; then
      systemctl stop "$_vpp_unit" >/dev/null 2>&1 || true
    fi
  done
  if [ ! -L "$VPP_CARD_HELPER" ] && [ -x "$VPP_CARD_HELPER" ]; then
    "$VPP_CARD_HELPER" stop >/dev/null 2>&1 || true
  fi
  systemctl stop ze.service >/dev/null 2>&1 || true
  # A ze that was killed leaves its IPsec rules in the kernel, where they drop traffic.
  # It lists what went. It refuses while another ze uses them, and watches for 5 seconds first
  # whether one does. The removal goes on either way.
  "$ZE_BIN" ipsec hold remove || true
  if ! is_unit_masked; then
    systemctl disable ze.service >/dev/null 2>&1 || true
  fi
fi
