// Design: docs/architecture/fib/fib-vpp-route-ownership.md -- VPP FIB LFA/TI-LFA backup functional fixture registration
// Related: vpp_fib_lfa_backup_fixture.go -- driver and observer for vpp/vpp-fib-lfa-backup (AC-12)
// Related: misc_fixture_vpp.go -- shared VPP stub, ze launcher, and stub log helpers

package fixture

func init() {
	Register("vpp/vpp-fib-lfa-backup", vppFIBLFABackupDriver)
	Register("vpp/vpp-fib-lfa-backup-observer", vppFIBLFABackupObserverDriver, StopsDaemon)
}
