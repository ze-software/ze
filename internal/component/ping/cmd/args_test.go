// Design: docs/architecture/diagnostics/active-probes.md -- the ping handlers read the bound values
// Related: ping.go -- parsePingArgs, handleShowPing
// Related: resolve.go -- handleResolvePing
// Related: monitor.go -- handleMonitorPing

package cmd

import (
	"context"
	"errors"
	"net"
	"net/netip"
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
	"github.com/ze-software/ze/internal/core/clock"
	"github.com/ze-software/ze/internal/core/network"
	"github.com/ze-software/ze/internal/core/probe"
)

const (
	pathResolvePing = "resolve ping"
	pathMonitorPing = "monitor ping"
)

// probeArgs binds words to the leaves of the ping commands with no restriction
// on a value, so a test reaches the handler's own checks.
func probeArgs(t *testing.T, words ...string) command.ValidatedArgs {
	t.Helper()
	return commandtest.Bound(t, probe.Destination,
		[]string{argSource, argCount, argSize, argTimeout, probe.DFKeyword}, words)
}

// parsePingWords is parsePingArgs over words bound by probeArgs.
func parsePingWords(t *testing.T, words []string) (netip.Addr, int, time.Duration, pingOpts, error) {
	t.Helper()
	return parsePingArgs(probeArgs(t, words...))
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

// answerFrom answers every probe fc carries with a reply from source, until
// the test ends.
func answerFrom(t *testing.T, fc *fakePingConn, replyType byte, source net.Addr) {
	t.Helper()
	ctx := t.Context()
	go func() {
		for {
			select {
			case sent := <-fc.wrote:
				fc.inject(replyType, testPID(), sent.seq, source)
			case <-ctx.Done():
				return
			}
		}
	}()
}

// pingRoute is one command that sends echo requests through its handler.
type pingRoute struct {
	path    string
	handler plugindispatch.Handler
}

func pingRoutes() []pingRoute {
	return []pingRoute{
		{showPingPath, handleShowPing},
		{pathResolvePing, handleResolvePing},
		{pathMonitorPing, handleMonitorPing},
	}
}

// TestPingNumericZoneReceivesTheReply sends to a link-local address whose zone
// is an interface index and answers as Go does, with the interface name.
//
// VALIDATES: show, resolve and monitor ping each count the reply.
// PREVENTS: `show ping fe80::1%2` losing every reply because "2" is not "eth0".
func TestPingNumericZoneReceivesTheReply(t *testing.T) {
	lo := loopback(t)
	target := "fe80::1%" + strconv.Itoa(lo.Index)
	for _, route := range pingRoutes() {
		t.Run(route.path, func(t *testing.T) {
			fc := newFakePingConn(clock.RealClock{})
			recordingOpener(t, fc)
			_, echoReply := probe.EchoTypes(netip.MustParseAddr("fe80::1"))
			answerFrom(t, fc, echoReply, &net.IPAddr{IP: net.ParseIP("fe80::1"), Zone: lo.Name})

			resp, err := route.handler(&plugindispatch.CommandContext{}, modelArgs(t, route.path, target, "count", "1"))
			require.NoError(t, err)
			require.Equal(t, plugin.StatusDone, resp.Status, resp.Error)
			data, ok := resp.Data.(plugin.Map)
			require.True(t, ok, "data is %T", resp.Data)
			assert.Equal(t, "fe80::1%"+lo.Name, data[probe.Destination])
			replies, ok := data[fieldReplies].([]map[string]any)
			require.True(t, ok, "replies is %T", data[fieldReplies])
			require.Len(t, replies, 1)
			assert.Equal(t, "ok", replies[0][fieldStatus])
		})
	}
}

// TestPingZoneOfNoInterfaceIsRefused names an interface that does not exist.
//
// VALIDATES: each ping command answers the zone refusal with its own fix last,
// and opens no socket.
// PREVENTS: a silent timeout, or the fix `show ping help` for a zone fault.
func TestPingZoneOfNoInterfaceIsRefused(t *testing.T) {
	for _, route := range pingRoutes() {
		t.Run(route.path, func(t *testing.T) {
			opened := recordingOpener(t, newFakePingConn(clock.RealClock{}))
			resp, err := route.handler(&plugindispatch.CommandContext{}, modelArgs(t, route.path, "fe80::1%ze-no-such-if"))
			require.NoError(t, err)
			assert.Equal(t, plugin.StatusError, resp.Status)
			assert.Contains(t, resp.Error, `no interface has the name or index "ze-no-such-if"`)
			assert.True(t, strings.HasSuffix(resp.Error, "\nfix: show interface"), "refusal %q", resp.Error)
			assert.Equal(t, probe.DFUnspecified, *opened, "a refused line opened a socket")
		})
	}
}

// TestPingAnswersAnOperatorErrorWhole refuses a zone through every ping command.
//
// VALIDATES: the answer starts with the problem line of the refusal.
// PREVENTS: a prefix that puts the problem inside another message.
func TestPingAnswersAnOperatorErrorWhole(t *testing.T) {
	for _, route := range pingRoutes() {
		t.Run(route.path, func(t *testing.T) {
			recordingOpener(t, newFakePingConn(clock.RealClock{}))
			resp, err := route.handler(&plugindispatch.CommandContext{}, modelArgs(t, route.path, "fe80::1%ze-no-such-if"))
			require.NoError(t, err)
			assert.True(t, strings.HasPrefix(resp.Error, `no interface has the name or index "ze-no-such-if"`), "refusal %q", resp.Error)
		})
	}
}

// TestResolvePingRefusesASourceOfTheOtherFamily gives a source and a target
// that no one socket can carry.
//
// VALIDATES: the refusal names both arguments and a fix, and opens no socket.
// PREVENTS: a socket error that names neither argument.
func TestResolvePingRefusesASourceOfTheOtherFamily(t *testing.T) {
	for _, tc := range []struct{ target, source, problem string }{
		{"192.0.2.1", "2001:db8::1", `source 2001:db8::1 is IPv6 but target "192.0.2.1" has no IPv6 address`},
		{"2001:db8::1", "192.0.2.1", `source 192.0.2.1 is IPv4 but target "2001:db8::1" has no IPv4 address`},
	} {
		t.Run(tc.target, func(t *testing.T) {
			opened := recordingOpener(t, newFakePingConn(clock.RealClock{}))
			resp, err := handleResolvePing(&plugindispatch.CommandContext{},
				modelArgs(t, pathResolvePing, tc.target, argSource, tc.source, argCount, "1"))
			require.NoError(t, err)
			assert.Equal(t, plugin.StatusError, resp.Status)
			assert.True(t, strings.HasPrefix(resp.Error, tc.problem+"\n"), "refusal %q", resp.Error)
			assert.True(t, strings.HasSuffix(resp.Error, "\nfix: show interface"), "refusal %q", resp.Error)
			assert.Equal(t, probe.DFUnspecified, *opened, "a refused line opened a socket")
		})
	}
}

// TestMonitorPingNamesItselfOnce refuses a host name that does not resolve.
//
// VALIDATES: the one-shot answer carries one "monitor ping: " prefix.
// PREVENTS: "monitor ping: monitor ping: invalid destination".
func TestMonitorPingNamesItselfOnce(t *testing.T) {
	failLookups(t)
	recordingOpener(t, newFakePingConn(clock.RealClock{}))
	resp, err := handleMonitorPing(&plugindispatch.CommandContext{}, modelArgs(t, pathMonitorPing, "host.invalid"))
	require.NoError(t, err)
	assert.Equal(t, plugin.StatusError, resp.Status)
	assert.True(t, strings.HasPrefix(resp.Error, `monitor ping: invalid destination "host.invalid": `), "refusal %q", resp.Error)
}

// TestPingKeywordInAnotherCaseIsRead types each keyword in upper case, which
// the binder accepts.
//
// VALIDATES: `COUNT 3` sends 3 probes on show ping and on resolve ping.
// PREVENTS: a keyword the binder accepted being ignored, so 5 probes go out.
func TestPingKeywordInAnotherCaseIsRead(t *testing.T) {
	for _, route := range pingRoutes()[:2] {
		t.Run(route.path, func(t *testing.T) {
			fc := newFakePingConn(clock.RealClock{})
			recordingOpener(t, fc)
			answerFrom(t, fc, testEchoReply, nil)
			resp, err := route.handler(&plugindispatch.CommandContext{}, modelArgs(t, route.path, "192.0.2.1", "COUNT", "3"))
			require.NoError(t, err)
			require.Equal(t, plugin.StatusDone, resp.Status, resp.Error)
			data, ok := resp.Data.(plugin.Map)
			require.True(t, ok, "data is %T", resp.Data)
			assert.Equal(t, 3, data[fieldSent])
		})
	}
}

// TestPingDestinationSpelledLikeAKeyword pings a host named timeout, after the
// destination keyword. No name resolves here, so the refusal that quotes it is
// the proof that the handler read it as the host.
//
// VALIDATES: `show ping destination timeout` and `resolve ping destination
// timeout` read timeout as the destination.
// PREVENTS: the handler reading the host name as the timeout keyword.
func TestPingDestinationSpelledLikeAKeyword(t *testing.T) {
	for _, route := range pingRoutes()[:2] {
		t.Run(route.path, func(t *testing.T) {
			failLookups(t)
			recordingOpener(t, newFakePingConn(clock.RealClock{}))
			resp, err := route.handler(&plugindispatch.CommandContext{}, modelArgs(t, route.path, probe.Destination, "timeout"))
			require.NoError(t, err)
			assert.Equal(t, plugin.StatusError, resp.Status)
			assert.Contains(t, resp.Error, `invalid destination "timeout"`)
		})
	}
}

// TestPingDestinationKeywordSendsToTheAddress gives the address after its
// keyword.
//
// VALIDATES: `resolve ping destination X` and `show ping destination X` ping X.
// PREVENTS: the keyword being resolved as a host name.
func TestPingDestinationKeywordSendsToTheAddress(t *testing.T) {
	for _, route := range pingRoutes()[:2] {
		t.Run(route.path, func(t *testing.T) {
			fc := newFakePingConn(clock.RealClock{})
			recordingOpener(t, fc)
			answerFrom(t, fc, testEchoReply, nil)
			resp, err := route.handler(&plugindispatch.CommandContext{}, modelArgs(t, route.path, "count", "1", probe.Destination, "192.0.2.1"))
			require.NoError(t, err)
			require.Equal(t, plugin.StatusDone, resp.Status, resp.Error)
			data, ok := resp.Data.(plugin.Map)
			require.True(t, ok, "data is %T", resp.Data)
			assert.Equal(t, "192.0.2.1", data[probe.Destination])
			assert.Equal(t, 1, data[fieldReceived])
		})
	}
}

// TestResolvePingReadsSourceAndDestinationInAnyOrder gives one address as both
// the source and the destination.
//
// VALIDATES: the destination is read before, between or after the options, bare
// or after its keyword, and the source and the count keep their own values.
// PREVENTS: the source consumed as the destination, or an option name resolved
// as a host.
func TestResolvePingReadsSourceAndDestinationInAnyOrder(t *testing.T) {
	for _, line := range []string{
		"::1 source ::1 count 2",
		"source ::1 ::1 count 2",
		"source ::1 count 2 ::1",
		"source ::1 destination ::1 count 2",
	} {
		t.Run(line, func(t *testing.T) {
			fc := newFakePingConn(clock.RealClock{})
			var bound netip.Addr
			realOpener := openProbeConn
			openProbeConn = func(_ context.Context, _ probe.Family, source netip.Addr, _ probe.DFMode) (pingConn, error) {
				bound = source
				return fc, nil
			}
			t.Cleanup(func() { openProbeConn = realOpener })
			_, echoReply := probe.EchoTypes(netip.IPv6Loopback())
			answerFrom(t, fc, echoReply, nil)

			resp, err := handleResolvePing(&plugindispatch.CommandContext{}, modelArgs(t, pathResolvePing, strings.Fields(line)...))
			require.NoError(t, err)
			require.Equal(t, plugin.StatusDone, resp.Status, resp.Error)
			data, ok := resp.Data.(plugin.Map)
			require.True(t, ok, "data is %T", resp.Data)
			assert.Equal(t, "::1", data[probe.Destination])
			assert.Equal(t, 2, data[fieldSent])
			assert.Equal(t, netip.IPv6Loopback(), bound)
		})
	}
}

// TestPingKeywordWithoutValueIsRefused types each keyword last.
//
// VALIDATES: the model refuses the line before a handler runs.
// PREVENTS: a probe sent with a default the operator meant to replace.
func TestPingKeywordWithoutValueIsRefused(t *testing.T) {
	for path, keywords := range map[string][]string{
		showPingPath:    {argCount, argSize, argTimeout, probe.DFKeyword},
		pathResolvePing: {argSource, argCount, argSize, probe.DFKeyword},
	} {
		for _, keyword := range keywords {
			assert.Contains(t, modelRefusal(t, path, "192.0.2.1", keyword), "requires a value", "%s ... %s", path, keyword)
		}
	}
}
