#!/bin/sh
# Pre-install maintainer script for Ze .deb and .rpm packages (AC-6, AC-7).
# Validates any existing ze identity and checks for fresh-install unit conflicts
# before package unpack, then atomically snapshots prior systemd state into
# /var/lib/ze-package/transaction.json (0600 root:root, schema=1).
set -eu

STATE_DIR="/var/lib/ze-package"
STATE_FILE="/var/lib/ze-package/transaction.json"
PRIOR_VPP_FILE="/var/lib/ze-package/prior-vpp-unit"
ETC_UNIT="/etc/systemd/system/ze.service"
SYSTEMD_RUN_DIR="/run/systemd/system"

is_digits() {
  case "${1:-}" in
    ""|*[!0-9]*) return 1 ;;
    *) return 0 ;;
  esac
}

sanitize_token() {
  printf '%s' "${1:-}" | tr -cd 'A-Za-z0-9._+:~-'
}

json_get_int() {
  _jgi_file="$1"
  _jgi_key="$2"
  { tr '\n\r' '  ' < "$_jgi_file"; printf '\n'; } | \
    sed -n "s/.*\"${_jgi_key}\"[[:space:]]*:[[:space:]]*\([0-9][0-9]*\).*/\1/p" | \
    head -n 1
}

json_get_str() {
  _jgs_file="$1"
  _jgs_key="$2"
  { tr '\n\r' '  ' < "$_jgs_file"; printf '\n'; } | \
    sed -n "s/.*\"${_jgs_key}\"[[:space:]]*:[[:space:]]*\"\([^\"]*\)\".*/\1/p" | \
    head -n 1
}

validate_existing_ze_identity() {
  _pw_entry="$(getent passwd ze 2>/dev/null || true)"
  _gr_entry="$(getent group ze 2>/dev/null || true)"

  if [ -n "$_pw_entry" ]; then
    _old_ifs="$IFS"
    set -f
    IFS=:
    set -- $_pw_entry
    set +f
    IFS="$_old_ifs"
    _pw_uid="${3:-}"
    _pw_gid="${4:-}"
    _pw_shell="${7:-}"

    if ! is_digits "$_pw_uid" || [ "$_pw_uid" -eq 0 ]; then
      printf '%s\n' "error: existing system user 'ze' has incompatible UID '$_pw_uid' (must be non-zero)" >&2
      exit 1
    fi
    if [ -z "$_gr_entry" ]; then
      printf '%s\n' "error: existing system user 'ze' requires primary group 'ze'" >&2
      exit 1
    fi

    _old_ifs="$IFS"
    set -f
    IFS=:
    set -- $_gr_entry
    set +f
    IFS="$_old_ifs"
    _gr_gid="${3:-}"

    if ! is_digits "$_gr_gid" || [ "$_gr_gid" -eq 0 ]; then
      printf '%s\n' "error: existing system group 'ze' has incompatible GID '$_gr_gid' (must be non-zero)" >&2
      exit 1
    fi
    if ! is_digits "$_pw_gid" || [ "$_pw_gid" -ne "$_gr_gid" ]; then
      printf '%s\n' "error: existing system user 'ze' primary GID ($_pw_gid) does not match group 'ze' GID ($_gr_gid)" >&2
      exit 1
    fi
    case "$_pw_shell" in
      /usr/sbin/nologin|/sbin/nologin|/bin/false|/usr/bin/false) ;;
      *)
        printf '%s\n' "error: existing system user 'ze' has invalid shell '$_pw_shell' (expected /usr/sbin/nologin, /sbin/nologin, /bin/false, or /usr/bin/false)" >&2
        exit 1
        ;;
    esac
  elif [ -n "$_gr_entry" ]; then
    _old_ifs="$IFS"
    set -f
    IFS=:
    set -- $_gr_entry
    set +f
    IFS="$_old_ifs"
    _gr_gid="${3:-}"
    if ! is_digits "$_gr_gid" || [ "$_gr_gid" -eq 0 ]; then
      printf '%s\n' "error: existing system group 'ze' has incompatible GID '$_gr_gid' (must be non-zero)" >&2
      exit 1
    fi
  fi
}

check_fresh_unit_conflict() {
  if [ -L "$ETC_UNIT" ]; then
    _unit_target="$(readlink "$ETC_UNIT" 2>/dev/null || true)"
    if [ "$_unit_target" != "/dev/null" ]; then
      printf '%s\n' "error: unmanaged symlink $ETC_UNIT -> $_unit_target blocks fresh package install (remove it or mask with /dev/null)" >&2
      exit 1
    fi
  elif [ -e "$ETC_UNIT" ]; then
    printf '%s\n' "error: unmanaged unit $ETC_UNIT blocks fresh package install (remove it before installing package)" >&2
    exit 1
  fi
}

write_transaction_state() {
  _w_mgr="$(sanitize_token "$1")"
  _w_act="$(sanitize_token "$2")"
  _w_old="$(sanitize_token "$3")"
  _w_new="$(sanitize_token "$4")"
  _w_pact="$(sanitize_token "$5")"
  _w_punit="$(sanitize_token "$6")"
  _w_stage="$(sanitize_token "$7")"

  _tmp_file="${STATE_DIR}/.transaction.json.tmp.$$"
  if [ -L "$_tmp_file" ]; then
    printf '%s\n' "error: staging file $_tmp_file must not be a symbolic link" >&2
    exit 1
  fi
  rm -f "$_tmp_file"
  (
    umask 077
    printf '{"schema":1,"manager":"%s","action":"%s","old-version":"%s","new-version":"%s","prior-active":"%s","prior-unit-file-state":"%s","stage":"%s"}\n' \
      "$_w_mgr" "$_w_act" "$_w_old" "$_w_new" "$_w_pact" "$_w_punit" "$_w_stage" > "$_tmp_file"
  )
  chmod 0600 "$_tmp_file"
  chown 0:0 "$_tmp_file"
  mv -f "$_tmp_file" "$STATE_FILE"
}

arg1="${1:-}"
arg2="${2:-}"
arg3="${3:-}"
manager=""
action=""
old_version=""
new_version=""

case "$arg1" in
  abort-upgrade)
    exit 0
    ;;
  install)
    manager="deb"
    action="install"
    old_version="$arg2"
    new_version="$arg3"
    ;;
  upgrade)
    manager="deb"
    action="upgrade"
    old_version="$arg2"
    new_version="$arg3"
    ;;
  [0-9]*)
    if ! is_digits "$arg1"; then
      printf '%s\n' "error: unsupported preinstall argument: $arg1" >&2
      exit 1
    fi
    manager="rpm"
    if [ "$arg1" -eq 1 ]; then
      action="install"
    elif [ "$arg1" -ge 2 ]; then
      action="upgrade"
      if command -v rpm >/dev/null 2>&1; then
        if _rpm_ver="$(rpm -q --qf '%{VERSION}\n' ze 2>/dev/null)"; then
          old_version="$(printf '%s\n' "$_rpm_ver" | head -n 1)"
        fi
      fi
    else
      printf '%s\n' "error: invalid RPM %pre count: $arg1" >&2
      exit 1
    fi
    ;;
  *)
    printf '%s\n' "error: unsupported preinstall argument: $arg1" >&2
    exit 1
    ;;
esac

validate_existing_ze_identity

if [ "$action" = "install" ]; then
  check_fresh_unit_conflict
fi

if [ -L "$STATE_DIR" ]; then
  printf '%s\n' "error: $STATE_DIR must not be a symbolic link" >&2
  exit 1
fi
if [ -e "$STATE_DIR" ] && [ ! -d "$STATE_DIR" ]; then
  printf '%s\n' "error: $STATE_DIR exists and is not a directory" >&2
  exit 1
fi
(umask 077 && mkdir -p "$STATE_DIR")
chmod 0700 "$STATE_DIR"
chown 0:0 "$STATE_DIR"

if [ -L "$STATE_FILE" ]; then
  printf '%s\n' "error: $STATE_FILE must not be a symbolic link" >&2
  exit 1
fi
if [ -e "$STATE_FILE" ] && [ ! -f "$STATE_FILE" ]; then
  printf '%s\n' "error: $STATE_FILE exists and is not a regular file" >&2
  exit 1
fi

prior_active="inactive"
prior_unit_state="not-found"

if [ -f "$STATE_FILE" ]; then
  tx_schema="$(json_get_int "$STATE_FILE" "schema")"
  if [ "$tx_schema" != "1" ]; then
    printf '%s\n' "error: incompatible transaction state schema '$tx_schema' in $STATE_FILE" >&2
    exit 1
  fi
  tx_action="$(json_get_str "$STATE_FILE" "action")"
  case "$tx_action" in
    install|upgrade) action="$tx_action" ;;
    *)
      printf '%s\n' "error: invalid transaction action '$tx_action' in $STATE_FILE" >&2
      exit 1
      ;;
  esac
  old_version="$(json_get_str "$STATE_FILE" "old-version")"
  tx_new="$(json_get_str "$STATE_FILE" "new-version")"
  if [ -n "$tx_new" ]; then
    new_version="$tx_new"
  fi
  tx_prior_active="$(json_get_str "$STATE_FILE" "prior-active")"
  if [ -n "$tx_prior_active" ]; then
    prior_active="$tx_prior_active"
  fi
  tx_prior_unit="$(json_get_str "$STATE_FILE" "prior-unit-file-state")"
  if [ -n "$tx_prior_unit" ]; then
    prior_unit_state="$tx_prior_unit"
  fi
else
  if [ -d "$SYSTEMD_RUN_DIR" ] && command -v systemctl >/dev/null 2>&1; then
    val_active="$(systemctl show --property=ActiveState --value ze.service 2>/dev/null || true)"
    val_active="${val_active#ActiveState=}"
    if [ -n "$val_active" ]; then
      prior_active="$val_active"
    fi
    val_unit="$(systemctl show --property=UnitFileState --value ze.service 2>/dev/null || true)"
    val_unit="${val_unit#UnitFileState=}"
    if [ -n "$val_unit" ]; then
      prior_unit_state="$val_unit"
    fi
    if [ "$action" = "upgrade" ]; then
      if [ -L "$PRIOR_VPP_FILE" ]; then
        printf '%s\n' "error: $PRIOR_VPP_FILE must not be a symbolic link" >&2
        exit 1
      fi
      val_vpp="$(systemctl list-units --plain --no-legend --state=active,activating 'ze-vpp@*.service' 2>/dev/null | awk '{print $1}' | head -n 1 || true)"
      if [ -n "$val_vpp" ]; then
        _vpp_tmp="${STATE_DIR}/.prior-vpp-unit.tmp.$$"
        rm -f "$_vpp_tmp"
        (
          umask 077
          printf '%s\n' "$val_vpp" > "$_vpp_tmp"
        )
        chmod 0600 "$_vpp_tmp"
        chown 0:0 "$_vpp_tmp"
        mv -f "$_vpp_tmp" "$PRIOR_VPP_FILE"
      elif [ -e "$PRIOR_VPP_FILE" ]; then
        rm -f "$PRIOR_VPP_FILE"
      fi
    fi
  fi
fi

write_transaction_state "$manager" "$action" "$old_version" "$new_version" "$prior_active" "$prior_unit_state" "preinst"
