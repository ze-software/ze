// Design: docs/architecture/web-interface.md -- Graceful listener migration on config reload
// Related: listener_migrate.go -- buildChanges, migrateListeners, reloadSSHListener

package hub

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/authz"
	zeconfig "github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/vrfnet"
)

// VALIDATES: AC-24 -- for all eight services of listenerMigrator (web, lg, mcp,
// rest, grpc, ssh, gnmi, prometheus), removing one server entry closes that
// listener, setting enabled false or deleting the service block closes every
// listener of that service (logging and printing each closed listener without
// refusing a zero-listener service for missing login), re-enabling reopens on
// the same server handle, and a later migration failure rolls back the closed
// listeners.
// PREVENTS: removed or disabled management services staying open on stale
// sockets after a commit, or rollback failing to reopen closed listeners.
func TestCommitClosesRemovedListener(t *testing.T) {
	clearAllMgmtListenEnv(t)

	services := []struct {
		name      string
		blockPath string
		hasAuth   bool
		attach    func(*listenerMigrator, Reconfigurable)
	}{
		{svcWeb, blockPathWeb, true, func(m *listenerMigrator, r Reconfigurable) { m.web = r }},
		{svcLG, blockPathLG, false, func(m *listenerMigrator, r Reconfigurable) { m.lg = r }},
		{svcMCP, blockPathMCP, true, func(m *listenerMigrator, r Reconfigurable) { m.mcp = r }},
		{svcREST, blockPathREST, true, func(m *listenerMigrator, r Reconfigurable) { m.rest = r }},
		{svcGRPC, blockPathGRPC, true, func(m *listenerMigrator, r Reconfigurable) { m.grpc = r }},
		{svcSSH, blockPathSSH, false, func(m *listenerMigrator, r Reconfigurable) { m.setSSH(r) }},
		{svcGNMI, blockPathGNMI, true, func(m *listenerMigrator, r Reconfigurable) { m.setGNMIReconfigurable(r) }},
		{svcPrometheus, blockPathPrometheus, false, func(m *listenerMigrator, r Reconfigurable) { m.setPrometheus(r) }},
	}

	for _, svc := range services {
		t.Run(svc.name+"_entry_disable_absent_reenable", func(t *testing.T) {
			clearAllMgmtListenEnv(t)

			var logBuf bytes.Buffer
			var noticeBuf bytes.Buffer
			live := &recordingReconfigurable{addrs: []string{"127.0.0.1:19101", "127.0.0.1:19102"}}
			m := newListenerMigrator()
			m.logger = slog.New(slog.NewTextHandler(&logBuf, &slog.HandlerOptions{Level: slog.LevelInfo}))
			m.noticeOut = &noticeBuf
			svc.attach(m, live)
			// Mark unauthenticated where applicable so we also prove a closing
			// service with 0 listeners is never refused for missing login.
			if svc.hasAuth {
				m.markUnauthenticated(svc.name)
			}

			// 1. Removing one server entry closes only the removed listener.
			keepOne := makeServiceBlockTree(svc.blockPath, "true", []vrfnet.Endpoint{
				testEndpoint(t, "", "127.0.0.1:19101"),
			})
			// For unauthenticated non-web services, mark authenticated while open.
			if svc.hasAuth {
				m.markAuthenticated(svc.name)
			}
			_, err := m.reloadListeners(context.Background(), keepOne)
			require.NoError(t, err)
			assert.Equal(t, []string{"127.0.0.1:19101"}, live.addrs)
			assert.Contains(t, logBuf.String(), "closed listener")
			assert.Contains(t, logBuf.String(), "127.0.0.1:19102")
			assert.Contains(t, noticeBuf.String(), "closed "+svc.name+" listener 127.0.0.1:19102")

			// 2. Setting enabled false closes all listeners, even when unauthenticated.
			logBuf.Reset()
			noticeBuf.Reset()
			if svc.hasAuth {
				m.markUnauthenticated(svc.name)
			}
			disabled := makeServiceBlockTree(svc.blockPath, "false", []vrfnet.Endpoint{
				testEndpoint(t, "", "127.0.0.1:19101"),
			})
			_, err = m.reloadListeners(context.Background(), disabled)
			require.NoError(t, err)
			assert.Empty(t, live.addrs)
			assert.Contains(t, logBuf.String(), "127.0.0.1:19101")
			assert.Contains(t, noticeBuf.String(), "closed "+svc.name+" listener 127.0.0.1:19101")

			// 3. Re-enabling reopens on the same alive server handle.
			if svc.hasAuth {
				m.markAuthenticated(svc.name)
			}
			reenabled := makeServiceBlockTree(svc.blockPath, "true", []vrfnet.Endpoint{
				testEndpoint(t, "", "127.0.0.1:19103"),
			})
			_, err = m.reloadListeners(context.Background(), reenabled)
			require.NoError(t, err)
			assert.Equal(t, []string{"127.0.0.1:19103"}, live.addrs)

			// 4. Deleting the service block closes all listeners without missing-login refusal.
			logBuf.Reset()
			noticeBuf.Reset()
			if svc.hasAuth {
				m.markUnauthenticated(svc.name)
			}
			_, err = m.reloadListeners(context.Background(), zeconfig.NewTree())
			require.NoError(t, err)
			assert.Empty(t, live.addrs)
			assert.Contains(t, noticeBuf.String(), "closed "+svc.name+" listener 127.0.0.1:19103")
		})
	}

	t.Run("rollback_reopens_closed_listeners_on_failure", func(t *testing.T) {
		clearAllMgmtListenEnv(t)

		first := &recordingReconfigurable{addrs: []string{"127.0.0.1:19201"}}
		second := &recordingReconfigurable{
			addrs: []string{"127.0.0.1:19202"},
			fail:  errors.New("simulated bind error"),
		}
		m := newListenerMigrator()
		m.noticeOut = &bytes.Buffer{}
		m.web = first
		m.lg = second

		// Empty tree tries to close both web and lg; lg fails, so web must roll back.
		_, err := m.reloadListeners(context.Background(), zeconfig.NewTree())
		require.Error(t, err)
		assert.Equal(t, []string{"127.0.0.1:19201"}, first.addrs, "rolled-back service must reopen its closed listener")
		require.Len(t, first.calls, 2)
		assert.Empty(t, first.calls[0])
		assert.Equal(t, []string{"127.0.0.1:19201"}, first.calls[1])
	})

	t.Run("ssh_zone_boundary_close_and_rollback", func(t *testing.T) {
		clearAllMgmtListenEnv(t)

		var noticeBuf bytes.Buffer
		sshSrv := &recordingReconfigurable{addrs: []string{"127.0.0.1:2222"}}
		m := newListenerMigrator()
		m.noticeOut = &noticeBuf
		m.setSSH(sshSrv)

		undo, err := m.reloadSSHListener(context.Background(), zeconfig.NewTree())
		require.NoError(t, err)
		assert.Empty(t, sshSrv.addrs)
		assert.Contains(t, noticeBuf.String(), "closed ssh listener 127.0.0.1:2222")

		require.NoError(t, undo(context.Background()))
		assert.Equal(t, []string{"127.0.0.1:2222"}, sshSrv.addrs)
	})

	t.Run("mcp_enabled_false_closes_live_without_restart_refusal", func(t *testing.T) {
		clearAllMgmtListenEnv(t)

		tree := mcpSettingsTree("secret")
		mcp := tree.GetContainer("environment").GetContainer("mcp")
		mcp.Set("enabled", "true")
		mcp.Set("secret", "original-secret")
		boot, ok := zeconfig.ExtractMCPSettings(tree)
		require.True(t, ok)

		mcp.Set("enabled", "false")
		live := &recordingReconfigurable{addrs: []string{"127.0.0.1:18080"}}
		m := newListenerMigrator()
		m.noticeOut = &bytes.Buffer{}
		m.mcp = live
		m.markAuthenticated(svcMCP)
		registerMgmtAuthReloaders(m, &mgmtAuthInputs{
			mcpConfigBase:    boot,
			mcpEnabledAtBoot: true,
			mcpFollowsConfig: true,
			apiCandidateUsers: func() ([]authz.UserConfig, error) {
				return nil, nil
			},
		})

		_, err := m.reloadListeners(context.Background(), tree)
		require.NoError(t, err)
		assert.Empty(t, live.addrs)
	})

	t.Run("gnmi_enabled_false_closes_live_without_restart_refusal", func(t *testing.T) {
		clearAllMgmtListenEnv(t)

		tree := makeServiceBlockTree(blockPathGNMI, "true", []vrfnet.Endpoint{
			testEndpoint(t, "", "127.0.0.1:19339"),
		})
		gnmiNode := tree.GetContainer("environment").GetContainer("gnmi")
		gnmiNode.Set("auth-mode", "secret")
		gnmiNode.Set("secret", "original-secret")
		boot, ok := zeconfig.ExtractGNMIConfig(tree)
		require.True(t, ok)

		live := &recordingReconfigurable{addrs: []string{"127.0.0.1:19339"}}
		m := newListenerMigrator()
		m.noticeOut = &bytes.Buffer{}
		m.setGNMIReconfigurable(live)
		m.markAuthenticated(svcGNMI)
		m.setGNMIAuthBase(boot, true, true)

		// Toggling enabled to false succeeds live and closes every listener.
		gnmiNode.Set("enabled", "false")
		require.NoError(t, m.checkGNMIAuthReload(tree))
		_, err := m.reloadListeners(context.Background(), tree)
		require.NoError(t, err)
		assert.Empty(t, live.addrs)

		// Re-enabling reopens the listener on the same server handle.
		gnmiNode.Set("enabled", "true")
		require.NoError(t, m.checkGNMIAuthReload(tree))
		_, err = m.reloadListeners(context.Background(), tree)
		require.NoError(t, err)
		assert.Equal(t, []string{"127.0.0.1:19339"}, live.addrs)

		// Auth/TLS changes still require a restart.
		gnmiNode.Set("secret", "rotated-secret")
		err = m.checkGNMIAuthReload(tree)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "environment gnmi secret")
	})
}
