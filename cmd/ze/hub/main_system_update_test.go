// Design: docs/architecture/hub-architecture.md -- hub forwards active config authority to update backend

package hub

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/component/config/system"
	"github.com/ze-software/ze/internal/component/host"
	"github.com/ze-software/ze/pkg/zefs"
)

type captureUpdateBackend struct{}

func (captureUpdateBackend) Name() system.BackendName { return system.BackendZeSelfUpdate }
func (captureUpdateBackend) Start(context.Context)    {}
func (captureUpdateBackend) Stop()                    {}
func (captureUpdateBackend) Status() system.ExtendedUpdateStatus {
	return system.ExtendedUpdateStatus{Backend: system.BackendZeSelfUpdate, StatusText: "ok"}
}
func (captureUpdateBackend) Check(context.Context) (system.ExtendedUpdateStatus, error) {
	return system.ExtendedUpdateStatus{}, nil
}
func (captureUpdateBackend) Download(context.Context) (system.FirmwareResult, error) {
	return system.FirmwareResult{}, nil
}
func (captureUpdateBackend) Apply(context.Context) (system.FirmwareResult, error) {
	return system.FirmwareResult{}, nil
}
func (captureUpdateBackend) Restart() (system.FirmwareResult, error) {
	return system.FirmwareResult{}, nil
}
func (captureUpdateBackend) Rollback() (system.FirmwareResult, error) {
	return system.FirmwareResult{}, nil
}
func (captureUpdateBackend) History() []system.UpdateEvent { return nil }

// VALIDATES: hub startBackend forwards ConfigFilePath, ReadConfigBytes,
// ConfigDir, and CLIPlugins from setUpdateConfigAuthority to the update
// backend factory.
// PREVENTS: self-update staging with no active configuration authority or
// missing --plugin flags.
func TestStartBackendPassesConfigAuthority(t *testing.T) {
	prevFactory := newUpdateBackend
	prevDetect := detectPlatform
	hubUpdateConfigMu.RLock()
	prevAuthority := hubUpdateConfigAuthority
	hubUpdateConfigMu.RUnlock()
	t.Cleanup(func() {
		newUpdateBackend = prevFactory
		detectPlatform = prevDetect
		hubUpdateConfigMu.Lock()
		hubUpdateConfigAuthority = prevAuthority
		hubUpdateConfigMu.Unlock()
		system.SetActiveBackend(nil)
	})

	detectPlatform = func() (*host.PlatformInfo, error) {
		return &host.PlatformInfo{Type: host.PlatformPlainLinux}, nil
	}

	var gotOpts system.BackendOptions
	newUpdateBackend = func(_ host.PlatformType, _ system.UpdateCheckConfig, opts system.BackendOptions) (system.UpdateBackend, error) {
		gotOpts = opts
		return captureUpdateBackend{}, nil
	}

	cfg := system.UpdateCheckConfig{
		URL:      "http://localhost/version.json",
		Interval: 60,
	}

	t.Run("explicit_file", func(t *testing.T) {
		raw := newTestStore(t)
		filePath := "/etc/ze/router.conf"
		configDir := "/etc/ze"
		cliPlugins := []string{"ze.flowspec-firewall", "acme"}
		bound := storage.BindConfigSource(raw, filePath, storage.ConfigSourceFile)

		setUpdateConfigAuthority(bound, filePath, configDir, cliPlugins)
		cliPlugins[0] = "mutated"

		backend := startBackend(cfg, "started")
		require.NotNil(t, backend)
		assert.Equal(t, filePath, gotOpts.ConfigFilePath)
		assert.Nil(t, gotOpts.ReadConfigBytes)
		assert.Equal(t, configDir, gotOpts.ConfigDir)
		assert.Equal(t, []string{"ze.flowspec-firewall", "acme"}, gotOpts.CLIPlugins)
	})

	t.Run("stored_config_reads_authority", func(t *testing.T) {
		dir := t.TempDir()
		raw := newTestStore(t, dir)
		configPath := "router.conf"
		authorityText := []byte("system {\n  hostname \"trial\";\n}\n")
		runningText := []byte("system {\n  hostname \"earlier\";\n}\n")
		stamp := mustParseReloadStamp(t, "20260617-120000.000")
		require.NoError(t, raw.WriteVersion(configPath, authorityText, stamp))
		setConfigPointer(t, raw, configPath, zefs.KeyConfigActive, "20260617-120000.000")

		bound := storage.BindConfigSource(raw, configPath, storage.ConfigSourceStored)
		require.NoError(t, storage.SetRescueRunning(bound, configPath, runningText, stamp))
		t.Cleanup(func() { storage.ClearRescueRunning(bound) })

		setUpdateConfigAuthority(bound, configPath, dir, []string{"ze.rpki"})
		backend := startBackend(cfg, "started")
		require.NotNil(t, backend)
		assert.Empty(t, gotOpts.ConfigFilePath)
		require.NotNil(t, gotOpts.ReadConfigBytes)
		assert.Equal(t, dir, gotOpts.ConfigDir)
		assert.Equal(t, []string{"ze.rpki"}, gotOpts.CLIPlugins)

		data, err := gotOpts.ReadConfigBytes()
		require.NoError(t, err)
		assert.Equal(t, authorityText, data, "ReadConfigBytes must read authoritative stored config, not rescue overlay")
	})
}
