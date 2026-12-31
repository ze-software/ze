// Design: docs/architecture/fleet-config.md -- the wire of the command relay between a hub and a device
// Related: relay.go -- the payloads and bounds under test

package fleet

import (
	"encoding/json"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func validRelayCommand() RelayCommandRequest {
	return RelayCommandRequest{
		ID: 7, Kind: RelayKindRun, Class: RelayClassRead, Actor: "alice",
		Command: "show version", RemainingMilliseconds: 30_000,
	}
}

// TestRelayPayloadsOnTheWire writes each payload and reads it back.
//
// VALIDATES: spec-fleet-9 AC-9 -- the names and the words of the relay on the
// wire, the advertisement on a config-fetch and on a ping included.
// PREVENTS: a renamed field or word that a peer of another build reads as
// absent.
// MUTATION: rename a JSON tag, swap two words of a table, or drop omitempty
// from the advertisement.
func TestRelayPayloadsOnTheWire(t *testing.T) {
	command := validRelayCommand()
	monitor := RelayCommandRequest{
		ID: 8, Kind: RelayKindMonitor, Class: RelayClassOperate, Actor: "bob",
		Command: "monitor event", RemainingMilliseconds: 1,
	}
	for _, tt := range []struct {
		name  string
		value any
		empty any
		want  string
	}{
		{"fetch with a grant", &ConfigFetchRequest{Version: "abc", Relay: &RelayAdvertisement{Version: 1, Grant: RelayGrantGranted, Profile: "noc"}},
			&ConfigFetchRequest{}, `{"version":"abc","relay":{"version":1,"grant":"granted","profile":"noc"}}`},
		{"ping with no grant", &PingRequest{Relay: &RelayAdvertisement{Version: 1, Grant: RelayGrantNone}},
			&PingRequest{}, `{"relay":{"version":1,"grant":"none"}}`},
		{"fetch that states nothing", &ConfigFetchRequest{Version: "abc"}, &ConfigFetchRequest{}, `{"version":"abc"}`},
		{"ping that states nothing", &PingRequest{}, &PingRequest{}, `{}`},
		{"run", &command, &RelayCommandRequest{},
			`{"id":7,"kind":"run","class":"read","actor":"alice","command":"show version","remaining-milliseconds":30000}`},
		{"monitor", &monitor, &RelayCommandRequest{},
			`{"id":8,"kind":"monitor","class":"operate","actor":"bob","command":"monitor event","remaining-milliseconds":1}`},
		{"cancel", &RelayCancelRequest{ID: 7}, &RelayCancelRequest{}, `{"id":7}`},
		{"output", &RelayEvent{ID: 7, Ordinal: 1, Text: "up\n"}, &RelayEvent{}, `{"id":7,"ordinal":1,"text":"up\n"}`},
		{"end", &RelayEvent{ID: 7, Ordinal: 2, End: RelayEndCanceled, Detail: "the hub stopped it"}, &RelayEvent{},
			`{"id":7,"ordinal":2,"end":"canceled","detail":"the hub stopped it"}`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			data, err := json.Marshal(tt.value)
			require.NoError(t, err)
			assert.Equal(t, tt.want, string(data))
			require.NoError(t, json.Unmarshal(data, tt.empty))
			assert.Equal(t, tt.value, tt.empty)
		})
	}

	t.Run("a sender cannot write an unset word", func(t *testing.T) {
		_, err := json.Marshal(RelayCommandRequest{ID: 1})
		require.Error(t, err)
		_, err = json.Marshal(RelayAdvertisement{Version: 1})
		require.Error(t, err)
	})
}

// TestRelayUnknownWordKeepsTheMessage reads words a later build may add.
//
// VALIDATES: spec-fleet-9 AC-9 -- the message decodes, with its other fields,
// and only Validate refuses the word.
// PREVENTS: a later device that loses its configuration channel over a word of
// the relay, and a request nobody can answer because its identifier was lost.
// MUTATION: return an error from an UnmarshalText.
func TestRelayUnknownWordKeepsTheMessage(t *testing.T) {
	var fetched ConfigFetchRequest
	require.NoError(t, json.Unmarshal([]byte(`{"version":"abc","relay":{"version":9,"grant":"later","more":1}}`), &fetched))
	assert.Equal(t, "abc", fetched.Version)
	require.NotNil(t, fetched.Relay)
	assert.EqualValues(t, 9, fetched.Relay.Version)
	require.Error(t, fetched.Relay.Validate())

	for _, raw := range []string{
		`{"id":7,"kind":"later","class":"read","actor":"a","command":"c","remaining-milliseconds":1}`,
		`{"id":7,"kind":"run","class":"later","actor":"a","command":"c","remaining-milliseconds":1}`,
	} {
		var request RelayCommandRequest
		require.NoError(t, json.Unmarshal([]byte(raw), &request))
		assert.EqualValues(t, 7, request.ID)
		require.Error(t, request.Validate(), raw)
	}

	var event RelayEvent
	require.NoError(t, json.Unmarshal([]byte(`{"id":7,"ordinal":1,"end":"later"}`), &event))
	require.ErrorContains(t, event.Validate(), "end is unknown")
}

// TestRelayAdvertisementValidate judges what a device may state.
//
// VALIDATES: spec-fleet-9 AC-27 -- a grant always comes with a profile name the
// hub can show, and no other state comes with one.
// PREVENTS: an empty relay-profile field on the hub, and a name that rewrites
// the terminal of the operator who reads it.
// MUTATION: drop any branch of Validate.
func TestRelayAdvertisementValidate(t *testing.T) {
	longest := strings.Repeat("p", RelayProfileNameMax)
	for _, tt := range []struct {
		name   string
		stated RelayAdvertisement
		valid  bool
	}{
		{"granted", RelayAdvertisement{Version: 1, Grant: RelayGrantGranted, Profile: "noc"}, true},
		{"longest name", RelayAdvertisement{Version: 1, Grant: RelayGrantGranted, Profile: longest}, true},
		{"none", RelayAdvertisement{Version: 1, Grant: RelayGrantNone}, true},
		{"later version", RelayAdvertisement{Version: 2, Grant: RelayGrantNone}, true},
		{"no version", RelayAdvertisement{Grant: RelayGrantNone}, false},
		{"no grant", RelayAdvertisement{Version: 1}, false},
		{"granted without a name", RelayAdvertisement{Version: 1, Grant: RelayGrantGranted}, false},
		{"name too long", RelayAdvertisement{Version: 1, Grant: RelayGrantGranted, Profile: longest + "p"}, false},
		{"name with an escape", RelayAdvertisement{Version: 1, Grant: RelayGrantGranted, Profile: "\x1b[2J"}, false},
		{"none with a name", RelayAdvertisement{Version: 1, Grant: RelayGrantNone, Profile: "noc"}, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.valid, tt.stated.Validate() == nil)
		})
	}
}

// TestRelayRequestValidate puts one wrong field at a time in a request.
//
// VALIDATES: spec-fleet-9 AC-9 -- a device refuses a request outside the bounds,
// and accepts one at each bound.
// PREVENTS: a command that runs with no identifier to cancel it, no class to
// limit it, or no end.
// MUTATION: drop any branch of Validate, or compare with >= in place of >.
func TestRelayRequestValidate(t *testing.T) {
	for _, tt := range []struct {
		name  string
		edit  func(*RelayCommandRequest)
		valid bool
	}{
		{"as sent", func(*RelayCommandRequest) {}, true},
		{"no id", func(r *RelayCommandRequest) { r.ID = 0 }, false},
		{"no kind", func(r *RelayCommandRequest) { r.Kind = RelayKindUnspecified }, false},
		{"no class", func(r *RelayCommandRequest) { r.Class = RelayClassUnspecified }, false},
		{"no actor", func(r *RelayCommandRequest) { r.Actor = "" }, false},
		{"longest actor", func(r *RelayCommandRequest) { r.Actor = strings.Repeat("a", RelayActorMax) }, true},
		{"actor too long", func(r *RelayCommandRequest) { r.Actor = strings.Repeat("a", RelayActorMax+1) }, false},
		{"actor with a line end", func(r *RelayCommandRequest) { r.Actor = "a\nb" }, false},
		{"longest command", func(r *RelayCommandRequest) { r.Command = strings.Repeat("c", RelayCommandBytesMax) }, true},
		{"command too long", func(r *RelayCommandRequest) { r.Command = strings.Repeat("c", RelayCommandBytesMax+1) }, false},
		{"command not UTF-8", func(r *RelayCommandRequest) { r.Command = "show \xff" }, false},
		{"empty run", func(r *RelayCommandRequest) { r.Command = "" }, false},
		{"empty monitor", func(r *RelayCommandRequest) { r.Command, r.Kind = "", RelayKindMonitor }, false},
		{"empty completion", func(r *RelayCommandRequest) { r.Command, r.Kind = "", RelayKindComplete }, true},
		{"monitor completion", func(r *RelayCommandRequest) { r.Command, r.Kind, r.Monitor = "", RelayKindComplete, true }, true},
		{"monitor flag on run", func(r *RelayCommandRequest) { r.Monitor = true }, false},
		{"empty help", func(r *RelayCommandRequest) { r.Command, r.Kind = "", RelayKindHelp }, true},
		{"no time left", func(r *RelayCommandRequest) { r.RemainingMilliseconds = 0 }, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			request := validRelayCommand()
			tt.edit(&request)
			assert.Equal(t, tt.valid, request.Validate() == nil)
		})
	}
	require.Error(t, RelayCancelRequest{}.Validate())
	require.NoError(t, RelayCancelRequest{ID: 1}.Validate())
}

// TestRelayBoundsFitOneFrame writes the largest request and the largest event,
// with text JSON writes as six bytes for each one.
//
// VALIDATES: spec-fleet-9 AC-9 -- each payload that passes Validate fits in one
// frame of the relay.
// PREVENTS: a request that is valid and closes the session, because its line is
// longer than a frame.
// MUTATION: raise RelayCommandBytesMax to 256 KiB.
func TestRelayBoundsFitOneFrame(t *testing.T) {
	request := validRelayCommand()
	request.Command = strings.Repeat("\x01", RelayCommandBytesMax)
	require.NoError(t, request.Validate())
	data, err := json.Marshal(request)
	require.NoError(t, err)
	assert.Less(t, len(data), RelayFrameBytesMax)

	event := RelayEvent{ID: math.MaxUint64, Ordinal: math.MaxUint64, Text: strings.Repeat("\x01", RelayEventTextMax)}
	require.NoError(t, event.Validate())
	data, err = json.Marshal(event)
	require.NoError(t, err)
	assert.Less(t, len(data), RelayFrameBytesMax)
}

// TestRelayRemaining reads the time a request leaves.
//
// VALIDATES: spec-fleet-9 AC-9 -- no request runs longer than RelayDurationMax.
// PREVENTS: a number that overflows into a time in the past, or into years.
// MUTATION: drop the clamp in Remaining.
func TestRelayRemaining(t *testing.T) {
	limit := uint64(RelayDurationMax / time.Millisecond)
	for sent, want := range map[uint64]time.Duration{
		1: time.Millisecond, limit - 1: RelayDurationMax - time.Millisecond,
		limit: RelayDurationMax, limit + 1: RelayDurationMax, math.MaxUint64: RelayDurationMax,
	} {
		request := RelayCommandRequest{RemainingMilliseconds: sent}
		assert.Equal(t, want, request.Remaining(), "%d ms", sent)
	}
}

// TestRelayEventValidate judges output and ends.
//
// VALIDATES: spec-fleet-9 AC-9 -- an event is one bounded piece of output or one
// end, never both and never neither.
// PREVENTS: a hub that waits after the last event, or that loses the text of an
// event it read as an end.
// MUTATION: drop any branch of Validate or validateOutput.
func TestRelayEventValidate(t *testing.T) {
	for _, tt := range []struct {
		name  string
		event RelayEvent
		valid bool
	}{
		{"output", RelayEvent{ID: 1, Ordinal: 1, Text: "x"}, true},
		{"longest output", RelayEvent{ID: 1, Ordinal: 1, Text: strings.Repeat("x", RelayEventTextMax)}, true},
		{"output too long", RelayEvent{ID: 1, Ordinal: 1, Text: strings.Repeat("x", RelayEventTextMax+1)}, false},
		{"output not UTF-8", RelayEvent{ID: 1, Ordinal: 1, Text: "\xff"}, false},
		{"output with a detail", RelayEvent{ID: 1, Ordinal: 1, Text: "x", Detail: "y"}, false},
		{"end", RelayEvent{ID: 1, Ordinal: 1, End: RelayEndCompleted}, true},
		{"end with the longest detail", RelayEvent{ID: 1, Ordinal: 1, End: RelayEndFailed, Detail: strings.Repeat("d", RelayEventDetailMax)}, true},
		{"end with a detail too long", RelayEvent{ID: 1, Ordinal: 1, End: RelayEndFailed, Detail: strings.Repeat("d", RelayEventDetailMax+1)}, false},
		{"end with a detail not UTF-8", RelayEvent{ID: 1, Ordinal: 1, End: RelayEndFailed, Detail: "\xff"}, false},
		{"end with text", RelayEvent{ID: 1, Ordinal: 1, End: RelayEndTruncated, Text: "x"}, false},
		{"neither", RelayEvent{ID: 1, Ordinal: 1}, false},
		{"no id", RelayEvent{Ordinal: 1, Text: "x"}, false},
		{"no ordinal", RelayEvent{ID: 1, Text: "x"}, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.valid, tt.event.Validate() == nil)
		})
	}
}

// FuzzRelayPayloads decodes any bytes as each payload of the relay.
//
// VALIDATES: spec-fleet-9 AC-9 -- what a peer sends never panics, and a payload
// that passes Validate can be written again.
// PREVENTS: a hub or a device that a peer stops with one line.
// MUTATION: drop the check of the kind in RelayCommandRequest.Validate: the
// request of the third seed passes and cannot be written.
func FuzzRelayPayloads(f *testing.F) {
	f.Add([]byte(`{"version":1,"grant":"granted","profile":"noc"}`))
	f.Add([]byte(`{"id":7,"kind":"run","class":"read","actor":"a","command":"show version","remaining-milliseconds":1}`))
	f.Add([]byte(`{"id":7,"kind":"later","class":"read","actor":"a","command":"show version","remaining-milliseconds":1}`))
	f.Add([]byte(`{"id":7,"ordinal":1,"end":"later"}`))
	f.Fuzz(func(t *testing.T, data []byte) {
		var stated RelayAdvertisement
		if json.Unmarshal(data, &stated) == nil && stated.Validate() == nil {
			_, err := json.Marshal(stated)
			require.NoError(t, err)
		}
		var request RelayCommandRequest
		if json.Unmarshal(data, &request) == nil && request.Validate() == nil {
			_, err := json.Marshal(request)
			require.NoError(t, err)
			assert.LessOrEqual(t, request.Remaining(), RelayDurationMax)
		}
		var event RelayEvent
		if json.Unmarshal(data, &event) == nil && event.Validate() == nil {
			_, err := json.Marshal(event)
			require.NoError(t, err)
		}
	})
}
