//go:build linux

// Design: docs/architecture/mpls/mpls-kernel.md -- fixture registrations for label-ownership functional tests
// Related: ldp_label_ownership_linux.go -- the three live-kernel scenarios and OSPF route feeder
// Related: register_ldp_neighbor_linux.go -- shared two-namespace veth link driver (ldp/neighbor-link)

package fixture

func init() {
	Register("ldp/ospf-route-feeder", ldpOSPFRouteFeederDriver)
	Register("ldp/push-keeps-labeled-system-rib-route", ldpPushKeepsLabeledSystemRIBRouteDriver)
	Register("ldp/restart-reclaims-leftover-labels", ldpRestartReclaimsLeftoverLabelsDriver)
	Register("ldp/restart-keeps-bgp-route-at-push-slot", ldpRestartKeepsBGPRouteAtPushSlotDriver)
}
