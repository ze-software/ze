// Design: docs/guide/configuration.md -- an SSH listener change applies on reload, all or none
// Related: listener_migrate.go -- buildChanges carries the SSH change, migrateListeners rolls back

package hub

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	zeconfig "github.com/ze-software/ze/internal/component/config"
)

// sshReloadTree is a reloaded config that moves web to port 3444 and gives SSH
// the server entries named, each as "ip port".
func sshReloadTree(entries map[string][2]string) *zeconfig.Tree {
	tree := zeconfig.NewTree()
	env := zeconfig.NewTree()
	env.SetContainer("web", listenerServiceTree("3444"))
	sshBlock := zeconfig.NewTree()
	sshBlock.Set("enabled", "true")
	for key, ipPort := range entries {
		srv := zeconfig.NewTree()
		srv.Set("ip", ipPort[0])
		srv.Set("port", ipPort[1])
		sshBlock.AddListEntry("server", key, srv)
	}
	env.SetContainer("ssh", sshBlock)
	tree.SetContainer("environment", env)
	return tree
}

// TestReloadSSHListenerBindFailureKeepsPrevious drives a reload whose SSH list
// cannot bind through the real migrator. Method: web is applied first and must
// be rolled back; the SSH fake refuses its new set, as Server.Reconfigure does
// when an address is not on the host, and keeps its old one.
// VALIDATES: AC-11 -- the reload is refused naming the address, SSH keeps its
// previous listeners, and the service migrated earlier is back on its addresses.
// PREVENTS: an SSH listener change accepted at commit and applied to nothing, or
// a failed SSH move leaving another service on the rejected config.
func TestReloadSSHListenerBindFailureKeepsPrevious(t *testing.T) {
	web := &recordingReconfigurable{addrs: []string{"127.0.0.1:3443"}}
	sshSrv := &recordingReconfigurable{
		addrs: []string{"127.0.0.1:2222"},
		fail:  errors.New("bind SSH server on 192.0.2.1:2222: cannot assign requested address"),
	}
	migrator := newListenerMigrator()
	migrator.web = web
	migrator.setSSH(sshSrv)

	_, err := migrator.reloadListeners(context.Background(), sshReloadTree(map[string][2]string{
		"a": {"127.0.0.1", "2222"},
		"b": {"192.0.2.1", "2222"},
	}))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "192.0.2.1:2222")
	assert.Contains(t, err.Error(), "reconfigure ssh")

	require.Len(t, sshSrv.calls, 1, "the SSH change must reach the server")
	assert.ElementsMatch(t, []string{"127.0.0.1:2222", "192.0.2.1:2222"}, sshSrv.calls[0])
	assert.Equal(t, []string{"127.0.0.1:2222"}, sshSrv.addrs, "SSH keeps its previous listeners")
	assert.Equal(t, [][]string{{"127.0.0.1:3444"}, {"127.0.0.1:3443"}}, web.calls,
		"web is migrated, then rolled back when SSH fails")
	assert.Equal(t, []string{"127.0.0.1:3443"}, web.addrs)
}

// TestReloadSSHListenerMoves drives a reload that moves SSH from 127.0.0.1 to
// ::1 through the real migrator and the real SSH config extraction.
// VALIDATES: AC-12 -- SSH serves the new list after the reload, with no restart;
// the IPv6 address reaches the server bracketed, the form net.Listen takes.
// PREVENTS: the SSH listener list being read only at start.
func TestReloadSSHListenerMoves(t *testing.T) {
	sshSrv := &recordingReconfigurable{addrs: []string{"127.0.0.1:2222"}}
	migrator := newListenerMigrator()
	migrator.setSSH(sshSrv)

	tree := sshReloadTree(map[string][2]string{"a": {"::1", "2222"}})
	_, err := migrator.reloadListeners(context.Background(), tree)
	require.NoError(t, err)
	assert.Equal(t, [][]string{{"[::1]:2222"}}, sshSrv.calls)
	assert.Equal(t, []string{"[::1]:2222"}, sshSrv.addrs)

	// The same list again is no change, so the server is not called.
	_, err = migrator.reloadListeners(context.Background(), tree)
	require.NoError(t, err)
	assert.Len(t, sshSrv.calls, 1)
}

// TestReloadSSHListenerIgnoresDisabledAndAbsentBlocks verifies a reload whose
// environment/ssh block is absent, disabled, or omits enabled does not
// reconfigure a running SSH server, an enabled block migrates to a
// non-loopback endpoint, and an unstarted SSH server reports no change for
// every state.
// VALIDATES: reload respects environment/ssh/enabled (default false).
// PREVENTS: a disabled or omitted-enabled SSH block moving a running listener.
func TestReloadSSHListenerIgnoresDisabledAndAbsentBlocks(t *testing.T) {
	buildTree := func(present bool, enabled, ip, port string) *zeconfig.Tree {
		tree := zeconfig.NewTree()
		if !present {
			return tree
		}
		sshBlock := zeconfig.NewTree()
		if enabled != "" {
			sshBlock.Set("enabled", enabled)
		}
		if ip != "" || port != "" {
			srv := zeconfig.NewTree()
			srv.Set("ip", ip)
			srv.Set("port", port)
			sshBlock.AddListEntry("server", "mgmt", srv)
		}
		tree.GetOrCreateContainer("environment").SetContainer("ssh", sshBlock)
		return tree
	}

	ignoredCases := []struct {
		name string
		tree *zeconfig.Tree
	}{
		{name: "absent_block", tree: buildTree(false, "", "", "")},
		{name: "explicit_false_loopback", tree: buildTree(true, "false", "127.0.0.1", "2223")},
		{name: "explicit_false_nonloopback", tree: buildTree(true, "false", "192.0.2.1", "2223")},
		{name: "omitted_enabled_loopback", tree: buildTree(true, "", "127.0.0.1", "2223")},
		{name: "omitted_enabled_nonloopback", tree: buildTree(true, "", "192.0.2.1", "2223")},
	}

	for _, tc := range ignoredCases {
		t.Run("running_"+tc.name, func(t *testing.T) {
			sshSrv := &recordingReconfigurable{addrs: []string{"127.0.0.1:2222"}}
			migrator := newListenerMigrator()
			migrator.setSSH(sshSrv)

			assert.False(t, migrator.hasSSHChange(tc.tree))
			_, err := migrator.reloadListeners(context.Background(), tc.tree)
			require.NoError(t, err)
			assert.Empty(t, sshSrv.calls)
			assert.Equal(t, []string{"127.0.0.1:2222"}, sshSrv.addrs)
		})
	}

	t.Run("running_explicit_true_nonloopback", func(t *testing.T) {
		sshSrv := &recordingReconfigurable{addrs: []string{"127.0.0.1:2222"}}
		migrator := newListenerMigrator()
		migrator.setSSH(sshSrv)

		tree := buildTree(true, "true", "192.0.2.1", "2223")
		assert.True(t, migrator.hasSSHChange(tree))
		_, err := migrator.reloadListeners(context.Background(), tree)
		require.NoError(t, err)
		assert.Equal(t, [][]string{{"192.0.2.1:2223"}}, sshSrv.calls)
		assert.Equal(t, []string{"192.0.2.1:2223"}, sshSrv.addrs)
	})

	t.Run("unstarted_ssh_all_states", func(t *testing.T) {
		migrator := newListenerMigrator()
		trees := []*zeconfig.Tree{
			buildTree(false, "", "", ""),
			buildTree(true, "false", "192.0.2.1", "2223"),
			buildTree(true, "", "192.0.2.1", "2223"),
			buildTree(true, "true", "192.0.2.1", "2223"),
		}
		for _, tree := range trees {
			assert.False(t, migrator.hasSSHChange(tree))
			_, err := migrator.reloadListeners(context.Background(), tree)
			require.NoError(t, err)
		}
	})
}
