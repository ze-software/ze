// Design: docs/architecture/diagnostics/active-probes.md -- the traceroute handlers read the bound values
// Related: traceroute.go -- parseTracerouteArgs, handleTraceroute
// Related: resolve.go -- parseResolveTracerouteArgs, handleResolveTraceroute

package cmd

import (
	"context"
	"errors"
	"io"
	"net"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/commandtest"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/network"
	"github.com/ze-software/ze/internal/core/probe"
)

const pathResolveTraceroute = "resolve traceroute"

// probeArgs binds words to the leaves of the traceroute commands with no
// restriction on a value, so a test reaches the handler's own checks.
func probeArgs(t *testing.T, words ...string) command.ValidatedArgs {
	t.Helper()
	return commandtest.Bound(t, probe.Destination,
		[]string{leafSource, leafMaxHops, argTimeout, leafProbes, probe.DFKeyword}, words)
}

// parseTraceWords is parseTracerouteArgs over words bound by probeArgs.
func parseTraceWords(t *testing.T, words []string) (tracerouteArgs, error) {
	t.Helper()
	return parseTracerouteArgs(probeArgs(t, words...))
}

// modelArgs judges words through the YANG model, as every route does.
func modelArgs(t *testing.T, path string, words ...string) command.ValidatedArgs {
	t.Helper()
	validated, err := command.ValidateModelArgs(path, words, nil)
	require.NoError(t, err, "%s %q", path, words)
	return validated
}

// modelRefusal answers the text the model refuses words with.
func modelRefusal(t *testing.T, path string, words ...string) string {
	t.Helper()
	_, err := command.ValidateModelArgs(path, words, nil)
	require.Error(t, err, "%s %q", path, words)
	return err.Error()
}

// loopback answers the loopback interface, the one every test host has.
func loopback(t *testing.T) net.Interface {
	t.Helper()
	interfaces, err := net.Interfaces()
	require.NoError(t, err)
	for i := range interfaces {
		if interfaces[i].Flags&net.FlagLoopback != 0 {
			return interfaces[i]
		}
	}
	t.Fatal("this host has no loopback interface")
	return net.Interface{}
}

// failLookups makes every DNS query fail at once, so a host name is refused the
// same way on every machine and no test sends a query.
func failLookups(t *testing.T) {
	t.Helper()
	restore := network.RegisterDNSClient(network.DNSClientFunc(func(_ context.Context, _ string, _ uint16) ([]string, uint32, string, error) {
		return nil, 0, "SERVFAIL", errors.New("this test answers no DNS query")
	}))
	t.Cleanup(restore)
}

// TestTracerouteReadsTheBoundValues reads lines the model accepted.
//
// VALIDATES: a keyword in another case sets its value, and the address after
// the destination keyword is the target, on show and resolve traceroute.
// PREVENTS: a keyword the binder accepted being ignored, and a value read as a
// keyword.
func TestTracerouteReadsTheBoundValues(t *testing.T) {
	words := []string{"MAX-HOPS", "7", "Timeout", "2s", "PROBES", "1", probe.Destination, "192.0.2.1"}

	shown, err := parseTracerouteArgs(modelArgs(t, showTraceroutePath, words...))
	require.NoError(t, err)
	assert.Equal(t, "192.0.2.1", shown.target.String())
	assert.Equal(t, 7, shown.maxHops)
	assert.Equal(t, 2*time.Second, shown.timeout)
	assert.Equal(t, 1, shown.probes)

	resolved, err := parseResolveTracerouteArgs(modelArgs(t, pathResolveTraceroute, words...))
	require.NoError(t, err)
	assert.Equal(t, 7, resolved.maxHops)
	assert.Equal(t, 2*time.Second, resolved.timeout)
	assert.Equal(t, 1, resolved.probes)
}

// TestResolveTracerouteReadsSourceAndDestinationInAnyOrder gives one address as
// both the source and the destination.
//
// VALIDATES: the destination is read before, between or after the options, bare
// or after its keyword, and the source and the probes keep their own values.
// PREVENTS: the source consumed as the destination, or an option name resolved
// as a host.
func TestResolveTracerouteReadsSourceAndDestinationInAnyOrder(t *testing.T) {
	for _, line := range []string{
		"::1 source ::1 probes 2",
		"source ::1 ::1 probes 2",
		"source ::1 probes 2 ::1",
		"source ::1 destination ::1 probes 2",
	} {
		validated := modelArgs(t, pathResolveTraceroute, strings.Fields(line)...)
		target, found := validated.Value(probe.Destination)
		require.True(t, found, line)
		assert.Equal(t, "::1", target, line)
		req, err := parseResolveTracerouteArgs(validated)
		require.NoError(t, err, line)
		assert.Equal(t, "::1", req.source.String(), line)
		assert.Equal(t, 2, req.probes, line)
	}
}

// TestTracerouteDestinationThroughTheHandlers types the destination keyword on
// both commands.
//
// VALIDATES: `destination <address>` reaches the socket, and a host named
// timeout is refused as a host that does not resolve, quoting its name.
// PREVENTS: the handler reading the host name as the timeout keyword.
func TestTracerouteDestinationThroughTheHandlers(t *testing.T) {
	for path, handler := range map[string]plugindispatch.Handler{
		showTraceroutePath:    handleTraceroute,
		pathResolveTraceroute: handleResolveTraceroute,
	} {
		t.Run(path, func(t *testing.T) {
			failLookups(t)
			opened := recordingOpener(t)
			// The fake socket cannot set a TTL, so the trace itself fails after
			// the open: the open is the proof that the target was read.
			_, err := handler(&plugindispatch.CommandContext{}, modelArgs(t, path, probe.Destination, "192.0.2.1", "max-hops", "1"))
			require.NoError(t, err)
			assert.Equal(t, probe.DFOff, *opened, "no socket was opened for the target")

			resp, err := handler(&plugindispatch.CommandContext{}, modelArgs(t, path, probe.Destination, "timeout"))
			require.NoError(t, err)
			assert.Equal(t, plugin.StatusError, resp.Status)
			assert.Contains(t, resp.Error, `invalid target "timeout"`)
		})
	}
}

// TestTracerouteZone gives the target a zone by index and by unknown name.
//
// VALIDATES: an index is read as the interface name, and a zone that names no
// interface is refused with its own fix last and no socket opened.
// PREVENTS: a trace that times out at every hop for a mistyped zone.
func TestTracerouteZone(t *testing.T) {
	lo := loopback(t)
	req, err := parseTracerouteArgs(modelArgs(t, showTraceroutePath, "fe80::1%"+strconv.Itoa(lo.Index)))
	require.NoError(t, err)
	assert.Equal(t, "fe80::1%"+lo.Name, req.target.String())

	for path, handler := range map[string]plugindispatch.Handler{
		showTraceroutePath:    handleTraceroute,
		pathResolveTraceroute: handleResolveTraceroute,
		showProbeRoundPath:    handleProbeRound,
	} {
		opened := recordingOpener(t)
		resp, err := handler(&plugindispatch.CommandContext{}, modelArgs(t, path, "fe80::1%ze-no-such-if"))
		require.NoError(t, err, path)
		assert.Equal(t, plugin.StatusError, resp.Status, path)
		assert.Contains(t, resp.Error, `no interface has the name or index "ze-no-such-if"`, path)
		assert.True(t, strings.HasSuffix(resp.Error, "\nfix: show interface"), "%s: refusal %q", path, resp.Error)
		assert.Equal(t, probe.DFUnspecified, *opened, "%s: a refused line opened a socket", path)
	}
}

// TestTracerouteAnswersAnOperatorErrorWhole refuses a zone and a source of the
// other family.
//
// VALIDATES: every traceroute command answers the refusal from its problem line
// to its fix line, and names the source and the target of a family conflict.
// PREVENTS: a prefix that puts the problem inside another message, and a
// conflict refused with no fix.
func TestTracerouteAnswersAnOperatorErrorWhole(t *testing.T) {
	const zone, noZone = "fe80::1%ze-no-such-if", `no interface has the name or index "ze-no-such-if"`
	for _, tc := range []struct {
		path    string
		handler plugindispatch.Handler
		words   []string
		problem string
	}{
		{showTraceroutePath, handleTraceroute, []string{zone}, noZone},
		{pathResolveTraceroute, handleResolveTraceroute, []string{zone}, noZone},
		{showProbeRoundPath, handleProbeRound, []string{zone}, noZone},
		{"monitor traceroute", handleMonitorTraceroute, []string{zone}, noZone},
		{
			pathResolveTraceroute, handleResolveTraceroute, []string{"192.0.2.1", leafSource, "2001:db8::1"},
			`source 2001:db8::1 is IPv6 but target "192.0.2.1" has no IPv6 address`,
		},
	} {
		opened := recordingOpener(t)
		resp, err := tc.handler(&plugindispatch.CommandContext{}, modelArgs(t, tc.path, tc.words...))
		require.NoError(t, err, tc.path)
		assert.Equal(t, plugin.StatusError, resp.Status, tc.path)
		assert.True(t, strings.HasPrefix(resp.Error, tc.problem), "%s: refusal %q", tc.path, resp.Error)
		assert.True(t, strings.HasSuffix(resp.Error, "\nfix: show interface"), "%s: refusal %q", tc.path, resp.Error)
		assert.Equal(t, probe.DFUnspecified, *opened, "%s: a refused line opened a socket", tc.path)
	}
}

// TestLocalMonitorTracerouteAnswersAnOperatorErrorWhole refuses a zone on the
// route that runs without the daemon.
//
// VALIDATES: stderr starts at the problem line and ends at the fix line.
// PREVENTS: a prefix that puts the problem inside another message.
func TestLocalMonitorTracerouteAnswersAnOperatorErrorWhole(t *testing.T) {
	read, write, err := os.Pipe()
	require.NoError(t, err)
	previous := os.Stderr
	os.Stderr = write
	t.Cleanup(func() { os.Stderr = previous })

	code := monitorTracerouteLocal(modelArgs(t, "monitor traceroute", "fe80::1%ze-no-such-if"))
	os.Stderr = previous
	require.NoError(t, write.Close())
	printed, err := io.ReadAll(read)
	require.NoError(t, err)
	require.NoError(t, read.Close())

	assert.Equal(t, 1, code)
	assert.True(t, strings.HasPrefix(string(printed), `no interface has the name or index "ze-no-such-if"`), "stderr %q", printed)
	assert.True(t, strings.HasSuffix(string(printed), "\nfix: show interface\n"), "stderr %q", printed)
}

// TestTracerouteKeywordWithoutValueIsRefused types each keyword last.
//
// VALIDATES: the model refuses the line before a handler runs.
// PREVENTS: a trace sent with a default the operator meant to replace.
func TestTracerouteKeywordWithoutValueIsRefused(t *testing.T) {
	for path, keywords := range map[string][]string{
		showTraceroutePath:    {leafMaxHops, argTimeout, leafProbes, probe.DFKeyword},
		pathResolveTraceroute: {leafSource, leafMaxHops, argTimeout, leafProbes, probe.DFKeyword},
	} {
		for _, keyword := range keywords {
			assert.Contains(t, modelRefusal(t, path, "192.0.2.1", keyword), "requires a value", "%s ... %s", path, keyword)
		}
	}
}
