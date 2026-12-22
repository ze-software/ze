// Design: docs/architecture/testing/interop.md -- Container Addresses
// Related: prepare_rpki_test.go -- the external test that reads these
// Related: prepare_registry_servers_test.go -- the external test that reads these

package bgp

// PrepareScenarioForTest and the peer names are what an external test of this
// package reads: a test that also imports a package depending on this one
// cannot live inside it.
var PrepareScenarioForTest = prepareScenario

const (
	PeerRPKIForTest      = peerRPKI
	PeerIRRForTest       = peerIRR
	PeerPeeringDBForTest = peerPeeringDB
)
