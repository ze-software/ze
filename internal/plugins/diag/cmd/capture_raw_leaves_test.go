// Design: docs/architecture/diagnostics/packet-capture.md -- show capture raw reads the leaves ze-diag-cmd declares
// Related: capture_raw.go -- captureRawLeaves

package cmd

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	_ "github.com/ze-software/ze/internal/component/config/yang" // Registers the model's argument definitions every route judges against.
	"github.com/ze-software/ze/internal/component/plugin"
	_ "github.com/ze-software/ze/internal/plugins/diag/yang" // Registers ze-diag-cmd.
)

// cmdShowCaptureRaw is the command whose leaves captureRawLeaves reads.
const cmdShowCaptureRaw = "show capture raw"

// TestCaptureRawReadsTheDeclaredLeaves proves every line shape the grammar
// accepts reaches the same call through the action, protocol and format
// leaves, typed bare in any order or after their keywords.
//
// VALIDATES: a bare word fills the one leaf whose enumeration holds it, a
// keyed leaf is read by name, and format defaults to json.
// PREVENTS: the handler scanning the typed words itself, so a keyword such as
// protocol, or a word the model never bound, is read as a value.
func TestCaptureRawReadsTheDeclaredLeaves(t *testing.T) {
	for _, tc := range []struct {
		words []string
		want  captureRawCall
	}{
		{[]string{"start"}, captureRawCall{action: "start", format: "json"}},
		{[]string{"dump", "bgp", "pcap"}, captureRawCall{action: "dump", protocol: "bgp", format: "pcap"}},
		{[]string{"dump", "pcap", "bfd"}, captureRawCall{action: "dump", protocol: "bfd", format: "pcap"}},
		{[]string{"action", "stop", "protocol", "l2tp"}, captureRawCall{action: "stop", protocol: "l2tp", format: "json"}},
		{[]string{"format", "pcap", "dump"}, captureRawCall{action: "dump", format: "pcap"}},
	} {
		validated, err := command.ValidateModelArgs(cmdShowCaptureRaw, tc.words, nil)
		require.NoError(t, err, "%q", tc.words)
		call, refusal := captureRawLeaves(validated)
		require.Nil(t, refusal, "%q", tc.words)
		assert.Equal(t, tc.want, call, "%q", tc.words)
	}
}

// TestCaptureRawRefusesWordsItDoesNotDeclare proves a word no leaf takes is
// refused, naming it, rather than ignored.
//
// VALIDATES: a fourth word, and a second format, are refused by the model or
// by the handler, whichever meets them first, and no capture is touched.
// PREVENTS: `show capture raw dump bgp pcap all` dumping BGP alone while the
// operator typed another word the handler dropped.
func TestCaptureRawRefusesWordsItDoesNotDeclare(t *testing.T) {
	for _, tc := range []struct {
		words []string
		stray string
	}{
		{[]string{"dump", "bgp", "pcap", "all"}, "all"},
		{[]string{"dump", "json", "pcap"}, "pcap"},
	} {
		validated, err := command.ValidateModelArgs(cmdShowCaptureRaw, tc.words, nil)
		if err != nil {
			assert.Contains(t, err.Error(), tc.stray, "%q: the model's refusal names the word", tc.words)
			continue
		}
		resp, err := handleCaptureRaw(nil, validated)
		require.NoError(t, err, "%q", tc.words)
		assert.Equal(t, plugin.StatusError, resp.Status, "%q", tc.words)
		assert.Contains(t, resp.Error, `"`+tc.stray+`"`, "%q: the refusal names the word", tc.words)
	}
}
