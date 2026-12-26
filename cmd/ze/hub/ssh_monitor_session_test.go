//go:build ze_ssh && ze_web && ze_bgp

// Design: docs/architecture/api/commands.md -- an interactive session's monitor runs the typed command's own streaming handler.

package hub

import (
	"context"
	"errors"
	"io"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/authz"
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	_ "github.com/ze-software/ze/internal/component/plugin/all"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	bgpevents "github.com/ze-software/ze/internal/core/bgp/events"
	"github.com/ze-software/ze/internal/core/events"
	"github.com/ze-software/ze/internal/core/opererr"
)

// startedMonitorServer starts a plugin server whose dispatcher records every
// command it accounts.
func startedMonitorServer(t *testing.T) (*pluginserver.Server, *webStreamAccounting) {
	t.Helper()
	server, err := pluginserver.NewServer(&pluginserver.ServerConfig{}, nil)
	require.NoError(t, err)
	t.Cleanup(server.Stop)
	require.NoError(t, server.StartWithContext(t.Context()))
	accounting := &webStreamAccounting{}
	server.Dispatcher().SetAccountingHook(accounting)
	return server, accounting
}

// nextMonitorLine answers the next line of a monitor session, and false when
// the session ended. The wait is a failure bound, never a synchronization.
func nextMonitorLine(t *testing.T, lines <-chan string) (string, bool) {
	t.Helper()
	select {
	case line, open := <-lines:
		return line, open
	case <-time.After(10 * time.Second):
		t.Fatal("the monitor session delivered nothing in 10s")
		return "", false
	}
}

// TestInteractiveMonitorBGPRunsTheBGPMonitorHandler asks whether `monitor
// bgp | limit direction received`, typed in an interactive SSH session or the
// `ze cli` TUI, runs the BGP monitor's own streaming handler, narrowed by its
// declared `| limit direction`, under the session's accounting and
// authorization, rather than the all-namespace event-bus monitor.
//
// Method: the real interactive monitor factory (sshMonitorSessionFactory)
// with the BGP monitor plugin linked, a recording accounting hook and a
// recording authorizer. The BGP monitor writes its header once it registered
// its monitor client, so the first line is the point where its subscriptions
// are in place; the test then asks the monitor manager which events would
// reach a client.
//
// Red before: the factory parsed the limits as `monitor event` and
// subscribed to every event namespace (BuildEventMonitorSubscriptions), so a
// non-BGP event type matched, no line arrived before an event, and nothing
// was accounted or authorized.
func TestInteractiveMonitorBGPRunsTheBGPMonitorHandler(t *testing.T) {
	const line = "monitor bgp | limit direction received"
	server, accounting := startedMonitorServer(t)
	policy := &lineRecordingPolicy{}
	factory := sshMonitorSessionFactory(server, server.Dispatcher())("alice", "192.0.2.25:1234", policy)

	session, err := factory(t.Context(), line)
	require.NoError(t, err, "the interactive session refused %q", line)
	assert.Nil(t, session.RenderFunc, "`monitor bgp` is a line-mode stream, not a full-screen provider")

	header, open := nextMonitorLine(t, session.EventChan)
	require.True(t, open, "the monitor ended before its header")
	require.False(t, strings.HasPrefix(header, "error: "), "the BGP monitor refused the line: %s", header)

	monitors := server.Monitors()
	assert.Equal(t, 1, monitors.Count(), "one monitor client is registered for the session")
	assert.Len(t, monitors.GetMatching(bgpevents.Namespace, bgpevents.EventUpdate, "received", "", ""), 1,
		"a received BGP update does not reach the session")
	assert.Empty(t, monitors.GetMatching(bgpevents.Namespace, bgpevents.EventUpdate, "sent", "", ""),
		"a sent BGP update reaches the session: `| limit direction received` was not applied")
	for namespace, eventTypes := range events.AllEventTypes() {
		if namespace == bgpevents.Namespace {
			continue
		}
		for _, eventType := range eventTypes {
			assert.Empty(t, monitors.GetMatching(namespace, eventType, "received", "", ""),
				"the interactive `monitor bgp` subscribed to %s %s: the event-bus monitor ran, not the BGP monitor",
				namespace, eventType)
		}
	}

	assert.Equal(t, []string{"alice|192.0.2.25:1234|" + line}, accounting.starts,
		"the interactive monitor was not accounted as the line read")
	require.NotEmpty(t, policy.judged, "the authorizer was never asked")
	assert.Contains(t, policy.judged[0], "limit direction received", "the authorizer judged the line without its chain")

	session.Cancel()
	for range session.EventChan {
	}
	assert.Len(t, accounting.stops, 1, "the accounting interval did not close when the session ended")
	assert.Zero(t, monitors.Count(), "the monitor client outlived the session")
}

// TestInteractiveMonitorNetlinkRunsTheNetlinkHandler asks whether `monitor
// system netlink`, typed in an interactive session, is judged by the kernel
// monitor's own grammar and runs the netlink monitor's handler, rather than
// starting the event-bus monitor.
//
// Method: the real interactive monitor factory with the netlink monitor
// linked. A group word outside the declared choice is refused by the factory
// before any session starts. A valid line starts a session that registers no
// event-bus client; on a system other than Linux, the kernel monitor handler's own
// answer ends the session.
//
// Red before: the factory read no command at all, so the refused word started
// the event-bus monitor, and the valid line registered an all-namespace
// event-bus client.
func TestInteractiveMonitorNetlinkRunsTheNetlinkHandler(t *testing.T) {
	server, _ := startedMonitorServer(t)
	factory := sshMonitorSessionFactory(server, server.Dispatcher())("alice", "192.0.2.25:1234", &lineRecordingPolicy{})

	refusedSession, err := factory(t.Context(), "monitor system netlink bogus")
	require.Error(t, err, "a group word outside the command choice started a session")
	assert.Nil(t, refusedSession)
	_, isOperator := errors.AsType[*opererr.Error](err)
	assert.True(t, isOperator, "the refusal is not the command grammar's operator error: %v", err)
	assert.Zero(t, server.Monitors().Count(), "a refused line registered an event-bus client")

	session, err := factory(t.Context(), "monitor system netlink link")
	require.NoError(t, err)
	t.Cleanup(session.Cancel)
	assert.Zero(t, server.Monitors().Count(), "`monitor system netlink` registered an event-bus client")

	// On Linux the kernel monitor handler subscribes and waits for kernel events,
	// which this test cannot cause; elsewhere it answers that the kernel monitor is not
	// available, and that answer is the session's last line.
	if runtime.GOOS == "linux" {
		return
	}
	var last string
	for line := range session.EventChan {
		last = line
	}
	assert.Equal(t, "error: not available on this platform", last,
		"the session did not end with the kernel monitor handler's own answer")
}

// installMonitorProfiles installs a live AAA bundle over a local
// authorization store in which alice's profile denies the run commands under
// denied and allows every other, and bob's profile allows every run command.
// The caller judges its sessions with liveAAABundleAuthorizer, the authorizer
// the daemon hands its SSH server, which reads that bundle, so a session is
// judged by its user's configured profile as the daemon judges it.
func installMonitorProfiles(t *testing.T, denied string) {
	t.Helper()
	resetAAABundleForTest(t)

	store := authz.NewStore()
	refusing := authz.Profile{
		Name: "monitor-refused",
		Run:  authz.Section{Default: authz.Allow},
		Edit: authz.Section{Default: authz.Deny},
	}
	refusing.Run.Append(authz.Deny, denied, false)
	store.AddProfile(refusing)
	store.AddProfile(authz.Profile{
		Name: "monitor-allowed",
		Run:  authz.Section{Default: authz.Allow},
		Edit: authz.Section{Default: authz.Deny},
	})
	store.AssignProfiles("alice", []string{"monitor-refused"})
	store.AssignProfiles("bob", []string{"monitor-allowed"})
	users := []authz.UserConfig{
		{Name: "alice", Hash: bcryptHash(t, "alice-secret")},
		{Name: "bob", Hash: bcryptHash(t, "bob-secret")},
	}

	// nil liveUsers: the tests judge authorization, not credential freshness.
	publishAcceptedLocalIdentity(newAcceptedLocalIdentity(users, store, nil, ""))
	bundle, err := buildAAABundle(nil, users, nil, nil)
	require.NoError(t, err)
	swapAAABundle(bundle, nil)
}

// TestInteractiveMonitorBGPRefusedByProfile asks whether `monitor bgp`, typed
// in an interactive SSH session or the `ze cli` TUI by a user whose
// authorization profile denies it, is refused with the authorization error
// before the BGP monitor's handler starts.
//
// VALIDATES: AC-46, its Security goal row: the interactive monitor is judged
// by the session's authorization profile, as the exec stream is.
// PREVENTS: an interactive monitor line reaching its handler past a profile
// that denies it, as the full-screen monitor path did before it shared
// admitSSHStream.
//
// Method: the real interactive monitor factory over the live AAA bundle
// authorizer the daemon hands its SSH server. Alice's profile denies `monitor
// bgp`; bob's allows every run command. The refused call answers no session,
// so the handler worker never started, and no monitor client is registered.
// Bob's session over the same line and the same authorizer is the control: it
// proves the bundle answers, so the refusal is alice's profile entry and not
// a fail-closed authorizer.
//
// MUTATION: delete the `!d.IsAuthorized` refusal in admitSSHStream
// (service_ssh.go); alice's line starts the BGP monitor and require.Error
// fails.
func TestInteractiveMonitorBGPRefusedByProfile(t *testing.T) {
	const line = "monitor bgp | limit direction received"
	server, accounting := startedMonitorServer(t)
	installMonitorProfiles(t, "monitor bgp")
	authorizer := liveAAABundleAuthorizer{}
	sessions := sshMonitorSessionFactory(server, server.Dispatcher())

	refused, err := sessions("alice", "192.0.2.25:1234", authorizer)(t.Context(), line)
	require.Error(t, err, "a user whose profile denies `monitor bgp` started the monitor")
	assert.Nil(t, refused, "a refused line answered a session")
	assert.ErrorIs(t, err, plugindispatch.ErrUnauthorized, "the refusal is not the authorization error")
	assert.Equal(t, plugin.UnauthorizedMessage, err.Error(), "the operator does not read the authorization refusal")
	assert.Zero(t, server.Monitors().Count(), "a refused line registered a monitor client")
	assert.Equal(t, []string{"alice|192.0.2.25:1234|" + line}, accounting.starts,
		"the refused line was not accounted as read")
	assert.Len(t, accounting.stops, 1, "the refused line's accounting interval was left open")

	allowed, err := sessions("bob", "192.0.2.26:1234", authorizer)(t.Context(), line)
	require.NoError(t, err, "a user whose profile allows `monitor bgp` was refused: the refusal is not the profile's")
	header, open := nextMonitorLine(t, allowed.EventChan)
	require.True(t, open, "the allowed monitor ended before its header")
	require.False(t, strings.HasPrefix(header, "error: "), "the BGP monitor refused the allowed line: %s", header)
	allowed.Cancel()
	for range allowed.EventChan {
	}
}

// TestInteractiveMonitorProviderRefusedByProfile asks whether a line whose
// command registers a full-screen MonitorProvider, typed in an interactive
// session by a user whose authorization profile denies it, is refused with
// the authorization error before the provider creates its view or the
// streaming handler runs.
//
// VALIDATES: AC-46, its Security goal row, on the full-screen path: the
// provider is reached only after the shared admission authorized the line.
// PREVENTS: the full-screen monitor path running a provider past a profile
// that denies its command, the bypass it had before it shared admitSSHStream.
//
// Method: a fixture command with a counting streaming handler and a counting
// MonitorProvider, the real interactive monitor factory, and the live AAA
// bundle authorizer with alice's profile denying the fixture command. Bob's
// session over the same line is the control: his profile allows it, so the
// provider runs once and presents the session full-screen.
//
// MUTATION: delete the `!d.IsAuthorized` refusal in admitSSHStream
// (service_ssh.go); alice's line reaches the provider, the factory answers a
// session, and require.Error fails.
func TestInteractiveMonitorProviderRefusedByProfile(t *testing.T) {
	const prefix = "monitor test interactive-provider-refused"
	const line = prefix + " alpha"
	withModelFreeText(t, prefix)
	var handlerRuns, providerRuns atomic.Int32
	plugindispatch.RegisterStreamingHandler(prefix, plugindispatch.OneShotStreamingOnly,
		func(context.Context, plugindispatch.Runtime, io.Writer, string, command.ValidatedArgs) error {
			handlerRuns.Add(1)
			return nil
		})
	t.Cleanup(func() { plugindispatch.UnregisterStreamingHandler(prefix) })
	plugindispatch.RegisterMonitorProvider(plugindispatch.MonitorProvider{
		Prefix: prefix,
		CreateFn: func(context.Context, []string) (<-chan string, func(w, h int) string, func(), error) {
			providerRuns.Add(1)
			events := make(chan string)
			close(events)
			return events, func(int, int) string { return "" }, func() {}, nil
		},
	})
	t.Cleanup(func() { plugindispatch.UnregisterMonitorProvider(prefix) })

	server, accounting := startedMonitorServer(t)
	installMonitorProfiles(t, prefix)
	authorizer := liveAAABundleAuthorizer{}
	sessions := sshMonitorSessionFactory(server, server.Dispatcher())

	refused, err := sessions("alice", "192.0.2.25:1234", authorizer)(t.Context(), line)
	require.Error(t, err, "a user whose profile denies the provider's command started it")
	assert.Nil(t, refused, "a refused line answered a session")
	assert.ErrorIs(t, err, plugindispatch.ErrUnauthorized, "the refusal is not the authorization error")
	assert.Equal(t, plugin.UnauthorizedMessage, err.Error(), "the operator does not read the authorization refusal")
	assert.Zero(t, providerRuns.Load(), "the full-screen provider ran for a refused line")
	assert.Zero(t, handlerRuns.Load(), "the streaming handler ran for a refused line")
	assert.Equal(t, []string{"alice|192.0.2.25:1234|" + line}, accounting.starts,
		"the refused line was not accounted as read")
	assert.Len(t, accounting.stops, 1, "the refused line's accounting interval was left open")

	allowed, err := sessions("bob", "192.0.2.26:1234", authorizer)(t.Context(), line)
	require.NoError(t, err, "a user whose profile allows the provider's command was refused: the refusal is not the profile's")
	assert.NotNil(t, allowed.RenderFunc, "the allowed line was not presented by its provider")
	assert.Equal(t, int32(1), providerRuns.Load(), "the provider did not run once for the allowed line")
	assert.Zero(t, handlerRuns.Load(), "the line-mode handler ran for a line its provider presents")
	allowed.Cancel()
}

// TestInteractiveMonitorPresentsCompactEventLines asks whether a monitor line
// typed in an interactive session shows each event as the compact line the
// `ze cli` monitor shows, and keeps a format the operator typed.
//
// VALIDATES: the interactive session presents the line's presentation suffix
// itself (presentMonitorSession, command.PresentStreamSuffix): with no format
// typed, a BGP OPEN event becomes the monitor event formatter's one-liner, a
// `| limit` operation the monitor consumes included; `| json` keeps the JSON.
// PREVENTS: the interactive monitor rendering each event as a table in the
// configured default format, so `monitor event | limit event open,state`
// never showed "sent OPEN   127.0.0.1 AS unknown"
// (test/plugin/monitor-remote-as-stream.ci).
//
// Method: the presentation the factory builds for each line, applied to one
// sent OPEN event of a peer whose AS is not negotiated yet.
func TestInteractiveMonitorPresentsCompactEventLines(t *testing.T) {
	const openEvent = `{"type":"bgp","bgp":{"message":{"type":"open","direction":"sent"},` +
		`"peer":{"remote":{"address":"127.0.0.1"}},"open":{"timer":{"hold-time":90},"router-id":"1.2.3.4"}}}`

	for _, line := range []string{"monitor event", "monitor event | limit event open,state"} {
		presentation, err := presentMonitorSession(line)
		require.NoError(t, err, "the presentation of %q was refused", line)
		assert.True(t, strings.HasPrefix(presentation.present(openEvent), "sent OPEN   127.0.0.1 AS unknown"),
			"%q did not present the compact event line: %q", line, presentation.present(openEvent))
	}

	presentation, err := presentMonitorSession("monitor event | json")
	require.NoError(t, err)
	assert.Contains(t, presentation.present(openEvent), `"router-id"`,
		"a typed `| json` was replaced by the compact line")
}
