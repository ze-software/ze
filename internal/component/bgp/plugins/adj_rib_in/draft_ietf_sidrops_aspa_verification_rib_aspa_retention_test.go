package adj_rib_in

import (
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/bgp/msgtype"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

func retainedReceive(t *testing.T, r *AdjRIBInManager, msgID uint64, body []byte) {
	t.Helper()
	ctxID, err := bgpctx.Registry.Register(bgpctx.EncodingContextWithAddPath(true,
		map[family.Family]bool{family.IPv4Unicast: true}))
	require.NoError(t, err)
	wu := wireu.NewWireUpdate(body, ctxID)
	attrs, err := wu.Attrs()
	require.NoError(t, err)
	r.handleReceivedStructured(&rpc.StructuredEvent{ConnectionID: 41,
		EventType: rpc.EventKindUpdate, PeerAddress: "192.0.2.1", PeerOwner: 1,
		RawMessage: &bgptypes.RawMessage{
			Type: msgtype.TypeUPDATE, MessageID: msgID, WireUpdate: wu, AttrsWire: attrs, SourceOwner: 1,
		},
	})
}

func retainedDecision(t *testing.T, r *AdjRIBInManager, action string, pathID, msgID uint64) {
	t.Helper()
	_, _, err := r.handleCommand("request bgp adj-rib-in batch-validate", []string{
		action, "192.0.2.1", "ipv4/unicast", "203.0.113.0/24",
		strconv.FormatUint(pathID, 10), "1", strconv.FormatUint(msgID, 10), "1", "41",
	}, "")
	require.NoError(t, err)
}

func retainedRelay(t *testing.T, r *AdjRIBInManager, command string, args ...string) ([]rpc.StoredRoute, map[string]any) {
	t.Helper()
	var relayed []rpc.StoredRoute
	r.routeRelayer = func(_ string, routes []rpc.StoredRoute) error {
		relayed = append(relayed, routes...)
		return nil
	}
	_, result, err := r.handleCommand(command, args, "")
	require.NoError(t, err)
	// replay path answers its route for the caller to relay (owner relay).
	if page, isPage := result.(ribevents.ReplayPage); isPage {
		require.Empty(t, relayed, "the store must answer the path, never relay it itself")
		return page.Routes, nil
	}
	fields, ok := result.(map[string]any)
	require.True(t, ok, "command result is %T", result)
	return relayed, fields
}

// RFC requirement: DRAFT-IETF-SIDROPS-ASPA-VERIFICATION-5.6-1 positive — retained
// Invalid paths keep all received bytes for re-evaluation, independently of an
// eligible ADD-PATH sibling, and recovery is visible after an existing cursor.
// RFC requirement: DRAFT-IETF-SIDROPS-ASPA-VERIFICATION-5.6-1 negative — timeout
// cannot release a retained Invalid path, and withdrawal cannot replay it again.
func TestASPARetainedPathReplayRecovery(t *testing.T) {
	r := newTestManager(t)
	_, _, err := r.handleCommand("request bgp adj-rib-in enable-validation", nil, "")
	require.NoError(t, err)
	body := rfc4271Announce(1,
		0, 0, 0, 0, 24, 203, 0, 113,
		0, 0, 0, 1, 24, 203, 0, 113)
	retainedReceive(t, r, 40, body)
	retainedDecision(t, r, "i", 0, 40)
	retainedDecision(t, r, "a", 1, 40)

	// Run the real expiry path with every original receive deadline elapsed.
	r.mu.Lock()
	r.validationTimeout = time.Nanosecond
	r.sweepExpiredPending()
	r.unlockValidation()
	routes, firstReplay := retainedRelay(t, r, "request bgp adj-rib-in replay peer", "192.0.2.99")
	require.Len(t, routes, 1)
	require.Equal(t, uint32(1), routes[0].PathID, "the rejected sibling is not replayable")

	retained, _ := retainedRelay(t, r, "request bgp adj-rib-in replay path",
		"192.0.2.99", "192.0.2.1", "ipv4/unicast", "203.0.113.0/24", "0", "1", "41")
	require.Equal(t, []rpc.StoredRoute{{
		SourcePeer: "192.0.2.1", SourceOwner: 1, SourceConnectionID: 41, Family: "ipv4/unicast", MsgID: 40,
		Attr: body[4:11], NextHop: []byte{0x0a, 0x00, 0x00, 0x01},
		NLRI: []byte{0x18, 0xcb, 0x00, 0x71}, NLRIFraming: rpc.NLRIFramingPrefixOnly,
	}}, retained, "targeted reconciliation retains original bytes for the reactor gate")
	received := make([]byte, len(retained[0].Attr)+attribute.NextHopAttributeOctets)
	attribute.WriteWithNextHop(received, 0, retained[0].Attr, [4]byte(retained[0].NextHop))
	require.Equal(t, body[4:18], received, "the retained attributes and next hop give every received octet back")

	retainedDecision(t, r, "a", 0, 40)
	lastIndex, ok := firstReplay["last-index"].(uint64)
	require.True(t, ok, "replay last-index is %T, want uint64", firstReplay["last-index"])
	delta, _ := retainedRelay(t, r, "request bgp adj-rib-in replay peer", "192.0.2.99",
		strconv.FormatUint(lastIndex, 10))
	// The delta is a peer-up replay, so it carries the initial-update mark the
	// targeted reconciliation (a live change) does not.
	wantDelta := slices.Clone(retained)
	for i := range wantDelta {
		wantDelta[i].InitialUpdate = true
	}
	require.Equal(t, wantDelta, delta, "acceptance rediscovers only the recovered path without an UPDATE")

	retainedReceive(t, r, 41, []byte{0, 8, 0, 0, 0, 0, 24, 203, 0, 113, 0, 0})
	gone, _ := retainedRelay(t, r, "request bgp adj-rib-in replay path",
		"192.0.2.99", "192.0.2.1", "ipv4/unicast", "203.0.113.0/24", "0", "1", "41")
	require.Equal(t, []rpc.StoredRoute{{
		SourcePeer: "192.0.2.1", SourceOwner: 1, SourceConnectionID: 41, Family: "ipv4/unicast", Withdraw: true,
		NLRI: []byte{0x18, 0xcb, 0x00, 0x71}, NLRIFraming: rpc.NLRIFramingPrefixOnly,
	}}, gone, "an absent path is an explicit withdrawal, not an empty announcement")
	routes, _ = retainedRelay(t, r, "request bgp adj-rib-in replay peer", "192.0.2.99")
	require.Len(t, routes, 1)
	require.Equal(t, uint32(1), routes[0].PathID, "withdrawing path zero must not remove its sibling")
}

// VALIDATES: an early replacement decision supersedes the prior pending route.
// PREVENTS: the prior pending timeout overwriting a retained, newer generation.
func TestASPARetainedEarlyReplacementSurvivesTimeout(t *testing.T) {
	r := newTestManager(t)
	_, _, err := r.handleCommand("request bgp adj-rib-in enable-validation", nil, "")
	require.NoError(t, err)
	r.handleStructuredState(&rpc.StructuredEvent{
		PeerAddress: "192.0.2.1", PeerOwner: 1, ConnectionID: 41,
		State: rpc.SessionStateUp, Reason: rpc.ReasonAttached,
	})
	retainedReceive(t, r, 50, rfc4271Announce(1, 0, 0, 0, 0, 24, 203, 0, 113))
	retainedDecision(t, r, "i", 0, 51)
	r.mu.Lock()
	for _, decision := range r.earlyDecisions {
		decision.receivedAt = time.Now().Add(-2 * earlyDecisionTimeout)
	}
	for _, pending := range r.pending {
		pending.receivedAt = time.Now().Add(-2 * defaultValidationTimeout)
	}
	r.sweepExpiredEarlyDecisions()
	r.sweepExpiredPending()
	r.unlockValidation()
	retainedDecision(t, r, "a", 0, 50)
	stale, _ := retainedRelay(t, r, "request bgp adj-rib-in replay peer", "192.0.2.99")
	require.Empty(t, stale, "a late accept cannot revive the predecessor of a known replacement")
	body := rfc4271Announce(2, 0, 0, 0, 0, 24, 203, 0, 113)
	retainedReceive(t, r, 51, body)

	r.mu.Lock()
	r.validationTimeout = time.Nanosecond
	r.sweepExpiredPending()
	r.unlockValidation()
	routes, _ := retainedRelay(t, r, "request bgp adj-rib-in replay peer", "192.0.2.99")
	require.Empty(t, routes, "the older pending deadline cannot expose either generation")

	retainedDecision(t, r, "a", 0, 51)
	routes, _ = retainedRelay(t, r, "request bgp adj-rib-in replay peer", "192.0.2.99")
	require.Equal(t, []rpc.StoredRoute{{
		SourcePeer: "192.0.2.1", SourceOwner: 1, SourceConnectionID: 41, Family: "ipv4/unicast", MsgID: 51,
		Attr: body[4:11], NextHop: []byte{0x0a, 0x00, 0x00, 0x02},
		NLRI: []byte{0x18, 0xcb, 0x00, 0x71}, NLRIFraming: rpc.NLRIFramingPrefixOnly, InitialUpdate: true,
	}}, routes, "recovery must use the replacement's bytes, never the expired predecessor")
	received := make([]byte, len(routes[0].Attr)+attribute.NextHopAttributeOctets)
	attribute.WriteWithNextHop(received, 0, routes[0].Attr, [4]byte(routes[0].NextHop))
	require.Equal(t, body[4:18], received, "the recovered attributes and next hop give every received octet back")
}
