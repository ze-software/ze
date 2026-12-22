// Design: docs/architecture/diagnostics/packet-capture.md -- the leaves a capture command cannot run without
// Related: capture_interface.go -- parseCaptureArgs
// Related: capture_raw_leaves_test.go -- the other line shapes of show capture raw

//go:build linux

package cmd

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
)

// TestCaptureCommandsDeclareWhatTheyRequire proves the model refuses a capture
// line without the argument its handler cannot run without.
//
// VALIDATES: iface of show capture interface and action of show capture raw
// are mandatory in ze-diag-cmd, with optional leaves typed or not.
// PREVENTS: help, completion and the published catalog showing a required
// argument in brackets, which is a line that refuses when typed.
// Method: each line through command.ValidateModelArgs, the judgment every
// route runs, reading the leaf its refusal names.
func TestCaptureCommandsDeclareWhatTheyRequire(t *testing.T) {
	for _, tc := range []struct {
		path  string
		words []string
		leaf  string
	}{
		{cmdCaptureInterface, nil, "iface"},
		{cmdCaptureInterface, []string{"duration", "5s"}, "iface"},
		{cmdCaptureInterface, []string{"filter", "tcp"}, "iface"},
		{cmdShowCaptureRaw, nil, "action"},
		{cmdShowCaptureRaw, []string{"protocol", "bgp"}, "action"},
	} {
		_, err := command.ValidateModelArgs(tc.path, tc.words, nil)
		var missing *command.MissingArgumentError
		require.ErrorAs(t, err, &missing, "%s %q", tc.path, tc.words)
		assert.Equal(t, tc.leaf, missing.Leaf, "%s %q", tc.path, tc.words)
	}
}

// TestCaptureInterfaceReadsTheIfaceLeafByName proves the interface is read the
// same whether it is typed alone or after its keyword.
//
// VALIDATES: `iface eth0`, the form a generated MCP tool sends and the
// missing-argument fix names, captures on eth0 with no filter.
// PREVENTS: the keyword being read as an interface named "iface" and the real
// name as a filter expression.
func TestCaptureInterfaceReadsTheIfaceLeafByName(t *testing.T) {
	for _, words := range [][]string{
		{"eth0", "format", "text"},
		{"iface", "eth0", "format", "text"},
		{"format", "text", "iface", "eth0"},
	} {
		validated, err := command.ValidateModelArgs(cmdCaptureInterface, words, nil)
		require.NoError(t, err, "%q", words)
		ca, refusal := parseCaptureArgs(validated)
		require.Nil(t, refusal, "%q", words)
		assert.Equal(t, "eth0", ca.iface, "%q", words)
		assert.Empty(t, ca.filter, "%q", words)
		assert.Equal(t, captureFormatText, ca.format, "%q", words)
	}
}

// TestCaptureInterfaceTakesAFilterOfSeveralWords proves a filter of several
// words reaches the handler whole, through the line judgment every route runs.
//
// VALIDATES: the filter leaf takes the rest of the line, typed bare, after its
// keyword, and as the one quoted word a generated tool sends, with the options
// typed before it.
// PREVENTS: `show capture interface eth0 tcp port 179` refused by the model,
// because only one leaf took a bare filter word.
func TestCaptureInterfaceTakesAFilterOfSeveralWords(t *testing.T) {
	require.NoError(t, command.RegisterCommandPath(cmdCaptureInterface))
	const line = cmdCaptureInterface + " eth0 format text tcp port 179"
	canonical, err := command.CanonicalLine(line)
	require.NoError(t, err)
	assert.Equal(t, line, canonical)

	for _, words := range [][]string{
		{"eth0", "tcp", "port", "179"},
		{"eth0", "filter", "tcp", "port", "179"},
		{"iface", "eth0", "filter", "tcp port 179"},
	} {
		validated, err := command.ValidateModelArgs(cmdCaptureInterface, words, nil)
		require.NoError(t, err, "%q", words)
		ca, refusal := parseCaptureArgs(validated)
		require.Nil(t, refusal, "%q", words)
		assert.Equal(t, "eth0", ca.iface, "%q", words)
		assert.Equal(t, "tcp port 179", ca.filter, "%q", words)
		_, err = compileBPF(ca.filter)
		require.NoError(t, err, "%q", words)
	}
}

// TestCaptureInterfaceRefusesAnOptionAfterTheFilter proves an option the filter
// took as one of its words is refused with a line that runs.
//
// VALIDATES: the refusal names the option, and its fix parses to the capture
// the operator asked for.
// PREVENTS: a capture that runs with the default duration or format because the
// filter compiler dropped the words it did not know.
func TestCaptureInterfaceRefusesAnOptionAfterTheFilter(t *testing.T) {
	validated, err := command.ValidateModelArgs(cmdCaptureInterface,
		[]string{"eth0", "snap-len", "128", "tcp", "port", "179", "duration", "5s", "format", "text"}, nil)
	require.NoError(t, err)
	_, refusal := parseCaptureArgs(validated)
	require.NotNil(t, refusal)
	assert.Contains(t, refusal.Problem(), "duration is typed after the filter")
	require.Equal(t, cmdCaptureInterface+" eth0 duration 5s snap-len 128 format text tcp port 179", refusal.Fix())

	fixed, err := command.ValidateModelArgs(cmdCaptureInterface,
		strings.Fields(strings.TrimPrefix(refusal.Fix(), cmdCaptureInterface)), nil)
	require.NoError(t, err)
	ca, refusal := parseCaptureArgs(fixed)
	require.Nil(t, refusal)
	assert.Equal(t, captureArgs{
		iface: "eth0", filter: "tcp port 179", count: defaultCaptureCount,
		dur: 5 * time.Second, snapLen: 128, format: captureFormatText,
	}, ca)

	// An option typed on both sides of the filter keeps its last value.
	validated, err = command.ValidateModelArgs(cmdCaptureInterface,
		[]string{"eth0", "duration", "10s", "tcp", "duration", "5s"}, nil)
	require.NoError(t, err)
	_, refusal = parseCaptureArgs(validated)
	require.NotNil(t, refusal)
	require.Equal(t, cmdCaptureInterface+" eth0 duration 5s tcp", refusal.Fix())
}

// TestCaptureInterfaceBoundsTheDuration proves the handler keeps the bounds the
// pattern of the duration leaf does not state.
//
// VALIDATES: 1s and 60s run; 0s, 61s and a value with no unit are refused.
// PREVENTS: a capture that holds its socket for hours, or ends at once.
func TestCaptureInterfaceBoundsTheDuration(t *testing.T) {
	for value, accepted := range map[string]bool{"1s": true, "60s": true, "0s": false, "61s": false, "5": false} {
		validated, err := command.ValidateModelArgs(cmdCaptureInterface, []string{"eth0", "duration", value}, nil)
		require.NoError(t, err, value)
		_, refusal := parseCaptureArgs(validated)
		assert.Equal(t, accepted, refusal == nil, value)
	}
}
