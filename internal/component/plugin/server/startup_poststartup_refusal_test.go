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

// errPostStartupRefusal stands for a reactor startup-complete refusal.
var errPostStartupRefusal = errors.New("peer peer1: the import filter list names bgp-role:otc-ingress")

type startupCompleteRefusalReactor struct {
	*plugin.Coordinator
	onComplete func() error
}

func (r *startupCompleteRefusalReactor) SignalPluginStartupComplete() error {
	if err := r.Coordinator.SignalPluginStartupComplete(); err != nil {
		return err
	}
	if r.onComplete != nil {
		return r.onComplete()
	}
	return nil
}

// TestPostStartupRefusalIsTheStartupError checks that a refusal from the
// reactor's startup-complete callback reaches WaitForStartupComplete, which
// cmd/ze/hub exits on.
func TestPostStartupRefusalIsTheStartupError(t *testing.T) {
	called := false
	reactor := &startupCompleteRefusalReactor{
		Coordinator: plugin.NewCoordinator(map[string]any{}),
		onComplete: func() error {
			called = true
			return errPostStartupRefusal
		},
	}
	s, err := NewServer(&ServerConfig{}, reactor)
	require.NoError(t, err)

	s.signalStartupComplete()

	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	got := s.WaitForStartupComplete(ctx)
	assert.True(t, called, "the reactor startup-complete callback must run")
	require.ErrorIs(t, got, errPostStartupRefusal, "the callback's refusal must be the startup error")
}

// TestPostStartupRefusalKeepsEarlierStartupError checks that a plugin phase's
// failure stays the startup error even when a refusing reactor callback
// is registered: signalStartupComplete skips the callback and publishes the
// earlier phase failure.
func TestPostStartupRefusalKeepsEarlierStartupError(t *testing.T) {
	reactor := &startupCompleteRefusalReactor{
		Coordinator: plugin.NewCoordinator(map[string]any{}),
		onComplete:  func() error { return errPostStartupRefusal },
	}
	s, err := NewServer(&ServerConfig{}, reactor)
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
// signalStartupComplete does not invoke the reactor's SignalPluginStartupComplete
// or start routing activation or the post-startup plugin fan-out, while still
// settling the boot refusal record and publishing the recorded error on
// WaitForStartupComplete.
func TestStartupFailureSkipsReactorAndPostStartup(t *testing.T) {
	useLastStopStore(t)
	called := false
	reactor := &startupCompleteRefusalReactor{
		Coordinator: plugin.NewCoordinator(map[string]any{}),
		onComplete: func() error {
			called = true
			return nil
		},
	}
	s, err := NewServer(&ServerConfig{}, reactor)
	require.NoError(t, err)
	phaseErr := errors.New("bgp-llnh: link-local next-hop requires an IPv6 link-local address")
	s.recordStartupFailure(phaseErr)

	s.signalStartupComplete()

	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	got := s.WaitForStartupComplete(ctx)
	require.ErrorIs(t, got, phaseErr, "WaitForStartupComplete must publish the recorded refusal")
	assert.False(t, called, "SignalPluginStartupComplete must not run after a startup refusal")
	assert.False(t, s.routingActivationStarted.Load(), "routing activation must not start after a startup refusal")
	assert.False(t, s.postStartupStarted.Load(), "post-startup fan-out must not start after a startup refusal")

	record, found, err := ReadLastStop()
	require.NoError(t, err)
	require.True(t, found, "finishStartupCompletion must still settle the boot refusal record")
	require.Len(t, record.Entries, 1)
	assert.Equal(t, LastStopBootRefused, record.Entries[0].Reason)
	assert.Equal(t, phaseErr.Error(), record.Entries[0].Detail)
}
