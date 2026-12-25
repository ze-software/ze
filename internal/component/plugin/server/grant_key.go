// Design: docs/architecture/api/architecture.md -- a bus grant belongs to one copy of a plugin
// Related: delivery_graph.go -- DeliveryGraph.MaySend, which knows an endpoint by its name alone
// Related: command.go -- SenderCLIToAll and PermitSenderPeer, which read a path of the compiled bus

package server

import (
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/instancekey"
)

// grantName is the name under which the delivery graph holds the grants of the
// process of key. It is false for a copy in a named network instance, and for a
// key that states no instance: the graph holds no grant for them.
//
// The graph names an endpoint by its name alone, so a name in it means the
// default instance until the graph holds pairs (spec-vrf-4e-1, Phase 9). A
// caller that passed only the name would let one copy use the grant of the
// other. It allocates nothing.
func grantName(key instancekey.Key) (string, bool) {
	name := key.Name()
	if name == "" {
		return "", false
	}
	return name, key == plugin.DefaultKey(name)
}

// MayProcessSend is MaySend for the process of key. A guard that holds a
// process or a sender MUST call it and not MaySend, which cannot tell two
// copies of one plugin apart. It allocates nothing. Safe for concurrent use.
func (g *DeliveryGraph) MayProcessSend(peerAddr string, key instancekey.Key, sendType string) bool {
	name, held := grantName(key)
	if !held {
		return false
	}
	return g.MaySend(peerAddr, name, sendType)
}

// BusGrantPath is the participant path that holds the grants of the process of
// key in the compiled bus. The second result is false for a copy that has no
// path there, and the caller MUST then refuse: a missing filter reads as no
// restriction. Safe for concurrent use.
func BusGrantPath(key instancekey.Key) (string, bool) {
	name, held := grantName(key)
	if !held {
		return "", false
	}
	return plugin.EndpointPath(name), true
}
