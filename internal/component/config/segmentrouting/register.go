// Design: docs/architecture/fib/fib-depth-4-srv6.md -- shared top-level SRv6 locator configuration
// Related: locator.go -- verifyCandidate and locator prefix validation

package segmentrouting

import "github.com/ze-software/ze/internal/component/config"

func init() {
	if err := config.RegisterCandidateVerifier(verifierName, verifyCandidate); err != nil {
		panic("BUG: segmentrouting: candidate verifier registration failed: " + err.Error())
	}
}
