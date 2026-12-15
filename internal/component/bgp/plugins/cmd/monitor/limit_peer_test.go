// Design: docs/architecture/api/commands.md -- the `| limit peer` key of both monitors takes the peer-selection kind
// Related: filter_words_test.go -- the other `| limit` keys of both monitors, judged and read
// Related: event_stream_test.go -- the stream route these tests run, under the client presentation

package monitor

import (
	"context"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	bgpevents "github.com/ze-software/ze/internal/core/bgp/events"
	"github.com/ze-software/ze/internal/core/events"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// selectionPeers are the peers each stream receives one event from. Two share
// a /24 and two share an AS, so a list, a glob, an AS and an exclusion each
// select a different set of them.
var selectionPeers = []plugin.PeerInfo{
	{Address: netip.MustParseAddr("192.0.2.1"), AddressStr: "192.0.2.1", Name: "edge1", PeerAS: rpc.RemoteASOf(65001)},
	{Address: netip.MustParseAddr("192.0.2.2"), AddressStr: "192.0.2.2", Name: "edge2", PeerAS: rpc.RemoteASOf(65002)},
	{Address: netip.MustParseAddr("198.51.100.3"), AddressStr: "198.51.100.3", Name: "core3", PeerAS: rpc.RemoteASOf(65001)},
}

// VALIDATES: `monitor bgp | limit peer <sel>` and `monitor event | limit peer
// <sel>` stream the events of exactly the peers the selector matches, read
// with the selector semantics `show bgp peer | limit peer` uses: an address list,
// an IPv4 glob, `as<N>` against the peer's AS, and `!` before an address, an
// AS or a name.
// PREVENTS: a stream filter that compares the typed value with the peer's
// address and name as one literal word, so a list, a glob or `as<N>` the
// peer-selection kind accepts matches no peer and the stream stays silent.
//
// Method: the real stream route (command.ReadStreamLine, then the one handler
// lookup, under the client presentation so the events are written as
// delivered), the handler run against a server, and one update delivered
// from each peer through DeliverLazyTyped, the entry point the BGP event
// delivery calls with the peer it holds. MUTATION: give the monitors back the
// literal PeerFilter comparison; the list, glob and AS cases stream nothing.
func TestMonitorLimitPeerSelectsTheMatchingPeers(t *testing.T) {
	tests := []struct {
		selection string
		want      []string
	}{
		{selection: "192.0.2.1,198.51.100.3", want: []string{"edge1", "core3"}},
		{selection: "192.0.2.*", want: []string{"edge1", "edge2"}},
		{selection: "as65001", want: []string{"edge1", "core3"}},
		{selection: "!192.0.2.2", want: []string{"edge1", "core3"}},
		{selection: "!as65001", want: []string{"edge2"}},
		{selection: "!edge1", want: []string{"edge2", "core3"}},
	}
	for _, path := range []string{cmdMonitorBGP, cmdMonitorEvent} {
		for _, tt := range tests {
			line := path + " | limit peer " + tt.selection
			require.Equal(t, tt.want, streamedPeers(t, line, tt.want[0]),
				"%q streams the events of other peers than its selector matches", line)
		}
	}
}

// streamedPeers runs the stream of line against a server, delivers one update
// from each of selectionPeers and then a closing update from the peer named
// closing, which line selects, and answers the names of the peers whose
// update the stream wrote, in delivery order. The client queue is FIFO, so
// once the closing update is written, every update delivered before it was
// either written or left out.
func streamedPeers(t *testing.T, line, closing string) []string {
	t.Helper()
	handler, validated, err := lookupStreamingLineRendered(line, command.StreamRenderingClientPresentation)
	require.NoError(t, err, "%q must be accepted", line)
	require.NotNil(t, handler, "the streaming executor finds no handler for %q", line)

	server, err := pluginserver.NewServer(&pluginserver.ServerConfig{}, nil)
	require.NoError(t, err)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	var buf syncBuffer
	done := make(chan error, 1)
	go func() { done <- handler(ctx, server, &buf, "operator", validated) }()
	require.Eventually(t, func() bool { return server.Monitors().Count() == 1 },
		2*time.Second, 10*time.Millisecond, "%q registers no monitor client", line)

	namespace := events.LookupNamespaceID(bgpevents.Namespace)
	update := events.LookupEventTypeID(bgpevents.EventUpdate)
	deliver := func(peer *plugin.PeerInfo, event string) {
		server.Monitors().DeliverLazyTyped(namespace, update, events.DirReceived, peer, func() string { return event })
	}
	closingEvent := ""
	for i := range selectionPeers {
		peer := &selectionPeers[i]
		deliver(peer, `{"peer":"`+peer.Name+`"}`)
	}
	for i := range selectionPeers {
		peer := &selectionPeers[i]
		if peer.Name == closing {
			closingEvent = `{"closing":"` + peer.Name + `"}`
			deliver(peer, closingEvent)
		}
	}
	require.NotEmpty(t, closingEvent, "no peer of selectionPeers is named %q", closing)
	require.Eventually(t, func() bool { return strings.Contains(buf.String(), closingEvent) },
		2*time.Second, 10*time.Millisecond, "%q: the update of %s, which it selects, never reached the stream", line, closing)
	cancel()
	require.NoError(t, <-done, "the stream of %q", line)

	var streamed []string
	for event := range strings.SplitSeq(buf.String(), "\n") {
		name, found := strings.CutPrefix(event, `{"peer":"`)
		if !found {
			continue
		}
		streamed = append(streamed, strings.TrimSuffix(name, `"}`))
	}
	return streamed
}
