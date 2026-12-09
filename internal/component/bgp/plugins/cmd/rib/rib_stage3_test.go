// Design: docs/architecture/api/commands.md -- Stage 3 show bgp rib unification
// Related: rib.go, yang/ze-rib-cmd.yang
package rib

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	configyang "github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/config/yang/compiler"
	"github.com/ze-software/ze/internal/component/config/yang/coreyang"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/process"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/opererr"
)

func loadStage3RibYANG(t *testing.T) *configyang.Resolved {
	t.Helper()
	src, err := os.ReadFile(filepath.Join("yang", "ze-rib-cmd.yang"))
	require.NoError(t, err, "read yang/ze-rib-cmd.yang")
	loader := compiler.NewLoader()
	require.NoError(t, loader.AddModuleSources(coreyang.ZeTypes, coreyang.ZeExtensions), "load embedded YANG core modules")
	require.NoError(t, loader.AddModuleFromText("ze-rib-cmd", string(src)), "load ze-rib-cmd.yang")
	schema, err := loader.Resolve()
	require.NoError(t, err, "resolve ze-rib-cmd.yang")
	return schema
}

// TestShowBGPRIBUnifiedLimitAndBestWiring verifies that show bgp rib declares
// all 11 keyed limit filters, Stage 3 view/override pipe operations, address
// fields, child boundary isolation for rpf, and actionable refusals for every
// retired show bgp rib subpath.
func TestShowBGPRIBUnifiedLimitAndBestWiring(t *testing.T) {
	filters := command.PipeFiltersForCommand(cmdRibShow)
	require.NotEmpty(t, filters)

	byName := make(map[string]command.PipeFilter, len(filters))
	for _, f := range filters {
		byName[f.Name] = f
	}

	limitFilter, ok := byName[pipeOpLimit]
	require.True(t, ok, "show bgp rib must declare keyed limit pipe filter")
	assert.Equal(t, command.ArgText, limitFilter.Argument)
	assert.ElementsMatch(t, []string{
		"peer", "family", "prefix", "exact", "covering",
		"path", "regexp", "community", "community-list", "as-path-list", "protocol",
	}, limitFilter.Keys)

	for _, wantOp := range []string{
		pipeOpReceived, pipeOpAdvertised, pipeOpSent, pipeOpSentReceived, pipeOpCandidates,
		pipeOpBest, pipeOpReason, pipeOpAdjRIBIn, pipeOpPrePolicy,
		pipeOpStatus, pipeOpSummary, pipeOpCount, pipeOpFirst, pipeOpLast, pipeOpMatch,
		pipeOpDepth, pipeOpRecursive,
	} {
		assert.Contains(t, byName, wantOp, "show bgp rib must declare pipe operation %q", wantOp)
	}

	for _, retiredOp := range []string{
		"family", "prefix", "exact", "covering", "path", "aspath",
		"regexp", "community", "community-list", "as-path-list", "detail",
	} {
		assert.NotContains(t, byName, retiredOp, "retired bare filter %q must not be registered on show bgp rib", retiredOp)
	}

	shape, hasShape := command.ShapeForCommand(cmdRibShow)
	require.True(t, hasShape)
	assert.Equal(t, command.ShapeTab, shape)
	assert.Equal(t, []string{"address", "peer", "best-peer", "next-hop"}, command.AddressFieldsForCommand(cmdRibShow))
	assert.Empty(t, command.PipeFiltersForCommand(cmdRibRPF), "show bgp rib rpf must remain isolated by RegisterChildBoundary")

	// Retired RPCs must not remain registered.
	registered := make(map[string]bool)
	for _, reg := range pluginserver.AllBuiltinRPCs() {
		registered[reg.WireMethod] = true
	}
	assert.True(t, registered["ze-bgp:rib-routes"])
	assert.True(t, registered["ze-bgp:rib-rpf"])
	for _, retiredRPC := range []string{
		"ze-bgp:rib-status", "ze-bgp:rib-best", "ze-bgp:rib-best-status",
		"ze-bgp:rib-protocol", "ze-bgp:peer-rib",
	} {
		assert.False(t, registered[retiredRPC], "retired RPC %q must not remain registered", retiredRPC)
	}

	// Retired YANG command nodes must not remain declared.
	root := configyang.BuildCommandTree(loadStage3RibYANG(t))
	assert.NotNil(t, command.FindNode(root, []string{"show", "bgp", "rib"}))
	assert.NotNil(t, command.FindNode(root, []string{"show", "bgp", "rib", "rpf"}))
	for _, retiredPath := range [][]string{
		{"show", "bgp", "rib", "status"},
		{"show", "bgp", "rib", "best"},
		{"show", "bgp", "rib", "best", "status"},
		{"show", "bgp", "rib", "protocol"},
		{"show", "bgp", "rib", "commands"},
		{"show", "bgp", "rib", "events"},
		{"show", "bgp", "rib", "help"},
	} {
		assert.Nil(t, command.FindNode(root, retiredPath), "retired path %v must not exist in ze-rib-cmd.yang", retiredPath)
	}

	// Retired subpaths passed to forwardRibRoutes return actionable opererr with Stage 3 fix.
	retiredCases := []struct {
		tokens  []string
		wantFix string
	}{
		{[]string{"status"}, "show bgp rib | status"},
		{[]string{"best"}, "show bgp rib | best"},
		{[]string{"best", "status"}, "show bgp rib | best | status"},
		{[]string{"protocol", "bmp"}, "show bgp rib | limit protocol bmp"},
		{[]string{"commands"}, `show command help "show bgp rib"`},
		{[]string{"events"}, `show command help "show bgp rib"`},
		{[]string{"help"}, `show command help "show bgp rib"`},
	}
	for _, tc := range retiredCases {
		t.Run(strings.Join(tc.tokens, "_"), func(t *testing.T) {
			validated, err := command.ValidateArgs(tc.tokens, nil, nil)
			require.NoError(t, err)
			resp, fwdErr := forwardRibRoutes(&pluginserver.CommandContext{}, validated)
			require.Error(t, fwdErr)
			require.NotNil(t, resp)
			assert.Equal(t, plugin.StatusError, resp.Status)
			var oe *opererr.Error
			require.True(t, errors.As(fwdErr, &oe), "retired subpath refusal must be an opererr")
			assert.Contains(t, oe.Fix(), tc.wantFix)
		})
	}
}

// TestShowBGPRIBAdjRIBInForwardingWiring verifies that forwardRibRoutes routes
// | adj-rib-in, | pre-policy, and | adj-rib-in | status/summary to the three
// hidden bgp-adj-rib-in internal plumbing commands, returns an actionable
// opererr naming bgp-adj-rib-in when absent, and routes standard views to
// bgp-rib.
func TestShowBGPRIBAdjRIBInForwardingWiring(t *testing.T) {
	newServer := func(t *testing.T, pluginName string, cmds ...string) *pluginserver.Server {
		t.Helper()
		srv, err := pluginserver.NewServer(&pluginserver.ServerConfig{}, nil)
		require.NoError(t, err)
		if pluginName != "" && len(cmds) > 0 {
			proc := process.NewProcess(plugin.PluginConfig{Name: pluginName})
			defs := make([]pluginserver.CommandDef, len(cmds))
			for i, name := range cmds {
				defs[i] = pluginserver.CommandDef{Name: name}
			}
			for _, res := range srv.Dispatcher().Registry().Register(proc, defs) {
				require.True(t, res.OK, "register %s: %s", res.Name, res.Error)
			}
		}
		return srv
	}

	dispatch := func(t *testing.T, srv *pluginserver.Server, ops ...command.PipeOperation) (*plugin.Response, error) {
		t.Helper()
		ctx := &pluginserver.CommandContext{
			Server: srv,
			Sender: plugin.OperatorSender(),
		}
		validated, err := command.ValidateArgs(nil, nil, nil)
		require.NoError(t, err)
		validated = validated.WithPipeOperations(ops)
		return forwardRibRoutes(ctx, validated)
	}

	// Absent bgp-adj-rib-in must return an actionable opererr naming bgp-adj-rib-in.
	absentCases := []struct {
		name string
		ops  []command.PipeOperation
	}{
		{"adj-rib-in", []command.PipeOperation{{Name: pipeOpAdjRIBIn}}},
		{"pre-policy", []command.PipeOperation{{Name: pipeOpPrePolicy}}},
		{"adj-rib-in-status", []command.PipeOperation{{Name: pipeOpAdjRIBIn}, {Name: pipeOpStatus}}},
		{"adj-rib-in-summary", []command.PipeOperation{{Name: pipeOpAdjRIBIn}, {Name: pipeOpSummary}}},
	}
	for _, tc := range absentCases {
		t.Run("absent_"+tc.name, func(t *testing.T) {
			srv := newServer(t, "", nil...)
			resp, err := dispatch(t, srv, tc.ops...)
			require.Error(t, err)
			require.NotNil(t, resp)
			assert.Equal(t, plugin.StatusError, resp.Status)
			var oe *opererr.Error
			require.True(t, errors.As(err, &oe), "absent bgp-adj-rib-in must return opererr")
			assert.Contains(t, oe.Problem(), "bgp-adj-rib-in")
			assert.Contains(t, oe.Fix(), "bgp-adj-rib-in")
		})
	}

	// Registering each single target command proves the exact forwarding target:
	// the call reaches routeToProcess and stops at ErrPluginProcessNotRunning
	// instead of ErrUnknownCommand / bgp-adj-rib-in absent error.
	targetCases := []struct {
		name       string
		pluginName string
		targetCmd  string
		ops        []command.PipeOperation
	}{
		{"adj-rib-in", "bgp-adj-rib-in", cmdAdjRIBInQueryRoutes, []command.PipeOperation{{Name: pipeOpAdjRIBIn}}},
		{"pre-policy", "bgp-adj-rib-in", cmdAdjRIBInQueryPrePolicy, []command.PipeOperation{{Name: pipeOpPrePolicy}}},
		{"adj-rib-in-status", "bgp-adj-rib-in", cmdAdjRIBInQueryStatus, []command.PipeOperation{{Name: pipeOpAdjRIBIn}, {Name: pipeOpStatus}}},
		{"adj-rib-in-summary", "bgp-adj-rib-in", cmdAdjRIBInQueryStatus, []command.PipeOperation{{Name: pipeOpAdjRIBIn}, {Name: pipeOpSummary}}},
		{"rib-default", "bgp-rib", cmdRibShow, nil},
		{"rib-best", "bgp-rib", cmdRibShow, []command.PipeOperation{{Name: pipeOpBest}}},
		{"rib-status", "bgp-rib", cmdRibShow, []command.PipeOperation{{Name: pipeOpStatus}}},
	}
	for _, tc := range targetCases {
		t.Run("target_"+tc.name, func(t *testing.T) {
			srv := newServer(t, tc.pluginName, tc.targetCmd)
			_, err := dispatch(t, srv, tc.ops...)
			require.ErrorIs(t, err, pluginserver.ErrPluginProcessNotRunning, "expected forwarding to %s", tc.targetCmd)
		})
	}
}

// TestShowBGPRIBRPFYANGLeaves verifies that show bgp rib rpf declares
// mandatory keyword-only family and address leaves with no source leaf,
// rejects undeclared positional arguments, and forwards the bound leaves to
// bgp-rib.
func TestShowBGPRIBRPFYANGLeaves(t *testing.T) {
	schema := loadStage3RibYANG(t)
	argDefs := configyang.PathToArgDefs(schema)
	rpfDefs := argDefs[cmdRibRPF]
	require.Len(t, rpfDefs, 2, "show bgp rib rpf must declare exactly two leaves: family and address")

	leafNames := make([]string, 0, len(rpfDefs))
	for _, def := range rpfDefs {
		leafNames = append(leafNames, def.Name())
		assert.True(t, def.Mandatory(), "leaf %q must be mandatory", def.Name())
		assert.True(t, def.KeywordOnly(), "leaf %q must be keyword-only", def.Name())
	}
	assert.ElementsMatch(t, []string{rpfFamilyLeaf, rpfAddressLeaf}, leafNames)
	assert.False(t, slices.Contains(leafNames, "source"), "show bgp rib rpf must not declare a source leaf")

	// Undeclared positional arguments are rejected by YANG validation.
	_, err := command.ValidateArgs([]string{"ipv4/unicast", "192.0.2.1"}, rpfDefs, nil)
	require.Error(t, err, "positional arguments must be rejected for show bgp rib rpf")

	// Missing mandatory leaf is rejected.
	_, err = command.ValidateArgs([]string{"family", "ipv4/unicast"}, rpfDefs, nil)
	require.Error(t, err, "missing mandatory address leaf must be rejected")

	// Unknown leaf name (source) is rejected.
	_, err = command.ValidateArgs([]string{"family", "ipv4/unicast", "source", "192.0.2.1"}, rpfDefs, nil)
	require.Error(t, err, "undeclared source leaf must be rejected")

	// Valid keyword-only leaves pass and forward to bgp-rib.
	validated, err := command.ValidateArgs([]string{"family", "ipv4/unicast", "address", "192.0.2.1"}, rpfDefs, nil)
	require.NoError(t, err)
	fam, ok := validated.Value(rpfFamilyLeaf)
	require.True(t, ok)
	assert.Equal(t, "ipv4/unicast", fam)
	addr, ok := validated.Value(rpfAddressLeaf)
	require.True(t, ok)
	assert.Equal(t, "192.0.2.1", addr)

	// Calling forwardRibRPF without bound leaves returns an opererr.
	emptyValidated, err := command.ValidateArgs(nil, nil, nil)
	require.NoError(t, err)
	resp, fwdErr := forwardRibRPF(&pluginserver.CommandContext{}, emptyValidated)
	require.Error(t, fwdErr)
	require.NotNil(t, resp)
	var oe *opererr.Error
	require.True(t, errors.As(fwdErr, &oe))
	assert.Contains(t, oe.Fix(), "show bgp rib rpf family ipv4/unicast address")

	// Valid leaves forward through Dispatcher to cmdRibRPF.
	srv, err := pluginserver.NewServer(&pluginserver.ServerConfig{}, nil)
	require.NoError(t, err)
	proc := process.NewProcess(plugin.PluginConfig{Name: "bgp-rib"})
	for _, res := range srv.Dispatcher().Registry().Register(proc, []pluginserver.CommandDef{{Name: cmdRibRPF}}) {
		require.True(t, res.OK, "register %s: %s", res.Name, res.Error)
	}
	_, err = forwardRibRPF(&pluginserver.CommandContext{Server: srv, Sender: plugin.OperatorSender()}, validated)
	require.ErrorIs(t, err, pluginserver.ErrPluginProcessNotRunning)
}
