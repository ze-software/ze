// Design: docs/architecture/core-design.md -- final-only export policy reconciliation.
package reactor

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/netip"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/filterapi"
	"github.com/ze-software/ze/internal/component/bgp/policychain"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/component/plugin"
	routepolicy "github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/bgp/wire"
	"github.com/ze-software/ze/internal/core/selector"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// exportPolicySwap is the copier a reload's export policy change delivers.
func exportPolicySwap(dst, src *PeerSettings) { dst.ExportPolicy = src.ExportPolicy }

// staleChangeFixture is one established destination whose export chain holds the
// opted-in "stale" member, under a judge that accepts "stale" and "passes",
// answers what answers names, and rejects every other member, recording the
// order it was asked in.
type staleChangeFixture struct {
	a         *reactorAPIAdapter
	peer      *Peer
	conn      *recordingConn
	transport *writerBoundaryTransport
	batch     bgptypes.NLRIBatch
	answers   map[string]rpc.FilterUpdateOutput
	// respond, when set, answers a call it names, ahead of answers.
	respond func(rpc.FilterUpdateInput) (rpc.FilterUpdateOutput, bool)
	callMu  sync.Mutex
	calls   []string
}

func newStaleChangeFixture(t *testing.T, typed bool, fields ...string) *staleChangeFixture {
	t.Helper()
	f := &staleChangeFixture{}
	judge := func(input rpc.FilterUpdateInput) (*rpc.FilterUpdateOutput, error) {
		f.callMu.Lock()
		f.calls = append(f.calls, input.Filter)
		f.callMu.Unlock()
		if f.respond != nil {
			if answer, named := f.respond(input); named {
				return &answer, nil
			}
		}
		if answer, named := f.answers[input.Filter]; named {
			return &answer, nil
		}
		if input.Filter == "stale" || input.Filter == "passes" {
			return &rpc.FilterUpdateOutput{Action: rpc.FilterAccept}, nil
		}
		return &rpc.FilterUpdateOutput{Action: rpc.FilterReject}, nil
	}
	reads, sets := []string{"prefix"}, []string{"as-path"}
	if len(fields) != 0 {
		reads, sets = append([]string{rpc.FilterFieldRaw}, fields...), fields
	}
	transport := &writerBoundaryTransport{answerTransport: &answerTransport{
		reads: reads, sets: sets}, conn: errorVerdictConnection(t, typed, judge)}
	f.transport = transport
	r := &Reactor{attrModHandlers: attrModHandlersWithDefaults(), filterTransportSeam: transport}
	f.peer, f.conn = writerBoundaryPeer(t, r)
	// peer_session_factory.go sets this on every session a Peer runs.
	f.peer.session.aigpPeer = f.peer
	f.peer.settings.ExportPolicy = answerPolicyAt(t, "bgp export", routepolicy.FinalAccept, "stale")
	f.batch = staleReadvertiseBatch(t)
	f.a = &reactorAPIAdapter{r: r}
	return f
}

// seedOwner writes the route past the export gate, as the original send did, and
// answers the exact receipt the RIB would hold for it.
func (f *staleChangeFixture) seedOwner(t *testing.T) uint64 {
	t.Helper()
	facts := announceFactsFor(f.peer, f.batch.Family, netip.MustParseAddr("10.0.0.1"), false, f.peer.negotiated.Load())
	seed, err := f.a.buildBatchAnnounceUpdate(make([]byte, 4096), make([]byte, 4096), &f.batch, facts)
	if err != nil {
		t.Fatal(err)
	}
	gate := f.peer.session.egressRouteFilter
	// The gate that passed the route read the chain current at that send.
	f.peer.session.egressRouteFilter = func([]byte) (bool, []byte, [][]byte) {
		f.peer.session.gateGeneration = f.peer.exportGeneration.Load()
		return false, nil, nil
	}
	if err := f.peer.session.SendUpdate(seed); err != nil {
		t.Fatal(err)
	}
	f.peer.session.egressRouteFilter = gate
	owner := f.peer.session.sentReceipt.MessageID()
	if owner == 0 {
		t.Fatal("seed write produced no ownership receipt")
	}
	return owner
}

// TestExportPolicyWatermarkBoundary pins the comparison: a zero watermark means
// no reactor site built this Peer and no policy changed, and everything strictly
// below a set one is older, the zero owner of unknown provenance included.
func TestExportPolicyWatermarkBoundary(t *testing.T) {
	cases := []struct {
		name    string
		from    uint64
		message uint64
		want    bool
	}{
		{name: "never-changed", from: 0, message: 5, want: false},
		{name: "never-changed-unknown-owner", from: 0, message: 0, want: false},
		{name: "below", from: 10, message: 9, want: true},
		{name: "at", from: 10, message: 10, want: false},
		{name: "above", from: 10, message: 11, want: false},
		{name: "unknown-owner", from: 10, message: 0, want: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			peer := &Peer{}
			peer.raiseExportPolicyFrom(tc.from)
			if got := peer.exportPolicyNewerThan(tc.message); got != tc.want {
				t.Fatalf("exportPolicyNewerThan(%d) with watermark %d = %v, want %v", tc.message, tc.from, got, tc.want)
			}
		})
	}
}

// TestStaleWholeChainWithoutLibraryFailsClosed proves a batch that must be
// re-judged, toward a destination whose reload removed the chain after the rail
// was chosen, is withheld as no decision rather than kept unjudged.
func TestStaleWholeChainWithoutLibraryFailsClosed(t *testing.T) {
	a := &reactorAPIAdapter{r: &Reactor{attrModHandlers: attrModHandlersWithDefaults()}}
	chain := staleChain{policy: filterapi.Policy{}, asn4: true, judgeAll: true}
	outcome, modified, _ := a.decideStaleReadvertise(filterapi.PeerFilterInfo{PeerAS: 65001}, chain, minimalAnnounceBody, 1)
	if outcome != staleFilterFailed || modified != nil {
		t.Fatalf("outcome=%d modified=%x, want staleFilterFailed and no body", outcome, modified)
	}
}

// answerPolicyWithAutoNextHop compiles an export policy whose plugin members
// are names in order, followed by an auto-appended trailing next-hop:auto step.
func answerPolicyWithAutoNextHop(t *testing.T, final routepolicy.Final, names ...string) filterapi.Policy {
	t.Helper()
	reg, err := routepolicy.NewRegistry()
	require.NoError(t, err)
	members := make([]policychain.Member, 0, len(names)+1)
	refs := make([]routepolicy.Ref, 0, len(names)+1)
	for _, name := range names {
		members = append(members, policychain.Member{Name: name, Plugin: answerPlugin})
		refs = append(refs, routepolicy.Ref{Name: answerPlugin + ":" + name})
	}
	members = append(members, policychain.Member{Name: policychain.BuiltinNextHopAuto, AutoDefault: true})
	refs = append(refs, routepolicy.Ref{Name: policychain.BuiltinNextHopAuto})
	chain, err := policychain.Compile("bgp export", reg, members, final, policychain.Bases{LocalPreference: 100})
	require.NoError(t, err)
	return mustPolicy(t, refs, final).WithLibrary(chain)
}

func buildTestIPv4Attrs(originAS []uint32, nextHop string, med, localPref uint32, hasLP bool) []byte {
	b := attribute.NewBuilder()
	b.SetOrigin(uint8(attribute.OriginIGP))
	b.SetASPath(originAS)
	b.SetNextHopAddr(netip.MustParseAddr(nextHop))
	b.SetMED(med)
	if hasLP {
		b.SetLocalPref(localPref)
	}
	return b.Build()
}

func decodeBodyASPath(t *testing.T, body []byte) []uint32 {
	t.Helper()
	sections, err := wire.ParseUpdateSections(body)
	require.NoError(t, err)
	_, _, val, found := attribute.AttrFind(sections.Attrs(body), attribute.AttrASPath)
	require.True(t, found, "AS_PATH missing in UPDATE body")
	asp, err := attribute.ParseASPath(val, true)
	require.NoError(t, err)
	var asns []uint32
	for _, seg := range asp.Segments {
		asns = append(asns, seg.ASNs...)
	}
	return asns
}

func decodeBodyNextHop(t *testing.T, body []byte) netip.Addr {
	t.Helper()
	sections, err := wire.ParseUpdateSections(body)
	require.NoError(t, err)
	_, _, val, found := attribute.AttrFind(sections.Attrs(body), attribute.AttrNextHop)
	require.True(t, found, "NEXT_HOP missing in UPDATE body")
	require.Len(t, val, 4)
	return netip.AddrFrom4([4]byte(val))
}

func decodeBodyHasLocalPref(t *testing.T, body []byte) bool {
	t.Helper()
	sections, err := wire.ParseUpdateSections(body)
	require.NoError(t, err)
	_, _, _, found := attribute.AttrFind(sections.Attrs(body), attribute.AttrLocalPref)
	return found
}

// TestStaleRailReadsPrePolicyOnWholeRun verifies AC-5 across locally
// originated and received whole-chain stale runs, current-S opted-only runs,
// pending W at unchanged generation, and destinations without an opted rail.
//
// VALIDATES: whole-chain stale evaluation reads pre-policy input, runs ordinary
// members once before opted members, applies shared forwarding rules for
// received routes (source identity, MED/LOCAL_PREF, raw-override baseline,
// trailing next-hop:auto, AS_PATH intent, PrePolicyMeta+stale), preserves
// current-S opted-only evaluation over sent bytes (including llgr-egress
// suppress/withdraw), and always forces full evaluation on pending W even when
// exportPolicyFrom is zero without emitting a withdrawal on continued denial.
// PREVENTS: double-applying export policy on whole-chain stale passes, losing
// source-aware forwarding rules, or skipping ordinary members on pending W at
// unchanged generation.
func TestStaleRailReadsPrePolicyOnWholeRun(t *testing.T) {
	t.Run("local-whole-chain-vs-current-opted-only", func(t *testing.T) {
		f := newStaleChangeFixture(t, true, "med", "as-path", "local-preference", "community")
		origAttrs := buildTestIPv4Attrs([]uint32{65000}, "10.0.0.1", 100, 0, false)
		sentAttrs := buildTestIPv4Attrs([]uint32{65000, 65000}, "10.0.0.1", 200, 0, false)

		f.batch.Wire = attribute.NewAttributesWire(sentAttrs, bgpctx.APIContextID)
		f.batch.Attrs = nil
		f.batch.Replay = bgptypes.ReplayRefresh
		f.batch.PrePolicy = wireu.PrePolicyInput{
			Rail:               wireu.PrePolicyRailAnnounce,
			ASN4:               true,
			AttributesDistinct: true,
			Attributes:         origAttrs,
		}
		owner := f.seedOwner(t)
		f.batch.SentOwnerMessage = owner

		// Install chain with opted-in "stale" BEFORE ordinary "passes" to prove
		// whole-chain still executes ordinary members first and opted members last.
		f.peer.settings.ExportPolicy = answerPolicyAt(t, "bgp export", routepolicy.FinalAccept, "stale", "passes")

		var (
			ordinaryCount int
			staleCount    int
			seenByStale   uint32
			seenStaleRaw  uint32
			seenByOrd     uint32
			seenOrdRaw    uint32
			staleAction   = rpc.FilterAccept
		)
		f.respond = func(in rpc.FilterUpdateInput) (rpc.FilterUpdateOutput, bool) {
			rawMED, _ := decodeMEDValue(in.Raw)
			med := rawMED
			if len(in.Fields) > 0 {
				var fields map[string]any
				if err := json.Unmarshal(in.Fields, &fields); err == nil {
					if v, ok := fields["med"].(float64); ok {
						med = uint32(v)
					}
				}
			}
			if in.Filter == "stale" {
				staleCount++
				seenByStale = med
				seenStaleRaw = rawMED
				return rpc.FilterUpdateOutput{Action: staleAction}, true
			}
			if in.Filter == "passes" {
				ordinaryCount++
				seenByOrd = med
				seenOrdRaw = rawMED
				return answerSet("med", strconv.FormatUint(uint64(med+10), 10)), true
			}
			return rpc.FilterUpdateOutput{}, false
		}

		// 1. Current held S (!judgeAll): opted-only runs ONLY "stale" on SENT bytes (MED=200).
		before := len(f.conn.written())
		sent, err := f.a.sendStaleReadvertise(t.Context(), announceTarget{peer: f.peer, session: f.peer.session},
			&f.batch, netip.MustParseAddr("10.0.0.1"), false, f.peer.negotiated.Load())
		require.NoError(t, err)
		require.Equal(t, 1, sent)
		assert.Equal(t, []string{"stale"}, f.calls)
		assert.Equal(t, 0, ordinaryCount)
		assert.Equal(t, 1, staleCount)
		assert.Equal(t, uint32(200), seenByStale, "current-S opted-only pass must read the sent body")
		assert.Equal(t, uint32(200), seenStaleRaw, "current-S opted-only raw input must be the sent body")
		bodies := updateBodies(t, f.conn.written()[before:])
		require.Len(t, bodies, 1)
		gotMED, ok := decodeMEDValue(bodies[0])
		require.True(t, ok)
		assert.Equal(t, uint32(200), gotMED)

		// 1b. Current held S opted-only: llgr-egress suppress verdict withholds without withdrawing.
		f.calls = nil
		staleAction = rpc.FilterReject
		before = len(f.conn.written())
		sent, err = f.a.sendStaleReadvertise(t.Context(), announceTarget{peer: f.peer, session: f.peer.session},
			&f.batch, netip.MustParseAddr("10.0.0.1"), false, f.peer.negotiated.Load())
		require.NoError(t, err)
		assert.Equal(t, 0, sent)
		assert.Equal(t, before, len(f.conn.written()), "opted-only suppress must emit no wire bytes")
		assert.Equal(t, []string{"stale"}, f.calls)

		// 2. Policy change -> superseded held S (judgeAll): runs ordinary FIRST on PRE-POLICY
		// input (MED=100 -> 110), then opted "stale" LAST!
		f.calls = nil
		ordinaryCount, staleCount, seenByOrd, seenOrdRaw, seenByStale, seenStaleRaw = 0, 0, 0, 0, 0, 0
		staleAction = rpc.FilterAccept
		mustApplyHotSwappableSettings(t, f.peer, &PeerSettings{
			ExportPolicy: answerPolicyAt(t, "bgp export", routepolicy.FinalAccept, "stale", "passes"),
		}, exportPolicySwap)
		// Force policy change watermark even when chain is structurally identical.
		f.peer.mu.Lock()
		f.peer.noteExportPolicyChangeLocked()
		f.peer.mu.Unlock()

		before = len(f.conn.written())
		sent, err = f.a.sendStaleReadvertise(t.Context(), announceTarget{peer: f.peer, session: f.peer.session},
			&f.batch, netip.MustParseAddr("10.0.0.1"), false, f.peer.negotiated.Load())
		require.NoError(t, err)
		require.Equal(t, 1, sent)
		assert.Equal(t, []string{"passes", "stale"}, f.calls, "ordinary must run first and opted readvertise member last")
		assert.Equal(t, 1, ordinaryCount)
		assert.Equal(t, 1, staleCount)
		assert.Equal(t, uint32(100), seenByOrd, "ordinary member must evaluate pre-policy MED=100, not sent MED=200")
		assert.Equal(t, uint32(100), seenOrdRaw, "ordinary member raw input must be pre-policy MED=100")
		assert.Equal(t, uint32(110), seenByStale, "opted member must see the post-ordinary body (MED=110)")
		assert.Equal(t, uint32(100), seenStaleRaw, "chainInput raw on rewritten pass must stay pre-policy MED=100")
		bodies = updateBodies(t, f.conn.written()[before:])
		require.Len(t, bodies, 1)
		gotMED, ok = decodeMEDValue(bodies[0])
		require.True(t, ok)
		assert.Equal(t, uint32(110), gotMED, "output must reflect one export evaluation over pre-policy input")
		assert.Equal(t, []uint32{65000}, decodeBodyASPath(t, bodies[0]), "must not double-prepend AS_PATH")
	})

	t.Run("received-whole-chain-forward-transform", func(t *testing.T) {
		f := newStaleChangeFixture(t, true, "med", "as-path", "local-preference", "community")
		f.transport.reads = append(f.transport.reads, "source-peer-address", "source-peer-as", matrixMetaRoleKey, filterapi.MetaKeyRebuilt)
		f.a.r.peers = make(map[netip.AddrPort]*Peer)
		f.a.r.publishPeersLocked()
		f.peer.settings.LocalAS = 65000
		f.peer.settings.GlobalLocalAS = 65000
		f.peer.settings.PeerAS = 65001
		f.peer.settings.LocalAddress = netip.MustParseAddr("10.0.0.1")
		f.peer.settings.ExportPolicy = answerPolicyWithAutoNextHop(t, routepolicy.FinalAccept, "stale", "passes")
		f.peer.refreshForwardFacts()

		srcPeer, srcSession, _ := setupReplaySourcePeer(t, f.a, "10.0.0.25", 65025, 0x0a000019)
		origAttrs := buildTestIPv4Attrs([]uint32{65025}, "10.0.0.25", 55, 150, true)
		sentAttrs := buildTestIPv4Attrs([]uint32{65000, 65025}, "10.0.0.1", 999, 0, false)

		f.batch.Wire = attribute.NewAttributesWire(sentAttrs, bgpctx.APIContextID)
		f.batch.Attrs = nil
		f.batch.Replay = bgptypes.ReplayRefresh
		f.batch.SourcePolicyEpoch = 1
		f.batch.PrePolicy = wireu.PrePolicyInput{
			Rail:               wireu.PrePolicyRailForward,
			ASN4:               true,
			AttributesDistinct: true,
			Attributes:         origAttrs,
		}
		f.batch.PrePolicyMeta = map[string]any{matrixMetaRoleKey: matrixMetaCustomer}
		f.batch.ReplaySource = bgptypes.ReplaySource{
			Peer:         srcPeer.addrString,
			Owner:        srcPeer.sourceOwner,
			ConnectionID: srcSession.connectionID,
			Message:      77,
		}
		owner := f.seedOwner(t)
		f.batch.SentOwnerMessage = owner

		// Verify merged stale metadata preserves registered PrePolicyMeta beside meta["stale"].
		mergedMeta, metaErr := staleExportMetadata(f.batch.PrePolicyMeta, f.batch.Stale, true)
		require.NoError(t, metaErr)
		assert.Equal(t, f.batch.Stale, mergedMeta[metaStaleKey])
		assert.Equal(t, matrixMetaCustomer, mergedMeta[matrixMetaRoleKey])
		assert.Equal(t, true, mergedMeta[filterapi.MetaKeyRebuilt])

		// Advance watermark so staleChainFor triggers judgeAll.
		f.peer.mu.Lock()
		f.peer.noteExportPolicyChangeLocked()
		f.peer.mu.Unlock()

		var (
			sawSrcPeer  string
			sawSrcAS    uint32
			sawOrdMED   uint32
			sawRoleMeta string
			sawRebuilt  bool
			rawOverride []byte
		)
		f.respond = func(in rpc.FilterUpdateInput) (rpc.FilterUpdateOutput, bool) {
			if in.Filter == "passes" {
				var fields map[string]any
				if len(in.Fields) > 0 {
					_ = json.Unmarshal(in.Fields, &fields)
				}
				if addr, ok := fields["source-peer-address"].(string); ok {
					sawSrcPeer = addr
				}
				if asn, ok := fields["source-peer-as"].(float64); ok {
					sawSrcAS = uint32(asn)
				}
				if role, ok := fields[matrixMetaRoleKey].(string); ok {
					sawRoleMeta = role
				}
				if reb, ok := fields[filterapi.MetaKeyRebuilt].(bool); ok {
					sawRebuilt = reb
				}
				sawOrdMED, _ = decodeMEDValue(in.Raw)
				if rawOverride != nil {
					return rpc.FilterUpdateOutput{Action: rpc.FilterModify, Raw: rawOverride}, true
				}
				return rpc.FilterUpdateOutput{Action: rpc.FilterAccept}, true
			}
			if in.Filter == "stale" {
				return rpc.FilterUpdateOutput{Action: rpc.FilterAccept}, true
			}
			return rpc.FilterUpdateOutput{}, false
		}

		// Case A: passthrough -> verifies real source identity, received MED=55 stripped on eBGP,
		// LOCAL_PREF=150 stripped on eBGP, trailing next-hop:auto -> 10.0.0.1, localAS=65000 prepended once,
		// and opted member "stale" runs LAST.
		before := len(f.conn.written())
		target := announceTarget{peer: f.peer, session: f.peer.session, sender: plugin.OperatorSender()}
		sent, err := f.a.sendStaleReadvertise(t.Context(), target, &f.batch, netip.MustParseAddr("10.0.0.1"), false, f.peer.negotiated.Load())
		require.NoError(t, err)
		require.Equal(t, 1, sent)
		assert.Equal(t, []string{"passes", "stale"}, f.calls)
		assert.Equal(t, "10.0.0.25", sawSrcPeer, "ordinary member must see real source peer address")
		assert.Equal(t, uint32(65025), sawSrcAS, "ordinary member must see real source ASN")
		assert.Equal(t, uint32(55), sawOrdMED, "ordinary member must see original received MED=55")
		assert.Equal(t, matrixMetaCustomer, sawRoleMeta, "pre-policy metadata must reach ordinary export member")
		assert.True(t, sawRebuilt, "rebuilt metadata marker must be set on received stale evaluation")
		bodies := updateBodies(t, f.conn.written()[before:])
		require.Len(t, bodies, 1)
		assert.Equal(t, []uint32{65000, 65025}, decodeBodyASPath(t, bodies[0]), "eBGP local AS must be prepended once")
		assert.Equal(t, netip.MustParseAddr("10.0.0.1"), decodeBodyNextHop(t, bodies[0]), "trailing next-hop:auto must rewrite unchanged received NH to self")
		assert.False(t, decodeBodyHasLocalPref(t, bodies[0]), "RFC 4271 S5.1.5: LOCAL_PREF must be stripped toward eBGP")
		_, hasMED := decodeMEDValue(bodies[0])
		assert.False(t, hasMED, "RFC 4271 S5.1.4: received MED must be stripped toward eBGP")

		// Case B: raw override deliberately changes NEXT_HOP (10.0.0.99) and MED (77)
		// relative to received baseline (10.0.0.25 / 55) -> both are preserved, while
		// LOCAL_PREF is still stripped and AS_PATH still gets localAS prepend.
		f.calls = nil
		overrideAttrs := buildTestIPv4Attrs([]uint32{65025}, "10.0.0.99", 77, 150, true)
		nlriBytes, _ := replayKeyNLRIBytes(f.batch.NLRIs[0], false)
		rawOverride = makeUpdateBody(nil, overrideAttrs, nlriBytes)
		// Keep SentOwnerMessage == owner: an in-place adjOutExpected refresh
		// preserves the held entry's revision at owner.
		f.peer.mu.Lock()
		f.peer.noteExportPolicyChangeLocked()
		f.peer.mu.Unlock()

		before = len(f.conn.written())
		sent, err = f.a.sendStaleReadvertise(t.Context(), target, &f.batch, netip.MustParseAddr("10.0.0.1"), false, f.peer.negotiated.Load())
		require.NoError(t, err)
		require.Equal(t, 1, sent)
		assert.Equal(t, []string{"passes", "stale"}, f.calls)
		bodies = updateBodies(t, f.conn.written()[before:])
		require.Len(t, bodies, 1)
		assert.Equal(t, netip.MustParseAddr("10.0.0.99"), decodeBodyNextHop(t, bodies[0]), "raw override changing NH from baseline must be preserved past trailing next-hop:auto")
		gotMED, hasMED := decodeMEDValue(bodies[0])
		assert.True(t, hasMED, "raw override changing MED from baseline originates MED and keeps it")
		assert.Equal(t, uint32(77), gotMED)
		assert.False(t, decodeBodyHasLocalPref(t, bodies[0]), "LOCAL_PREF prohibition still wins over raw override")
		assert.Equal(t, []uint32{65000, 65025}, decodeBodyASPath(t, bodies[0]))

		// Case C: raw override keeps received NEXT_HOP (10.0.0.25) unchanged ->
		// trailing next-hop:auto still rewrites NEXT_HOP to self (10.0.0.1).
		f.calls = nil
		sameNHAttrs := buildTestIPv4Attrs([]uint32{65025}, "10.0.0.25", 88, 0, false)
		rawOverride = makeUpdateBody(nil, sameNHAttrs, nlriBytes)
		f.peer.mu.Lock()
		f.peer.noteExportPolicyChangeLocked()
		f.peer.mu.Unlock()

		before = len(f.conn.written())
		sent, err = f.a.sendStaleReadvertise(t.Context(), target, &f.batch, netip.MustParseAddr("10.0.0.1"), false, f.peer.negotiated.Load())
		require.NoError(t, err)
		require.Equal(t, 1, sent)
		assert.Equal(t, []string{"passes", "stale"}, f.calls)
		bodies = updateBodies(t, f.conn.written()[before:])
		require.Len(t, bodies, 1)
		assert.Equal(t, netip.MustParseAddr("10.0.0.1"), decodeBodyNextHop(t, bodies[0]), "raw override leaving NH equal to received baseline must still get trailing next-hop:auto")
	})

	t.Run("pending-W-at-unchanged-generation", func(t *testing.T) {
		f := newStaleChangeFixture(t, true, "med", "as-path", "local-preference", "community")
		origAttrs := buildTestIPv4Attrs([]uint32{65000}, "10.0.0.1", 100, 0, false)
		sentAttrs := buildTestIPv4Attrs([]uint32{65000}, "10.0.0.1", 200, 0, false)

		// No reload ever occurred: exportPolicyFrom == 0 and exportGeneration == 0.
		require.Equal(t, uint64(0), f.peer.exportPolicyFrom.Load())
		require.Equal(t, uint64(0), f.peer.exportGeneration.Load())
		f.peer.settings.ExportPolicy = answerPolicyAt(t, "bgp export", routepolicy.FinalAccept, "stale", "passes")

		var (
			allowOrdinary atomic.Bool
			seenOrdMED    uint32
		)
		f.respond = func(in rpc.FilterUpdateInput) (rpc.FilterUpdateOutput, bool) {
			if in.Filter == "passes" {
				seenOrdMED, _ = decodeMEDValue(in.Raw)
				if !allowOrdinary.Load() {
					return rpc.FilterUpdateOutput{Action: rpc.FilterReject}, true
				}
				return answerSet("med", strconv.FormatUint(uint64(seenOrdMED+15), 10)), true
			}
			if in.Filter == "stale" {
				return rpc.FilterUpdateOutput{Action: rpc.FilterAccept}, true
			}
			return rpc.FilterUpdateOutput{}, false
		}

		// Batch represents pending W (DenialReceipt set, SentOwnerMessage == 0) at unchanged generation.
		wBatch := f.batch
		wBatch.Wire = attribute.NewAttributesWire(sentAttrs, bgpctx.APIContextID)
		wBatch.Attrs = nil
		wBatch.Replay = bgptypes.ReplayRefresh
		wBatch.SentOwnerMessage = 0
		wBatch.ReplayControl.DenialReceipt = "v1:pending-denial-proof"
		wBatch.PrePolicy = wireu.PrePolicyInput{
			Rail:               wireu.PrePolicyRailAnnounce,
			ASN4:               true,
			AttributesDistinct: true,
			Attributes:         origAttrs,
		}

		// 1. Continued denial over W at unchanged generation: ordinary member MUST run
		// over original pre-policy input (MED=100), and ZERO withdrawal is emitted!
		before := len(f.conn.written())
		sent, err := f.a.sendStaleReadvertise(t.Context(), announceTarget{peer: f.peer, session: f.peer.session},
			&wBatch, netip.MustParseAddr("10.0.0.1"), false, f.peer.negotiated.Load())
		require.NoError(t, err)
		assert.Equal(t, 0, sent)
		assert.Equal(t, before, len(f.conn.written()), "continued denial over pending W must emit no withdrawal")
		assert.Equal(t, []string{"passes"}, f.calls, "W must force whole-chain evaluation even when exportPolicyFrom == 0")
		assert.Equal(t, uint32(100), seenOrdMED, "W whole-chain must read original pre-policy input")

		// 2. Stateful ordinary member flips deny -> permit with NO generation change!
		f.calls = nil
		seenOrdMED = 0
		allowOrdinary.Store(true)
		require.Equal(t, uint64(0), f.peer.exportGeneration.Load(), "generation remains unchanged")

		before = len(f.conn.written())
		sent, err = f.a.sendStaleReadvertise(t.Context(), announceTarget{peer: f.peer, session: f.peer.session},
			&wBatch, netip.MustParseAddr("10.0.0.1"), false, f.peer.negotiated.Load())
		require.NoError(t, err)
		require.Equal(t, 1, sent)
		assert.Equal(t, []string{"passes", "stale"}, f.calls, "ordinary runs first, opted stale member runs last")
		assert.Equal(t, uint32(100), seenOrdMED)
		bodies := updateBodies(t, f.conn.written()[before:])
		require.Len(t, bodies, 1, "exactly one prefiltered restore must be emitted")
		gotMED, ok := decodeMEDValue(bodies[0])
		require.True(t, ok)
		assert.Equal(t, uint32(115), gotMED)

		// 3. Destination WITHOUT an opted rail: continued denial emits no withdrawal,
		// and permit runs ordinary full export once over original pre-policy input.
		fNoOpt := newStaleChangeFixture(t, true, "med", "as-path")
		fNoOpt.a.r.peers = map[netip.AddrPort]*Peer{fNoOpt.peer.settings.PeerKey(): fNoOpt.peer}
		fNoOpt.a.r.publishPeersLocked()
		publishTestBusGraph(t, fNoOpt.a.r)
		fNoOpt.peer.settings.ExportPolicy = answerPolicyAt(t, "bgp export", routepolicy.FinalAccept, "passes")
		fNoOpt.peer.refreshForwardFacts()
		require.False(t, fNoOpt.a.staleRailToward(fNoOpt.peer))

		var noOptAllow atomic.Bool
		var noOptSeenMED uint32
		fNoOpt.respond = func(in rpc.FilterUpdateInput) (rpc.FilterUpdateOutput, bool) {
			noOptSeenMED, _ = decodeMEDValue(in.Raw)
			if !noOptAllow.Load() {
				return rpc.FilterUpdateOutput{Action: rpc.FilterReject}, true
			}
			return answerSet("med", strconv.FormatUint(uint64(noOptSeenMED+20), 10)), true
		}

		noOptBatch := wBatch
		noOptBatch.ReplayControl = bgptypes.ReplayControl{} // direct stale reoffer without opted rail
		before = len(fNoOpt.conn.written())
		err = fNoOpt.a.announceNLRIBatch(t.Context(), selector.All(), noOptBatch, plugin.OperatorSender(), &rpc.UpdateRouteOutput{})
		require.NoError(t, err)
		assert.Equal(t, before, len(fNoOpt.conn.written()), "continued denial without opted rail must emit no withdrawal")
		assert.Equal(t, uint32(100), noOptSeenMED, "ordinary full export without opted rail must evaluate original pre-policy input")

		noOptAllow.Store(true)
		noOptSeenMED = 0
		before = len(fNoOpt.conn.written())
		err = fNoOpt.a.announceNLRIBatch(t.Context(), selector.All(), noOptBatch, plugin.OperatorSender(), &rpc.UpdateRouteOutput{})
		require.NoError(t, err)
		assert.Equal(t, uint32(100), noOptSeenMED)
		bodies = updateBodies(t, fNoOpt.conn.written()[before:])
		require.Len(t, bodies, 1)
		gotMED, ok = decodeMEDValue(bodies[0])
		require.True(t, ok)
		assert.Equal(t, uint32(120), gotMED)
	})
}

// TestStaleDenialWithdrawsHeldRoute proves AC-6: when a whole-chain stale pass
// denies a held route based on its pre-policy input, the peer receives a bare
// withdrawal and the route is removed from Adj-RIB-Out.
//
// VALIDATES: whole-chain stale denial evaluated over pre-policy input emits
// exactly one bare withdrawal for a held receipt S on both originated and
// received rails.
// PREVENTS: evaluating post-policy sent bytes (which would wrongly accept) or
// suppressing instead of withdrawing a held route.
func TestStaleDenialWithdrawsHeldRoute(t *testing.T) {
	t.Run("originated", func(t *testing.T) {
		f := newStaleChangeFixture(t, true, "med")
		origAttrs := buildTestIPv4Attrs([]uint32{65000}, "10.0.0.1", 100, 0, false)
		sentAttrs := buildTestIPv4Attrs([]uint32{65000}, "10.0.0.1", 200, 0, false)
		f.batch.Wire = attribute.NewAttributesWire(sentAttrs, bgpctx.APIContextID)
		f.batch.Attrs = nil
		f.batch.Replay = bgptypes.ReplayRefresh
		f.batch.PrePolicy = wireu.PrePolicyInput{
			Rail:               wireu.PrePolicyRailAnnounce,
			ASN4:               true,
			AttributesDistinct: true,
			Attributes:         origAttrs,
		}
		owner := f.seedOwner(t)
		f.batch.SentOwnerMessage = owner

		// Ordinary member denies ONLY when it reads pre-policy MED=100 (accepts sent MED=200).
		f.respond = func(in rpc.FilterUpdateInput) (rpc.FilterUpdateOutput, bool) {
			if in.Filter == "ordinary" {
				if med, ok := decodeMEDValue(in.Raw); ok && med == 100 {
					return rpc.FilterUpdateOutput{Action: rpc.FilterReject}, true
				}
				return rpc.FilterUpdateOutput{Action: rpc.FilterAccept}, true
			}
			return rpc.FilterUpdateOutput{Action: rpc.FilterAccept}, true
		}
		mustApplyHotSwappableSettings(t, f.peer, &PeerSettings{
			ExportPolicy: answerPolicyAt(t, "bgp export", routepolicy.FinalAccept, "stale", "ordinary"),
		}, exportPolicySwap)

		before := len(f.conn.written())
		sent, err := f.a.sendStaleReadvertise(t.Context(), announceTarget{peer: f.peer, session: f.peer.session},
			&f.batch, netip.MustParseAddr("10.0.0.1"), false, f.peer.negotiated.Load())
		require.NoError(t, err)
		require.Equal(t, 1, sent)
		bodies := updateBodies(t, f.conn.written()[before:])
		require.Len(t, bodies, 1)
		assert.False(t, bodyIsReachable(bodies[0]), "denied held route must be withdrawn")
		assert.Equal(t, 0, f.heldRoutes(), "Adj-RIB-Out must remove the withdrawn held route")
	})

	t.Run("received", func(t *testing.T) {
		f := newStaleChangeFixture(t, true, "med")
		f.transport.reads = append(f.transport.reads, "source-peer-address")
		f.a.r.peers = make(map[netip.AddrPort]*Peer)
		f.a.r.publishPeersLocked()
		f.peer.settings.LocalAS = 65000
		f.peer.settings.GlobalLocalAS = 65000
		f.peer.settings.PeerAS = 65001
		f.peer.settings.LocalAddress = netip.MustParseAddr("10.0.0.1")
		f.peer.refreshForwardFacts()

		srcPeer, srcSession, _ := setupReplaySourcePeer(t, f.a, "10.0.0.25", 65025, 0x0a000019)
		origAttrs := buildTestIPv4Attrs([]uint32{65025}, "10.0.0.25", 55, 0, false)
		sentAttrs := buildTestIPv4Attrs([]uint32{65000, 65025}, "10.0.0.1", 200, 0, false)
		f.batch.Wire = attribute.NewAttributesWire(sentAttrs, bgpctx.APIContextID)
		f.batch.Attrs = nil
		f.batch.Replay = bgptypes.ReplayRefresh
		f.batch.SourcePolicyEpoch = 1
		f.batch.PrePolicy = wireu.PrePolicyInput{
			Rail:               wireu.PrePolicyRailForward,
			ASN4:               true,
			AttributesDistinct: true,
			Attributes:         origAttrs,
		}
		f.batch.ReplaySource = bgptypes.ReplaySource{
			Peer:         srcPeer.addrString,
			Owner:        srcPeer.sourceOwner,
			ConnectionID: srcSession.connectionID,
			Message:      88,
		}
		owner := f.seedOwner(t)
		f.batch.SentOwnerMessage = owner

		// Deny ONLY when evaluating received pre-policy MED=55 from real source 10.0.0.25.
		f.respond = func(in rpc.FilterUpdateInput) (rpc.FilterUpdateOutput, bool) {
			if in.Filter == "ordinary" {
				var fields map[string]any
				if len(in.Fields) > 0 {
					_ = json.Unmarshal(in.Fields, &fields)
				}
				srcAddr, _ := fields["source-peer-address"].(string)
				if med, ok := decodeMEDValue(in.Raw); ok && med == 55 && srcAddr == "10.0.0.25" {
					return rpc.FilterUpdateOutput{Action: rpc.FilterReject}, true
				}
				return rpc.FilterUpdateOutput{Action: rpc.FilterAccept}, true
			}
			return rpc.FilterUpdateOutput{Action: rpc.FilterAccept}, true
		}
		mustApplyHotSwappableSettings(t, f.peer, &PeerSettings{
			ExportPolicy: answerPolicyAt(t, "bgp export", routepolicy.FinalAccept, "stale", "ordinary"),
		}, exportPolicySwap)

		before := len(f.conn.written())
		target := announceTarget{peer: f.peer, session: f.peer.session, sender: plugin.OperatorSender()}
		sent, err := f.a.sendStaleReadvertise(t.Context(), target, &f.batch, netip.MustParseAddr("10.0.0.1"), false, f.peer.negotiated.Load())
		require.NoError(t, err)
		require.Equal(t, 1, sent)
		bodies := updateBodies(t, f.conn.written()[before:])
		require.Len(t, bodies, 1)
		assert.False(t, bodyIsReachable(bodies[0]), "denied held received route must be withdrawn")
		assert.Equal(t, 0, f.heldRoutes(), "Adj-RIB-Out must remove the withdrawn held route")
	})
}

// TestStaleDenialOnNewSessionSendsNothing proves the AC-6 survivor: on a new
// session holding no receipt for the prefix, a whole-chain stale denial sends
// zero wire bytes and leaves Adj-RIB-Out empty.
//
// VALIDATES: whole-chain denial over pre-policy input on an empty new session
// withholds withdrawal cleanly.
// PREVENTS: sending a spurious withdrawal for a prefix never advertised on this
// session.
func TestStaleDenialOnNewSessionSendsNothing(t *testing.T) {
	f := newStaleChangeFixture(t, true, "med")
	origAttrs := buildTestIPv4Attrs([]uint32{65000}, "10.0.0.1", 100, 0, false)
	f.batch.Replay = bgptypes.ReplayRefresh
	f.batch.SentOwnerMessage = 0
	f.batch.PrePolicy = wireu.PrePolicyInput{
		Rail:               wireu.PrePolicyRailAnnounce,
		ASN4:               true,
		AttributesDistinct: true,
		Attributes:         origAttrs,
	}
	mustApplyHotSwappableSettings(t, f.peer, &PeerSettings{
		ExportPolicy: answerPolicyAt(t, "bgp export", routepolicy.FinalAccept, "stale", "ordinary"),
	}, exportPolicySwap)

	before := len(f.conn.written())
	sent, err := f.a.sendStaleReadvertise(t.Context(), announceTarget{peer: f.peer, session: f.peer.session},
		&f.batch, netip.MustParseAddr("10.0.0.1"), false, f.peer.negotiated.Load())
	require.NoError(t, err)
	assert.Equal(t, 0, sent)
	assert.Equal(t, before, len(f.conn.written()), "new session with no receipt must send nothing")
	assert.Equal(t, 0, f.heldRoutes())
}

// TestStaleWriteRecheckedUnderWriteMu proves AC-11 and its retry boundaries:
//   - A generation advance before writeMu refuses the old-chain write without
//     emitting bytes and re-decides outside writeMu under G+1 (both accept and
//     deny outcomes).
//   - Boundary 1..8: 7 reloads (succeeding on attempt 8) completes cleanly.
//   - Boundary 9 (exhaustion): 8 reloads exhaust the cap, withhold fail-closed
//     with errStaleReadvertiseRetryExhausted, emit zero wire bytes, and log a
//     WARN carrying code=doctor-bgp-route-not-sent.
//   - Post-admission publication allows already-admitted buffered bytes to
//     flush while Session.noteExportWrite keeps the watermark safe.
//
// VALIDATES: pre-write exportGeneration guard under writeMu, bounded 8-attempt
// retry loop, fail-closed exhaustion logging, and post-admission watermark safety.
// PREVENTS: writing stale-rail bytes decided under a superseded policy
// generation, unbounded spinning under a reload storm, or losing watermark
// safety on post-admission flush.
func TestStaleWriteRecheckedUnderWriteMu(t *testing.T) {
	t.Run("generation-advance-before-writeMu-redecides-under-G+1-accept", func(t *testing.T) {
		f := newStaleChangeFixture(t, true, "med")
		owner := f.seedOwner(t)
		f.batch.SentOwnerMessage = owner
		f.batch.Replay = bgptypes.ReplayRefresh

		// Install G0 policy: stale + passes.
		f.peer.settings.ExportPolicy = answerPolicyAt(t, "bgp export", routepolicy.FinalAccept, "stale", "passes")

		var reloads int
		f.respond = func(in rpc.FilterUpdateInput) (rpc.FilterUpdateOutput, bool) {
			if in.Filter == "stale" && reloads == 0 {
				reloads++
				// Advance generation to G+1 BEFORE writeMu admission: G+1 adds "ordinary"
				// which stamps MED=333 (distinguishable from G0's MED=111).
				next := &PeerSettings{ExportPolicy: answerPolicyAt(t, "bgp export", routepolicy.FinalAccept, "stale", "ordinary")}
				mustApplyHotSwappableSettings(t, f.peer, next, exportPolicySwap)
				return answerSet("med", "111"), true
			}
			if in.Filter == "ordinary" {
				return answerSet("med", "333"), true
			}
			return rpc.FilterUpdateOutput{Action: rpc.FilterAccept}, true
		}

		before := len(f.conn.written())
		sent, err := f.a.sendStaleReadvertise(t.Context(), announceTarget{peer: f.peer, session: f.peer.session},
			&f.batch, netip.MustParseAddr("10.0.0.1"), false, f.peer.negotiated.Load())
		require.NoError(t, err)
		require.Equal(t, 1, sent)
		bodies := updateBodies(t, f.conn.written()[before:])
		require.Len(t, bodies, 1, "old G0 decision must be refused before wire write; only G+1 writes")
		gotMED, ok := decodeMEDValue(bodies[0])
		require.True(t, ok)
		assert.Equal(t, uint32(333), gotMED, "wire output must carry G+1's MED=333, never G0's MED=111")
	})

	t.Run("generation-advance-before-writeMu-redecides-under-G+1-deny", func(t *testing.T) {
		f := newStaleChangeFixture(t, true, "med")
		owner := f.seedOwner(t)
		f.batch.SentOwnerMessage = owner
		f.batch.Replay = bgptypes.ReplayRefresh

		var reloads int
		f.respond = func(in rpc.FilterUpdateInput) (rpc.FilterUpdateOutput, bool) {
			if in.Filter == "stale" && reloads == 0 {
				reloads++
				// Reload to G+1 where "ordinary" rejects the route.
				next := &PeerSettings{ExportPolicy: answerPolicyAt(t, "bgp export", routepolicy.FinalAccept, "stale", "ordinary")}
				mustApplyHotSwappableSettings(t, f.peer, next, exportPolicySwap)
				return rpc.FilterUpdateOutput{Action: rpc.FilterAccept}, true
			}
			return rpc.FilterUpdateOutput{Action: rpc.FilterReject}, true
		}

		before := len(f.conn.written())
		sent, err := f.a.sendStaleReadvertise(t.Context(), announceTarget{peer: f.peer, session: f.peer.session},
			&f.batch, netip.MustParseAddr("10.0.0.1"), false, f.peer.negotiated.Load())
		require.NoError(t, err)
		require.Equal(t, 1, sent)
		bodies := updateBodies(t, f.conn.written()[before:])
		require.Len(t, bodies, 1)
		assert.False(t, bodyIsReachable(bodies[0]), "G+1 denial must emit a withdrawal, never G0's announcement")
		assert.Equal(t, 0, f.heldRoutes())
	})

	t.Run("retry-boundary-succeeds-on-attempt-8", func(t *testing.T) {
		f := newStaleChangeFixture(t, true, "med")
		owner := f.seedOwner(t)
		f.batch.SentOwnerMessage = owner
		f.batch.Replay = bgptypes.ReplayRefresh

		var attempts int
		f.respond = func(in rpc.FilterUpdateInput) (rpc.FilterUpdateOutput, bool) {
			if in.Filter == "stale" {
				attempts++
				if attempts < staleExportRetryMax {
					// Advance generation on attempts 1..7 so attempts 1..7 fail pre-write check.
					f.peer.mu.Lock()
					f.peer.noteExportPolicyChangeLocked()
					f.peer.mu.Unlock()
				}
				return answerSet("med", strconv.Itoa(400+attempts)), true
			}
			return rpc.FilterUpdateOutput{Action: rpc.FilterAccept}, true
		}

		before := len(f.conn.written())
		sent, err := f.a.sendStaleReadvertise(t.Context(), announceTarget{peer: f.peer, session: f.peer.session},
			&f.batch, netip.MustParseAddr("10.0.0.1"), false, f.peer.negotiated.Load())
		require.NoError(t, err)
		require.Equal(t, 1, sent)
		assert.Equal(t, staleExportRetryMax, attempts, "must succeed on attempt 8")
		bodies := updateBodies(t, f.conn.written()[before:])
		require.Len(t, bodies, 1)
		gotMED, ok := decodeMEDValue(bodies[0])
		require.True(t, ok)
		assert.Equal(t, uint32(400+staleExportRetryMax), gotMED, "attempt 8 output must reach the wire")
	})

	t.Run("retry-boundary-exhausts-on-attempt-9-fail-closed", func(t *testing.T) {
		f := newStaleChangeFixture(t, true, "med")
		owner := f.seedOwner(t)
		f.batch.SentOwnerMessage = owner
		f.batch.Replay = bgptypes.ReplayRefresh

		sink := &syncBuffer{}
		prevLogger := routesLogger
		routesLogger = func() *slog.Logger {
			return slog.New(slog.NewJSONHandler(sink, &slog.HandlerOptions{Level: slog.LevelWarn}))
		}
		t.Cleanup(func() { routesLogger = prevLogger })

		var attempts int
		f.respond = func(in rpc.FilterUpdateInput) (rpc.FilterUpdateOutput, bool) {
			if in.Filter == "stale" {
				attempts++
				// Advance generation on ALL 8 attempts -> attempt 9 exceeds cap.
				f.peer.mu.Lock()
				f.peer.noteExportPolicyChangeLocked()
				f.peer.mu.Unlock()
				return rpc.FilterUpdateOutput{Action: rpc.FilterAccept}, true
			}
			return rpc.FilterUpdateOutput{Action: rpc.FilterAccept}, true
		}

		before := len(f.conn.written())
		sent, err := f.a.sendStaleReadvertise(t.Context(), announceTarget{peer: f.peer, session: f.peer.session},
			&f.batch, netip.MustParseAddr("10.0.0.1"), false, f.peer.negotiated.Load())
		require.Error(t, err)
		assert.True(t, errors.Is(err, errStaleReadvertiseRetryExhausted), "want errStaleReadvertiseRetryExhausted, got %v", err)
		assert.True(t, errors.Is(err, errStaleReadvertiseWithheld), "exhaustion must wrap errStaleReadvertiseWithheld")
		assert.Equal(t, 0, sent)
		assert.Equal(t, staleExportRetryMax, attempts)
		assert.Equal(t, before, len(f.conn.written()), "fail-closed exhaustion must emit zero wire bytes")

		records := closeLogRecords(t, sink)
		matched := closeRecordsWith(records, "code", codeDoctorBGPRouteNotSent)
		require.NotEmpty(t, matched, "exhaustion must log a WARN carrying code=doctor-bgp-route-not-sent")
	})

	t.Run("post-admission-publication-flushes-and-watermark-stays-safe", func(t *testing.T) {
		f := newStaleChangeFixture(t, true, "med")
		owner := f.seedOwner(t)
		f.batch.SentOwnerMessage = owner
		f.batch.Replay = bgptypes.ReplayRefresh

		// Once admitted under writeMu (bufWriter.Write succeeded, before flushWrites),
		// simulate a concurrent policy publication firing via onWrite.
		published := false
		f.peer.session.onWrite = func() {
			if published {
				return
			}
			published = true
			f.peer.mu.Lock()
			f.peer.noteExportPolicyChangeLocked()
			f.peer.mu.Unlock()
		}

		before := len(f.conn.written())
		sent, err := f.a.sendStaleReadvertise(t.Context(), announceTarget{peer: f.peer, session: f.peer.session},
			&f.batch, netip.MustParseAddr("10.0.0.1"), false, f.peer.negotiated.Load())
		require.NoError(t, err)
		require.Equal(t, 1, sent)
		bodies := updateBodies(t, f.conn.written()[before:])
		require.Len(t, bodies, 1, "already-admitted buffered bytes must flush cleanly after post-admission publication")
		receipt := f.peer.session.sentReceipt.MessageID()
		require.NotZero(t, receipt)
		assert.True(t, staleChainFor(f.peer, receipt).judgeAll,
			"watermark must cover the receipt so the next stale pass re-judges under the newly published policy")
	})
}
