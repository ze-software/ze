// Design: docs/architecture/plugin/plugin-system.md -- whether the configuration asks for a component

package runningconfig

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/metrics"
)

// treeServer publishes the coordinator the daemon keeps its configuration in.
type treeServer struct {
	registry.PluginServerAccessor
	coordinator *plugin.Coordinator
}

func (s treeServer) ReactorAny() any                   { return s.coordinator }
func (treeServer) SetMetricsRegistry(metrics.Registry) {}

// publish makes tree the running configuration for one test.
func publish(t *testing.T, tree map[string]any) *plugin.Coordinator {
	t.Helper()
	previous := registry.GetPluginServer()
	coordinator := plugin.NewCoordinator(tree)
	registry.SetPluginServer(treeServer{coordinator: coordinator})
	ClearStartOmission()
	t.Cleanup(func() {
		registry.SetPluginServer(previous)
		ClearStartOmission()
	})
	return coordinator
}

func wantsProbe(tree map[string]any) bool {
	_, ok := tree["probe"]
	return ok
}

func withProbe() map[string]any {
	return map[string]any{"probe": map[string]any{"enabled": "true"}}
}

// VALIDATES: Asks reads the configuration in force, so an accepted reload
// changes its answer in both directions.
// PREVENTS: a health row that needs a restart to come or to go.
// MUTATION: judging a tree kept from the first call turns this red.
func TestAsksFollowsTheRunningConfiguration(t *testing.T) {
	coordinator := publish(t, map[string]any{})
	require.False(t, Asks(wantsProbe), "nothing asks for the component")

	coordinator.SetConfigTree(withProbe())
	require.True(t, Asks(wantsProbe), "a reload added it")

	coordinator.SetConfigTree(map[string]any{})
	require.False(t, Asks(wantsProbe), "a reload removed it")
}

// VALIDATES: a component that the start left out still counts as asked for,
// until the omission is cleared, and one that nobody wrote does not.
// PREVENTS: a refused service block hiding the row that reports its service.
// MUTATION: returning false after the running tree refuses turns this red.
func TestAsksKeepsWhatTheStartLeftOut(t *testing.T) {
	publish(t, map[string]any{})

	RecordStartOmission(withProbe())
	require.True(t, Asks(wantsProbe), "the operator wrote it and it does not run")
	require.False(t, Asks(func(tree map[string]any) bool {
		_, ok := tree["other"]
		return ok
	}), "an omission says nothing about a component nobody wrote")

	ClearStartOmission()
	require.False(t, Asks(wantsProbe), "a cleared omission no longer counts")
}

// VALIDATES: an answer that nobody can give is true: no server, a server with
// no configuration, and a written configuration that could not be read.
// PREVENTS: a failure hidden because its configuration could not be judged.
// MUTATION: answering false for a nil running tree, or for a nil written one,
// turns this red.
func TestAsksKeepsTheRowWhenItCannotTell(t *testing.T) {
	publish(t, map[string]any{})
	RecordStartOmission(nil)
	require.True(t, Asks(wantsProbe), "the written configuration could not be read again")

	publish(t, nil)
	require.True(t, Asks(wantsProbe), "the server holds no configuration")

	registry.SetPluginServer(nil)
	require.True(t, Asks(wantsProbe), "no server is published")
}
