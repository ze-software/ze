// Design: docs/architecture/rib-transition.md -- a peer whose watchdog routes the pools cannot hold
// Related: config.go -- readWatchdogConfig, parseStartConfig, watchdogPeerHolds

package watchdog

import (
	"bytes"
	"log/slog"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

const heldPeerAddr = "10.0.0.2"

// heldSections gives peer good one route in pool dns, and peer bad the blocks
// of badUpdate.
func heldSections(badUpdate string) []sdk.ConfigSection {
	return []sdk.ConfigSection{{Root: configRootBGP, Data: `{"bgp":{"peer":{` +
		`"good":{"connection":{"remote":{"ip":"10.0.0.1"}},"update":{"u1":` + heldBlock("ipv4/unicast", "192.0.2.0/24") + `}},` +
		`"bad":{"connection":{"remote":{"ip":"` + heldPeerAddr + `"}},"update":{` + badUpdate + `}}}}}`}}
}

func heldBlock(fam, prefix string) string {
	return `{"attribute":{"origin":"igp","next-hop":"1.2.3.4"},"nlri":{"` + fam +
		`":{"operation":"add","ipv4-prefix":["` + prefix + `"]}},"watchdog":{"name":"dns"}}`
}

// VALIDATES: a duplicate or unknown-family route holds its own peer. Stage 2
// succeeds with the other peer's pool and none for the held peer, the hold BGP
// reads names that peer and the route to remove, verify still refuses the same
// configuration, and the corrected one brings the pool through verify and apply.
// PREVENTS: one peer's route failing the start of the plugin, and the held peer
// keeping a pool with the first copy.
func TestStage2HoldsThePeerWithAFaultedRoute(t *testing.T) {
	corrected := `"u1":` + heldBlock("ipv4/unicast", "198.51.100.0/24")
	for name, tt := range map[string]struct {
		update string
		reason string
		remedy string
	}{
		"duplicate route": {
			update: corrected + `,"u2":` + heldBlock("ipv4/unicast", "198.51.100.0/24"),
			reason: "has duplicate route 198.51.100.0/24",
			remedy: "; remove one copy of that route from the update block of bgp peer bad, and commit",
		},
		"unknown family": {
			update: `"u1":` + heldBlock("bogus/unicast", "198.51.100.0/24"),
			reason: "bogus/unicast",
			remedy: "; remove that route from the update block of bgp peer bad, and commit",
		},
	} {
		t.Run(name, func(t *testing.T) {
			logs := captureWatchdogLogs(t)
			srv := newWatchdogServer(func(_, _ string) error { return nil }, nil)
			tx := &watchdogConfigTx{srv: srv}
			sections := heldSections(tt.update)

			require.NoError(t, tx.configure(sections))
			assert.Contains(t, srv.peerPools, "10.0.0.1")
			assert.NotContains(t, srv.peerPools, heldPeerAddr)
			assert.Contains(t, logs.String(), testCodeAttrPrefix+codeDoctorBGPWatchdogRouteDropped)

			holds, err := watchdogPeerHolds(sections)
			require.NoError(t, err)
			require.Len(t, holds, 1)
			assert.Equal(t, "bad", holds[0].Peer)
			var line bytes.Buffer
			reportHeldPeer(slog.New(slog.NewTextHandler(&line, nil)), holds[0])
			assert.Contains(t, line.String(), "peer=bad")
			assert.Contains(t, line.String(), testCodeAttrPrefix+codeDoctorBGPWatchdogRouteDropped)
			assert.Contains(t, holds[0].Reason, tt.reason)
			assert.Contains(t, holds[0].Reason, tt.remedy)

			require.Error(t, verifyWatchdogConfig(sections))
			require.Error(t, tx.verify(sections))

			require.NoError(t, tx.verify(heldSections(corrected)))
			require.NoError(t, tx.apply())
			assert.Contains(t, srv.peerPools, heldPeerAddr)
		})
	}
}
