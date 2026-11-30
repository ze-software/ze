//go:build linux

// Design: docs/architecture/flowexport/flow-export-1-counter-export.md -- NetFlow v9 sysUpTime epoch across a reload.
// Related: flowexport_reload_epoch_linux.go -- the receiver this registers.
package fixture

func init() {
	Register("flow-export/flowexport-reload-epoch", flowExportReloadEpoch, StopsDaemon)
}
