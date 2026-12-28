// Design: docs/architecture/rsvpte/mpls-rsvp-te.md -- facility-backup bypass refusal on the VPP data plane.
// Related: yang/ze-rsvp-te-conf.yang -- list bypass carries ze:backend "kernel".

package rsvpte

import (
	"errors"
	"net"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/cli"
	"github.com/ze-software/ze/internal/component/config"
	_ "github.com/ze-software/ze/internal/component/iface/yang"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/diagnostic"
)

const (
	testBackendKernel   = "kernel"
	testBackendVPP      = "vpp"
	testConfigPath      = "test.conf"
	testBypassPath      = "/rsvp-te/bypass/bp1"
	testSupportedKernel = "supported: kernel"
	testFixKernel       = "set interface backend kernel"
	testIfaceRoot       = "interface"
	testBackendLeaf     = "backend"
	testBypassNode      = "bypass"
	testTunnelNode      = "tunnel"
	testSetPrefix       = "set "
)

// isolateRSVPTEBackendRegistry snapshots the global plugin registry and leaves
// only the real rsvp-te registration plus minimal interface, sysctl, and vpp
// registrations with deterministic kernel/vpp backends registered on interface.
func isolateRSVPTEBackendRegistry(t *testing.T) {
	t.Helper()

	_, err := config.YANGSchema()
	require.NoError(t, err, "warm YANG schema")

	rsvpReg := registry.Lookup(Namespace)
	require.NotNil(t, rsvpReg, "rsvp-te registration missing")

	savedCLI := config.CommandLinePlugins()
	snap := registry.Snapshot()
	registry.Reset()
	config.RecordCommandLinePlugins(nil)
	t.Cleanup(func() {
		registry.Restore(snap)
		config.RecordCommandLinePlugins(savedCLI)
	})

	require.NoError(t, registry.Register(registry.Registration{
		Name:                 testIfaceRoot,
		Description:          "stub interface selector for rsvp-te backend test",
		ConfigRoots:          []string{testIfaceRoot},
		OptionalDependencies: []string{testBackendVPP},
		ConfigNeeds: []registry.ConfigNeed{{
			Path:      []string{testIfaceRoot, testBackendLeaf},
			Value:     testBackendVPP,
			Providers: []string{testBackendVPP},
		}},
		DataPlaneSelector: &registry.DataPlaneSelector{
			LeafPath:           "/interface/backend",
			Roots:              []string{testIfaceRoot},
			SelectsDataPlane:   true,
			RegisteredBackends: func() []string { return []string{testBackendKernel, testBackendVPP} },
		},
		RunEngine:  func(net.Conn) int { return 0 },
		CLIHandler: func([]string) int { return 0 },
	}))
	require.NoError(t, registry.Register(*rsvpReg))
	require.NoError(t, registry.Register(registry.Registration{
		Name:        "sysctl",
		Description: "stub sysctl provider for rsvp-te backend test",
		RunEngine:   func(net.Conn) int { return 0 },
		CLIHandler:  func([]string) int { return 0 },
	}))
	require.NoError(t, registry.Register(registry.Registration{
		Name:        testBackendVPP,
		Description: "stub vpp provider for rsvp-te backend test",
		RunEngine:   func(net.Conn) int { return 0 },
		CLIHandler:  func([]string) int { return 0 },
	}))
}

func findDataPlaneDoctorCheck(t *testing.T) diagnostic.DoctorCheck {
	t.Helper()
	for _, check := range diagnostic.DoctorChecks() {
		if check.Name == "dataplane-compatibility" {
			return check
		}
	}
	t.Fatal("dataplane-compatibility doctor check not registered")
	return diagnostic.DoctorCheck{}
}

func completionTextsForTest(completions []cli.Completion) []string {
	out := make([]string, len(completions))
	for i := range completions {
		out[i] = completions[i].Text
	}
	return out
}

// VALIDATES: spec-rsvpte-vpp-dataplane AC-1 and AC-2 -- ze:backend "kernel" on
// rsvp-te/bypass causes LoadConfig, LoadReloadConfig, VerifyPluginConfig, and
// dataplane-compatibility doctor check to refuse rsvp-te bypass under
// interface { backend vpp } naming /rsvp-te/bypass and kernel, hides rsvp-te
// bypass from VPP CLI completion, keeps rsvp-te tunnel fast-reroute accepted on
// vpp and bypass accepted on kernel, and causes LoadConfigForStart to prune
// only rsvp-te/bypass while keeping remaining rsvp-te tunnels active and
// emitting an ExcludedDataPlane entry.
// PREVENTS: unroutable facility-backup bypass contexts slipping past config
// validate/commit/reload on VPP, or start-time exclusion dropping the whole
// rsvp-te block instead of only rsvp-te/bypass.
func TestRSVPTEBypassRefusedOnVPPBackend(t *testing.T) {
	const vppBypassCfg = `
interface {
	backend vpp;
}
rsvp-te {
	router-id 10.0.0.1;
	tunnel t1 {
		destination 10.0.0.9;
		tunnel-id 1;
		explicit-route 1 {
			address 10.0.0.5/32;
		}
		fast-reroute {
			backup facility;
			node-protection false;
		}
	}
	bypass bp1 {
		merge-point 10.0.0.5;
		explicit-route 1 {
			address 10.1.0.5/32;
		}
	}
}
`
	const vppBypassOnlyCfg = `
interface {
	backend vpp;
}
rsvp-te {
	bypass bp1 {
		merge-point 10.0.0.5;
		explicit-route 1 {
			address 10.1.0.5/32;
		}
	}
}
`
	const vppFRRCfg = `
interface {
	backend vpp;
}
rsvp-te {
	router-id 10.0.0.1;
	tunnel t1 {
		destination 10.0.0.9;
		tunnel-id 1;
		explicit-route 1 {
			address 10.0.0.5/32;
		}
		fast-reroute {
			backup facility;
			node-protection true;
		}
	}
}
`
	const kernelBypassCfg = `
interface {
	backend kernel;
}
rsvp-te {
	router-id 10.0.0.1;
	bypass bp1 {
		merge-point 10.0.0.5;
		explicit-route 1 {
			address 10.1.0.5/32;
		}
	}
}
`

	isolateRSVPTEBackendRegistry(t)
	doctorCheck := findDataPlaneDoctorCheck(t)

	t.Run("validate verify reload and doctor refuse rsvp-te bypass on vpp", func(t *testing.T) {
		_, err := config.LoadConfig(vppBypassCfg, testConfigPath, nil)
		require.Error(t, err)
		assert.Contains(t, err.Error(), testBypassPath)
		assert.Contains(t, err.Error(), testSupportedKernel)
		assert.Contains(t, err.Error(), testFixKernel)

		_, reloadErr := config.LoadReloadConfig(vppBypassCfg, testConfigPath, nil, nil)
		require.Error(t, reloadErr)
		assert.Contains(t, reloadErr.Error(), testBypassPath)
		assert.Contains(t, reloadErr.Error(), testSupportedKernel)
		assert.Contains(t, reloadErr.Error(), testFixKernel)

		tree, parseErr := config.ParseTreeForValidation(vppBypassCfg)
		require.NoError(t, parseErr)
		verifyErr := errors.Join(config.VerifyPluginConfig(tree)...)
		require.Error(t, verifyErr)
		assert.Contains(t, verifyErr.Error(), testBypassPath)
		assert.Contains(t, verifyErr.Error(), testSupportedKernel)

		diags := doctorCheck.Check(diagnostic.DoctorCheckContext{Tree: tree})
		require.Len(t, diags, 1)
		assert.Equal(t, config.CodeDoctorDataPlaneMismatch, diags[0].Code)
		assert.Equal(t, diagnostic.SeverityError, diags[0].Severity)
		assert.Contains(t, diags[0].Message, testBypassPath)
		assert.Contains(t, diags[0].Message, testBackendKernel)
		assert.Equal(t, testFixKernel, diags[0].Fix)
	})

	t.Run("accepts tunnel fast-reroute on vpp and bypass on kernel", func(t *testing.T) {
		for name, cfgText := range map[string]string{
			"vpp tunnel fast-reroute": vppFRRCfg,
			"kernel bypass":           kernelBypassCfg,
		} {
			t.Run(name, func(t *testing.T) {
				_, err := config.LoadConfig(cfgText, testConfigPath, nil)
				require.NoError(t, err)

				_, reloadErr := config.LoadReloadConfig(cfgText, testConfigPath, nil, nil)
				require.NoError(t, reloadErr)

				tree, parseErr := config.ParseTreeForValidation(cfgText)
				require.NoError(t, parseErr)
				assert.Empty(t, config.VerifyPluginConfig(tree))
				assert.Empty(t, doctorCheck.Check(diagnostic.DoctorCheckContext{Tree: tree}))
			})
		}
	})

	t.Run("LoadConfigForStart excludes only rsvp-te bypass on vpp", func(t *testing.T) {
		res, err := config.LoadConfigForStart(vppBypassCfg, testConfigPath, []string{"ze.rsvp-te"})
		require.NoError(t, err)

		require.Len(t, res.ExcludedDataPlane, 1)
		assert.Contains(t, res.ExcludedDataPlane[0].Problem, testBypassPath)
		assert.Contains(t, res.ExcludedDataPlane[0].Problem, testSupportedKernel)
		assert.Contains(t, res.ExcludedDataPlane[0].Why, `ze:backend "kernel"`)
		assert.Equal(t, testFixKernel, res.ExcludedDataPlane[0].Fix)

		rsvpRoot := res.Tree.GetContainer(Namespace)
		require.NotNil(t, rsvpRoot, "remaining rsvp-te tree must stay active")
		assert.Empty(t, rsvpRoot.GetList(testBypassNode), "rsvp-te bypass must be excluded")

		routerID, ok := rsvpRoot.Get("router-id")
		require.True(t, ok)
		assert.Equal(t, "10.0.0.1", routerID)

		tunnels := rsvpRoot.GetList(testTunnelNode)
		require.Contains(t, tunnels, "t1", "tunnel t1 must remain active")
		require.NotNil(t, tunnels["t1"].GetContainer("fast-reroute"), "tunnel fast-reroute must remain active")

		hasRSVPTE := slices.ContainsFunc(res.Plugins, func(p plugin.PluginConfig) bool {
			return p.Name == Namespace || p.CompiledPlugin == Namespace
		})
		assert.True(t, hasRSVPTE, "rsvp-te plugin must remain active")

		onlyRes, onlyErr := config.LoadConfigForStart(vppBypassOnlyCfg, testConfigPath, nil)
		require.NoError(t, onlyErr)
		require.Len(t, onlyRes.ExcludedDataPlane, 1)
		assert.Contains(t, onlyRes.ExcludedDataPlane[0].Problem, testBypassPath)
		if root := onlyRes.Tree.GetContainer(Namespace); root != nil {
			assert.Empty(t, root.GetList(testBypassNode))
		}
	})

	t.Run("CLI completion hides rsvp-te bypass on vpp and shows it on kernel", func(t *testing.T) {
		completer, err := cli.NewCompleter()
		require.NoError(t, err)

		vppTree := config.NewTree()
		vppTree.GetOrCreateContainer(testIfaceRoot).Set(testBackendLeaf, testBackendVPP)

		vppSet := completionTextsForTest(completer.Complete(vppTree, testSetPrefix, []string{Namespace}))
		assert.NotContains(t, vppSet, testBypassNode, "bypass must be hidden under backend vpp")
		assert.Contains(t, vppSet, testTunnelNode, "tunnel must remain visible under backend vpp")
		assert.Contains(t, vppSet, testIfaceRoot)
		assert.Contains(t, vppSet, "router-id")

		vppEdit := completionTextsForTest(completer.Complete(vppTree, "edit ", []string{Namespace}))
		assert.NotContains(t, vppEdit, testBypassNode, "bypass must be hidden from edit mode under backend vpp")
		assert.Contains(t, vppEdit, testTunnelNode)

		vppTunnel := completionTextsForTest(completer.Complete(vppTree, testSetPrefix, []string{Namespace, testTunnelNode, "t1"}))
		assert.Contains(t, vppTunnel, "fast-reroute", "tunnel fast-reroute must remain visible under backend vpp")

		kernelTree := config.NewTree()
		kernelTree.GetOrCreateContainer(testIfaceRoot).Set(testBackendLeaf, testBackendKernel)

		kernelSet := completionTextsForTest(completer.Complete(kernelTree, testSetPrefix, []string{Namespace}))
		assert.Contains(t, kernelSet, testBypassNode, "bypass must be shown under backend kernel")
		assert.Contains(t, kernelSet, testTunnelNode)
	})
}
