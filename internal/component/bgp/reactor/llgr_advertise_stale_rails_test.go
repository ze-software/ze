// Design: docs/architecture/core-design.md -- Policy Filter Chain, the export step
// RFC: standards/rfc/short/rfc9494.md -- Section 4.6, the neighbors a stale route may reach
// Related: filter_session_facts_test.go -- the session facts each chain hands to a filter
// Related: stale_export_change_test.go -- staleChangeFixture, the stale readvertise rail

package reactor

import (
	"net/netip"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"

	routepolicy "github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestAdvertiseLLGRStaleOnEveryRail checks that the live forward, the route
// server, the stale readvertise and the policy dry run tell the filters of an
// export chain the destination's configured name and group, the two facts
// bgp-gr's llgr-egress finds a peer's advertise-llgr-stale by. A member of a
// listen range has no configuration of its own, so its group is all the filter
// can find it by. Despite its name, the test does not drive the stored-route
// relay, the replay of a held advertisement or the recovery election.
//
// Method: one plugin member that declares both facts, and the fields each rail
// sent it.
//
// VALIDATES: spec-bgp-graceful-restart-rfc-defects-2-llgr-egress AC-17, AC-18, the
// reactor's half.
// PREVENTS: one rail withdrawing a stale route from a neighbor the operator let
// have it, because that rail handed the filter no name.
func TestAdvertiseLLGRStaleOnEveryRail(t *testing.T) {
	const peerName, groupName = "dyn-192.0.2.53", "core-range"
	want := []string{`{"peer-name":"` + peerName + `","peer-group":"` + groupName + `"}`}
	reads := []string{"peer-name", "peer-group"}
	newTransport := func() *answerTransport {
		return &answerTransport{reads: reads, answer: func(rpc.FilterUpdateInput) rpc.FilterUpdateOutput {
			return rpc.FilterUpdateOutput{Action: rpc.FilterAccept}
		}}
	}
	sentFields := func(transport *answerTransport) []string {
		transport.mu.Lock()
		defer transport.mu.Unlock()
		var fields []string
		for i := range transport.sent {
			fields = append(fields, string(transport.sent[i].Fields))
		}
		return fields
	}

	for name, rs := range map[string]bool{"live forward": false, "route server": true} {
		t.Run(name, func(t *testing.T) {
			transport := newTransport()
			dest := a2Dest(t, "192.0.2.53", 65053, netip.Addr{}, false)
			dest.settings.Name, dest.settings.GroupName = peerName, groupName
			attrs := []byte{0x40, 0x01, 0x01, 0x00, 0x40, 0x02, 0x00, 0x40, 0x03, 0x04, 192, 0, 2, 254}
			a2ForwardWith(t, rs, func(r *Reactor, _ *forwardSourceInfo) {
				r.filterTransportSeam = transport
				r.orderedEgressSteps = buildOrderedEgressSteps()
				dest.settings.ExportPolicy = answerPolicy(t, routepolicy.FinalAccept, exportLibraryFilter)
				dest.refreshForwardFacts()
			}, buildUpdatePayload(attrs, a2InlinePrefix), dest)
			require.Equal(t, want, sentFields(transport))
		})
	}

	t.Run("stale readvertise", func(t *testing.T) {
		f := newStaleChangeFixture(t, false)
		f.transport.reads = reads
		f.peer.settings.Name, f.peer.settings.GroupName = peerName, groupName
		f.peer.refreshForwardFacts()
		f.batch.SentOwnerMessage = f.seedOwner(t)

		var mu sync.Mutex
		var fields []string
		f.respond = func(input rpc.FilterUpdateInput) (rpc.FilterUpdateOutput, bool) {
			mu.Lock()
			defer mu.Unlock()
			fields = append(fields, string(input.Fields))
			return rpc.FilterUpdateOutput{Action: rpc.FilterAccept}, true
		}
		sent, err := f.a.sendStaleReadvertise(t.Context(), announceTarget{peer: f.peer, session: f.peer.session},
			&f.batch, netip.MustParseAddr("10.0.0.1"), false, f.peer.negotiated.Load())
		require.NoError(t, err)
		require.Equal(t, 1, sent)
		mu.Lock()
		defer mu.Unlock()
		require.Equal(t, want, fields)
	})

	t.Run("dry run", func(t *testing.T) {
		transport := newTransport()
		r := New(&Config{})
		r.filterTransportSeam = transport
		settings := NewPeerSettings(mustParseAddr("192.0.2.53"), 65000, 65000, 0x01010101)
		settings.Name, settings.GroupName = peerName, groupName
		settings.ExportPolicy = answerPolicy(t, routepolicy.FinalAccept, exportLibraryFilter)
		r.peers[settings.PeerKey()] = NewPeer(settings)
		result, err := (&reactorAPIAdapter{r: r}).PolicyDryRun(r.peers[settings.PeerKey()].sourceOwner,
			directionExport, "", libraryTestBody(100), true, "")
		require.NoError(t, err)
		require.Equal(t, dryRunActionAccept, result.Action, "trace %+v", result.Trace)
		require.Equal(t, want, sentFields(transport))
	})
}
