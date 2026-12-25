// Design: docs/architecture/config/syntax.md -- a route one peer cannot run keeps that peer down, not the daemon
// Related: peer_holds.go -- the holds under test, driven through the real bgp-watchdog plugin (plugin/all)

package bgpconfig

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/reactor"
	"github.com/ze-software/ze/internal/component/config"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

const heldPeerRoute = `update {
			attribute { origin igp; next-hop 10.0.0.1; }
			nlri { ipv4/unicast add 192.0.2.0/24; }
			watchdog { name dns; }
		}`

// heldPeerConfig has a healthy peer and peer edge, whose own update block is
// edgeUpdate. The group that holds edge gives it route 192.0.2.0/24.
func heldPeerConfig(edgeUpdate string) string {
	return `
bgp {
	router-id 1.2.3.4;
	session { asn { local 65001; } }
	peer healthy {
		connection { remote { ip 10.0.0.10; } local { ip 10.0.0.1; } }
		session { asn { remote 65010; } family { ipv4/unicast { prefix { maximum 1000; } } } }
	}
	group transit {
		` + heldPeerRoute + `
		peer edge {
			connection { remote { ip 10.0.0.20; } local { ip 10.0.0.1; } }
			session { asn { remote 65020; } family { ipv4/unicast { prefix { maximum 1000; } } } }
			` + edgeUpdate + `
		}
	}
}
`
}

func runningPeerNames(r *reactor.Reactor) []string {
	var names []string
	for _, peer := range r.Peers() {
		names = append(names, peer.Settings().Name)
	}
	return names
}

// VALIDATES: a stored configuration that gives one peer the same watchdog
// route twice, once from its group and once from its own block, starts Ze with
// every other peer. The affected peer is not started, an Error line names it
// under the plugin's code, and the rebuild the start runs accepts it too.
// PREVENTS: one bad route stopping the daemon, and the peer running with the
// first copy of the route.
func TestPluginHeldPeerStaysDownAtStart(t *testing.T) {
	var sink bytes.Buffer
	prev := configLogger
	configLogger = func() *slog.Logger {
		return slog.New(slog.NewTextHandler(&sink, &slog.HandlerOptions{Level: slog.LevelError}))
	}
	t.Cleanup(func() { configLogger = prev })

	r, err := CreateReactorFromTree(parsedTree(t, heldPeerConfig(heldPeerRoute)), "", "-", nil, nil, true)
	require.NoError(t, err)
	assert.Equal(t, []string{"healthy"}, runningPeerNames(r))

	require.NoError(t, r.RebuildRunningPeers(), "the rebuild of `ze start` must accept the held peer")
	assert.Equal(t, []string{"healthy"}, runningPeerNames(r))

	logged := sink.String()
	assert.Contains(t, logged, "peer=edge")
	assert.Contains(t, logged, "code=doctor-bgp-watchdog-route-dropped")
	assert.Contains(t, logged, "the update block of bgp peer edge")

	summaries, err := peerSummariesFromTree(parsedTree(t, heldPeerConfig(heldPeerRoute)))
	require.NoError(t, err)
	require.Len(t, summaries.Incomplete, 1, "a commit can correct only a peer this list names")
	assert.Equal(t, "edge", summaries.Incomplete[0].Name)

	infraTree, err := resolveBGPTreeForInfra(parsedTree(t, heldPeerConfig(heldPeerRoute)))
	require.NoError(t, err)
	assert.NotContains(t, infraTree, heldPeersKey)
}

// VALIDATES: applying the corrected configuration to the reactor that started
// without the peer starts it, and the healthy peer keeps its object.
// PREVENTS: a held peer that stays down until Ze restarts (core-design.md,
// Design decisions, 2026-12-01).
func TestPluginHeldPeerStartsWhenCorrected(t *testing.T) {
	r, err := CreateReactorFromTree(parsedTree(t, heldPeerConfig(heldPeerRoute)), "", "-", nil, nil, true)
	require.NoError(t, err)
	require.Len(t, r.Peers(), 1)
	healthy := r.Peers()[0]

	corrected := parsedTree(t, heldPeerConfig(strings.Replace(heldPeerRoute, "192.0.2.0/24", "198.51.100.0/24", 1)))
	running := corrected.ToRunningMap()
	bgpTree, ok := running["bgp"].(map[string]any)
	require.True(t, ok)

	// A commit lends the reactor its complete tree. Without it the reactor
	// reads the bgp block alone and never sees a peer inside a group.
	owner, ok := r.ReactorLifecycleAdapter().(interface {
		BindConfigTransaction(string, map[string]any) func()
	})
	require.True(t, ok)
	release := owner.BindConfigTransaction("tx-corrected-route", running)
	defer release()
	require.NoError(t, r.ReconcilePeersWithJournal(bgpTree, sdk.NewJournal()))

	assert.ElementsMatch(t, []string{"healthy", "edge"}, runningPeerNames(r))
	assert.Contains(t, r.Peers(), healthy)
}

// VALIDATES: the holds read the active configuration, so a deactivated copy of
// the route holds nobody.
// PREVENTS: a peer kept down by a block the operator deactivated.
func TestPluginHeldPeerIgnoresDeactivatedCopy(t *testing.T) {
	tree := parsedTree(t, heldPeerConfig("inactive: "+heldPeerRoute))
	schema, err := config.YANGSchema()
	require.NoError(t, err)
	config.PruneInactive(tree, schema)
	held, err := peersHeldInTree(tree)
	require.NoError(t, err)
	assert.Empty(t, held)
}
