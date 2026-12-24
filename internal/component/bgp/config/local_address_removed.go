// Design: docs/architecture/bgp/interface-event-reactions.md -- a commit and the local addresses that BGP uses
// Related: register_local_address.go -- init, which registers the check

package bgpconfig

// localAddressVerifierName names verifyLocalAddressKept among the candidate
// verifiers.
const localAddressVerifierName = "bgp-local-address"

// verifyLocalAddressKept is the place of the check whether a commit takes a
// local address away from a BGP value that names it. It is registered with
// config.RegisterCandidateVerifier, so each commit and each reload calls it. It
// checks nothing: it accepts every transition.
func verifyLocalAddressKept(_, _ map[string]any) error { return nil }
