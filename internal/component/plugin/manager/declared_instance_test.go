package plugin

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	parent "github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/core/instancekey"
	"github.com/ze-software/ze/internal/core/instancekey/keytest"
	"github.com/ze-software/ze/pkg/ze"
)

// TestFailedCopyLeavesTheDefaultCopy: two copies of one plugin name are held
// before the full parse, one in the default network instance and one in red,
// and the copy in red sends no declaration. Method: a manager given the
// process manager and the record StartDeclared would have made, with processes
// that were never started, so nothing is forked. No config starts a copy in a
// named instance yet, so the keys are written by the test.
//
// VALIDATES: FailDeclared on the key of red stops and removes the process of
// red and keeps its reason under that key alone. The default copy keeps its
// process, its held record and its running state, has no stop record, and is
// then taken by the phase that names it with nothing forked.
// PREVENTS: a failure in one network instance that stops, or refuses the
// startup phase of, the same plugin in another.
func TestFailedCopyLeavesTheDefaultCopy(t *testing.T) {
	const name = "test-held-copy"
	inDefault := keytest.Default(name)
	inRed := keytest.Named("red", name)
	cfg := parent.PluginConfig{Name: name, Run: "test-held-copy-plugin"}

	pm := process.NewProcessManager(nil)
	defaultProc := process.NewProcess(cfg)
	require.NoError(t, pm.Add(inDefault, defaultProc))
	require.NoError(t, pm.Add(inRed, process.NewProcess(cfg)))
	manager := startedManagerHolding(t, map[instancekey.Key]error{inDefault: nil, inRed: nil})
	manager.procManager = pm
	manager.plugins[name] = &pluginState{config: ze.PluginConfig{Name: name}, running: true}
	cause := errors.New("the copy in red sent no declaration")

	manager.FailDeclared(context.Background(), inRed, cause)

	// MUTATION: in stopHeldLocked, remove proc.Key() in place of key. A process
	// answers the key of the default instance, so the default copy is removed
	// and the stopped copy in red stays: the next two assertions fail.
	assert.Nil(t, pm.Get(inRed), "the failed copy is removed")
	assert.Same(t, defaultProc, pm.Get(inDefault), "the default copy keeps its process")
	assert.Equal(t, map[instancekey.Key]error{inDefault: nil, inRed: cause}, manager.declared,
		"the reason is kept for the failed copy alone")
	_, down := pm.StopOf(inDefault)
	assert.False(t, down, "the default copy is not recorded down")
	// MUTATION: in stopHeldLocked, drop the IsDefault condition, and the
	// default copy is listed as not running.
	listed, found := manager.Plugin(name)
	require.True(t, found)
	assert.True(t, listed.Running, "the default copy is still listed as running")

	require.NoError(t, manager.SpawnMore([]parent.PluginConfig{cfg}), "the phase of the default copy is not refused")
	assert.Same(t, defaultProc, pm.Get(inDefault), "the held process was taken and nothing was forked")
	assert.Equal(t, map[instancekey.Key]error{inRed: cause}, manager.declared, "only the record of the default copy is spent")
}

// TestDropDeclaredKeepsTheOtherCopy: two copies of one plugin name are held
// before the full parse, and the full config names only the default one. Method
// as in TestFailedCopyLeavesTheDefaultCopy.
//
// VALIDATES: DropDeclaredExcept stops and forgets the copy in red, and the
// default copy keeps its process, its held record and its running state.
// PREVENTS: a held copy that nothing starts again and that waits on its Stage 1
// answer for the life of the daemon, because another instance keeps its name.
func TestDropDeclaredKeepsTheOtherCopy(t *testing.T) {
	const name = "test-dropped-copy"
	inDefault := keytest.Default(name)
	inRed := keytest.Named("red", name)
	cfg := parent.PluginConfig{Name: name, Run: "test-dropped-copy-plugin"}

	pm := process.NewProcessManager(nil)
	defaultProc := process.NewProcess(cfg)
	require.NoError(t, pm.Add(inDefault, defaultProc))
	require.NoError(t, pm.Add(inRed, process.NewProcess(cfg)))
	manager := startedManagerHolding(t, map[instancekey.Key]error{inDefault: nil, inRed: nil})
	manager.procManager = pm
	manager.plugins[name] = &pluginState{config: ze.PluginConfig{Name: name}, running: true}

	manager.DropDeclaredExcept(context.Background(), []instancekey.Key{inDefault})

	// MUTATION: compare the names of the keys in DropDeclaredExcept, and the
	// copy in red stays: the next two assertions fail.
	assert.Nil(t, pm.Get(inRed), "the copy the config does not name is stopped")
	assert.Equal(t, map[instancekey.Key]error{inDefault: nil}, manager.declared, "only the kept copy is still held")
	assert.Same(t, defaultProc, pm.Get(inDefault), "the kept copy keeps its process")
	listed, found := manager.Plugin(name)
	require.True(t, found)
	assert.True(t, listed.Running, "the kept copy is still listed as running")
}
