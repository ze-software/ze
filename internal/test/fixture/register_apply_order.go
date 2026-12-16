// Design: docs/architecture/hub-architecture.md -- management-before-routing boot staging and distance-ordered staggered routing activation.
// Design: docs/architecture/config/apply-ordering.md -- management-before-routing live reload and distance-ordered Phase 5b apply.
// Related: apply_order_fixtures.go -- compiled fixture drivers for the apply-order functional tests.

package fixture

func init() {
	Register("reload/boot-management-before-routing", runBootManagementBeforeRouting)
	Register("reload/boot-bgp-ibgp-distance-order", runBootBGPIBGPDistanceOrder)
	Register("reload/ssh-survives-bgp-lifecycle", runSSHSurvivesBGPLifecycle)
	Register("reload/live-commit-custom-distance-order", runLiveCommitCustomDistanceOrder)
	Register("reload/live-commit-management-before-routing", runLiveCommitManagementBeforeRouting)
	Register("reload/mgmt-before-routing-fail-plugin", runMgmtBeforeRoutingFailPlugin)
}
