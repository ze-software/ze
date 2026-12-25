// Design: docs/architecture/api/process-protocol.md -- which running process a peer's bus grant names
// Related: delivery_graph.go -- the graph that answers process names
// Related: peer_forward_facts.go -- rsRelayOrigin, built once for each snapshot

package reactor

import (
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/instancekey"
)

// processKey is the key of the process that the delivery graph or the settings
// of a peer name by its name alone. It is the one place where the reactor names
// the default network instance, and it ends when the reactor states its own
// instance (spec-vrf-4e-1, Phase 13).
func processKey(name string) instancekey.Key { return plugin.DefaultKey(name) }

// servesHere reports whether key is a process of the network instance that this
// reactor serves. Such a process is known here by its name alone. A copy of the
// same name in another instance is another process, and MUST NOT use what the
// graph, the settings of a peer or a fence of this reactor hold for that name.
// It allocates nothing.
func servesHere(key instancekey.Key) bool { return key == processKey(key.Name()) }

// nameHere is the name under which this reactor knows the process that is
// sender. The second result is false when sender is no process, and when it is
// a process of another network instance.
func nameHere(sender plugin.Sender) (string, bool) {
	key, named := sender.Issuer()
	if !named {
		return "", false
	}
	if !servesHere(key) {
		return "", false
	}
	return key.Name(), true
}

// processKeys is processKey for each of names.
func processKeys(names []string) []instancekey.Key {
	keys := make([]instancekey.Key, 0, len(names))
	for _, name := range names {
		keys = append(keys, processKey(name))
	}
	return keys
}
