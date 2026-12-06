// Design: docs/architecture/static-routes.md -- static LDP-decoratable protocol registration
// Related: events.go -- ProtocolID and redistribution event types

package staticevents

import "github.com/ze-software/ze/internal/core/redistevents"

func init() {
	redistevents.RegisterLDPDecoratable(ProtocolID)
}
