// Design: docs/architecture/plugin/rib-storage-design.md -- the command that repairs a refresh, in the network instance of its peer.
// Related: rib_refresh_offers.go -- refreshFailure.repair, logRefreshFailure, logStillWithdrawn
// Related: rib_resend_excluding_owner.go -- buildFailureError
// Related: rib_source_readvertise.go -- readvertiseRefusal
package rib

import (
	"context"
	"errors"
	"net/netip"
	"testing"
	"testing/synctest"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestRefreshRepairNamesTheInstance fails refreshes in the default network instance and
// in the instance red, on every path that names the command to repeat.
//
// VALIDATES: a peer of red gets the command with `network instance red` after the verb,
// and a peer of the default instance gets the command without it.
// PREVENTS: `ze clear bgp rib out 192.0.2.71 ...` for a peer of red. Ze refuses it, or
// sends the routes of the peer that has this address in the default instance.
// Break: in writeInstance (internal/component/bgp/reset_command.go), return at once. For
// one path alone, give it "" in place of its network instance.
func TestRefreshRepairNamesTheInstance(t *testing.T) {
	for _, tt := range []struct{ name, instance, clear string }{
		{"default instance", "", "ze clear bgp rib "},
		{"instance red", "red", "ze clear network instance red bgp rib "},
	} {
		t.Run(tt.name, func(t *testing.T) {
			again := tt.clear + "out " + postponedTestPeer + " family ipv4/unicast"
			logged := `fix="` + again + `"`

			t.Run("answer of the command", func(t *testing.T) {
				e := unsettledRefreshRIB(t, false)
				e.rib.networkInstance = tt.instance
				e.verdict = verdictFor(unsettledSecond, offerUnanswered)
				_, _, err := e.rib.handleCommand("clear bgp rib out", "*", []string{postponedTestPeer, "family", "ipv4/unicast"})
				require.Error(t, err)
				rendered, notOne := opererr.FromRendered(err.Error())
				require.NoError(t, notOne)
				require.Equal(t, again, rendered.Fix())
			})
			t.Run("log of an answered ROUTE-REFRESH", func(t *testing.T) {
				log := captureRIBLog(t)
				e := unsettledRefreshRIB(t, false)
				e.rib.networkInstance = tt.instance
				e.verdict = verdictFor(unsettledSecond, offerUnanswered)
				e.refresh(false)
				require.Contains(t, log.String(), logged)
			})
			t.Run("log of routes that stay withdrawn", func(t *testing.T) {
				log := captureRIBLog(t)
				offers := &refreshOffers{}
				offers.noteStillWithdrawn(1, errReplayTransactionsUnsupported)
				offers.logStillWithdrawn(tt.instance, replayDestination{peer: netip.MustParseAddr(postponedTestPeer)}, family.IPv4Unicast)
				require.Contains(t, log.String(), logged)
			})
			t.Run("refresh by the worker of a peer", func(t *testing.T) {
				log := captureRIBLogs(t)
				synctest.Test(t, func(t *testing.T) {
					last := uint64(3200)
					e := reloadedRoute(t, true, &last)
					e.applyConfigured()
					e.rib.networkInstance = tt.instance
					e.rib.selectedDispatch.mu.Lock()
					e.rib.selectedDispatch.networkInstance = tt.instance
					e.rib.selectedDispatch.mu.Unlock()
					command, cancel := context.WithTimeout(t.Context(), rpc.CancellableRequestTimeout)
					defer cancel()
					_, err := e.rib.refreshSelected(command, boundFamilyRequest{peer: sentEventPeer, owner: sentEventOwner,
						session: sentEventSession, family: family.IPv4Unicast})
					require.ErrorIs(t, err, errSentRoutesUnrecorded)
					rendered, notOne := opererr.FromRendered(err.Error())
					require.NoError(t, notOne)
					want := tt.clear + "out " + sentEventPeer.String() + " family ipv4/unicast"
					require.Equal(t, want, rendered.Fix())
					synctest.Wait() // The worker answers the command first, and then writes its log line.
					require.Contains(t, log.String(), `"fix":"`+want+`"`)
				})
			})
			t.Run("command that leaves one owner out", func(t *testing.T) {
				r := &RIBManager{networkInstance: tt.instance}
				request := &ownerExcludedResend{owner: 701, family: family.IPv4Unicast}
				first := excludedDestinationFailure{owner: 703, peer: netip.MustParseAddr(postponedTestPeer),
					family: family.IPv4Unicast, cause: errBoRRHeldForSentRoutes}
				failed := request.buildFailureError(r, []excludedDestinationFailure{first})
				require.Equal(t, again, failed.refusal.Fix())
				require.Contains(t, failed.refusal.Why(), "; "+again+" waits for those routes")

				second := first
				second.owner, second.peer = 704, netip.MustParseAddr("192.0.2.72")
				failed = request.buildFailureError(r, []excludedDestinationFailure{first, second})
				require.Equal(t, tt.clear+"out-excluding-owner owner 701 family ipv4/unicast", failed.refusal.Fix())
			})
			t.Run("long-lived stale routes", func(t *testing.T) {
				client := readvertiseClient{target: replayDestination{peer: netip.MustParseAddr(postponedTestPeer)},
					failed: 1, cause: errors.New("the engine refused the route")}
				for clients, want := range map[int]string{
					1: again,
					2: tt.clear + "out-excluding-owner owner 701 family ipv4/unicast",
				} {
					refused := make([]readvertiseClient, clients)
					for i := range refused {
						refused[i] = client
					}
					err := readvertiseRefusal(tt.instance, ribPhysicalSource{owner: 701}, family.IPv4Unicast, refused)
					refusal, isOperator := errors.AsType[*opererr.Error](err)
					require.True(t, isOperator)
					require.Equal(t, want, refusal.Fix())
				}
			})
		})
	}
}
