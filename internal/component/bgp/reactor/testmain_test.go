// Design: docs/architecture/core-design.md -- reactor test bootstrap
package reactor

import (
	"os"
	"testing"

	"github.com/ze-software/ze/internal/component/gtsm"
	bgpevents "github.com/ze-software/ze/internal/core/bgp/events"
	"github.com/ze-software/ze/internal/core/events"
	"github.com/ze-software/ze/internal/core/family"
)

func TestMain(m *testing.M) {
	family.RegisterTestFamilies()
	if err := events.RegisterNamespace(
		bgpevents.Namespace,
		bgpevents.EventUpdate,
		bgpevents.EventOpen,
		bgpevents.EventNotification,
		bgpevents.EventKeepalive,
		bgpevents.EventRefresh,
		bgpevents.EventState,
		bgpevents.EventNegotiated,
		bgpevents.EventConnected,
		bgpevents.EventFSM,
		bgpevents.EventEOR,
		bgpevents.EventSignal,
		bgpevents.SendRaw,
	); err != nil {
		panic("BUG: reactor testmain register bgp events: " + err.Error())
	}
	// A reactor that starts publishes its GTSM set. Run as root, that would change
	// the routes and the nftables of the host, so no test reaches the kernel. A
	// test that reads the set replaces these again and puts them back.
	setGTSMPeers = func([]gtsm.Peer, []gtsm.Range) error { return nil }
	setGTSMFilter = func([]gtsm.Peer, []gtsm.Range) error { return nil }
	setGTSMPeersForInstance = func(string, uint32, string, []gtsm.Peer, []gtsm.Range) error { return nil }
	setGTSMFilterForInstance = func(string, uint32, string, []gtsm.Peer, []gtsm.Range) error { return nil }
	removeGTSMInstance = func(string) error { return nil }
	os.Exit(m.Run())
}
