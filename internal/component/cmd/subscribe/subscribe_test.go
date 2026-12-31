package subscribe

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/component/plugin/process"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
)

// newTestContext creates a CommandContext with a Server (including SubscriptionManager)
// and an optional Process. Pass nil proc for tests that need no process context.
func newTestContext(proc *process.Process) *plugindispatch.CommandContext {
	server, _ := pluginserver.NewServer(&pluginserver.ServerConfig{}, nil)
	return &plugindispatch.CommandContext{
		Server:  server,
		Process: proc,
	}
}

func testSubscriptions(ctx *plugindispatch.CommandContext) *pluginserver.SubscriptionManager {
	if ctx == nil {
		return nil
	}
	srv, ok := ctx.Server.(*pluginserver.Server)
	if !ok || srv == nil {
		return nil
	}
	return srv.Subscriptions()
}

// validSubscribeArgs returns args that ParseSubscription accepts.
func validSubscribeArgs() []string {
	return []string{"bgp", "event", "update"}
}

// =============================================================================
// Subscribe Handler Tests
// =============================================================================

// TestSubscribeInvalidArgs verifies handleSubscribe rejects invalid arguments.
//
// VALIDATES: Bad args are refused: by the command model when the leaves it
// declares cannot hold them (no event, a keyword with no value, a direction
// outside its enumeration), and otherwise by the handler with an error
// response with StatusError.
// PREVENTS: Malformed subscribe commands accepted silently.
func TestSubscribeInvalidArgs(t *testing.T) {
	tests := []struct {
		name         string
		args         []string
		modelRefuses bool
	}{
		{"empty", nil, true},
		{"missing_event_keyword", []string{"bgp", "update"}, true},
		{"invalid_namespace", []string{"bmp", "event", "update"}, false},
		{"missing_event_type", []string{"bgp", "event"}, true},
		{"invalid_event_type", []string{"bgp", "event", "unknown"}, false},
		{"invalid_direction", []string{"bgp", "event", "update", "direction", "inbound"}, true},
		{"no_namespace_without_peer", []string{"event", "update"}, false},
		{"peer_and_plugin", []string{"peer", "*", "plugin", "rib-cache", "bgp", "event", "update"}, false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assertSubscriptionRefused(t, cmdSubscribe, handleSubscribe, tt.args, tt.modelRefuses)
		})
	}
}

// TestSubscribeNoProcess verifies handleSubscribe fails when Process is nil.
//
// VALIDATES: Nil Process returns error with descriptive message.
// PREVENTS: Nil pointer dereference when no process context available.
func TestSubscribeNoProcess(t *testing.T) {
	ctx := newTestContext(nil)

	resp, err := handleSubscribe(ctx, boundArgs(t, cmdSubscribe, validSubscribeArgs()...))
	require.Error(t, err)
	require.NotNil(t, resp)
	assert.Equal(t, plugin.StatusError, resp.Status)
	assert.Equal(t, "subscribe requires a process context", resp.Error)
}

// TestSubscribeNoSubscriptionManager verifies handleSubscribe fails when Server is nil.
//
// VALIDATES: Nil Server (so Subscriptions() returns nil) returns error.
// PREVENTS: Nil pointer dereference on subscription manager access.
func TestSubscribeNoSubscriptionManager(t *testing.T) {
	ctx := &plugindispatch.CommandContext{
		Process: process.NewProcess(plugin.PluginConfig{Name: "test"}),
		// Server is nil, so Subscriptions() returns nil
	}

	resp, err := handleSubscribe(ctx, boundArgs(t, cmdSubscribe, validSubscribeArgs()...))
	require.Error(t, err)
	require.NotNil(t, resp)
	assert.Equal(t, plugin.StatusError, resp.Status)
	assert.Equal(t, "subscription manager not available", resp.Error)
}

// TestSubscribeSuccess verifies handleSubscribe succeeds with valid context.
//
// VALIDATES: Subscription is added and response contains correct data fields.
// PREVENTS: Successful subscribe returning wrong status or missing data.
func TestSubscribeSuccess(t *testing.T) {
	tests := []struct {
		name      string
		args      []string
		namespace string
		event     string
		direction string
	}{
		{
			name:      "bgp_update",
			args:      []string{"bgp", "event", "update"},
			namespace: "bgp",
			event:     "update",
			direction: "both",
		},
		{
			name:      "bgp_state_received",
			args:      []string{"bgp", "event", "state", "direction", "received"},
			namespace: "bgp",
			event:     "state",
			direction: "received",
		},
		{
			name:      "rib_cache",
			args:      []string{"bgp-rib", "event", "cache"},
			namespace: "bgp-rib",
			event:     "cache",
			direction: "both",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			proc := process.NewProcess(plugin.PluginConfig{Name: "test-plugin"})
			ctx := newTestContext(proc)

			resp, err := handleSubscribe(ctx, boundArgs(t, cmdSubscribe, tt.args...))
			require.NoError(t, err)
			require.NotNil(t, resp)
			assert.Equal(t, plugin.StatusDone, resp.Status)

			data, ok := resp.Data.(plugin.Map)
			require.True(t, ok, "response data should be map[string]any")
			assert.Equal(t, tt.namespace, data["namespace"])
			assert.Equal(t, tt.event, data["event"])
			assert.Equal(t, tt.direction, data["direction"])

			// Verify subscription was actually added to the manager.
			assert.Equal(t, 1, testSubscriptions(ctx).Count(proc))
		})
	}
}

// TestSubscriptionRefusedToAPersonsSession gives both commands from a plugin
// debug session, and then from a plugin Ze manages.
//
// VALIDATES: the session is told why and which command shows events, and holds no
// subscription. The managed plugin subscribes and unsubscribes.
// PREVENTS: a subscription that no event queue serves, which fails each emitter
// that waits for its receivers.
// MUTATION: drop RefuseOperatorSubscription from handleSubscribe, or from
// handleUnsubscribe.
func TestSubscriptionRefusedToAPersonsSession(t *testing.T) {
	cfg := plugin.PluginConfig{Name: "cli-debug-test"}
	person := process.NewOperatorProcess(cfg, process.Operator{Caller: plugin.CallerIdentity{Username: "noc"}})
	managed := process.NewProcess(cfg)
	for path, handler := range map[string]subscriptionHandler{cmdSubscribe: handleSubscribe, cmdUnsubscribe: handleUnsubscribe} {
		ctx := newTestContext(person)
		resp, err := handler(ctx, boundArgs(t, path, validSubscribeArgs()...))
		require.ErrorIs(t, err, plugindispatch.ErrUnauthorized, path)
		require.NotNil(t, resp, path)
		assert.Equal(t, plugin.StatusError, resp.Status, path)
		assert.Contains(t, resp.Error, `user "noc" may not subscribe to events in a plugin debug session`, path)
		assert.Contains(t, resp.Error, "\nfix: ze cli -c \"monitor event\"", path)
		assert.Zero(t, testSubscriptions(ctx).Count(person), path)

		resp, err = handler(newTestContext(managed), boundArgs(t, path, validSubscribeArgs()...))
		require.NoError(t, err, path)
		assert.Equal(t, plugin.StatusDone, resp.Status, path)
	}
}

// =============================================================================
// Unsubscribe Handler Tests
// =============================================================================

// TestUnsubscribeInvalidArgs verifies handleUnsubscribe rejects invalid arguments.
//
// VALIDATES: Bad args are refused by the command model or, when the model
// accepts them, by the handler with an error response with StatusError.
// PREVENTS: Malformed unsubscribe commands accepted silently.
func TestUnsubscribeInvalidArgs(t *testing.T) {
	tests := []struct {
		name         string
		args         []string
		modelRefuses bool
	}{
		{"empty", nil, true},
		{"missing_event_keyword", []string{"bgp", "update"}, true},
		{"invalid_namespace", []string{"bmp", "event", "update"}, false},
		{"missing_event_type", []string{"bgp", "event"}, true},
		{"invalid_event_type", []string{"bgp-rib", "event", "update"}, false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assertSubscriptionRefused(t, cmdUnsubscribe, handleUnsubscribe, tt.args, tt.modelRefuses)
		})
	}
}

// TestUnsubscribeNoProcess verifies handleUnsubscribe fails when Process is nil.
//
// VALIDATES: Nil Process returns error with descriptive message.
// PREVENTS: Nil pointer dereference when no process context available.
func TestUnsubscribeNoProcess(t *testing.T) {
	ctx := newTestContext(nil)

	resp, err := handleUnsubscribe(ctx, boundArgs(t, cmdUnsubscribe, validSubscribeArgs()...))
	require.Error(t, err)
	require.NotNil(t, resp)
	assert.Equal(t, plugin.StatusError, resp.Status)
	assert.Equal(t, "unsubscribe requires a process context", resp.Error)
}

// TestUnsubscribeSuccess verifies handleUnsubscribe succeeds after subscribing.
//
// VALIDATES: Subscribe then unsubscribe returns removed=true and correct data.
// PREVENTS: Unsubscribe failing to remove existing subscription.
func TestUnsubscribeSuccess(t *testing.T) {
	proc := process.NewProcess(plugin.PluginConfig{Name: "test-plugin"})
	ctx := newTestContext(proc)

	// Subscribe first.
	args := validSubscribeArgs()
	_, err := handleSubscribe(ctx, boundArgs(t, cmdSubscribe, args...))
	require.NoError(t, err)
	assert.Equal(t, 1, testSubscriptions(ctx).Count(proc))

	// Unsubscribe with same args.
	resp, err := handleUnsubscribe(ctx, boundArgs(t, cmdUnsubscribe, args...))
	require.NoError(t, err)
	require.NotNil(t, resp)
	assert.Equal(t, plugin.StatusDone, resp.Status)

	data, ok := resp.Data.(plugin.Map)
	require.True(t, ok, "response data should be map[string]any")
	assert.Equal(t, true, data["removed"])
	assert.Equal(t, "bgp", data["namespace"])
	assert.Equal(t, "update", data["event"])

	// Verify subscription was actually removed.
	assert.Equal(t, 0, testSubscriptions(ctx).Count(proc))
}

// TestUnsubscribeNotFound verifies handleUnsubscribe returns removed=false for missing subscription.
//
// VALIDATES: Unsubscribe without prior subscribe returns removed=false, not an error.
// PREVENTS: Unsubscribe of non-existent subscription causing error or panic.
func TestUnsubscribeNotFound(t *testing.T) {
	proc := process.NewProcess(plugin.PluginConfig{Name: "test-plugin"})
	ctx := newTestContext(proc)

	// Unsubscribe without subscribing first.
	resp, err := handleUnsubscribe(ctx, boundArgs(t, cmdUnsubscribe, validSubscribeArgs()...))
	require.NoError(t, err)
	require.NotNil(t, resp)
	assert.Equal(t, plugin.StatusDone, resp.Status)

	data, ok := resp.Data.(plugin.Map)
	require.True(t, ok, "response data should be map[string]any")
	assert.Equal(t, false, data["removed"])
	assert.Equal(t, "bgp", data["namespace"])
	assert.Equal(t, "update", data["event"])
}
