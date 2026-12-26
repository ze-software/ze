package monitor

import (
	"bytes"
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"os"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/commandtest"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	bgpevents "github.com/ze-software/ze/internal/core/bgp/events"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/events"
)

// TestMain registers the RIB event namespace the `monitor event` tests name
// (cache, route): the bgp-rib plugin registers it in a daemon, and this test
// binary does not link that plugin. The BGP namespace is registered by
// internal/component/bgp/plugin, which filter_words_test.go links, so its
// event types are the daemon's own, with no direction word among them.
func TestMain(m *testing.M) {
	if err := events.RegisterNamespace(ribevents.Namespace, ribevents.EventCache, ribevents.EventRoute); err != nil {
		fmt.Fprintln(os.Stderr, "register the RIB event namespace:", err) //nolint:errcheck // test setup output
		os.Exit(1)
	}
	os.Exit(m.Run())
}

// syncBuffer is a thread-safe bytes.Buffer for concurrent read/write in tests.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (sb *syncBuffer) Write(p []byte) (int, error) {
	sb.mu.Lock()
	defer sb.mu.Unlock()
	return sb.buf.Write(p)
}

func (sb *syncBuffer) String() string {
	sb.mu.Lock()
	defer sb.mu.Unlock()
	return sb.buf.String()
}

// =============================================================================
// ze-bgp:monitor RPC
// =============================================================================

// TestMonitorRPCIsStreamingOnly proves the ze-bgp:monitor RPC answers no
// one-shot reply: `monitor bgp` is declared streaming-only, and its RPC is the
// shared StreamingOnlyRPC, which answers an error if a route ever skipped the
// refusal. It replaces the old handleMonitor tests, which asserted the
// `{"status":"monitor-configured"}` echo. The argument parsing they also
// covered is proven by the tests of filter_words_test.go and, on the streaming
// path, by TestStreamMonitorWithFilters and TestStreamMonitorInvalidArgs.
//
// VALIDATES: the registered handler for WireMethod returns an error and no reply.
// PREVENTS: a one-shot surface answering a reply that looks like success and carries nothing.
func TestMonitorRPCIsStreamingOnly(t *testing.T) {
	oneShot, ok := plugindispatch.StreamingOneShot("monitor bgp")
	require.True(t, ok, "monitor bgp has no streaming registration")
	require.Equal(t, plugindispatch.OneShotStreamingOnly, oneShot)

	found := false
	for _, reg := range plugindispatch.AllBuiltinRPCs() {
		if reg.WireMethod != WireMethod {
			continue
		}
		found = true
		resp, err := reg.Handler(&plugindispatch.CommandContext{}, commandtest.Args("peer", "10.0.0.1"))
		require.Error(t, err, "the streaming-only RPC answered a reply: %+v", resp)
		require.Nil(t, resp)
	}
	require.True(t, found, "no RPC registered for %s", WireMethod)
}

// =============================================================================
// buildSubscriptions Tests (Fix #9)
// =============================================================================

// TestBuildSubscriptions verifies subscription construction from parsed options.
//
// VALIDATES: Correct subscription count, direction and namespace, and no
// subscription narrowing the peers, which the monitor client does by
// opts.Peers (TestMonitorLimitPeerSelectsTheMatchingPeers proves it).
// PREVENTS: Wrong number of subscriptions, or a PeerFilter the client refuses.
func TestBuildSubscriptions(t *testing.T) {
	tests := []struct {
		name      string
		opts      *pluginserver.EventMonitorOpts
		wantCount int
		wantDir   events.Direction
	}{
		{
			name:      "no_filters_subscribes_all_events",
			opts:      &pluginserver.EventMonitorOpts{},
			wantCount: len(allBGPEventTypes),
			wantDir:   events.DirBoth,
		},
		{
			name:      "specific_events",
			opts:      &pluginserver.EventMonitorOpts{IncludeTypes: []string{"update", "state"}},
			wantCount: 2,
			wantDir:   events.DirBoth,
		},
		{
			name:      "excluded_events",
			opts:      &pluginserver.EventMonitorOpts{ExcludeTypes: []string{"keepalive"}},
			wantCount: len(allBGPEventTypes) - 1,
			wantDir:   events.DirBoth,
		},
		{
			name:      "with_peer_filter",
			opts:      &pluginserver.EventMonitorOpts{Peer: "10.0.0.1"},
			wantCount: len(allBGPEventTypes),
			wantDir:   events.DirBoth,
		},
		{
			name:      "with_direction",
			opts:      &pluginserver.EventMonitorOpts{Direction: "received"},
			wantCount: len(allBGPEventTypes),
			wantDir:   events.DirReceived,
		},
		{
			name:      "all_filters",
			opts:      &pluginserver.EventMonitorOpts{Peer: "10.0.0.2", IncludeTypes: []string{"update"}, Direction: "sent"},
			wantCount: 1,
			wantDir:   events.DirSent,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			subs := buildSubscriptions(tt.opts)
			require.Len(t, subs, tt.wantCount)

			for _, sub := range subs {
				assert.Equal(t, "bgp", sub.Namespace.String(), "namespace should be bgp")
				assert.Equal(t, tt.wantDir, sub.Direction, "direction mismatch")
				// The monitor client narrows the peers by opts.Peers, so no
				// subscription carries a PeerFilter, with or without a peer.
				assert.Nil(t, sub.PeerFilter, "a monitor subscription narrows no peer: the client does")
			}
		})
	}
}

// =============================================================================
// formatHeader Tests (Fix #9)
// =============================================================================

// TestFormatHeader verifies header line construction from parsed options.
//
// VALIDATES: Header reflects active filters or "all events, all peers" when none.
// PREVENTS: Missing or incorrect filter display in header.
func TestFormatHeader(t *testing.T) {
	tests := []struct {
		name string
		opts *pluginserver.EventMonitorOpts
		want string
	}{
		{
			name: "no_filters",
			opts: &pluginserver.EventMonitorOpts{},
			want: "monitoring: all events, all peers",
		},
		{
			name: "peer_only",
			opts: &pluginserver.EventMonitorOpts{Peer: "10.0.0.1"},
			want: "monitoring: peer=10.0.0.1",
		},
		{
			name: "event_only",
			opts: &pluginserver.EventMonitorOpts{IncludeTypes: []string{"update", "state"}},
			want: "monitoring: event=update,state",
		},
		{
			name: "direction_only",
			opts: &pluginserver.EventMonitorOpts{Direction: "received"},
			want: "monitoring: direction=received",
		},
		{
			name: "all_filters",
			opts: &pluginserver.EventMonitorOpts{Peer: "10.0.0.1", IncludeTypes: []string{"update", "state"}, Direction: "received"},
			want: "monitoring: peer=10.0.0.1 event=update,state direction=received",
		},
		{
			name: "events_left_out",
			opts: &pluginserver.EventMonitorOpts{ExcludeTypes: []string{"keepalive", "open"}},
			want: "monitoring: event=!keepalive,open",
		},
		{
			name: "peer_glob",
			opts: &pluginserver.EventMonitorOpts{Peer: "*"},
			want: "monitoring: peer=*",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := formatHeader(tt.opts)
			assert.Equal(t, tt.want, got)
		})
	}
}

// =============================================================================
// StreamMonitor Integration Test (Fix #10)
// =============================================================================

// TestStreamMonitor verifies end-to-end streaming: register, deliver, cancel, output.
//
// VALIDATES: StreamMonitor writes header, receives delivered events, and exits on cancel.
// PREVENTS: StreamMonitor failing to register, deliver, or clean up.
func TestStreamMonitor(t *testing.T) {
	mm := pluginserver.NewMonitorManager()
	ctx, cancel := context.WithCancel(t.Context())

	var buf syncBuffer
	done := make(chan error, 1)
	go func() {
		done <- StreamMonitor(ctx, mm, &buf, nil) // no filters = all events
	}()

	// Wait for the monitor client to register.
	require.Eventually(t, func() bool {
		return mm.Count() == 1
	}, 2*time.Second, 10*time.Millisecond, "monitor client should register")

	// Deliver an event.
	eventJSON := `{"type":"bgp","bgp":{"peer":{"address":"10.0.0.1","remote":{"as":65001}},"message":{"type":"update","direction":"received"}}}`
	mm.Deliver(bgpevents.Namespace, bgpevents.EventUpdate, events.DirectionReceived, "10.0.0.1", "", eventJSON)

	// Wait for the event to appear in output.
	require.Eventually(t, func() bool {
		return strings.Contains(buf.String(), eventJSON)
	}, 2*time.Second, 10*time.Millisecond, "event should appear in output")

	// Cancel and collect.
	cancel()
	err := <-done
	require.NoError(t, err)

	// Verify output contains header + event.
	output := buf.String()
	lines := strings.Split(strings.TrimSpace(output), "\n")
	require.GreaterOrEqual(t, len(lines), 2, "output should have header + at least one event")
	assert.Equal(t, "monitoring: all events, all peers", lines[0])
	assert.Contains(t, lines[1], eventJSON)

	// Monitor should have been removed after StreamMonitor returns.
	assert.Equal(t, 0, mm.Count(), "monitor client should be removed after exit")
}

// TestStreamMonitorWithFilters verifies streaming with peer and event filters.
//
// VALIDATES: Only matching events are delivered when filters are set.
// PREVENTS: Filters ignored during streaming.
func TestStreamMonitorWithFilters(t *testing.T) {
	mm := pluginserver.NewMonitorManager()
	ctx, cancel := context.WithCancel(t.Context())

	var buf syncBuffer
	done := make(chan error, 1)
	go func() {
		done <- StreamMonitor(ctx, mm, &buf, []command.PipeOperation{
			{Name: pipeOpLimit, Args: []string{"peer", "10.0.0.1"}},
			{Name: pipeOpLimit, Args: []string{"event", "update"}},
		})
	}()

	// Wait for registration.
	require.Eventually(t, func() bool {
		return mm.Count() == 1
	}, 2*time.Second, 10*time.Millisecond)

	// Deliver matching event.
	matchEvent := `{"type":"bgp","bgp":{"peer":{"address":"10.0.0.1","remote":{"as":65001}},"message":{"type":"update","direction":"received"}}}`
	mm.Deliver(bgpevents.Namespace, bgpevents.EventUpdate, events.DirectionReceived, "10.0.0.1", "", matchEvent)

	// Deliver non-matching event (different peer).
	noMatchEvent := `{"type":"bgp","bgp":{"peer":{"address":"10.0.0.2","remote":{"as":65002}},"message":{"type":"update","direction":"received"}}}`
	mm.Deliver(bgpevents.Namespace, bgpevents.EventUpdate, events.DirectionReceived, "10.0.0.2", "", noMatchEvent)

	// Wait for the matching event.
	require.Eventually(t, func() bool {
		return strings.Contains(buf.String(), matchEvent)
	}, 2*time.Second, 10*time.Millisecond)

	// Verify non-matching event does NOT arrive within a reasonable window.
	require.Never(t, func() bool {
		return strings.Contains(buf.String(), noMatchEvent)
	}, 50*time.Millisecond, 10*time.Millisecond, "non-matching event should not appear")

	cancel()
	err := <-done
	require.NoError(t, err)

	output := buf.String()
	assert.Contains(t, output, matchEvent, "matching event should appear")
	assert.NotContains(t, output, noMatchEvent, "non-matching event should not appear")
}

// TestStreamMonitorInvalidArgs verifies StreamMonitor returns error for an
// operation it does not declare and for a key given twice.
//
// VALIDATES: Such operations cause immediate error return without registering.
// PREVENTS: StreamMonitor blocking forever on bad input, or dropping a value.
func TestStreamMonitorInvalidArgs(t *testing.T) {
	for _, ops := range [][]command.PipeOperation{
		{{Name: "bogus"}},
		{{Name: pipeOpLimit, Args: []string{"family", "ipv4/unicast"}}},
		{{Name: pipeOpLimit, Args: []string{"peer", "10.0.0.1"}}, {Name: pipeOpLimit, Args: []string{"peer", "10.0.0.2"}}},
	} {
		mm := pluginserver.NewMonitorManager()
		var buf bytes.Buffer
		err := StreamMonitor(t.Context(), mm, &buf, ops)
		require.Error(t, err, "%v", ops)
		assert.Equal(t, 0, mm.Count(), "no client should be registered on error")
	}
}
