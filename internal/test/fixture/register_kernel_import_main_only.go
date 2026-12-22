// Design: docs/guide/redistribution.md -- the kernel source imports main-table routes only
// Related: kernel_import_main_only_fixture.go -- the scenario registered here

package fixture

func init() {
	Register("plugin/kernel-import-main-only", p12ObserveDriver("kernel-import-main-only-test", kernelImportMainOnly), StopsDaemon)
}
