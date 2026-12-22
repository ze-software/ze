# A removed setting keeps its kernel value

The apply path writes a kernel value only while the config sets it. When the
operator removes the setting, no phase puts back the value the device had before
Ze changed it, so the device keeps the old configured value until a reboot.

| Date | Spec | Surface | Symptom | Fix |
|------|------|---------|---------|-----|
| 2026-11-08 | iface-restore-permanent-mac | ethernet `mac address` (`applyConfig` Phase 2, `internal/component/iface/config_apply.go`) | Deleting `mac address` or the ethernet entry leaves the overridden MAC on the NIC until reboot; Phase 2 never restores `PermanentMAC` (`IFLA_PERM_ADDRESS`). VyOS T3871 (2b6a744cc) | fixed: `627efbc392` adds `restoreRemovedMACAddresses` and `macSnapshotTracker` (`internal/component/iface/mac_restore.go`) to restore `IFLA_PERM_ADDRESS` or a boot-scoped `meta/iface/original-mac` ZeFS snapshot |
| 2026-12-22 | - (VyOS T3871 comparison) | interface `mtu` (`applyConfig`, `internal/component/iface/config_apply.go`) | Read, not run: the MTU is written only when `e.MTU > 0`, and nothing records the value the device had before. Deleting `mtu` leaves the old value on the device and on its VLANs until reboot | fixed: `b13de20f2a` records the MTU before Ze's first write and puts it back (`restoreRemovedMTUs`, `internal/component/iface/mtu_restore.go`; `TestIntegrationMTURestoredWhenRemoved`) |
