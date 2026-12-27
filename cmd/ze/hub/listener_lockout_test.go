// Design: docs/architecture/config/yang-config-design.md -- Management commit lockout guard
// Related: listener_lockout.go -- judgeSessionListenerCommit and CommitCheck registration

package hub

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	zeconfig "github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/sourceaccess"
	"github.com/ze-software/ze/internal/core/vrfnet"
)

func setLockoutInputsForTest(t *testing.T, in listenerResolveInputs) {
	t.Helper()
	lockoutResolveState.mu.Lock()
	saved := lockoutResolveState.inputs
	lockoutResolveState.inputs = in
	lockoutResolveState.mu.Unlock()
	t.Cleanup(func() {
		lockoutResolveState.mu.Lock()
		lockoutResolveState.inputs = saved
		lockoutResolveState.mu.Unlock()
	})
}

func lockoutMapFromTree(tree *zeconfig.Tree) map[string]any {
	if tree == nil {
		return nil
	}
	return tree.ToPluginMap()
}

// VALIDATES: spec-vrf-management-listeners AC-15 -- through
// sourceaccess.CheckCommitLockout, a plain remote commit that removes or moves
// the committing session's own listener is refused (deletion, move into mgmt,
// move to another address, enabled false, moving only the session's instance
// when two instances share one IP, ze.ssh.ephemeral replaced by an SSH config
// that omits 127.0.0.1, deactivated server entry, and tool refusal fixes with
// and without SSH/web), while port-only changes, second keeping entries,
// empty-list defaults, listen variables, CLI options, addresses not accepted
// before the commit either, confirmed commits, and the local console are
// allowed.
// PREVENTS: an operator locking themselves out by deleting or moving the
// management listener their session uses, or confusing two instances that share
// an IP address.
func TestCommitKeepsSessionListener(t *testing.T) {
	clearAllMgmtListenEnv(t)
	setLockoutInputsForTest(t, listenerResolveInputs{})

	// Verify the commit check registered "environment" in CommitCheckRoots.
	assert.Contains(t, sourceaccess.CommitCheckRoots(), "environment")

	sshSession := func(localAddr, instance string) sourceaccess.CommitOrigin {
		return sourceaccess.RemoteCommitOrigin(sourceaccess.SurfaceSSH, "198.51.100.7:50000", false, true).
			WithLocalAddr(localAddr).
			WithNetworkInstance(instance)
	}

	t.Run("deletion_of_session_entry_refused_naming_empty_list_default", func(t *testing.T) {
		clearAllMgmtListenEnv(t)
		setLockoutInputsForTest(t, listenerResolveInputs{})

		prev := makeServiceBlockTree(blockPathSSH, "true", []vrfnet.Endpoint{
			testEndpoint(t, "", "192.0.2.1:22"),
		})
		cand := makeServiceBlockTree(blockPathSSH, "true", nil)

		err := sourceaccess.CheckCommitLockout(sshSession("192.0.2.1:22", ""), lockoutMapFromTree(prev), lockoutMapFromTree(cand))
		refusal, ok := errors.AsType[*opererr.Error](err)
		require.True(t, ok, "expected opererr.Error, got %v", err)
		assert.Equal(t, "this commit closes the SSH listener 192.0.2.1:22 that your session uses", refusal.Problem())
		assert.Equal(t, "after it, SSH answers at 127.0.0.1:2222 only, so you could not connect again", refusal.Why())
		assert.Equal(t, "run commit confirmed <seconds> to apply with automatic rollback", refusal.Fix())

		// Confirmed commit and local console pass.
		assert.NoError(t, sourceaccess.CheckCommitLockout(
			sshSession("192.0.2.1:22", "").WithConfirmed(true),
			lockoutMapFromTree(prev), lockoutMapFromTree(cand),
		))
		assert.NoError(t, sourceaccess.CheckCommitLockout(
			sourceaccess.LocalCommitOrigin(),
			lockoutMapFromTree(prev), lockoutMapFromTree(cand),
		))
	})

	t.Run("move_into_mgmt_refused", func(t *testing.T) {
		clearAllMgmtListenEnv(t)
		setLockoutInputsForTest(t, listenerResolveInputs{})

		prev := makeServiceBlockTree(blockPathSSH, "true", []vrfnet.Endpoint{
			testEndpoint(t, "", "192.0.2.1:22"),
		})
		cand := makeServiceBlockTree(blockPathSSH, "true", []vrfnet.Endpoint{
			testEndpoint(t, "mgmt", "192.0.2.1:22"),
		})

		err := sourceaccess.CheckCommitLockout(sshSession("192.0.2.1:22", ""), lockoutMapFromTree(prev), lockoutMapFromTree(cand))
		refusal, ok := errors.AsType[*opererr.Error](err)
		require.True(t, ok, "expected opererr.Error, got %v", err)
		assert.Contains(t, refusal.Problem(), "192.0.2.1:22")
		assert.Contains(t, refusal.Why(), "192.0.2.1:22 in network instance mgmt")
		assert.Equal(t, "run commit confirmed <seconds> to apply with automatic rollback", refusal.Fix())
	})

	t.Run("move_to_another_address_refused", func(t *testing.T) {
		clearAllMgmtListenEnv(t)
		setLockoutInputsForTest(t, listenerResolveInputs{})

		prev := makeServiceBlockTree(blockPathSSH, "true", []vrfnet.Endpoint{
			testEndpoint(t, "", "192.0.2.1:22"),
		})
		cand := makeServiceBlockTree(blockPathSSH, "true", []vrfnet.Endpoint{
			testEndpoint(t, "", "198.51.100.1:22"),
		})

		err := sourceaccess.CheckCommitLockout(sshSession("192.0.2.1:22", ""), lockoutMapFromTree(prev), lockoutMapFromTree(cand))
		refusal, ok := errors.AsType[*opererr.Error](err)
		require.True(t, ok, "expected opererr.Error, got %v", err)
		assert.Contains(t, refusal.Problem(), "192.0.2.1:22")
		assert.Contains(t, refusal.Why(), "198.51.100.1:22")
	})

	t.Run("enabled_false_refused_with_no_listener_why", func(t *testing.T) {
		clearAllMgmtListenEnv(t)
		setLockoutInputsForTest(t, listenerResolveInputs{})

		prev := makeServiceBlockTree(blockPathSSH, "true", []vrfnet.Endpoint{
			testEndpoint(t, "", "0.0.0.0:22"),
		})
		cand := makeServiceBlockTree(blockPathSSH, "false", []vrfnet.Endpoint{
			testEndpoint(t, "", "0.0.0.0:22"),
		})

		err := sourceaccess.CheckCommitLockout(sshSession("192.0.2.1:22", ""), lockoutMapFromTree(prev), lockoutMapFromTree(cand))
		refusal, ok := errors.AsType[*opererr.Error](err)
		require.True(t, ok, "expected opererr.Error, got %v", err)
		assert.Equal(t, "this commit closes the SSH listener 0.0.0.0:22 that your session uses", refusal.Problem())
		assert.Equal(t, "after it, SSH has no listener, so you could not connect again", refusal.Why())
	})

	t.Run("port_change_alone_allowed", func(t *testing.T) {
		clearAllMgmtListenEnv(t)
		setLockoutInputsForTest(t, listenerResolveInputs{})

		prev := makeServiceBlockTree(blockPathSSH, "true", []vrfnet.Endpoint{
			testEndpoint(t, "", "192.0.2.1:22"),
		})
		cand := makeServiceBlockTree(blockPathSSH, "true", []vrfnet.Endpoint{
			testEndpoint(t, "", "192.0.2.1:2222"),
		})

		assert.NoError(t, sourceaccess.CheckCommitLockout(sshSession("192.0.2.1:22", ""), lockoutMapFromTree(prev), lockoutMapFromTree(cand)))
	})

	t.Run("second_entry_keeping_access_allowed", func(t *testing.T) {
		clearAllMgmtListenEnv(t)
		setLockoutInputsForTest(t, listenerResolveInputs{})

		prev := makeServiceBlockTree(blockPathSSH, "true", []vrfnet.Endpoint{
			testEndpoint(t, "", "192.0.2.1:22"),
			testEndpoint(t, "", "0.0.0.0:2222"),
		})
		cand := makeServiceBlockTree(blockPathSSH, "true", []vrfnet.Endpoint{
			testEndpoint(t, "", "0.0.0.0:2222"),
		})

		assert.NoError(t, sourceaccess.CheckCommitLockout(sshSession("192.0.2.1:22", ""), lockoutMapFromTree(prev), lockoutMapFromTree(cand)))
	})

	t.Run("two_instances_with_one_address_distinguishes_accepting_instance", func(t *testing.T) {
		clearAllMgmtListenEnv(t)
		setLockoutInputsForTest(t, listenerResolveInputs{})

		both := makeServiceBlockTree(blockPathSSH, "true", []vrfnet.Endpoint{
			testEndpoint(t, "", "192.0.2.1:22"),
			testEndpoint(t, "mgmt", "192.0.2.1:22"),
		})
		onlyDefault := makeServiceBlockTree(blockPathSSH, "true", []vrfnet.Endpoint{
			testEndpoint(t, "", "192.0.2.1:22"),
		})
		onlyMgmt := makeServiceBlockTree(blockPathSSH, "true", []vrfnet.Endpoint{
			testEndpoint(t, "mgmt", "192.0.2.1:22"),
		})

		// Session in mgmt: removing default entry is allowed; removing mgmt entry is refused.
		assert.NoError(t, sourceaccess.CheckCommitLockout(
			sshSession("192.0.2.1:22", "mgmt"),
			lockoutMapFromTree(both), lockoutMapFromTree(onlyMgmt),
		))
		err := sourceaccess.CheckCommitLockout(
			sshSession("192.0.2.1:22", "mgmt"),
			lockoutMapFromTree(both), lockoutMapFromTree(onlyDefault),
		)
		refusal, ok := errors.AsType[*opererr.Error](err)
		require.True(t, ok, "expected refusal when mgmt listener is removed, got %v", err)
		assert.Contains(t, refusal.Problem(), "192.0.2.1:22 in network instance mgmt")

		// Session in default: removing mgmt entry is allowed; removing default entry is refused.
		assert.NoError(t, sourceaccess.CheckCommitLockout(
			sshSession("192.0.2.1:22", ""),
			lockoutMapFromTree(both), lockoutMapFromTree(onlyDefault),
		))
		err = sourceaccess.CheckCommitLockout(
			sshSession("192.0.2.1:22", ""),
			lockoutMapFromTree(both), lockoutMapFromTree(onlyMgmt),
		)
		refusal, ok = errors.AsType[*opererr.Error](err)
		require.True(t, ok, "expected refusal when default listener is removed, got %v", err)
		assert.Contains(t, refusal.Problem(), "192.0.2.1:22 that your session uses")
		assert.Contains(t, refusal.Why(), "192.0.2.1:22 in network instance mgmt")
	})

	t.Run("empty_list_default_accepts_loopback_session", func(t *testing.T) {
		clearAllMgmtListenEnv(t)
		setLockoutInputsForTest(t, listenerResolveInputs{})

		prev := makeServiceBlockTree(blockPathSSH, "true", []vrfnet.Endpoint{
			testEndpoint(t, "", "127.0.0.1:22"),
		})
		cand := makeServiceBlockTree(blockPathSSH, "true", nil)

		// Empty server list defaults to 127.0.0.1:2222, which still accepts 127.0.0.1.
		assert.NoError(t, sourceaccess.CheckCommitLockout(
			sshSession("127.0.0.1:22", ""),
			lockoutMapFromTree(prev), lockoutMapFromTree(cand),
		))
	})

	t.Run("listen_variable_keeps_web_session_and_detects_instance_move", func(t *testing.T) {
		clearAllMgmtListenEnv(t)
		setLockoutInputsForTest(t, listenerResolveInputs{})
		setTestEnv(t, "ze.web.listen", "192.0.2.10:3443")

		webOrigin := sourceaccess.RemoteCommitOrigin(sourceaccess.SurfaceWeb, "198.51.100.7:50000", false, true).
			WithLocalAddr("192.0.2.10:3443")

		prev := makeServiceBlockTree(blockPathWeb, "true", []vrfnet.Endpoint{
			testEndpoint(t, "", "10.0.0.1:3443"),
		})
		// Removing web block still leaves ze.web.listen active in default instance.
		assert.NoError(t, sourceaccess.CheckCommitLockout(webOrigin, lockoutMapFromTree(prev), map[string]any{}))

		// Moving a single-instance web entry from mgmt to default moves the listen variable's instance too.
		prevMgmt := makeServiceBlockTree(blockPathWeb, "true", []vrfnet.Endpoint{
			testEndpoint(t, "mgmt", "198.51.100.10:3443"),
		})
		candDefault := makeServiceBlockTree(blockPathWeb, "true", []vrfnet.Endpoint{
			testEndpoint(t, "", "198.51.100.10:3443"),
		})
		err := sourceaccess.CheckCommitLockout(
			webOrigin.WithNetworkInstance("mgmt"),
			lockoutMapFromTree(prevMgmt), lockoutMapFromTree(candDefault),
		)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "192.0.2.10:3443 in network instance mgmt")
	})

	t.Run("cli_option_keeps_web_and_mcp_listeners", func(t *testing.T) {
		clearAllMgmtListenEnv(t)
		setLockoutInputsForTest(t, listenerResolveInputs{
			WebListenAddr: "127.0.0.1:3443",
			MCPAddr:       "127.0.0.1:8080",
		})

		webPrev := makeServiceBlockTree(blockPathWeb, "true", nil)
		webOrigin := sourceaccess.RemoteCommitOrigin(sourceaccess.SurfaceWeb, "127.0.0.1:50000", false, true).
			WithLocalAddr("127.0.0.1:3443")
		assert.NoError(t, sourceaccess.CheckCommitLockout(webOrigin, lockoutMapFromTree(webPrev), map[string]any{}))

		mcpPrev := makeServiceBlockTree(blockPathMCP, "true", nil)
		mcpOrigin := sourceaccess.RemoteCommitOrigin(sourceaccess.SurfaceMCP, "127.0.0.1:50000", false, false).
			WithLocalAddr("127.0.0.1:8080")
		assert.NoError(t, sourceaccess.CheckCommitLockout(mcpOrigin, lockoutMapFromTree(mcpPrev), map[string]any{}))
	})

	t.Run("ze_ssh_ephemeral_before_and_after_ssh_enabled", func(t *testing.T) {
		clearAllMgmtListenEnv(t)
		setTestEnv(t, "ze.ssh.ephemeral", "/tmp/ssh-ephemeral")
		setLockoutInputsForTest(t, listenerResolveInputs{EphemeralSSHAddr: "127.0.0.1:41234"})

		ephemeralSession := sshSession("127.0.0.1:41234", "")

		// Enabling SSH with empty server list (default 127.0.0.1:2222) keeps 127.0.0.1 accepted.
		candEmptyList := makeServiceBlockTree(blockPathSSH, "true", nil)
		assert.NoError(t, sourceaccess.CheckCommitLockout(ephemeralSession, nil, lockoutMapFromTree(candEmptyList)))

		// Enabling SSH on 0.0.0.0:22 keeps 127.0.0.1 accepted.
		candWildcard := makeServiceBlockTree(blockPathSSH, "true", []vrfnet.Endpoint{
			testEndpoint(t, "", "0.0.0.0:22"),
		})
		assert.NoError(t, sourceaccess.CheckCommitLockout(ephemeralSession, nil, lockoutMapFromTree(candWildcard)))

		// Enabling SSH on 192.0.2.1:22 only replaces ephemeral SSH and drops 127.0.0.1 -> refused.
		candRemoteOnly := makeServiceBlockTree(blockPathSSH, "true", []vrfnet.Endpoint{
			testEndpoint(t, "", "192.0.2.1:22"),
		})
		err := sourceaccess.CheckCommitLockout(ephemeralSession, nil, lockoutMapFromTree(candRemoteOnly))
		refusal, ok := errors.AsType[*opererr.Error](err)
		require.True(t, ok, "expected refusal when enabling SSH drops ephemeral 127.0.0.1, got %v", err)
		assert.Contains(t, refusal.Problem(), "127.0.0.1:41234")
		assert.Contains(t, refusal.Why(), "192.0.2.1:22")
	})

	t.Run("address_not_accepted_before_commit_allowed", func(t *testing.T) {
		clearAllMgmtListenEnv(t)
		setLockoutInputsForTest(t, listenerResolveInputs{})

		prev := makeServiceBlockTree(blockPathSSH, "true", []vrfnet.Endpoint{
			testEndpoint(t, "", "192.0.2.1:22"),
		})
		cand := makeServiceBlockTree(blockPathSSH, "false", nil)

		// Session on 203.0.113.9 was not accepted by prev either -> do not refuse.
		assert.NoError(t, sourceaccess.CheckCommitLockout(
			sshSession("203.0.113.9:22", ""),
			lockoutMapFromTree(prev), lockoutMapFromTree(cand),
		))
	})

	t.Run("tool_refusal_fix_with_and_without_ssh_or_web", func(t *testing.T) {
		clearAllMgmtListenEnv(t)
		setLockoutInputsForTest(t, listenerResolveInputs{})

		tools := []struct {
			name      string
			surface   sourceaccess.CommitSurface
			blockPath string
			addr      string
		}{
			{"rest", sourceaccess.SurfaceREST, blockPathREST, "127.0.0.1:8081"},
			{"grpc", sourceaccess.SurfaceGRPC, blockPathGRPC, "127.0.0.1:50051"},
			{"mcp", sourceaccess.SurfaceMCP, blockPathMCP, "127.0.0.1:8080"},
			{"gnmi", sourceaccess.SurfaceGNMI, blockPathGNMI, "127.0.0.1:9339"},
		}

		for _, tool := range tools {
			t.Run(tool.name, func(t *testing.T) {
				origin := sourceaccess.RemoteCommitOrigin(tool.surface, "127.0.0.1:50000", false, false).
					WithLocalAddr(tool.addr)
				prev := makeServiceBlockTree(tool.blockPath, "true", []vrfnet.Endpoint{
					testEndpoint(t, "", tool.addr),
				})

				// Candidate has SSH listener -> fix directs operator to SSH or web session.
				candWithSSH := makeServiceBlockTree(blockPathSSH, "true", nil)
				err := sourceaccess.CheckCommitLockout(origin, lockoutMapFromTree(prev), lockoutMapFromTree(candWithSSH))
				refusal, ok := errors.AsType[*opererr.Error](err)
				require.True(t, ok, "expected opererr.Error, got %v", err)
				assert.Equal(t, "apply this change with commit confirmed <seconds> from an SSH or web session", refusal.Fix())

				// Candidate has web listener only -> fix also directs to SSH or web session.
				candWithWeb := makeServiceBlockTree(blockPathWeb, "true", nil)
				err = sourceaccess.CheckCommitLockout(origin, lockoutMapFromTree(prev), lockoutMapFromTree(candWithWeb))
				refusal, ok = errors.AsType[*opererr.Error](err)
				require.True(t, ok, "expected opererr.Error, got %v", err)
				assert.Equal(t, "apply this change with commit confirmed <seconds> from an SSH or web session", refusal.Fix())

				// Candidate has NEITHER SSH nor web -> fix tells operator to add a listener first or use local console.
				candNoConfirm := zeconfig.NewTree()
				err = sourceaccess.CheckCommitLockout(origin, lockoutMapFromTree(prev), lockoutMapFromTree(candNoConfirm))
				refusal, ok = errors.AsType[*opererr.Error](err)
				require.True(t, ok, "expected opererr.Error, got %v", err)
				assert.Equal(t, "add a listener that keeps your access first, or apply this change from the local console", refusal.Fix())
			})
		}
	})

	t.Run("gnmi_session_listener_lockout", func(t *testing.T) {
		clearAllMgmtListenEnv(t)
		setLockoutInputsForTest(t, listenerResolveInputs{})

		gnmiOrigin := func(localAddr, instance string) sourceaccess.CommitOrigin {
			return sourceaccess.RemoteCommitOrigin(sourceaccess.SurfaceGNMI, "198.51.100.7:50000", false, false).
				WithLocalAddr(localAddr).
				WithNetworkInstance(instance)
		}

		// Moving gNMI into mgmt from a default-instance session is refused.
		prevDefault := makeServiceBlockTree(blockPathGNMI, "true", []vrfnet.Endpoint{
			testEndpoint(t, "", "192.0.2.1:9339"),
		})
		candMgmt := makeServiceBlockTree(blockPathGNMI, "true", []vrfnet.Endpoint{
			testEndpoint(t, "mgmt", "192.0.2.1:9339"),
		})
		err := sourceaccess.CheckCommitLockout(
			gnmiOrigin("192.0.2.1:9339", ""),
			lockoutMapFromTree(prevDefault), lockoutMapFromTree(candMgmt),
		)
		refusal, ok := errors.AsType[*opererr.Error](err)
		require.True(t, ok, "expected opererr.Error, got %v", err)
		assert.Equal(t, "this commit closes the gNMI listener 192.0.2.1:9339 that your session uses", refusal.Problem())
		assert.Contains(t, refusal.Why(), "192.0.2.1:9339 in network instance mgmt")
		assert.Equal(t, "add a listener that keeps your access first, or apply this change from the local console", refusal.Fix())

		// Disabling gNMI is refused; when SSH is configured, fix directs to SSH or web.
		candDisabledWithSSH := makeServiceBlockTree(blockPathGNMI, "false", []vrfnet.Endpoint{
			testEndpoint(t, "", "192.0.2.1:9339"),
		})
		sshEntry := zeconfig.NewTree()
		sshEntry.Set("ip", "127.0.0.1")
		sshEntry.Set("port", "2222")
		sshNode := candDisabledWithSSH.GetContainer("environment").GetOrCreateContainer("ssh")
		sshNode.Set("enabled", "true")
		sshNode.AddListEntry("server", "main", sshEntry)

		err = sourceaccess.CheckCommitLockout(
			gnmiOrigin("192.0.2.1:9339", ""),
			lockoutMapFromTree(prevDefault), lockoutMapFromTree(candDisabledWithSSH),
		)
		refusal, ok = errors.AsType[*opererr.Error](err)
		require.True(t, ok, "expected opererr.Error, got %v", err)
		assert.Equal(t, "after it, gNMI has no listener, so you could not connect again", refusal.Why())
		assert.Equal(t, "apply this change with commit confirmed <seconds> from an SSH or web session", refusal.Fix())

		// Port-only change on the same IP and instance is allowed.
		candNewPort := makeServiceBlockTree(blockPathGNMI, "true", []vrfnet.Endpoint{
			testEndpoint(t, "", "192.0.2.1:9440"),
		})
		assert.NoError(t, sourceaccess.CheckCommitLockout(
			gnmiOrigin("192.0.2.1:9339", ""),
			lockoutMapFromTree(prevDefault), lockoutMapFromTree(candNewPort),
		))

		// Two instances sharing one IP distinguish the accepting instance.
		both := makeServiceBlockTree(blockPathGNMI, "true", []vrfnet.Endpoint{
			testEndpoint(t, "", "192.0.2.1:9339"),
			testEndpoint(t, "mgmt", "192.0.2.1:9339"),
		})
		assert.NoError(t, sourceaccess.CheckCommitLockout(
			gnmiOrigin("192.0.2.1:9339", "mgmt"),
			lockoutMapFromTree(both), lockoutMapFromTree(candMgmt),
		))
		err = sourceaccess.CheckCommitLockout(
			gnmiOrigin("192.0.2.1:9339", "mgmt"),
			lockoutMapFromTree(both), lockoutMapFromTree(prevDefault),
		)
		refusal, ok = errors.AsType[*opererr.Error](err)
		require.True(t, ok, "expected refusal when mgmt gNMI listener is removed, got %v", err)
		assert.Contains(t, refusal.Problem(), "192.0.2.1:9339 in network instance mgmt")
	})

	t.Run("deactivated_server_entry_refused_through_CheckCommitLockoutContent", func(t *testing.T) {
		clearAllMgmtListenEnv(t)
		setLockoutInputsForTest(t, listenerResolveInputs{})

		prevText := "environment {\n\tssh {\n\t\tenabled true;\n\t\tserver main {\n\t\t\tip 192.0.2.1;\n\t\t\tport 22;\n\t\t}\n\t}\n}\n"
		candText := "environment {\n\tssh {\n\t\tenabled true;\n\t\tinactive: server main {\n\t\t\tip 192.0.2.1;\n\t\t\tport 22;\n\t\t}\n\t\tserver local {\n\t\t\tip 127.0.0.1;\n\t\t\tport 2222;\n\t\t}\n\t}\n}\n"

		err := zeconfig.CheckCommitLockoutContent(sshSession("192.0.2.1:22", ""), nil, prevText, candText)
		refusal, ok := errors.AsType[*opererr.Error](err)
		require.True(t, ok, "expected refusal when session server entry is deactivated, got %v", err)
		assert.Contains(t, refusal.Problem(), "192.0.2.1:22")
		assert.Contains(t, refusal.Why(), "127.0.0.1:2222")
	})
}
