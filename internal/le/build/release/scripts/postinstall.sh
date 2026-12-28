#!/bin/sh
# Post-install maintainer script for Ze .deb and .rpm packages (AC-6, AC-7).
# Reconciles locked ze:ze identity, restrictive /etc/ze and /var/lib/ze-package
# directories, automatic loopback bootstrap on fresh install only, and at most
# one native systemd transition respecting /dev/null masks, policy-rc.d, and
# RPM presets, driven by /var/lib/ze-package/transaction.json (schema=1).
set -eu

STATE_DIR="/var/lib/ze-package"
STATE_FILE="/var/lib/ze-package/transaction.json"
PRIOR_VPP_FILE="/var/lib/ze-package/prior-vpp-unit"
CONFIG_DIR="/etc/ze"
ZE_LIB_DIR="/usr/lib/ze"
VPP_UNIT="/usr/lib/systemd/system/ze-vpp@.service"
VPP_TMPFILES_CONF="/usr/lib/tmpfiles.d/ze-vpp.conf"
VPP_VHOST_TMPFILES="/usr/lib/ze/vpp-vhost-net.tmpfiles"
ETC_UNIT="/etc/systemd/system/ze.service"
SYSTEMD_RUN_DIR="/run/systemd/system"
POLICY_RCD="/usr/sbin/policy-rc.d"
SYSUSERS_CONF="/usr/lib/sysusers.d/ze.conf"
TMPFILES_ZE_CONF="/usr/lib/tmpfiles.d/ze.conf"
TMPFILES_PKG_CONF="/usr/lib/tmpfiles.d/ze-package.conf"
ZE_BIN="/usr/bin/ze"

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

resolve_ze_identity() {
  _pw_entry="$(getent passwd ze 2>/dev/null || true)"
  _gr_entry="$(getent group ze 2>/dev/null || true)"

  if [ -z "$_pw_entry" ] || [ -z "$_gr_entry" ]; then
    printf '%s\n' "error: system account 'ze' or group 'ze' does not exist" >&2
    exit 1
  fi

  _old_ifs="$IFS"
  set -f
  IFS=:
  set -- $_pw_entry
  set +f
  IFS="$_old_ifs"
  ze_uid="${3:-}"
  _pw_gid="${4:-}"
  _pw_shell="${7:-}"

  _old_ifs="$IFS"
  set -f
  IFS=:
  set -- $_gr_entry
  set +f
  IFS="$_old_ifs"
  ze_gid="${3:-}"

  if ! is_digits "$ze_uid" || [ "$ze_uid" -eq 0 ]; then
    printf '%s\n' "error: system user 'ze' has incompatible UID '$ze_uid'" >&2
    exit 1
  fi
  if ! is_digits "$ze_gid" || [ "$ze_gid" -eq 0 ] || ! is_digits "$_pw_gid" || [ "$_pw_gid" -ne "$ze_gid" ]; then
    printf '%s\n' "error: system user 'ze' primary GID ($_pw_gid) does not match group 'ze' GID ($ze_gid)" >&2
    exit 1
  fi
  case "$_pw_shell" in
    /usr/sbin/nologin|/sbin/nologin|/bin/false|/usr/bin/false) ;;
    *)
      printf '%s\n' "error: system user 'ze' has invalid shell '$_pw_shell'" >&2
      exit 1
      ;;
  esac
}

ensure_ze_identity_and_dirs() {
  if [ -L "$CONFIG_DIR" ]; then
    printf '%s\n' "error: $CONFIG_DIR must not be a symbolic link" >&2
    exit 1
  fi
  if [ -e "$CONFIG_DIR" ] && [ ! -d "$CONFIG_DIR" ]; then
    printf '%s\n' "error: $CONFIG_DIR exists and is not a directory" >&2
    exit 1
  fi

  _had_user=0
  if getent passwd ze >/dev/null 2>&1; then
    _had_user=1
  fi

  if command -v systemd-sysusers >/dev/null 2>&1 && [ -f "$SYSUSERS_CONF" ]; then
    systemd-sysusers "$SYSUSERS_CONF"
  fi

  if ! getent group ze >/dev/null 2>&1; then
    groupadd --system ze
  fi
  if ! getent passwd ze >/dev/null 2>&1; then
    _nologin_shell="/bin/false"
    if [ -x /usr/sbin/nologin ]; then
      _nologin_shell="/usr/sbin/nologin"
    elif [ -x /sbin/nologin ]; then
      _nologin_shell="/sbin/nologin"
    elif [ -x /usr/bin/false ]; then
      _nologin_shell="/usr/bin/false"
    fi
    useradd --system --gid ze --home-dir "$CONFIG_DIR" --no-create-home --shell "$_nologin_shell" ze
  fi

  if [ "$_had_user" -eq 0 ]; then
    if command -v passwd >/dev/null 2>&1; then
      passwd -l ze >/dev/null 2>&1 || true
    elif command -v usermod >/dev/null 2>&1; then
      usermod -L ze >/dev/null 2>&1 || true
    fi
  fi

  resolve_ze_identity

  if command -v systemd-tmpfiles >/dev/null 2>&1 && [ -f "$TMPFILES_ZE_CONF" ] && [ -f "$TMPFILES_PKG_CONF" ]; then
    systemd-tmpfiles --create "$TMPFILES_ZE_CONF" "$TMPFILES_PKG_CONF"
  fi

  ensure_vpp_runtime_dirs

  if [ -L "$CONFIG_DIR" ]; then
    printf '%s\n' "error: $CONFIG_DIR must not be a symbolic link" >&2
    exit 1
  fi
  mkdir -p "$CONFIG_DIR"
  chown ze:ze "$CONFIG_DIR"
  chmod 0700 "$CONFIG_DIR"

  if [ -L "$STATE_DIR" ]; then
    printf '%s\n' "error: $STATE_DIR must not be a symbolic link" >&2
    exit 1
  fi
  chmod 0700 "$STATE_DIR"
  chown 0:0 "$STATE_DIR"
}

release_to_int() {
  _rti_rel="$1"
  _rti_yy="${_rti_rel%%.*}"
  _rti_rest="${_rti_rel#*.}"
  _rti_ww="${_rti_rest%.*}"
  _rti_dr="${_rti_rel##*.}"
  printf '%s%s%s' "$_rti_yy" "$_rti_ww" "$_rti_dr"
}

detect_installed_release() {
  _dir_best=""
  _best_num=0
  if [ ! -d "$ZE_LIB_DIR" ] || [ -L "$ZE_LIB_DIR" ]; then
    printf '%s' ""
    return 0
  fi
  for _cand in "$ZE_LIB_DIR"/*; do
    [ -d "$_cand" ] || continue
    [ ! -L "$_cand" ] || continue
    _rel="$(basename "$_cand")"
    case "$_rel" in
      [0-9][0-9].[0-9][0-9].[0-9][0-9]) ;;
      *) continue ;;
    esac
    if [ -f "$_cand/ze" ] && [ ! -L "$_cand/ze" ] && [ -x "$_cand/ze" ]; then
      _rel_num="$(release_to_int "$_rel")"
      if [ -z "$_dir_best" ] || [ "$_rel_num" -gt "$_best_num" ]; then
        _dir_best="$_rel"
        _best_num="$_rel_num"
      fi
    fi
  done
  printf '%s' "$_dir_best"
}

ensure_vpp_runtime_dirs() {
  if [ ! -f "$VPP_UNIT" ]; then
    return 0
  fi
  if command -v systemd-tmpfiles >/dev/null 2>&1; then
    if [ -f "$VPP_TMPFILES_CONF" ]; then
      systemd-tmpfiles --create "$VPP_TMPFILES_CONF"
    fi
    if [ -f "$VPP_VHOST_TMPFILES" ] && [ -e /dev/vhost-net ]; then
      systemd-tmpfiles --create "$VPP_VHOST_TMPFILES" >/dev/null 2>&1 || true
    fi
  fi
  if command -v udevadm >/dev/null 2>&1; then
    udevadm control --reload >/dev/null 2>&1 || true
    if [ -e /dev/vhost-net ]; then
      udevadm trigger --action=change /dev/vhost-net >/dev/null 2>&1 || true
    fi
  fi
  _cur_rel="$(detect_installed_release)"
  if [ -n "$_cur_rel" ]; then
    _vpp_dir="$ZE_LIB_DIR/$_cur_rel/vpp"
    if [ -L "$_vpp_dir" ]; then
      printf '%s\n' "error: $_vpp_dir must not be a symbolic link" >&2
      exit 1
    fi
    if [ -e "$_vpp_dir" ] && [ ! -d "$_vpp_dir" ]; then
      printf '%s\n' "error: $_vpp_dir exists and is not a directory" >&2
      exit 1
    fi
    mkdir -p "$_vpp_dir"
    chown ze:ze "$_vpp_dir"
    chmod 0750 "$_vpp_dir"
  fi
}

cleanup_orphaned_vpp_dirs() {
  if [ ! -d "$ZE_LIB_DIR" ] || [ -L "$ZE_LIB_DIR" ]; then
    return 0
  fi
  for _old_dir in "$ZE_LIB_DIR"/*; do
    [ -d "$_old_dir" ] || continue
    [ ! -L "$_old_dir" ] || continue
    _old_rel="$(basename "$_old_dir")"
    case "$_old_rel" in
      [0-9][0-9].[0-9][0-9].[0-9][0-9]) ;;
      *) continue ;;
    esac
    if [ -e "$_old_dir/ze" ]; then
      continue
    fi
    if [ -L "$_old_dir/vpp" ]; then
      printf '%s\n' "error: refusing to unlink symlinked $_old_dir/vpp" >&2
      exit 1
    fi
    if [ -e "$_old_dir/vpp" ]; then
      rm -rf "$_old_dir/vpp"
    fi
    rmdir "$_old_dir" 2>/dev/null || true
  done
}

wait_for_new_vpp_active() {
  _w_rel="$1"
  if [ -z "$_w_rel" ]; then
    return 1
  fi
  _w_unit="ze-vpp@${_w_rel}.service"
  _w_tries=0
  while [ "$_w_tries" -lt 30 ]; do
    if systemctl is-active --quiet "$_w_unit"; then
      return 0
    fi
    _w_tries=$((_w_tries + 1))
    if [ "$_w_tries" -lt 30 ]; then
      sleep 1
    fi
  done
  return 1
}

run_ze_init_automatic() {
  if [ "$(id -u)" -eq 0 ]; then
    if command -v setpriv >/dev/null 2>&1; then
      setpriv --reuid="$ze_uid" --regid="$ze_gid" --clear-groups \
        env ZE_CONFIG_DIR="$CONFIG_DIR" HOME="$CONFIG_DIR" "$ZE_BIN" init --automatic
      return $?
    fi
    if command -v runuser >/dev/null 2>&1; then
      runuser -u ze -- env ZE_CONFIG_DIR="$CONFIG_DIR" HOME="$CONFIG_DIR" "$ZE_BIN" init --automatic
      return $?
    fi
    if command -v su >/dev/null 2>&1; then
      su -s /bin/sh ze -c 'env ZE_CONFIG_DIR="$1" HOME="$1" "$2" init --automatic' sh "$CONFIG_DIR" "$ZE_BIN"
      return $?
    fi
    if command -v chroot >/dev/null 2>&1; then
      chroot --userspec="$ze_uid:$ze_gid" / \
        env ZE_CONFIG_DIR="$CONFIG_DIR" HOME="$CONFIG_DIR" "$ZE_BIN" init --automatic
      return $?
    fi
  fi
  env ZE_CONFIG_DIR="$CONFIG_DIR" HOME="$CONFIG_DIR" "$ZE_BIN" init --automatic
}

enforce_safe_config_permissions() {
  if [ -L "$CONFIG_DIR" ] || [ ! -d "$CONFIG_DIR" ]; then
    printf '%s\n' "error: $CONFIG_DIR is missing or not a real directory" >&2
    exit 1
  fi
  chown ze:ze "$CONFIG_DIR"
  chmod 0700 "$CONFIG_DIR"

  _db_path="$CONFIG_DIR/database"
  if [ -L "$_db_path" ]; then
    printf '%s\n' "error: $_db_path must not be a symbolic link" >&2
    exit 1
  fi
  if [ -d "$_db_path" ]; then
    _bad_link="$(find "$_db_path" -type l 2>/dev/null | head -n 1 || true)"
    if [ -n "$_bad_link" ]; then
      printf '%s\n' "error: symbolic link not permitted under $_db_path: $_bad_link" >&2
      exit 1
    fi
    chown -R ze:ze "$_db_path"
    find "$_db_path" -type d -exec chmod 0700 {} +
    find "$_db_path" -type f -exec chmod 0600 {} +
  elif [ -f "$_db_path" ]; then
    chown ze:ze "$_db_path"
    chmod 0600 "$_db_path"
  fi

  for _sidecar in database.lock database.gr-state ssh_host_ed25519_key; do
    _sc_path="$CONFIG_DIR/$_sidecar"
    if [ -L "$_sc_path" ]; then
      printf '%s\n' "error: $_sc_path must not be a symbolic link" >&2
      exit 1
    fi
    if [ -e "$_sc_path" ]; then
      if [ ! -f "$_sc_path" ]; then
        printf '%s\n' "error: $_sc_path is not a regular file" >&2
        exit 1
      fi
      chown ze:ze "$_sc_path"
      chmod 0600 "$_sc_path"
    fi
  done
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
arg2="${2:-}"
arg_manager=""
arg_action=""
arg_old=""

case "$arg1" in
  abort-upgrade|abort-remove|abort-deconfigure)
    if [ -d "$SYSTEMD_RUN_DIR" ] && command -v systemctl >/dev/null 2>&1; then
      systemctl daemon-reload >/dev/null 2>&1 || true
    fi
    if [ -e "$STATE_FILE" ] && [ ! -L "$STATE_FILE" ] && [ -f "$STATE_FILE" ]; then
      rm -f "$STATE_FILE"
    fi
    if [ -e "$PRIOR_VPP_FILE" ] && [ ! -L "$PRIOR_VPP_FILE" ] && [ -f "$PRIOR_VPP_FILE" ]; then
      rm -f "$PRIOR_VPP_FILE"
    fi
    exit 0
    ;;
  configure)
    arg_manager="deb"
    if [ -n "$arg2" ]; then
      arg_action="upgrade"
      arg_old="$arg2"
    else
      arg_action="install"
    fi
    ;;
  [0-9]*)
    if ! is_digits "$arg1"; then
      printf '%s\n' "error: unsupported postinstall argument: $arg1" >&2
      exit 1
    fi
    arg_manager="rpm"
    if [ "$arg1" -eq 1 ]; then
      arg_action="install"
    elif [ "$arg1" -ge 2 ]; then
      arg_action="upgrade"
    else
      printf '%s\n' "error: invalid RPM %post count: $arg1" >&2
      exit 1
    fi
    ;;
  *)
    printf '%s\n' "error: unsupported postinstall argument: $arg1" >&2
    exit 1
    ;;
esac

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

manager="$arg_manager"
action="$arg_action"
old_version="$arg_old"
new_version=""
prior_active="inactive"
prior_unit_state="not-found"

if [ -f "$STATE_FILE" ]; then
  tx_schema="$(json_get_int "$STATE_FILE" "schema")"
  if [ "$tx_schema" != "1" ]; then
    printf '%s\n' "error: incompatible transaction state schema '$tx_schema' in $STATE_FILE" >&2
    exit 1
  fi
  tx_manager="$(json_get_str "$STATE_FILE" "manager")"
  if [ -n "$tx_manager" ]; then
    manager="$tx_manager"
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
  new_version="$(json_get_str "$STATE_FILE" "new-version")"
  tx_prior_active="$(json_get_str "$STATE_FILE" "prior-active")"
  if [ -n "$tx_prior_active" ]; then
    prior_active="$tx_prior_active"
  fi
  tx_prior_unit="$(json_get_str "$STATE_FILE" "prior-unit-file-state")"
  if [ -n "$tx_prior_unit" ]; then
    prior_unit_state="$tx_prior_unit"
  fi
else
  write_transaction_state "$manager" "$action" "$old_version" "$new_version" "$prior_active" "$prior_unit_state" "postinst"
fi

ze_uid=""
ze_gid=""
ensure_ze_identity_and_dirs

if [ "$action" = "install" ]; then
  write_transaction_state "$manager" "$action" "$old_version" "$new_version" "$prior_active" "$prior_unit_state" "bootstrap"
  run_ze_init_automatic
  enforce_safe_config_permissions
fi

write_transaction_state "$manager" "$action" "$old_version" "$new_version" "$prior_active" "$prior_unit_state" "service"

if [ -d "$SYSTEMD_RUN_DIR" ] && command -v systemctl >/dev/null 2>&1; then
  systemctl daemon-reload

  policy_allows_start=1
  if [ -x "$POLICY_RCD" ]; then
    _rc=0
    "$POLICY_RCD" ze start >/dev/null 2>&1 || _rc=$?
    if [ "$_rc" -eq 101 ]; then
      policy_allows_start=0
    fi
  fi

  if ! is_unit_masked; then
    if [ "$action" = "install" ]; then
      if [ "$manager" = "rpm" ]; then
        systemctl preset ze.service
        if systemctl is-enabled --quiet ze.service && [ "$policy_allows_start" -eq 1 ]; then
          systemctl start ze.service
        fi
      else
        systemctl enable ze.service
        if [ "$policy_allows_start" -eq 1 ]; then
          systemctl start ze.service
        fi
      fi
    elif [ "$action" = "upgrade" ]; then
      was_active=0
      case "$prior_active" in
        active|reloading|activating)
          was_active=1
          ;;
      esac
      if [ "$was_active" -eq 0 ] && systemctl is-active --quiet ze.service; then
        was_active=1
      fi
      if [ "$was_active" -eq 1 ] && [ "$policy_allows_start" -eq 1 ]; then
        systemctl restart ze.service
      fi
    fi
  fi
fi

if [ "$action" = "upgrade" ]; then
  if [ -L "$PRIOR_VPP_FILE" ]; then
    printf '%s\n' "error: $PRIOR_VPP_FILE must not be a symbolic link" >&2
    exit 1
  fi
  prior_vpp=""
  if [ -f "$PRIOR_VPP_FILE" ]; then
    prior_vpp="$(head -n 1 "$PRIOR_VPP_FILE" || true)"
  fi
  if [ -n "$prior_vpp" ] && [ -d "$SYSTEMD_RUN_DIR" ] && command -v systemctl >/dev/null 2>&1 && [ -f "$VPP_UNIT" ]; then
    new_vpp_rel="$(detect_installed_release)"
    if ! wait_for_new_vpp_active "$new_vpp_rel"; then
      printf '%s\n' "error: ze-vpp@${new_vpp_rel}.service did not start cleanly; keeping prior VPP runtime files intact" >&2
      exit 1
    fi
  fi
  if [ -e "$PRIOR_VPP_FILE" ] && [ ! -L "$PRIOR_VPP_FILE" ]; then
    rm -f "$PRIOR_VPP_FILE"
  fi
  cleanup_orphaned_vpp_dirs
fi

if [ -e "$STATE_FILE" ] && [ ! -L "$STATE_FILE" ]; then
  rm -f "$STATE_FILE"
fi
