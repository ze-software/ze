// Design: docs/architecture/doctor-and-health-checks.md -- what the kernel route importer reports
// Related: kernel_import_events_lost_fixture.go -- the scenario registered here

package fixture

func init() {
	Register("plugin/kernel-import-events-lost", p12ObserveDriver("kernel-import-events-lost-test", kernelImportEventsLost), StopsDaemon)
}
