// Design: docs/architecture/testing/interop.md -- scenario discovery and selector contract
package suites

import "github.com/ze-software/ze/internal/le/interoplab"

func init() {
	for _, meta := range []interoplab.SuiteMeta{
		BGP, IPsec, L2TP, PPPoE, RADIUS, RADIUSSubscriber, RSVPTE, Topology,
	} {
		interoplab.RegisterSuiteMeta(meta)
	}
}
