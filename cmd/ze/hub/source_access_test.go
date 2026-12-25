// Design: docs/architecture/config/yang-config-design.md -- Service source access lists
// Related: source_access.go -- startup planners and reload policy builder under test
// Related: listener_migrate.go -- atomic live policy swaps across all running surfaces
// Related: api_infra.go -- planAPIListenersForStart dropped-block gate
// Related: infra_setup.go -- infraSetup dropped-block gate

package hub

import (
	"context"
	"io"
	"net/netip"
	"path/filepath"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	zeconfig "github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/sourceaccess"
)

// VALIDATES: AC-33 dropped-block start gates keep SSH (including ze.ssh.ephemeral),
// web, REST, gRPC, and MCP down despite flags or environment overrides; AC-20 reads
// and enforces allow-from/deny-from even when enabled is unset and fails closed on
// build errors; AC-17 rebuilds and atomically swaps every running surface's policy
// on a policy-only commit (including rollback restoration via Compose).
// PREVENTS: a dropped broken config block silently reopening an unfiltered listener
// via flags/env vars, an env-started listener bypassing allow-from, or a policy
// address-group reload skipping any running management/hub/exporter surface.

type fakeSourceAccessServer struct {
	mu      sync.Mutex
	addrs   []string
	current *sourceaccess.Policy
	swaps   int
}

func (f *fakeSourceAccessServer) Addresses() endpointList { return defaultEndpoints(f.addrs) }

func (f *fakeSourceAccessServer) Reconfigure(context.Context, endpointList) error { return nil }

func (f *fakeSourceAccessServer) SetSourceAccess(p *sourceaccess.Policy) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.current = p
	f.swaps++
}

func (f *fakeSourceAccessServer) policy() *sourceaccess.Policy {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.current
}

func (f *fakeSourceAccessServer) swapCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.swaps
}

type fakeGNMISourceAccess struct {
	fakeSourceAccessServer
}

func (*fakeGNMISourceAccess) Stop() {}

type fakeTelemetryCloser struct {
	fakeSourceAccessServer
}

func (*fakeTelemetryCloser) Close() error { return nil }

type fakePluginHubTarget struct {
	fakeSourceAccessServer
	listenHost string
}

func (f *fakePluginHubTarget) SourceAccessListenHost() string { return f.listenHost }

func TestDroppedBlockKeepsSurfaceDown(t *testing.T) {
	t.Cleanup(env.ResetCache)

	t.Run("ssh_ephemeral_standalone", func(t *testing.T) {
		ephemeralPath := filepath.Join(t.TempDir(), "ssh-ephemeral")
		t.Setenv("ze.ssh.ephemeral", ephemeralPath)
		env.ResetCache()

		cfg, pol, down := planSSHStartup(zeconfig.NewTree(), true, true, "test.conf")
		assert.False(t, cfg.HasConfig, "dropped environment/ssh block must keep ephemeral SSH down")
		assert.Nil(t, pol)
		assert.Nil(t, down)
	})

	t.Run("ssh_ephemeral_infra_setup", func(t *testing.T) {
		resetAAABundleForTest(t)
		ephemeralPath := filepath.Join(t.TempDir(), "ssh-ephemeral-bgp")
		t.Setenv("ze.ssh.ephemeral", ephemeralPath)
		env.ResetCache()

		prevBuild := sshBuild
		buildCalled := false
		sshBuild = func(*sshBuildInputs) sshServer {
			buildCalled = true
			return nil
		}
		t.Cleanup(func() { sshBuild = prevBuild })

		lm := newListenerMigrator()
		lm.setSSHExcluded(true)
		srv := startHubManagement(nil, hubManagementConfig{
			ConfigTree: zeconfig.NewTree(),
			LM:         lm,
		}, nil)
		assert.Nil(t, srv)
		assert.False(t, buildCalled, "dropped environment/ssh block must prevent Stage 2 management from starting ephemeral SSH")
	})

	t.Run("web_flag_and_env", func(t *testing.T) {
		t.Setenv("ze.web.listen", "127.0.0.1:8443")
		t.Setenv("ze.web.enabled", "1")
		env.ResetCache()

		plan := planWebStartup(zeconfig.NewTree(), map[string]bool{blockPathWeb: true}, "127.0.0.1:9443", true, false, "test.conf")
		assert.False(t, plan.enabled, "dropped environment/web block must keep web down despite flags and env vars")
		assert.Empty(t, plan.addrs)
		assert.Nil(t, plan.sourceAccess)
	})

	t.Run("rest_env", func(t *testing.T) {
		t.Setenv("ze.api-server.rest.enabled", "1")
		t.Setenv("ze.api-server.rest.listen", "127.0.0.1:8081")
		t.Setenv("ze.api-server.grpc.enabled", "1")
		t.Setenv("ze.api-server.grpc.listen", "127.0.0.1:50051")
		env.ResetCache()

		cfg, ok, down := planAPIListenersForStart(zeconfig.NewTree(), map[string]bool{blockPathREST: true})
		assert.Empty(t, down)
		assert.False(t, cfg.RESTOn, "dropped environment/api-server/rest block must keep REST down")
		assert.Empty(t, cfg.REST)
		assert.True(t, cfg.GRPCOn, "unrelated gRPC transport must stay active")
		assert.True(t, ok)
	})

	t.Run("grpc_env", func(t *testing.T) {
		t.Setenv("ze.api-server.rest.enabled", "1")
		t.Setenv("ze.api-server.rest.listen", "127.0.0.1:8081")
		t.Setenv("ze.api-server.grpc.enabled", "1")
		t.Setenv("ze.api-server.grpc.listen", "127.0.0.1:50051")
		env.ResetCache()

		cfg, ok, down := planAPIListenersForStart(zeconfig.NewTree(), map[string]bool{blockPathGRPC: true})
		assert.Empty(t, down)
		assert.False(t, cfg.GRPCOn, "dropped environment/api-server/grpc block must keep gRPC down")
		assert.Empty(t, cfg.GRPC)
		assert.True(t, cfg.RESTOn, "unrelated REST transport must stay active")
		assert.True(t, ok)
	})

	t.Run("mcp_flag_and_env", func(t *testing.T) {
		t.Setenv("ze.mcp.listen", "127.0.0.1:8080")
		t.Setenv("ze.mcp.enabled", "1")
		env.ResetCache()

		plan := planMCPStartup(zeconfig.NewTree(), map[string]bool{blockPathMCP: true}, "127.0.0.1:8081", "tok", "test.conf")
		assert.Empty(t, plan.addrs, "dropped environment/mcp block must keep MCP down despite flags and env vars")
		assert.Nil(t, plan.sourceAccess)
	})
}

func TestEnvListenerEnforcesAllowFromWhenDisabledInConfig(t *testing.T) {
	t.Cleanup(env.ResetCache)

	tree := zeconfig.NewTree()
	policy := tree.GetOrCreateContainer("policy")
	ops := zeconfig.NewTree()
	ops.SetSlice("cidr", []string{"198.51.100.0/24"})
	policy.AddListEntry("address-group", "ops", ops)

	envTree := tree.GetOrCreateContainer("environment")
	web := envTree.GetOrCreateContainer("web")
	web.SetSlice("allow-from", []string{"@ops"})
	mcp := envTree.GetOrCreateContainer("mcp")
	mcp.SetSlice("allow-from", []string{"@ops"})
	api := envTree.GetOrCreateContainer("api-server")
	api.GetOrCreateContainer("rest").SetSlice("allow-from", []string{"@ops"})
	api.GetOrCreateContainer("grpc").SetSlice("allow-from", []string{"@ops"})

	t.Setenv("ze.web.enabled", "1")
	t.Setenv("ze.mcp.listen", "127.0.0.1:8080")
	t.Setenv("ze.api-server.rest.enabled", "1")
	t.Setenv("ze.api-server.grpc.enabled", "1")
	env.ResetCache()

	allowedIP := netip.MustParseAddr("198.51.100.42")
	refusedIP := netip.MustParseAddr("127.0.0.1")

	webPlan := planWebStartup(tree, nil, "", false, false, "test.conf")
	require.True(t, webPlan.enabled)
	require.Empty(t, webPlan.down)
	require.NotNil(t, webPlan.sourceAccess)
	assert.True(t, webPlan.sourceAccess.Allows(allowedIP))
	assert.False(t, webPlan.sourceAccess.Allows(refusedIP))

	mcpPlan := planMCPStartup(tree, nil, "", "", "test.conf")
	require.Equal(t, []string{"127.0.0.1:8080"}, mcpPlan.addrs)
	require.Empty(t, mcpPlan.down)
	require.NotNil(t, mcpPlan.sourceAccess)
	assert.True(t, mcpPlan.sourceAccess.Allows(allowedIP))
	assert.False(t, mcpPlan.sourceAccess.Allows(refusedIP))

	apiCfg, ok, down := planAPIListenersForStart(tree, nil)
	require.True(t, ok)
	require.Empty(t, down)
	restPol, grpcPol, polDown := buildAPISourceAccess(tree, &apiCfg, "test.conf")
	require.Empty(t, polDown)
	require.NotNil(t, restPol)
	require.NotNil(t, grpcPol)
	assert.True(t, restPol.Allows(allowedIP))
	assert.False(t, restPol.Allows(refusedIP))
	assert.True(t, grpcPol.Allows(allowedIP))
	assert.False(t, grpcPol.Allows(refusedIP))

	// Fail closed: an unresolved @missing reference must refuse to start.
	badTree := zeconfig.NewTree()
	badEnv := badTree.GetOrCreateContainer("environment")
	badEnv.GetOrCreateContainer("web").SetSlice("allow-from", []string{"@missing"})
	badEnv.GetOrCreateContainer("mcp").SetSlice("allow-from", []string{"@missing"})
	badAPI := badEnv.GetOrCreateContainer("api-server")
	badAPI.GetOrCreateContainer("rest").SetSlice("allow-from", []string{"@missing"})
	badAPI.GetOrCreateContainer("grpc").SetSlice("allow-from", []string{"@missing"})

	badWeb := planWebStartup(badTree, nil, "", false, false, "test.conf")
	assert.False(t, badWeb.enabled, "invalid allow-from must fail closed")
	assert.NotEmpty(t, badWeb.down)

	badMCP := planMCPStartup(badTree, nil, "", "", "test.conf")
	assert.Empty(t, badMCP.addrs, "invalid allow-from must fail closed")
	assert.NotEmpty(t, badMCP.down)

	badAPICfg, _, _ := planAPIListenersForStart(badTree, nil)
	badREST, badGRPC, badAPIDown := buildAPISourceAccess(badTree, &badAPICfg, "test.conf")
	assert.Nil(t, badREST)
	assert.Nil(t, badGRPC)
	assert.False(t, badAPICfg.RESTOn)
	assert.False(t, badAPICfg.GRPCOn)
	assert.Len(t, badAPIDown, 2)
}

func buildAllSurfacesPolicyTree(prefix string) *zeconfig.Tree {
	tree := zeconfig.NewTree()
	policy := tree.GetOrCreateContainer("policy")
	mgmt := zeconfig.NewTree()
	mgmt.SetSlice("cidr", []string{prefix})
	policy.AddListEntry("address-group", "mgmt", mgmt)

	envTree := tree.GetOrCreateContainer("environment")
	envTree.GetOrCreateContainer("ssh").SetSlice("allow-from", []string{"@mgmt"})
	envTree.GetOrCreateContainer("web").SetSlice("allow-from", []string{"@mgmt"})
	envTree.GetOrCreateContainer("mcp").SetSlice("allow-from", []string{"@mgmt"})
	envTree.GetOrCreateContainer("looking-glass").SetSlice("allow-from", []string{"@mgmt"})
	envTree.GetOrCreateContainer("gnmi").SetSlice("allow-from", []string{"@mgmt"})
	api := envTree.GetOrCreateContainer("api-server")
	api.GetOrCreateContainer("rest").SetSlice("allow-from", []string{"@mgmt"})
	api.GetOrCreateContainer("grpc").SetSlice("allow-from", []string{"@mgmt"})

	tree.GetOrCreateContainer("telemetry").GetOrCreateContainer("prometheus").SetSlice("allow-from", []string{"@mgmt"})
	tree.GetOrCreateContainer("bus").GetOrCreateContainer("hub").SetSlice("allow-from", []string{"@mgmt"})
	return tree
}

func TestPolicyOnlyReloadSwapsAllSurfaces(t *testing.T) {
	t.Cleanup(func() { clearActiveTelemetryExporter(nil) })

	sshSrv := &fakeSourceAccessServer{addrs: []string{"127.0.0.1:2222"}}
	webSrv := &fakeSourceAccessServer{addrs: []string{"127.0.0.1:3443"}}
	restSrv := &fakeSourceAccessServer{addrs: []string{"127.0.0.1:8081"}}
	grpcSrv := &fakeSourceAccessServer{addrs: []string{"127.0.0.1:50051"}}
	mcpSrv := &fakeSourceAccessServer{addrs: []string{"127.0.0.1:8080"}}
	lgSrv := &fakeSourceAccessServer{addrs: []string{"127.0.0.1:8082"}}
	gnmiSrv := &fakeGNMISourceAccess{}
	promCloser := &fakeTelemetryCloser{}
	pluginHub := &fakePluginHubTarget{listenHost: "192.0.2.1"}

	lm := newListenerMigrator()
	lm.setSSH(sshSrv)
	lm.setWeb(webSrv)
	lm.setREST(restSrv)
	lm.setGRPC(grpcSrv)
	lm.mcp = mcpSrv
	lm.setLG(lgSrv)
	lm.setGNMI(gnmiSrv)
	lm.setPluginHub(pluginHub)
	// Also test the BGP-path Prometheus discovery via activeTelemetryExporter.
	var closer io.Closer = promCloser
	recordActiveTelemetryExporter(closer)

	oldIP := netip.MustParseAddr("192.0.2.10")
	newIP := netip.MustParseAddr("198.51.100.10")

	bootTree := buildAllSurfacesPolicyTree("192.0.2.0/24")
	bootPolicies, err := buildHubSourceAccessPolicies(bootTree, lm.pluginHubListenHost())
	require.NoError(t, err)
	lm.applySourceAccess(bootPolicies)

	reloadedTree := buildAllSurfacesPolicyTree("198.51.100.0/24")
	candidatePolicies, err := buildHubSourceAccessPolicies(reloadedTree, lm.pluginHubListenHost())
	require.NoError(t, err)

	// Stage composed policy, then verify rollback restores boot policy.
	restore := lm.stageSourceAccessForMigration(candidatePolicies)
	assert.False(t, webSrv.policy().Allows(oldIP), "composed staging policy must refuse sources not in candidate")
	assert.False(t, webSrv.policy().Allows(newIP), "composed staging policy must refuse sources not in prior")
	restore()
	assert.True(t, webSrv.policy().Allows(oldIP), "rollback must restore prior policy")
	assert.False(t, webSrv.policy().Allows(newIP))

	// Now commit the policy-only reload and verify every surface swapped live.
	lm.applySourceAccess(candidatePolicies)

	surfaces := []struct {
		name string
		srv  *fakeSourceAccessServer
	}{
		{"ssh", sshSrv},
		{"web", webSrv},
		{"rest", restSrv},
		{"grpc", grpcSrv},
		{"mcp", mcpSrv},
		{"looking-glass", lgSrv},
		{"gnmi", &gnmiSrv.fakeSourceAccessServer},
		{"prometheus", &promCloser.fakeSourceAccessServer},
		{"plugin-hub", &pluginHub.fakeSourceAccessServer},
	}
	for _, tc := range surfaces {
		pol := tc.srv.policy()
		require.NotNil(t, pol, "%s must receive a source access policy", tc.name)
		assert.True(t, pol.Allows(newIP), "%s must admit the updated @mgmt prefix", tc.name)
		assert.False(t, pol.Allows(oldIP), "%s must refuse the retired @mgmt prefix", tc.name)
		assert.GreaterOrEqual(t, tc.srv.swapCount(), 2, "%s must be updated on reload", tc.name)
	}
	// Plugin hub acceptor must still always admit forked plugins on 127.0.0.1.
	assert.True(t, pluginHub.policy().Allows(netip.MustParseAddr("127.0.0.1")))
	assert.True(t, pluginHub.policy().Allows(netip.MustParseAddr("192.0.2.1")))
}

// TestPlanEarlyHubTransportSourceAccess verifies Phase 0 hub transport planning
// before ReadConfigForStart runs:
//   - no allow-from/deny-from keeps firstPass.Hub unchanged;
//   - valid lists (including @address-group resolved from policy beside unknown
//     external plugin roots) attach the compiled policy to HubConfig before bind;
//   - invalid lists (@missing, host bits, empty-only group) clear Servers so
//     Phase 0 uses the ephemeral loopback hub and never binds the configured port.
//
// VALIDATES: B2, AC-35 -- Phase 0 never binds a configured bus/hub/server wide open or with a broken list.
// PREVENTS: source-access-start-hub-dropped.ci port leak and pre-accept open window on bus/hub/server.
func TestPlanEarlyHubTransportSourceAccess(t *testing.T) {
	t.Parallel()

	t.Run("no_lists_keeps_configured_server", func(t *testing.T) {
		t.Parallel()
		raw := `
bus {
	hub {
		server local {
			ip 127.0.0.1;
			port 19001;
			secret "hub-early-transport-test-secret-0001";
		}
	}
}
`
		fp, err := zeconfig.FirstPass(raw, "", nil)
		require.NoError(t, err)
		hubCfg, pol := planEarlyHubTransport(fp, raw)
		require.Len(t, hubCfg.Servers, 1)
		assert.Equal(t, uint16(19001), hubCfg.Servers[0].Port)
		assert.Nil(t, pol)
	})

	t.Run("valid_group_attaches_policy_beside_unknown_root", func(t *testing.T) {
		t.Parallel()
		raw := `
acme-external-root {
	setting "ignored-in-phase-0";
}
policy {
	address-group ops {
		cidr [ 192.0.2.0/24 ];
	}
}
bus {
	hub {
		allow-from [ @ops ];
		server local {
			ip 127.0.0.1;
			port 19002;
			secret "hub-early-transport-test-secret-0002";
		}
	}
}
`
		fp, err := zeconfig.FirstPass(raw, "", nil)
		require.NoError(t, err)
		hubCfg, pol := planEarlyHubTransport(fp, raw)
		require.Len(t, hubCfg.Servers, 1)
		assert.Equal(t, uint16(19002), hubCfg.Servers[0].Port)
		require.NotNil(t, pol)
		assert.Same(t, pol, hubCfg.SourceAccess)
		assert.True(t, pol.Allows(netip.MustParseAddr("192.0.2.10")))
		assert.True(t, pol.Allows(netip.MustParseAddr("127.0.0.1")), "forked plugins stay admitted")
		assert.False(t, pol.Allows(netip.MustParseAddr("127.0.0.2")), "non-forked loopback remains filtered")
		assert.False(t, pol.Allows(netip.MustParseAddr("198.51.100.1")))
	})

	invalidCases := []struct {
		name string
		raw  string
	}{
		{
			name: "unknown_group",
			raw: `
bus {
	hub {
		allow-from [ @missing ];
		server local {
			ip 127.0.0.1;
			port 19003;
			secret "hub-early-transport-test-secret-0003";
		}
	}
}
`,
		},
		{
			name: "host_bits",
			raw: `
bus {
	hub {
		allow-from [ 192.0.2.1/24 ];
		server local {
			ip 127.0.0.1;
			port 19004;
			secret "hub-early-transport-test-secret-0004";
		}
	}
}
`,
		},
		{
			name: "empty_only_group",
			raw: `
policy {
	address-group empty-ops {
	}
}
bus {
	hub {
		allow-from [ @empty-ops ];
		server local {
			ip 127.0.0.1;
			port 19005;
			secret "hub-early-transport-test-secret-0005";
		}
	}
}
`,
		},
	}

	for _, tc := range invalidCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			fp, err := zeconfig.FirstPass(tc.raw, "", nil)
			require.NoError(t, err)
			hubCfg, pol := planEarlyHubTransport(fp, tc.raw)
			assert.Empty(t, hubCfg.Servers, "invalid bus/hub list must not bind configured server in Phase 0")
			assert.Nil(t, pol)
		})
	}
}

// TestBuildBootHubSourceAccessPoliciesIsolatesBrokenSurface verifies that one
// unbuildable hub service block at startup does not discard activeSourceAccess
// for healthy sibling services, so subsequent reloads still stage fail-closed
// intersections for every running service.
//
// VALIDATES: I2 -- per-surface startup policy seeding preserves sibling boot policies.
// PREVENTS: One broken service causing lm.activeSourceAccess to stay nil for healthy services.
func TestBuildBootHubSourceAccessPoliciesIsolatesBrokenSurface(t *testing.T) {
	t.Parallel()

	tree := zeconfig.NewTree()
	envTree := tree.GetOrCreateContainer("environment")
	envTree.GetOrCreateContainer("web").SetSlice("allow-from", []string{"@missing"})
	envTree.GetOrCreateContainer("ssh").SetSlice("allow-from", []string{"192.0.2.0/24"})
	envTree.GetOrCreateContainer("mcp").SetSlice("allow-from", []string{"192.0.2.0/24"})

	_, strictErr := buildHubSourceAccessPolicies(tree, "")
	require.Error(t, strictErr, "strict reload builder must fail when any surface is invalid")

	boot := buildBootHubSourceAccessPolicies(tree, "")
	require.NotNil(t, boot)
	assert.Nil(t, boot.web, "broken web surface leaves only its own boot slot nil")
	require.NotNil(t, boot.ssh, "healthy ssh surface keeps its boot policy")
	require.NotNil(t, boot.mcp, "healthy mcp surface keeps its boot policy")

	oldIP := netip.MustParseAddr("192.0.2.10")
	newIP := netip.MustParseAddr("198.51.100.10")
	assert.True(t, boot.ssh.Allows(oldIP))
	assert.False(t, boot.ssh.Allows(newIP))

	sshSrv := &fakeSourceAccessServer{addrs: []string{"127.0.0.1:2222"}}
	mcpSrv := &fakeSourceAccessServer{addrs: []string{"127.0.0.1:8080"}}
	lm := newListenerMigrator()
	lm.setSSH(sshSrv)
	lm.mcp = mcpSrv
	lm.setActiveSourceAccess(boot)

	candidateTree := buildAllSurfacesPolicyTree("198.51.100.0/24")
	candidate, err := buildHubSourceAccessPolicies(candidateTree, "")
	require.NoError(t, err)

	restore := lm.stageSourceAccessForMigration(candidate)
	require.NotNil(t, sshSrv.policy())
	require.NotNil(t, mcpSrv.policy())
	assert.False(t, sshSrv.policy().Allows(oldIP), "staged intersection refuses source absent from candidate")
	assert.False(t, sshSrv.policy().Allows(newIP), "staged intersection refuses source absent from boot policy")
	assert.False(t, mcpSrv.policy().Allows(oldIP))
	assert.False(t, mcpSrv.policy().Allows(newIP))

	restore()
	assert.True(t, sshSrv.policy().Allows(oldIP), "rollback restores healthy ssh boot policy")
	assert.False(t, sshSrv.policy().Allows(newIP))
	assert.True(t, mcpSrv.policy().Allows(oldIP), "rollback restores healthy mcp boot policy")
	assert.False(t, mcpSrv.policy().Allows(newIP))
}

// TestPlanSSHStartupEnabledGate verifies planSSHStartup and startHubManagement
// respect environment/ssh/enabled (default false) across absent, explicit
// false, omitted enabled with endpoints, and explicit true, while ephemeral
// SSH still enforces configured source-access lists on disabled/omitted blocks.
// VALIDATES: SSH does not start when enabled is false or omitted; ephemeral SSH
// enforces allow-from/deny-from and fails closed on invalid lists.
// PREVENTS: set environment ssh enabled false or omitted enabled starting SSH.
func TestPlanSSHStartupEnabledGate(t *testing.T) {
	t.Cleanup(env.ResetCache)
	t.Setenv("ze.ssh.ephemeral", "")
	env.ResetCache()

	buildSSH := func(enabled, ip, port string, allow, deny []string) *zeconfig.Tree {
		tree := zeconfig.NewTree()
		sshNode := tree.GetOrCreateContainer("environment").GetOrCreateContainer("ssh")
		if enabled != "" {
			sshNode.Set("enabled", enabled)
		}
		if ip != "" || port != "" {
			entry := zeconfig.NewTree()
			if ip != "" {
				entry.Set("ip", ip)
			}
			if port != "" {
				entry.Set("port", port)
			}
			sshNode.AddListEntry("server", "mgmt", entry)
		}
		if len(allow) > 0 {
			sshNode.SetSlice("allow-from", allow)
		}
		if len(deny) > 0 {
			sshNode.SetSlice("deny-from", deny)
		}
		return tree
	}

	cases := []struct {
		name      string
		tree      *zeconfig.Tree
		wantStart bool
		wantAddr  string
	}{
		{name: "absent_block", tree: zeconfig.NewTree(), wantStart: false},
		{name: "explicit_false_bare", tree: buildSSH("false", "", "", nil, nil), wantStart: false},
		{name: "explicit_false_loopback", tree: buildSSH("false", "127.0.0.1", "2222", nil, nil), wantStart: false},
		{name: "explicit_false_nonloopback", tree: buildSSH("false", "192.0.2.10", "2222", nil, nil), wantStart: false},
		{name: "omitted_enabled_loopback", tree: buildSSH("", "127.0.0.1", "2222", nil, nil), wantStart: false},
		{name: "omitted_enabled_nonloopback", tree: buildSSH("", "192.0.2.10", "2222", nil, nil), wantStart: false},
		{name: "explicit_true_bare", tree: buildSSH("true", "", "", nil, nil), wantStart: true},
		{name: "explicit_true_nonloopback", tree: buildSSH("true", "192.0.2.10", "2222", nil, nil), wantStart: true, wantAddr: "192.0.2.10:2222"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg, pol, down := planSSHStartup(tc.tree, false, true, "test.conf")
			assert.Nil(t, down)
			assert.Equal(t, tc.wantStart, cfg.HasConfig)
			assert.Equal(t, tc.wantAddr, cfg.Listen)
			if !tc.wantStart {
				assert.Nil(t, pol)
			}

			resetAAABundleForTest(t)
			prevBuild := sshBuild
			built := false
			sshBuild = func(*sshBuildInputs) sshServer {
				built = true
				return authWiringSSHServer{}
			}
			t.Cleanup(func() { sshBuild = prevBuild })

			_ = startHubManagement(nil, hubManagementConfig{
				ConfigTree: tc.tree,
				Mutations:  &configMutationOwner{},
			}, nil)
			assert.Equal(t, tc.wantStart, built)
		})
	}

	t.Run("ephemeral_enforces_source_access_when_disabled", func(t *testing.T) {
		ephemeralPath := filepath.Join(t.TempDir(), "ssh-ephemeral-disabled")
		t.Setenv("ze.ssh.ephemeral", ephemeralPath)
		env.ResetCache()

		tree := buildSSH("false", "192.0.2.10", "2222", []string{"198.51.100.0/24"}, []string{"198.51.100.9/32"})
		cfg, pol, down := planSSHStartup(tree, false, true, "test.conf")
		require.Nil(t, down)
		require.True(t, cfg.HasConfig)
		assert.Equal(t, "127.0.0.1:0", cfg.Listen)
		require.NotNil(t, pol)
		assert.True(t, pol.Allows(netip.MustParseAddr("198.51.100.10")))
		assert.False(t, pol.Allows(netip.MustParseAddr("198.51.100.9")))
		assert.False(t, pol.Allows(netip.MustParseAddr("127.0.0.1")))

		badTree := buildSSH("false", "", "", []string{"@missing"}, nil)
		badCfg, badPol, badDown := planSSHStartup(badTree, false, true, "test.conf")
		assert.False(t, badCfg.HasConfig, "invalid allow-from must fail closed for ephemeral SSH")
		assert.Nil(t, badPol)
		require.NotNil(t, badDown)
	})
}
