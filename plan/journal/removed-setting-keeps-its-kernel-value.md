# A removed setting keeps its kernel value

The apply path writes a kernel value only while the config sets it. When the
operator removes the setting, no phase puts back the value the device had before
Ze changed it, so the device keeps the old configured value until a reboot.

| Date | Spec | Surface | Symptom | Fix |
|------|------|---------|---------|-----|
| 2026-11-08 | iface-restore-permanent-mac | ethernet `mac address` (`applyConfig` Phase 2, `internal/component/iface/config_apply.go`) | Deleting `mac address` or the ethernet entry leaves the overridden MAC on the NIC until reboot; Phase 2 never restores `PermanentMAC` (`IFLA_PERM_ADDRESS`). VyOS T3871 (2b6a744cc) | fixed: `627efbc392` adds `restoreRemovedMACAddresses` and `macSnapshotTracker` (`internal/component/iface/mac_restore.go`) to restore `IFLA_PERM_ADDRESS` or a boot-scoped `meta/iface/original-mac` ZeFS snapshot |
