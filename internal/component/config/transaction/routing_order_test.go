// Design: docs/architecture/config/apply-ordering.md -- Phase 5a/5b split, management boundary hook, and staggered routing apply
// Related: solver.go -- TopologicalSortWithPriorities, ManagementBoundaryIndex, RoutingBoundaryIndex
// Related: executor.go -- OperationExecutor management hook, routing stagger, and unstaggered rollback
// Related: orchestrator_budget.go -- RoutingStaggerAllowance and unstaggered rollback budget

package transaction

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/clock"
	"github.com/ze-software/ze/internal/core/instancekey"
)

// fakeStaggerClock implements clock.Clock deterministically for stagger tests.
// When autoAdvance is true, NewTimer records the requested duration, advances
// virtual time immediately, and delivers a tick with zero wall-clock wait.
// When autoAdvance is false, NewTimer blocks until Advance fires it or Stop is
// called, letting tests cancel contexts deterministically mid-stagger.
type fakeStaggerClock struct {
	mu           sync.Mutex
	now          time.Time
	autoAdvance  bool
	waits        []time.Duration
	timers       []*fakeStaggerTimer
	timerCreated chan time.Duration
}

type fakeStaggerTimer struct {
	clk     *fakeStaggerClock
	ch      chan time.Time
	fireAt  time.Time
	fired   bool
	stopped bool
}

func newFakeStaggerClock(autoAdvance bool) *fakeStaggerClock {
	return &fakeStaggerClock{
		now:          time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC),
		autoAdvance:  autoAdvance,
		timerCreated: make(chan time.Duration, 16),
	}
}

func (c *fakeStaggerClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *fakeStaggerClock) Advance(d time.Duration) {
	c.mu.Lock()
	c.now = c.now.Add(d)
	now := c.now
	var ready []*fakeStaggerTimer
	for _, t := range c.timers {
		if t.stopped || t.fired || now.Before(t.fireAt) {
			continue
		}
		t.fired = true
		ready = append(ready, t)
	}
	c.mu.Unlock()

	for _, t := range ready {
		select {
		case t.ch <- now:
		default:
		}
	}
}

func (c *fakeStaggerClock) Waits() []time.Duration {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]time.Duration, len(c.waits))
	copy(out, c.waits)
	return out
}

func (c *fakeStaggerClock) Sleep(d time.Duration) {
	c.Advance(d)
}

func (c *fakeStaggerClock) After(d time.Duration) <-chan time.Time {
	return c.NewTimer(d).C()
}

func (c *fakeStaggerClock) AfterFunc(d time.Duration, f func()) clock.Timer {
	c.mu.Lock()
	c.waits = append(c.waits, d)
	if c.autoAdvance {
		c.now = c.now.Add(d)
	}
	c.mu.Unlock()
	if f != nil {
		f()
	}
	return &fakeStaggerTimer{clk: c, stopped: true}
}

func (c *fakeStaggerClock) NewTimer(d time.Duration) clock.Timer {
	c.mu.Lock()
	c.waits = append(c.waits, d)
	ch := make(chan time.Time, 1)
	if c.autoAdvance {
		c.now = c.now.Add(d)
		now := c.now
		c.mu.Unlock()
		ch <- now
		return &fakeStaggerTimer{clk: c, ch: ch, fireAt: now, fired: true}
	}
	tm := &fakeStaggerTimer{clk: c, ch: ch, fireAt: c.now.Add(d)}
	c.timers = append(c.timers, tm)
	c.mu.Unlock()
	select {
	case c.timerCreated <- d:
	default:
	}
	return tm
}

func (c *fakeStaggerClock) NewTicker(time.Duration) clock.Ticker {
	return &fakeStaggerTicker{ch: make(chan time.Time)}
}

func (t *fakeStaggerTimer) Stop() bool {
	t.clk.mu.Lock()
	defer t.clk.mu.Unlock()
	if t.stopped || t.fired {
		return false
	}
	t.stopped = true
	return true
}

func (t *fakeStaggerTimer) Reset(d time.Duration) bool {
	t.clk.mu.Lock()
	defer t.clk.mu.Unlock()
	wasActive := !t.stopped && !t.fired
	t.stopped = false
	t.fired = false
	t.fireAt = t.clk.now.Add(d)
	return wasActive
}

func (t *fakeStaggerTimer) C() <-chan time.Time { return t.ch }

type fakeStaggerTicker struct {
	ch chan time.Time
}

func (t *fakeStaggerTicker) Stop()               {}
func (t *fakeStaggerTicker) C() <-chan time.Time { return t.ch }

const (
	testRoutingOwnerStatic = "static"
	testRoutingOwnerBGP    = "bgp"
	testRoutingOwnerRSVPTE = "rsvp-te"
	testRoutingOwnerOSPF   = "ospf"
	testRoutingOwnerISIS   = "isis"
	testOwnerIface         = "interface"
	testOwnerRIB           = "rib"
	testOwnerPolicy        = "policy"
	testOwnerDHCP          = "dhcp"
	testOpDHCPStart        = ConfigOperationType("dhcp-start-pool")
	testOpReconcilePeers   = ConfigOperationType("reconcile-peers")
)

// TestSolverPhase5aAnd5bRoutingDistanceOrder verifies that
// TopologicalSortWithPriorities preserves Zone 1 (binder stops, including
// disturbed routing protocol stops) and Zone 2 (addressing) ahead of Zone 3,
// then splits Zone 3 into Phase 5a (non-routing coarse sections and decomposed
// starts) followed by Phase 5b (routing protocol owner groups ordered by
// ascending (RoutingPriority, ownerName), preserving intra-protocol edges).
//
// VALIDATES: Zone 1 -> Zone 2 -> Phase 5a -> Phase 5b distance ordering,
// distance-0 routing participation via IsRouting, tie-breaking by owner name,
// eBGP vs iBGP priority shifts, boundary helpers, and conflict rejection.
// PREVENTS: Routing protocols applying before non-routing prerequisites,
// alphabetical ordering overriding RIB distance, or disturbed-address BGP stops
// moving out of Zone 1.
func TestSolverPhase5aAnd5bRoutingDistanceOrder(t *testing.T) {
	t.Parallel()

	t.Run("zones_1_2_5a_5b_with_ebgp_and_internal_bgp_edges", func(t *testing.T) {
		t.Parallel()

		ops := []ConfigOperation{
			// Decomposed routing protocol (bgp): disturbed stop (Zone 1) + two
			// Phase 5b starts with an internal dependency edge add -> reconcile.
			{
				ID: "bgp-reconcile-peers", Owner: testRoutingOwnerBGP, Root: testRoutingOwnerBGP,
				Type: testOpReconcilePeers, Verb: VerbModify,
				Target:   ResourceRef{Kind: ResourcePeer, Peer: "global"},
				Consumes: []ResourceRef{{Kind: ResourcePeer, Peer: "edge"}},
			},
			{
				ID: "bgp-add-peer", Owner: testRoutingOwnerBGP, Root: testRoutingOwnerBGP,
				Type: testOpAddPeer, Verb: VerbCreate,
				Target:   ResourceRef{Kind: ResourcePeer, Peer: "edge"},
				Produces: []ResourceRef{{Kind: ResourcePeer, Peer: "edge"}},
				Consumes: []ResourceRef{{Kind: ResourceAddress, Address: "192.0.2.1/32"}},
			},
			{
				ID: "bgp-remove-peer", Owner: testRoutingOwnerBGP, Root: testRoutingOwnerBGP,
				Type: testOpRemovePeer, Verb: VerbDestroy,
				Target:   ResourceRef{Kind: ResourcePeer, Peer: "edge"},
				Consumes: []ResourceRef{{Kind: ResourceAddress, Address: "192.0.2.1/32"}},
			},
			// Zone 2 addressing move: remove then add.
			{
				ID: "iface-add-addr", Owner: testOwnerIface, Root: testOwnerIface,
				Type: testOpAddAddress, Verb: VerbCreate,
				Target:   ResourceRef{Kind: ResourceAddress, Interface: "eth1", Address: "192.0.2.1/32"},
				Produces: []ResourceRef{{Kind: ResourceAddress, Address: "192.0.2.1/32"}},
			},
			{
				ID: "iface-remove-addr", Owner: testOwnerIface, Root: testOwnerIface,
				Type: testOpRemoveAddress, Verb: VerbDestroy,
				Target:   ResourceRef{Kind: ResourceAddress, Interface: "eth0", Address: "192.0.2.1/32"},
				Produces: []ResourceRef{{Kind: ResourceAddress, Address: "192.0.2.1/32"}},
			},
			// Non-routing decomposed start (Phase 5a).
			{
				ID: "dhcp-start", Owner: testOwnerDHCP, Root: testOwnerDHCP,
				Type: testOpDHCPStart, Verb: VerbCreate,
				Target:   ResourceRef{Kind: ResourceListener, Address: "192.0.2.1", Port: 67},
				Consumes: []ResourceRef{{Kind: ResourceAddress, Address: "192.0.2.1/32"}},
			},
			// Coarse sections in alphabetical order (as participantsWithoutOperations emits).
			{ID: "section-apply-isis", Owner: testRoutingOwnerISIS, Type: OperationSectionApply},
			{ID: "section-apply-ospf", Owner: testRoutingOwnerOSPF, Type: OperationSectionApply},
			{ID: "section-apply-policy", Owner: testOwnerPolicy, Type: OperationSectionApply},
			{ID: "section-apply-rib", Owner: testOwnerRIB, Type: OperationSectionApply},
			{ID: "section-apply-rsvp-te", Owner: testRoutingOwnerRSVPTE, Type: OperationSectionApply},
			{ID: "section-apply-static", Owner: testRoutingOwnerStatic, Type: OperationSectionApply},
		}

		participants := []Participant{
			{Name: testOwnerIface, Scope: instancekey.Default()},
			{Name: testOwnerPolicy, Scope: instancekey.Default()},
			{Name: testOwnerRIB, Scope: instancekey.Default()},
			{Name: testOwnerDHCP, Scope: instancekey.Default()},
			{Name: testRoutingOwnerStatic, Scope: instancekey.Default(), RoutingPriority: 10, IsRouting: true},
			{Name: testRoutingOwnerBGP, Scope: instancekey.Default(), RoutingPriority: 20, IsRouting: true},
			{Name: testRoutingOwnerRSVPTE, Scope: instancekey.Default(), RoutingPriority: 100, IsRouting: true},
			{Name: testRoutingOwnerOSPF, Scope: instancekey.Default(), RoutingPriority: 110, IsRouting: true},
			{Name: testRoutingOwnerISIS, Scope: instancekey.Default(), RoutingPriority: 115, IsRouting: true},
		}
		priorities := RoutingPrioritiesFromParticipants(participants)

		graph, err := BuildOperationGraph(ops, survivingAddressRule())
		require.NoError(t, err)

		sorted, err := TopologicalSortWithPriorities(graph, priorities)
		require.NoError(t, err)

		want := []string{
			// Zone 1
			"bgp-remove-peer",
			// Zone 2
			"iface-remove-addr",
			"iface-add-addr",
			// Phase 5a: non-routing coarse sections, then non-routing decomposed starts
			"section-apply-policy",
			"section-apply-rib",
			"dhcp-start",
			// Phase 5b: ascending (RoutingPriority, owner) preserving bgp internal edge
			"section-apply-static",
			"bgp-add-peer",
			"bgp-reconcile-peers",
			"section-apply-rsvp-te",
			"section-apply-ospf",
			"section-apply-isis",
		}
		assert.Equal(t, want, operationIDs(sorted))
		assert.Equal(t, 3, ManagementBoundaryIndex(sorted))
		assert.Equal(t, 6, RoutingBoundaryIndex(sorted, priorities))
	})

	t.Run("ibgp_distance_places_bgp_after_isis_and_ties_break_by_owner_name", func(t *testing.T) {
		t.Parallel()

		ops := []ConfigOperation{
			{ID: "section-apply-zero", Owner: "zero-proto", Type: OperationSectionApply},
			{ID: "section-apply-rsvp-te", Owner: testRoutingOwnerRSVPTE, Type: OperationSectionApply},
			{ID: "section-apply-ospf", Owner: testRoutingOwnerOSPF, Type: OperationSectionApply},
			{ID: "section-apply-isis", Owner: testRoutingOwnerISIS, Type: OperationSectionApply},
			{ID: "section-apply-rib", Owner: testOwnerRIB, Type: OperationSectionApply},
			{
				ID: "bgp-add-peer", Owner: testRoutingOwnerBGP, Root: testRoutingOwnerBGP,
				Type: testOpAddPeer, Verb: VerbCreate,
				Target:   ResourceRef{Kind: ResourcePeer, Peer: "ibgp-1"},
				Produces: []ResourceRef{{Kind: ResourcePeer, Peer: "ibgp-1"}},
			},
		}
		participants := []Participant{
			{Name: testOwnerRIB, Scope: instancekey.Default()}, // Zero-value non-routing -> Phase 5a.
			{Name: "zero-proto", Scope: instancekey.Default(), RoutingPriority: 0, IsRouting: true},
			{Name: testRoutingOwnerRSVPTE, Scope: instancekey.Default(), RoutingPriority: 100}, // Positive RoutingPriority alone marks routing.
			{Name: testRoutingOwnerOSPF, Scope: instancekey.Default(), RoutingPriority: 100},   // Ties with rsvp-te -> "ospf" < "rsvp-te".
			{Name: testRoutingOwnerISIS, Scope: instancekey.Default(), RoutingPriority: 115},
			{Name: testRoutingOwnerBGP, Scope: instancekey.Default(), RoutingPriority: 200},
		}
		priorities := RoutingPrioritiesFromParticipants(participants)
		require.NotContains(t, priorities, testOwnerRIB)
		require.Contains(t, priorities, "zero-proto")
		assert.Equal(t, 0, priorities["zero-proto"])

		graph, err := BuildOperationGraph(ops, nil)
		require.NoError(t, err)

		sorted, err := TopologicalSortWithPriorities(graph, priorities)
		require.NoError(t, err)

		want := []string{
			"section-apply-rib",
			"section-apply-zero",
			"section-apply-ospf",
			"section-apply-rsvp-te",
			"section-apply-isis",
			"bgp-add-peer",
		}
		assert.Equal(t, want, operationIDs(sorted))
		assert.Equal(t, 0, ManagementBoundaryIndex(sorted))
		assert.Equal(t, 1, RoutingBoundaryIndex(sorted, priorities))
	})

	t.Run("cross_owner_edge_conflicting_with_routing_priority_fails_closed", func(t *testing.T) {
		t.Parallel()

		ops := []ConfigOperation{
			{
				ID: "isis-produce", Owner: testRoutingOwnerISIS, Root: testRoutingOwnerISIS,
				Type: testOpAddPeer, Verb: VerbCreate,
				Target:   ResourceRef{Kind: ResourcePeer, Peer: "p1"},
				Produces: []ResourceRef{{Kind: ResourcePeer, Peer: "p1"}},
			},
			{
				ID: "bgp-consume", Owner: testRoutingOwnerBGP, Root: testRoutingOwnerBGP,
				Type: testOpReconcilePeers, Verb: VerbModify,
				Target:   ResourceRef{Kind: ResourcePeer, Peer: "p2"},
				Consumes: []ResourceRef{{Kind: ResourcePeer, Peer: "p1"}},
			},
		}
		graph, err := BuildOperationGraph(ops, nil)
		require.NoError(t, err)

		_, err = TopologicalSortWithPriorities(graph, RoutingPriorities{
			testRoutingOwnerBGP:  20,
			testRoutingOwnerISIS: 115,
		})
		require.ErrorIs(t, err, ErrOperationCycle)
	})
}

// TestSolverPlacesDependentsOfRoutingOperations verifies where a non-routing
// operation that waits for a routing one is placed, through the same graph and
// sort a live commit runs.
//
// VALIDATES: a non-routing operation that consumes what a routing operation
// produces runs after it, directly or through another non-routing operation,
// and before the next routing owner; an independent one stays in Phase 5a; a
// real cycle through a routing operation is refused, and so is a consumer of a
// started protocol that runs before that protocol can activate.
// PREVENTS: a process that consumes a BGP peer refusing every reload that edits
// the peer with "routing priority conflicts with dependency"
// (test/reload/rfc8212-import-rollback.ci).
func TestSolverPlacesDependentsOfRoutingOperations(t *testing.T) {
	t.Parallel()

	const (
		kindRecord  = ResourceKind("test-record")
		ownerWriter = "writer"
	)
	peerRef := func(name string) ResourceRef { return ResourceRef{Kind: ResourcePeer, Peer: name} }
	recordRef := func(name string) ResourceRef { return ResourceRef{Kind: kindRecord, Name: name} }
	bgpPeer := ConfigOperation{
		ID: "bgp-modify-peer", Owner: testRoutingOwnerBGP, Root: testRoutingOwnerBGP,
		Type: testOpReconcilePeers, Verb: VerbModify,
		Target: peerRef("edge"), Produces: []ResourceRef{peerRef("edge")},
	}
	record := func(id string, produces, consumes []ResourceRef) ConfigOperation {
		return ConfigOperation{
			ID: id, Owner: ownerWriter, Root: ownerWriter, Type: "write-record", Verb: VerbModify,
			Target: recordRef(id), Produces: produces, Consumes: consumes,
		}
	}
	section := func(owner string) ConfigOperation {
		return ConfigOperation{ID: "section-apply-" + owner, Owner: owner, Type: OperationSectionApply}
	}
	priorities := RoutingPriorities{testRoutingOwnerStatic: 10, testRoutingOwnerBGP: 20, testRoutingOwnerOSPF: 110}

	tests := []struct {
		name string
		ops  []ConfigOperation
		want []string
	}{
		{
			name: "direct_dependent_runs_after_the_peer_and_before_the_next_protocol",
			ops: []ConfigOperation{
				record("after-peer", nil, []ResourceRef{peerRef("edge")}),
				record("independent", nil, nil),
				bgpPeer,
				section(testRoutingOwnerOSPF), section(testOwnerRIB), section(testRoutingOwnerStatic),
			},
			want: []string{
				"section-apply-rib", "independent",
				"section-apply-static",
				"bgp-modify-peer", "after-peer",
				"section-apply-ospf",
			},
		},
		{
			name: "transitive_dependent_runs_after_the_operation_between",
			ops: []ConfigOperation{
				record("last", nil, []ResourceRef{recordRef("middle")}),
				record("middle", []ResourceRef{recordRef("middle")}, []ResourceRef{peerRef("edge")}),
				bgpPeer,
				section(testRoutingOwnerOSPF),
			},
			want: []string{"bgp-modify-peer", "middle", "last", "section-apply-ospf"},
		},
		{
			name: "non_routing_operation_between_two_of_one_protocol",
			ops: []ConfigOperation{
				{
					ID: "bgp-reconcile", Owner: testRoutingOwnerBGP, Root: testRoutingOwnerBGP,
					Type: testOpReconcilePeers, Verb: VerbModify,
					Target: peerRef("global"), Consumes: []ResourceRef{recordRef("middle")},
				},
				record("middle", []ResourceRef{recordRef("middle")}, []ResourceRef{peerRef("edge")}),
				bgpPeer,
			},
			want: []string{"bgp-modify-peer", "middle", "bgp-reconcile"},
		},
		{
			name: "dependents_of_a_protocol_the_reload_started_run_after_its_activation",
			ops: []ConfigOperation{
				record("last", nil, []ResourceRef{recordRef("middle")}),
				record("middle", []ResourceRef{recordRef("middle")}, []ResourceRef{peerRef("edge")}),
				record("independent", nil, nil),
				SectionApplyNode(testRoutingOwnerBGP, []ResourceRef{peerRef("edge")}),
				section(testRoutingOwnerOSPF), section(testRoutingOwnerStatic),
			},
			want: []string{
				"independent",
				"section-apply-static",
				"section-apply-bgp", "middle", "last",
				"section-apply-ospf",
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			graph, err := BuildOperationGraph(tt.ops, nil)
			require.NoError(t, err)
			sorted, err := TopologicalSortWithPriorities(graph, priorities)
			require.NoError(t, err)
			assert.Equal(t, tt.want, operationIDs(sorted))
		})
	}

	t.Run("real_cycle_through_a_routing_operation_is_refused", func(t *testing.T) {
		t.Parallel()
		peer := bgpPeer
		peer.Consumes = []ResourceRef{recordRef("needed-by-peer")}
		graph, err := BuildOperationGraph([]ConfigOperation{
			peer,
			record("needs-peer", []ResourceRef{recordRef("needed-by-peer")}, []ResourceRef{peerRef("edge")}),
		}, nil)
		require.NoError(t, err)
		_, err = TopologicalSortWithPriorities(graph, priorities)
		require.ErrorIs(t, err, ErrOperationCycle)
	})

	consumer := func(owner string, target ResourceRef) ConfigOperation {
		return ConfigOperation{
			ID: "consumer", Owner: owner, Root: owner, Type: "write-record", Verb: VerbCreate,
			Target: target, Consumes: []ResourceRef{peerRef("edge")},
		}
	}
	for name, op := range map[string]ConfigOperation{
		"consumer_that_adds_addressing_is_refused":   consumer(ownerWriter, ResourceRef{Kind: ResourceAddress, Address: "192.0.2.1/24"}),
		"consumer_of_an_earlier_protocol_is_refused": consumer(testRoutingOwnerStatic, recordRef("static-route")),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			graph, err := BuildOperationGraph([]ConfigOperation{
				op, SectionApplyNode(testRoutingOwnerBGP, []ResourceRef{peerRef("edge")}),
			}, nil)
			require.NoError(t, err)
			_, err = TopologicalSortWithPriorities(graph, priorities)
			require.ErrorIs(t, err, ErrOperationCycle)
			require.ErrorContains(t, err, "section-apply-bgp -> consumer")
		})
	}
}

// TestExecutorManagementHookAndRoutingStagger verifies OperationExecutor's
// Zone 2 -> Zone 3 ManagementApplyHook invocation, nil-hook skip, hook-failure
// rollback, and start-to-start Phase 5b routing stagger across all boundary
// conditions using a deterministic fake clock.
//
// VALIDATES: AC-4, AC-5, and numeric boundary cases (0ms/999ms/1000ms/1500ms
// apply duration vs 1s stagger; 0/1/multi routing owners; 0s intra-protocol).
// PREVENTS: Management running after routing, stagger sleeping after apply
// finishes instead of start-to-start, or extra stagger within one protocol.
func TestExecutorManagementHookAndRoutingStagger(t *testing.T) {
	t.Parallel()

	t.Run("zone2_to_zone3_hook_and_start_to_start_stagger", func(t *testing.T) {
		t.Parallel()

		gw := newTestGateway()
		clk := newFakeStaggerClock(true)
		t0 := clk.Now()

		executor := NewOperationExecutor(gw, "tx-mgmt-stagger")
		executor.SetClock(clk)
		executor.SetRoutingStagger(time.Second)
		executor.SetRoutingPriorities(RoutingPriorities{
			testRoutingOwnerStatic: 10,
			testRoutingOwnerBGP:    20,
			testRoutingOwnerOSPF:   110,
		})
		executor.SetSectionDiffs(func(name string) ([]DiffSection, bool) {
			return []DiffSection{{Root: name}}, true
		})

		type eventRecord struct {
			name string
			at   time.Duration
		}
		var timeline []eventRecord
		record := func(name string) {
			timeline = append(timeline, eventRecord{name: name, at: clk.Now().Sub(t0)})
		}

		// Register operation handlers; bgp takes two operations (300ms + 200ms = 500ms total)
		// to prove 0s intra-protocol stagger and 500ms remaining wait before ospf.
		subscribeOpOK := func(owner string, dur time.Duration) {
			gw.SubscribeConfigEvent(EventOperationApplyFor(owner), func(payload []byte) {
				var ev ConfigOperationApplyEvent
				require.NoError(t, json.Unmarshal(payload, &ev))
				record(ev.Operation.ID)
				if dur > 0 {
					clk.Advance(dur)
				}
				ackPayload, err := json.Marshal(ConfigOperationApplyAck{
					TransactionID: ev.TransactionID,
					Plugin:        ev.Operation.Owner,
					OperationID:   ev.Operation.ID,
					Status:        CodeOK,
				})
				require.NoError(t, err)
				gw.mustEmit(EventOperationApplyOK, ackPayload)
			})
		}
		subscribeSectionOK := func(owner string, dur time.Duration) {
			gw.SubscribeConfigEvent(EventApplyFor(owner), func(payload []byte) {
				var ev ApplyEvent
				require.NoError(t, json.Unmarshal(payload, &ev))
				record("section-" + owner)
				if dur > 0 {
					clk.Advance(dur)
				}
				ackPayload, err := json.Marshal(ApplyAck{
					TransactionID: ev.TransactionID,
					Plugin:        owner,
					Status:        CodeOK,
				})
				require.NoError(t, err)
				gw.mustEmit(EventApplyOK, ackPayload)
			})
		}

		subscribeOpOK(testOwnerIface, 0)
		subscribeOpOK(testRoutingOwnerBGP, 250*time.Millisecond)
		subscribeSectionOK(testOwnerRIB, 0)
		subscribeSectionOK(testRoutingOwnerStatic, 100*time.Millisecond)
		subscribeSectionOK(testRoutingOwnerOSPF, 0)

		undoCalled := false
		executor.SetManagementApplyHook(func(context.Context) (func(context.Context) error, error) {
			record("management-apply")
			return func(context.Context) error {
				undoCalled = true
				return nil
			}, nil
		})

		ops := []ConfigOperation{
			// Zone 1: bgp stop must NOT trigger routing stagger or set lastRoutingOwner.
			{ID: "bgp-remove-peer", Owner: testRoutingOwnerBGP, Type: testOpRemovePeer, Verb: VerbDestroy, Target: ResourceRef{Kind: ResourcePeer, Peer: "edge"}},
			// Zone 2: addressing.
			{ID: "iface-add-addr", Owner: testOwnerIface, Type: testOpAddAddress, Verb: VerbCreate, Target: ResourceRef{Kind: ResourceAddress, Interface: "eth0", Address: "192.0.2.1/32"}},
			// Phase 5a: non-routing coarse section.
			{ID: "section-apply-rib", Owner: testOwnerRIB, Type: OperationSectionApply},
			// Phase 5b: static (100ms), bgp (2 ops x 250ms = 500ms), ospf (0ms).
			{ID: "section-apply-static", Owner: testRoutingOwnerStatic, Type: OperationSectionApply},
			{ID: "bgp-add-peer", Owner: testRoutingOwnerBGP, Type: testOpAddPeer, Verb: VerbCreate, Target: ResourceRef{Kind: ResourcePeer, Peer: "edge"}},
			{ID: "bgp-reconcile-peers", Owner: testRoutingOwnerBGP, Type: testOpReconcilePeers, Verb: VerbModify, Target: ResourceRef{Kind: ResourcePeer, Peer: "global"}},
			{ID: "section-apply-ospf", Owner: testRoutingOwnerOSPF, Type: OperationSectionApply},
		}

		require.NoError(t, executor.Execute(context.Background(), ops))
		assert.False(t, undoCalled)
		assert.NotNil(t, executor.ManagementUndo())

		// bgp-remove-peer takes 250ms in Zone 1, so Zone 2 and Phase 5a and static
		// all start at T+250ms; static runs 100ms (to 350ms), so wait before bgp is 900ms
		// (bgp starts at 1250ms); bgp runs 2 ops x 250ms (starts at 1250ms and 1500ms,
		// finishes at 1750ms), so wait before ospf is 500ms (ospf starts at 2250ms).
		want := []eventRecord{
			{name: "bgp-remove-peer", at: 0},
			{name: "iface-add-addr", at: 250 * time.Millisecond},
			{name: "management-apply", at: 250 * time.Millisecond},
			{name: "section-rib", at: 250 * time.Millisecond},
			{name: "section-static", at: 250 * time.Millisecond},
			{name: "bgp-add-peer", at: 1250 * time.Millisecond},
			{name: "bgp-reconcile-peers", at: 1500 * time.Millisecond},
			{name: "section-ospf", at: 2250 * time.Millisecond},
		}
		assert.Equal(t, want, timeline)
		assert.Equal(t, []time.Duration{900 * time.Millisecond, 500 * time.Millisecond}, clk.Waits())
	})

	t.Run("stagger_duration_boundaries_0ms_999ms_1000ms_1500ms", func(t *testing.T) {
		t.Parallel()

		cases := []struct {
			name        string
			applyDur    time.Duration
			wantWaits   []time.Duration
			wantSecondT time.Duration
		}{
			{
				name:        "0ms_apply_waits_1000ms",
				applyDur:    0,
				wantWaits:   []time.Duration{time.Second},
				wantSecondT: time.Second,
			},
			{
				name:        "999ms_apply_waits_1ms",
				applyDur:    999 * time.Millisecond,
				wantWaits:   []time.Duration{time.Millisecond},
				wantSecondT: time.Second,
			},
			{
				name:        "1000ms_apply_waits_0ms",
				applyDur:    time.Second,
				wantWaits:   []time.Duration{},
				wantSecondT: time.Second,
			},
			{
				name:        "1500ms_apply_waits_0ms",
				applyDur:    1500 * time.Millisecond,
				wantWaits:   []time.Duration{},
				wantSecondT: 1500 * time.Millisecond,
			},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()

				gw := newTestGateway()
				clk := newFakeStaggerClock(true)
				t0 := clk.Now()

				executor := NewOperationExecutor(gw, "tx-boundary-"+tc.name)
				executor.SetClock(clk)
				executor.SetRoutingStagger(time.Second)
				executor.SetRoutingPriorities(RoutingPriorities{
					testRoutingOwnerStatic: 10,
					testRoutingOwnerOSPF:   110,
				})
				executor.SetSectionDiffs(func(name string) ([]DiffSection, bool) {
					return []DiffSection{{Root: name}}, true
				})

				var secondStart time.Duration
				gw.SubscribeConfigEvent(EventApplyFor(testRoutingOwnerStatic), func(payload []byte) {
					var ev ApplyEvent
					require.NoError(t, json.Unmarshal(payload, &ev))
					clk.Advance(tc.applyDur)
					ack, err := json.Marshal(ApplyAck{TransactionID: ev.TransactionID, Plugin: testRoutingOwnerStatic, Status: CodeOK})
					require.NoError(t, err)
					gw.mustEmit(EventApplyOK, ack)
				})
				gw.SubscribeConfigEvent(EventApplyFor(testRoutingOwnerOSPF), func(payload []byte) {
					var ev ApplyEvent
					require.NoError(t, json.Unmarshal(payload, &ev))
					secondStart = clk.Now().Sub(t0)
					ack, err := json.Marshal(ApplyAck{TransactionID: ev.TransactionID, Plugin: testRoutingOwnerOSPF, Status: CodeOK})
					require.NoError(t, err)
					gw.mustEmit(EventApplyOK, ack)
				})

				ops := []ConfigOperation{
					{ID: "section-apply-static", Owner: testRoutingOwnerStatic, Type: OperationSectionApply},
					{ID: "section-apply-ospf", Owner: testRoutingOwnerOSPF, Type: OperationSectionApply},
				}
				require.NoError(t, executor.Execute(context.Background(), ops))
				assert.Equal(t, tc.wantWaits, clk.Waits())
				assert.Equal(t, tc.wantSecondT, secondStart)
			})
		}
	})

	t.Run("zero_and_single_routing_owner_incur_zero_stagger_and_nil_hook_skipped", func(t *testing.T) {
		t.Parallel()

		gw := newTestGateway()
		clk := newFakeStaggerClock(true)

		executor := NewOperationExecutor(gw, "tx-single-routing")
		executor.SetClock(clk)
		executor.SetRoutingStagger(time.Second)
		executor.SetRoutingPriorities(RoutingPriorities{testRoutingOwnerOSPF: 110})
		executor.SetSectionDiffs(func(name string) ([]DiffSection, bool) {
			return []DiffSection{{Root: name}}, true
		})

		var applied []string
		for _, owner := range []string{testOwnerRIB, testRoutingOwnerOSPF} {
			o := owner
			gw.SubscribeConfigEvent(EventApplyFor(o), func(payload []byte) {
				var ev ApplyEvent
				require.NoError(t, json.Unmarshal(payload, &ev))
				applied = append(applied, o)
				ack, err := json.Marshal(ApplyAck{TransactionID: ev.TransactionID, Plugin: o, Status: CodeOK})
				require.NoError(t, err)
				gw.mustEmit(EventApplyOK, ack)
			})
		}

		ops := []ConfigOperation{
			{ID: "section-apply-rib", Owner: testOwnerRIB, Type: OperationSectionApply},
			{ID: "section-apply-ospf", Owner: testRoutingOwnerOSPF, Type: OperationSectionApply},
		}
		require.NoError(t, executor.Execute(context.Background(), ops))
		assert.Equal(t, []string{testOwnerRIB, testRoutingOwnerOSPF}, applied)
		assert.Empty(t, clk.Waits())
	})

	t.Run("management_hook_runs_with_zero_zone12_or_zero_zone3_or_empty_ops", func(t *testing.T) {
		t.Parallel()

		cases := []struct {
			name string
			ops  []ConfigOperation
		}{
			{name: "empty_ops", ops: nil},
			{
				name: "zone2_only_no_zone3",
				ops: []ConfigOperation{
					{ID: "iface-add-addr", Owner: testOwnerIface, Type: testOpAddAddress, Verb: VerbCreate, Target: ResourceRef{Kind: ResourceAddress, Interface: "eth0", Address: "192.0.2.1/32"}},
				},
			},
			{
				name: "zone3_only_no_zone12",
				ops: []ConfigOperation{
					{ID: "section-apply-rib", Owner: testOwnerRIB, Type: OperationSectionApply},
				},
			},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()

				gw := newTestGateway()
				executor := NewOperationExecutor(gw, "tx-edge-"+tc.name)
				executor.SetSectionDiffs(func(name string) ([]DiffSection, bool) {
					return []DiffSection{{Root: name}}, true
				})

				var order []string
				gw.SubscribeConfigEvent(EventOperationApplyFor(testOwnerIface), func(payload []byte) {
					var ev ConfigOperationApplyEvent
					require.NoError(t, json.Unmarshal(payload, &ev))
					order = append(order, ev.Operation.ID)
					ack, err := json.Marshal(ConfigOperationApplyAck{TransactionID: ev.TransactionID, Plugin: ev.Operation.Owner, OperationID: ev.Operation.ID, Status: CodeOK})
					require.NoError(t, err)
					gw.mustEmit(EventOperationApplyOK, ack)
				})
				gw.SubscribeConfigEvent(EventApplyFor(testOwnerRIB), func(payload []byte) {
					var ev ApplyEvent
					require.NoError(t, json.Unmarshal(payload, &ev))
					order = append(order, "section-rib")
					ack, err := json.Marshal(ApplyAck{TransactionID: ev.TransactionID, Plugin: testOwnerRIB, Status: CodeOK})
					require.NoError(t, err)
					gw.mustEmit(EventApplyOK, ack)
				})

				hookCalls := 0
				executor.SetManagementApplyHook(func(context.Context) (func(context.Context) error, error) {
					hookCalls++
					order = append(order, "management-apply")
					return func(context.Context) error { return nil }, nil
				})

				require.NoError(t, executor.Execute(context.Background(), tc.ops))
				assert.Equal(t, 1, hookCalls)
				switch tc.name {
				case "empty_ops":
					assert.Equal(t, []string{"management-apply"}, order)
				case "zone2_only_no_zone3":
					assert.Equal(t, []string{"iface-add-addr", "management-apply"}, order)
				case "zone3_only_no_zone12":
					assert.Equal(t, []string{"management-apply", "section-rib"}, order)
				}
			})
		}
	})

	t.Run("management_hook_failure_rolls_back_zone12_without_running_zone3", func(t *testing.T) {
		t.Parallel()

		gw := newTestGateway()
		executor := NewOperationExecutor(gw, "tx-mgmt-fail")
		executor.SetSectionDiffs(func(name string) ([]DiffSection, bool) {
			return []DiffSection{{Root: name}}, true
		})

		var events []string
		gw.SubscribeConfigEvent(EventOperationApplyFor(testOwnerIface), func(payload []byte) {
			var ev ConfigOperationApplyEvent
			require.NoError(t, json.Unmarshal(payload, &ev))
			events = append(events, "apply:"+ev.Operation.ID)
			ack, err := json.Marshal(ConfigOperationApplyAck{TransactionID: ev.TransactionID, Plugin: ev.Operation.Owner, OperationID: ev.Operation.ID, Status: CodeOK})
			require.NoError(t, err)
			gw.mustEmit(EventOperationApplyOK, ack)
		})
		gw.SubscribeConfigEvent(EventOperationRollbackFor(testOwnerIface), func(payload []byte) {
			var ev ConfigOperationRollbackEvent
			require.NoError(t, json.Unmarshal(payload, &ev))
			events = append(events, "rollback:"+ev.Operations[0].ID)
			ack, err := json.Marshal(ConfigOperationRollbackAck{TransactionID: ev.TransactionID, Plugin: ev.Operations[0].Owner, OperationID: ev.Operations[0].ID, Status: CodeOK})
			require.NoError(t, err)
			gw.mustEmit(EventOperationRollbackOK, ack)
		})
		zone3Ran := false
		gw.SubscribeConfigEvent(EventApplyFor(testRoutingOwnerOSPF), func(payload []byte) {
			zone3Ran = true
		})

		mgmtErr := errors.New("ssh listener bind failed")
		executor.SetManagementApplyHook(func(context.Context) (func(context.Context) error, error) {
			events = append(events, "management-apply")
			return nil, mgmtErr
		})

		ops := []ConfigOperation{
			{ID: "iface-add-addr", Owner: testOwnerIface, Type: testOpAddAddress, Verb: VerbCreate, Target: ResourceRef{Kind: ResourceAddress, Interface: "eth0", Address: "192.0.2.1/32"}},
			{ID: "section-apply-ospf", Owner: testRoutingOwnerOSPF, Type: OperationSectionApply},
		}

		err := executor.Execute(context.Background(), ops)
		require.ErrorIs(t, err, mgmtErr)
		assert.False(t, zone3Ran)
		assert.Nil(t, executor.ManagementUndo())
		assert.Equal(t, []string{"apply:iface-add-addr", "management-apply", "rollback:iface-add-addr"}, events)
	})
}

// TestTxLiveCommitManagementThenStaggeredRouting verifies the end-to-end
// TxCoordinator live-commit wiring: interfaces settle -> ManagementApplyHook
// runs -> Phase 5a non-routing sections apply -> Phase 5b routing protocols
// apply in ascending RIB distance order with 1s start-to-start stagger ->
// TxResult exposes ManagementUndo for outer publication compensation.
//
// VALIDATES: Spec Wiring Test row for live commits and AC-5.
// PREVENTS: TxCoordinator failing to propagate routing priorities, clock,
// stagger interval, or ManagementApplyHook/ManagementUndo to OperationExecutor.
func TestTxLiveCommitManagementThenStaggeredRouting(t *testing.T) {
	t.Parallel()

	gw := newTestGateway()
	clk := newFakeStaggerClock(true)
	t0 := clk.Now()

	participants := []Participant{
		{Name: testOwnerIface, Scope: instancekey.Default(), ConfigRoots: []string{testOwnerIface}},
		{Name: testOwnerRIB, Scope: instancekey.Default(), ConfigRoots: []string{testOwnerRIB}},
		{Name: testRoutingOwnerISIS, Scope: instancekey.Default(), ConfigRoots: []string{testRoutingOwnerISIS}, RoutingPriority: 115, IsRouting: true},
		{Name: testRoutingOwnerOSPF, Scope: instancekey.Default(), ConfigRoots: []string{testRoutingOwnerOSPF}, RoutingPriority: 110, IsRouting: true},
		{Name: testRoutingOwnerBGP, Scope: instancekey.Default(), ConfigRoots: []string{testRoutingOwnerBGP}, RoutingPriority: 20, IsRouting: true},
	}

	orch, err := NewTxCoordinator(gw, participants, nil)
	require.NoError(t, err)
	orch.SetClock(clk)
	orch.SetRoutingStagger(time.Second)

	type step struct {
		label string
		at    time.Duration
	}
	var trace []step
	rec := func(label string) {
		trace = append(trace, step{label: label, at: clk.Now().Sub(t0)})
	}

	// Auto-respond verify, op-verify, op-apply, op-commit, and section-apply.
	for _, p := range participants {
		name := p.Name
		gw.SubscribeConfigEvent(EventVerifyFor(name), func(payload []byte) {
			var ev VerifyEvent
			require.NoError(t, json.Unmarshal(payload, &ev))
			ack, mErr := json.Marshal(VerifyAck{TransactionID: ev.TransactionID, Plugin: name, Status: CodeOK})
			require.NoError(t, mErr)
			gw.mustEmit(EventVerifyOK, ack)
		})
		gw.SubscribeConfigEvent(EventApplyFor(name), func(payload []byte) {
			var ev ApplyEvent
			require.NoError(t, json.Unmarshal(payload, &ev))
			rec("section:" + name)
			ack, mErr := json.Marshal(ApplyAck{TransactionID: ev.TransactionID, Plugin: name, Status: CodeOK})
			require.NoError(t, mErr)
			gw.mustEmit(EventApplyOK, ack)
		})
		gw.SubscribeConfigEvent(EventOperationVerifyFor(name), func(payload []byte) {
			var ev ConfigOperationVerifyEvent
			require.NoError(t, json.Unmarshal(payload, &ev))
			ack, mErr := json.Marshal(ConfigOperationVerifyAck{TransactionID: ev.TransactionID, Plugin: name, OperationID: ev.Operation.ID, Status: CodeOK})
			require.NoError(t, mErr)
			gw.mustEmit(EventOperationVerifyOK, ack)
		})
		gw.SubscribeConfigEvent(EventOperationApplyFor(name), func(payload []byte) {
			var ev ConfigOperationApplyEvent
			require.NoError(t, json.Unmarshal(payload, &ev))
			rec("op:" + ev.Operation.ID)
			ack, mErr := json.Marshal(ConfigOperationApplyAck{TransactionID: ev.TransactionID, Plugin: name, OperationID: ev.Operation.ID, Status: CodeOK})
			require.NoError(t, mErr)
			gw.mustEmit(EventOperationApplyOK, ack)
		})
		gw.SubscribeConfigEvent(EventOperationCommitFor(name), func(payload []byte) {
			var ev ConfigOperationCommitEvent
			require.NoError(t, json.Unmarshal(payload, &ev))
			ack, mErr := json.Marshal(ConfigOperationCommitAck{TransactionID: ev.TransactionID, Plugin: name, Status: CodeOK})
			require.NoError(t, mErr)
			gw.mustEmit(EventOperationCommitOK, ack)
		})
	}

	orch.SetOperationPlanner(func(context.Context, OperationPlanRequest) ([]ConfigOperation, error) {
		return []ConfigOperation{
			{
				ID: "iface-add-addr", Owner: testOwnerIface, Root: testOwnerIface,
				Type: testOpAddAddress, Verb: VerbCreate,
				Target:   ResourceRef{Kind: ResourceAddress, Interface: "eth0", Address: "192.0.2.1/32"},
				Produces: []ResourceRef{{Kind: ResourceAddress, Address: "192.0.2.1/32"}},
			},
			{
				ID: "bgp-add-peer", Owner: testRoutingOwnerBGP, Root: testRoutingOwnerBGP,
				Type: testOpAddPeer, Verb: VerbCreate,
				Target:   ResourceRef{Kind: ResourcePeer, Peer: "edge"},
				Produces: []ResourceRef{{Kind: ResourcePeer, Peer: "edge"}},
				Consumes: []ResourceRef{{Kind: ResourceAddress, Address: "192.0.2.1/32"}},
			},
		}, nil
	})

	outerUndoCalled := false
	orch.SetManagementApplyHook(func(context.Context) (func(context.Context) error, error) {
		rec("management-apply")
		return func(context.Context) error {
			outerUndoCalled = true
			return nil
		}, nil
	})

	diffs := map[string][]DiffSection{
		testOwnerIface:       {{Root: testOwnerIface}},
		testOwnerRIB:         {{Root: testOwnerRIB}},
		testRoutingOwnerBGP:  {{Root: testRoutingOwnerBGP}},
		testRoutingOwnerOSPF: {{Root: testRoutingOwnerOSPF}},
		testRoutingOwnerISIS: {{Root: testRoutingOwnerISIS}},
	}

	res := orch.Execute(context.Background(), diffs)
	require.Equal(t, StateCommitted, res.State)
	require.NoError(t, res.Err)
	require.NotNil(t, res.ManagementUndo)

	want := []step{
		{label: "op:iface-add-addr", at: 0},
		{label: "management-apply", at: 0},
		{label: "section:rib", at: 0},
		{label: "op:bgp-add-peer", at: 0},
		{label: "section:ospf", at: time.Second},
		{label: "section:isis", at: 2 * time.Second},
	}
	assert.Equal(t, want, trace)
	assert.Equal(t, []time.Duration{time.Second, time.Second}, clk.Waits())

	// Simulate outer publication failure compensating management via TxResult.ManagementUndo.
	require.NoError(t, res.ManagementUndo(context.Background()))
	assert.True(t, outerUndoCalled)
}

// TestTxLiveCommitRollbackUndoesManagementAndRouting verifies that a Zone 3
// failure undoes applied Zone 3 operations in reverse order (unstaggered),
// invokes management undo(rbCtx), undoes Zone 1-2 operations in reverse order,
// and restores coarse sections (unstaggered); and verifies that cancellation
// during a stagger wait respects ErrShutdown vs ordinary cancellation.
//
// VALIDATES: AC-6 rollback ordering, unstaggered rollback, management undo
// error preservation (IncompleteRollbackError), and RollbackContext shutdown vs
// ordinary-cancel behavior during stagger waits.
// PREVENTS: Leaked SSH/AAA state after a routing apply failure, staggered slow
// rollbacks, or spurious rollback during daemon shutdown.
func TestTxLiveCommitRollbackUndoesManagementAndRouting(t *testing.T) {
	t.Run("zone3_failure_undoes_zone3_then_management_then_zone12_then_coarse_unstaggered", func(t *testing.T) {
		snap := SnapshotOperationRegistry()
		t.Cleanup(func() { RestoreOperationRegistry(snap) })
		require.NoError(t, RegisterConstraintRule(ConstraintRule{
			ID:       "test-remove-addr-before-add-addr",
			Before:   OperationSelector{Type: testOpRemoveAddress, ResourceKind: ResourceAddress},
			After:    OperationSelector{Type: testOpAddAddress, ResourceKind: ResourceAddress},
			Relation: ResourceRelationAny,
		}))

		gw := newTestGateway()
		clk := newFakeStaggerClock(true)

		participants := []Participant{
			{Name: testOwnerIface, Scope: instancekey.Default(), ConfigRoots: []string{testOwnerIface}},
			{Name: testOwnerRIB, Scope: instancekey.Default(), ConfigRoots: []string{testOwnerRIB}},
			{Name: testRoutingOwnerStatic, Scope: instancekey.Default(), ConfigRoots: []string{testRoutingOwnerStatic}, RoutingPriority: 10, IsRouting: true},
			{Name: testRoutingOwnerBGP, Scope: instancekey.Default(), ConfigRoots: []string{testRoutingOwnerBGP}, RoutingPriority: 20, IsRouting: true},
			{Name: testRoutingOwnerOSPF, Scope: instancekey.Default(), ConfigRoots: []string{testRoutingOwnerOSPF}, RoutingPriority: 110, IsRouting: true},
		}

		orch, err := NewTxCoordinator(gw, participants, nil)
		require.NoError(t, err)
		orch.SetClock(clk)
		orch.SetRoutingStagger(time.Second)

		var trace []string
		var waitsBeforeRollback int

		for _, p := range participants {
			name := p.Name
			gw.SubscribeConfigEvent(EventVerifyFor(name), func(payload []byte) {
				var ev VerifyEvent
				require.NoError(t, json.Unmarshal(payload, &ev))
				ack, mErr := json.Marshal(VerifyAck{TransactionID: ev.TransactionID, Plugin: name, Status: CodeOK})
				require.NoError(t, mErr)
				gw.mustEmit(EventVerifyOK, ack)
			})
			gw.SubscribeConfigEvent(EventApplyFor(name), func(payload []byte) {
				var ev ApplyEvent
				require.NoError(t, json.Unmarshal(payload, &ev))
				trace = append(trace, "apply-section:"+name)
				if name == testRoutingOwnerOSPF {
					waitsBeforeRollback = len(clk.Waits())
					ack, mErr := json.Marshal(ApplyAck{TransactionID: ev.TransactionID, Plugin: name, Status: CodeError, Error: "ospf apply rejected"})
					require.NoError(t, mErr)
					gw.mustEmit(EventApplyFailed, ack)
					return
				}
				ack, mErr := json.Marshal(ApplyAck{TransactionID: ev.TransactionID, Plugin: name, Status: CodeOK})
				require.NoError(t, mErr)
				gw.mustEmit(EventApplyOK, ack)
			})
			gw.SubscribeConfigEvent(EventOperationVerifyFor(name), func(payload []byte) {
				var ev ConfigOperationVerifyEvent
				require.NoError(t, json.Unmarshal(payload, &ev))
				ack, mErr := json.Marshal(ConfigOperationVerifyAck{TransactionID: ev.TransactionID, Plugin: name, OperationID: ev.Operation.ID, Status: CodeOK})
				require.NoError(t, mErr)
				gw.mustEmit(EventOperationVerifyOK, ack)
			})
			gw.SubscribeConfigEvent(EventOperationApplyFor(name), func(payload []byte) {
				var ev ConfigOperationApplyEvent
				require.NoError(t, json.Unmarshal(payload, &ev))
				trace = append(trace, "apply-op:"+ev.Operation.ID)
				ack, mErr := json.Marshal(ConfigOperationApplyAck{TransactionID: ev.TransactionID, Plugin: name, OperationID: ev.Operation.ID, Status: CodeOK})
				require.NoError(t, mErr)
				gw.mustEmit(EventOperationApplyOK, ack)
			})
			gw.SubscribeConfigEvent(EventOperationRollbackFor(name), func(payload []byte) {
				var ev ConfigOperationRollbackEvent
				require.NoError(t, json.Unmarshal(payload, &ev))
				trace = append(trace, "undo-op:"+ev.Operations[0].ID)
				ack, mErr := json.Marshal(ConfigOperationRollbackAck{TransactionID: ev.TransactionID, Plugin: name, OperationID: ev.Operations[0].ID, Status: CodeOK})
				require.NoError(t, mErr)
				gw.mustEmit(EventOperationRollbackOK, ack)
			})
		}
		gw.SubscribeConfigEvent(EventRollback, func(payload []byte) {
			var ev RollbackEvent
			require.NoError(t, json.Unmarshal(payload, &ev))
			trace = append(trace, "restore-coarse-sections")
			for _, p := range participants {
				ack, mErr := json.Marshal(RollbackAck{TransactionID: ev.TransactionID, Plugin: p.Name, Code: CodeOK})
				require.NoError(t, mErr)
				gw.mustEmit(EventRollbackOK, ack)
			}
		})

		orch.SetOperationPlanner(func(context.Context, OperationPlanRequest) ([]ConfigOperation, error) {
			return []ConfigOperation{
				{
					ID: "bgp-remove-peer", Owner: testRoutingOwnerBGP, Root: testRoutingOwnerBGP,
					Type: testOpRemovePeer, Verb: VerbDestroy,
					Target:   ResourceRef{Kind: ResourcePeer, Peer: "edge"},
					Consumes: []ResourceRef{{Kind: ResourceAddress, Address: "192.0.2.1/32"}},
				},
				{
					ID: "iface-remove-addr", Owner: testOwnerIface, Root: testOwnerIface,
					Type: testOpRemoveAddress, Verb: VerbDestroy,
					Target:   ResourceRef{Kind: ResourceAddress, Interface: "eth0", Address: "192.0.2.1/32"},
					Produces: []ResourceRef{{Kind: ResourceAddress, Address: "192.0.2.1/32"}},
				},
				{
					ID: "iface-add-addr", Owner: testOwnerIface, Root: testOwnerIface,
					Type: testOpAddAddress, Verb: VerbCreate,
					Target:   ResourceRef{Kind: ResourceAddress, Interface: "eth1", Address: "192.0.2.1/32"},
					Produces: []ResourceRef{{Kind: ResourceAddress, Address: "192.0.2.1/32"}},
				},
				{
					ID: "bgp-add-peer", Owner: testRoutingOwnerBGP, Root: testRoutingOwnerBGP,
					Type: testOpAddPeer, Verb: VerbCreate,
					Target:   ResourceRef{Kind: ResourcePeer, Peer: "edge"},
					Produces: []ResourceRef{{Kind: ResourcePeer, Peer: "edge"}},
					Consumes: []ResourceRef{{Kind: ResourceAddress, Address: "192.0.2.1/32"}},
				},
			}, nil
		})

		orch.SetManagementApplyHook(func(context.Context) (func(context.Context) error, error) {
			trace = append(trace, "management-apply")
			return func(rbCtx context.Context) error {
				_, bounded := rbCtx.Deadline()
				assert.True(t, bounded, "management undo must receive bounded rollback context")
				trace = append(trace, "management-undo")
				return nil
			}, nil
		})

		diffs := map[string][]DiffSection{
			testOwnerIface:         {{Root: testOwnerIface}},
			testOwnerRIB:           {{Root: testOwnerRIB}},
			testRoutingOwnerStatic: {{Root: testRoutingOwnerStatic}},
			testRoutingOwnerBGP:    {{Root: testRoutingOwnerBGP}},
			testRoutingOwnerOSPF:   {{Root: testRoutingOwnerOSPF}},
		}

		res := orch.Execute(context.Background(), diffs)
		require.Equal(t, StateRolledBack, res.State)
		require.Error(t, res.Err)
		assert.Contains(t, res.Err.Error(), "ospf apply rejected")
		assert.Nil(t, res.ManagementUndo, "already-undone management closure must not be returned")

		want := []string{
			// Forward apply: Zone 1 -> Zone 2 -> Management -> Phase 5a -> Phase 5b
			"apply-op:bgp-remove-peer",
			"apply-op:iface-remove-addr",
			"apply-op:iface-add-addr",
			"management-apply",
			"apply-section:rib",
			"apply-section:static",
			"apply-op:bgp-add-peer",
			"apply-section:ospf",
			// Rollback: Zone 3 op undo -> Management undo -> Zone 1-2 op undo -> Coarse restore
			"undo-op:bgp-add-peer",
			"management-undo",
			"undo-op:iface-add-addr",
			"undo-op:iface-remove-addr",
			"undo-op:bgp-remove-peer",
			"restore-coarse-sections",
		}
		assert.Equal(t, want, trace)
		assert.Equal(t, 2, waitsBeforeRollback, "2 stagger waits during apply (static->bgp, bgp->ospf)")
		assert.Equal(t, waitsBeforeRollback, len(clk.Waits()), "rollback must incur zero stagger waits")
	})

	t.Run("management_undo_error_marks_incomplete_and_continues_zone12_rollback", func(t *testing.T) {
		gw := newTestGateway()
		executor := NewOperationExecutor(gw, "tx-mgmt-undo-err")
		executor.SetSectionDiffs(func(name string) ([]DiffSection, bool) {
			return []DiffSection{{Root: name}}, true
		})

		var trace []string
		gw.SubscribeConfigEvent(EventOperationApplyFor(testOwnerIface), func(payload []byte) {
			var ev ConfigOperationApplyEvent
			require.NoError(t, json.Unmarshal(payload, &ev))
			trace = append(trace, "apply:"+ev.Operation.ID)
			ack, err := json.Marshal(ConfigOperationApplyAck{TransactionID: ev.TransactionID, Plugin: ev.Operation.Owner, OperationID: ev.Operation.ID, Status: CodeOK})
			require.NoError(t, err)
			gw.mustEmit(EventOperationApplyOK, ack)
		})
		gw.SubscribeConfigEvent(EventOperationRollbackFor(testOwnerIface), func(payload []byte) {
			var ev ConfigOperationRollbackEvent
			require.NoError(t, json.Unmarshal(payload, &ev))
			trace = append(trace, "undo:"+ev.Operations[0].ID)
			ack, err := json.Marshal(ConfigOperationRollbackAck{TransactionID: ev.TransactionID, Plugin: ev.Operations[0].Owner, OperationID: ev.Operations[0].ID, Status: CodeOK})
			require.NoError(t, err)
			gw.mustEmit(EventOperationRollbackOK, ack)
		})
		gw.SubscribeConfigEvent(EventApplyFor(testRoutingOwnerOSPF), func(payload []byte) {
			var ev ApplyEvent
			require.NoError(t, json.Unmarshal(payload, &ev))
			ack, err := json.Marshal(ApplyAck{TransactionID: ev.TransactionID, Plugin: testRoutingOwnerOSPF, Status: CodeError, Error: "ospf boom"})
			require.NoError(t, err)
			gw.mustEmit(EventApplyFailed, ack)
		})

		undoErr := errors.New("ssh rebind failed")
		executor.SetManagementApplyHook(func(context.Context) (func(context.Context) error, error) {
			trace = append(trace, "mgmt-apply")
			return func(context.Context) error {
				trace = append(trace, "mgmt-undo")
				return undoErr
			}, nil
		})

		ops := []ConfigOperation{
			{ID: "iface-add-addr", Owner: testOwnerIface, Type: testOpAddAddress, Verb: VerbCreate, Target: ResourceRef{Kind: ResourceAddress, Interface: "eth0", Address: "192.0.2.1/32"}},
			{ID: "section-apply-ospf", Owner: testRoutingOwnerOSPF, Type: OperationSectionApply},
		}

		err := executor.Execute(context.Background(), ops)
		require.Error(t, err)
		var incomplete *IncompleteRollbackError
		assert.ErrorAs(t, err, &incomplete)
		assert.ErrorIs(t, err, undoErr)
		assert.Equal(t, []string{"apply:iface-add-addr", "mgmt-apply", "mgmt-undo", "undo:iface-add-addr"}, trace)
	})

	t.Run("ordinary_cancel_during_stagger_wait_rolls_back_cleanly", func(t *testing.T) {
		gw := newTestGateway()
		clk := newFakeStaggerClock(false) // Manual mode: blocks inside stagger wait.

		participants := []Participant{
			{Name: testOwnerIface, Scope: instancekey.Default(), ConfigRoots: []string{testOwnerIface}},
			{Name: testRoutingOwnerStatic, Scope: instancekey.Default(), ConfigRoots: []string{testRoutingOwnerStatic}, RoutingPriority: 10, IsRouting: true},
			{Name: testRoutingOwnerOSPF, Scope: instancekey.Default(), ConfigRoots: []string{testRoutingOwnerOSPF}, RoutingPriority: 110, IsRouting: true},
		}
		orch, err := NewTxCoordinator(gw, participants, nil)
		require.NoError(t, err)
		orch.SetClock(clk)
		orch.SetRoutingStagger(time.Second)

		var mu sync.Mutex
		var trace []string
		rec := func(s string) {
			mu.Lock()
			trace = append(trace, s)
			mu.Unlock()
		}

		for _, p := range participants {
			name := p.Name
			gw.SubscribeConfigEvent(EventVerifyFor(name), func(payload []byte) {
				var ev VerifyEvent
				require.NoError(t, json.Unmarshal(payload, &ev))
				ack, mErr := json.Marshal(VerifyAck{TransactionID: ev.TransactionID, Plugin: name, Status: CodeOK})
				require.NoError(t, mErr)
				gw.mustEmit(EventVerifyOK, ack)
			})
			gw.SubscribeConfigEvent(EventApplyFor(name), func(payload []byte) {
				var ev ApplyEvent
				require.NoError(t, json.Unmarshal(payload, &ev))
				rec("apply-section:" + name)
				ack, mErr := json.Marshal(ApplyAck{TransactionID: ev.TransactionID, Plugin: name, Status: CodeOK})
				require.NoError(t, mErr)
				gw.mustEmit(EventApplyOK, ack)
			})
			gw.SubscribeConfigEvent(EventOperationVerifyFor(name), func(payload []byte) {
				var ev ConfigOperationVerifyEvent
				require.NoError(t, json.Unmarshal(payload, &ev))
				ack, mErr := json.Marshal(ConfigOperationVerifyAck{TransactionID: ev.TransactionID, Plugin: name, OperationID: ev.Operation.ID, Status: CodeOK})
				require.NoError(t, mErr)
				gw.mustEmit(EventOperationVerifyOK, ack)
			})
			gw.SubscribeConfigEvent(EventOperationApplyFor(name), func(payload []byte) {
				var ev ConfigOperationApplyEvent
				require.NoError(t, json.Unmarshal(payload, &ev))
				rec("apply-op:" + ev.Operation.ID)
				ack, mErr := json.Marshal(ConfigOperationApplyAck{TransactionID: ev.TransactionID, Plugin: name, OperationID: ev.Operation.ID, Status: CodeOK})
				require.NoError(t, mErr)
				gw.mustEmit(EventOperationApplyOK, ack)
			})
			gw.SubscribeConfigEvent(EventOperationRollbackFor(name), func(payload []byte) {
				var ev ConfigOperationRollbackEvent
				require.NoError(t, json.Unmarshal(payload, &ev))
				rec("undo-op:" + ev.Operations[0].ID)
				ack, mErr := json.Marshal(ConfigOperationRollbackAck{TransactionID: ev.TransactionID, Plugin: name, OperationID: ev.Operations[0].ID, Status: CodeOK})
				require.NoError(t, mErr)
				gw.mustEmit(EventOperationRollbackOK, ack)
			})
		}
		gw.SubscribeConfigEvent(EventRollback, func(payload []byte) {
			var ev RollbackEvent
			require.NoError(t, json.Unmarshal(payload, &ev))
			rec("restore-coarse")
			for _, p := range participants {
				ack, mErr := json.Marshal(RollbackAck{TransactionID: ev.TransactionID, Plugin: p.Name, Code: CodeOK})
				require.NoError(t, mErr)
				gw.mustEmit(EventRollbackOK, ack)
			}
		})

		orch.SetOperationPlanner(func(context.Context, OperationPlanRequest) ([]ConfigOperation, error) {
			return []ConfigOperation{
				{
					ID: "iface-add-addr", Owner: testOwnerIface, Root: testOwnerIface,
					Type: testOpAddAddress, Verb: VerbCreate,
					Target:   ResourceRef{Kind: ResourceAddress, Interface: "eth0", Address: "192.0.2.1/32"},
					Produces: []ResourceRef{{Kind: ResourceAddress, Address: "192.0.2.1/32"}},
				},
			}, nil
		})
		orch.SetManagementApplyHook(func(context.Context) (func(context.Context) error, error) {
			rec("mgmt-apply")
			return func(rbCtx context.Context) error {
				assert.NoError(t, rbCtx.Err(), "ordinary cancel must hand management undo a live detached rollback context")
				rec("mgmt-undo")
				return nil
			}, nil
		})

		ctx, cancel := context.WithCancelCause(context.Background())
		defer cancel(nil)

		diffs := map[string][]DiffSection{
			testOwnerIface:         {{Root: testOwnerIface}},
			testRoutingOwnerStatic: {{Root: testRoutingOwnerStatic}},
			testRoutingOwnerOSPF:   {{Root: testRoutingOwnerOSPF}},
		}
		resultCh := make(chan *TxResult, 1)
		go func() {
			resultCh <- orch.Execute(ctx, diffs)
		}()

		select {
		case wait := <-clk.timerCreated:
			assert.Equal(t, time.Second, wait)
		case <-time.After(2 * time.Second):
			t.Fatal("timed out waiting for stagger timer")
		}
		cancel(nil) // Ordinary cancel: must roll back cleanly.

		select {
		case res := <-resultCh:
			assert.Equal(t, StateRolledBack, res.State)
			require.Error(t, res.Err)
			assert.False(t, errors.Is(res.Err, ErrShutdown))
		case <-time.After(2 * time.Second):
			t.Fatal("timed out waiting for rolled-back Execute")
		}

		mu.Lock()
		gotTrace := append([]string(nil), trace...)
		mu.Unlock()
		assert.Equal(t, []string{
			"apply-op:iface-add-addr",
			"mgmt-apply",
			"apply-section:static",
			"mgmt-undo",
			"undo-op:iface-add-addr",
			"restore-coarse",
		}, gotTrace)
	})

	t.Run("shutdown_cancel_during_stagger_wait_halts_rollback_immediately", func(t *testing.T) {
		gw := newTestGateway()
		clk := newFakeStaggerClock(false)

		participants := []Participant{
			{Name: testOwnerIface, Scope: instancekey.Default(), ConfigRoots: []string{testOwnerIface}},
			{Name: testRoutingOwnerStatic, Scope: instancekey.Default(), ConfigRoots: []string{testRoutingOwnerStatic}, RoutingPriority: 10, IsRouting: true},
			{Name: testRoutingOwnerOSPF, Scope: instancekey.Default(), ConfigRoots: []string{testRoutingOwnerOSPF}, RoutingPriority: 110, IsRouting: true},
		}
		orch, err := NewTxCoordinator(gw, participants, nil)
		require.NoError(t, err)
		orch.SetClock(clk)
		orch.SetRoutingStagger(time.Second)

		undoCalled := false
		opUndoCalled := false
		for _, p := range participants {
			name := p.Name
			gw.SubscribeConfigEvent(EventVerifyFor(name), func(payload []byte) {
				var ev VerifyEvent
				require.NoError(t, json.Unmarshal(payload, &ev))
				ack, mErr := json.Marshal(VerifyAck{TransactionID: ev.TransactionID, Plugin: name, Status: CodeOK})
				require.NoError(t, mErr)
				gw.mustEmit(EventVerifyOK, ack)
			})
			gw.SubscribeConfigEvent(EventApplyFor(name), func(payload []byte) {
				var ev ApplyEvent
				require.NoError(t, json.Unmarshal(payload, &ev))
				ack, mErr := json.Marshal(ApplyAck{TransactionID: ev.TransactionID, Plugin: name, Status: CodeOK})
				require.NoError(t, mErr)
				gw.mustEmit(EventApplyOK, ack)
			})
			gw.SubscribeConfigEvent(EventOperationVerifyFor(name), func(payload []byte) {
				var ev ConfigOperationVerifyEvent
				require.NoError(t, json.Unmarshal(payload, &ev))
				ack, mErr := json.Marshal(ConfigOperationVerifyAck{TransactionID: ev.TransactionID, Plugin: name, OperationID: ev.Operation.ID, Status: CodeOK})
				require.NoError(t, mErr)
				gw.mustEmit(EventOperationVerifyOK, ack)
			})
			gw.SubscribeConfigEvent(EventOperationApplyFor(name), func(payload []byte) {
				var ev ConfigOperationApplyEvent
				require.NoError(t, json.Unmarshal(payload, &ev))
				ack, mErr := json.Marshal(ConfigOperationApplyAck{TransactionID: ev.TransactionID, Plugin: name, OperationID: ev.Operation.ID, Status: CodeOK})
				require.NoError(t, mErr)
				gw.mustEmit(EventOperationApplyOK, ack)
			})
			gw.SubscribeConfigEvent(EventOperationRollbackFor(name), func(payload []byte) {
				opUndoCalled = true
			})
		}

		orch.SetOperationPlanner(func(context.Context, OperationPlanRequest) ([]ConfigOperation, error) {
			return []ConfigOperation{
				{
					ID: "iface-add-addr", Owner: testOwnerIface, Root: testOwnerIface,
					Type: testOpAddAddress, Verb: VerbCreate,
					Target:   ResourceRef{Kind: ResourceAddress, Interface: "eth0", Address: "192.0.2.1/32"},
					Produces: []ResourceRef{{Kind: ResourceAddress, Address: "192.0.2.1/32"}},
				},
			}, nil
		})
		orch.SetManagementApplyHook(func(context.Context) (func(context.Context) error, error) {
			return func(context.Context) error {
				undoCalled = true
				return nil
			}, nil
		})

		ctx, endScope := WithShutdownScope(context.Background())
		defer endScope(nil)

		diffs := map[string][]DiffSection{
			testOwnerIface:         {{Root: testOwnerIface}},
			testRoutingOwnerStatic: {{Root: testRoutingOwnerStatic}},
			testRoutingOwnerOSPF:   {{Root: testRoutingOwnerOSPF}},
		}
		resultCh := make(chan *TxResult, 1)
		go func() {
			resultCh <- orch.Execute(ctx, diffs)
		}()

		select {
		case wait := <-clk.timerCreated:
			assert.Equal(t, time.Second, wait)
		case <-time.After(2 * time.Second):
			t.Fatal("timed out waiting for stagger timer")
		}
		endScope(ErrShutdown)

		select {
		case res := <-resultCh:
			assert.Equal(t, StateAborted, res.State)
			require.ErrorIs(t, res.Err, ErrShutdown)
		case <-time.After(2 * time.Second):
			t.Fatal("timed out waiting for shutdown-aborted Execute")
		}

		assert.False(t, undoCalled, "shutdown must not invoke management undo")
		assert.False(t, opUndoCalled, "shutdown must not undo applied operations")
		assert.Empty(t, gw.findEmitted(EventRollback), "shutdown must not emit EventRollback")
	})
}

// TestComputeApplyDeadlineIncludesRoutingStagger verifies that
// computeApplyDeadline adds max(0, distinctRoutingOwners-1) * staggerInterval
// (matching RoutingStaggerAllowance) while computeRollbackDeadline stays
// strictly unstaggered across 0, 1, 2, and 5 routing owners.
//
// VALIDATES: AC-6 deadline budgeting and numeric boundaries (0/1/2/5 routing
// owners, distance 0 via IsRouting, unstaggered rollback budget).
// PREVENTS: Multi-protocol staggered commits timing out on apply, or rollback
// budgets being inflated by 3x the apply stagger.
func TestComputeApplyDeadlineIncludesRoutingStagger(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name             string
		participants     []Participant
		stagger          time.Duration
		wantAllowance    time.Duration
		wantApply        time.Duration
		wantRollbackBase time.Duration
	}{
		{
			name: "0_routing_owners",
			participants: []Participant{
				{Name: testOwnerIface, Scope: instancekey.Default(), ApplyBudget: 4},
				{Name: testOwnerRIB, Scope: instancekey.Default(), ApplyBudget: 6},
			},
			stagger:          DefaultRoutingStagger,
			wantAllowance:    0,
			wantApply:        10 * time.Second,
			wantRollbackBase: 10 * time.Second,
		},
		{
			name: "1_routing_owner",
			participants: []Participant{
				{Name: testOwnerIface, Scope: instancekey.Default(), ApplyBudget: 4},
				{Name: testRoutingOwnerBGP, Scope: instancekey.Default(), ApplyBudget: 6, RoutingPriority: 20, IsRouting: true},
			},
			stagger:          DefaultRoutingStagger,
			wantAllowance:    0,
			wantApply:        10 * time.Second,
			wantRollbackBase: 10 * time.Second,
		},
		{
			name: "2_routing_owners",
			participants: []Participant{
				{Name: testOwnerRIB, Scope: instancekey.Default(), ApplyBudget: 5},
				{Name: testRoutingOwnerStatic, Scope: instancekey.Default(), ApplyBudget: 5, RoutingPriority: 10, IsRouting: true},
				{Name: testRoutingOwnerBGP, Scope: instancekey.Default(), ApplyBudget: 10, RoutingPriority: 20, IsRouting: true},
			},
			stagger:          DefaultRoutingStagger,
			wantAllowance:    time.Second,
			wantApply:        21 * time.Second,
			wantRollbackBase: 20 * time.Second,
		},
		{
			name: "5_routing_owners_including_distance_0",
			participants: []Participant{
				{Name: testOwnerRIB, Scope: instancekey.Default(), ApplyBudget: 2},
				{Name: "zero-proto", Scope: instancekey.Default(), ApplyBudget: 3, RoutingPriority: 0, IsRouting: true},
				{Name: testRoutingOwnerStatic, Scope: instancekey.Default(), ApplyBudget: 4, RoutingPriority: 10, IsRouting: true},
				{Name: testRoutingOwnerBGP, Scope: instancekey.Default(), ApplyBudget: 5, RoutingPriority: 20, IsRouting: true},
				{Name: testRoutingOwnerOSPF, Scope: instancekey.Default(), ApplyBudget: 6, RoutingPriority: 110, IsRouting: true},
				{Name: testRoutingOwnerISIS, Scope: instancekey.Default(), ApplyBudget: 7, RoutingPriority: 115, IsRouting: true},
			},
			stagger:          DefaultRoutingStagger,
			wantAllowance:    4 * time.Second,
			wantApply:        31 * time.Second,
			wantRollbackBase: 27 * time.Second,
		},
		{
			name: "default_30s_budget_plus_stagger",
			participants: []Participant{
				{Name: testRoutingOwnerStatic, Scope: instancekey.Default(), RoutingPriority: 10, IsRouting: true},
				{Name: testRoutingOwnerOSPF, Scope: instancekey.Default(), RoutingPriority: 110, IsRouting: true},
				{Name: testRoutingOwnerISIS, Scope: instancekey.Default(), RoutingPriority: 115, IsRouting: true},
			},
			stagger:          DefaultRoutingStagger,
			wantAllowance:    2 * time.Second,
			wantApply:        32 * time.Second,
			wantRollbackBase: 30 * time.Second,
		},
		{
			name: "zero_stagger_disables_allowance",
			participants: []Participant{
				{Name: testRoutingOwnerStatic, Scope: instancekey.Default(), ApplyBudget: 5, RoutingPriority: 10, IsRouting: true},
				{Name: testRoutingOwnerOSPF, Scope: instancekey.Default(), ApplyBudget: 5, RoutingPriority: 110, IsRouting: true},
			},
			stagger:          0,
			wantAllowance:    0,
			wantApply:        10 * time.Second,
			wantRollbackBase: 10 * time.Second,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tc.wantAllowance, RoutingStaggerAllowance(tc.participants, tc.stagger))

			gw := newTestGateway()
			orch, err := NewTxCoordinator(gw, tc.participants, nil)
			require.NoError(t, err)
			orch.SetRoutingStagger(tc.stagger)

			assert.Equal(t, tc.wantApply, orch.computeApplyDeadline())
			assert.Equal(t, tc.wantRollbackBase, orch.computeBaseApplyDeadline())

			// Simulate the apply phase recording both deadlines, then prove
			// computeRollbackDeadline stays strictly unstaggered (3x base).
			orch.mu.Lock()
			orch.applyBaseDeadline = orch.computeBaseApplyDeadline()
			orch.applyDeadline = orch.computeApplyDeadline()
			orch.mu.Unlock()

			assert.Equal(t, tc.wantApply, orch.ApplyDeadline())
			assert.Equal(t, 3*tc.wantRollbackBase, orch.computeRollbackDeadline())
		})
	}
}
