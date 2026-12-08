// Design: docs/labs/pppoe-interop.md -- pppoe-named-device-reconnect-ze-client: the WAN named by its configured name across a reconnect.
// Related: check_named_device.go -- the plan and the checker this registers

package pppoe

// init registers the scenario's plan: the role-selected Ze-client topology
// with Docker's default route removed in the Ze container before ze starts.
func init() {
	scenarioPlans[namedDeviceScenario] = namedDevicePlan
}
