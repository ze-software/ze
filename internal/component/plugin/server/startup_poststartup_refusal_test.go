// Design: docs/architecture/api/process-protocol.md -- post-startup refusal
// Related: startup.go -- signalStartupComplete, WaitForStartupComplete

package server

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin"
)

// errPostStartupRefusal stands for the bgp plugin's refusal of a config whose
// filter list names a required filter insertion.
var errPostStartupRefusal = errors.New("peer peer1: the import filter list names bgp-role:otc-ingress")

// TestPostStartupRefusalIsTheStartupError checks that a refusal from the
// reactor's post-startup callback reaches WaitForStartupComplete, which
// cmd/ze/hub exits on. Method: a Coordinator whose OnPostStartup callback
// refuses is the server's reactor; signalStartupComplete runs, and
// WaitForStartupComplete must answer that refusal at once. Dropping the
// callback's error (as the daemon once did, leaving it running with no peer
// started) makes it answer nil.
func TestPostStartupRefusalIsTheStartupError(t *testing.T) {
	coord := plugin.NewCoordinator(map[string]any{})
	called := false
	coord.OnPostStartup(func() error {
		called = true
		return errPostStartupRefusal
	})
	s, err := NewServer(&ServerConfig{}, coord)
	require.NoError(t, err)

	s.signalStartupComplete()

	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	got := s.WaitForStartupComplete(ctx)
	assert.True(t, called, "the post-startup callback must run")
	require.ErrorIs(t, got, errPostStartupRefusal, "the callback's refusal must be the startup error")
}

// TestPostStartupRefusalKeepsEarlierStartupError checks that a plugin phase's
// failure stays the startup error even when a refusing post-startup callback
// is registered: signalStartupComplete skips the callback and publishes the
// earlier phase failure.
func TestPostStartupRefusalKeepsEarlierStartupError(t *testing.T) {
	coord := plugin.NewCoordinator(map[string]any{})
	coord.OnPostStartup(func() error { return errPostStartupRefusal })
	s, err := NewServer(&ServerConfig{}, coord)
	require.NoError(t, err)
	phaseErr := errors.New("config-path plugin startup failed")
	s.startupErr = phaseErr

	s.signalStartupComplete()

	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	got := s.WaitForStartupComplete(ctx)
	require.ErrorIs(t, got, phaseErr)
	assert.NotErrorIs(t, got, errPostStartupRefusal)
}

// TestStartupFailureSkipsReactorAndPostStartup proves that once a startup
// refusal is recorded (for example a FatalOnConfigError Stage 2 refusal),
// signalStartupComplete does not invoke the reactor's OnPostStartup callback
// or start the post-startup plugin fan-out, while still settling the boot
// refusal record and publishing the recorded error on WaitForStartupComplete.
//
// VALIDATES: signalStartupComplete returns before verifyAdvertisedClaims,
// SignalPluginStartupComplete, and sendPostStartupToAll when startupErr is set.
// PREVENTS: a daemon that already recorded a fatal startup failure starting
// BGP peers ("bgp peers started") or fanning out OnAllPluginsReady before
// exiting on WaitForStartupComplete.
// MUTATION: removing the startupFailed guard in signalStartupComplete runs
// OnPostStartup (turning called true) and initiates the post-startup fan-out.
func TestStartupFailureSkipsReactorAndPostStartup(t *testing.T) {
	useLastStopStore(t)
	coord := plugin.NewCoordinator(map[string]any{})
	called := false
	coord.OnPostStartup(func() error {
		called = true
		return nil
	})
	s, err := NewServer(&ServerConfig{}, coord)
	require.NoError(t, err)
	phaseErr := errors.New("bgp-llnh: link-local next-hop requires an IPv6 link-local address")
	s.recordStartupFailure(phaseErr)

	s.signalStartupComplete()

	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	got := s.WaitForStartupComplete(ctx)
	require.ErrorIs(t, got, phaseErr, "WaitForStartupComplete must publish the recorded refusal")
	assert.False(t, called, "OnPostStartup / SignalPluginStartupComplete must not run after a startup refusal")
	assert.False(t, s.postStartupStarted.Load(), "post-startup fan-out must not start after a startup refusal")

	record, found, err := ReadLastStop()
	require.NoError(t, err)
	require.True(t, found, "finishStartupCompletion must still settle the boot refusal record")
	require.Len(t, record.Entries, 1)
	assert.Equal(t, LastStopBootRefused, record.Entries[0].Reason)
	assert.Equal(t, phaseErr.Error(), record.Entries[0].Detail)
}
