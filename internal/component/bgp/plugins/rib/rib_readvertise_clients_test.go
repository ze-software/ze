// Design: docs/architecture/plugin/rib-storage-design.md -- request bgp rib source readvertise
// Related: rib_source_readvertise.go -- readvertiseClients, readvertiseTo and readvertiseRefusal

package rib

import (
	"net/netip"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/storage"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// resendSecondClient is a client whose owner sorts behind that of resendClient, so
// the command serves it second.
const resendSecondClient = uint64(705)

// connectSecondClient brings resendSecondClient up.
func connectSecondClient(r *RIBManager) {
	r.peerMu.Lock()
	defer r.peerMu.Unlock()
	r.peerUp[resendSecondClient] = true
	r.peerMeta[resendSecondClient] = &peerMetadata{Address: netip.MustParseAddr("192.0.2.72"),
		refreshOwner: resendSecondClient, refreshSession: 45}
}

// TestSourceReadvertiseGoesOnAfterFailure resends two routes to each of two clients.
// The first client refuses them, or its session ends.
//
// VALIDATES: spec-bgp-graceful-restart-rfc-defects AC-28 (d): the second client is
// still sent both routes. The error counts the failed routes, names only the clients
// that failed, and its fix reaches those. A session that ends stops the resend to that
// client alone and is no failure. The next session of the client gets no route from
// this command.
// PREVENTS: one bad client that leaves every later one with an unmarked route, and a
// repair command for a session that is gone.
func TestSourceReadvertiseGoesOnAfterFailure(t *testing.T) {
	toFirst := func(offer *resendOffer) bool { return strings.HasPrefix(offer.receipt, "17") }
	for _, tt := range []struct {
		name   string
		answer func(r *RIBManager, offer *resendOffer, calls int) resendAnswer
		// first is how many routes the first client is offered.
		first        int
		readvertised int
		// problem is empty when the command succeeds.
		problem, fix string
		failed, fine []string // Addresses.
	}{
		{
			name: "the first client refuses",
			answer: func(_ *RIBManager, offer *resendOffer, _ int) resendAnswer {
				return resendAnswer{refused: toFirst(offer)}
			},
			first:   2,
			problem: "Ze could not send 2 long-lived stale routes (ipv4/unicast) again to 1 neighbor",
			fix:     "ze clear bgp rib out 192.0.2.70 family ipv4/unicast",
			failed:  []string{"192.0.2.70"},
			fine:    []string{"192.0.2.72"},
		},
		{
			name: "both clients refuse",
			answer: func(*RIBManager, *resendOffer, int) resendAnswer {
				return resendAnswer{refused: true}
			},
			first:   2,
			problem: "Ze could not send 4 long-lived stale routes (ipv4/unicast) again to 2 neighbors",
			fix:     "ze clear bgp rib out-excluding-owner owner 701 family ipv4/unicast",
			failed:  []string{"192.0.2.70", "192.0.2.72"},
		},
		{
			name: "the engine says that the session ended",
			answer: func(_ *RIBManager, offer *resendOffer, _ int) resendAnswer {
				if toFirst(offer) {
					return resendAnswer{cause: rpc.UpdateRouteFailureTargetRetired}
				}
				return resendAnswer{}
			},
			first:        1,
			readvertised: 2,
		},
		{
			name: "a new session begins between two routes",
			answer: func(r *RIBManager, _ *resendOffer, calls int) resendAnswer {
				if calls == 1 {
					r.peerMu.Lock()
					r.peerMeta[resendClient].refreshSession++
					r.peerMu.Unlock()
				}
				return resendAnswer{}
			},
			first:        1,
			readvertised: 3,
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				r := resendFixture(t)
				connectSecondClient(r)
				resendRow(t, r, resendClient, resendSource, resendConnection, "198.51.100.0/24", 1701)
				resendRow(t, r, resendClient, resendSource, resendConnection, "198.51.101.0/24", 1702)
				resendRow(t, r, resendSecondClient, resendSource, resendConnection, "198.51.100.0/24", 2701)
				resendRow(t, r, resendSecondClient, resendSource, resendConnection, "198.51.101.0/24", 2702)
				calls := 0
				engine := newResendEngine(t, r, func(offer *resendOffer) resendAnswer {
					calls++
					return tt.answer(r, offer, calls)
				})
				status, data, err := readvertiseForTest(r)

				var second []string
				first := 0
				for i := range engine.offers {
					if toFirst(&engine.offers[i]) {
						first++
						continue
					}
					second = append(second, engine.offers[i].receipt)
				}
				require.Equal(t, tt.first, first, "offers to the first client")
				require.ElementsMatch(t, []string{"2701", "2702"}, second, "the second client is offered each route once")
				if tt.problem == "" {
					require.NoError(t, err)
					require.Equal(t, statusDone, status)
					require.Equal(t, map[string]any{jsonKeyPeerOwner: "701", "connection-id": "41", "readvertised": tt.readvertised}, data)
					return
				}
				require.Error(t, err)
				require.Equal(t, statusError, status)
				rendered, parseErr := opererr.FromRendered(err.Error())
				require.NoError(t, parseErr)
				require.Equal(t, tt.problem, rendered.Problem())
				require.Equal(t, tt.fix, rendered.Fix())
				for _, address := range tt.failed {
					require.Contains(t, rendered.Why(), "- "+address+": 2 routes can be left without the LLGR_STALE mark: ")
				}
				for _, address := range tt.fine {
					require.NotContains(t, rendered.Why(), address)
				}
			})
		})
	}
}

// TestSourceReadvertiseToClientThatConnectsDuringMark connects a client while the
// long-lived period of a source begins.
//
// RFC 9494 Section 4.2: "Note that this requirement implies that the routes would
// need to be readvertised in order to disseminate the modified community."
//
// VALIDATES: spec-bgp-graceful-restart-rfc-defects AC-28 (c): a client that connects
// between the commands that mark the routes is sent its copy again, once, as
// long-lived stale. One that connects while readvertise runs is left to its initial
// routes, and is no failure.
// PREVENTS: a new client that keeps a long-lived stale route as a fresh one, and a
// resend that never ends because clients keep connecting.
func TestSourceReadvertiseToClientThatConnectsDuringMark(t *testing.T) {
	t.Run("between the marks", func(t *testing.T) {
		r, _ := sourceLeaseTestRIB(t, true)
		t.Cleanup(r.ribOut.ReleaseAll)
		grSourceCommandRoute(t, r, netip.MustParseAddr("192.0.2.69"), resendSource, resendConnection, 8001, 10, nil)
		grSourceCommandRun(t, r, "retain-routes", resendSource, resendConnection, "on-down", "families", "ipv4/unicast")
		grSourceCommandRun(t, r, "mark-stale", resendSource, resendConnection, "restart-time", "0")
		grSourceCommandRun(t, r, "attach-community", resendSource, resendConnection, "family", "ipv4/unicast", "community", "ffff0006")
		connectSecondClient(r)
		r.peerMu.Lock()
		resendRow(t, r, resendSecondClient, resendSource, resendConnection, "10.0.0.0/8", 2701)
		r.peerMu.Unlock()
		grSourceCommandRun(t, r, "mark-stale", resendSource, resendConnection, "restart-time", "0", "stale-level", "2", "family", "ipv4/unicast")

		engine := newResendEngine(t, r, func(*resendOffer) resendAnswer { return resendAnswer{} })
		_, _, err := readvertiseForTest(r)
		require.NoError(t, err)
		require.Equal(t, []string{"2701"}, engine.receipts())
		require.EqualValues(t, storage.DepreferenceThreshold, engine.offers[0].meta[bgptypes.ReplayStaleLevelMeta])
	})
	t.Run("while readvertise runs", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			r := resendFixture(t)
			resendRow(t, r, resendClient, resendSource, resendConnection, "198.51.100.0/24", 1701)
			resendRow(t, r, resendClient, resendSource, resendConnection, "198.51.101.0/24", 1702)
			calls := 0
			engine := newResendEngine(t, r, func(*resendOffer) resendAnswer {
				calls++
				if calls != 1 {
					return resendAnswer{}
				}
				connectSecondClient(r)
				r.peerMu.Lock()
				resendRow(t, r, resendSecondClient, resendSource, resendConnection, "198.51.100.0/24", 2701)
				r.peerMu.Unlock()
				// Left alone, so the command makes a second pass with the client up.
				return resendAnswer{cause: rpc.UpdateRouteFailureUnsettled}
			})
			_, data, err := readvertiseForTest(r)
			require.NoError(t, err)
			require.Equal(t, map[string]any{jsonKeyPeerOwner: "701", "connection-id": "41", "readvertised": 2}, data)
			require.Len(t, engine.offers, 3, "control: one route needed a second pass")
			require.NotContains(t, engine.receipts(), "2701")
		})
	})
}
