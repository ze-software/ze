// Design: docs/architecture/exabgp-bridge.md -- a refresh is answered before the routes it asked for
// Related: bridge_event_hold.go -- eventHold

package bridge

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// holdTestBatch is a deliver-batch request that carries one state event for
// each peer.
func holdTestBatch(t *testing.T, id uint64, peers ...string) string {
	t.Helper()
	events := make([]string, 0, len(peers))
	for _, peer := range peers {
		events = append(events, `{"type":"state","peer":{"remote":{"address":"`+peer+`"}},"state":"up"}`)
	}
	payload, err := json.Marshal(map[string][]string{"events": events})
	require.NoError(t, err)
	return strings.TrimRight(string(rpc.AppendRequest(nil, id, "ze-plugin-callback:deliver-batch", payload)), "\n") + "\n"
}

// assertInOrder checks that each want is in got, after the one before it.
func assertInOrder(t *testing.T, got string, wants ...string) {
	t.Helper()
	rest := got
	for _, want := range wants {
		_, after, found := strings.Cut(rest, want)
		if !assert.True(t, found, "%q is missing or out of order in %q", want, got) {
			return
		}
		rest = after
	}
}

// TestStandaloneRefreshAnswerPrecedesItsEvents plays ze for one refresh: it
// delivers two events, waits for the bridge to acknowledge them, and only then
// answers the command. The bridge acknowledges a batch once it has handed the
// events on, so a runner that does not hold them has written them ahead of
// `done`, whatever the scheduler does.
//
// VALIDATES: the script reads `done` and then the events in arrival order.
// PREVENTS: a script reading an UPDATE where it expects its answer (api-rr).
func TestStandaloneRefreshAnswerPrecedesItsEvents(t *testing.T) {
	zeOutR, zeOutW := io.Pipe()
	zeInR, zeInW := io.Pipe()

	b := NewBridge([]string{"echo"})
	b.running = true
	pending := newPendingResponses()
	var script strings.Builder
	scriptIn := &syncWriter{w: &script}
	zeOut := &syncWriter{w: zeOutW}

	eventsEnded := make(chan struct{})
	go func() {
		defer close(eventsEnded)
		scanner := bufio.NewScanner(zeInR)
		scanner.Split(rpc.ScanAnswerLines)
		b.zebgpToPluginWithScanner(t.Context(), scanner, scriptIn, zeOut, pending)
	}()

	batch := holdTestBatch(t, 900, "10.0.0.1", "10.0.0.2")
	zeEnded := make(chan struct{})
	go func() {
		defer close(zeEnded)
		defer func() { _ = zeInW.Close() }()
		var refreshID uint64
		lines := bufio.NewScanner(zeOutR)
		for lines.Scan() {
			id, verb, _, err := parseMuxLine(lines.Text())
			if !assert.NoError(t, err) {
				continue
			}
			if verb == "ze-plugin-engine:dispatch-command" {
				refreshID = id
				_, _ = io.WriteString(zeInW, batch)
				continue
			}
			assert.Equal(t, uint64(900), id, "the only other line is the batch's acknowledgment")
			_, _ = io.WriteString(zeInW, strings.TrimRight(string(rpc.AppendAnswerTerminator(nil, refreshID, 0, 0, "")), "\n")+"\n")
		}
	}()

	b.pluginToZebgp(t.Context(), strings.NewReader("announce route-refresh ipv4 unicast\n"), scriptIn, zeOut, pending)
	_ = zeOutW.Close()
	<-zeEnded
	<-eventsEnded

	got := script.String()
	assert.True(t, strings.HasPrefix(got, "done\n"), "the script must read its answer first, got %q", got)
	assertInOrder(t, got, "done\n", "10.0.0.1", "10.0.0.2")
}

// TestStandaloneHeldEventsAreNeverLost covers the two ways a hold ends without
// its answer.
//
// VALIDATES: events held when ze's stream ends are written, and at
// HeldEventsMax the held events are written.
// PREVENTS: a hold losing events, or growing without a bound.
func TestStandaloneHeldEventsAreNeverLost(t *testing.T) {
	t.Run("ze's stream ends", func(t *testing.T) {
		b := NewBridge([]string{"echo"})
		b.running = true
		b.events.Hold()
		var script, zeOut strings.Builder
		b.zebgpToPluginWithScanner(context.Background(),
			bufio.NewScanner(strings.NewReader(holdTestBatch(t, 1, "10.0.0.1", "10.0.0.2"))),
			&script, &syncWriter{w: &zeOut}, newPendingResponses())
		assertInOrder(t, script.String(), "10.0.0.1", "10.0.0.2")
	})

	t.Run("the limit", func(t *testing.T) {
		var hold eventHold
		var script strings.Builder
		hold.Hold()
		for range HeldEventsMax - 1 {
			hold.write(&script, []byte("e\n"))
		}
		require.Empty(t, script.String())
		hold.write(&script, []byte("e\n"))
		assert.Equal(t, strings.Repeat("e\n", HeldEventsMax), script.String())
	})
}
