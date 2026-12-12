//go:build ze_web

// Design: ai/rules/cli.md -- a response payload is structured data, never
// text a renderer already formatted.

package hub

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	pluginreg "github.com/ze-software/ze/internal/component/plugin/registry"
)

// keepaliveHex is a complete BGP KEEPALIVE: the 16-byte marker, length 19,
// type 4. The decoder needs no negotiated state to read it.
const keepaliveHex = "FFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFF001304"

// decodedMessageType reads bgp.message.type out of a decoder payload. It fails
// the test when the payload is not the JSON object the decoder must answer, so
// a payload that has gone back to pre-rendered text is a red test rather than a
// silently skipped assertion.
func decodedMessageType(t *testing.T, output string) string {
	t.Helper()
	var payload map[string]any
	require.NoError(t, json.Unmarshal([]byte(output), &payload), "payload must be structured JSON, got %q", output)
	bgp, ok := payload["bgp"].(map[string]any)
	require.True(t, ok, "payload must carry a bgp section, got %q", output)
	msg, ok := bgp["message"].(map[string]any)
	require.True(t, ok, "bgp section must carry a message, got %q", output)
	msgType, ok := msg["type"].(string)
	require.True(t, ok, "message must carry a type, got %q", output)
	return msgType
}

// TestBGPDecodePayloadRendersInEveryFormat pins the invariant that makes the
// pipe operators work: the decode command answers structured data, so each of
// "| json", "| yaml" and "| table" renders the SAME payload its own way. The
// table is asked for with "| recursive" to reach the message type, and the bare
// "| table" is pinned to its depth-capped summary.
//
// VALIDATES: ai/rules/cli.md -- a response payload MUST NOT be text a renderer
// already formatted.
// PREVENTS: the plugin.Text escape returning, where the decoder was asked for
// human text (outputJSON=false) and every format operator passed it through
// unchanged, so an operator asking for JSON got the text rendering.
func TestBGPDecodePayloadRendersInEveryFormat(t *testing.T) {
	_, dispatch := standaloneCommandFixture(t)
	rendered, err := dispatch.JSON(context.Background(), wodCaller, "show bgp decode "+keepaliveHex)
	defer rendered.TransportComplete()
	if pluginreg.GetPacketDecoder() == nil {
		// No decoder in this build, so there is no payload to render. The
		// honest answer is the daemon-required error, and asserting it keeps
		// this test from passing vacuously in a BGP-less binary.
		require.ErrorIs(t, err, errWebOnlyUnavailable)
		return
	}
	require.NoError(t, err)

	payload := rendered.Output
	require.Equal(t, "keepalive", decodedNativeMessageType(t, payload))

	// The message type sits at bgp-decode.messages[0].decoded.bgp.message.type,
	// below the depth a bare "| table" expands, so the table case asks for
	// "| recursive", the operator's way to see the whole nested answer.
	for _, tc := range []struct {
		name  string
		pipes string
		want  string
	}{
		{"json", "json", `"type": "keepalive"`},
		{"yaml", "yaml", "type: keepalive"},
		{"recursive-table", "recursive | table", "keepalive"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cmdStr, formatFn, pipeErr := command.ProcessPipesDefaultFormatChecked("show bgp decode "+keepaliveHex+" | "+tc.pipes, "")
			require.Empty(t, pipeErr)
			require.Equal(t, "show bgp decode "+keepaliveHex, cmdStr)

			out := formatFn(payload)
			assert.Contains(t, out, tc.want, "%s must render the decoded message type", tc.pipes)
			assert.NotEqual(t, payload, out, "%s must transform the payload; an unchanged answer means the renderer could not read it", tc.pipes)
		})
	}

	// A bare "| table" caps nesting depth: the decoded message is a summary
	// that counts its fields, and the message type below it is not drawn.
	t.Run("table", func(t *testing.T) {
		cmdStr, formatFn, pipeErr := command.ProcessPipesDefaultFormatChecked("show bgp decode "+keepaliveHex+" | table", "")
		require.Empty(t, pipeErr)
		require.Equal(t, "show bgp decode "+keepaliveHex, cmdStr)

		out := formatFn(payload)
		assert.NotEqual(t, payload, out, "table must transform the payload; an unchanged answer means the renderer could not read it")
		assert.Contains(t, out, "fields", "a bare table must summarize the nesting below its depth cap")
		assert.NotContains(t, out, "keepalive", "a bare table must not expand past its depth cap")
	})

	assert.True(t, json.Valid([]byte(payload)), "the payload itself must be valid JSON")
}

// TestBGPDecodeTextPayloadRendersInNoFormat is the discrimination proof for the
// test above. It asks the same decoder for the human rendering the removed
// plugin.Text path carried, and runs the SAME three format operators over it.
// Every one of them returns its input unchanged, so each assertion in
// TestBGPDecodePayloadRendersInEveryFormat fails on that payload.
//
// This is why "the command answers structured data" is the invariant and not a
// preference: a payload a renderer already formatted leaves "| json", "| yaml"
// and "| table" nothing to render, and each one silently answers the text it
// was given (ai/rules/cli.md).
//
// VALIDATES: the test above discriminates.
// PREVENTS: a green format-pipe test over a payload no format operator reads.
func TestBGPDecodeTextPayloadRendersInNoFormat(t *testing.T) {
	decode := pluginreg.GetPacketDecoder()
	if decode == nil {
		// No decoder in this build, so no payload for a format operator to
		// pass through. build_tag_bgp_absent_test.go asserts the nil seam, in
		// a build that runs.
		return
	}

	text, err := decode(keepaliveHex, "", "", false)
	require.NoError(t, err)
	require.NotEmpty(t, text)

	for _, format := range []string{"json", "yaml", "table"} {
		t.Run(format, func(t *testing.T) {
			_, formatFn, pipeErr := command.ProcessPipesDefaultFormatChecked("show bgp decode "+keepaliveHex+" | "+format, "")
			require.Empty(t, pipeErr)

			assert.Equal(t, text, formatFn(text), "a pre-rendered payload passes through %s unchanged, which is the escape this invariant closes", format)
		})
	}
}

// TestBGPDecodeReportsADecoderError proves the native command fails closed on bad
// input: the decoder's error reaches the caller instead of an empty or
// half-structured response.
//
// VALIDATES: ai/rules/evidence.md -- a guard fails closed or says something.
// PREVENTS: an unreadable hex string producing an empty success payload.
func TestBGPDecodeReportsADecoderError(t *testing.T) {
	_, dispatch := standaloneCommandFixture(t)
	rendered, err := dispatch.JSON(context.Background(), wodCaller, "show bgp decode ZZZZ")
	defer rendered.TransportComplete()
	require.Error(t, err)
	assert.Empty(t, rendered.Output)
	if pluginreg.GetPacketDecoder() != nil {
		assert.Contains(t, err.Error(), "invalid hex")
	}
}
