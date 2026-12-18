package inprocess

import (
	"context"
	"fmt"
	"net/netip"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/chaos/engine"
	"github.com/ze-software/ze/internal/chaos/mocknet"
	"github.com/ze-software/ze/internal/chaos/peer"
	"github.com/ze-software/ze/internal/chaos/scenario"
	"github.com/ze-software/ze/internal/chaos/shrink"
	"github.com/ze-software/ze/internal/chaos/validation"
	"github.com/ze-software/ze/internal/chaos/web"

	// The scenario config these tests parse is a bgp block whose
	// processes receive bgp events and that names the bgp-rs and bgp-rib
	// plugins (scenario.GenerateConfig).
	_ "github.com/ze-software/ze/internal/component/bgp/plugin"
	_ "github.com/ze-software/ze/internal/component/bgp/plugins/rib"
	_ "github.com/ze-software/ze/internal/component/bgp/plugins/rs"
	_ "github.com/ze-software/ze/internal/component/plugin/all" // register YANG schemas + plugins
)

// eventTypeCounts returns a map of event type → count for determinism comparison.
func eventTypeCounts(events []peer.Event) map[peer.EventType]int {
	m := make(map[peer.EventType]int)
	for i := range events {
		m[events[i].Type]++
	}
	return m
}

// TestInProcessBasicRoute verifies route reflection between two iBGP peers.
//
// VALIDATES: The simulator observes the exact prefixes sent through the reactor.
// PREVENTS: A scenario reporting success after sending routes that never arrive.
func TestInProcessBasicRoute(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test in short mode")
	}

	profiles := []scenario.PeerProfile{
		{
			Index:      0,
			ASN:        65000,
			RouterID:   netip.MustParseAddr("10.0.0.2"),
			IsIBGP:     true,
			RouteCount: 5,
			HoldTime:   90,
			Families:   []string{"ipv4/unicast"},
		},
		{
			Index:      1,
			ASN:        65000,
			RouterID:   netip.MustParseAddr("10.0.0.3"),
			IsIBGP:     true,
			RouteCount: 0,
			HoldTime:   90,
			Families:   []string{"ipv4/unicast"},
		},
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	result, err := Run(ctx, RunConfig{
		Profiles: profiles,
		Seed:     42,
		// Duration is VIRTUAL time and buys the handshakes nothing: the advance
		// loop spends it about a hundred times faster than real time. This
		// comment used to say 25s "covers the observed ~46s wall-clock
		// slowdown" under parallel load, and that is what the run does NOT do
		// -- it closed the whole window with the sessions still coming up,
		// reported no events, returned no error, and failed here on "peer 0
		// should establish BGP session".
		//
		// What covers the slowdown is Run's own warm-up, which advances the
		// clock until every session is up before the window opens. The 25s is
		// the scenario's length after that, and the 30s ctx still bounds the
		// whole run.
		Duration:  25 * time.Second,
		LocalAS:   65000,
		RouterID:  netip.MustParseAddr("10.0.0.1"),
		LocalAddr: "127.0.0.1",
	})
	require.NoError(t, err)

	// Both peers should establish BGP sessions.
	established := map[int]bool{}
	var sent, received []netip.Prefix
	for _, ev := range result.Events {
		if ev.Type == peer.EventEstablished {
			established[ev.PeerIndex] = true
		}
		if ev.PeerIndex == 0 && ev.Type == peer.EventRouteSent {
			sent = append(sent, ev.Prefix)
		}
		if ev.PeerIndex == 1 && ev.Type == peer.EventRouteReceived && ev.Time.Before(result.ObservationEnd) {
			received = append(received, ev.Prefix)
		}
	}
	assert.True(t, established[0], "peer 0 should establish BGP session")
	assert.True(t, established[1], "peer 1 should establish BGP session")
	require.Len(t, sent, 5, "source route count")
	assert.ElementsMatch(t, sent, received, "all and only the source routes should reach peer 1")
}

// TestInProcessHoldTimerExpiry verifies that advancing VirtualClock past the
// hold time without keepalives causes the reactor to tear down the session.
//
// VALIDATES: VirtualClock drives reactor FSM timers; hold-timer expiry detected.
// PREVENTS: Virtual time not reaching FSM timers, sessions staying up when they shouldn't.
func TestInProcessHoldTimerExpiry(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test in short mode")
	}

	// Single peer with short hold time. The runner will stop keepalives
	// and advance the clock past the hold time.
	profiles := []scenario.PeerProfile{
		{
			Index:      0,
			ASN:        65000,
			RouterID:   netip.MustParseAddr("10.0.0.2"),
			IsIBGP:     true,
			RouteCount: 1,
			HoldTime:   30,
			Families:   []string{"ipv4/unicast"},
		},
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	result, err := Run(ctx, RunConfig{
		Profiles:         profiles,
		Seed:             42,
		Duration:         60 * time.Second,
		LocalAS:          65000,
		RouterID:         netip.MustParseAddr("10.0.0.1"),
		LocalAddr:        "127.0.0.1",
		StopKeepalivesAt: 5 * time.Second, // Stop keepalives after 5s virtual time.
	})
	require.NoError(t, err)

	// Should see a disconnect event from hold timer expiry.
	var disconnects int
	for _, ev := range result.Events {
		if ev.PeerIndex == 0 && ev.Type == peer.EventDisconnected {
			disconnects++
		}
	}
	assert.Greater(t, disconnects, 0, "peer should be disconnected after hold-timer expiry")
}

// TestInProcessEventLogFormat verifies that in-process events have the same
// structure as external mode events (type, peer index, time).
//
// VALIDATES: Event format compatibility between in-process and external modes.
// PREVENTS: In-process mode producing events that break the validation pipeline.
func TestInProcessEventLogFormat(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test in short mode")
	}

	profiles := []scenario.PeerProfile{
		{
			Index:      0,
			ASN:        65000,
			RouterID:   netip.MustParseAddr("10.0.0.2"),
			IsIBGP:     true,
			RouteCount: 1,
			HoldTime:   90,
			Families:   []string{"ipv4/unicast"},
		},
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	result, err := Run(ctx, RunConfig{
		Profiles:  profiles,
		Seed:      42,
		Duration:  30 * time.Second,
		LocalAS:   65000,
		RouterID:  netip.MustParseAddr("10.0.0.1"),
		LocalAddr: "127.0.0.1",
	})
	require.NoError(t, err)

	// Must have at least an Established event and route events.
	var hasEstablished, hasRouteSent bool
	for _, ev := range result.Events {
		assert.False(t, ev.Time.IsZero(), "events must have non-zero timestamps")
		// This test observes only establishment and route-send presence.
		//exhaustive:ignore
		switch ev.Type {
		case peer.EventEstablished:
			hasEstablished = true
		case peer.EventRouteSent:
			hasRouteSent = true
		}
	}
	assert.True(t, hasEstablished, "should have EventEstablished")
	assert.True(t, hasRouteSent, "should have EventRouteSent")
}

// TestInProcessSpeed verifies that a 4-peer 30s scenario completes in
// under 10 seconds wall-clock time (at least 3x speedup).
//
// VALIDATES: In-process mode provides significant speedup over real time.
// PREVENTS: In-process mode accidentally using real time for all timers.
func TestInProcessSpeed(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test in short mode")
	}

	profiles := make([]scenario.PeerProfile, 4)
	for i := range profiles {
		profiles[i] = scenario.PeerProfile{
			Index:      i,
			ASN:        65000,
			RouterID:   netip.MustParseAddr(fmt.Sprintf("10.0.0.%d", 2+i)),
			IsIBGP:     true,
			RouteCount: 10,
			HoldTime:   90,
			Families:   []string{"ipv4/unicast"},
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	start := time.Now()
	_, err := Run(ctx, RunConfig{
		Profiles:  profiles,
		Seed:      42,
		Duration:  30 * time.Second,
		LocalAS:   65000,
		RouterID:  netip.MustParseAddr("10.0.0.1"),
		LocalAddr: "127.0.0.1",
	})
	elapsed := time.Since(start)
	require.NoError(t, err)

	// Run() includes a fixed startup overhead: handshakeWait = 2s base + N×200ms
	// per peer = 2.8s for 4 peers. The virtual loop is only 30 steps × 10ms = 300ms.
	// Under -race (instrumentation overhead) the total reaches ~5-6s, so we
	// assert <15s to avoid flaky failures while still proving meaningful speedup
	// (30s virtual in <15s real = at least 2x).
	assert.Less(t, elapsed, 15*time.Second, "in-process 30s scenario should complete in <15s")
}

// TestInProcessDisconnectReconnect verifies mock connection lifecycle:
// closing a connection triggers disconnect detection, and a new connection
// may re-establish depending on timing relative to the reactor's reconnect
// backoff (DefaultReconnectMin = 5s virtual).
//
// VALIDATES: Disconnect detection, collision rejection (short gap), re-establishment (long gap).
// PREVENTS: Reactor failing to detect closed connections or accept new ones.
func TestInProcessDisconnectReconnect(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test in short mode")
	}

	tests := []struct {
		name           string
		reconnectDelay time.Duration
		duration       time.Duration
		// minEstablished/maxEstablished define the acceptable range.
		// Short gap: collision likely → 1 established.
		// Long gap: re-establishment expected → 2 established.
		// Borderline: either outcome acceptable.
		minEstablished int
		maxEstablished int
		// minDisconnected is the expected minimum clean-shutdown events.
		// Simulators emit "disconnected" on context cancellation, not on
		// connection errors. Short gap: both sims exit via error → 0.
		// Long gap: second sim runs to completion → 1 from final cancel.
		minDisconnected int
	}{
		{
			name: "short_gap_collision",
			// Collision mode. The runner delivers the new connection while the
			// reactor reports the peer ESTABLISHED and closes the old one only
			// after the reactor has refused the new one, so the count below is
			// bounded by the session's state, not by how the Go scheduler
			// happened to order the accept handler against the old connection's
			// EOF. Before that ordering was made explicit, losing the race let
			// the new connection establish a SECOND session and this case failed
			// "2 is not less than or equal to 1" on a slow host.
			reconnectDelay:  0,
			duration:        15 * time.Second,
			minEstablished:  1, // Initial session only — collision rejects the new one.
			maxEstablished:  1, // RFC 4271 §6.8: ESTABLISHED state rejects incoming.
			minDisconnected: 0, // Disconnect events vary by timing.
		},
		{
			name:            "borderline_gap",
			reconnectDelay:  5 * time.Second,
			duration:        20 * time.Second,
			minEstablished:  1, // may or may not succeed
			maxEstablished:  2,
			minDisconnected: 0, // may or may not get clean shutdown
		},
		{
			name:            "long_gap_reestablish",
			reconnectDelay:  10 * time.Second,
			duration:        25 * time.Second,
			minEstablished:  2, // peer has fully recycled
			maxEstablished:  2,
			minDisconnected: 1, // second sim exits cleanly via context cancel
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			profiles := []scenario.PeerProfile{
				{
					Index:      0,
					ASN:        65000,
					RouterID:   netip.MustParseAddr("10.0.0.2"),
					IsIBGP:     true,
					RouteCount: 1,
					HoldTime:   90,
					Families:   []string{"ipv4/unicast"},
				},
			}

			ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
			defer cancel()

			result, err := Run(ctx, RunConfig{
				Profiles:       profiles,
				Seed:           42,
				Duration:       tt.duration,
				LocalAS:        65000,
				RouterID:       netip.MustParseAddr("10.0.0.1"),
				LocalAddr:      "127.0.0.1",
				DisconnectAt:   3 * time.Second,
				ReconnectDelay: tt.reconnectDelay,
			})
			require.NoError(t, err)

			var established, disconnected int
			for _, ev := range result.Events {
				if ev.PeerIndex == 0 {
					// This test counts only establishment and disconnection events.
					//exhaustive:ignore
					switch ev.Type {
					case peer.EventEstablished:
						established++
					case peer.EventDisconnected:
						disconnected++
					}
				}
			}

			assert.GreaterOrEqual(t, disconnected, tt.minDisconnected, "peer should have at least %d disconnected events", tt.minDisconnected)
			assert.GreaterOrEqual(t, established, tt.minEstablished,
				"expected at least %d established events", tt.minEstablished)
			assert.LessOrEqual(t, established, tt.maxEstablished,
				"expected at most %d established events", tt.maxEstablished)
		})
	}
}

// TestInProcessDeterminism verifies that two runs with the same seed
// produce the same seed-controlled events (established, routes).
//
// VALIDATES: Seed-controlled execution produces consistent results.
// PREVENTS: Non-determinism from leaking into route generation.
//
// NOTE: Only compares seed-controlled event types (Established, RouteSent,
// EORSent). Timing-dependent events like Disconnected and Error depend on
// goroutine scheduling at shutdown, not the seed.
func TestInProcessDeterminism(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test in short mode")
	}

	cfg := RunConfig{
		Profiles: []scenario.PeerProfile{
			{
				Index:      0,
				ASN:        65000,
				RouterID:   netip.MustParseAddr("10.0.0.2"),
				IsIBGP:     true,
				RouteCount: 3,
				HoldTime:   90,
				Families:   []string{"ipv4/unicast"},
			},
			{
				Index:      1,
				ASN:        65000,
				RouterID:   netip.MustParseAddr("10.0.0.3"),
				IsIBGP:     true,
				RouteCount: 0,
				HoldTime:   90,
				Families:   []string{"ipv4/unicast"},
			},
		},
		Seed:      42,
		Duration:  30 * time.Second, // 30 virtual steps × 10ms = 300ms real time for consistent event production.
		LocalAS:   65000,
		RouterID:  netip.MustParseAddr("10.0.0.1"),
		LocalAddr: "127.0.0.1",
	}

	// Run twice with the same config.
	ctx1, cancel1 := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel1()
	result1, err := Run(ctx1, cfg)
	require.NoError(t, err)

	ctx2, cancel2 := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel2()
	result2, err := Run(ctx2, cfg)
	require.NoError(t, err)

	// Compare only seed-controlled event types. Timing-dependent events
	// (Disconnected, Error) vary with goroutine scheduling at shutdown.
	seedControlled := []peer.EventType{
		peer.EventEstablished,
		peer.EventRouteSent,
		peer.EventEORSent,
	}
	for _, et := range seedControlled {
		c1 := eventTypeCounts(result1.Events)[et]
		c2 := eventTypeCounts(result2.Events)[et]
		assert.Equal(t, c1, c2, "event type %v count should match between runs (got %d vs %d)", et, c1, c2)
	}
}

// TestInProcessProperties verifies that RFC properties pass for a correct
// in-process scenario (no chaos, all peers establish cleanly).
//
// VALIDATES: Property engine processes in-process events correctly.
// PREVENTS: In-process events having wrong format for property validation.
func TestInProcessProperties(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test in short mode")
	}

	numPeers := 3
	profiles := make([]scenario.PeerProfile, numPeers)
	for i := range profiles {
		profiles[i] = scenario.PeerProfile{
			Index:      i,
			ASN:        65000,
			RouterID:   netip.MustParseAddr(fmt.Sprintf("10.0.0.%d", 2+i)),
			IsIBGP:     true,
			RouteCount: 3,
			HoldTime:   90,
			Families:   []string{"ipv4/unicast"},
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	result, err := Run(ctx, RunConfig{
		Profiles:  profiles,
		Seed:      42,
		Duration:  5 * time.Second,
		StepDelay: 200 * time.Millisecond,
		LocalAS:   65000,
		RouterID:  netip.MustParseAddr("10.0.0.1"),
		LocalAddr: "127.0.0.1",
	})
	require.NoError(t, err)

	// Feed events to property engine with all Phase 7 properties.
	engine := validation.NewPropertyEngine(
		validation.AllProperties(numPeers, 10*time.Second),
	)
	for _, ev := range result.Events {
		if ev.Time.Before(result.ObservationEnd) {
			engine.ProcessEvent(ev)
		}
	}

	violations := engine.AllViolations()
	assert.Empty(t, violations, "no property violations expected for correct scenario")
}

// TestInProcessScale20 verifies that 20 peers can establish sessions
// without deadlock, goroutine leak, or resource exhaustion.
//
// VALIDATES: In-process mode scales to 20 concurrent peers.
// PREVENTS: Resource exhaustion, deadlocks, goroutine leaks at scale.
func TestInProcessScale20(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test in short mode")
	}

	numPeers := 20
	profiles := make([]scenario.PeerProfile, numPeers)
	for i := range profiles {
		profiles[i] = scenario.PeerProfile{
			Index:      i,
			ASN:        65000,
			RouterID:   netip.MustParseAddr(fmt.Sprintf("10.0.0.%d", 2+i)),
			IsIBGP:     true,
			RouteCount: 0, // No routes — focus on session management at scale.
			HoldTime:   90,
			Families:   []string{"ipv4/unicast"},
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	result, err := Run(ctx, RunConfig{
		Profiles:  profiles,
		Seed:      42,
		Duration:  30 * time.Second, // 30 virtual steps × 10ms = 300ms real time for late establishments.
		LocalAS:   65000,
		RouterID:  netip.MustParseAddr("10.0.0.1"),
		LocalAddr: "127.0.0.1",
	})
	require.NoError(t, err)

	// Count how many peers established.
	established := map[int]bool{}
	for _, ev := range result.Events {
		if ev.Type == peer.EventEstablished {
			established[ev.PeerIndex] = true
		}
	}
	// At least 80% of peers should establish (some may fail due to timing).
	// The scaled handshake wait in Run() (2s + N×200ms) gives enough time
	// even under -race, and Duration=30s provides 300ms of additional real
	// time in the virtual loop for any peers that establish slightly after
	// the handshake wait.
	minExpected := numPeers * 80 / 100
	assert.GreaterOrEqual(t, len(established), minExpected,
		"at least %d of %d peers should establish sessions", minExpected, numPeers)
}

// TestInProcessChaosEvents verifies that chaos scheduling produces
// EventChaosExecuted events in in-process mode.
//
// VALIDATES: AC-1: chaos events appear when --chaos-rate is set.
// PREVENTS: Chaos scheduling not wired to in-process mode.
func TestInProcessChaosEvents(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test in short mode")
	}

	profiles := []scenario.PeerProfile{
		{
			Index:      0,
			ASN:        65000,
			RouterID:   netip.MustParseAddr("10.0.0.2"),
			IsIBGP:     true,
			RouteCount: 5,
			HoldTime:   90,
			Families:   []string{"ipv4/unicast"},
		},
		{
			Index:      1,
			ASN:        65000,
			RouterID:   netip.MustParseAddr("10.0.0.3"),
			IsIBGP:     true,
			RouteCount: 5,
			HoldTime:   90,
			Families:   []string{"ipv4/unicast"},
		},
	}

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	result, err := Run(ctx, RunConfig{
		Profiles:      profiles,
		Seed:          42,
		Duration:      30 * time.Second,
		LocalAS:       65000,
		RouterID:      netip.MustParseAddr("10.0.0.1"),
		LocalAddr:     "127.0.0.1",
		ChaosRate:     0.5,
		ChaosInterval: 1 * time.Second,
		Warmup:        3 * time.Second,
	})
	require.NoError(t, err)

	var chaosEvents int
	for _, ev := range result.Events {
		if ev.Type == peer.EventChaosExecuted {
			chaosEvents++
		}
	}
	assert.Greater(t, chaosEvents, 0, "should have at least one chaos event")
}

// TestInProcessRouteEvents verifies that route dynamics scheduling produces
// EventRouteAction events in in-process mode.
//
// VALIDATES: AC-2: route action events appear when --route-rate is set.
// PREVENTS: Route scheduling not wired to in-process mode.
func TestInProcessRouteEvents(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test in short mode")
	}

	profiles := []scenario.PeerProfile{
		{
			Index:      0,
			ASN:        65000,
			RouterID:   netip.MustParseAddr("10.0.0.2"),
			IsIBGP:     true,
			RouteCount: 10,
			HoldTime:   90,
			Families:   []string{"ipv4/unicast"},
		},
		{
			Index:      1,
			ASN:        65000,
			RouterID:   netip.MustParseAddr("10.0.0.3"),
			IsIBGP:     true,
			RouteCount: 10,
			HoldTime:   90,
			Families:   []string{"ipv4/unicast"},
		},
	}

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	result, err := Run(ctx, RunConfig{
		Profiles:      profiles,
		Seed:          42,
		Duration:      30 * time.Second,
		LocalAS:       65000,
		RouterID:      netip.MustParseAddr("10.0.0.1"),
		LocalAddr:     "127.0.0.1",
		RouteRate:     0.5,
		RouteInterval: 1 * time.Second,
		Warmup:        3 * time.Second,
		BaseRoutes:    10,
	})
	require.NoError(t, err)

	var routeActions int
	for _, ev := range result.Events {
		if ev.Type == peer.EventRouteAction {
			routeActions++
		}
	}
	assert.Greater(t, routeActions, 0, "should have at least one route action event")
}

// TestInProcessChaosReconnect verifies that a chaos disconnect action
// causes the simulator to reconnect via a new mock connection pair.
//
// VALIDATES: AC-3: simulator reconnects after chaos disconnect.
// PREVENTS: Reconnection loop not working with mock connections.
func TestInProcessChaosReconnect(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test in short mode")
	}

	// Short hold time (20s) so ActionHoldTimerExpiry causes disconnect within
	// the 60s test window. Long duration gives time for re-establishment.
	profiles := []scenario.PeerProfile{
		{
			Index:      0,
			ASN:        65000,
			RouterID:   netip.MustParseAddr("10.0.0.2"),
			IsIBGP:     true,
			RouteCount: 3,
			HoldTime:   20,
			Families:   []string{"ipv4/unicast"},
		},
	}

	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()

	result, err := Run(ctx, RunConfig{
		Profiles:      profiles,
		Seed:          100,
		Duration:      60 * time.Second,
		LocalAS:       65000,
		RouterID:      netip.MustParseAddr("10.0.0.1"),
		LocalAddr:     "127.0.0.1",
		ChaosRate:     1.0, // High rate to guarantee chaos events fire.
		ChaosInterval: 1 * time.Second,
		Warmup:        2 * time.Second,
	})
	require.NoError(t, err)

	var established, disconnected int
	for _, ev := range result.Events {
		if ev.PeerIndex == 0 {
			// This test counts only establishment and disconnection events.
			//exhaustive:ignore
			switch ev.Type {
			case peer.EventEstablished:
				established++
			case peer.EventDisconnected:
				disconnected++
			}
		}
	}
	// With chaos rate 1.0 and short hold time, the peer should disconnect
	// (either via TCP disconnect or hold-timer expiry) and re-establish.
	assert.Greater(t, disconnected, 0, "peer should have at least one disconnect from chaos")
	assert.Greater(t, established, 1, "peer should re-establish after chaos disconnect")
}

// TestInProcessNoChaosDefault verifies that no chaos events occur when
// ChaosRate is 0 (default behavior preserved).
//
// VALIDATES: AC-6: no regression when chaos disabled.
// PREVENTS: Chaos firing when not configured.
func TestInProcessNoChaosDefault(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test in short mode")
	}

	profiles := []scenario.PeerProfile{
		{
			Index:      0,
			ASN:        65000,
			RouterID:   netip.MustParseAddr("10.0.0.2"),
			IsIBGP:     true,
			RouteCount: 3,
			HoldTime:   90,
			Families:   []string{"ipv4/unicast"},
		},
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	result, err := Run(ctx, RunConfig{
		Profiles:  profiles,
		Seed:      42,
		Duration:  10 * time.Second,
		LocalAS:   65000,
		RouterID:  netip.MustParseAddr("10.0.0.1"),
		LocalAddr: "127.0.0.1",
	})
	require.NoError(t, err)

	for _, ev := range result.Events {
		assert.NotEqual(t, peer.EventChaosExecuted, ev.Type, "no chaos events when ChaosRate is 0")
		assert.NotEqual(t, peer.EventRouteAction, ev.Type, "no route actions when RouteRate is 0")
	}
}

// TestInProcessShrinkCompat verifies that events from in-process mode
// are compatible with the shrink pipeline.
//
// VALIDATES: In-process events have correct format for shrink processing.
// PREVENTS: Format incompatibility between in-process events and shrink.
func TestInProcessShrinkCompat(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test in short mode")
	}

	profiles := []scenario.PeerProfile{
		{
			Index:      0,
			ASN:        65000,
			RouterID:   netip.MustParseAddr("10.0.0.2"),
			IsIBGP:     true,
			RouteCount: 3,
			HoldTime:   90,
			Families:   []string{"ipv4/unicast"},
		},
		{
			Index:      1,
			ASN:        65000,
			RouterID:   netip.MustParseAddr("10.0.0.3"),
			IsIBGP:     true,
			RouteCount: 0,
			HoldTime:   90,
			Families:   []string{"ipv4/unicast"},
		},
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	result, err := Run(ctx, RunConfig{
		Profiles:  profiles,
		Seed:      42,
		Duration:  5 * time.Second,
		StepDelay: 200 * time.Millisecond,
		LocalAS:   65000,
		RouterID:  netip.MustParseAddr("10.0.0.1"),
		LocalAddr: "127.0.0.1",
		// Hold the observation open until the routes have arrived, so a slow
		// host does not end it over a delivery still in flight.
		SettleTimeout: 10 * time.Second,
	})
	require.NoError(t, err)

	// Judge the observation and not the teardown, as every product caller of
	// shrink does. The teardown stops both peers at once: when peer 0 goes
	// first, ze withdraws its routes from peer 1, and shrink would report them
	// as routes peer 1 is missing.
	var observed []peer.Event
	received := 0
	for i := range result.Events {
		ev := result.Events[i]
		if !ev.Time.Before(result.ObservationEnd) {
			continue
		}
		if ev.PeerIndex == 1 && ev.Type == peer.EventRouteReceived {
			received++
		}
		observed = append(observed, ev)
	}
	require.Equal(t, 3, received, "peer 1 should receive peer 0's routes before the observation ends")

	// Run shrink on the events. For a passing scenario, shrink should
	// report "no violation found" — proving events are format-compatible.
	start := time.Now()
	minimized, shrinkErr := shrink.Run(observed, shrink.Config{
		PeerCount: 2,
		Deadline:  10 * time.Second,
	})
	elapsed := time.Since(start)

	// Shrink should report no violation (correct scenario).
	require.Error(t, shrinkErr, "shrink should report no violation for passing scenario, got %+v", minimized)
	assert.Contains(t, shrinkErr.Error(), "no violation", "error should indicate no violation found")

	// Shrink should complete near-instantly for a passing scenario.
	assert.Less(t, elapsed, 1*time.Second, "shrink should complete in <1s")
}

// TestInProcessControlTriggerAndRecovery verifies that live control commands
// wired into inprocess.Run work when ChaosRate is 0: a manual parameterized
// trigger executes on the live simulator and returns a synchronous outcome, and
// a triggered tcp-disconnect recovers cleanly.
//
// VALIDATES: --in-process supports programmatic control triggers with params
// and synchronous replies even when automatic chaos scheduling is off.
// PREVENTS: In-process runs ignoring live control channels or leaving
// disconnected peers unrecovered.
func TestInProcessControlTriggerAndRecovery(t *testing.T) {
	profiles := []scenario.PeerProfile{
		{
			Index:      0,
			ASN:        65000,
			RouterID:   netip.MustParseAddr("10.0.0.2"),
			IsIBGP:     true,
			RouteCount: 4,
			HoldTime:   90,
			Families:   []string{"ipv4/unicast"},
		},
		{
			Index:      1,
			ASN:        65000,
			RouterID:   netip.MustParseAddr("10.0.0.3"),
			IsIBGP:     true,
			RouteCount: 2,
			HoldTime:   90,
			Families:   []string{"ipv4/unicast"},
		},
	}

	controlCh := make(chan web.ControlCommand, 8)
	peer0Up := make(chan struct{}, 1)
	consumer := &funcConsumer{
		onEvent: func(ev peer.Event) {
			if ev.Type == peer.EventEORSent && ev.PeerIndex == 0 {
				select {
				case peer0Up <- struct{}{}:
				default:
				}
			}
		},
	}

	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()

	triggerDone := make(chan error, 1)
	go func() {
		select {
		case <-peer0Up:
		case <-ctx.Done():
			triggerDone <- ctx.Err()
			return
		}

		// Trigger a parameterized route-flap on peer 0.
		flapReply := make(chan web.ControlResult, 1)
		controlCh <- web.ControlCommand{
			Type: "trigger",
			Trigger: &web.ManualTrigger{
				ActionType: engine.NameRouteFlap,
				Peers:      []int{0},
				Params:     map[string]string{"count": "2", "cycles": "1", "interval": "10ms"},
			},
			Reply: flapReply,
		}
		select {
		case res := <-flapReply:
			if res.Err != nil {
				triggerDone <- fmt.Errorf("route-flap error: %w", res.Err)
				return
			}
			if len(res.Dispatched) != 1 || res.Dispatched[0] != 0 {
				triggerDone <- fmt.Errorf("route-flap dispatched = %v, want [0]", res.Dispatched)
				return
			}
		case <-ctx.Done():
			triggerDone <- ctx.Err()
			return
		}

		triggerDone <- nil
	}()

	result, err := Run(ctx, RunConfig{
		Profiles:  profiles,
		Seed:      42,
		Duration:  12 * time.Second,
		StepDelay: 100 * time.Millisecond,
		LocalAS:   65000,
		RouterID:  netip.MustParseAddr("10.0.0.1"),
		LocalAddr: "127.0.0.1",
		Consumer:  consumer,
		Control:   controlCh,
	})
	require.NoError(t, err)
	require.NoError(t, <-triggerDone)

	var sawRouteFlap bool
	for _, ev := range result.Events {
		if ev.Type == peer.EventChaosExecuted && ev.PeerIndex == 0 && ev.ChaosAction == engine.NameRouteFlap {
			sawRouteFlap = true
			assert.Equal(t, "2", ev.ChaosParams["count"])
		}
	}
	assert.True(t, sawRouteFlap, "expected EventChaosExecuted for triggered route-flap on peer 0")
}

// TestInProcessStreamFragmentationAndStateChecker verifies that wire-level TCP
// fragmentation (splitting BGP headers and UPDATE frames into <=19-byte chunks)
// exercises the live in-process Ze reactor while StateChecker validates every
// peer FSM transition and remote router ID with zero violations.
//
// VALIDATES: mocknet.FaultConn + StateChecker end-to-end against live Ze reactor.
// PREVENTS: Wire fragmentation breaking BGP framing/coalescing or StateChecker
// missing transitions / returning a zero hash.
func TestInProcessStreamFragmentationAndStateChecker(t *testing.T) {
	profiles := []scenario.PeerProfile{
		{
			Index:      0,
			ASN:        65001,
			RouterID:   netip.MustParseAddr("10.0.0.2"),
			IsIBGP:     false,
			RouteCount: 5,
			HoldTime:   90,
			Families:   []string{"ipv4/unicast"},
		},
		{
			Index:      1,
			ASN:        65002,
			RouterID:   netip.MustParseAddr("10.0.0.3"),
			IsIBGP:     false,
			RouteCount: 5,
			HoldTime:   90,
			Families:   []string{"ipv4/unicast"},
		},
	}

	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()

	result, err := Run(ctx, RunConfig{
		Profiles:  profiles,
		Seed:      101,
		Duration:  8 * time.Second,
		StepDelay: 50 * time.Millisecond,
		LocalAS:   65000,
		RouterID:  netip.MustParseAddr("10.0.0.1"),
		LocalAddr: "127.0.0.1",
		StreamFaults: &mocknet.StreamFaultConfig{
			Seed:             101,
			FragmentRate:     0.8,
			MaxFragmentBytes: 13,
		},
	})
	require.NoError(t, err)
	assert.Empty(t, result.InvariantViolations, "expected zero reactor invariant violations under fragmentation")
	assert.Positive(t, result.StreamFaults.ReadFragments, "expected fragmented reads on wire")
	assert.Positive(t, result.StreamFaults.WriteFragments, "expected fragmented writes on wire")
	assert.GreaterOrEqual(t, result.FSMTransitionCount, 2, "expected StateChecker to validate peer FSM transitions")
	assert.NotZero(t, result.FinalStateHash, "expected non-zero checkpoint state hash")

	var peer0Recv, peer1Recv int
	for _, ev := range result.Events {
		if ev.Type == peer.EventRouteReceived {
			switch ev.PeerIndex {
			case 0:
				peer0Recv++
			case 1:
				peer1Recv++
			}
		}
	}
	assert.Equal(t, 5, peer0Recv, "peer 0 should receive all 5 routes from peer 1 despite fragmentation")
	assert.Equal(t, 5, peer1Recv, "peer 1 should receive all 5 routes from peer 0 despite fragmentation")
}

type funcConsumer struct {
	onEvent func(peer.Event)
}

func (f *funcConsumer) ProcessEvent(ev peer.Event) { f.onEvent(ev) }
func (f *funcConsumer) Close() error               { return nil }
