// Design: docs/architecture/testing/interop.md -- RFC 4271 Section 5 Partial bit relay proof against FRR.
// Related: check_rfc4271_partial_bit.go -- wire capture and FRR installation assertions.
package bgp

func init() {
	specialCheckers[rfc4271PartialBitScenario] = checkRFC4271PartialBitFRR
}
