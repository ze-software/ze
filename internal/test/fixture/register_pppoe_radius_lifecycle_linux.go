//go:build linux

// Design: docs/architecture/l2tp/bng-1-radius-attributes.md -- PPPoE accounting, CoA and Disconnect-Request
// Related: pppoe_radius_lifecycle_scenarios_linux.go -- the scenarios this registers
// Related: pppoe_radius_lifecycle_linux.go -- the driver, session and RADIUS server they share
// Related: pppoe_radius_cos_linux.go -- the CoS CoA scenario

package fixture

func init() {
	Register("pppoe/accounting-lifecycle",
		pppoeRadiusDriver("pppoe-accounting-lifecycle", "", false, pppoeAccountingLifecycle), StopsDaemon)
	Register("pppoe/coa-rate-change",
		pppoeRadiusDriver("pppoe-coa-rate-change", pppoeAcceptFilterID, true, pppoeCoARateChange), StopsDaemon)
	Register("pppoe/coa-disconnect",
		pppoeRadiusDriver("pppoe-coa-disconnect", "", true, pppoeCoADisconnect), StopsDaemon)
	Register("pppoe/clear-session",
		pppoeRadiusDriver("pppoe-clear-session", "", false, pppoeClearSession), StopsDaemon)
	Register("pppoe/coa-cos-change",
		pppoeRadiusDriver("pppoe-coa-cos-change", "", true, pppoeCoACoSChange), StopsDaemon)
}
