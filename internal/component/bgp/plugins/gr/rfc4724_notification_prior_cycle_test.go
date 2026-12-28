// Design: docs/guide/graceful-restart.md -- Receiving Speaker procedures
// RFC: standards/rfc/short/rfc4724.md -- Section 4, a session a NOTIFICATION ends
// Overview: gr.go -- handleStructuredState, the session-down sequence
// Related: rfc4724_consecutive_test.go -- the same two drops, both by transport failure
package gr

import (
	"encoding/json"
	"strconv"
	"testing"

	"github.com/stretchr/testify/require"

	_ "github.com/ze-software/ze/internal/component/bgp/plugins/adj_rib_in"
	"github.com/ze-software/ze/internal/component/bgp/retention"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/test/pluginengine"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	// priorCyclePrefix is received on the first connection only.
	priorCyclePrefix = "198.51.100.0/24"
	// refreshedPrefix is received on both connections.
	refreshedPrefix = "198.51.101.0/24"
)

// grReceiveStore runs the registered bgp-adj-rib-in beside the real RIB of
// realGRRIB. It embeds that fixture for the events and the reconnect, over an
// engine of its own. Its queries and its UPDATE are its own, because the
// embedded ones ask bgp-rib.
type grReceiveStore struct {
	realGRRIB
}

// newGRReceiveStore starts the store on rib's source and delivers it every
// retention verdict and cleanup gp emits, in the envelope the engine puts them in.
func newGRReceiveStore(t *testing.T, gp *grPlugin, rib *realGRRIB) *grReceiveStore {
	t.Helper()
	registered := registry.Lookup("bgp-adj-rib-in")
	require.NotNil(t, registered)
	engine := pluginengine.Start(t, pluginengine.TransportWire, registered.RunEngine)
	store := &grReceiveStore{realGRRIB{t: t, ctx: rib.ctx, engine: engine, source: rib.source, session: rib.session}}
	store.receipt = engine.IssueSource(rib.source.peer(), rib.source.owner)
	deliver := func(eventType string) func(string) {
		return func(payload string) {
			encoded, err := json.Marshal(rpc.EventEnvelope{
				Namespace: retention.Namespace, Event: eventType, Payload: json.RawMessage(payload),
			})
			require.NoError(t, err)
			require.NoError(t, engine.Deliver(rib.ctx, string(encoded)))
		}
	}
	gp.emitHook = deliver(retention.EventType)
	gp.cleanupHook = deliver(retention.CleanupEventType)
	store.up(testPeer)
	return store
}

// announce delivers one received IPv4 unicast UPDATE whose NLRI bytes are wire
// and whose prefixes, in the same order, are prefixes.
func (s *grReceiveStore) announce(wire string, prefixes ...string) {
	s.t.Helper()
	fam := family.IPv4Unicast.String()
	s.message++
	s.event(map[string]any{
		"type": "update", "peer-owner": s.source.owner,
		"connection-id": strconv.FormatUint(s.source.connectionID, 10),
		"msg-id":        s.message, "source-receipt": s.receipt, "source-policy-epoch": uint64(5),
		"peer": map[string]any{"remote": map[string]any{"address": s.source.peer(), "as": 65001}, "local": map[string]any{"as": 65000}},
		"raw":  map[string]any{"attributes": grReceivedAttrs, "nlri": map[string]string{fam: wire}},
		"nlri": map[string]any{fam: []map[string]any{{"action": "add", "next-hop": "192.0.2.1", "nlri": prefixes}}},
	})
}

// requireHeld checks how many routes the store holds for exactly prefix. The
// count asks for no best-path verdict, so the store answers it alone.
func (s *grReceiveStore) requireHeld(prefix string, want int, why string) {
	s.t.Helper()
	raw, err := s.engine.ExecutePeerPipe(s.ctx, "request bgp adj-rib-in query-routes", nil, "*", []rpc.PipeOperation{
		{Name: "limit", Args: []string{"exact", prefix}},
		{Name: "count"},
	})
	require.NoError(s.t, err)
	var answer struct {
		Count *int `json:"count"`
	}
	require.NoError(s.t, json.Unmarshal(raw, &answer))
	require.NotNil(s.t, answer.Count, "the store answers a count: %s", raw)
	require.Equal(s.t, want, *answer.Count, "%s: %s", prefix, why)
}

// VALIDATES: RFC 4724 Section 4 -- "the normal BGP procedures MUST be followed when
// the TCP session terminates due to the sending or receiving of a BGP NOTIFICATION
// message", for the routes an earlier restart retained as well as for those of the
// session that ended.
// PREVENTS: a route retained from the first connection outliving the NOTIFICATION
// that ends the second. bgp-rib frees everything the peer owns at its own DOWN, so
// its final state cannot show this. bgp-adj-rib-in frees only the connection that
// ended, and bgp-rib still holds the route between GR's DOWN and its own, so the
// test looks at those two places.
//
// RFC requirement: RFC4724-4-2 positive -- after a transport failure retained two routes and the peer reconnected and sent one of them again, a down with reason rpc.ReasonNotification leaves neither route in bgp-rib nor in bgp-adj-rib-in, and the route still stale from the first connection is gone from both before either handles that down.
func TestRFC4724NotificationDropsRoutesRetainedFromAPriorRestart(t *testing.T) {
	gp, rib := newGRWithRealRIB(t)
	store := newGRReceiveStore(t, gp, rib)
	gp.peerCaps[rib.source.owner] = testCap(120, famIPv4, famIPv6)
	rib.received("18c6336418c63365", grReceivedAttrs)
	store.announce("18c6336418c63365", priorCyclePrefix, refreshedPrefix)

	gp.handleStateEvent(rib.source, map[string]any{"state": "down", "reason": rpc.ReasonTCPFailure})
	rib.down()
	store.down()
	for _, prefix := range []string{priorCyclePrefix, refreshedPrefix} {
		rib.requireStale(prefix, 1)
		store.requireHeld(prefix, 1, "the transport failure retains it")
	}

	successor := grFixtureSource(t, testPeer, 701, 42)
	gp.recordSentLLGR(successor, nil)
	peerCap := testCap(120, famIPv4, famIPv6)
	peerCap.connectionID = successor.connectionID
	gp.peerCaps[successor.owner] = peerCap
	gp.handleStateEvent(successor, map[string]any{"state": "up"})
	rib.reconnect(successor, 142)
	store.reconnect(successor, 142)
	rib.received("18c63365", grReceivedAttrs)
	store.announce("18c63365", refreshedPrefix)
	rib.requireStale(priorCyclePrefix, 1)
	requireFresh(t, rib, refreshedPrefix)
	store.requireHeld(priorCyclePrefix, 1, "the reconnect keeps it until End-of-RIB")
	store.requireHeld(refreshedPrefix, 1, "the second connection sent it")

	gp.handleStateEvent(successor, map[string]any{"state": "down", "reason": rpc.ReasonNotification})
	require.Empty(t, rib.routes(priorCyclePrefix), "GR drops the earlier restart's route from bgp-rib")
	store.requireHeld(priorCyclePrefix, 0, "GR drops the earlier restart's route from bgp-adj-rib-in")

	rib.state("down", rpc.ReasonNotification)
	store.state("down", rpc.ReasonNotification)
	for _, prefix := range []string{priorCyclePrefix, refreshedPrefix} {
		require.Empty(t, rib.routes(prefix), "a NOTIFICATION retains nothing: %s", prefix)
		store.requireHeld(prefix, 0, "a NOTIFICATION retains nothing")
	}
}
