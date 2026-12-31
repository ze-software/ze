//go:build linux

// Design: docs/architecture/fib/README.md -- the routes of the last run, until BGP selected its routes again
// Related: gr_restart_kernel_linux.go -- the topology and what the scenarios share
// Related: gr_restart_over_igp_linux.go -- plugin/gr-restart-over-igp
// Related: gr_restart_vrf_linux.go -- plugin/gr-restart-vrf
// Related: gr_restart_stop_linux.go -- plugin/gr-stop-for-good

package fixture

func init() {
	Register("plugin/gr-restart-links", grKeepLinkDriver)
	Register("plugin/gr-restart-over-igp", grRestartOverIGP)
	Register("plugin/gr-restart-vrf", grRestartVRF)
	Register("plugin/gr-stop-for-good", grStopForGood, StopsDaemon)
}
