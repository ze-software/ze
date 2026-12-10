// Route Monitoring dedup tests: a body that repeats the one before it in its
// stream is suppressed, and a return to an earlier body is a change.
//
// Related: bmp_events.go -- duplicateUpdate, duplicatePrePolicyOut
// Related: bmp.go -- dedupKey, repeatsPrevious

package bmp

import (
	"bytes"
	"net"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestBMPReturnToAnEarlierBodyReachesTheCollector holds the Route Monitoring
// dedup to the route state a collector tracks, on each of the three streams a
// peer feeds.
//
// VALIDATES: AC-5 -- UPDATEs A, B, A for 10.0.1.0/24, where B changes ORIGIN,
// produce three Route Monitoring messages carrying A, B and A on the
// Adj-RIB-In, post-policy Adj-RIB-Out and pre-policy Adj-RIB-Out streams, and
// an immediate repeat of the last A still produces none.
// PREVENTS: a memo of every body seen, which read the second A as a duplicate
// and left the collector holding B while ze held A. The plugin records no Peer
// Up here, so the Adj-RIB replay cache cannot stand in for the dedup.
func TestBMPReturnToAnEarlierBodyReachesTheCollector(t *testing.T) {
	bodyA, bodyB := dedupBodies()
	for _, stream := range dedupStreams() {
		t.Run(stream.name, func(t *testing.T) {
			server, client := net.Pipe()
			defer closeLog(server, "server")
			defer closeLog(client, "client")

			bp := newPipeSender(client, false)
			bp.setSenderPolicy(policyAll, true, false)

			requireMonitoring(t, server, bp, stream.event(bodyA), bodyA, "the first A of A, B, A")
			requireMonitoring(t, server, bp, stream.event(bodyB), bodyB, "the B of A, B, A")
			requireMonitoring(t, server, bp, stream.event(bodyA), bodyA, "the second A of A, B, A")

			bp.handleStructuredEvent(stream.event(bodyA))
			requireCollectorSilent(t, asyncRead(server), "an immediate repeat of the last body")
		})
	}
}

// TestBMPUpdateNoCollectorSawStillMovesTheMemo holds the dedup memo to the
// UPDATEs that changed a stream while no Route Monitoring carried them.
//
// VALIDATES: AC-5 -- on each stream, A reaches a collector; the collector is
// removed and B arrives; the collector is configured again; A arrives and
// reaches it. The same holds when the policy, or pre-policy Adj-RIB-Out
// monitoring, stops carrying the stream while B arrives.
// PREVENTS: the memo still holding A, so the last A is suppressed and the
// collector holds B while ze holds A. A skipped UPDATE never reached the
// dedup, so nothing told the memo the stream had moved.
func TestBMPUpdateNoCollectorSawStillMovesTheMemo(t *testing.T) {
	bodyA, bodyB := dedupBodies()
	for _, stream := range dedupStreams() {
		t.Run("collector removed: "+stream.name, func(t *testing.T) {
			server, client := net.Pipe()
			defer closeLog(server, "server")
			defer closeLog(client, "client")

			bp := newPipeSender(client, false)
			bp.setSenderPolicy(policyAll, true, false)
			requireMonitoring(t, server, bp, stream.event(bodyA), bodyA, "A before the collector is removed")

			bp.mu.Lock()
			collectors := bp.senders
			bp.senders = nil
			bp.mu.Unlock()
			bp.handleStructuredEvent(stream.event(bodyB))
			bp.mu.Lock()
			bp.senders = collectors
			bp.mu.Unlock()

			requireMonitoring(t, server, bp, stream.event(bodyA), bodyA, "A after B arrived with no collector")
		})
	}

	// The stream stops being carried while B arrives, and is carried again.
	skips := []struct {
		name   string
		event  func(body []byte) *rpc.StructuredEvent
		policy string
		pre    bool
	}{
		{"policy stops streaming adj-rib-out", func(body []byte) *rpc.StructuredEvent {
			return updateEvent(rpc.DirectionSent, body)
		}, policyPrePolicy, true},
		{"policy stops streaming adj-rib-in", func(body []byte) *rpc.StructuredEvent {
			return updateEvent(rpc.DirectionReceived, body)
		}, policyPostPolicy, true},
		{"pre-policy adj-rib-out monitoring off", func(body []byte) *rpc.StructuredEvent {
			return prePolicyOutEvent("10.0.0.1", body, false)
		}, policyAll, false},
	}
	for _, skip := range skips {
		t.Run(skip.name, func(t *testing.T) {
			server, client := net.Pipe()
			defer closeLog(server, "server")
			defer closeLog(client, "client")

			bp := newPipeSender(client, false)
			bp.setSenderPolicy(policyAll, true, false)
			requireMonitoring(t, server, bp, skip.event(bodyA), bodyA, "A while the stream is carried")

			bp.setSenderPolicy(skip.policy, skip.pre, false)
			bp.handleStructuredEvent(skip.event(bodyB))
			bp.setSenderPolicy(policyAll, true, false)

			requireMonitoring(t, server, bp, skip.event(bodyA), bodyA, "A after B arrived uncarried")
		})
	}
}

// dedupBodies returns two UPDATE bodies for 10.0.1.0/24 that differ only in
// ORIGIN: A carries IGP and B carries INCOMPLETE.
func dedupBodies() (bodyA, bodyB []byte) {
	bodyA = buildIPv4TestUpdate()
	bodyB = bytes.Clone(bodyA)
	// Octet 7 is the ORIGIN value: lengths (4), then flags, code and length.
	bodyB[7] = 2 // INCOMPLETE
	return bodyA, bodyB
}

// dedupStreams lists the three Route Monitoring streams a peer feeds, each with
// the event that carries a body on it for peer 10.0.0.1.
func dedupStreams() []struct {
	name  string
	event func(body []byte) *rpc.StructuredEvent
} {
	return []struct {
		name  string
		event func(body []byte) *rpc.StructuredEvent
	}{
		{"adj-rib-in", func(body []byte) *rpc.StructuredEvent {
			return updateEvent(rpc.DirectionReceived, body)
		}},
		{"post-policy adj-rib-out", func(body []byte) *rpc.StructuredEvent {
			return updateEvent(rpc.DirectionSent, body)
		}},
		{"pre-policy adj-rib-out", func(body []byte) *rpc.StructuredEvent {
			return prePolicyOutEvent("10.0.0.1", body, false)
		}},
	}
}

// requireMonitoring delivers se and requires the collector at server to
// receive one Route Monitoring message carrying want. The wait is bounded, so
// a suppressed message fails the test rather than hanging it.
func requireMonitoring(t *testing.T, server net.Conn, bp *bmpPlugin, se *rpc.StructuredEvent, want []byte, what string) {
	t.Helper()
	res := asyncRead(server)
	bp.handleStructuredEvent(se)
	select {
	case got := <-res:
		if got.err != nil {
			t.Fatalf("%s: read: %v", what, got.err)
		}
		rm, ok := got.msg.(*RouteMonitoring)
		if !ok {
			t.Fatalf("%s: collector got %T, want *RouteMonitoring", what, got.msg)
		}
		if !bytes.Equal(rm.BGPUpdate[message.HeaderLen:], want) {
			t.Fatalf("%s: Route Monitoring carries %x, want %x", what, rm.BGPUpdate[message.HeaderLen:], want)
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("%s produced no Route Monitoring, so the collector keeps the superseded route", what)
	}
}

// TestBMPDuplicateUpdateComparesEachStreamWithItsPreviousBody pins what
// duplicateUpdate and duplicatePrePolicyOut compare a body with: the previous
// body of the same stream, and nothing else.
//
// VALIDATES: AC-5 -- received A, B, A is three changes and counts no
// duplicate; the repeat that follows counts one. A body another stream carried
// in between leaves the received stream's previous body in place.
// PREVENTS: an RFC 7854 Section 4.8 Stat Type 13 counter that counts a return
// to an earlier body as a duplicate, and a memo whose streams evict each other.
func TestBMPDuplicateUpdateComparesEachStreamWithItsPreviousBody(t *testing.T) {
	bp := &bmpPlugin{dedupState: make(map[string]map[uint64]struct{}), stopCh: make(chan struct{})}

	for i, body := range [][]byte{statisticsUpdateBody, statisticsUpdateOther, statisticsUpdateBody} {
		if bp.duplicateUpdate(statisticsPeer, true, body) {
			t.Fatalf("received UPDATE %d of A, B, A was read as a duplicate", i+1)
		}
	}
	if count := duplicateCount(bp); count != 0 {
		t.Errorf("counter = %d after A, B, A, want 0: each one changed the route", count)
	}

	// The pre-policy and post-policy Adj-RIB-Out streams carry other bodies;
	// the received stream still holds A as its previous body.
	if bp.duplicatePrePolicyOut(statisticsPeer, statisticsUpdateOther) {
		t.Fatal("the first pre-policy Adj-RIB-Out body was read as a duplicate")
	}
	if bp.duplicateUpdate(statisticsPeer, false, statisticsUpdateOther) {
		t.Fatal("the first post-policy Adj-RIB-Out body was read as a duplicate")
	}
	if !bp.duplicateUpdate(statisticsPeer, true, statisticsUpdateBody) {
		t.Fatal("the repeat of the received A was not read as a duplicate after other streams carried B")
	}
	if count := duplicateCount(bp); count != 1 {
		t.Errorf("counter = %d after one received repeat, want 1", count)
	}
	if !bp.duplicatePrePolicyOut(statisticsPeer, statisticsUpdateOther) {
		t.Error("the repeat of the pre-policy Adj-RIB-Out body was not read as a duplicate")
	}
}
