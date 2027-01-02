// Design: docs/functional-tests.md -- what Ze reports when VPP does not answer
// Related: vpp_fixture_wedged_drivers.go -- the three drivers

package fixture

func init() {
	Register("plugin/vpp-wedged-fib-reports", wedgedFIBReports)
	Register("plugin/vpp-wedged-static-reports", wedgedStaticReports)
	Register("plugin/vpp-wedged-iface-commit-reports", wedgedIfaceCommitReports)
	Register("plugin/iface-metrics-listing-fails", metricsListingFails)
	Register("plugin/iface-metrics-listing-hangs", metricsListingHangs)
}
