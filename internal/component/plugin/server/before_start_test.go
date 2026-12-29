// Design: docs/architecture/hub-architecture.md -- the work a plugin does before the first plugin phase
// Related: before_start.go -- runBeforeStart

package server

import (
	"errors"
	"io/fs"
	"net"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/statestore"
)

// orderSpawner records each phase it is asked to start, then refuses it.
type orderSpawner struct {
	refusingPhaseSpawner
	steps *[]string
}

func (s *orderSpawner) SpawnMore(configs []plugin.PluginConfig) error {
	*s.steps = append(*s.steps, "phase")
	return s.refusingPhaseSpawner.SpawnMore(configs)
}

// treeReactor is a reactor that holds a lowered configuration.
type treeReactor struct {
	mockReactor
	tree map[string]any
}

func (r *treeReactor) GetConfigTree() map[string]any { return r.tree }

// namedStore is an empty store that keeps nothing. The server reads and writes
// its last-stop record through it when a start fails.
type namedStore struct{ statestore.Storage }

func (*namedStore) ReadKey(string) ([]byte, error) { return nil, fs.ErrNotExist }
func (*namedStore) WriteKey(string, []byte) error  { return nil }

// registerBeforeStart puts one plugin with hook in the registry.
func registerBeforeStart(t *testing.T, name string, stage registry.ApplyStage, hook func(registry.BeforeStartInput) func()) {
	t.Helper()
	require.NoError(t, registry.Register(registry.Registration{
		Name:        name,
		Description: "test plugin that works before the first plugin phase",
		RunEngine:   func(net.Conn) int { return 0 },
		CLIHandler:  func([]string) int { return 0 },
		ApplyStage:  stage,
		BeforeStart: hook,
	}))
}

// newBeforeStartServer answers a server over an emptied registry whose first
// plugin phase is refused with cause.
func newBeforeStartServer(t *testing.T, cause error, steps *[]string, tree map[string]any, plugins ...plugin.PluginConfig) *Server {
	t.Helper()
	snapshot := registry.Snapshot()
	registry.Reset()
	t.Cleanup(func() { registry.Restore(snapshot) })
	s, err := NewServer(&ServerConfig{ConfigNeedHolds: holdsForEmptyConfig, Plugins: plugins}, &treeReactor{tree: tree})
	require.NoError(t, err)
	t.Cleanup(s.Stop)
	s.SetProcessSpawner(&orderSpawner{
		pm: process.NewProcessManager(nil), cause: cause,
		steps: steps,
	})
	return s
}

// VALIDATES: Registration.BeforeStart: the server calls the hook of each
// registration the startup set selects, once, in plugin-name order, before the
// first plugin phase, with the lowered configuration, the store and the bus; and
// the function a hook returns runs once, when the server stops.
// PREVENTS: the system RIB starting before BGP restored the routes of the
// previous run, a hook of a plugin nobody selected, and work a hook started that
// outlives the server because a phase after it failed.
//
// Method: hook-b is an interface-stage plugin written under two endpoint names,
// so the first phase is its phase, and hook-a belongs to a later one. The
// spawner refuses the first phase, so the start fails after the hooks ran.
func TestBeforeStartRunsBeforeFirstPhase(t *testing.T) {
	cause := errors.New("the first phase is refused")
	tree := map[string]any{"bgp": map[string]any{"router-id": "192.0.2.1"}}
	var steps []string
	var inputs []registry.BeforeStartInput
	s := newBeforeStartServer(t, cause, &steps, tree,
		plugin.PluginConfig{Name: "first-name", Internal: true, Run: "hook-b"},
		plugin.PluginConfig{Name: "second-name", Internal: true, Run: "hook-b"},
		plugin.PluginConfig{Name: "plain", Internal: true, Run: "plain"},
		plugin.PluginConfig{Name: "hook-a", Internal: true, Run: "hook-a"},
	)
	previous := statestore.Store()
	store := &namedStore{}
	statestore.SetStore(store)
	t.Cleanup(func() { statestore.SetStore(previous) })

	registerBeforeStart(t, "hook-b", registry.ApplyStageInterface, func(input registry.BeforeStartInput) func() {
		steps = append(steps, "hook-b")
		inputs = append(inputs, input)
		return func() { steps = append(steps, "stop-b") }
	})
	registerBeforeStart(t, "hook-a", registry.ApplyStageDefault, func(input registry.BeforeStartInput) func() {
		steps = append(steps, "hook-a")
		inputs = append(inputs, input)
		return nil
	})
	registerBeforeStart(t, "plain", registry.ApplyStageDefault, nil)
	registerBeforeStart(t, "unselected", registry.ApplyStageDefault, func(registry.BeforeStartInput) func() {
		steps = append(steps, "unselected")
		return nil
	})

	require.NoError(t, s.StartWithContext(t.Context()))
	require.ErrorIs(t, s.WaitForStartupComplete(t.Context()), cause)
	assert.Equal(t, []string{"hook-a", "hook-b", "phase"}, steps)
	require.Len(t, inputs, 2)
	for i := range inputs {
		assert.Equal(t, tree, inputs[i].Config)
		assert.Same(t, store, inputs[i].Store)
		assert.Same(t, s, inputs[i].EventBus)
	}

	s.Stop()
	s.Stop()
	assert.Equal(t, []string{"hook-a", "hook-b", "phase", "stop-b"}, steps, "the stop function runs once, though the start failed")
}

// VALIDATES: a server that stops while a hook runs ends that hook's work itself
// and calls no further hook.
// PREVENTS: a timer a hook started that nothing stops, because the server
// refused its stop function once Stop had begun.
//
// Method: the first hook stops the server before it returns.
func TestBeforeStartEndsWorkOfAStoppingServer(t *testing.T) {
	var steps []string
	s := newBeforeStartServer(t, errors.New("no phase runs"), &steps, nil,
		plugin.PluginConfig{Name: "hook-a", Internal: true, Run: "hook-a"},
		plugin.PluginConfig{Name: "hook-b", Internal: true, Run: "hook-b"},
	)
	registerBeforeStart(t, "hook-a", registry.ApplyStageDefault, func(registry.BeforeStartInput) func() {
		s.Stop()
		steps = append(steps, "hook-a")
		return func() { steps = append(steps, "stop-a") }
	})
	registerBeforeStart(t, "hook-b", registry.ApplyStageDefault, func(registry.BeforeStartInput) func() {
		steps = append(steps, "hook-b")
		return nil
	})

	s.runBeforeStart(s.config.Plugins)
	assert.Equal(t, []string{"hook-a", "stop-a"}, steps)
}
