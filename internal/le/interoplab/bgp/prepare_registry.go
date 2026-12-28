// Design: docs/architecture/testing/interop.md -- registered peer preparation.
package bgp

import "github.com/ze-software/ze/internal/le/interoplab"

// peerPreparation transforms one selected scenario before any container starts.
// The second argument is its rendered directory, never a reconstructed identity.
type peerPreparation func([]interoplab.PeerConfig, string) ([]interoplab.PeerConfig, error)

// rootedPeerPreparation transforms one selected scenario that also needs the
// repository root path (for example, to mount a staged host binary).
type rootedPeerPreparation func([]interoplab.PeerConfig, string, string) ([]interoplab.PeerConfig, error)

var peerPreparations = map[string]peerPreparation{}

var rootedPeerPreparations = map[string]rootedPeerPreparation{}

// registerPeerPreparation is called only by feature init functions. An invalid
// static registration is a Ze defect, never a value received from a peer.
func registerPeerPreparation(scenario string, prepare peerPreparation) {
	if scenario == "" {
		panic("BUG: peer preparation registered without a scenario")
	}
	if prepare == nil {
		panic("BUG: peer preparation registered without a callback")
	}
	if _, exists := peerPreparations[scenario]; exists {
		panic("BUG: peer preparation registered twice for " + scenario)
	}
	if _, exists := rootedPeerPreparations[scenario]; exists {
		panic("BUG: peer preparation registered twice for " + scenario)
	}
	peerPreparations[scenario] = prepare
}

// registerRootedPeerPreparation registers a scenario preparation callback that
// needs the checkout root path as well as the rendered directory.
func registerRootedPeerPreparation(scenario string, prepare rootedPeerPreparation) {
	if scenario == "" {
		panic("BUG: peer preparation registered without a scenario")
	}
	if prepare == nil {
		panic("BUG: peer preparation registered without a callback")
	}
	if _, exists := peerPreparations[scenario]; exists {
		panic("BUG: peer preparation registered twice for " + scenario)
	}
	if _, exists := rootedPeerPreparations[scenario]; exists {
		panic("BUG: peer preparation registered twice for " + scenario)
	}
	rootedPeerPreparations[scenario] = prepare
}

func prepareRegisteredPeers(peers []interoplab.PeerConfig, rendered, scenario string) ([]interoplab.PeerConfig, error) {
	prepare, registered := peerPreparations[scenario]
	if !registered {
		// Most scenarios have no peer transformation. Their ordinary prepared
		// peers are complete; absence here is not a substitute capture proof.
		return peers, nil
	}
	return prepare(peers, rendered)
}

func prepareRegisteredPeersWithRoot(peers []interoplab.PeerConfig, root, rendered, scenario string) ([]interoplab.PeerConfig, error) {
	if prepare, registered := rootedPeerPreparations[scenario]; registered {
		return prepare(peers, root, rendered)
	}
	return prepareRegisteredPeers(peers, rendered, scenario)
}
