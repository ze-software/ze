// Design: docs/architecture/rib/unified-locrib.md -- redistribute producer registration

package kernelevents

import (
	"github.com/ze-software/ze/internal/core/events"
	"github.com/ze-software/ze/internal/core/redistevents"
)

const Namespace = "kernel"

var ProtocolID = redistevents.RegisterProtocol(Namespace, redistevents.NoDrain("kernel-imported routes; owned outside Ze"))

var _ = registerProducer()

func registerProducer() bool {
	redistevents.RegisterProducer(ProtocolID)
	return true
}

var RouteChange = events.Register[*redistevents.RouteChangeBatch](Namespace, redistevents.EventType)
