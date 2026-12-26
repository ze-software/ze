// Design: docs/architecture/api/process-protocol.md -- command timeout declaration (Stage 1)
// Related: command_timeout_test.go -- the operator default and hung-handler tracking

package server

import (
	"maps"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/component/plugin/stage1"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	boundedCommand   = "create query image"
	unboundedCommand = "show query image"
)

// registerDeclaredCommands runs a Stage 1 command list through the path the
// daemon takes: the conversion of the declaration, then the registration of
// the process's commands.
func registerDeclaredCommands(t *testing.T, registry *dispatch.CommandRegistry, commands []rpc.CommandDecl) {
	t.Helper()
	require.NoError(t, stage1.ValidateTimeoutDecls(commands))
	proc := process.NewProcess(plugin.PluginConfig{Name: "query"})
	registration := registrationFromRPC(&rpc.DeclareRegistrationInput{Commands: commands})
	registerProcessCommands(registry, proc, registration)
}

// TestDeclaredCommandTimeoutReachesTheRegistry declares a bound on one
// command and none on its sibling, and reads both back from the registry.
//
// VALIDATES: CommandDecl.Timeout, in whole seconds, becomes the registered
// command's Timeout through registrationFromRPC and registerProcessCommands,
// and a command that declares none gets dispatch.DefaultCommandTimeout.
// PREVENTS: a plugin command cut at 30 seconds whatever bound it declared.
//
// MUTATION: drop Timeout from the CommandDef registerProcessCommands builds.
// The bounded command then reads dispatch.DefaultCommandTimeout.
func TestDeclaredCommandTimeoutReachesTheRegistry(t *testing.T) {
	registry := dispatch.NewCommandRegistry()
	registerDeclaredCommands(t, registry, []rpc.CommandDecl{
		{Name: boundedCommand, Timeout: rpc.CommandTimeoutCeilingSeconds},
		{Name: unboundedCommand},
	})

	bounded := registry.Lookup(boundedCommand)
	require.NotNil(t, bounded)
	assert.Equal(t, time.Duration(rpc.CommandTimeoutCeilingSeconds)*time.Second, bounded.Timeout)

	unbounded := registry.Lookup(unboundedCommand)
	require.NotNil(t, unbounded)
	assert.Equal(t, dispatch.DefaultCommandTimeout, unbounded.Timeout)
}

// TestDeclaredCommandTimeoutBounds judges the bound at each edge of its range.
//
// VALIDATES: the command-timeouts check accepts zero (no bound declared), one
// second and the ceiling, and refuses a negative bound and the ceiling plus
// one, naming the command and the ceiling.
// PREVENTS: a bound the engine cannot honor stored and clamped in silence.
func TestDeclaredCommandTimeoutBounds(t *testing.T) {
	accepted := []int{0, 1, rpc.CommandTimeoutCeilingSeconds}
	for _, bound := range accepted {
		err := stage1.ValidateTimeoutDecls([]rpc.CommandDecl{{Name: boundedCommand, Timeout: bound}})
		assert.NoError(t, err, "bound %d", bound)
	}
	refused := []int{-1, rpc.CommandTimeoutCeilingSeconds + 1}
	for _, bound := range refused {
		err := stage1.ValidateTimeoutDecls([]rpc.CommandDecl{{Name: boundedCommand, Timeout: bound}})
		require.Error(t, err, "bound %d", bound)
		assert.Contains(t, err.Error(), boundedCommand)
		assert.Contains(t, err.Error(), "3600 s")
	}
}

const (
	proxyBoundedName   = "create query image reference"
	proxyUndeclared    = "show query image detail"
	proxyAbsentName    = "create query other"
	hookedProxyName    = "create query image hooked"
	plainBuiltinName   = "show query status"
	proxyBoundedMethod = "ze-query:create-image"
	hookedProxyBudget  = 90 * time.Second
)

// declaredBoundBudget is the budget a proxy to boundedCommand needs: its
// declared hour plus dispatch.ProxyDeadlineMargin.
const declaredBoundBudget = time.Duration(rpc.CommandTimeoutCeilingSeconds)*time.Second + dispatch.ProxyDeadlineMargin

func answerNothing(*dispatch.CommandContext, command.ValidatedArgs) (*plugin.Response, error) {
	return &plugin.Response{}, nil
}

// queryProxyRegistrations answers one builtin of each kind the loaders see: a
// proxy to the bounded command, to the undeclared one and to one no plugin
// registers, a proxy whose registration states its own hook, and a builtin
// that proxies to nothing.
func queryProxyRegistrations() []dispatch.RPCRegistration {
	return []dispatch.RPCRegistration{
		{WireMethod: proxyBoundedMethod, Handler: answerNothing, PluginCommand: boundedCommand},
		{WireMethod: "ze-query:show-image", Handler: answerNothing, PluginCommand: unboundedCommand},
		{WireMethod: "ze-query:create-other", Handler: answerNothing, PluginCommand: proxyAbsentName},
		{
			WireMethod: "ze-query:create-hooked", Handler: answerNothing, PluginCommand: boundedCommand,
			HandlerTimeout: func(command.ValidatedArgs) time.Duration { return hookedProxyBudget },
		},
		{WireMethod: "ze-query:show-status", Handler: answerNothing},
	}
}

func queryProxyPaths() map[string]string {
	return map[string]string{
		proxyBoundedMethod:       proxyBoundedName,
		"ze-query:show-image":    proxyUndeclared,
		"ze-query:create-other":  proxyAbsentName,
		"ze-query:create-hooked": hookedProxyName,
		"ze-query:show-status":   plainBuiltinName,
	}
}

func registerQueryPlugin(t *testing.T, d *dispatch.Dispatcher) {
	t.Helper()
	registerDeclaredCommands(t, d.Registry(), []rpc.CommandDecl{
		{Name: boundedCommand, Timeout: rpc.CommandTimeoutCeilingSeconds},
		{Name: unboundedCommand},
	})
}

// budgetOf resolves the budget of the command d registered under name.
func budgetOf(t *testing.T, d *dispatch.Dispatcher, ctx *dispatch.CommandContext, name string) time.Duration {
	t.Helper()
	cmd := d.Lookup(name)
	require.NotNil(t, cmd, "the loader did not register %q", name)
	return d.ResolveHandlerTimeout(ctx, cmd, command.ValidatedArgs{})
}

// binaryCommandSchema answers the YANG command model linked into this test
// binary. Both loaders also serve every local-data command the binary
// registers (loadLocalData), and they refuse a local command whose declared
// daemon path no YANG node carries: doctor's `show doctor` is one. A path map
// holding only the query fixtures therefore cannot load, so each test adds its
// query paths to the paths this model declares.
func binaryCommandSchema(t *testing.T) *yang.Resolved {
	t.Helper()
	schema, err := yang.DefaultLoader()
	require.NoError(t, err)
	return schema
}

// binaryCommandPaths answers the wire-method paths of binaryCommandSchema with
// each query fixture's method mapped to the one path queryProxyPaths names.
func binaryCommandPaths(t *testing.T) map[string][]string {
	t.Helper()
	paths := yang.WireMethodToPaths(binaryCommandSchema(t))
	for method, name := range queryProxyPaths() {
		paths[method] = []string{name}
	}
	return paths
}

func pluginCaller() *dispatch.CommandContext {
	return &dispatch.CommandContext{Process: process.NewProcess(plugin.PluginConfig{Name: "caller"})}
}

// TestLoadBuiltinsGivesAProxyTheDeclaredBound loads builtin proxies through
// LoadBuiltins, the loader the daemon's server runs, and resolves the budget of
// each registered command.
//
// VALIDATES: an operator dispatch of a proxy to a plugin command declaring one
// hour runs under that hour plus dispatch.ProxyDeadlineMargin; a proxy to a command
// with no declared bound, or to one no plugin registered, keeps the operator
// default; a plugin-originated dispatch of a proxy runs unbounded, its
// forwarded call bounded by routeToProcess alone; a hook the registration
// states binds operator and plugin dispatches alike; a builtin that proxies
// nothing keeps the operator default.
// PREVENTS: a declared bound of one hour cut at the 60-second operator default
// by the builtin that forwards the command.
//
// MUTATION: drop ProxyTimeout from the RegisterOptions LoadBuiltins builds.
// The bounded proxy's operator budget is then the 60-second default.
func TestLoadBuiltinsGivesAProxyTheDeclaredBound(t *testing.T) {
	saved := dispatch.AllBuiltinRPCs()
	t.Cleanup(dispatch.SwapBuiltinRPCs(append(saved, queryProxyRegistrations()...)))

	schema := binaryCommandSchema(t)
	paths := yang.WireMethodToPath(schema)
	maps.Copy(paths, queryProxyPaths())
	d := dispatch.NewDispatcher()
	require.NoError(t, dispatch.LoadBuiltins(d, paths, nil, nil, yang.PathToArgDefs(schema), yang.BuildCommandTree(schema)))
	registerQueryPlugin(t, d)

	assert.Equal(t, declaredBoundBudget, budgetOf(t, d, nil, proxyBoundedName))
	assert.Equal(t, dispatch.DefaultHandlerTimeout, budgetOf(t, d, nil, proxyUndeclared))
	assert.Equal(t, dispatch.DefaultHandlerTimeout, budgetOf(t, d, nil, proxyAbsentName))
	assert.Equal(t, dispatch.DefaultHandlerTimeout, budgetOf(t, d, nil, plainBuiltinName))
	assert.Equal(t, hookedProxyBudget, budgetOf(t, d, nil, hookedProxyName))

	caller := pluginCaller()
	assert.Equal(t, time.Duration(0), budgetOf(t, d, caller, proxyBoundedName))
	assert.Equal(t, time.Duration(0), budgetOf(t, d, caller, proxyUndeclared))
	assert.Equal(t, hookedProxyBudget, budgetOf(t, d, caller, hookedProxyName))
}

// TestAliasedBuiltinsGiveAProxyTheDeclaredBound loads a proxy reached under
// two YANG paths through loadBuiltinsWithAliases.
//
// VALIDATES: every alias of a proxy to a plugin command declaring one hour runs
// an operator dispatch under that hour plus dispatch.ProxyDeadlineMargin, and a
// plugin-originated one unbounded.
// PREVENTS: the aliased loader registering a proxy with the operator default
// while LoadBuiltins honors the declared bound.
//
// MUTATION: drop ProxyTimeout from the RegisterOptions loadBuiltinsWithAliases
// builds. Both aliases then read the 60-second default.
func TestAliasedBuiltinsGiveAProxyTheDeclaredBound(t *testing.T) {
	const alias = "create query picture reference"
	d := dispatch.NewDispatcher()
	paths := binaryCommandPaths(t)
	paths[proxyBoundedMethod] = []string{proxyBoundedName, alias}
	require.NoError(t, dispatch.LoadBuiltinsWithAliases(d, queryProxyRegistrations()[:1], paths, nil, nil, nil, nil))
	registerQueryPlugin(t, d)

	for _, name := range []string{proxyBoundedName, alias} {
		assert.Equal(t, declaredBoundBudget, budgetOf(t, d, nil, name), "alias %q", name)
		assert.Equal(t, time.Duration(0), budgetOf(t, d, pluginCaller(), name), "alias %q", name)
	}
}

// TestPluginProxyBudgetFollowsTheOperatorDefault resolves a proxy's budget
// under an operator default set below and above the declared bound.
//
// VALIDATES: the declared bound plus dispatch.ProxyDeadlineMargin raises the operator
// default in force (effectiveHandlerTimeout), never the constant 60 seconds:
// a default of 10 seconds is raised to 35 for a command bound by the 30-second
// dispatch.DefaultCommandTimeout, and a default of two hours is kept over the declared
// hour.
// PREVENTS: a proxy's budget cutting an operator default longer than the
// declared bound, or a default shorter than 60 seconds cutting the bound.
//
// MUTATION: in operatorHandlerTimeout, answer the proxy budget only when it
// passes dispatch.DefaultHandlerTimeout, and the operator default otherwise. The
// two-hour default then reads one hour and five seconds for the bounded proxy,
// and the 10-second default reads 10 seconds for the undeclared one.
func TestPluginProxyBudgetFollowsTheOperatorDefault(t *testing.T) {
	d := dispatch.NewDispatcher()
	require.NoError(t, dispatch.LoadBuiltinsWithAliases(d, queryProxyRegistrations(), binaryCommandPaths(t), nil, nil, nil, nil))
	registerQueryPlugin(t, d)

	d.setHandlerTimeout(10 * time.Second)
	assert.Equal(t, dispatch.DefaultCommandTimeout+dispatch.ProxyDeadlineMargin, budgetOf(t, d, nil, proxyUndeclared))
	assert.Equal(t, 10*time.Second, budgetOf(t, d, nil, proxyAbsentName))
	assert.Equal(t, 10*time.Second, budgetOf(t, d, nil, plainBuiltinName))

	d.setHandlerTimeout(2 * time.Hour)
	assert.Equal(t, 2*time.Hour, budgetOf(t, d, nil, proxyBoundedName))
	assert.Equal(t, 2*time.Hour, budgetOf(t, d, nil, proxyUndeclared))

	assert.Nil(t, d.proxyHandlerTimeout(&dispatch.RPCRegistration{WireMethod: "ze-query:show"}))
}
