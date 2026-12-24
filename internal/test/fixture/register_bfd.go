// Design: docs/architecture/bfd.md -- the BFD surface the test/bfd suite drives
// Overview: bfd_fixture.go -- the scenarios this file names
// Related: bfd_fixture_silent_peer.go -- the scenario of a silent peer
// Related: bfd_row_fixture.go -- the barrier on one row of show bfd

package fixture

import (
	"context"

	"github.com/ze-software/ze/pkg/plugin/sdk"
)

func init() {
	Register("bfd/bfd-detection-interval",
		bfdObserver("bfd-detection-interval-test", bfdDetectionIntervalScenario), StopsDaemon)
	Register("bfd/bfd-first-packet-pktinfo",
		bfdObserver("bfd-first-packet-pktinfo-test", bfdFirstPacketPktinfoScenario), StopsDaemon)
	Register("bfd/bfd-first-packet-pktinfo-v6",
		bfdObserver("bfd-first-packet-pktinfo-v6-test", bfdFirstPacketPktinfoV6Scenario), StopsDaemon)
	Register("plugin/bfd-auth-silent-peer",
		bfdObserver("bfd-auth-silent-peer", bfdAuthSilentPeerScenario), StopsDaemon)
	Register("daemon/bfd-row", daemonBFDRow)
}

// bfdObserver builds the driver a BFD `.ci` names in its
// `bus { endpoint <name> { external { ... } } }` block. The name MUST be that block's name: it is
// what the daemon calls the plugin back on.
func bfdObserver(name string, scenario ObserverScenario) Driver {
	return func(ctx context.Context, _ []string) error {
		return Observe(ctx, name, &sdk.Registration{}, scenario)
	}
}
