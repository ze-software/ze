// Design: docs/architecture/testing/interop.md -- registration of the scenario where another AS takes a retained member's address.
// Related: check_gr_member_as_change_frr.go -- the checker this file registers.
// Related: prepare_gr_member_as_change_frr.go -- the peer preparation that gives FRR its second configuration.
// Related: test/interop/scenarios/bgp-gr-dynamic-member-as-change-frr -- declarative Ze, FRR and BIRD inputs.
package bgp

func init() {
	specialCheckers[scenarioGRMemberASChangeFRR] = checkGRMemberASChangeFRR
	registerPeerPreparation(scenarioGRMemberASChangeFRR, prepareGRMemberASChangeFRR)
}
