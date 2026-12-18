// Design: docs/architecture/testing/interop.md -- IS-IS IPv6 reachability at FRR.
// Related: register_isis_dualstack.go -- peer-preparation registration.
// Related: check_extras.go -- the isis-dualstack-frr operations that read the prefix.
package bgp

import (
	"errors"
	"slices"

	"github.com/ze-software/ze/internal/le/interoplab"
)

const (
	isisDualStackScenario = "isis-dualstack-frr"

	// isisDualStackZePrefix is the IPv6 prefix only Ze holds, on the loopback
	// its ze.conf runs IS-IS on. FRR can learn it from Ze's IS-IS alone. The
	// lab's own /64 cannot stand for it: that prefix is connected at both
	// routers, so FRR never installs an IS-IS route for it.
	isisDualStackZePrefix = "2001:db8:d5::1/128"
)

// prepareISISDualStackPeers puts isisDualStackZePrefix on Ze's loopback before
// Ze starts. The core start wrapper runs a Prestart under sh -e, so a refused
// address stops the container instead of becoming a missing route at FRR.
func prepareISISDualStackPeers(peers []interoplab.PeerConfig, _ string) ([]interoplab.PeerConfig, error) {
	at := slices.IndexFunc(peers, func(peer interoplab.PeerConfig) bool { return peer.Name == "ze" })
	if at < 0 {
		return peers, errors.New(isisDualStackScenario + " starts no ze peer to carry its loopback prefix")
	}
	peers[at].Prestart += "ip -6 address add " + isisDualStackZePrefix + " dev lo nodad\n"
	return peers, nil
}
