// Design: docs/architecture/config/environment.md -- one listener resolver for start, reload, and listen variables
// Design: docs/architecture/hub-architecture.md -- management listener resolution and default-listener bind conflicts

package hub

import (
	"bytes"
	"context"
	"log/slog"
	"net"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	zeconfig "github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/vrfnet"
)

var _ = env.MustRegister(env.EnvEntry{
	Key:         "ze.test-mgmt.listen",
	Type:        env.TypeString,
	Description: "Synthetic management listen variable for listener resolver unit tests",
})

func testEndpoint(t *testing.T, instance, addr string) vrfnet.Endpoint {
	t.Helper()
	ep, err := endpointWithInstance(instance, addr)
	require.NoError(t, err)
	return ep
}

func setTestEnv(t *testing.T, key, value string) {
	t.Helper()
	t.Setenv(key, value)
	env.ResetCache()
}

func clearAllMgmtListenEnv(t *testing.T) {
	t.Helper()
	for _, key := range []string{
		"ze.test-mgmt.listen",
		"ze.web.listen",
		"ze.web.enabled",
		"ze.web.insecure",
		"ze.looking-glass.listen",
		"ze.looking-glass.enabled",
		"ze.gnmi.listen",
		"ze.gnmi.enabled",
		"ze.mcp.listen",
		"ze.mcp.enabled",
		"ze.api-server.rest.listen",
		"ze.api-server.rest.enabled",
		"ze.api-server.grpc.listen",
		"ze.api-server.grpc.enabled",
		"ze.ssh.ephemeral",
	} {
		t.Setenv(key, "")
	}
	env.ResetCache()
	t.Cleanup(env.ResetCache)
}

func makeServiceBlockTree(blockPath string, enabled string, entries []vrfnet.Endpoint) *zeconfig.Tree {
	tree := zeconfig.NewTree()
	cur := tree
	for step := range strings.SplitSeq(blockPath, "/") {
		cur = cur.GetOrCreateContainer(step)
	}
	if enabled != "" {
		cur.Set("enabled", enabled)
	}
	for i, ep := range entries {
		host, port, err := net.SplitHostPort(ep.Address())
		if err != nil {
			host = ep.Address()
		}
		entry := zeconfig.NewTree()
		entry.Set("ip", host)
		if port != "" {
			entry.Set("port", port)
		}
		if dev := ep.Device(); dev != "" {
			entry.Set("network-instance", dev)
		}
		name := "s" + string(rune('a'+i))
		cur.AddListEntry("server", name, entry)
	}
	return tree
}

// VALIDATES: resolveServiceListeners and resolveAllManagementListeners answer
// the exact default endpoint for an empty server list on every management
// service, empty when enabled is false or the block is absent, and honor every
// CLI flag and environment variable that starts or overrides a service.
// PREVENTS: an empty server list resolving to no listener, a disabled or absent
// service opening a listener, or start and reload disagreeing on the listeners
// of a configuration.
func TestListenersOfConfiguration(t *testing.T) {
	clearAllMgmtListenEnv(t)

	expectedDefaults := []struct {
		service   string
		blockPath string
		wantAddr  string
	}{
		{svcSSH, blockPathSSH, defaultListenSSH},
		{svcWeb, blockPathWeb, defaultListenWeb},
		{svcLG, blockPathLG, lgDefaultListen},
		{svcGNMI, blockPathGNMI, defaultListenGNMI},
		{svcMCP, blockPathMCP, defaultListenMCP},
		{svcREST, blockPathREST, zeconfig.APIDefaultRESTListen},
		{svcGRPC, blockPathGRPC, zeconfig.APIDefaultGRPCListen},
		{svcPrometheus, "telemetry/prometheus", defaultListenPrometheus},
	}

	t.Run("absent_block_returns_empty_for_all_services", func(t *testing.T) {
		clearAllMgmtListenEnv(t)
		got, err := resolveAllManagementListeners(zeconfig.NewTree(), listenerResolveInputs{})
		require.NoError(t, err)
		for _, tc := range expectedDefaults {
			assert.Empty(t, got[tc.service], "absent block for %s must listen nowhere", tc.service)
		}
	})

	for _, tc := range expectedDefaults {
		t.Run("empty_server_list_"+tc.service, func(t *testing.T) {
			clearAllMgmtListenEnv(t)
			tree := makeServiceBlockTree(tc.blockPath, "true", nil)
			eps, err := resolveServiceListeners(tc.service, tree, listenerResolveInputs{})
			require.NoError(t, err)
			require.Equal(t, []vrfnet.Endpoint{testEndpoint(t, "", tc.wantAddr)}, eps)
		})

		t.Run("disabled_block_"+tc.service, func(t *testing.T) {
			clearAllMgmtListenEnv(t)
			tree := makeServiceBlockTree(tc.blockPath, "false", []vrfnet.Endpoint{testEndpoint(t, "", "127.0.0.1:19999")})
			eps, err := resolveServiceListeners(tc.service, tree, listenerResolveInputs{})
			require.NoError(t, err)
			assert.Empty(t, eps)
		})
	}

	t.Run("flags_and_env_overrides", func(t *testing.T) {
		clearAllMgmtListenEnv(t)
		empty := zeconfig.NewTree()

		eps, err := resolveServiceListeners(svcWeb, empty, listenerResolveInputs{WebEnabled: true})
		require.NoError(t, err)
		assert.Equal(t, []vrfnet.Endpoint{testEndpoint(t, "", defaultListenWeb)}, eps)

		eps, err = resolveServiceListeners(svcWeb, empty, listenerResolveInputs{WebListenAddr: "127.0.0.1:13443"})
		require.NoError(t, err)
		assert.Equal(t, []vrfnet.Endpoint{testEndpoint(t, "", "127.0.0.1:13443")}, eps)

		eps, err = resolveServiceListeners(svcMCP, empty, listenerResolveInputs{MCPAddr: "127.0.0.1:18080"})
		require.NoError(t, err)
		assert.Equal(t, []vrfnet.Endpoint{testEndpoint(t, "", "127.0.0.1:18080")}, eps)

		setTestEnv(t, "ze.web.listen", "127.0.0.1:23443")
		eps, err = resolveServiceListeners(svcWeb, empty, listenerResolveInputs{})
		require.NoError(t, err)
		assert.Equal(t, []vrfnet.Endpoint{testEndpoint(t, "", "127.0.0.1:23443")}, eps)

		setTestEnv(t, "ze.web.listen", "")
		setTestEnv(t, "ze.web.enabled", "1")
		eps, err = resolveServiceListeners(svcWeb, empty, listenerResolveInputs{})
		require.NoError(t, err)
		assert.Equal(t, []vrfnet.Endpoint{testEndpoint(t, "", defaultListenWeb)}, eps)
		setTestEnv(t, "ze.web.enabled", "")

		setTestEnv(t, "ze.looking-glass.listen", "127.0.0.1:18443")
		eps, err = resolveServiceListeners(svcLG, empty, listenerResolveInputs{})
		require.NoError(t, err)
		assert.Equal(t, []vrfnet.Endpoint{testEndpoint(t, "", "127.0.0.1:18443")}, eps)
		setTestEnv(t, "ze.looking-glass.listen", "")

		setTestEnv(t, "ze.looking-glass.enabled", "1")
		eps, err = resolveServiceListeners(svcLG, empty, listenerResolveInputs{})
		require.NoError(t, err)
		assert.Equal(t, []vrfnet.Endpoint{testEndpoint(t, "", lgDefaultListen)}, eps)
		setTestEnv(t, "ze.looking-glass.enabled", "")

		setTestEnv(t, "ze.mcp.listen", "127.0.0.1:28080")
		eps, err = resolveServiceListeners(svcMCP, empty, listenerResolveInputs{})
		require.NoError(t, err)
		assert.Equal(t, []vrfnet.Endpoint{testEndpoint(t, "", "127.0.0.1:28080")}, eps)
		setTestEnv(t, "ze.mcp.listen", "")

		setTestEnv(t, "ze.mcp.enabled", "1")
		eps, err = resolveServiceListeners(svcMCP, empty, listenerResolveInputs{})
		require.NoError(t, err)
		assert.Equal(t, []vrfnet.Endpoint{testEndpoint(t, "", defaultListenMCP)}, eps)
		setTestEnv(t, "ze.mcp.enabled", "")

		// REST, gRPC, and gNMI listen variables override only when enabled.
		setTestEnv(t, "ze.api-server.rest.listen", "127.0.0.1:18081")
		eps, err = resolveServiceListeners(svcREST, empty, listenerResolveInputs{})
		require.NoError(t, err)
		assert.Empty(t, eps)
		setTestEnv(t, "ze.api-server.rest.enabled", "1")
		eps, err = resolveServiceListeners(svcREST, empty, listenerResolveInputs{})
		require.NoError(t, err)
		assert.Equal(t, []vrfnet.Endpoint{testEndpoint(t, "", "127.0.0.1:18081")}, eps)
		setTestEnv(t, "ze.api-server.rest.listen", "")
		setTestEnv(t, "ze.api-server.rest.enabled", "")

		setTestEnv(t, "ze.api-server.grpc.listen", "127.0.0.1:15051")
		eps, err = resolveServiceListeners(svcGRPC, empty, listenerResolveInputs{})
		require.NoError(t, err)
		assert.Empty(t, eps)
		setTestEnv(t, "ze.api-server.grpc.enabled", "1")
		eps, err = resolveServiceListeners(svcGRPC, empty, listenerResolveInputs{})
		require.NoError(t, err)
		assert.Equal(t, []vrfnet.Endpoint{testEndpoint(t, "", "127.0.0.1:15051")}, eps)
		setTestEnv(t, "ze.api-server.grpc.listen", "")
		setTestEnv(t, "ze.api-server.grpc.enabled", "")

		setTestEnv(t, "ze.gnmi.listen", "127.0.0.1:19339")
		eps, err = resolveServiceListeners(svcGNMI, empty, listenerResolveInputs{})
		require.NoError(t, err)
		assert.Empty(t, eps)
		setTestEnv(t, "ze.gnmi.enabled", "1")
		eps, err = resolveServiceListeners(svcGNMI, empty, listenerResolveInputs{})
		require.NoError(t, err)
		assert.Equal(t, []vrfnet.Endpoint{testEndpoint(t, "", "127.0.0.1:19339")}, eps)
		setTestEnv(t, "ze.gnmi.listen", "")
		setTestEnv(t, "ze.gnmi.enabled", "")

		// ze.ssh.ephemeral starts SSH only when config has no SSH.
		setTestEnv(t, "ze.ssh.ephemeral", "/tmp/ssh-ephemeral-addr")
		eps, err = resolveServiceListeners(svcSSH, empty, listenerResolveInputs{})
		require.NoError(t, err)
		assert.Equal(t, []vrfnet.Endpoint{testEndpoint(t, "", "127.0.0.1:0")}, eps)

		eps, err = resolveServiceListeners(svcSSH, empty, listenerResolveInputs{EphemeralSSHAddr: "127.0.0.1:41234"})
		require.NoError(t, err)
		assert.Equal(t, []vrfnet.Endpoint{testEndpoint(t, "", "127.0.0.1:41234")}, eps)

		sshConfigured := makeServiceBlockTree(blockPathSSH, "true", []vrfnet.Endpoint{testEndpoint(t, "mgmt", "192.0.2.1:2222")})
		eps, err = resolveServiceListeners(svcSSH, sshConfigured, listenerResolveInputs{EphemeralSSHAddr: "127.0.0.1:41234"})
		require.NoError(t, err)
		assert.Equal(t, []vrfnet.Endpoint{testEndpoint(t, "mgmt", "192.0.2.1:2222")}, eps)
	})
}

// VALIDATES: AC-17 and AC-18 -- for every listen variable and a test-registered
// service, entries in one network-instance keep that instance at start and
// reload with an Info log, loopback values (and ze.mcp.enabled's 127.0.0.1:8080)
// in a named instance are refused at start and reload naming the variable and
// fix, and entries spanning two or more instances ignore the variable with a
// Warn under doctor-listen-variable-ignored visible to doctor.
// PREVENTS: a listen variable silently moving a VRF listener into the default
// router, opening a loopback socket in a named instance, or reload ignoring the
// active listen variable.
func TestListenVariableKeepsInstance(t *testing.T) {
	clearAllMgmtListenEnv(t)
	resetServicesNotStarted()
	t.Cleanup(resetServicesNotStarted)

	// Register a synthetic service with a listen variable so the generic
	// registry path itself is proven independent of built-in services.
	const testSvc = "test-mgmt"
	const testBlock = "environment/test-mgmt"
	const testVar = "ze.test-mgmt.listen"
	cleanupSpec := registerManagementServiceSpec(managementServiceSpec{
		name:            testSvc,
		displayName:     "test management server",
		blockPath:       testBlock,
		listPath:        blockPathWeb + "/server",
		defaultListen:   "0.0.0.0:19999",
		listenVar:       testVar,
		listenVarStarts: true,
	})
	t.Cleanup(cleanupSpec)

	cases := []struct {
		service      string
		blockPath    string
		listenVar    string
		enabledVar   string
		routableAddr string
		loopbackAddr string
	}{
		{testSvc, testBlock, testVar, "", "192.0.2.50:19999", "127.0.0.1:19999"},
		{svcWeb, blockPathWeb, "ze.web.listen", "", "192.0.2.50:3443", "127.0.0.1:3443"},
		{svcLG, blockPathLG, "ze.looking-glass.listen", "", "192.0.2.50:8443", "127.0.0.1:8443"},
		{svcMCP, blockPathMCP, "ze.mcp.listen", "", "192.0.2.50:8080", "127.0.0.1:8080"},
		{svcREST, blockPathREST, "ze.api-server.rest.listen", "ze.api-server.rest.enabled", "192.0.2.50:8081", "127.0.0.1:8081"},
		{svcGRPC, blockPathGRPC, "ze.api-server.grpc.listen", "ze.api-server.grpc.enabled", "192.0.2.50:50051", "127.0.0.1:50051"},
		{svcGNMI, blockPathGNMI, "ze.gnmi.listen", "ze.gnmi.enabled", "192.0.2.50:9339", "127.0.0.1:9339"},
	}

	for _, tc := range cases {
		t.Run(tc.service+"_keeps_single_named_instance", func(t *testing.T) {
			clearAllMgmtListenEnv(t)
			resetServicesNotStarted()
			if tc.enabledVar != "" {
				setTestEnv(t, tc.enabledVar, "1")
			}
			setTestEnv(t, tc.listenVar, tc.routableAddr)

			tree := makeServiceBlockTree(tc.blockPath, "true", []vrfnet.Endpoint{
				testEndpoint(t, "mgmt", "198.51.100.10:9000"),
			})

			var logBuf bytes.Buffer
			log := slog.New(slog.NewTextHandler(&logBuf, &slog.HandlerOptions{Level: slog.LevelInfo}))
			eps, err := resolveServiceListeners(tc.service, tree, listenerResolveInputs{Logger: log})
			require.NoError(t, err)
			require.Equal(t, []vrfnet.Endpoint{testEndpoint(t, "mgmt", tc.routableAddr)}, eps)
			assert.Contains(t, logBuf.String(), tc.listenVar)
			assert.Contains(t, logBuf.String(), "mgmt")
			assert.Contains(t, logBuf.String(), "198.51.100.10:9000")
		})

		t.Run(tc.service+"_refuses_loopback_in_named_instance", func(t *testing.T) {
			clearAllMgmtListenEnv(t)
			resetServicesNotStarted()
			if tc.enabledVar != "" {
				setTestEnv(t, tc.enabledVar, "1")
			}
			setTestEnv(t, tc.listenVar, tc.loopbackAddr)

			tree := makeServiceBlockTree(tc.blockPath, "true", []vrfnet.Endpoint{
				testEndpoint(t, "mgmt", "198.51.100.10:9000"),
			})
			eps, err := resolveServiceListeners(tc.service, tree, listenerResolveInputs{})
			require.Error(t, err)
			assert.Empty(t, eps)
			assert.Contains(t, err.Error(), tc.listenVar)
			assert.Contains(t, err.Error(), "mgmt")
			assert.Contains(t, err.Error(), "unset "+tc.listenVar)
		})

		t.Run(tc.service+"_multi_instance_ignores_variable_and_warns_doctor", func(t *testing.T) {
			clearAllMgmtListenEnv(t)
			resetServicesNotStarted()
			if tc.enabledVar != "" {
				setTestEnv(t, tc.enabledVar, "1")
			}
			setTestEnv(t, tc.listenVar, tc.routableAddr)

			configured := []vrfnet.Endpoint{
				testEndpoint(t, "", "192.0.2.1:9000"),
				testEndpoint(t, "mgmt", "198.51.100.10:9000"),
			}
			tree := makeServiceBlockTree(tc.blockPath, "true", configured)

			var logBuf bytes.Buffer
			log := slog.New(slog.NewTextHandler(&logBuf, &slog.HandlerOptions{Level: slog.LevelWarn}))
			eps, err := resolveServiceListeners(tc.service, tree, listenerResolveInputs{Logger: log})
			require.NoError(t, err)
			require.Equal(t, configured, eps)
			assert.Contains(t, logBuf.String(), codeDoctorListenVariableIgnored)
			assert.Contains(t, logBuf.String(), tc.listenVar)
			assert.Contains(t, logBuf.String(), "192.0.2.1:9000")
			assert.Contains(t, logBuf.String(), "198.51.100.10:9000")

			diags := checkServicesNotStarted(diagnostic.DoctorCheckContext{Tree: zeconfig.NewTree()})
			require.Len(t, diags, 1)
			assert.Equal(t, codeDoctorListenVariableIgnored, diags[0].Code)
			assert.Equal(t, diagnostic.SeverityWarning, diags[0].Severity)
			assert.Contains(t, diags[0].Message, tc.listenVar)
			assert.Contains(t, diags[0].Message, "198.51.100.10:9000")
		})
	}

	t.Run("start_and_reload_web_keep_instance_and_refuse_loopback", func(t *testing.T) {
		clearAllMgmtListenEnv(t)
		resetServicesNotStarted()
		tree := makeServiceBlockTree(blockPathWeb, "true", []vrfnet.Endpoint{
			testEndpoint(t, "mgmt", "198.51.100.10:3443"),
		})

		setTestEnv(t, "ze.web.listen", "192.0.2.99:4443")
		startPlan := planWebStartup(tree, nil, "", false, false, "ze.conf")
		require.True(t, startPlan.enabled)
		require.Empty(t, startPlan.down)
		require.Equal(t, []vrfnet.Endpoint{testEndpoint(t, "mgmt", "192.0.2.99:4443")}, startPlan.endpoints)

		live := &recordingReconfigurable{addrs: []string{"127.0.0.1:3443"}}
		m := newListenerMigrator()
		m.web = live
		changes, err := m.buildChanges(tree)
		require.NoError(t, err)
		require.Len(t, changes, 1)
		assert.Equal(t, []vrfnet.Endpoint{testEndpoint(t, "mgmt", "192.0.2.99:4443")}, changes[0].newAddr)

		// Loopback value keeps web down at start and refuses reload.
		setTestEnv(t, "ze.web.listen", "127.0.0.1:3443")
		downPlan := planWebStartup(tree, nil, "", false, false, "ze.conf")
		assert.False(t, downPlan.enabled)
		assert.Empty(t, downPlan.addrs)
		require.Len(t, downPlan.down, 1)
		assert.Contains(t, downPlan.down[0].problem.Error(), "ze.web.listen")

		_, reloadErr := m.reloadListeners(context.Background(), tree)
		require.Error(t, reloadErr)
		assert.Contains(t, reloadErr.Error(), "ze.web.listen")
	})

	t.Run("ze_mcp_enabled_loopback_in_named_instance_refused_at_start_and_reload", func(t *testing.T) {
		clearAllMgmtListenEnv(t)
		resetServicesNotStarted()
		setTestEnv(t, "ze.mcp.enabled", "1")

		tree := makeServiceBlockTree(blockPathMCP, "false", []vrfnet.Endpoint{
			testEndpoint(t, "mgmt", "198.51.100.20:8080"),
		})

		startPlan := planMCPStartup(tree, nil, "", "", "ze.conf")
		assert.Empty(t, startPlan.addrs)
		require.Len(t, startPlan.down, 1)
		assert.Contains(t, startPlan.down[0].problem.Error(), "ze.mcp.enabled")
		assert.Contains(t, startPlan.down[0].problem.Error(), "mgmt")
		assert.Contains(t, startPlan.down[0].problem.Error(), "127.0.0.1:8080")

		live := &recordingReconfigurable{addrs: []string{"127.0.0.1:8080"}}
		m := newListenerMigrator()
		m.mcp = live
		_, reloadErr := m.reloadListeners(context.Background(), tree)
		require.Error(t, reloadErr)
		assert.Contains(t, reloadErr.Error(), "ze.mcp.enabled")
		assert.Contains(t, reloadErr.Error(), "mgmt")
	})
}

// VALIDATES: AC-25 at start -- when SSH or the web server fails to bind its
// default empty-list address because another configured listener holds it,
// reportStartBindFailure records a doctor-service-not-started finding and logs
// an error naming both listeners, stating the address came from an empty server
// list, and giving the fix, while the other service keeps serving.
// PREVENTS: a start-time default-listener bind conflict disappearing behind a
// plain warning with no doctor finding or fix.
func TestStartReportsDefaultListenerConflict(t *testing.T) {
	cases := []struct {
		name        string
		serviceName string
		servicePath string
		tree        func() *zeconfig.Tree
		wantAddr    string
		wantOther   string
	}{
		{
			name:        "ssh_default_conflicts_with_mcp",
			serviceName: serviceNameSSH,
			servicePath: sourcePathSSH,
			tree: func() *zeconfig.Tree {
				tree := zeconfig.NewTree()
				env := tree.GetOrCreateContainer("environment")
				env.GetOrCreateContainer("ssh").Set("enabled", "true")
				mcp := env.GetOrCreateContainer("mcp")
				mcp.Set("enabled", "true")
				clash := zeconfig.NewTree()
				clash.Set("ip", "127.0.0.1")
				clash.Set("port", "2222")
				mcp.AddListEntry("server", "clash", clash)
				return tree
			},
			wantAddr:  "127.0.0.1:2222",
			wantOther: "environment/mcp/server[clash]",
		},
		{
			name:        "web_default_conflicts_with_looking_glass",
			serviceName: serviceNameWeb,
			servicePath: sourcePathWeb,
			tree: func() *zeconfig.Tree {
				tree := zeconfig.NewTree()
				env := tree.GetOrCreateContainer("environment")
				env.GetOrCreateContainer("web").Set("enabled", "true")
				lg := env.GetOrCreateContainer("looking-glass")
				lg.Set("enabled", "true")
				clash := zeconfig.NewTree()
				clash.Set("ip", "0.0.0.0")
				clash.Set("port", "3443")
				lg.AddListEntry("server", "clash", clash)
				return tree
			},
			wantAddr:  "0.0.0.0:3443",
			wantOther: "environment/looking-glass/server[clash]",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			resetServicesNotStarted()
			t.Cleanup(resetServicesNotStarted)

			// Trigger a real OS bind failure so the wrapped error is authentic.
			var lc net.ListenConfig
			holder, err := lc.Listen(t.Context(), "tcp", "127.0.0.1:0")
			require.NoError(t, err)
			t.Cleanup(func() { _ = holder.Close() })
			_, bindErr := lc.Listen(t.Context(), "tcp", holder.Addr().String())
			require.Error(t, bindErr)

			var logBuf bytes.Buffer
			var consoleBuf bytes.Buffer
			log := slog.New(slog.NewTextHandler(&logBuf, &slog.HandlerOptions{Level: slog.LevelError}))

			reportStartBindFailure(log, &consoleBuf, tc.serviceName, tc.servicePath, tc.tree(), bindErr)

			// The holder socket (simulating the other service) stays open and serving.
			var dialer net.Dialer
			conn, dialErr := dialer.DialContext(t.Context(), "tcp", holder.Addr().String())
			require.NoError(t, dialErr)
			_ = conn.Close()

			assert.Contains(t, logBuf.String(), codeDoctorServiceNotStarted)
			assert.Contains(t, logBuf.String(), tc.wantAddr)
			assert.Contains(t, logBuf.String(), tc.wantOther)
			assert.Contains(t, logBuf.String(), "from an empty server list")

			assert.Contains(t, consoleBuf.String(), tc.wantAddr)
			assert.Contains(t, consoleBuf.String(), tc.wantOther)
			assert.Contains(t, consoleBuf.String(), "from an empty server list")

			diags := checkServicesNotStarted(diagnostic.DoctorCheckContext{})
			require.Len(t, diags, 1)
			assert.Equal(t, codeDoctorServiceNotStarted, diags[0].Code)
			assert.Contains(t, diags[0].Message, tc.wantAddr)
			assert.Contains(t, diags[0].Message, tc.wantOther)
			assert.Contains(t, diags[0].Message, "from an empty server list")
			assert.Contains(t, diags[0].Fix, tc.servicePath)
		})
	}
}
