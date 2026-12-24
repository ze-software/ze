// Design: docs/architecture/bgp/interface-event-reactions.md -- a commit and the local addresses that BGP uses
// Related: local_address_removed.go -- the check that is registered here

package bgpconfig

import "github.com/ze-software/ze/internal/component/config"

func init() {
	if err := config.RegisterCandidateVerifier(localAddressVerifierName, verifyLocalAddressKept); err != nil {
		panic("BUG: bgp: candidate verifier registration failed: " + err.Error())
	}
}
