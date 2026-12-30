// Design: docs/architecture/plugin/rib-storage-design.md -- request bgp rib source readvertise
// Related: rib_source_readvertise.go -- the command
// Related: rib_resend_excluding_owner.go -- the operator's resend, whose passes are tested here too

package rib

import (
	"context"
	"net/netip"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/pool"
	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/storage"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/redistevents"
	"github.com/ze-software/ze/internal/core/rib/locrib"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// resendAnswer is what the fake engine does with one offer. The zero value writes it.
type resendAnswer struct {
	left     bool                        // Left to an election.
	cause    rpc.UpdateRouteFailureCause // Left alone, for this cause.
	refused  bool                        // Refused with no cause.
	timedOut bool                        // Written, and a filter did not answer in time.
}

// resendOffer is one offer that the fake engine received.
type resendOffer struct {
	receipt string
	meta    map[string]any
	at      time.Duration
}

// resendEngine answers the bound requests of a resend. NOT safe for concurrent use.
type resendEngine struct {
	t       *testing.T
	started time.Time
	markers []string
	offers  []resendOffer
	answer  func(offer *resendOffer) resendAnswer
}

func newResendEngine(t *testing.T, r *RIBManager, answer func(*resendOffer) resendAnswer) *resendEngine {
	t.Helper()
	engine := &resendEngine{t: t, started: time.Now(), answer: answer}
	setReplayTxSupport(r, true)
	r.replaySendHook = engine.send
	return engine
}

func (e *resendEngine) send(_ context.Context, in rpc.UpdateRouteInput) (*rpc.UpdateRouteOutput, error) {
	if in.PeerMarker != "" {
		e.markers = append(e.markers, in.PeerMarker+" "+in.MarkerFamily)
		return &rpc.UpdateRouteOutput{}, nil
	}
	result := &rpc.ReplayResult{Phase: rpc.ReplayPhaseCancelled, TxID: parseReplayTxID(e.t, in), Destination: in.PeerSelector,
		DestinationSession: in.DestinationSession, Cut: 11, Digest: "aa01"}
	if in.Meta[bgptypes.ReplayActionMeta] != replayControlActionOffer {
		result.StatusOnly = true
		return &rpc.UpdateRouteOutput{ReplayResult: result}, nil
	}
	receipt, _ := in.Meta[bgptypes.SentOwnerMessageMeta].(string)
	e.offers = append(e.offers, resendOffer{receipt: receipt, meta: in.Meta, at: time.Since(e.started)})
	answer := e.answer(&e.offers[len(e.offers)-1])
	switch {
	case answer.left:
		result.LeftToElection = true
		return &rpc.UpdateRouteOutput{ReplayResult: result}, nil
	case answer.cause != rpc.UpdateRouteFailureUnspecified:
		return leftAloneAnswer(answer.cause)
	case answer.refused:
		output := &rpc.UpdateRouteOutput{Failure: "the engine refused the route"}
		err := output.Err()
		return output, err
	}
	result.Phase, result.FinalMessageID = rpc.ReplayPhaseCommitted, 9003
	return &rpc.UpdateRouteOutput{Announced: 1, FilterTimedOut: answer.timedOut, ReplayResult: result}, nil
}

func (e *resendEngine) receipts() []string {
	receipts := make([]string, len(e.offers))
	for i := range e.offers {
		receipts[i] = e.offers[i].receipt
	}
	return receipts
}

const (
	resendSource     = uint64(701)
	resendConnection = uint64(41)
	resendClient     = uint64(702)
	resendOrdinary   = uint64(703)
	resendOther      = uint64(704)
)

// resendFixture is a RIB whose source is down and retained. One client and one
// ordinary neighbor are up.
func resendFixture(t *testing.T) *RIBManager {
	t.Helper()
	family.RegisterTestFamilies()
	r := newTestRIBManager(t)
	r.peerMeta[resendSource] = &peerMetadata{Address: netip.MustParseAddr("192.0.2.69"), ConnectionID: resendConnection}
	r.peerUp[resendClient] = true
	r.peerMeta[resendClient] = &peerMetadata{Address: netip.MustParseAddr("192.0.2.70"), refreshOwner: resendClient, refreshSession: 42}
	r.peerUp[resendOrdinary] = true
	r.peerMeta[resendOrdinary] = &peerMetadata{Address: netip.MustParseAddr("192.0.2.71"), refreshOwner: resendOrdinary,
		refreshSession: 43, refreshOrdinary: true}
	t.Cleanup(func() {
		r.peerMu.Lock()
		r.ribOut.ReleaseAll()
		r.peerMu.Unlock()
	})
	return r
}

// resendRow records that destination was sent prefix from source's connection under
// receipt. A zero source is a route that Ze originates.
func resendRow(t *testing.T, r *RIBManager, destination, source, connection uint64, prefix string, receipt uint64) {
	t.Helper()
	handle, err := pool.RibOut.Intern([]byte{0x40, 1, 1, 0, 0x40, 2, 0, 0x40, 3, 4, 192, 0, 2, 1})
	require.NoError(t, err)
	parsed := netip.MustParsePrefix(prefix)
	fam := family.IPv4Unicast
	row := ribOutEntry{MsgID: receipt, DestinationSession: r.peerMeta[destination].refreshSession, AttrHandle: handle,
		InputKind: ribOutInputSharesSent, InputRail: wireu.PrePolicyRailAnnounce, InputASN4: true}
	if parsed.Addr().Is6() {
		fam = family.IPv6Unicast
		row.NextHop = "2001:db8::1"
	}
	if source == 0 {
		row.LocalOrigin = true
	} else {
		row.SourcePeer, row.SourceOwner, row.SourceConnectionID, row.SourceMessageID = "192.0.2.69", source, connection, receipt
	}
	r.ribOut.Set(destination, fam, ribOutKey{Prefix: parsed}, row)
}

func readvertiseForTest(r *RIBManager) (string, any, error) {
	return r.handleCommand(cmdRIBSourceReadvertise, "*", []string{"owner", "701", "connection", "41", "family", "ipv4/unicast"})
}

// TestResendGoesOnAfterRouteLeftToElection sends the routes of one ended connection
// again. The engine leaves the first one to an election.
//
// RFC 4271 Section 9.2: "A BGP speaker SHOULD NOT advertise a given feasible BGP
// route from its Adj-RIB-Out if it would produce an UPDATE message containing the
// same BGP route as was previously advertised."
//
// VALIDATES: spec-bgp-graceful-restart-rfc-defects AC-27 (h) and AC-28 (b), (d): the
// command offers each route of the connection once, with the permission and with no
// marker, and no route of another source or connection, of Ze, or toward an ordinary
// neighbor. A route left to an election is settled. A refused one fails alone, and
// the error names the client. A refresh never gives the permission.
// PREVENTS: a first route left to an election that stops the resend of the others.
func TestResendGoesOnAfterRouteLeftToElection(t *testing.T) {
	rows := func(t *testing.T) *RIBManager {
		r := resendFixture(t)
		resendRow(t, r, resendClient, resendSource, resendConnection, "198.51.100.0/24", 1701)
		resendRow(t, r, resendClient, resendSource, resendConnection, "198.51.101.0/24", 1702)
		resendRow(t, r, resendClient, resendSource, resendConnection+1, "198.51.102.0/24", 1703)
		resendRow(t, r, resendClient, resendOther, 51, "198.51.103.0/24", 1704)
		resendRow(t, r, resendClient, 0, 0, "198.51.104.0/24", 1705)
		resendRow(t, r, resendOrdinary, resendSource, resendConnection, "198.51.100.0/24", 1706)
		return r
	}
	t.Run("left to an election", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			r := rows(t)
			calls := 0
			engine := newResendEngine(t, r, func(*resendOffer) resendAnswer {
				calls++
				return resendAnswer{left: calls == 1}
			})
			status, data, err := readvertiseForTest(r)
			require.NoError(t, err)
			require.Equal(t, statusDone, status)
			require.Equal(t, map[string]any{jsonKeyPeerOwner: "701", "connection-id": "41", "readvertised": 2}, data)
			require.ElementsMatch(t, []string{"1701", "1702"}, engine.receipts(), "each route of the connection once")
			require.Empty(t, engine.markers, "the resend is no refresh")
			for _, offer := range engine.offers {
				require.Equal(t, true, offer.meta[bgptypes.ReplayLeaveToElectionMeta])
			}
		})
	})
	t.Run("one refused", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			r := rows(t)
			calls := 0
			engine := newResendEngine(t, r, func(*resendOffer) resendAnswer {
				calls++
				return resendAnswer{refused: calls == 1}
			})
			status, _, err := readvertiseForTest(r)
			require.Equal(t, statusError, status)
			require.Error(t, err)
			rendered, parseErr := opererr.FromRendered(err.Error())
			require.NoError(t, parseErr)
			require.Equal(t, "Ze could not send 1 long-lived stale route (ipv4/unicast) again to 1 neighbor", rendered.Problem())
			require.Contains(t, rendered.Why(), "- 192.0.2.70: 1 route can be left without the LLGR_STALE mark: ")
			require.Contains(t, rendered.Why(), "the engine refused the route")
			require.ElementsMatch(t, []string{"1701", "1702"}, engine.receipts(), "the other route is still sent")
		})
	})
	t.Run("overtaken", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			r := rows(t)
			calls := 0
			engine := newResendEngine(t, r, func(*resendOffer) resendAnswer {
				calls++
				if calls == 1 {
					return resendAnswer{cause: rpc.UpdateRouteFailureUnsettled}
				}
				return resendAnswer{}
			})
			_, _, err := readvertiseForTest(r)
			require.NoError(t, err)
			receipts := engine.receipts()
			require.Len(t, receipts, 3)
			require.Equal(t, receipts[0], receipts[2], "after the other route had its turn")
			require.Equal(t, ownerExcludedRetryDelay, engine.offers[2].at)
		})
	})
	t.Run("a refresh gives no permission", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			r := rows(t)
			delete(r.peerUp, resendOrdinary)
			engine := newResendEngine(t, r, func(*resendOffer) resendAnswer { return resendAnswer{} })
			_, _, err := r.handleCommand(ownerExcludedResendCommand, "*", []string{"owner", "701", "family", "ipv4/unicast"})
			require.NoError(t, err)
			require.Len(t, engine.offers, 5, "the whole family")
			for _, offer := range engine.offers {
				require.NotContains(t, offer.meta, bgptypes.ReplayLeaveToElectionMeta)
			}
		})
	})
}

// TestSourceReadvertiseStatesHighestLevel resends a copy that was recorded after the
// stale mark, so its row still reads level 0.
//
// RFC 9494 Section 4.3: "The route SHOULD NOT be advertised to any neighbor from
// which the Long-Lived Graceful Restart Capability has not been received."
//
// VALIDATES: the offer states level 2 when the stored route has it, and when the
// route was received with LLGR_STALE.
// PREVENTS: a long-lived stale route that export policy judges as a fresh one.
func TestSourceReadvertiseStatesHighestLevel(t *testing.T) {
	for name, mark := range map[string]func(*storage.RouteEntry){
		"the stored route is long-lived stale": func(entry *storage.RouteEntry) { entry.StaleLevel = storage.DepreferenceThreshold },
		"received with LLGR_STALE":             func(entry *storage.RouteEntry) { entry.ReceivedLLGRStale = true },
	} {
		t.Run(name, func(t *testing.T) {
			r, _ := sourceLeaseTestRIB(t, true)
			t.Cleanup(r.ribOut.ReleaseAll)
			grSourceCommandRoute(t, r, netip.MustParseAddr("192.0.2.69"), resendSource, resendConnection, 8001, 10, nil)
			r.peerMu.Lock()
			r.bgpPeers[resendSource].ModifyFamilyAll(family.IPv4Unicast, mark)
			r.peerUp[resendClient] = true
			r.peerMeta[resendClient] = &peerMetadata{Address: netip.MustParseAddr("192.0.2.70"), refreshOwner: resendClient, refreshSession: 42}
			resendRow(t, r, resendClient, resendSource, resendConnection, "10.0.0.0/8", 9001)
			r.peerMu.Unlock()
			engine := newResendEngine(t, r, func(*resendOffer) resendAnswer { return resendAnswer{} })
			_, _, err := readvertiseForTest(r)
			require.NoError(t, err)
			require.Len(t, engine.offers, 1)
			require.EqualValues(t, storage.DepreferenceThreshold, engine.offers[0].meta[bgptypes.ReplayStaleLevelMeta])
		})
	}
}

// TestLongLivedMarkPublishesOneChangePerRoute runs the three commands that bgp-gr sends
// before readvertise, for two routes that Ze selected.
//
// VALIDATES: spec-bgp-graceful-restart-rfc-defects AC-28 (a) and A-23: each route gets
// one new selected revision, and each revision is one offer to an ordinary neighbor.
// So the marks reach such a neighbor once, and readvertise passes over it.
// PREVENTS: a stale route that an ordinary neighbor is sent twice, or never.
func TestLongLivedMarkPublishesOneChangePerRoute(t *testing.T) {
	r, _ := sourceLeaseTestRIB(t, true)
	// The next hop of grSourceCommandRoute is on a connected network.
	r.locRIB.Load().Insert(family.IPv4Unicast, netip.MustParsePrefix("192.0.2.1/32"), locrib.Path{
		Source: redistevents.RegisterProtocol("connected"), Interface: "long-lived-mark0",
	})
	address := netip.MustParseAddr("192.0.2.69")
	prefixes := []byte{10, 11}
	for _, prefix := range prefixes {
		grSourceCommandRoute(t, r, address, resendSource, resendConnection, 31, prefix, nil)
		r.bgpPeers[resendSource].ModifyFamilyAll(family.IPv4Unicast, func(entry *storage.RouteEntry) {
			entry.AttrFingerprint = 0x5eed // A received UPDATE always has one, and the fixture gives none.
		})
		_, changed := r.checkBestPathChange(family.IPv4Unicast, []byte{8, prefix}, false, nil)
		require.True(t, changed, "control: the route is selected")
	}
	grSourceCommandRun(t, r, "retain-routes", resendSource, resendConnection, "on-down", "families", "ipv4/unicast")
	grSourceCommandRun(t, r, "mark-stale", resendSource, resendConnection, "restart-time", "0")
	revisions := func() map[advertiseKey]uint64 {
		r.advertise.mu.Lock()
		defer r.advertise.mu.Unlock()
		require.NoError(t, r.advertise.failure)
		current := make(map[advertiseKey]uint64, len(r.advertise.current))
		for key, route := range r.advertise.current {
			current[key] = route.revision
		}
		return current
	}
	before := revisions()
	require.Len(t, before, len(prefixes))
	r.advertise.mu.Lock()
	clock := r.advertise.revision
	r.advertise.mu.Unlock()

	grSourceCommandRun(t, r, "delete-with-community", resendSource, resendConnection, "family", "ipv4/unicast", "community", "ffff0007")
	grSourceCommandRun(t, r, "attach-community", resendSource, resendConnection, "family", "ipv4/unicast", "community", "ffff0006")
	grSourceCommandRun(t, r, "mark-stale", resendSource, resendConnection, "restart-time", "0", "stale-level", "2", "family", "ipv4/unicast")

	after := revisions()
	require.Len(t, after, len(prefixes))
	for key, revision := range before {
		require.Greater(t, after[key], revision, "%s was published again", key.prefix)
	}
	r.advertise.mu.Lock()
	defer r.advertise.mu.Unlock()
	require.Equal(t, clock+uint64(len(prefixes)), r.advertise.revision, "one change for each route")
}

// TestExcludingOwnerResendRetriesOwedPrefix resends a family of three routes while an
// election owes the one that is offered first.
//
// RFC 7313 Section 4: "After the speaker completes the re-advertisement of the
// entire Adj-RIB-Out to the peer, it MUST send an EoRR message."
// RFC requirement: RFC7313-4-2 positive -- one EoRR follows once the owed route was sent too.
// RFC requirement: RFC7313-4-2 negative -- no EoRR leaves while a route of the family was not sent again.
//
// VALIDATES: spec-bgp-graceful-restart-rfc-defects AC-27 (z): the other routes are
// sent at once, and the owed one is offered again each second between the same
// markers. The command never answers postponed.
// PREVENTS: one owed prefix that holds back every later route of the family.
func TestExcludingOwnerResendRetriesOwedPrefix(t *testing.T) {
	for _, tt := range []struct {
		name    string
		decided time.Duration
	}{
		{"the election decides", 3 * time.Second},
		{"the election never decides", time.Hour},
	} {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				r := resendFixture(t)
				delete(r.peerUp, resendOrdinary)
				for i, prefix := range []string{"198.51.100.0/24", "198.51.101.0/24", "198.51.102.0/24"} {
					resendRow(t, r, resendClient, 0, 0, prefix, uint64(1701+i))
				}
				owed := ""
				engine := newResendEngine(t, r, func(offer *resendOffer) resendAnswer {
					if owed == "" {
						owed = offer.receipt
					}
					if offer.receipt == owed && offer.at < tt.decided {
						return resendAnswer{cause: rpc.UpdateRouteFailureUnsettled}
					}
					return resendAnswer{}
				})
				status, data, err := r.handleCommand(ownerExcludedResendCommand, "*", []string{"owner", "701", "family", "ipv4/unicast"})
				elapsed := time.Since(engine.started)

				others := make(map[string]int)
				for _, offer := range engine.offers {
					if offer.receipt != owed {
						others[offer.receipt]++
						require.Zero(t, offer.at, "the other routes do not wait for the election")
					}
				}
				require.Len(t, others, 2)
				for receipt, offers := range others {
					require.Equal(t, 1, offers, "route %s was sent once", receipt)
				}
				if tt.decided < rpc.CancellableRequestTimeout {
					require.NoError(t, err)
					require.Equal(t, statusDone, status)
					require.Equal(t, tt.decided, elapsed)
					require.Equal(t, []string{"borr ipv4/unicast", "eorr ipv4/unicast"}, engine.markers)
					return
				}
				require.Equal(t, statusError, status)
				require.Equal(t, rpc.CancellableRequestTimeout, elapsed)
				require.Equal(t, map[string]any{"refreshed-destinations": 0, "refused-destinations": 1}, data)
				require.ErrorContains(t, err, "192.0.2.70")
				require.NotContains(t, err.Error(), "postponed")
				require.Equal(t, []string{"borr ipv4/unicast"}, engine.markers, "no EoRR")
			})
		})
	}
}

// TestExcludingOwnerResendGoesOnAfterFailure resends two families. The first route of
// the first family is refused, or its filter does not answer in time.
//
// RFC 7313 Section 4: "After the speaker completes the re-advertisement of the
// entire Adj-RIB-Out to the peer, it MUST send an EoRR message."
// RFC requirement: RFC7313-4-2 negative -- a family with a route that was not sent again gets no EoRR.
//
// VALIDATES: spec-bgp-graceful-restart-rfc-defects D23 and D22: the later routes and
// the other family are still sent, and that family gets its EoRR. After the timeout
// the later offers of that family alone ask no plugin's filter.
// PREVENTS: one bad route that costs every later neighbor and family its refresh.
func TestExcludingOwnerResendGoesOnAfterFailure(t *testing.T) {
	resend := func(t *testing.T, first resendAnswer) (*resendEngine, error) {
		r := resendFixture(t)
		delete(r.peerUp, resendOrdinary)
		resendRow(t, r, resendClient, 0, 0, "198.51.100.0/24", 1701)
		resendRow(t, r, resendClient, 0, 0, "198.51.101.0/24", 1702)
		resendRow(t, r, resendClient, 0, 0, "2001:db8:1::/48", 1703)
		calls := 0
		engine := newResendEngine(t, r, func(*resendOffer) resendAnswer {
			calls++
			if calls == 1 {
				return first
			}
			return resendAnswer{}
		})
		_, _, err := r.handleCommand(ownerExcludedResendCommand, "*", []string{"owner", "701"})
		require.ElementsMatch(t, []string{"1701", "1702", "1703"}, engine.receipts())
		return engine, err
	}
	t.Run("a refused route", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			engine, err := resend(t, resendAnswer{refused: true})
			require.ErrorContains(t, err, "failed for 1 destination ")
			require.ErrorContains(t, err, "192.0.2.70 (ipv4/unicast)")
			require.Equal(t, []string{"borr ipv4/unicast", "borr ipv6/unicast", "eorr ipv6/unicast"}, engine.markers)
		})
	})
	t.Run("a filter that hangs", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			engine, err := resend(t, resendAnswer{timedOut: true})
			require.NoError(t, err)
			require.NotContains(t, engine.offers[0].meta, bgptypes.SkipPluginFiltersMeta)
			require.Equal(t, true, engine.offers[1].meta[bgptypes.SkipPluginFiltersMeta])
			require.NotContains(t, engine.offers[2].meta, bgptypes.SkipPluginFiltersMeta, "another family waits once itself")
		})
	})
}

// excludingOwnerFailure runs the operator's resend of every family toward one client
// and answers its error. rows are the prefixes that the client holds.
func excludingOwnerFailure(t *testing.T, rows []string, answer func(*resendOffer) resendAnswer) (*resendEngine, *opererr.Error) {
	t.Helper()
	r := resendFixture(t)
	delete(r.peerUp, resendOrdinary)
	for i, prefix := range rows {
		resendRow(t, r, resendClient, 0, 0, prefix, uint64(1701+i))
	}
	engine := newResendEngine(t, r, answer)
	status, _, err := r.handleCommand(ownerExcludedResendCommand, "*", []string{"owner", "701"})
	require.Error(t, err)
	require.Equal(t, statusError, status)
	rendered, parseErr := opererr.FromRendered(err.Error())
	require.NoError(t, parseErr)
	return engine, rendered
}

// TestExcludingOwnerErrorNamesOneRoute runs out of time while five routes are not sent.
//
// VALIDATES: the error names the first route that did not settle and counts the
// others. The routes that the command never came to are counted apart.
// PREVENTS: an error with one prefix for each route of a full table, and a route that
// was never offered reported as overtaken.
func TestExcludingOwnerErrorNamesOneRoute(t *testing.T) {
	rows := []string{"198.51.100.0/24", "198.51.101.0/24", "198.51.102.0/24", "198.51.103.0/24", "198.51.104.0/24"}
	t.Run("every route is overtaken", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			_, rendered := excludingOwnerFailure(t, rows, func(*resendOffer) resendAnswer {
				return resendAnswer{cause: rpc.UpdateRouteFailureUnsettled}
			})
			require.Contains(t, rendered.Why(), "overtaken row 198.51.")
			require.Contains(t, rendered.Why(), " and 4 others for 192.0.2.70 ipv4/unicast did not settle")
			require.Equal(t, 1, strings.Count(rendered.Why(), "198.51."), "one route is named")
			require.NotContains(t, rendered.Why(), "never offered")
		})
	})
	t.Run("the time ends in the first pass", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			first, second := "", ""
			engine, rendered := excludingOwnerFailure(t, rows, func(offer *resendOffer) resendAnswer {
				if first == "" {
					first = offer.receipt
				}
				if offer.receipt == first {
					return resendAnswer{cause: rpc.UpdateRouteFailureUnsettled}
				}
				if second == "" {
					second = offer.receipt
					time.Sleep(rpc.CancellableRequestTimeout + time.Second)
				}
				return resendAnswer{}
			})
			offered := make(map[string]bool)
			for _, receipt := range engine.receipts() {
				offered[receipt] = true
			}
			require.Len(t, offered, 2, "control: three routes were never offered")
			require.Contains(t, rendered.Why(), "overtaken row 198.51.")
			require.Equal(t, 1, strings.Count(rendered.Why(), "198.51."), "one route is named")
			require.Contains(t, rendered.Why(), "the command never offered 3 held routes of this family")
		})
	})
}

// TestPlainResendErrorCountsUnsettledRoutes runs out of time in the retry of four
// routes, toward an engine without replay transactions. The first route of the retry is
// sent, the second is left alone, and the third takes the rest of the time.
//
// VALIDATES: the error counts the three routes that did not settle.
// PREVENTS: a route that was sent reported as one that was not.
func TestPlainResendErrorCountsUnsettledRoutes(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := resendFixture(t)
		delete(r.peerUp, resendOrdinary)
		setReplayTxSupport(r, false)
		// One receipt, so the four routes are one group.
		for _, prefix := range []string{"198.51.100.0/24", "198.51.101.0/24", "198.51.102.0/24", "198.51.103.0/24"} {
			resendRow(t, r, resendClient, 0, 0, prefix, 1701)
		}
		offers := 0
		r.replaySendHook = func(_ context.Context, in rpc.UpdateRouteInput) (*rpc.UpdateRouteOutput, error) {
			if in.PeerMarker != "" {
				return &rpc.UpdateRouteOutput{}, nil
			}
			offers++
			switch offers {
			case 1, 3: // The whole group, and the second route of the retry.
				return leftAloneAnswer(rpc.UpdateRouteFailureUnsettled)
			case 4:
				time.Sleep(rpc.CancellableRequestTimeout)
				return nil, context.DeadlineExceeded
			}
			return &rpc.UpdateRouteOutput{Announced: 1}, nil
		}
		_, _, err := r.handleCommand(ownerExcludedResendCommand, "*", []string{"owner", "701", "family", "ipv4/unicast"})
		require.Error(t, err)
		require.Equal(t, 4, offers, "control: the last route of the retry was never offered")
		rendered, parseErr := opererr.FromRendered(err.Error())
		require.NoError(t, parseErr)
		require.Contains(t, rendered.Why(), "overtaken row 198.51.")
		require.Contains(t, rendered.Why(), " and 2 others for 192.0.2.70 ipv4/unicast did not settle")
	})
}

// TestExcludingOwnerErrorRepairsOneNeighbor fails two families of one neighbor.
//
// VALIDATES: the fix names that neighbor alone.
// PREVENTS: a second resend to every neighbor because of one.
func TestExcludingOwnerErrorRepairsOneNeighbor(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, rendered := excludingOwnerFailure(t, []string{"198.51.100.0/24", "2001:db8:1::/48"},
			func(*resendOffer) resendAnswer { return resendAnswer{refused: true} })
		require.Contains(t, rendered.Problem(), "failed for 1 destination ")
		require.Len(t, strings.Split(rendered.Why(), "\n"), 2, "one line for each family")
		require.Equal(t, "ze clear bgp rib out 192.0.2.70", rendered.Fix())
	})
}

// TestExcludingOwnerSessionEndsAfterFailure refuses the first route, and then the
// session of the neighbor ends.
//
// VALIDATES: the error says that the session ended, for each family of the neighbor.
// Its next session gets the routes again, so nothing is left to repair.
// PREVENTS: a repair command for a session that is gone.
func TestExcludingOwnerSessionEndsAfterFailure(t *testing.T) {
	for name, rows := range map[string][]string{
		"in the same family": {"198.51.100.0/24", "198.51.101.0/24"},
		"in the next family": {"198.51.100.0/24", "2001:db8:1::/48"},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				calls := 0
				_, rendered := excludingOwnerFailure(t, rows, func(*resendOffer) resendAnswer {
					calls++
					if calls == 1 {
						return resendAnswer{refused: true}
					}
					return resendAnswer{cause: rpc.UpdateRouteFailureTargetRetired}
				})
				require.Equal(t, 2, calls, "control: the session ended after the refusal")
				for line := range strings.SplitSeq(rendered.Why(), "\n") {
					require.Contains(t, line, "the captured session ended")
				}
				require.Equal(t, "ze show bgp peer | limit ip 192.0.2.70", rendered.Fix())
			})
		})
	}
}
