// Design: docs/guide/redistribution.md -- the kernel source withdraws its routes when it stops
// Related: kernel_import_reload_fixture.go -- the scenario registered here

package fixture

func init() {
	Register("plugin/kernel-import-reload", p12ObserveDriver("kernel-import-reload-test", kernelImportReload), StopsDaemon)
}
