// Design: docs/architecture/testing/interop.md -- RFC 4271 Section 4.3 combined withdraw+announce relay proof against FRR.
// Related: check_rfc4271_combined_withdraw_announce.go -- wire capture and FRR installation assertions.
package bgp

func init() {
	specialCheckers[rfc4271CombinedWithdrawAnnounceScenario] = checkRFC4271CombinedWithdrawAnnounceFRR
}
