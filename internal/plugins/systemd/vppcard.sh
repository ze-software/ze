#!/bin/sh
# Root-owned PCI/VFIO card helper executed by ze-vpp@.service (N-10 (a), AC-37, AC-38).
# Never reads ZE_VERSION, never sources user files, and never echoes cards-file content.
set -eu

CARDS_FILE="/run/ze-vpp/cards"
STATE_DIR="/run/ze-vpp-cards"
SYSFS_DIR="/sys"
DEV_DIR="/dev"
VPP_USER="ze"
UNBIND_TIMEOUT=10
MAX_CARDS_BYTES=16384
MAX_CARDS_LINES=256

err_msg() {
  printf '%s\n' "vppcard: $*" >&2
}

is_digits() {
  case "${1:-}" in
    ""|*[!0-9]*) return 1 ;;
    *) return 0 ;;
  esac
}

is_valid_pci() {
  _pci_cand="${1:-}"
  [ "${#_pci_cand}" -eq 12 ] || return 1
  case "$_pci_cand" in
    [0-9a-fA-F][0-9a-fA-F][0-9a-fA-F][0-9a-fA-F]:[0-9a-fA-F][0-9a-fA-F]:[0-9a-fA-F][0-9a-fA-F].[0-7])
      return 0
      ;;
    *)
      return 1
      ;;
  esac
}

current_pci_driver() {
  _drv_link="$SYSFS_DIR/bus/pci/devices/$1/driver"
  if [ -L "$_drv_link" ]; then
    basename "$(readlink "$_drv_link")"
    return 0
  fi
  if [ -d "$_drv_link" ]; then
    basename "$_drv_link"
    return 0
  fi
  printf '%s' ""
}

read_pci_override() {
  _dev_dir="$SYSFS_DIR/bus/pci/devices/$1"
  if [ -e "$_dev_dir/driver_override_raw" ]; then
    _raw="$(tr -d '\r\n' < "$_dev_dir/driver_override_raw" 2>/dev/null || true)"
    printf '%s' "$_raw"
    return 0
  fi
  if [ ! -e "$_dev_dir/driver_override" ]; then
    printf '%s' ""
    return 0
  fi
  _val="$(tr -d '\r\n' < "$_dev_dir/driver_override" 2>/dev/null || true)"
  if [ "$_val" = "(null)" ]; then
    err_msg "device $1 lacks driver_override_raw and legacy driver_override reported (null)"
    return 1
  fi
  printf '%s' "$_val"
}

resolve_iommu_group() {
  _grp_link="$SYSFS_DIR/bus/pci/devices/$1/iommu_group"
  if [ ! -L "$_grp_link" ] && [ ! -d "$_grp_link" ]; then
    err_msg "device $1 has no IOMMU group"
    return 1
  fi
  if [ -L "$_grp_link" ]; then
    _grp_name="$(basename "$(readlink "$_grp_link")")"
  else
    _grp_name="$(basename "$_grp_link")"
  fi
  if ! is_digits "$_grp_name"; then
    err_msg "device $1 resolved invalid IOMMU group"
    return 1
  fi
  printf '%s' "$_grp_name"
}

ensure_state_dir() {
  if [ -L "$STATE_DIR" ]; then
    err_msg "state directory $STATE_DIR must not be a symbolic link"
    return 1
  fi
  if [ -e "$STATE_DIR" ] && [ ! -d "$STATE_DIR" ]; then
    err_msg "state path $STATE_DIR exists and is not a directory"
    return 1
  fi
  (umask 077 && mkdir -p "$STATE_DIR")
  chmod 0700 "$STATE_DIR"
  if [ "$(id -u)" -eq 0 ]; then
    chown 0:0 "$STATE_DIR"
  fi
}

load_vfio_modules() {
  if command -v modprobe >/dev/null 2>&1; then
    for _mod in vfio vfio_pci vfio_iommu_type1; do
      modprobe "$_mod" >/dev/null 2>&1 || true
    done
  fi
}

grant_vfio_group_acl() {
  _grp="$1"
  _node="$DEV_DIR/vfio/$_grp"
  if [ -e "$_node" ]; then
    if [ -L "$_node" ]; then
      err_msg "VFIO group node $_node must not be a symbolic link"
      return 1
    fi
  else
    _wait=0
    while [ "$_wait" -lt 10 ]; do
      if [ -e "$_node" ]; then
        break
      fi
      _wait=$((_wait + 1))
      sleep 0.2 2>/dev/null || sleep 1
    done
  fi
  if [ "$(id -u)" -eq 0 ]; then
    if [ ! -c "$_node" ]; then
      err_msg "VFIO group node $_node did not appear"
      return 1
    fi
  elif [ ! -c "$_node" ] && [ ! -f "$_node" ]; then
    err_msg "VFIO group node $_node did not appear"
    return 1
  fi
  if command -v setfacl >/dev/null 2>&1; then
    setfacl -m "u:${VPP_USER}:rw" "$_node"
    return 0
  fi
  if command -v systemd-tmpfiles >/dev/null 2>&1; then
    printf 'a+ %s - - - - u:%s:rw\n' "$_node" "$VPP_USER" | systemd-tmpfiles --create -
    return 0
  fi
  err_msg "neither setfacl nor systemd-tmpfiles is available to grant $_node access"
  return 1
}

revoke_vfio_group_acl() {
  _grp="$1"
  _node="$DEV_DIR/vfio/$_grp"
  if [ ! -e "$_node" ] || [ -L "$_node" ]; then
    return 0
  fi
  if command -v setfacl >/dev/null 2>&1; then
    setfacl -x "u:${VPP_USER}" "$_node" >/dev/null 2>&1 || true
    return 0
  fi
  if command -v systemd-tmpfiles >/dev/null 2>&1; then
    printf 'a %s - - - - u::rw,g::---,o::---\n' "$_node" | systemd-tmpfiles --create - >/dev/null 2>&1 || true
  fi
}

read_validated_cards() {
  if [ -L "$CARDS_FILE" ]; then
    err_msg "cards file must not be a symbolic link"
    return 1
  fi
  if [ ! -e "$CARDS_FILE" ]; then
    return 2
  fi
  if [ -p "$CARDS_FILE" ] || [ ! -f "$CARDS_FILE" ]; then
    err_msg "cards file must be a regular file"
    return 1
  fi

  _tmp_read="$(mktemp "${STATE_DIR}/.cards-read.XXXXXX" 2>/dev/null || printf '%s' "/tmp/.ze-vpp-cards-read.$$")"
  trap 'rm -f "$_tmp_read"' EXIT HUP INT TERM

  _dd_ok=0
  if dd --help 2>/dev/null | grep -q "nofollow"; then
    if command -v timeout >/dev/null 2>&1; then
      if timeout 2 dd if="$CARDS_FILE" of="$_tmp_read" iflag=nofollow,nonblock bs=$((MAX_CARDS_BYTES + 1)) count=1 >/dev/null 2>&1; then
        _dd_ok=1
      fi
    elif dd if="$CARDS_FILE" of="$_tmp_read" iflag=nofollow,nonblock bs=$((MAX_CARDS_BYTES + 1)) count=1 >/dev/null 2>&1; then
      _dd_ok=1
    fi
  else
    if [ ! -L "$CARDS_FILE" ] && [ -f "$CARDS_FILE" ] && [ ! -p "$CARDS_FILE" ]; then
      if command -v timeout >/dev/null 2>&1; then
        if timeout 2 dd if="$CARDS_FILE" of="$_tmp_read" bs=$((MAX_CARDS_BYTES + 1)) count=1 >/dev/null 2>&1; then
          _dd_ok=1
        fi
      elif dd if="$CARDS_FILE" of="$_tmp_read" bs=$((MAX_CARDS_BYTES + 1)) count=1 >/dev/null 2>&1; then
        _dd_ok=1
      fi
    fi
  fi

  if [ "$_dd_ok" -ne 1 ] || [ -L "$CARDS_FILE" ]; then
    rm -f "$_tmp_read"
    trap - EXIT HUP INT TERM
    err_msg "failed bounded non-following read of cards file"
    return 1
  fi

  _bytes="$(wc -c < "$_tmp_read" | tr -d ' \t')"
  if [ "$_bytes" -gt "$MAX_CARDS_BYTES" ]; then
    rm -f "$_tmp_read"
    trap - EXIT HUP INT TERM
    err_msg "cards file exceeds $MAX_CARDS_BYTES byte limit"
    return 1
  fi

  _cards=""
  _line_count=0
  while IFS= read -r _line || [ -n "$_line" ]; do
    _line="${_line%$(printf '\r')}"
    if [ -z "$_line" ]; then
      continue
    fi
    _line_count=$((_line_count + 1))
    if [ "$_line_count" -gt "$MAX_CARDS_LINES" ]; then
      rm -f "$_tmp_read"
      trap - EXIT HUP INT TERM
      err_msg "cards list exceeds $MAX_CARDS_LINES entries"
      return 1
    fi
    if ! is_valid_pci "$_line"; then
      rm -f "$_tmp_read"
      trap - EXIT HUP INT TERM
      err_msg "cards file contains an invalid PCI address entry"
      return 1
    fi
    _dup=0
    for _seen in $_cards; do
      if [ "$_seen" = "$_line" ]; then
        _dup=1
        break
      fi
    done
    if [ "$_dup" -eq 0 ]; then
      if [ -z "$_cards" ]; then
        _cards="$_line"
      else
        _cards="${_cards} ${_line}"
      fi
    fi
  done < "$_tmp_read"

  rm -f "$_tmp_read"
  trap - EXIT HUP INT TERM
  printf '%s' "$_cards"
  return 0
}

cmd_start() {
  ensure_state_dir
  _read_rc=0
  _cards="$(read_validated_cards)" || _read_rc=$?
  if [ "$_read_rc" -eq 2 ]; then
    return 0
  fi
  if [ "$_read_rc" -ne 0 ]; then
    return 1
  fi
  if [ -z "$_cards" ]; then
    return 0
  fi

  load_vfio_modules

  # Validate EVERY requested card and IOMMU group before mutating any device.
  for _pci in $_cards; do
    _dev_dir="$SYSFS_DIR/bus/pci/devices/$_pci"
    if [ ! -d "$_dev_dir" ]; then
      err_msg "PCI device $_pci does not exist"
      return 1
    fi
    if [ ! -r "$_dev_dir/class" ]; then
      err_msg "PCI device $_pci has unreadable class"
      return 1
    fi
    _cls="$(tr -d '\r\n' < "$_dev_dir/class")"
    case "$_cls" in
      0x0200*) ;;
      *)
        err_msg "PCI device $_pci is not an Ethernet controller ($_cls)"
        return 1
        ;;
    esac
    _grp="$(resolve_iommu_group "$_pci")"
    for _peer_path in "$SYSFS_DIR/kernel/iommu_groups/$_grp/devices"/*; do
      [ -e "$_peer_path" ] || continue
      _peer="$(basename "$_peer_path")"
      _peer_cls="$(tr -d '\r\n' < "$_peer_path/class" 2>/dev/null || true)"
      case "$_peer_cls" in
        0x0604*) continue ;;
      esac
      _requested=0
      for _cand in $_cards; do
        if [ "$_cand" = "$_peer" ]; then
          _requested=1
          break
        fi
      done
      if [ "$_requested" -eq 1 ]; then
        continue
      fi
      _peer_drv="$(current_pci_driver "$_peer")"
      if [ "$_peer_drv" != "vfio-pci" ]; then
        err_msg "IOMMU group $_grp for $_pci also holds active device $_peer (driver $_peer_drv)"
        return 1
      fi
    done

    _cur_drv="$(current_pci_driver "$_pci")"
    if [ "$_cur_drv" != "vfio-pci" ]; then
      read_pci_override "$_pci" >/dev/null
    fi
  done

  _groups=""
  for _pci in $_cards; do
    _dev_dir="$SYSFS_DIR/bus/pci/devices/$_pci"
    _grp="$(resolve_iommu_group "$_pci")"
    _cur_drv="$(current_pci_driver "$_pci")"
    _receipt="$STATE_DIR/$_pci"

    if [ "$_cur_drv" = "vfio-pci" ]; then
      if [ ! -e "$_receipt" ]; then
        _rec_tmp="${STATE_DIR}/.${_pci}.tmp.$$"
        (umask 077 && printf 'ORIG_DRIVER=vfio-pci\nORIG_OVERRIDE=\nIOMMU_GROUP=%s\nALREADY_VFIO=1\n' "$_grp" > "$_rec_tmp")
        chmod 0600 "$_rec_tmp"
        mv -f "$_rec_tmp" "$_receipt"
      fi
    else
      _cur_ovr="$(read_pci_override "$_pci")"
      if [ ! -e "$_receipt" ]; then
        _rec_tmp="${STATE_DIR}/.${_pci}.tmp.$$"
        (umask 077 && printf 'ORIG_DRIVER=%s\nORIG_OVERRIDE=%s\nIOMMU_GROUP=%s\nALREADY_VFIO=0\n' "$_cur_drv" "$_cur_ovr" "$_grp" > "$_rec_tmp")
        chmod 0600 "$_rec_tmp"
        mv -f "$_rec_tmp" "$_receipt"
      fi
      printf '%s\n' "vfio-pci" > "$_dev_dir/driver_override"
      if [ -n "$_cur_drv" ] && [ -e "$_dev_dir/driver/unbind" ]; then
        printf '%s' "$_pci" > "$_dev_dir/driver/unbind"
      fi
      if [ ! -e "$SYSFS_DIR/bus/pci/drivers/vfio-pci/bind" ]; then
        err_msg "vfio-pci driver bind path missing while binding $_pci"
        return 1
      fi
      printf '%s' "$_pci" > "$SYSFS_DIR/bus/pci/drivers/vfio-pci/bind"
    fi

    _g_dup=0
    for _g in $_groups; do
      if [ "$_g" = "$_grp" ]; then
        _g_dup=1
        break
      fi
    done
    if [ "$_g_dup" -eq 0 ]; then
      _groups="${_groups} ${_grp}"
    fi
  done

  if command -v udevadm >/dev/null 2>&1; then
    udevadm settle --timeout=10 >/dev/null 2>&1 || true
  fi
  for _grp in $_groups; do
    grant_vfio_group_acl "$_grp"
  done
}

vfio_group_in_use() {
  is_digits "${1:-}" || return 1
  [ -d "/proc" ] || return 1
  _target="$DEV_DIR/vfio/$1"
  for _fd in /proc/[0-9]*/fd/*; do
    [ -L "$_fd" ] || continue
    _dest="$(readlink "$_fd" 2>/dev/null || true)"
    if [ "$_dest" = "$_target" ]; then
      return 0
    fi
  done
  return 1
}

cmd_stop() {
  if [ -L "$STATE_DIR" ]; then
    err_msg "state directory $STATE_DIR must not be a symbolic link"
    return 1
  fi
  if [ ! -d "$STATE_DIR" ]; then
    return 0
  fi

  _failed=0
  for _receipt in "$STATE_DIR"/*; do
    [ -e "$_receipt" ] || continue
    if [ -L "$_receipt" ] || [ ! -f "$_receipt" ]; then
      continue
    fi
    _pci="$(basename "$_receipt")"
    if ! is_valid_pci "$_pci"; then
      continue
    fi

    _orig_drv=""
    _orig_ovr=""
    _grp=""
    _already_vfio="0"
    while IFS='=' read -r _k _v; do
      case "$_k" in
        ORIG_DRIVER) _orig_drv="$_v" ;;
        ORIG_OVERRIDE) _orig_ovr="$_v" ;;
        IOMMU_GROUP) _grp="$_v" ;;
        ALREADY_VFIO) _already_vfio="$_v" ;;
      esac
    done < "$_receipt"

    if is_digits "$_grp"; then
      revoke_vfio_group_acl "$_grp"
    fi
    if [ "$_already_vfio" = "1" ]; then
      rm -f "$_receipt"
      continue
    fi

    _dev_dir="$SYSFS_DIR/bus/pci/devices/$_pci"
    if [ ! -d "$_dev_dir" ]; then
      rm -f "$_receipt"
      continue
    fi

    _vfio_dev="$SYSFS_DIR/bus/pci/drivers/vfio-pci/$_pci"
    _t=0
    _unbound_ok=0
    while [ "$_t" -lt "$UNBIND_TIMEOUT" ]; do
      if [ ! -e "$_vfio_dev" ]; then
        _unbound_ok=1
        break
      fi
      if vfio_group_in_use "$_grp"; then
        _t=$((_t + 1))
        sleep 1
        continue
      fi
      if printf '%s' "$_pci" > "$SYSFS_DIR/bus/pci/drivers/vfio-pci/unbind" 2>/dev/null; then
        _unbound_ok=1
        break
      fi
      _t=$((_t + 1))
      sleep 1
    done

    if [ "$_unbound_ok" -eq 0 ]; then
      err_msg "failed to unbind $_pci from vfio-pci after ${UNBIND_TIMEOUT}s (device or /dev/vfio/$_grp may still be held open); keeping receipt $_receipt"
      _failed=1
      continue
    fi

    if [ -e "$_dev_dir/driver_override" ]; then
      printf '\n' > "$_dev_dir/driver_override" 2>/dev/null || true
    fi

    if [ -n "$_orig_drv" ]; then
      _bind_path="$SYSFS_DIR/bus/pci/drivers/$_orig_drv/bind"
      if [ ! -e "$_bind_path" ]; then
        err_msg "original driver $_orig_drv bind path missing for $_pci; keeping receipt $_receipt"
        _failed=1
        continue
      fi
      if ! printf '%s' "$_pci" > "$_bind_path" 2>/dev/null; then
        err_msg "failed to rebind $_pci to $_orig_drv; keeping receipt $_receipt"
        _failed=1
        continue
      fi
    elif [ -e "$SYSFS_DIR/bus/pci/drivers_probe" ]; then
      printf '%s' "$_pci" > "$SYSFS_DIR/bus/pci/drivers_probe" 2>/dev/null || true
    fi

    if [ -n "$_orig_ovr" ] && [ -e "$_dev_dir/driver_override" ]; then
      printf '%s\n' "$_orig_ovr" > "$_dev_dir/driver_override" 2>/dev/null || true
    fi

    rm -f "$_receipt"
  done

  if [ "$_failed" -ne 0 ]; then
    return 1
  fi
  return 0
}

case "${1:-}" in
  start) cmd_start ;;
  stop) cmd_stop ;;
  *)
    err_msg "usage: $0 {start|stop}"
    exit 1
    ;;
esac
