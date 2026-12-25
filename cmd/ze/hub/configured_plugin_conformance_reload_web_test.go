// Design: docs/plugin-development/testing.md -- accepted reload authority after a refused listener migration.
// Related: configured_plugin_conformance_lifecycle_test.go -- the configured conformance fixture.
//
//go:build ze_web

package hub

// This file is the ze_web home of
// TestConfiguredPluginConformanceRejectedReloadRetainsAcceptedTarget: its
// candidate writes `environment { web }`, which only ze_web's schema holds, so
// an untagged build would refuse the candidate before the reload runs.

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	zeconfig "github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/storage"
)

type configuredConformanceRejectListener struct{ calls int }

func (*configuredConformanceRejectListener) Addresses() endpointList {
	return defaultEndpoints([]string{"127.0.0.1:3443"})
}
func (l *configuredConformanceRejectListener) Reconfigure(context.Context, endpointList) error {
	l.calls++
	return assert.AnError
}

// TestConfiguredPluginConformanceRejectedReloadRetainsAcceptedTarget fails
// listener migration after candidate application/provider refresh, then checks
// actual source/provider rollback and the old target's unchanged authority.
func TestConfiguredPluginConformanceRejectedReloadRetainsAcceptedTarget(t *testing.T) {
	f := newConfiguredConformanceFixture(t)
	f.requireAccepted(t)
	before, err := storage.ReadActiveConfig(f.store, f.path)
	require.NoError(t, err)
	priorProvider, err := snapshotProvider(f.provider)
	require.NoError(t, err)
	candidate := configuredConformanceConfig("accepted", "candidate-only") +
		"environment { web { enabled true; server main { ip 127.0.0.1; port 3444; } } }\n"
	parsed, err := zeconfig.ReadConfig(candidate, f.path, nil)
	require.NoError(t, err)
	_, err = storage.WriteCandidateVersion(f.store, f.path, []byte(candidate), time.Now())
	require.NoError(t, err)
	// As in the initial fixture, the domain diff is empty, but the complete
	// reload still refreshes the provider before the injected listener failure.
	f.coordinator.SetConfigTree(parsed.Tree.ToRunningMap())
	load := func() (map[string]any, *zeconfig.Tree, reloadSelection, error) {
		return parsed.Tree.ToRunningMap(), parsed.Tree, nil, nil
	}
	listener := &configuredConformanceRejectListener{}
	migrator := newListenerMigrator()
	migrator.web = listener
	err = doReload(f.server, f.provider, f.store, f.path, load, migrator)
	require.ErrorIs(t, err, assert.AnError)
	require.Equal(t, 1, listener.calls, "the rejection must reach the late listener step")
	active, err := storage.ReadActiveConfig(f.store, f.path)
	require.NoError(t, err)
	require.Equal(t, before, active, "a refused reload must retain its accepted source")
	afterProvider, err := snapshotProvider(f.provider)
	require.NoError(t, err)
	require.Equal(t, priorProvider, afterProvider, "candidate provider state must be rolled back")
	_, _, present, err := storage.ReadCandidateConfig(f.store, f.path)
	require.NoError(t, err)
	require.False(t, present, "the rejected candidate must not stay staged")
	f.requireAccepted(t)
	response, err := f.request(t.Context(), "conformance-admin", "candidate-only")
	require.Error(t, err)
	require.NotNil(t, response)
	assert.NotContains(t, err.Error(), "unknown command")
	assert.Nil(t, response.Data)
	f.requireStarts(t, "")
}
