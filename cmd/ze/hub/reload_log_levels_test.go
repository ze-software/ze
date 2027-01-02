// Design: docs/guide/logging.md -- a commit's log levels are in force once it is accepted
// Related: main_reload.go -- runReloadContext, which publishes them

package hub

import (
	"errors"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	zeconfig "github.com/ze-software/ze/internal/component/config"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/slogutil"
)

const reloadDebugLevel = `system {
	host reload-valid-host;
	log {
		level debug;
		stdout { enabled true; }
	}
}
`

// refusingReloadReactor refuses a candidate at verify, after the hub loaded it.
type refusingReloadReactor struct {
	*reloadTestReactor
	refusal error
}

func (r *refusingReloadReactor) VerifyConfig(map[string]any) error { return r.refusal }

// VALIDATES: a reload refused after its configuration was loaded leaves the log
// level as it was. The same configuration, once accepted, puts its level in
// force, and a later one without the level returns it to the default. The log
// outputs stay as the start opened them throughout.
// PREVENTS: a commit whose level waits for a restart, and a refused commit that
// leaves its level behind.
//
// Method: publish a configuration as a start does, then reload through the
// daemon's own loader and reload driver (reloadThroughDisk).
func TestReloadPutsLevelsInForceOnlyOnceAccepted(t *testing.T) {
	const subsystem = "reload.levels.test"
	isolateBaseLogLevel(t)
	t.Setenv("ze.log.relay", "")
	t.Setenv("ze.log.syslog.facility", "")
	env.ResetCache()
	slogutil.ResetSystemLogConfig()
	t.Cleanup(slogutil.ResetSystemLogConfig)

	boot, err := zeconfig.ReadConfig(reloadValidHost, "router.conf", nil)
	require.NoError(t, err)
	zeconfig.PublishEnvironment(boot.Tree)
	slogutil.Logger(subsystem)
	require.Equal(t, "warn", slogutil.EffectiveLevel(subsystem))

	reactor := &refusingReloadReactor{
		reloadTestReactor: &reloadTestReactor{tree: map[string]any{}},
		refusal:           errors.New("peer refused"),
	}
	server, err := pluginserver.NewServer(&pluginserver.ServerConfig{}, reactor)
	require.NoError(t, err)
	require.NoError(t, server.Start())
	t.Cleanup(func() { server.Stop() })
	configPath := filepath.Join(t.TempDir(), "router.conf")
	store := newTestFileStore(t, configPath)

	require.ErrorContains(t, reloadThroughDisk(t, server, store, configPath, reloadDebugLevel), "peer refused")
	assert.Equal(t, "warn", slogutil.EffectiveLevel(subsystem), "a refused reload left its level behind")

	reactor.refusal = nil
	require.NoError(t, reloadThroughDisk(t, server, store, configPath, reloadDebugLevel))
	assert.Equal(t, "debug", slogutil.EffectiveLevel(subsystem))
	assert.False(t, slogutil.ActiveSystemLogConfig().Stdout.Enabled, "a reload changed a log output")

	require.NoError(t, reloadThroughDisk(t, server, store, configPath, reloadValidHost))
	assert.Equal(t, "warn", slogutil.EffectiveLevel(subsystem), "a deleted level must return to the default")
}
