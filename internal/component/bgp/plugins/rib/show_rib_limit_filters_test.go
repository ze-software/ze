// Design: docs/architecture/plugin/rib-storage-design.md -- | limit origin, stale, and rpki filters and read-only authorization
// Related: rib_pipeline_filters.go -- routeOriginMatch, routeStaleMatch, rpkiFilter, collectRPKIRows
// Related: rib_pipeline.go -- parsePipelineOperations, selectRoutes, showPipeline
// Related: rib_pipeline_best.go -- parseBestPipelineOperations, bestPipeline
package rib

import (
	"context"
	"encoding/json"
	"errors"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/authz"
	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/storage"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/opererr"
)

// rowsPrefixesFromAnswer decodes a routes envelope (from sdk.Records or JSON)
// and returns the list of row prefix strings in emission order.
func rowsPrefixesFromAnswer(t *testing.T, answer any) []string {
	t.Helper()
	var envelope map[string]any
	require.NoError(t, json.Unmarshal(mustMarshal(t, answer), &envelope))
	rawRows, ok := envelope["routes"].([]any)
	require.True(t, ok, "want routes envelope, got %v", envelope)
	prefixes := make([]string, 0, len(rawRows))
	for _, entry := range rawRows {
		row, isMap := entry.(map[string]any)
		require.True(t, isMap, "want row map, got %T", entry)
		prefix, _ := row["prefix"].(string)
		prefixes = append(prefixes, prefix)
	}
	return prefixes
}

// wireOriginAttr builds a 4-byte ORIGIN attribute TLV for o.
func wireOriginAttr(o attribute.Origin) []byte {
	return []byte{0x40, byte(attribute.AttrOrigin), 1, byte(o)}
}

// TestLimitOriginFilter proves `| limit origin <igp|egp|incomplete>` narrows
// received, advertised, and best rows by their ORIGIN attribute (RFC 4271
// Section 5.1.1), and that a path carrying no ORIGIN attribute matches no
// value (including igp).
//
// VALIDATES: spec-show-rib-5-bgp-rib AC-11.
// PREVENTS: a missing ORIGIN matching zero-valued OriginIGP, or advertised /
// best views ignoring `| limit origin`.
func TestLimitOriginFilter(t *testing.T) {
	r := newTestRIBManager(t)
	nh := netip.MustParseAddr("10.0.0.1")
	electionFixtureLocRIB(t, r, nh)

	peerAddr := "192.0.2.1"
	peerRIB := storage.NewPeerRIB(peerAddr)
	baseAttrs := concatBytes(testWireASPath65001, testWireNextHop, testWireLocalPref100)

	// Four received prefixes: IGP, EGP, INCOMPLETE, and NO ORIGIN attribute.
	peerRIB.Insert(family.IPv4Unicast, concatBytes(wireOriginAttr(attribute.OriginIGP), baseAttrs), []byte{24, 10, 1, 0})
	peerRIB.Insert(family.IPv4Unicast, concatBytes(wireOriginAttr(attribute.OriginEGP), baseAttrs), []byte{24, 10, 2, 0})
	peerRIB.Insert(family.IPv4Unicast, concatBytes(wireOriginAttr(attribute.OriginIncomplete), baseAttrs), []byte{24, 10, 3, 0})
	peerRIB.Insert(family.IPv4Unicast, baseAttrs, []byte{24, 10, 4, 0})

	r.peerMeta[1] = &peerMetadata{Address: netip.MustParseAddr(peerAddr)}
	r.bgpPeers[1] = peerRIB
	r.reselectAIGPRoutes()

	// Four advertised prefixes on destination owner 2: IGP, EGP, INCOMPLETE, and nil Origin.
	destAddr := "192.0.2.2"
	r.peerMeta[2] = &peerMetadata{Address: netip.MustParseAddr(destAddr)}
	igp := attribute.OriginIGP
	egp := attribute.OriginEGP
	inc := attribute.OriginIncomplete
	setTestRibOutFamilyMap(&r.ribOut, 2, map[family.Family]map[string]*Route{
		family.IPv4Unicast: {
			"10.11.0.0/24": {Origin: &igp, NextHop: "10.0.0.1"},
			"10.12.0.0/24": {Origin: &egp, NextHop: "10.0.0.1"},
			"10.13.0.0/24": {Origin: &inc, NextHop: "10.0.0.1"},
			"10.14.0.0/24": {Origin: nil, NextHop: "10.0.0.1"},
		},
	})

	// Received scope.
	assert.Equal(t, []string{"10.1.0.0/24"}, rowsPrefixesFromAnswer(t, r.showPipeline("*", ribPipe("limit", "origin", "igp"))))
	assert.Equal(t, []string{"10.2.0.0/24"}, rowsPrefixesFromAnswer(t, r.showPipeline("*", ribPipe("limit", "origin", "egp"))))
	assert.Equal(t, []string{"10.3.0.0/24"}, rowsPrefixesFromAnswer(t, r.showPipeline("*", ribPipe("limit", "origin", "incomplete"))))

	// Count and totals reflect narrowed rows.
	countAns, ok := r.showPipeline("*", ribPipe("limit", "origin", "igp", "count")).(map[string]any)
	require.True(t, ok)
	assert.Equal(t, 1, countAns[jsonKeyCount])

	// Advertised scope.
	assert.Equal(t, []string{"10.11.0.0/24"}, rowsPrefixesFromAnswer(t, r.showPipeline("*", ribPipe("advertised", "limit", "origin", "igp"))))
	assert.Equal(t, []string{"10.12.0.0/24"}, rowsPrefixesFromAnswer(t, r.showPipeline("*", ribPipe("advertised", "limit", "origin", "egp"))))
	assert.Equal(t, []string{"10.13.0.0/24"}, rowsPrefixesFromAnswer(t, r.showPipeline("*", ribPipe("advertised", "limit", "origin", "incomplete"))))

	// Best scope.
	assert.Equal(t, []string{"10.1.0.0/24"}, rowsPrefixesFromAnswer(t, r.showPipeline("*", ribPipe("limit", "origin", "igp", "best"))))
	assert.Equal(t, []string{"10.2.0.0/24"}, rowsPrefixesFromAnswer(t, r.showPipeline("*", ribPipe("limit", "origin", "egp", "best"))))
	assert.Equal(t, []string{"10.3.0.0/24"}, rowsPrefixesFromAnswer(t, r.showPipeline("*", ribPipe("limit", "origin", "incomplete", "best"))))

	// Unknown origin value refused with operator error naming living show rib bgp fix.
	refusal := requireOperatorError(t, requirePipelineRefusal(t, r.showPipeline("*", ribPipe("limit", "origin", "bogus"))).reason)
	assert.Contains(t, refusal.Problem(), "origin")
	assert.NotEmpty(t, refusal.Why())
	assert.Contains(t, refusal.Fix(), "show rib bgp")
}

// TestLimitStaleFilter proves `| limit stale <gr|llgr>` narrows received,
// advertised, and best rows by AdvertisedStaleLevel (combining retention
// StaleLevel and ReceivedLLGRStale) and excludes fresh routes from both.
//
// VALIDATES: spec-show-rib-5-bgp-rib AC-14.
// PREVENTS: fresh paths matching gr/llgr, ReceivedLLGRStale missing from llgr,
// or advertised rows failing to read Adj-RIB-Out StaleLevel.
func TestLimitStaleFilter(t *testing.T) {
	r := newTestRIBManager(t)
	nh := netip.MustParseAddr("10.0.0.1")
	electionFixtureLocRIB(t, r, nh)

	peerAddr := "192.0.2.1"
	peerRIB := storage.NewPeerRIB(peerAddr)
	attrs := concatBytes(wireOriginAttr(attribute.OriginIGP), testWireASPath65001, testWireNextHop, testWireLocalPref100)

	// Fresh (level 0), GR-stale (level 1), LLGR-stale by mark-stale (level 2),
	// and received with LLGR_STALE (StaleLevel 0, ReceivedLLGRStale true).
	nlriFresh := []byte{24, 10, 1, 0}
	nlriGR := []byte{24, 10, 2, 0}
	nlriLLGR := []byte{24, 10, 3, 0}
	nlriRecvLLGR := []byte{24, 10, 4, 0}
	peerRIB.Insert(family.IPv4Unicast, attrs, nlriFresh)
	peerRIB.Insert(family.IPv4Unicast, attrs, nlriGR)
	peerRIB.Insert(family.IPv4Unicast, attrs, nlriLLGR)
	peerRIB.Insert(family.IPv4Unicast, attrs, nlriRecvLLGR)

	require.True(t, peerRIB.ModifyFamilyEntry(family.IPv4Unicast, nlriGR, func(entry *storage.RouteEntry) {
		entry.StaleLevel = 1
	}))
	require.True(t, peerRIB.ModifyFamilyEntry(family.IPv4Unicast, nlriLLGR, func(entry *storage.RouteEntry) {
		entry.StaleLevel = storage.DepreferenceThreshold
	}))
	require.True(t, peerRIB.ModifyFamilyEntry(family.IPv4Unicast, nlriRecvLLGR, func(entry *storage.RouteEntry) {
		entry.ReceivedLLGRStale = true
	}))

	r.peerMeta[1] = &peerMetadata{Address: netip.MustParseAddr(peerAddr)}
	r.bgpPeers[1] = peerRIB
	r.reselectAIGPRoutes()

	// Advertised routes on destination owner 2: fresh, GR-stale, LLGR-stale.
	r.peerMeta[2] = &peerMetadata{Address: netip.MustParseAddr("192.0.2.2")}
	setTestRibOutFamilyMap(&r.ribOut, 2, map[family.Family]map[string]*Route{
		family.IPv4Unicast: {
			"10.21.0.0/24": {StaleLevel: 0, NextHop: "10.0.0.1"},
			"10.22.0.0/24": {StaleLevel: 1, NextHop: "10.0.0.1"},
			"10.23.0.0/24": {StaleLevel: storage.DepreferenceThreshold, NextHop: "10.0.0.1"},
		},
	})

	// Received scope.
	assert.Equal(t, []string{"10.2.0.0/24"}, rowsPrefixesFromAnswer(t, r.showPipeline("*", ribPipe("limit", "stale", "gr"))))
	assert.Equal(t, []string{"10.3.0.0/24", "10.4.0.0/24"}, rowsPrefixesFromAnswer(t, r.showPipeline("*", ribPipe("limit", "stale", "llgr"))))

	// Advertised scope.
	assert.Equal(t, []string{"10.22.0.0/24"}, rowsPrefixesFromAnswer(t, r.showPipeline("*", ribPipe("advertised", "limit", "stale", "gr"))))
	assert.Equal(t, []string{"10.23.0.0/24"}, rowsPrefixesFromAnswer(t, r.showPipeline("*", ribPipe("advertised", "limit", "stale", "llgr"))))

	// Best scope.
	assert.Equal(t, []string{"10.2.0.0/24"}, rowsPrefixesFromAnswer(t, r.showPipeline("*", ribPipe("limit", "stale", "gr", "best"))))
	assert.Equal(t, []string{"10.3.0.0/24", "10.4.0.0/24"}, rowsPrefixesFromAnswer(t, r.showPipeline("*", ribPipe("limit", "stale", "llgr", "best"))))

	// Unknown stale value refused with operator error naming living show rib bgp fix.
	refusal := requireOperatorError(t, requirePipelineRefusal(t, r.showPipeline("*", ribPipe("limit", "stale", "bogus"))).reason)
	assert.Contains(t, refusal.Problem(), "stale")
	assert.NotEmpty(t, refusal.Why())
	assert.Contains(t, refusal.Fix(), "show rib bgp")
}

// insertOwnedPeerPrefix inserts a CIDR IPv4 route on peer owner with recorded
// SourcePeerOwner and SourceConnectionID provenance (matching real updates).
//
//nolint:unparam // owner is kept explicit in fixture calls alongside connID and msgID
func insertOwnedPeerPrefix(r *RIBManager, owner uint64, peerAddr string, connID, msgID uint64, attrs, nlri []byte) {
	peerRIB := r.bgpPeers[owner]
	if peerRIB == nil {
		peerRIB = storage.NewPeerRIB(peerAddr)
		r.bgpPeers[owner] = peerRIB
		r.peerMeta[owner] = &peerMetadata{Address: netip.MustParseAddr(peerAddr), ConnectionID: connID}
	}
	ref := storage.NewSourceReference(owner, connID, nil)
	peerRIB.Insert(family.IPv4Unicast, attrs, nlri)
	peerRIB.ModifyFamilyEntry(family.IPv4Unicast, nlri, func(entry *storage.RouteEntry) {
		entry.MsgID = msgID
		entry.SourcePolicyEpoch = 1
		entry.SourceReceipt = owner
		entry.SetSourceReference(ref)
	})
}

// TestLimitRPKIFilter proves `| limit rpki <valid|invalid|not-found>` narrows
// received and best rows by the receive store's RFC 6811 state (excluding
// pending and not-validated paths), refuses when origin validation is disabled
// even on an empty table, and refuses on advertised and sent-received scopes.
//
// VALIDATES: spec-show-rib-5-bgp-rib AC-12, AC-13.
// PREVENTS: disabled validation returning an empty list, advertised scope
// returning an empty list, or pending/not-validated paths matching a filter.
func TestLimitRPKIFilter(t *testing.T) {
	t.Cleanup(func() { ribevents.RegisterValidationLookup(nil, nil) })
	ribevents.RegisterValidationLookup(nil, nil)

	// AC-13: origin validation disabled refuses even on an empty table.
	emptyRIB := newTestRIBManager(t)
	disabledRefusal := requireOperatorError(t, requirePipelineRefusal(t, emptyRIB.showPipeline("*", ribPipe("limit", "rpki", "valid"))).reason)
	assert.Contains(t, disabledRefusal.Problem(), "RFC 6811")
	assert.Contains(t, disabledRefusal.Why(), "not enabled")
	assert.Contains(t, disabledRefusal.Fix(), "bgp { rpki { } }")

	bestDisabledRefusal := requireOperatorError(t, requirePipelineRefusal(t, emptyRIB.showPipeline("*", ribPipe("limit", "rpki", "valid", "best"))).reason)
	assert.Contains(t, bestDisabledRefusal.Why(), "not enabled")
	assert.Contains(t, bestDisabledRefusal.Fix(), "bgp { rpki { } }")

	// AC-13: advertised and sent-received scopes refused with living fix.
	advRefusal := requireOperatorError(t, requirePipelineRefusal(t, emptyRIB.showPipeline("*", ribPipe("advertised", "limit", "rpki", "valid"))).reason)
	assert.Contains(t, advRefusal.Problem(), "advertised")
	assert.Contains(t, advRefusal.Why(), "Adj-RIB-Out")
	assert.Equal(t, "show rib bgp | limit rpki valid", advRefusal.Fix())

	advKeepOther := requireOperatorError(t, requirePipelineRefusal(t, emptyRIB.showPipeline("*", ribPipe("limit", "peer", "192.0.2.1", "advertised", "limit", "rpki", "invalid"))).reason)
	assert.Equal(t, "show rib bgp | limit peer 192.0.2.1 | limit rpki invalid", advKeepOther.Fix())

	srRefusal := requireOperatorError(t, requirePipelineRefusal(t, emptyRIB.showPipeline("*", ribPipe("sent-received", "limit", "rpki", "not-found"))).reason)
	assert.Contains(t, srRefusal.Problem(), "sent-received")
	assert.Equal(t, "show rib bgp | limit rpki not-found", srRefusal.Fix())

	// AC-12: validation enabled with all five receive-store states.
	r := newTestRIBManager(t)
	electionFixtureLocRIB(t, r, netip.MustParseAddr("10.0.0.1"))
	attrs := concatBytes(wireOriginAttr(attribute.OriginIGP), testWireASPath65001, testWireNextHop, testWireLocalPref100)

	const (
		owner  = uint64(10)
		connID = uint64(20)
		peer   = "192.0.2.1"
	)
	statesByPrefix := map[netip.Prefix]ribevents.RouteValidationState{
		netip.MustParsePrefix("10.1.0.0/24"): ribevents.ValidationStateValid,
		netip.MustParsePrefix("10.2.0.0/24"): ribevents.ValidationStateInvalid,
		netip.MustParsePrefix("10.3.0.0/24"): ribevents.ValidationStateNotFound,
		netip.MustParsePrefix("10.4.0.0/24"): ribevents.ValidationStatePending,
		netip.MustParsePrefix("10.5.0.0/24"): ribevents.ValidationStateNotValidated,
	}

	insertOwnedPeerPrefix(r, owner, peer, connID, 101, attrs, []byte{24, 10, 1, 0})
	insertOwnedPeerPrefix(r, owner, peer, connID, 102, attrs, []byte{24, 10, 2, 0})
	insertOwnedPeerPrefix(r, owner, peer, connID, 103, attrs, []byte{24, 10, 3, 0})
	insertOwnedPeerPrefix(r, owner, peer, connID, 104, attrs, []byte{24, 10, 4, 0})
	insertOwnedPeerPrefix(r, owner, peer, connID, 105, attrs, []byte{24, 10, 5, 0})

	ribevents.RegisterValidationOwner(ribevents.ValidationLookupConfig{
		Eligible: func(ribevents.ValidationRoute, uint64) bool { return true },
		Present:  func(ribevents.ValidationRoute) bool { return true },
		State: func(route ribevents.ValidationRoute, _ uint64) (ribevents.RouteValidationState, error) {
			if st, ok := statesByPrefix[route.Prefix]; ok {
				return st, nil
			}
			return ribevents.ValidationStateUnavailable, nil
		},
	})
	r.reselectAIGPRoutes()

	// Received scope: valid, invalid, not-found; pending and not-validated match none.
	assert.Equal(t, []string{"10.1.0.0/24"}, rowsPrefixesFromAnswer(t, r.showPipeline("*", ribPipe("limit", "rpki", "valid"))))
	assert.Equal(t, []string{"10.2.0.0/24"}, rowsPrefixesFromAnswer(t, r.showPipeline("*", ribPipe("limit", "rpki", "invalid"))))
	assert.Equal(t, []string{"10.3.0.0/24"}, rowsPrefixesFromAnswer(t, r.showPipeline("*", ribPipe("limit", "rpki", "not-found"))))

	// Best scope narrows member paths to those in the requested state.
	assert.Equal(t, []string{"10.1.0.0/24"}, rowsPrefixesFromAnswer(t, r.showPipeline("*", ribPipe("limit", "rpki", "valid", "best"))))
	assert.Equal(t, []string{"10.2.0.0/24"}, rowsPrefixesFromAnswer(t, r.showPipeline("*", ribPipe("limit", "rpki", "invalid", "best"))))
	assert.Equal(t, []string{"10.3.0.0/24"}, rowsPrefixesFromAnswer(t, r.showPipeline("*", ribPipe("limit", "rpki", "not-found", "best"))))

	// Count and status work on narrowed rows (status keeps received scope).
	countAns, ok := r.showPipeline("*", ribPipe("limit", "rpki", "valid", "count")).(map[string]any)
	require.True(t, ok)
	assert.Equal(t, 1, countAns[jsonKeyCount])

	statusAns, ok := r.showPipeline("*", ribPipe("limit", "rpki", "valid", "status")).(map[string]any)
	require.True(t, ok)
	assert.Equal(t, 1, statusAns[jsonKeyRoutesIn])
	assert.Equal(t, 0, statusAns[jsonKeyRoutesOut])

	// Unknown / non-filter state value (such as pending) refused.
	badVal := requireOperatorError(t, requirePipelineRefusal(t, r.showPipeline("*", ribPipe("limit", "rpki", "pending"))).reason)
	assert.Contains(t, badVal.Problem(), "rpki")
	assert.Contains(t, badVal.Fix(), "show rib bgp")
}

// TestLimitRPKIRefusesWhenStoreStopped proves every receive-store failure mode
// (stopped store, unserved validation, remote command timeout/error,
// unavailable route, empty-table probe, and multi-chunk failure) refuses the
// WHOLE answer with a structured operator error and NEVER emits an empty or
// partial `routes` list.
//
// VALIDATES: spec-show-rib-5-bgp-rib AC-15 (a), (b), (c) and C-6.
// PREVENTS: a broken receive store or mid-walk chunk error turning into an
// empty or partial `routes` answer.
func TestLimitRPKIRefusesWhenStoreStopped(t *testing.T) {
	t.Cleanup(func() { ribevents.RegisterValidationLookup(nil, nil) })

	r := newTestRIBManager(t)
	electionFixtureLocRIB(t, r, netip.MustParseAddr("10.0.0.1"))
	attrs := concatBytes(wireOriginAttr(attribute.OriginIGP), testWireASPath65001, testWireNextHop, testWireLocalPref100)
	insertOwnedPeerPrefix(r, 10, "192.0.2.1", 20, 101, attrs, []byte{24, 10, 1, 0})
	insertOwnedPeerPrefix(r, 10, "192.0.2.1", 20, 102, attrs, []byte{24, 10, 2, 0})
	r.reselectAIGPRoutes()

	assertWholeRefusal := func(t *testing.T, answer any) *opererr.Error {
		t.Helper()
		status, data, err := commandAnswer(answer)
		require.Equal(t, statusError, status, "must refuse whole answer, got data=%v", data)
		require.Equal(t, "", data, "must emit no partial or empty routes payload on error")
		return requireOperatorError(t, err)
	}

	t.Run("stopped-store", func(t *testing.T) {
		stoppedErr := &ribevents.ValidationStateError{
			Kind:  ribevents.ValidationStateFailureStoreStopped,
			Cause: errors.New("validation publication queue overflow"),
		}
		ribevents.RegisterValidationOwner(ribevents.ValidationLookupConfig{
			Eligible:   func(ribevents.ValidationRoute, uint64) bool { return false },
			Present:    func(ribevents.ValidationRoute) bool { return false },
			StateCheck: func() error { return stoppedErr },
			State: func(ribevents.ValidationRoute, uint64) (ribevents.RouteValidationState, error) {
				return ribevents.ValidationStateUnspecified, stoppedErr
			},
		})
		for _, pipe := range [][]string{
			{"limit", "rpki", "invalid"},
			{"limit", "rpki", "invalid", "best"},
			{"limit", "rpki", "invalid", "count"},
		} {
			refusal := assertWholeRefusal(t, r.showPipeline("*", ribPipe(pipe...)))
			assert.Contains(t, refusal.Problem(), "RFC 6811")
			assert.Contains(t, refusal.Why(), "receive store stopped")
			assert.Equal(t, "ze request restart", refusal.Fix())
		}

		// Empty table MUST also refuse via RouteValidationStateBatch(nil) probe.
		emptyRIB := newTestRIBManager(t)
		refusal := assertWholeRefusal(t, emptyRIB.showPipeline("*", ribPipe("limit", "rpki", "invalid")))
		assert.Contains(t, refusal.Why(), "receive store stopped")
		assert.Equal(t, "ze request restart", refusal.Fix())
	})

	t.Run("unserved-validation", func(t *testing.T) {
		ribevents.RegisterValidationLookup(nil, nil)
		ribevents.NoteValidationGate(ribevents.ValidationGateState{Enabled: true, Command: ""})
		t.Cleanup(func() { ribevents.NoteValidationGate(ribevents.ValidationGateState{Enabled: false}) })

		refusal := assertWholeRefusal(t, r.showPipeline("*", ribPipe("limit", "rpki", "invalid")))
		assert.Contains(t, refusal.Problem(), "RFC 6811")
		assert.Contains(t, refusal.Why(), "no eligibility command")
		assert.Contains(t, refusal.Fix(), "bgp-adj-rib-in")
	})

	t.Run("remote-command-timeout", func(t *testing.T) {
		const gateCmd = "request bgp adj-rib-in eligibility"
		ribevents.RegisterValidationLookup(nil, nil)
		release := ribevents.RegisterGateDispatch(func(_ context.Context, _ string, _ ...string) (string, json.RawMessage, error) {
			return "", nil, context.DeadlineExceeded
		})
		t.Cleanup(release)
		ribevents.NoteValidationGate(ribevents.ValidationGateState{Enabled: true, Command: gateCmd})
		t.Cleanup(func() { ribevents.NoteValidationGate(ribevents.ValidationGateState{Enabled: false}) })

		refusal := assertWholeRefusal(t, r.showPipeline("*", ribPipe("limit", "rpki", "invalid")))
		assert.Contains(t, refusal.Problem(), "RFC 6811")
		assert.Contains(t, refusal.Why(), gateCmd)
		assert.Contains(t, refusal.Fix(), gateCmd)
		assert.Contains(t, refusal.Fix(), "ze doctor")
	})

	t.Run("unavailable-route-refuses-whole-answer", func(t *testing.T) {
		// First prefix answers Valid, second prefix answers Unavailable -> whole answer refused, never partial!
		ribevents.RegisterValidationOwner(ribevents.ValidationLookupConfig{
			Eligible: func(ribevents.ValidationRoute, uint64) bool { return true },
			Present:  func(ribevents.ValidationRoute) bool { return true },
			State: func(route ribevents.ValidationRoute, _ uint64) (ribevents.RouteValidationState, error) {
				if route.Prefix == netip.MustParsePrefix("10.1.0.0/24") {
					return ribevents.ValidationStateValid, nil
				}
				return ribevents.ValidationStateUnavailable, nil
			},
		})
		refusal := assertWholeRefusal(t, r.showPipeline("*", ribPipe("limit", "rpki", "valid")))
		assert.Contains(t, refusal.Problem(), "RFC 6811")
		assert.Contains(t, refusal.Why(), "validation state")
		assert.Equal(t, "show rib bgp | limit rpki valid", refusal.Fix())
	})

	t.Run("multi-chunk-second-chunk-failure-emits-no-partial-routes", func(t *testing.T) {
		bigRIB := newTestRIBManager(t)
		// Insert EligibilityBatchMax + 5 prefixes so rpkiFilter issues 2 chunks.
		total := ribevents.EligibilityBatchMax + 5
		for i := range total {
			b2 := byte(i / 256)
			b3 := byte(i % 256)
			insertOwnedPeerPrefix(bigRIB, 10, "192.0.2.1", 20, uint64(i+1), attrs, []byte{24, 10, b2, b3})
		}
		const gateCmd = "request bgp adj-rib-in eligibility"
		ribevents.RegisterValidationLookup(nil, nil)
		stateChunk := 0
		release := ribevents.RegisterGateDispatch(func(_ context.Context, _ string, args ...string) (string, json.RawMessage, error) {
			var req ribevents.EligibilityRequest
			if err := json.Unmarshal([]byte(args[0]), &req); err != nil {
				return "", nil, err
			}
			if !req.State {
				answers := make([]bool, len(req.Queries))
				for i := range answers {
					answers[i] = true
				}
				data, err := json.Marshal(ribevents.EligibilityAnswer{Answers: answers})
				return "done", data, err
			}
			stateChunk++
			if stateChunk == 2 {
				return "", nil, errors.New("plugin exited mid-walk")
			}
			states := make([]string, len(req.Queries))
			for i := range states {
				states[i] = ribevents.ValidationStateWordValid
			}
			data, err := json.Marshal(ribevents.EligibilityAnswer{States: states})
			return "done", data, err
		})
		t.Cleanup(release)
		ribevents.NoteValidationGate(ribevents.ValidationGateState{Enabled: true, Command: gateCmd})
		t.Cleanup(func() { ribevents.NoteValidationGate(ribevents.ValidationGateState{Enabled: false}) })

		refusal := assertWholeRefusal(t, bigRIB.showPipeline("*", ribPipe("limit", "rpki", "valid")))
		assert.Equal(t, 2, stateChunk, "first chunk succeeded, second chunk failed")
		assert.Contains(t, refusal.Why(), "plugin exited mid-walk")
		assert.Contains(t, refusal.Fix(), gateCmd)
	})
}

// TestReadOnlyProfileRefusedQueryRoutes proves `request bgp rib query-routes`
// is write-authorized and refused to the built-in `read-only` profile, while
// the operator's canonical read line `show rib | limit protocol bgp` is
// allowed to the same profile.
//
// VALIDATES: spec-show-rib-5-bgp-rib AC-16.
// PREVENTS: `request bgp rib query-routes` being placed on the read-only verb
// allowlist or bypassing read-only profile denial.
func TestReadOnlyProfileRefusedQueryRoutes(t *testing.T) {
	require.False(t, plugindispatch.IsReadOnlyPath(cmdShowRIB),
		"request bgp rib query-routes is a write-authorized hidden command, never read-only")

	store := authz.NewStore()
	store.AddProfile(authz.Profile{
		Name: "read-only",
		Run:  authz.Section{Default: authz.Allow},
		Edit: authz.Section{Default: authz.Deny},
	})
	store.AssignProfiles("viewer", []string{"read-only"})

	server, err := pluginserver.NewServer(&pluginserver.ServerConfig{}, nil)
	require.NoError(t, err)
	server.Dispatcher().SetAuthorizer(authz.StoreAuthorizer{Store: store})

	ctx := &plugindispatch.CommandContext{Server: server, Username: "viewer"}
	resp, err := server.Dispatcher().Dispatch(ctx, cmdShowRIB)
	require.ErrorIs(t, err, plugindispatch.ErrUnauthorized)
	require.NotNil(t, resp)
	assert.Equal(t, plugin.StatusError, resp.Status)

	// The same profile allows the operator's canonical read line `show rib | limit protocol bgp`.
	assert.True(t, plugindispatch.IsReadOnlyPath("show rib | limit protocol bgp"),
		"show rib is a read-only command")
	assert.Equal(t, authz.Allow, store.Authorize("viewer", "show rib | limit protocol bgp", true),
		"read-only profile must allow show rib | limit protocol bgp")
}
