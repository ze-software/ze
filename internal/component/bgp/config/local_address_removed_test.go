// Design: docs/architecture/bgp/interface-event-reactions.md -- a commit and the local addresses that BGP uses
// Related: register_local_address.go -- the registration this file judges

package bgpconfig

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
)

// TestLocalAddressVerifierIsRegistered asks for the name of the check a second
// time.
//
// VALIDATES: spec-bgp-local-address-lifecycle Phase 1: a binary with BGP has the
// check among the candidate verifiers, which each commit and each reload runs.
// PREVENTS: a check that is built and that no commit reaches.
//
// MUTATION: remove the call of RegisterCandidateVerifier from init in
// register_local_address.go, and the name is free.
func TestLocalAddressVerifierIsRegistered(t *testing.T) {
	err := config.RegisterCandidateVerifier(localAddressVerifierName, verifyLocalAddressKept)
	require.ErrorContains(t, err, "already registered")
}
