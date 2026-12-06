package format

import (
	"encoding/json"
	"net/netip"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/bgp/msgtype"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// VALIDATES: AC-2 -- AppendSentMessage emits `"message":{"type":"sent"` in
// the JSON envelope for every UPDATE format (parsed/raw/full/summary). The
// legacy FormatSentMessage achieved this via strings.Replace on the output
// of FormatMessage; the Append form threads messageType through to the
// writers so the type is written at source.
// PREVENTS: regressions where the sent indicator reverts to "update" (the
// received envelope type) -- plugins subscribed to the sent event would
// receive payloads indistinguishable from received messages.
func TestAppendSentMessage_TypeIsSent(t *testing.T) {
	t.Parallel()

	ctxID := testEncodingContext()

	peer := plugin.PeerInfo{
		Address: netip.MustParseAddr("10.0.0.1"),
		PeerAS:  rpc.RemoteASOf(65001),
	}

	body := buildTestUpdateBodyWithAttrs(
		netip.MustParsePrefix("192.168.1.0/24"),
		netip.MustParseAddr("10.0.0.1"),
		0, 0, nil,
	)
	wireUpdate := wireu.NewWireUpdate(body, ctxID)
	attrsWire, err := wireUpdate.Attrs()
	require.NoError(t, err)

	msg := bgptypes.RawMessage{
		Type:       msgtype.TypeUPDATE,
		RawBytes:   body,
		AttrsWire:  attrsWire,
		WireUpdate: wireUpdate,
		Direction:  rpc.DirectionReceived, // deliberately wrong to prove AppendSentMessage overrides it
		MessageID:  42,
	}

	tests := []struct {
		name   string
		format string
	}{
		{"parsed", plugin.FormatParsed},
		{"raw", plugin.FormatRaw},
		{"full", plugin.FormatFull},
		{"summary", plugin.FormatSummary},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			content := bgptypes.ContentConfig{
				Encoding: plugin.EncodingJSON,
				Format:   tt.format,
			}
			output := string(AppendSentMessage(nil, &peer, &msg, content))

			// Direct substring check -- the envelope MUST contain
			// `"message":{"type":"sent"` (immediately after the message
			// wrapper opens) and MUST NOT contain `"type":"update"` at the
			// message-type position.
			assert.Contains(t, output, `"message":{"type":"sent"`,
				"sent envelope must write type:sent at source, not update: %s", output)
			assert.NotContains(t, output, `"message":{"type":"update"`,
				"sent envelope must not carry the received envelope type: %s", output)

			// Parse to confirm structure is valid JSON + direction field
			// is threaded as "sent" too.
			var parsed map[string]any
			require.NoError(t, json.Unmarshal([]byte(output), &parsed),
				"output must be valid JSON: %s", output)
			payload := getBGPPayload(t, parsed)
			msgWrapper, ok := payload["message"].(map[string]any)
			require.True(t, ok, "message wrapper must be present")
			assert.Equal(t, "sent", msgWrapper["type"], "message.type must be 'sent'")
			if dir, ok := msgWrapper["direction"]; ok {
				assert.Equal(t, "sent", dir, "message.direction must be 'sent'")
			}
		})
	}
}

// VALIDATES: AC-2 follow-up -- the banned `strings.Replace` pattern does not
// reappear in text_update.go's call graph. The check is structural (grep at
// build time) rather than behavioral, but this test is the assertion that
// documents the intent.
// PREVENTS: silent reintroduction of the legacy "type":"update" -> "sent"
// string substitution as a seemingly-innocuous helper.
func TestAppendSentMessage_NoStringsReplaceSurgery(t *testing.T) {
	t.Parallel()
	// Building a sent-format envelope and checking the output does not
	// contain duplicated `"type":"update"` followed by `"type":"sent"`
	// (which would be the signature of a string replace pass that somehow
	// missed an occurrence).
	ctxID := testEncodingContext()
	peer := plugin.PeerInfo{
		Address: netip.MustParseAddr("10.0.0.1"),
		PeerAS:  rpc.RemoteASOf(65001),
	}
	body := buildTestUpdateBodyWithAttrs(
		netip.MustParsePrefix("192.168.1.0/24"),
		netip.MustParseAddr("10.0.0.1"),
		0, 0, nil,
	)
	wireUpdate := wireu.NewWireUpdate(body, ctxID)
	attrsWire, err := wireUpdate.Attrs()
	require.NoError(t, err)

	msg := bgptypes.RawMessage{
		Type:       msgtype.TypeUPDATE,
		RawBytes:   body,
		AttrsWire:  attrsWire,
		WireUpdate: wireUpdate,
		Direction:  rpc.DirectionReceived,
		MessageID:  7,
	}
	content := bgptypes.ContentConfig{
		Encoding: plugin.EncodingJSON,
		Format:   plugin.FormatParsed,
	}
	output := string(AppendSentMessage(nil, &peer, &msg, content))
	assert.Equal(t, 0, strings.Count(output, `"message":{"type":"update"`),
		`"type":"update" must not appear anywhere in a sent envelope: %s`, output)
	assert.Equal(t, 1, strings.Count(output, `"message":{"type":"sent"`),
		`exactly one "type":"sent" must appear in the sent envelope: %s`, output)
}

// TestSourcePolicyEpochUpdateTransport drives every JSON UPDATE renderer into
// the actual event parser. Exact uint64 provenance is outside route metadata;
// user metadata cannot replace it, and text keeps the existing header positions.
func TestSourcePolicyEpochUpdateTransport(t *testing.T) {
	ctxID := testEncodingContext()
	peer := plugin.PeerInfo{Address: netip.MustParseAddr("10.0.0.1"), PeerAS: rpc.RemoteASOf(65001)}
	body := buildTestUpdateBodyWithAttrs(netip.MustParsePrefix("192.168.1.0/24"),
		netip.MustParseAddr("10.0.0.1"), 0, 0, nil)
	update := wireu.NewWireUpdate(body, ctxID)
	attrs, err := update.Attrs()
	if err != nil {
		t.Fatal(err)
	}
	const epoch = uint64(18446744073709551615)
	msg := bgptypes.RawMessage{
		Type: msgtype.TypeUPDATE, RawBytes: body, WireUpdate: update, AttrsWire: attrs,
		Direction: rpc.DirectionReceived, MessageID: 42, SourcePolicyEpoch: epoch,
		Meta: map[string]any{"source-policy-epoch": uint64(1)},
	}
	for _, form := range []string{plugin.FormatParsed, plugin.FormatRaw, plugin.FormatFull, plugin.FormatSummary} {
		t.Run(form, func(t *testing.T) {
			content := bgptypes.ContentConfig{Encoding: plugin.EncodingJSON, Format: form}
			for _, sent := range []bool{false, true} {
				var encoded []byte
				if sent {
					encoded = AppendSentMessage(nil, &peer, &msg, content)
				} else {
					encoded = AppendMessage(nil, &peer, &msg, content)
				}
				event, err := bgp.ParseEvent(encoded)
				if err != nil {
					t.Fatal(err)
				}
				if event.SourcePolicyEpoch != epoch {
					t.Fatalf("sent=%v consumer epoch=%d want=%d: %s", sent, event.SourcePolicyEpoch, epoch, encoded)
				}
			}
		})
	}
	text := string(AppendMessage(nil, &peer, &msg,
		bgptypes.ContentConfig{Encoding: plugin.EncodingText, Format: plugin.FormatParsed}))
	want := "peer 10.0.0.1 remote as 65001 received update 42 source-policy-epoch 18446744073709551615"
	if !strings.HasPrefix(text, want) {
		t.Fatalf("text provenance header = %q, want prefix %q", text, want)
	}
}
