// Design: docs/architecture/api/commands.md -- the pipe wins: a monitor stream is narrowed by `| limit`
// Related: register.go -- the `| limit` keys, default selectors and retired spellings of both monitors
// Related: register_value_kinds.go -- the value kinds of the monitor `| limit` keys

package monitor

import (
	"context"
	"errors"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	// The BGP peer-selection kind the `| limit peer` key of both monitors
	// names: internal/component/bgp/plugin registers it, and every build that
	// holds this package links it beside it (plugin/all, ze_bgp). The test
	// binary links only what its files import.
	_ "github.com/ze-software/ze/internal/component/bgp/plugin"
	"github.com/ze-software/ze/internal/component/command"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	bgpevents "github.com/ze-software/ze/internal/core/bgp/events"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/events"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/selector"
	_ "github.com/ze-software/ze/internal/plugins/meta/yang" // the monitor event node, whose handler this package registers
)

// multipleBGPEvents is a selection of eight BGP event types, the list the
// parser of the retired `event` word was proven to keep whole.
var multipleBGPEvents = []string{
	bgpevents.EventUpdate, bgpevents.EventOpen, bgpevents.EventNotification, bgpevents.EventKeepalive,
	bgpevents.EventRefresh, bgpevents.EventState, bgpevents.EventNegotiated, bgpevents.EventEOR,
}

// VALIDATES: `monitor bgp` and `monitor event` are narrowed by the `| limit`
// keys they declare (peer, event, direction), read through the real stream
// route (command.ReadStreamLine, then the one handler lookup): the words
// after the command are none, the declared operations reach the handler, and
// ParseMonitorLimits reads from them the narrowing the stream subscribes
// with, an event selection after ! leaving the listed types out.
// PREVENTS: a monitor whose narrowing is typed as words in the path, against
// "The pipe wins" (docs/architecture/api/commands.md), or a `| limit` the
// stream route drops before the handler, which streams every event.
func TestMonitorPipeLimitsNarrowTheStream(t *testing.T) {
	tests := []struct {
		path string
		pipe string
		want pluginserver.EventMonitorOpts
	}{
		{
			path: cmdMonitorBGP,
			pipe: " | limit peer 10.0.0.1 | limit event update,state | limit direction received",
			want: pluginserver.EventMonitorOpts{IncludeTypes: []string{"update", "state"}, Peer: "10.0.0.1", Peers: selector.Addr(netip.MustParseAddr("10.0.0.1")), Direction: "received"},
		},
		{
			path: cmdMonitorBGP,
			pipe: " | limit direction sent | limit peer !10.0.0.2",
			want: pluginserver.EventMonitorOpts{Peer: "!10.0.0.2", Peers: selector.ExcludeAddr(netip.MustParseAddr("10.0.0.2")), Direction: "sent"},
		},
		{
			path: cmdMonitorBGP,
			pipe: " | limit event !keepalive",
			want: pluginserver.EventMonitorOpts{ExcludeTypes: []string{"keepalive"}},
		},
		{
			// Every BGP type the old parser's multiple-event case listed, in
			// one selection, kept in the order typed.
			path: cmdMonitorBGP,
			pipe: " | limit event " + strings.Join(multipleBGPEvents, ","),
			want: pluginserver.EventMonitorOpts{IncludeTypes: multipleBGPEvents},
		},
		{
			// monitor event takes the types of every namespace: the RIB's too.
			path: cmdMonitorEvent,
			pipe: " | limit event " + ribevents.EventCache + "," + ribevents.EventRoute,
			want: pluginserver.EventMonitorOpts{IncludeTypes: []string{ribevents.EventCache, ribevents.EventRoute}},
		},
		{
			path: cmdMonitorEvent,
			pipe: " | limit event update,state | limit peer * | limit direction sent",
			want: pluginserver.EventMonitorOpts{IncludeTypes: []string{"update", "state"}, Peer: "*", Peers: selector.All(), Direction: "sent"},
		},
		{
			path: cmdMonitorEvent,
			pipe: " | limit event !keepalive",
			want: pluginserver.EventMonitorOpts{ExcludeTypes: []string{"keepalive"}},
		},
		{
			// A space around a type, reachable only quoted, is trimmed, as
			// the retired include word's parser trimmed it.
			path: cmdMonitorEvent,
			pipe: ` | limit event " update,state"`,
			want: pluginserver.EventMonitorOpts{IncludeTypes: []string{"update", "state"}},
		},
	}
	for _, tt := range tests {
		line := tt.path + tt.pipe
		validated := acceptedStreamArgs(t, line)
		require.Empty(t, validated.Tokens(), "%q hands its handler words, not only its pipe operations", line)
		opts, err := pluginserver.ParseMonitorLimits(tt.path, validated.PipeOperations())
		require.NoError(t, err, "the stream of %q refuses the operations it was handed", line)
		require.Equal(t, tt.want, *opts, "the narrowing %q streams with", line)
	}
}

// VALIDATES: one word typed after a monitor command is the value of its
// default `| limit` key (`peer` on `monitor bgp`, `event` on `monitor event`),
// rewritten by the dispatcher into the pipe form, and the shorthand narrows
// the stream exactly as its pipe form does.
// PREVENTS: a monitor command with `| limit` keys and no default selector, a
// handler reading the word itself, or a shorthand that streams differently
// from its pipe form (docs/architecture/api/commands.md, row 2026-12-09).
func TestMonitorOneWordIsTheDefaultSelector(t *testing.T) {
	tests := []struct {
		path, word, key string
	}{
		{cmdMonitorBGP, "10.0.0.1", pluginserver.MonitorLimitPeer},
		{cmdMonitorEvent, "update,state", pluginserver.MonitorLimitEvent},
	}
	for _, tt := range tests {
		shorthand := acceptedStreamArgs(t, tt.path+" "+tt.word)
		require.Empty(t, shorthand.Tokens(), "%s %s hands its handler the word", tt.path, tt.word)
		require.Equal(t, []string{tt.word}, command.PipeKeyValues(shorthand.PipeOperations(), pipeOpLimit, tt.key),
			"%s %s is not | limit %s %s", tt.path, tt.word, tt.key, tt.word)

		pipe := acceptedStreamArgs(t, tt.path+" | limit "+tt.key+" "+tt.word)
		fromShorthand, err := pluginserver.ParseMonitorLimits(tt.path, shorthand.PipeOperations())
		require.NoError(t, err)
		fromPipe, err := pluginserver.ParseMonitorLimits(tt.path, pipe.PipeOperations())
		require.NoError(t, err)
		require.Equal(t, fromPipe, fromShorthand, "%s %s streams differently from its pipe form", tt.path, tt.word)
	}
}

// VALIDATES: the retired in-path filter words of both monitors (peer, event
// and direction on `monitor bgp`; include, exclude, peer and direction on
// `monitor event`) are refused on the stream route before any handler is
// answered, with an operator error whose fix is the pipe form: the typed
// value filled in when the key's kind accepts it (exclude as a selection
// after !), and usage text when it does not.
// PREVENTS: an old spelling streaming unfiltered, being read as a peer or an
// event selection by the default selector, or a refusal that names no pipe.
func TestMonitorRetiredFilterWordsNameThePipe(t *testing.T) {
	tests := []struct {
		line, fix string
	}{
		{"monitor bgp peer 10.0.0.1", "monitor bgp | limit peer 10.0.0.1"},
		{"monitor bgp peer", "monitor bgp | limit peer <selector>"},
		{"monitor bgp event update,state", "monitor bgp | limit event update,state"},
		{"monitor bgp event bogus", "monitor bgp | limit event <types>"},
		{"monitor bgp direction received", "monitor bgp | limit direction received"},
		{"monitor bgp direction", "monitor bgp | limit direction <direction>"},
		{"monitor event include update,state", "monitor event | limit event update,state"},
		{"monitor event include bogus", "monitor event | limit event <types>"},
		{"monitor event exclude keepalive", "monitor event | limit event !keepalive"},
		{"monitor event exclude", "monitor event | limit event !<types>"},
		{"monitor event peer 10.0.0.1", "monitor event | limit peer 10.0.0.1"},
		{"monitor event direction sent", "monitor event | limit direction sent"},
	}
	for _, tt := range tests {
		handler, _, err := lookupStreamingLine(tt.line)
		require.Error(t, err, "%q must be refused", tt.line)
		require.Nil(t, handler, "%q was refused and still answered a handler", tt.line)
		refusal, ok := errors.AsType[*opererr.Error](err)
		require.True(t, ok, "refusal of %q is not an operator error: %v", tt.line, err)
		require.Equal(t, tt.fix, refusal.Fix(), "fix of %q", tt.line)
	}
}

// VALIDATES: a `| limit` value its key's kind refuses is refused on the
// stream route before any handler is answered: an event type of no
// namespace, a BGP-only key given a type outside BGP's form, an empty type
// (trailing comma), a ! with nothing after it, a direction that is neither
// received nor sent, and a peer selector of ! alone or a double exclusion,
// which the old parsers refused. A key given twice is refused by the stream.
// PREVENTS: a bad narrowing answered with an empty stream, which reads as
// "no events", or two values of one key with one silently dropped.
func TestMonitorLimitValuesJudgedByTheirKind(t *testing.T) {
	for _, line := range []string{
		"monitor bgp | limit event bogus",
		"monitor bgp | limit event update,",
		"monitor bgp | limit event !",
		"monitor bgp | limit direction both",
		"monitor bgp | limit peer !",
		"monitor event | limit peer !!10.0.0.1",
		"monitor event | limit event bogus",
		"monitor event | limit event !!keepalive",
		"monitor bgp | limit family ipv4/unicast",
		// A bad type after a good one.
		"monitor bgp | limit event update,bogus",
		"monitor event | limit event update,bogus",
		// A direction word is no event type of any namespace, and a RIB type
		// is no BGP type.
		"monitor event | limit event sent",
		"monitor bgp | limit event " + ribevents.EventCache,
	} {
		handler, _, err := lookupStreamingLine(line)
		require.Error(t, err, "%q must be refused", line)
		require.Nil(t, handler, "%q was refused and still answered a handler", line)
	}

	// A direction typed as the event selection is refused with the key it
	// belongs to: the why says it is a direction, the fix types it there.
	// both is a direction no key takes: the why says a stream with no
	// | limit direction carries both, and the fix is the command alone. A
	// value that is no direction keeps its own kind's refusal, whose fix
	// never names the direction key.
	for _, path := range []string{cmdMonitorBGP, cmdMonitorEvent} {
		for _, direction := range []string{events.DirectionSent, events.DirectionReceived} {
			line := path + " | limit event " + direction
			_, _, err := lookupStreamingLine(line)
			refusal, ok := errors.AsType[*opererr.Error](err)
			require.True(t, ok, "%s: want an operator refusal, got %v", line, err)
			require.Contains(t, refusal.Why(), `"`+direction+`" is a direction, not an event type`, "%s", line)
			require.Equal(t, path+" | limit direction "+direction, refusal.Fix(), "%s", line)
		}

		both := path + " | limit event " + events.DirectionBoth
		_, _, err := lookupStreamingLine(both)
		refusal, ok := errors.AsType[*opererr.Error](err)
		require.True(t, ok, "%s: want an operator refusal, got %v", both, err)
		require.Contains(t, refusal.Why(), `"both" is a direction, not an event type`, "%s", both)
		require.Contains(t, refusal.Why(), "already carries both directions", "%s", both)
		require.Equal(t, path, refusal.Fix(), "%s", both)

		bogus := path + " | limit event bogus"
		_, _, err = lookupStreamingLine(bogus)
		refusal, ok = errors.AsType[*opererr.Error](err)
		require.True(t, ok, "%s: want an operator refusal, got %v", bogus, err)
		require.NotContains(t, refusal.Fix(), "| limit direction", "%s is no direction", bogus)
	}

	validated := acceptedStreamArgs(t, "monitor bgp | limit peer 10.0.0.1 | limit peer 10.0.0.2")
	_, err := pluginserver.ParseMonitorLimits(cmdMonitorBGP, validated.PipeOperations())
	require.Error(t, err, "a second | limit peer must be refused, not dropped")
	_, ok := errors.AsType[*opererr.Error](err)
	require.True(t, ok, "the refusal of a second | limit peer is not an operator error: %v", err)
}

// VALIDATES: through the real read and lookup, on both monitors, a quoted
// event selection with a space before its ! (`" !keepalive"`) is accepted and
// streams every type but keepalive, while a ! that leads no list
// (`"update, !keepalive"`) is refused with the form of an event selection as
// its why. A `| limit peer` name of selector.PeerNameLenMax bytes is accepted
// and one byte more is refused with the bound in its why.
// PREVENTS: the space hiding the exclusion, so it is refused as an unknown
// type; a misplaced ! refused as an unknown type, which names no form; and a
// peer name no configured peer can carry streaming nothing, silently, after
// the 253-byte limit of the retired `monitor event peer` parser was lost.
func TestMonitorLimitTrimsTheExclusionAndBoundsThePeerName(t *testing.T) {
	for _, path := range []string{cmdMonitorBGP, cmdMonitorEvent} {
		validated := acceptedStreamArgs(t, path+` | limit event " !keepalive"`)
		opts, err := pluginserver.ParseMonitorLimits(path, validated.PipeOperations())
		require.NoError(t, err, "%s", path)
		require.Equal(t, pluginserver.EventMonitorOpts{ExcludeTypes: []string{bgpevents.EventKeepalive}}, *opts, "%s", path)

		misplaced := path + ` | limit event "update, !keepalive"`
		handler, _, err := lookupStreamingLine(misplaced)
		require.Nil(t, handler, "%s was refused and still answered a handler", misplaced)
		refusal, ok := errors.AsType[*opererr.Error](err)
		require.True(t, ok, "%s: want an operator refusal, got %v", misplaced, err)
		require.Equal(t, eventSelectionForm, refusal.Why(), "%s", misplaced)

		longest := strings.Repeat("p", selector.PeerNameLenMax)
		validated = acceptedStreamArgs(t, path+" | limit peer "+longest)
		opts, err = pluginserver.ParseMonitorLimits(path, validated.PipeOperations())
		require.NoError(t, err, "%s", path)
		require.Equal(t, longest, opts.Peer, "%s", path)

		tooLong := path + " | limit peer " + longest + "p"
		handler, _, err = lookupStreamingLine(tooLong)
		require.Nil(t, handler, "a %d-byte peer name was refused and still answered a handler", selector.PeerNameLenMax+1)
		refusal, ok = errors.AsType[*opererr.Error](err)
		require.True(t, ok, "%s: want an operator refusal, got %v", path, err)
		require.Contains(t, refusal.Why(), "a peer name is at most 255 bytes", "%s", path)
	}
}

// VALIDATES: on the stream route the engine renders (the web terminal, REST,
// gRPC), `monitor bgp | limit peer X` and its shorthand `monitor bgp X`
// stream each event in the format `monitor bgp` streams it in, the JSON
// document unchanged, and a format typed after the `| limit` still applies
// (docs/architecture/api/commands.md, the StreamRendering table).
// PREVENTS: a filter changing the output format of the same stream: the
// `| limit` the handler consumes read as a presentation chain, so the
// narrowed stream renders as text while the bare one stays JSON.
//
// Method: the real read and lookup (lookupStreamingLine), the handler run
// against a server, one event delivered to the server's monitor set, and the
// stream after its header line compared. MUTATION: decide the engine's
// default format on the chain typed in streamAppliedOperations
// (internal/component/command/stream_line.go); the narrowed streams render
// the event as text.
func TestMonitorBGPLimitKeepsTheStreamFormat(t *testing.T) {
	const eventJSON = `{"type":"bgp","bgp":{"peer":{"address":"10.0.0.1","remote":{"as":65001}},"message":{"type":"update","direction":"received"}}}`
	streamed := func(line string) string {
		t.Helper()
		handler, validated, err := lookupStreamingLine(line)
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
		server.Monitors().Deliver(bgpevents.Namespace, bgpevents.EventUpdate, events.DirectionReceived, "10.0.0.1", "", eventJSON)
		// 65001 is in the event, in every format, and in no header.
		require.Eventually(t, func() bool { return strings.Contains(buf.String(), "65001") },
			2*time.Second, 10*time.Millisecond, "the delivered event never reached the stream of %q", line)
		cancel()
		require.NoError(t, <-done, "the stream of %q", line)

		_, body, found := strings.Cut(buf.String(), "\n")
		require.True(t, found, "the stream of %q holds no header line: %q", line, buf.String())
		return body
	}

	bare := streamed(cmdMonitorBGP)
	require.Equal(t, eventJSON+"\n", bare, "the bare monitor bgp streams the event unchanged")
	for _, narrowed := range []string{
		cmdMonitorBGP + " | limit peer 10.0.0.1",
		cmdMonitorBGP + " 10.0.0.1",
	} {
		require.Equal(t, bare, streamed(narrowed), "%q streams in another format than %q", narrowed, cmdMonitorBGP)
	}

	formatted := streamed(cmdMonitorBGP + " | limit peer 10.0.0.1 | json")
	require.NotEqual(t, bare, formatted, "the json format after | limit was not applied")
	require.Contains(t, formatted, `"type": "bgp"`, "the json format after | limit was not applied")
}

// acceptedStreamArgs answers the value the stream route hands the handler of
// line, failing the test when the route refuses it or finds no handler.
func acceptedStreamArgs(t *testing.T, line string) command.ValidatedArgs {
	t.Helper()
	handler, validated, err := lookupStreamingLine(line)
	require.NoError(t, err, "%q must be accepted", line)
	require.NotNil(t, handler, "the streaming executor finds no handler for %q", line)
	return validated
}
