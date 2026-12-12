package server

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/netip"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/core/events"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/selector"
)

// limitOps answers one `| limit <key> <value>` operation per key and value pair.
func limitOps(pairs ...string) []command.PipeOperation {
	ops := make([]command.PipeOperation, 0, len(pairs)/2)
	for i := 0; i+1 < len(pairs); i += 2 {
		ops = append(ops, command.PipeOperation{Name: "limit", Args: []string{pairs[i], pairs[i+1]}})
	}
	return ops
}

// VALIDATES: AC-1 -- no `| limit` means all events, all peers, both directions.
// PREVENTS: Default subscription missing event types.
func TestParseMonitorLimitsNone(t *testing.T) {
	opts, err := ParseMonitorLimits(EventMonitorCommand, nil)
	require.NoError(t, err)
	assert.Equal(t, EventMonitorOpts{}, *opts, "no narrowing")
}

// VALIDATES: AC-2, AC-3, AC-5 -- `| limit event` keeps the listed types, or
// leaves them out after a leading !, beside `| limit peer` (an exclusion
// included, the name's case kept) and `| limit direction`, in any order.
// PREVENTS: a declared key the stream does not read, which streams every event.
func TestParseMonitorLimitsReadsEveryKey(t *testing.T) {
	tests := []struct {
		name string
		ops  []command.PipeOperation
		want EventMonitorOpts
	}{
		{"kept types", limitOps("event", "update,state"), EventMonitorOpts{IncludeTypes: []string{"update", "state"}}},
		{"left-out types", limitOps("event", "!keepalive"), EventMonitorOpts{ExcludeTypes: []string{"keepalive"}}},
		{
			"every key in any order",
			limitOps("direction", "sent", "peer", "10.0.0.1", "event", "update"),
			EventMonitorOpts{IncludeTypes: []string{"update"}, Peer: "10.0.0.1", Peers: selector.Addr(netip.MustParseAddr("10.0.0.1")), Direction: "sent"},
		},
		{"peer exclusion", limitOps("peer", "!10.0.0.1"), EventMonitorOpts{Peer: "!10.0.0.1", Peers: selector.ExcludeAddr(netip.MustParseAddr("10.0.0.1"))}},
		{"peer name case", limitOps("PEER", "MyRouter-1"), EventMonitorOpts{Peer: "MyRouter-1", Peers: selector.PeerName("MyRouter-1")}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			opts, err := ParseMonitorLimits(EventMonitorCommand, tt.ops)
			require.NoError(t, err)
			assert.Equal(t, tt.want, *opts)
		})
	}
}

// VALIDATES: AC-4 -- a key given twice (kept and left-out types included, the
// old include and exclude together), an operation or key the stream does not
// declare, and a value whose form the reader does not hold are each refused
// with an operator error.
// PREVENTS: a second value silently dropped, or an undeclared narrowing
// streaming every event.
func TestParseMonitorLimitsRefuses(t *testing.T) {
	tests := []struct {
		name string
		ops  []command.PipeOperation
	}{
		{"peer twice", limitOps("peer", "10.0.0.1", "peer", "10.0.0.2")},
		{"kept and left-out types", limitOps("event", "update", "event", "!state")},
		{"direction twice", limitOps("direction", "sent", "direction", "received")},
		{"undeclared key", limitOps("family", "ipv4/unicast")},
		{"undeclared operation", []command.PipeOperation{{Name: "where", Args: []string{"peer", "=", "x"}}}},
		{"trailing comma", limitOps("event", "update,")},
		{"bare exclusion", limitOps("event", "!")},
		{"direction both", limitOps("direction", "both")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := ParseMonitorLimits(EventMonitorCommand, tt.ops)
			require.Error(t, err)
			_, ok := errors.AsType[*opererr.Error](err)
			assert.True(t, ok, "not an operator error: %v", err)
		})
	}
}

// VALIDATES: SplitEventSelection reads a comma-separated list and a leading
// ! before it, and refuses an empty value, a ! alone, a second !, and an
// empty type (a trailing or doubled comma).
// PREVENTS: an empty event type subscribing to nothing, read as "no events".
func TestSplitEventSelection(t *testing.T) {
	selection, ok := SplitEventSelection("update,state")
	require.True(t, ok)
	assert.Equal(t, EventSelection{Types: []string{"update", "state"}}, selection)
	selection, ok = SplitEventSelection("!keepalive")
	require.True(t, ok)
	assert.Equal(t, EventSelection{Types: []string{"keepalive"}, Exclude: true}, selection)
	for _, value := range []string{"", "!", "!!keepalive", "update,", ",update", "update,,state"} {
		_, ok := SplitEventSelection(value)
		assert.False(t, ok, "%q must be refused", value)
	}
}

// VALIDATES: a space typed before the leading ! (` !keepalive`, reachable only
// quoted) is trimmed before the ! is read, so the value leaves keepalive out,
// as `!keepalive` does; spaces after the ! and around each type are trimmed
// too. A ! that leads no list, after a comma with or without a space
// (`update, !keepalive`), or after a first ! across a space (`! !keepalive`),
// is refused as a form error, because the ! applies to the whole list.
// PREVENTS: ` !keepalive` read as the event type `!keepalive`, which no
// namespace holds, so the operator's exclusion is refused as an unknown type;
// and `update, !keepalive` passing the form check and refused as an unknown
// type instead of naming the form the ! takes.
func TestSplitEventSelectionTrimsBeforeTheExclusion(t *testing.T) {
	excluded := EventSelection{Types: []string{"keepalive"}, Exclude: true}
	for _, value := range []string{" !keepalive", "  !keepalive ", "! keepalive", "\t!keepalive"} {
		selection, ok := SplitEventSelection(value)
		require.True(t, ok, "%q must be accepted", value)
		assert.Equal(t, excluded, selection, "%q", value)
	}
	selection, ok := SplitEventSelection(" ! keepalive , open ")
	require.True(t, ok)
	assert.Equal(t, EventSelection{Types: []string{"keepalive", "open"}, Exclude: true}, selection)
	for _, value := range []string{"update, !keepalive", "update,!keepalive", "!update, !keepalive", "! !keepalive", " ! "} {
		_, ok := SplitEventSelection(value)
		assert.False(t, ok, "%q must be refused", value)
	}
}

// VALIDATES: Default subscriptions include all event types dynamically.
// PREVENTS: Hardcoded event type list missing newer types (congested, resumed, rpki).
func TestBuildEventMonitorSubscriptionsDefault(t *testing.T) {
	opts := &EventMonitorOpts{}
	subs := BuildEventMonitorSubscriptions(opts)

	var types []string
	for _, s := range subs {
		types = append(types, s.EventType.String())
	}
	// Must include types that the old hardcoded allBGPEventTypes missed.
	assert.Contains(t, types, "congested", "should include congested (was missing from old list)")
	assert.Contains(t, types, "resumed", "should include resumed (was missing from old list)")
	assert.Contains(t, types, "rpki", "should include rpki (was missing from old list)")
	// Must include RIB types too.
	assert.Contains(t, types, "cache", "should include rib cache")
	assert.Contains(t, types, "route", "should include rib route")
	// Must NOT include "sent" (it's a direction flag in the BGP namespace, not an event type).
	assert.NotContains(t, types, "sent", "sent is a direction, not an event type")
}

// VALIDATES: AC-2 -- BuildEventMonitorSubscriptions with include filter subscribes to listed types only.
// PREVENTS: Include filter not limiting event delivery.
func TestBuildEventMonitorSubscriptionsInclude(t *testing.T) {
	opts := &EventMonitorOpts{
		IncludeTypes: []string{"update", "state"},
	}
	subs := BuildEventMonitorSubscriptions(opts)

	var eventTypes []string
	for _, s := range subs {
		eventTypes = append(eventTypes, fmt.Sprintf("%s/%s", s.Namespace, s.EventType))
	}
	assert.Contains(t, eventTypes, "bgp/update")
	assert.Contains(t, eventTypes, "bgp/state")
	assert.NotContains(t, eventTypes, "bgp/keepalive")
}

// VALIDATES: AC-3 -- BuildEventMonitorSubscriptions with exclude filter subscribes to all except excluded.
// PREVENTS: Exclude filter not actually excluding event types.
func TestBuildEventMonitorSubscriptionsExclude(t *testing.T) {
	opts := &EventMonitorOpts{
		ExcludeTypes: []string{"keepalive"},
	}
	subs := BuildEventMonitorSubscriptions(opts)

	var eventTypes []string
	for _, s := range subs {
		eventTypes = append(eventTypes, s.EventType.String())
	}
	assert.NotContains(t, eventTypes, "keepalive")
	assert.Contains(t, eventTypes, "update")
	assert.Contains(t, eventTypes, "state")
}

// VALIDATES: AC-6 -- direction filter applied to all subscriptions.
// PREVENTS: Direction filter ignored during subscription building.
func TestBuildEventMonitorSubscriptionsDirection(t *testing.T) {
	opts := &EventMonitorOpts{
		Direction: events.DirectionReceived,
	}
	subs := BuildEventMonitorSubscriptions(opts)
	require.NotEmpty(t, subs)
	for _, s := range subs {
		assert.Equal(t, events.DirReceived, s.Direction,
			"all subscriptions should have direction=received, got %s for %s/%s", s.Direction, s.Namespace, s.EventType)
	}
}

// VALIDATES: the subscriptions of a stream with `| limit peer` select no
// peer, and the client built from them and the parsed selection streams the
// selected peer's events and leaves out another's.
// PREVENTS: the peer narrowing silently dropped between the parsed options
// and the monitor client, or kept as a literal PeerFilter the client refuses.
func TestBuildEventMonitorSubscriptionsPeerFilter(t *testing.T) {
	opts, err := ParseMonitorLimits(EventMonitorCommand, limitOps("peer", "10.0.0.1"))
	require.NoError(t, err)
	subs := BuildEventMonitorSubscriptions(opts)
	require.NotEmpty(t, subs)
	for _, s := range subs {
		require.Nil(t, s.PeerFilter, "a monitor subscription narrows no peer: the client does")
	}
	mc := NewMonitorClient(t.Context(), "peer", opts.Peers, subs, 1)
	ns := events.LookupNamespaceID("bgp")
	et := events.LookupEventTypeID("update")
	selected := monitorPeer("10.0.0.1", "")
	other := monitorPeer("10.0.0.2", "")
	assert.True(t, mc.wants(ns, et, events.DirReceived, &selected), "the peer | limit peer names is left out")
	assert.False(t, mc.wants(ns, et, events.DirReceived, &other), "another peer is streamed")
}

// VALIDATES: a `| limit peer` value selector.Parse refuses is answered as the
// disagreement between the key's kind and the reader it is.
// PREVENTS: an unreadable selection streaming every peer, or falling back to
// a peer name no peer carries.
func TestParseMonitorLimitsRefusesAnUnreadablePeer(t *testing.T) {
	_, err := ParseMonitorLimits(EventMonitorCommand, limitOps("peer", "!*"))
	require.Error(t, err)
	var operatorErr *opererr.Error
	require.ErrorAs(t, err, &operatorErr)
	assert.Contains(t, err.Error(), "cannot read the accepted | limit peer value !*")
}

// VALIDATES: No peer filter when peer is empty.
// PREVENTS: Non-nil PeerFilter with empty selector causing match failures.
func TestBuildEventMonitorSubscriptionsNoPeerFilter(t *testing.T) {
	opts := &EventMonitorOpts{}
	subs := BuildEventMonitorSubscriptions(opts)
	require.NotEmpty(t, subs)
	for _, s := range subs {
		assert.Nil(t, s.PeerFilter, "all subs should have nil PeerFilter when no peer specified")
	}
}

// VALIDATES: Default direction is "both" when not specified.
// PREVENTS: Missing direction causing empty or wrong filter.
func TestBuildEventMonitorSubscriptionsDefaultDirection(t *testing.T) {
	opts := &EventMonitorOpts{}
	subs := BuildEventMonitorSubscriptions(opts)
	require.NotEmpty(t, subs)
	for _, s := range subs {
		assert.Equal(t, events.DirBoth, s.Direction)
	}
}

// VALIDATES: Combined header with multiple filters.
// PREVENTS: Header missing parts when multiple filters active.
func TestFormatEventMonitorHeaderCombined(t *testing.T) {
	opts := &EventMonitorOpts{
		IncludeTypes: []string{"update"},
		Peer:         "10.0.0.1",
		Direction:    "received",
	}
	got := formatEventMonitorHeader(opts)
	assert.Contains(t, got, "event=update")
	assert.Contains(t, got, "peer=10.0.0.1")
	assert.Contains(t, got, "direction=received")
}

// VALIDATES: Case-sensitive peer names preserved through arg extraction.
// PREVENTS: Peer names lowercased by the stream lookup (GetStreamingHandlerRendered).
func TestGetStreamingHandlerPreservesArgCase(t *testing.T) {
	streamingHandlersMu.Lock()
	saved := streamingHandlers
	streamingHandlers = make(map[string]streamingRegistration)
	streamingHandlersMu.Unlock()
	defer func() {
		streamingHandlersMu.Lock()
		streamingHandlers = saved
		streamingHandlersMu.Unlock()
	}()

	handler := func(_ context.Context, _ *Server, _ io.Writer, _ string, _ command.ValidatedArgs) error { return nil }
	// The stream route judges the words against the model (command.ReadStreamLine).
	withModelFreeText(t, "monitor event")
	RegisterStreamingHandler("monitor event", OneShotSample, handler)

	_, args := streamingLookup(t, "monitor event peer MyRouter-1")
	require.Equal(t, []string{"peer", "MyRouter-1"}, args, "args should preserve original case")
}

// VALIDATES: Event monitor header line describes active filters.
// PREVENTS: User sees no indication of what's being filtered.
func TestFormatEventMonitorHeader(t *testing.T) {
	tests := []struct {
		name string
		opts *EventMonitorOpts
		want string
	}{
		{"no filters", &EventMonitorOpts{}, "monitoring: all events, all peers"},
		{"peer only", &EventMonitorOpts{Peer: "10.0.0.1"}, "peer=10.0.0.1"},
		{"kept types", &EventMonitorOpts{IncludeTypes: []string{"update", "state"}}, "event=update,state"},
		{"left-out types", &EventMonitorOpts{ExcludeTypes: []string{"keepalive"}}, "event=!keepalive"},
		{"direction", &EventMonitorOpts{Direction: "received"}, "direction=received"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := formatEventMonitorHeader(tt.opts)
			assert.True(t, strings.Contains(got, tt.want),
				"header %q should contain %q", got, tt.want)
		})
	}
}
