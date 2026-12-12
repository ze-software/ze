package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/transaction"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/redistevents"
	"github.com/ze-software/ze/internal/core/syncutil"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

type lifecycleTestSpawner struct {
	admissionMu sync.Mutex
	sealed      bool
	ctx         context.Context
	pm          *process.ProcessManager
}

func (s *lifecycleTestSpawner) SpawnMore(configs []plugin.PluginConfig) error {
	s.admissionMu.Lock()
	if s.sealed {
		s.admissionMu.Unlock()
		return process.ErrDaemonStopping
	}
	first := s.pm == nil
	if first {
		s.pm = process.NewProcessManager(configs)
	}
	pm := s.pm
	s.admissionMu.Unlock()
	if first {
		return pm.StartWithContext(s.ctx)
	}
	return pm.StartMore(configs)
}

func (s *lifecycleTestSpawner) GetProcessManager() any {
	s.admissionMu.Lock()
	defer s.admissionMu.Unlock()
	return s.pm
}

func (s *lifecycleTestSpawner) SealProcessAdmission() func() {
	s.admissionMu.Lock()
	defer s.admissionMu.Unlock()
	s.sealed = true
	return func() {}
}

// holdsForEmptyConfig is the boot ConfigNeedHolds of a config that sets no
// leaf any ConfigNeed reads. The startup tests describe their config by its
// paths, families and types rather than by a tree, and none of them turns a
// need on.
var holdsForEmptyConfig = config.ConfigNeedHolds(map[string]any{})

// lifecycleServerJoinBound is how long a lifecycle test server's cleanup waits
// for the goroutines the server owns once it is stopped. A stopped server's
// supervisors and post-startup deliveries end in milliseconds; the bound only
// keeps one that never ends from holding the package run to its timeout.
const lifecycleServerJoinBound = 30 * time.Second

// newLifecycleStartupServer answers a server with a test spawner, stopped
// when t ends. Its cleanup stops the server context and the processes, then
// joins the goroutines the server owns (s.wg: the startup, the supervisors,
// the post-startup deliveries), as the daemon's Stop then Wait does. A
// cleanup the caller registered before this call runs after that join, so
// package state those goroutines read (the package logger a log capture
// swaps, the registry) is put back only once they have ended. A goroutine
// still running at the bound outlived its server and fails the test.
func newLifecycleStartupServer(t *testing.T) (*Server, *lifecycleTestSpawner) {
	t.Helper()

	serverCtx, cancel := context.WithCancel(context.Background())
	s, err := NewServer(&ServerConfig{ConfigNeedHolds: holdsForEmptyConfig}, &mockReactor{})
	require.NoError(t, err)
	s.ctx, s.cancel = context.WithCancel(serverCtx)
	t.Cleanup(func() {
		s.cancel()
		cancel()
		if pm := s.procManager.Load(); pm != nil {
			pm.Stop()
		}
		joinCtx, stopJoin := context.WithTimeout(context.Background(), lifecycleServerJoinBound)
		defer stopJoin()
		if err := syncutil.WaitGroupWait(joinCtx, &s.wg); err != nil {
			t.Errorf("a goroutine the server owns is still running %s after the server stopped: %v",
				lifecycleServerJoinBound, err)
		}
	})

	spawner := &lifecycleTestSpawner{ctx: s.ctx}
	s.SetProcessSpawner(spawner)
	return s, spawner
}

func registerLifecyclePlugin(t *testing.T, name string, optionalDeps []string, run func(net.Conn) int) {
	t.Helper()
	require.NoError(t, registry.Register(registry.Registration{
		Name:                 name,
		Description:          "lifecycle rollback test plugin",
		OptionalDependencies: optionalDeps,
		RunEngine:            run,
		CLIHandler:           func([]string) int { return 0 },
	}))
}

func registerLifecyclePluginWithDeps(t *testing.T, name string, deps, optionalDeps []string, run func(net.Conn) int) {
	t.Helper()
	require.NoError(t, registry.Register(registry.Registration{
		Name:                 name,
		Description:          "lifecycle rollback test plugin",
		Dependencies:         deps,
		OptionalDependencies: optionalDeps,
		RunEngine:            run,
		CLIHandler:           func([]string) int { return 0 },
	}))
}

// TestPluginStartupRollsBackPartialRegistration verifies a plugin whose family
// declaration fails after earlier declarations does not leave plugin registry or
// family registry state visible.
//
// VALIDATES: AC-1, a later family conflict makes startup fail and rolls back the failed plugin's registry rows.
// PREVENTS: Failed startup leaving commands or earlier family declarations from a rejected plugin.
func TestPluginStartupRollsBackPartialRegistration(t *testing.T) {
	snap := registry.Snapshot()
	registry.Reset()
	t.Cleanup(func() { registry.Restore(snap) })

	const pluginName = "lifecycle-family-conflict"
	const commandName = "show lifecycle rollback"
	const firstFamily = "lifecycle/one"
	registerLifecyclePlugin(t, pluginName, nil, func(conn net.Conn) int {
		p := sdk.NewWithConn(pluginName, conn)
		err := p.Run(context.Background(), &sdk.Registration{
			Commands: []sdk.CommandDecl{{Name: commandName}},
			Families: []sdk.FamilyDecl{
				{Name: firstFamily, Mode: "both", AFI: 65000, SAFI: 200},
				{Name: "not-ipv4/test", Mode: "both", AFI: uint16(family.AFIIPv4), SAFI: 201},
			},
		})
		if err != nil {
			return 1
		}
		return 0
	})

	s, _ := newLifecycleStartupServer(t)
	err := s.runPluginPhase([]plugin.PluginConfig{{Name: pluginName, Internal: true, Encoder: plugin.EncodingJSON}})
	require.Error(t, err)
	assert.Contains(t, err.Error(), pluginName)
	assert.Empty(t, s.registry.LookupCommand(commandName))
	assert.Empty(t, s.registry.LookupFamily(firstFamily))
	_, ok := family.LookupFamily(firstFamily)
	assert.False(t, ok, "first family from failed batch must not remain registered")
}

// TestPluginStartupRollsBackFamiliesAfterLaterStageFailure verifies families
// committed during declaration are removed if a later startup stage fails.
//
// VALIDATES: AC-1 and AC-3, a plugin failing after family declaration leaves no dynamic family registry state.
// PREVENTS: Capability/config failures leaving runtime families from a plugin that never reached ready.
func TestPluginStartupRollsBackFamiliesAfterLaterStageFailure(t *testing.T) {
	snap := registry.Snapshot()
	registry.Reset()
	t.Cleanup(func() { registry.Restore(snap) })

	const pluginName = "lifecycle-family-late-fail"
	const commandName = "show lifecycle family late"
	const familyName = "lifecycle/late"
	registerLifecyclePlugin(t, pluginName, nil, func(conn net.Conn) int {
		p := sdk.NewWithConn(pluginName, conn)
		p.OnConfigure(func([]sdk.ConfigSection) error {
			return fmt.Errorf("reject config")
		})
		err := p.Run(context.Background(), &sdk.Registration{
			Commands: []sdk.CommandDecl{{Name: commandName}},
			Families: []sdk.FamilyDecl{
				{Name: familyName, Mode: "both", AFI: 65001, SAFI: 202},
			},
		})
		if err != nil {
			return 1
		}
		return 0
	})

	s, _ := newLifecycleStartupServer(t)
	err := s.runPluginPhase([]plugin.PluginConfig{{Name: pluginName, Internal: true, Encoder: plugin.EncodingJSON}})
	require.Error(t, err)
	assert.Contains(t, err.Error(), pluginName)
	assert.Empty(t, s.registry.LookupCommand(commandName))
	assert.Empty(t, s.registry.LookupFamily(familyName))
	_, ok := family.LookupFamily(familyName)
	assert.False(t, ok, "dynamic family from later failed startup stage must be unregistered")
}

// TestRunPluginPhaseReturnsStageFailure verifies a pre-ready stage failure is
// returned by runPluginPhase and the failed process is not committed.
//
// VALIDATES: AC-3, a process failing before ready makes the phase return an error and skips runtime startup for that process.
// PREVENTS: Startup goroutine failures being swallowed and failed processes entering runtime handling.
func TestRunPluginPhaseReturnsStageFailure(t *testing.T) {
	snap := registry.Snapshot()
	registry.Reset()
	t.Cleanup(func() { registry.Restore(snap) })

	const pluginName = "lifecycle-config-fail"
	const commandName = "show lifecycle failed"
	registerLifecyclePlugin(t, pluginName, nil, func(conn net.Conn) int {
		p := sdk.NewWithConn(pluginName, conn)
		p.OnConfigApply(func([]sdk.ConfigDiffSection) error { return nil })
		p.OnConfigure(func([]sdk.ConfigSection) error {
			return fmt.Errorf("reject config")
		})
		err := p.Run(context.Background(), &sdk.Registration{Commands: []sdk.CommandDecl{{Name: commandName}}})
		if err != nil {
			return 1
		}
		return 0
	})

	s, spawner := newLifecycleStartupServer(t)
	err := s.runPluginPhase([]plugin.PluginConfig{{Name: pluginName, Internal: true, Encoder: plugin.EncodingJSON}})
	require.Error(t, err)
	assert.Contains(t, err.Error(), pluginName)
	assert.Empty(t, s.registry.LookupCommand(commandName))
	if spawner.pm != nil {
		assert.Nil(t, spawner.pm.GetProcess(pluginName), "failed process must be removed instead of entering runtime handling")
	}
}

// TestRunPluginPhaseRollsBackUnprocessedDependencyTier verifies startup failure
// stops later-tier processes that were spawned before the failing tier ran.
//
// VALIDATES: AC-3, spawned processes that never entered the startup handshake
// are removed when an earlier dependency tier fails.
// PREVENTS: failed startup leaving later-tier plugin goroutines unmanaged in the ProcessManager.
func TestRunPluginPhaseRollsBackUnprocessedDependencyTier(t *testing.T) {
	snap := registry.Snapshot()
	registry.Reset()
	t.Cleanup(func() { registry.Restore(snap) })

	const failingPlugin = "lifecycle-tier-fail"
	const dependentPlugin = "lifecycle-tier-dependent"
	registerLifecyclePlugin(t, failingPlugin, nil, func(conn net.Conn) int {
		p := sdk.NewWithConn(failingPlugin, conn)
		p.OnConfigure(func([]sdk.ConfigSection) error {
			return fmt.Errorf("reject config")
		})
		err := p.Run(context.Background(), &sdk.Registration{})
		if err != nil {
			return 1
		}
		return 0
	})
	registerLifecyclePluginWithDeps(t, dependentPlugin, []string{failingPlugin}, nil, func(conn net.Conn) int {
		p := sdk.NewWithConn(dependentPlugin, conn)
		err := p.Run(context.Background(), &sdk.Registration{})
		if err != nil {
			return 1
		}
		return 0
	})

	s, spawner := newLifecycleStartupServer(t)
	err := s.runPluginPhase([]plugin.PluginConfig{
		{Name: failingPlugin, Internal: true, Encoder: plugin.EncodingJSON},
		{Name: dependentPlugin, Internal: true, Encoder: plugin.EncodingJSON},
	})
	require.Error(t, err)
	require.NotNil(t, spawner.pm)
	assert.Nil(t, spawner.pm.GetProcess(failingPlugin), "failed tier process must be removed")
	assert.Nil(t, spawner.pm.GetProcess(dependentPlugin), "unprocessed later-tier process must be removed")
	assert.False(t, s.isPluginLoaded(dependentPlugin), "unprocessed later-tier plugin must not remain marked loaded")
}

// TestRunPluginPhaseAllowsMissingOptionalDependency verifies optional dependency
// absence is still successful.
//
// VALIDATES: AC-5, missing OptionalDependencies do not fail startup.
// PREVENTS: Lifecycle rollback tightening hard-dependency behavior onto optional dependencies.
func TestRunPluginPhaseAllowsMissingOptionalDependency(t *testing.T) {
	snap := registry.Snapshot()
	registry.Reset()
	t.Cleanup(func() { registry.Restore(snap) })

	const pluginName = "lifecycle-optional"
	registerLifecyclePlugin(t, pluginName, []string{"missing-optional"}, func(conn net.Conn) int {
		p := sdk.NewWithConn(pluginName, conn)
		err := p.Run(context.Background(), &sdk.Registration{})
		if err != nil {
			return 1
		}
		return 0
	})

	s, spawner := newLifecycleStartupServer(t)
	err := s.runPluginPhase([]plugin.PluginConfig{{Name: pluginName, Internal: true, Encoder: plugin.EncodingJSON}})
	require.NoError(t, err)
	require.NotNil(t, spawner.pm)
	proc := spawner.pm.GetProcess(pluginName)
	require.NotNil(t, proc)
	assert.Equal(t, plugin.StageRunning, proc.Stage())

	proc.Stop()
	require.Eventually(t, func() bool { return !proc.Running() }, time.Second, 10*time.Millisecond)
}

// TestOnRegistrationRegistersPluginPipes verifies a pipe alias a plugin declares
// in its Stage 1 message reaches the alias registry the pipe resolver reads.
// TestOnRegistrationRefusesMalformedPluginPipe, below, is the refusal half.
//
// VALIDATES: the Wiring Test row "a plugin sends a pipes list in
// declare-registration" -> "onRegistration validates it and writes it to
// aliasRegistry".
// PREVENTS: the declaration type traveling the wire with nothing reading it,
// and a bad declaration reaching the registry.
func TestOnRegistrationRegistersPluginPipes(t *testing.T) {
	snap := registry.Snapshot()
	registry.Reset()
	t.Cleanup(func() { registry.Restore(snap) })

	const pluginName = "lifecycle-pipe-alias"
	const commandName = "show lifecycle pipes"
	const aliasName = "totals"
	registerLifecyclePlugin(t, pluginName, nil, func(conn net.Conn) int {
		p := sdk.NewWithConn(pluginName, conn)
		err := p.Run(context.Background(), &sdk.Registration{
			Commands: []sdk.CommandDecl{{Name: commandName}},
			Pipes: []sdk.PipeDecl{{
				Command:     commandName,
				Name:        aliasName,
				Description: "The counters alone",
				Expansion:   "select kind vrp-count",
			}},
		})
		if err != nil {
			return 1
		}
		return 0
	})

	s, _ := newLifecycleStartupServer(t)
	require.NoError(t, s.runPluginPhase([]plugin.PluginConfig{
		{Name: pluginName, Internal: true, Encoder: plugin.EncodingJSON},
	}))

	aliases := command.AliasesForCommand(commandName)
	found := false
	for _, alias := range aliases {
		if alias.Name != aliasName {
			continue
		}
		found = true
		assert.Equal(t, "The counters alone", alias.Description)
		assert.Equal(t, "select kind vrp-count", alias.Expansion)
	}
	assert.True(t, found, "declared pipe alias missing from the registry: %v", aliases)
}

// TestOnRegistrationRefusesMalformedPluginPipe verifies the pipe declarations are
// validated in the position the doctor checks and enrichers are validated, which
// is before onRegistration converts anything. The plugin fails to start and its
// command never reaches the registry.
//
// VALIDATES: the same Wiring Test row, its refusal half.
// PREVENTS: a malformed declaration being converted and registered.
func TestOnRegistrationRefusesMalformedPluginPipe(t *testing.T) {
	snap := registry.Snapshot()
	registry.Reset()
	t.Cleanup(func() { registry.Restore(snap) })

	const pluginName = "lifecycle-pipe-alias-malformed"
	const commandName = "show lifecycle badpipe"
	registerLifecyclePlugin(t, pluginName, nil, func(conn net.Conn) int {
		p := sdk.NewWithConn(pluginName, conn)
		err := p.Run(context.Background(), &sdk.Registration{
			Commands: []sdk.CommandDecl{{Name: commandName}},
			Pipes: []sdk.PipeDecl{{
				Command:   commandName,
				Name:      "",
				Expansion: "select kind",
			}},
		})
		if err != nil {
			return 1
		}
		return 0
	})

	s, _ := newLifecycleStartupServer(t)
	err := s.runPluginPhase([]plugin.PluginConfig{
		{Name: pluginName, Internal: true, Encoder: plugin.EncodingJSON},
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), pluginName)
	assert.Empty(t, s.registry.LookupCommand(commandName))
	assert.Empty(t, command.AliasesForCommand(commandName))
}

// TestOnRegistrationRefusesPipeOnUndeclaredCommand verifies a plugin can name
// only a command path it declared in the same message. The alias sits on a
// command path, and a path the plugin did not declare belongs to somebody else.
//
// VALIDATES: AC-7. Stage 1 fails, and the error names the path.
// PREVENTS: a plugin claiming another owner's subtree. The check refuses what it
// cannot confirm, because a check that answers "allowed" on a path it cannot
// resolve hands the whole command tree to whoever asks for it.
func TestOnRegistrationRefusesPipeOnUndeclaredCommand(t *testing.T) {
	snap := registry.Snapshot()
	registry.Reset()
	t.Cleanup(func() { registry.Restore(snap) })

	const pluginName = "lifecycle-pipe-alias-undeclared"
	const declaredCommand = "show lifecycle owned"
	const claimedCommand = "show lifecycle borrowed"
	registerLifecyclePlugin(t, pluginName, nil, func(conn net.Conn) int {
		p := sdk.NewWithConn(pluginName, conn)
		err := p.Run(context.Background(), &sdk.Registration{
			Commands: []sdk.CommandDecl{{Name: declaredCommand}},
			Pipes: []sdk.PipeDecl{{
				Command:   claimedCommand,
				Name:      "totals",
				Expansion: "select kind",
			}},
		})
		if err != nil {
			return 1
		}
		return 0
	})

	s, _ := newLifecycleStartupServer(t)
	err := s.runPluginPhase([]plugin.PluginConfig{
		{Name: pluginName, Internal: true, Encoder: plugin.EncodingJSON},
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), pluginName)
	assert.Contains(t, err.Error(), claimedCommand)
	assert.Empty(t, s.registry.LookupCommand(declaredCommand))
	assert.Empty(t, command.AliasesForCommand(claimedCommand))
	assert.Empty(t, command.AliasesForCommand(declaredCommand))
}

// TestOnRegistrationRollsBackPipesOnLaterFailure verifies a Stage 1 that fails
// AFTER the pipe aliases are written leaves none of them in the registry. The
// family conflict is the failure, because it is the one that runs after the
// write and under the same lock.
//
// onRegistration is called directly, without the startup driver around it,
// because the driver's own rollback removes the aliases a moment later and
// would answer for this unwind. The two unwinds are not the same: the driver's
// runs once the whole tier has finished its handshake, and the plugins of one
// tier register concurrently, so a name this plugin no longer wants must be
// free for its neighbor before the tier ends.
//
// VALIDATES: A-5. A refused Stage 1 leaves no partial registration behind.
// PREVENTS: a plugin unable to start ever again. The alias registry refuses a
// name the exact command path already carries, so an alias that outlives the
// registration that wrote it refuses that same plugin its own name, and the
// operator reads a collision between a plugin and itself.
func TestOnRegistrationRollsBackPipesOnLaterFailure(t *testing.T) {
	snap := registry.Snapshot()
	registry.Reset()
	t.Cleanup(func() { registry.Restore(snap) })

	const pluginName = "lifecycle-pipe-alias-rollback"
	const commandName = "show lifecycle rollback pipes"
	t.Cleanup(func() { command.UnregisterPluginAliases(pluginName) })

	s, _ := newLifecycleStartupServer(t)
	proc := process.NewProcess(plugin.PluginConfig{Name: pluginName, Internal: true})
	sink := &engineStartupSink{s: s, proc: proc}

	err := sink.onRegistration(&rpc.DeclareRegistrationInput{
		ProtocolVersion: rpc.ProtocolVersion,
		Commands:        []rpc.CommandDecl{{Name: commandName}},
		Pipes: []rpc.PipeDecl{{
			Command:     commandName,
			Name:        "totals",
			Description: "The counters alone",
			Expansion:   "select kind",
		}},
		// The conflict: the AFI number is IPv4's and the name is not.
		Families: []rpc.FamilyDecl{
			{Name: "not-ipv4/pipes", Mode: "both", AFI: uint16(family.AFIIPv4), SAFI: 203},
		},
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "family")
	assert.Empty(t, s.registry.LookupCommand(commandName))
	assert.Empty(t, command.AliasesForCommand(commandName),
		"a Stage 1 that failed after the pipe write left its alias behind")
}

// TestPluginPipesRemovedOnPluginStop verifies the aliases a plugin declared
// leave the registry when the plugin stops, and that the same plugin then
// starts again and declares them again. rollbackStartupProcess is the function
// under test: it is what a config reload calls to stop a plugin whose config
// the operator removed, and what a failed startup calls.
//
// VALIDATES: AC-9. The name stops resolving when the plugin stops, and the same
// plugin can start again and register it.
// PREVENTS: a plugin that can start exactly once. Nothing removed an alias when
// a plugin stopped, and the exact-path refusal then made the second start
// collide with the first start's registration.
func TestPluginPipesRemovedOnPluginStop(t *testing.T) {
	snap := registry.Snapshot()
	registry.Reset()
	t.Cleanup(func() { registry.Restore(snap) })

	const pluginName = "lifecycle-pipe-alias-restart"
	const commandName = "show lifecycle restart pipes"
	const aliasName = "totals"
	t.Cleanup(func() { command.UnregisterPluginAliases(pluginName) })

	registerLifecyclePlugin(t, pluginName, nil, func(conn net.Conn) int {
		p := sdk.NewWithConn(pluginName, conn)
		err := p.Run(context.Background(), &sdk.Registration{
			Commands: []sdk.CommandDecl{{Name: commandName}},
			Pipes: []sdk.PipeDecl{{
				Command:     commandName,
				Name:        aliasName,
				Description: "The counters alone",
				Expansion:   "select kind",
			}},
		})
		if err != nil {
			return 1
		}
		return 0
	})

	carriesAlias := func(t *testing.T) bool {
		t.Helper()
		for _, alias := range command.AliasesForCommand(commandName) {
			if alias.Name == aliasName {
				return true
			}
		}
		return false
	}

	s, spawner := newLifecycleStartupServer(t)
	configs := []plugin.PluginConfig{{Name: pluginName, Internal: true, Encoder: plugin.EncodingJSON}}

	require.NoError(t, s.runPluginPhase(configs))
	require.True(t, carriesAlias(t), "the first start did not register the declared alias")

	require.NotNil(t, spawner.pm)
	proc := spawner.pm.GetProcess(pluginName)
	require.NotNil(t, proc)
	require.NoError(t, s.rollbackStartupProcess(proc))

	assert.False(t, carriesAlias(t), "the alias outlived the plugin that declared it")
	assert.Empty(t, command.AliasesForCommand(commandName),
		"the command path still carries a declaration nobody serves")

	require.NoError(t, s.runPluginPhase(configs), "the plugin cannot start a second time")
	assert.True(t, carriesAlias(t), "the second start did not register the declared alias")
}

// TestValidateShapeDecls verifies every refusal the answer-shape declarations
// owe, before any of them reaches a registry. The declarations arrive from
// another process, so each one is checked against a closed set or a bound.
//
// VALIDATES: AC-2, AC-3, AC-4, AC-5.
// PREVENTS: a plugin's typo publishing the operators of a document and refusing
// the row operators the command supports, and an unbounded list from another
// process being stored.
func TestValidateShapeDecls(t *testing.T) {
	longName := strings.Repeat("a", 65)
	manyColumns := make([]string, 65)
	for i := range manyColumns {
		manyColumns[i] = "column"
	}
	manyAddressFields := make([]string, 17)
	for i := range manyAddressFields {
		manyAddressFields[i] = "address"
	}

	cases := []struct {
		name     string
		commands []rpc.CommandDecl
		refuses  []string
	}{{
		name:     "no declaration at all",
		commands: []rpc.CommandDecl{{Name: "show plain"}},
	}, {
		name: "a shape, a column order and an address field",
		commands: []rpc.CommandDecl{{
			Name:          "show declared",
			Shape:         "tab",
			Columns:       []string{"address", "state"},
			AddressFields: []string{"address"},
		}},
	}, {
		name:     "the last valid column count",
		commands: []rpc.CommandDecl{{Name: "show declared", Shape: "tab", Columns: manyColumns[:64]}},
	}, {
		name: "the last valid address-field count",
		commands: []rpc.CommandDecl{{
			Name:          "show declared",
			Shape:         "tab",
			AddressFields: manyAddressFields[:16],
		}},
	}, {
		name:     "the last valid name length",
		commands: []rpc.CommandDecl{{Name: "show declared", Shape: "tab", Columns: []string{longName[:64]}}},
	}, {
		name:     "a spelling no shape writes",
		commands: []rpc.CommandDecl{{Name: "show declared", Shape: "table"}},
		refuses:  []string{"show declared", "table"},
	}, {
		name:     "a capitalized spelling",
		commands: []rpc.CommandDecl{{Name: "show declared", Shape: "Doc"}},
		refuses:  []string{"show declared", "Doc"},
	}, {
		name:     "a column order with no shape",
		commands: []rpc.CommandDecl{{Name: "show declared", Columns: []string{"address"}}},
		refuses:  []string{"show declared", "shape"},
	}, {
		name:     "an address-field list with no shape",
		commands: []rpc.CommandDecl{{Name: "show declared", AddressFields: []string{"address"}}},
		refuses:  []string{"show declared", "shape"},
	}, {
		name:     "a shape on a path the message does not declare",
		commands: []rpc.CommandDecl{{Name: "   ", Shape: "tab"}},
		refuses:  []string{"command path"},
	}, {
		name:     "one column past the bound",
		commands: []rpc.CommandDecl{{Name: "show declared", Shape: "tab", Columns: manyColumns}},
		refuses:  []string{"show declared", "65", "64"},
	}, {
		name: "one address field past the bound",
		commands: []rpc.CommandDecl{{
			Name:          "show declared",
			Shape:         "tab",
			AddressFields: manyAddressFields,
		}},
		refuses: []string{"show declared", "17", "16"},
	}, {
		name:     "a column name past the bound",
		commands: []rpc.CommandDecl{{Name: "show declared", Shape: "tab", Columns: []string{longName}}},
		refuses:  []string{"show declared", "64"},
	}, {
		name: "an address-field name past the bound",
		commands: []rpc.CommandDecl{{
			Name:          "show declared",
			Shape:         "tab",
			AddressFields: []string{longName},
		}},
		refuses: []string{"show declared", "64"},
	}, {
		name:     "a column name of nothing",
		commands: []rpc.CommandDecl{{Name: "show declared", Shape: "tab", Columns: []string{" "}}},
		refuses:  []string{"show declared", "column"},
	}, {
		name: "an address-field name of nothing",
		commands: []rpc.CommandDecl{{
			Name:          "show declared",
			Shape:         "tab",
			AddressFields: []string{""},
		}},
		refuses: []string{"show declared", "address field"},
	}, {
		// A declared column is offered as a `| display` completion candidate
		// (completeDisplayFields, internal/component/command/completer.go) and
		// written as a table header, so an ESC in one writes an ANSI sequence to
		// the operator's terminal. normalizeCommand collapses the whitespace
		// control characters and leaves every other one, so the refusal has to
		// happen here.
		name:     "a column name carrying an escape",
		commands: []rpc.CommandDecl{{Name: "show declared", Shape: "tab", Columns: []string{"sta\x1bte"}}},
		refuses:  []string{"show declared", "column", "control character"},
	}, {
		name: "an address-field name carrying a tab",
		commands: []rpc.CommandDecl{{
			Name:          "show declared",
			Shape:         "tab",
			AddressFields: []string{"add\tress"},
		}},
		refuses: []string{"show declared", "address field", "control character"},
	}}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := validateShapeDecls(tc.commands)
			if len(tc.refuses) == 0 {
				require.NoError(t, err)
				return
			}
			require.Error(t, err)
			for _, word := range tc.refuses {
				assert.Contains(t, err.Error(), word)
			}
		})
	}
}

// TestValidateShapeDeclsClampsTheValueItReports verifies a plugin string reaches
// an error message, and the daemon log behind it, clamped.
//
// VALIDATES: the Security Review row on error leakage.
// PREVENTS: an unbounded string from another process being mirrored into the
// daemon log, which is the log the operator reads and the disk it fills.
func TestValidateShapeDeclsClampsTheValueItReports(t *testing.T) {
	err := validateShapeDecls([]rpc.CommandDecl{{
		Name:  strings.Repeat("z", 4096),
		Shape: strings.Repeat("q", 4096),
	}})
	require.Error(t, err)
	assert.Less(t, len(err.Error()), 512, "the refusal mirrors the plugin's string: %q", err.Error())
}

// TestRegisterPluginShapes verifies the three declarations a plugin sends reach
// the three registries, through the whole Stage 1 handshake.
//
// VALIDATES: AC-1.
// PREVENTS: a channel that validates a declaration and stores none of it, which
// leaves every plugin command deriving its shape from the payload in hand.
func TestRegisterPluginShapes(t *testing.T) {
	snap := registry.Snapshot()
	registry.Reset()
	t.Cleanup(func() { registry.Restore(snap) })

	const pluginName = "lifecycle-shape"
	const commandName = "show lifecycle shape"
	t.Cleanup(func() { command.UnregisterPluginShapes(pluginName) })

	registerLifecyclePlugin(t, pluginName, nil, func(conn net.Conn) int {
		p := sdk.NewWithConn(pluginName, conn)
		err := p.Run(context.Background(), &sdk.Registration{
			Commands: []sdk.CommandDecl{{
				Name:          commandName,
				Shape:         "tab",
				Columns:       []string{"address", "state"},
				AddressFields: []string{"address"},
			}},
		})
		if err != nil {
			return 1
		}
		return 0
	})

	s, _ := newLifecycleStartupServer(t)
	require.NoError(t, s.runPluginPhase([]plugin.PluginConfig{
		{Name: pluginName, Internal: true, Encoder: plugin.EncodingJSON},
	}))

	shape, declared := command.ShapeForCommand(commandName)
	assert.True(t, declared, "the command declares no shape")
	assert.Equal(t, command.ShapeTab, shape)
	assert.Equal(t, []command.ColumnOrder{{"address", "state"}}, command.ColumnsForCommand(commandName))
	assert.Equal(t, []string{"address"}, command.AddressFieldsForCommand(commandName))
}

// TestPluginShapeDoesNotInheritItsParentsFields verifies a plugin command that
// declares a shape and names no column and no address field resolves to
// neither, rather than to the ones the plugin declared on the path above it.
//
// VALIDATES: AC-1, the half that says a declaration describes ONE command's
// answer.
// PREVENTS: `show x rows` reading its rows against the column order of
// `show x`, and admitting the address operators on an answer holding no
// address, because a command that declares nothing resolves to the nearest
// declared ancestor.
func TestPluginShapeDoesNotInheritItsParentsFields(t *testing.T) {
	snap := registry.Snapshot()
	registry.Reset()
	t.Cleanup(func() { registry.Restore(snap) })

	const pluginName = "lifecycle-shape-barrier"
	const parentCommand = "show lifecycle barrier"
	const childCommand = "show lifecycle barrier status"
	t.Cleanup(func() { command.UnregisterPluginShapes(pluginName) })

	registerLifecyclePlugin(t, pluginName, nil, func(conn net.Conn) int {
		p := sdk.NewWithConn(pluginName, conn)
		err := p.Run(context.Background(), &sdk.Registration{
			Commands: []sdk.CommandDecl{{
				Name:          parentCommand,
				Shape:         "tab",
				Columns:       []string{"address", "state"},
				AddressFields: []string{"address"},
			}, {
				Name:  childCommand,
				Shape: "doc",
			}},
		})
		if err != nil {
			return 1
		}
		return 0
	})

	s, _ := newLifecycleStartupServer(t)
	require.NoError(t, s.runPluginPhase([]plugin.PluginConfig{
		{Name: pluginName, Internal: true, Encoder: plugin.EncodingJSON},
	}))

	shape, declared := command.ShapeForCommand(childCommand)
	require.True(t, declared)
	assert.Equal(t, command.ShapeDoc, shape)
	assert.Empty(t, command.ColumnsForCommand(childCommand),
		"the child reads its answer against the column order of its parent")
	assert.Empty(t, command.AddressFieldsForCommand(childCommand),
		"the child admits the address operators on its parent's address field")

	assert.Equal(t, []command.ColumnOrder{{"address", "state"}}, command.ColumnsForCommand(parentCommand))
	assert.Equal(t, []string{"address"}, command.AddressFieldsForCommand(parentCommand))
}

// TestPluginShapeOverridesEmptyDeclaration verifies a plugin's declaration lands
// on a path an in-tree package declared EMPTY, which is what every direct child
// of `show bgp` carries.
//
// VALIDATES: AC-6, and assumption A-1.
// PREVENTS: the eleven `show bgp` plugin commands declaring into a path whose
// empty declaration silently wins, so the channel reaches none of them.
func TestPluginShapeOverridesEmptyDeclaration(t *testing.T) {
	snap := registry.Snapshot()
	registry.Reset()
	t.Cleanup(func() { registry.Restore(snap) })

	const pluginName = "lifecycle-shape-floor"
	const parentCommand = "show lifecycle floor"
	const commandName = "show lifecycle floor child"
	t.Cleanup(func() { command.UnregisterPluginShapes(pluginName) })

	// The in-tree half, as the BGP command plugin writes it: a shape on the
	// parent, and an empty declaration on the child that stops the child
	// inheriting it.
	command.RegisterShape([]string{parentCommand}, command.ShapeMap)
	command.RegisterShape([]string{commandName})
	command.RegisterColumns([]string{parentCommand}, command.ColumnOrder{"peer", "uptime"})
	command.RegisterColumns([]string{commandName})

	registerLifecyclePlugin(t, pluginName, nil, func(conn net.Conn) int {
		p := sdk.NewWithConn(pluginName, conn)
		err := p.Run(context.Background(), &sdk.Registration{
			Commands: []sdk.CommandDecl{{
				Name:    commandName,
				Shape:   "tab",
				Columns: []string{"address", "port"},
			}},
		})
		if err != nil {
			return 1
		}
		return 0
	})

	s, _ := newLifecycleStartupServer(t)
	require.NoError(t, s.runPluginPhase([]plugin.PluginConfig{
		{Name: pluginName, Internal: true, Encoder: plugin.EncodingJSON},
	}))

	shape, declared := command.ShapeForCommand(commandName)
	assert.True(t, declared, "the empty declaration kept the plugin's shape out")
	assert.Equal(t, command.ShapeTab, shape)
	assert.Equal(t, []command.ColumnOrder{{"address", "port"}}, command.ColumnsForCommand(commandName))
}

// TestUnregisterPluginShapes verifies a stopped plugin's declarations leave, and
// that each path returns to what it held BEFORE the plugin declared: the empty
// declaration an in-tree package wrote, not nothing.
//
// VALIDATES: AC-7, and assumption A-3.
// PREVENTS: removal restoring inheritance the in-tree declaration exists to
// stop, which would make the child answer its parent's shape and its parent's
// columns once the plugin stops.
func TestUnregisterPluginShapes(t *testing.T) {
	snap := registry.Snapshot()
	registry.Reset()
	t.Cleanup(func() { registry.Restore(snap) })

	const pluginName = "lifecycle-shape-restart"
	const parentCommand = "show lifecycle restart shape"
	const commandName = "show lifecycle restart shape child"
	t.Cleanup(func() { command.UnregisterPluginShapes(pluginName) })

	command.RegisterShape([]string{parentCommand}, command.ShapeMap)
	command.RegisterShape([]string{commandName})

	registerLifecyclePlugin(t, pluginName, nil, func(conn net.Conn) int {
		p := sdk.NewWithConn(pluginName, conn)
		err := p.Run(context.Background(), &sdk.Registration{
			Commands: []sdk.CommandDecl{{
				Name:          commandName,
				Shape:         "tab",
				Columns:       []string{"address"},
				AddressFields: []string{"address"},
			}},
		})
		if err != nil {
			return 1
		}
		return 0
	})

	s, spawner := newLifecycleStartupServer(t)
	configs := []plugin.PluginConfig{{Name: pluginName, Internal: true, Encoder: plugin.EncodingJSON}}
	require.NoError(t, s.runPluginPhase(configs))

	shape, declared := command.ShapeForCommand(commandName)
	require.True(t, declared)
	require.Equal(t, command.ShapeTab, shape)

	require.NotNil(t, spawner.pm)
	proc := spawner.pm.GetProcess(pluginName)
	require.NotNil(t, proc)
	require.NoError(t, s.rollbackStartupProcess(proc))

	shape, declared = command.ShapeForCommand(commandName)
	assert.False(t, declared, "the shape outlived the plugin that declared it")
	assert.Equal(t, command.ShapeDoc, shape)
	assert.Empty(t, command.ColumnsForCommand(commandName),
		"the column order outlived the plugin, or the path fell back to its parent")
	assert.Empty(t, command.AddressFieldsForCommand(commandName))

	// The parent still declares, which is what makes the assertions above a
	// statement about the EMPTY declaration rather than about an empty registry.
	parentShape, parentDeclared := command.ShapeForCommand(parentCommand)
	assert.True(t, parentDeclared)
	assert.Equal(t, command.ShapeMap, parentShape)

	require.NoError(t, s.runPluginPhase(configs), "the plugin cannot start a second time")
	shape, declared = command.ShapeForCommand(commandName)
	assert.True(t, declared, "the second start did not declare the shape again")
	assert.Equal(t, command.ShapeTab, shape)
}

// TestShapeWriteUnwindsWithStageOne verifies a Stage 1 that fails AFTER the
// shapes are written leaves none of them behind. The family conflict is the
// failure, because it is the one that runs after the write and under the same
// lock.
//
// onRegistration is called directly, for the reason
// TestOnRegistrationRollsBackPipesOnLaterFailure states: the driver's own
// rollback would answer for this unwind a moment later.
//
// VALIDATES: AC-8.
// PREVENTS: a refused plugin leaving a shape on a command path the daemon
// serves itself, which would publish operators nobody can satisfy.
func TestShapeWriteUnwindsWithStageOne(t *testing.T) {
	snap := registry.Snapshot()
	registry.Reset()
	t.Cleanup(func() { registry.Restore(snap) })

	const pluginName = "lifecycle-shape-rollback"
	const commandName = "show lifecycle rollback shape"
	t.Cleanup(func() { command.UnregisterPluginShapes(pluginName) })

	s, _ := newLifecycleStartupServer(t)
	proc := process.NewProcess(plugin.PluginConfig{Name: pluginName, Internal: true})
	sink := &engineStartupSink{s: s, proc: proc}

	err := sink.onRegistration(&rpc.DeclareRegistrationInput{
		ProtocolVersion: rpc.ProtocolVersion,
		Commands: []rpc.CommandDecl{{
			Name:          commandName,
			Shape:         "tab",
			Columns:       []string{"address"},
			AddressFields: []string{"address"},
		}},
		// The conflict: the AFI number is IPv4's and the name is not.
		Families: []rpc.FamilyDecl{
			{Name: "not-ipv4/shapes", Mode: "both", AFI: uint16(family.AFIIPv4), SAFI: 204},
		},
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "family")

	_, declared := command.ShapeForCommand(commandName)
	assert.False(t, declared, "a Stage 1 that failed after the shape write left the shape behind")
	assert.Empty(t, command.ColumnsForCommand(commandName))
	assert.Empty(t, command.AddressFieldsForCommand(commandName))
}

// TestOnRegistrationRefusesConflictingShapeDeclaration verifies a plugin
// declaring a shape a path already carries is REFUSED, and that the refusal is
// an error rather than a panic.
//
// declarationRegistry.declare panics on that conflict, which is right for a
// table written in init(): only a Ze defect reaches it. This declaration
// arrived over a socket, so the same conflict is an operating error and the
// daemon MUST stay up (docs/contributing/ze-go-style.md).
//
// VALIDATES: the Critical Review row "a bad plugin message is REFUSED and never
// panics".
// PREVENTS: a plugin process taking the daemon down with one string.
func TestOnRegistrationRefusesConflictingShapeDeclaration(t *testing.T) {
	snap := registry.Snapshot()
	registry.Reset()
	t.Cleanup(func() { registry.Restore(snap) })

	const pluginName = "lifecycle-shape-conflict"
	const commandName = "show lifecycle conflict shape"
	t.Cleanup(func() { command.UnregisterPluginShapes(pluginName) })

	// The in-tree declaration the plugin will contradict.
	command.RegisterShape([]string{commandName}, command.ShapeDoc)

	s, _ := newLifecycleStartupServer(t)
	proc := process.NewProcess(plugin.PluginConfig{Name: pluginName, Internal: true})
	sink := &engineStartupSink{s: s, proc: proc}

	var err error
	require.NotPanics(t, func() {
		err = sink.onRegistration(&rpc.DeclareRegistrationInput{
			ProtocolVersion: rpc.ProtocolVersion,
			Commands:        []rpc.CommandDecl{{Name: commandName, Shape: "tab"}},
		})
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), pluginName)
	assert.Contains(t, err.Error(), commandName)

	shape, declared := command.ShapeForCommand(commandName)
	assert.True(t, declared)
	assert.Equal(t, command.ShapeDoc, shape, "the refused declaration replaced the one the path held")
	assert.Empty(t, s.registry.LookupCommand(commandName),
		"the refused plugin left its registry row behind")
}

// TestPluginCommandHelpComesFromItsNodeNotItsDeclaration proves a plugin
// command's two help texts are those of the node of its path, carried in full
// to the registry and to the `system command list` row a client grafts onto
// its tree, and that the two texts the plugin's Stage 1 entry still states
// reach neither.
//
// The method is the whole Stage 1 handshake: a plugin declares a summary and an
// explanation, the registry's bound tree holds the command's node with another
// summary and another two-line explanation, and the test reads what the
// registry holds and what the command list rows carry.
//
// VALIDATES: spec cli-command-rationalization-families AC-99 (the node is the
// one source of both texts), and AC-7's carrying side under it: both texts of
// the node arrive, the explanation with its newline.
// PREVENTS: a declared text shown in place of the node's, and a carrier that
// stores one of the two texts, which leaves every plugin command with an
// explanation its node never declared.
func TestPluginCommandHelpComesFromItsNodeNotItsDeclaration(t *testing.T) {
	snap := registry.Snapshot()
	registry.Reset()
	t.Cleanup(func() { registry.Restore(snap) })

	const pluginName = "lifecycle-help"
	const commandName = "show lifecycle help"
	const summary = "Show the lifecycle help fixture."
	const explanation = "The fixture's node declares two help texts.\nThis is the second line of the explanation."
	const declaredSummary = "The summary the Stage 1 entry declares."
	const declaredExplanation = "The explanation the Stage 1 entry declares."

	registerLifecyclePlugin(t, pluginName, nil, func(conn net.Conn) int {
		p := sdk.NewWithConn(pluginName, conn)
		err := p.Run(context.Background(), &sdk.Registration{
			Commands: []sdk.CommandDecl{{
				Name:        commandName,
				ShortHelp:   declaredSummary,
				Description: declaredExplanation,
			}},
		})
		if err != nil {
			return 1
		}
		return 0
	})

	s, _ := newLifecycleStartupServer(t)
	bindCommandNodes(s.dispatcher.Registry(),
		commandNodeFixture{path: commandName, summary: summary, explanation: explanation})
	if err := s.runPluginPhase([]plugin.PluginConfig{
		{Name: pluginName, Internal: true, Encoder: plugin.EncodingJSON},
	}); err != nil {
		t.Fatalf("plugin phase: %v", err)
	}

	registered := s.dispatcher.Registry().Lookup(commandName)
	if registered == nil {
		t.Fatalf("the registry holds no %q", commandName)
	}
	if registered.ShortHelp != summary {
		t.Errorf("registered summary = %q, want the node's %q", registered.ShortHelp, summary)
	}
	if registered.Description != explanation {
		t.Errorf("registered explanation = %q, want the node's %q", registered.Description, explanation)
	}

	row := commandListRows(t, s.dispatcher)[commandName]
	assert.Equal(t, Completion{Value: commandName, ShortHelp: summary, Description: explanation}, row,
		"the command list row carries the node's two texts, and no declared one")
}

// TestPluginCommandNodeWithNoExplanationKeepsItsSummary proves the zero value
// of the explanation is the absence of one all the way through, not a blank
// summary: a node that declares a summary and no description is listed with
// that summary and no explanation, whatever the plugin's Stage 1 entry says.
//
// The method is a plugin whose entry declares a summary of its own and no
// explanation, and a node that declares another summary and no description.
//
// VALIDATES: spec cli-command-rationalization-families AC-99, and AC-7's
// zero-value half under it.
// PREVENTS: the failure recorded in plan/journal/field-carries-two-meanings.md,
// where the second field on a cross-process contract empties the first one,
// and a declared summary shown in place of the node's.
func TestPluginCommandNodeWithNoExplanationKeepsItsSummary(t *testing.T) {
	snap := registry.Snapshot()
	registry.Reset()
	t.Cleanup(func() { registry.Restore(snap) })

	const pluginName = "lifecycle-help-absent"
	const commandName = "show lifecycle silent"
	const summary = "Show the fixture whose node declares no explanation."
	const declaredSummary = "The summary the Stage 1 entry declares."

	registerLifecyclePlugin(t, pluginName, nil, func(conn net.Conn) int {
		p := sdk.NewWithConn(pluginName, conn)
		err := p.Run(context.Background(), &sdk.Registration{
			Commands: []sdk.CommandDecl{{
				Name:      commandName,
				ShortHelp: declaredSummary,
			}},
		})
		if err != nil {
			return 1
		}
		return 0
	})

	s, _ := newLifecycleStartupServer(t)
	bindCommandNodes(s.dispatcher.Registry(), commandNodeFixture{path: commandName, summary: summary})
	if err := s.runPluginPhase([]plugin.PluginConfig{
		{Name: pluginName, Internal: true, Encoder: plugin.EncodingJSON},
	}); err != nil {
		t.Fatalf("plugin phase: %v", err)
	}

	registered := s.dispatcher.Registry().Lookup(commandName)
	if registered == nil {
		t.Fatalf("the registry holds no %q", commandName)
	}
	if registered.ShortHelp != summary {
		t.Errorf("registered summary = %q, want the node's %q", registered.ShortHelp, summary)
	}
	if registered.Description != "" {
		t.Errorf("registered explanation = %q, want empty", registered.Description)
	}

	row := commandListRows(t, s.dispatcher)[commandName]
	assert.Equal(t, Completion{Value: commandName, ShortHelp: summary}, row,
		"the command list row carries the node's summary and no explanation")
}

// TestValidateHelpDecls checks the bound and the control-character refusal on
// each of the two declared help texts.
//
// The summary is one line, so every control character is refused there. The
// explanation is a paragraph, so it keeps a newline and refuses the rest.
//
// VALIDATES: the Security Review rows for this spec: a plugin-supplied string
// reaches a terminal, an HTML page and a JSON document.
// PREVENTS: an unbounded declaration in the daemon's memory and its log, and an
// ANSI escape or a tab written into the one-line completion format.
func TestValidateHelpDecls(t *testing.T) {
	cases := []struct {
		name    string
		decl    rpc.CommandDecl
		wantErr string
	}{
		{name: "both empty", decl: rpc.CommandDecl{Name: "show x"}},
		{name: "both present", decl: rpc.CommandDecl{Name: "show x", ShortHelp: "Show x.", Description: "One line.\nAnother line."}},
		{name: "summary at the bound", decl: rpc.CommandDecl{Name: "show x", ShortHelp: strings.Repeat("a", 256)}},
		{name: "summary past the bound", decl: rpc.CommandDecl{Name: "show x", ShortHelp: strings.Repeat("a", 257)}, wantErr: "257 bytes (max 256)"},
		{name: "summary with a newline", decl: rpc.CommandDecl{Name: "show x", ShortHelp: "Show x.\nAnd more."}, wantErr: "control character 0x0a at byte 7"},
		{name: "summary with a tab", decl: rpc.CommandDecl{Name: "show x", ShortHelp: "Show\tx."}, wantErr: "control character 0x09 at byte 4"},
		{name: "summary with an escape", decl: rpc.CommandDecl{Name: "show x", ShortHelp: "Show \x1b[31mx."}, wantErr: "control character 0x1b at byte 5"},
		{name: "explanation at the bound", decl: rpc.CommandDecl{Name: "show x", Description: strings.Repeat("a", 4096)}},
		{name: "explanation past the bound", decl: rpc.CommandDecl{Name: "show x", Description: strings.Repeat("a", 4097)}, wantErr: "4097 bytes (max 4096)"},
		{name: "explanation with an escape", decl: rpc.CommandDecl{Name: "show x", Description: "Line.\n\x1b[31mLine."}, wantErr: "control character 0x1b at byte 6"},
		{name: "explanation with a delete", decl: rpc.CommandDecl{Name: "show x", Description: "Line.\x7f"}, wantErr: "control character 0x7f at byte 5"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := validateHelpDecls([]rpc.CommandDecl{tc.decl})
			if tc.wantErr == "" {
				if err != nil {
					t.Fatalf("validateHelpDecls = %v, want no error", err)
				}
				return
			}
			if err == nil {
				t.Fatalf("validateHelpDecls accepted the declaration, want %q", tc.wantErr)
			}
			if !strings.Contains(err.Error(), tc.wantErr) {
				t.Errorf("validateHelpDecls = %q, want it to name %q", err.Error(), tc.wantErr)
			}
		})
	}
}

// TestValidateHelpDeclsRefusesTheRetiredKey drives the retired-key guard from
// the function a plugin registration reaches. `help` named the summary on Ze's
// own daemon-to-CLI answer until 2026-09-03, so a plugin author who copied that
// spelling declares a command whose Description decodes EMPTY, which no reader
// can tell from a command that states no summary.
//
// The empty case is the one that matters: `"help": ""` and an absent key both
// leave the Go field at its zero value, and only the json.RawMessage shape
// tells them apart. A guard that missed it would let the wrong spelling through
// whenever the plugin author sent an empty string.
//
// VALIDATES: AC-10 -- a Stage 1 CommandDecl carrying a retired key is refused,
// and the error names the retired key and its replacement.
// PREVENTS: every command of that plugin rendering with no summary, silently.
func TestValidateHelpDeclsRefusesTheRetiredKey(t *testing.T) {
	cases := []struct {
		name    string
		payload string
	}{
		{name: "retired key with a value", payload: `{"name":"show x","help":"Show x."}`},
		{name: "retired key with an empty value", payload: `{"name":"show x","help":""}`},
		{name: "retired key beside the current one", payload: `{"name":"show x","short-help":"Show x.","help":"Show x."}`},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var decl rpc.CommandDecl
			require.NoError(t, json.Unmarshal([]byte(tc.payload), &decl))

			err := validateHelpDecls([]rpc.CommandDecl{decl})
			require.Error(t, err, "the retired key was accepted")
			assert.Contains(t, err.Error(), retiredSummaryKey, "the refusal must name the retired key")
			assert.Contains(t, err.Error(), summaryKey, "the refusal must name its replacement")
			assert.Contains(t, err.Error(), "show x", "the refusal must name the command")
		})
	}
}

// TestValidateHelpDeclsAcceptsADeclarationWithNoRetiredKey is the negative half:
// without it a guard that refused every declaration would pass the test above.
func TestValidateHelpDeclsAcceptsADeclarationWithNoRetiredKey(t *testing.T) {
	var decl rpc.CommandDecl
	require.NoError(t, json.Unmarshal([]byte(`{"name":"show x","short-help":"Show x.","description":"The explanation."}`), &decl))

	require.NoError(t, validateHelpDecls([]rpc.CommandDecl{decl}))
	assert.Equal(t, "Show x.", decl.ShortHelp)
	assert.Nil(t, decl.RetiredHelp, "an absent retired key leaves the field nil")
}

// TestValidatePipeDeclsBoundsTheDescription checks the alias summary is held to
// the same one-line rule as a command summary, because completion writes both
// into the same tab-separated format.
//
// VALIDATES: the Security Review row on the shell-completion format.
// PREVENTS: one alias with a newline in its description breaking every
// completion row that follows it.
func TestValidatePipeDeclsBoundsTheDescription(t *testing.T) {
	commands := []rpc.CommandDecl{{Name: "show x"}}

	err := validatePipeDecls([]rpc.PipeDecl{{
		Command: "show x", Name: "best", Expansion: "match state best",
		Description: "Best routes.\nAnd more.",
	}}, commands)
	if err == nil {
		t.Fatal("a pipe alias description with a newline was accepted")
	}
	if !strings.Contains(err.Error(), "control character 0x0a") {
		t.Errorf("refusal = %q, want it to name the control character", err.Error())
	}

	err = validatePipeDecls([]rpc.PipeDecl{{
		Command: "show x", Name: "best", Expansion: "match state best",
		Description: strings.Repeat("a", 257),
	}}, commands)
	if err == nil {
		t.Fatal("a pipe alias description past the bound was accepted")
	}
	if !strings.Contains(err.Error(), "257 bytes (max 256)") {
		t.Errorf("refusal = %q, want it to name the bound", err.Error())
	}
}

// TestDrainedByResolvedAtStartup verifies AC-24's Stage 1 startup refusal for
// plugins named by a redistevents `drained by` disposition.
//
// VALIDATES: a loaded plugin named by a registered protocol's `drained by`
// disposition is refused at Stage 1 naming both the protocol and the plugin
// when it omits OnDrain or declares no positive DrainBudget, and succeeds once
// it declares both.
// PREVENTS: a protocol declaring `drained by <plugin>` silently running
// without a live Stage 1 drain handler or drain budget.
func TestDrainedByResolvedAtStartup(t *testing.T) {
	t.Cleanup(redistevents.PreserveForTest())

	const (
		protoName  = "test-drained-by-protocol"
		pluginName = "test-drained-by-plugin"
	)
	redistevents.RegisterProtocol(protoName, redistevents.DrainedBy(pluginName))

	newSink := func(t *testing.T) *engineStartupSink {
		t.Helper()
		s, _ := newLifecycleStartupServer(t)
		proc := process.NewProcess(plugin.PluginConfig{Name: pluginName, Internal: true})
		return &engineStartupSink{s: s, proc: proc}
	}

	refusalCases := []struct {
		name  string
		input *rpc.DeclareRegistrationInput
	}{
		{
			name: "no OnDrain and no DrainBudget",
			input: &rpc.DeclareRegistrationInput{
				ProtocolVersion: rpc.ProtocolVersion,
			},
		},
		{
			name: "DrainBudget without OnDrain",
			input: &rpc.DeclareRegistrationInput{
				ProtocolVersion: rpc.ProtocolVersion,
				DrainBudget:     5,
				DrainHandler:    false,
			},
		},
		{
			name: "OnDrain with zero DrainBudget",
			input: &rpc.DeclareRegistrationInput{
				ProtocolVersion: rpc.ProtocolVersion,
				DrainBudget:     0,
				DrainHandler:    true,
			},
		},
	}

	for _, tc := range refusalCases {
		t.Run(tc.name, func(t *testing.T) {
			err := newSink(t).onRegistration(tc.input)
			require.Error(t, err, "expected Stage 1 refusal for %s", tc.name)
			assert.Contains(t, err.Error(), protoName, "refusal must name the protocol")
			assert.Contains(t, err.Error(), pluginName, "refusal must name the plugin")
		})
	}

	t.Run("both OnDrain and positive DrainBudget succeeds", func(t *testing.T) {
		err := newSink(t).onRegistration(&rpc.DeclareRegistrationInput{
			ProtocolVersion: rpc.ProtocolVersion,
			DrainBudget:     5,
			DrainHandler:    true,
		})
		require.NoError(t, err)
	})
}

// TestPluginPhaseRefusedOnceDrainBegan verifies AC-15 at runPluginPhaseWithin:
// during the config fence (after SignalShutdownRequested and before
// BeginDrain), a startup phase still runs so a fenced reload can finish; once
// BeginDrain has sealed post-fence admission (while s.ctx is still live and
// s.stopping / s.stopEntered are false), runPluginPhaseWithin returns
// transaction.ErrShutdown and starts no plugin.
//
// VALIDATES: AC-15 -- post-fence drain seal refuses new startup phases before
// Server.Stop runs, while preserving phases during the config fence.
// PREVENTS: starting new plugin phases during the stop drain, or aborting a
// fenced reload's auto-load before BeginDrain.
func TestPluginPhaseRefusedOnceDrainBegan(t *testing.T) {
	snap := registry.Snapshot()
	registry.Reset()
	t.Cleanup(func() { registry.Restore(snap) })

	const (
		beforeDrainPlugin = "phase-before-drain"
		afterDrainPlugin  = "phase-after-drain"
	)

	var beforeStarts, afterStarts atomic.Int64
	registerLifecyclePlugin(t, beforeDrainPlugin, nil, func(conn net.Conn) int {
		beforeStarts.Add(1)
		p := sdk.NewWithConn(beforeDrainPlugin, conn)
		if err := p.Run(context.Background(), &sdk.Registration{}); err != nil {
			return 1
		}
		return 0
	})
	registerLifecyclePlugin(t, afterDrainPlugin, nil, func(conn net.Conn) int {
		afterStarts.Add(1)
		p := sdk.NewWithConn(afterDrainPlugin, conn)
		if err := p.Run(context.Background(), &sdk.Registration{}); err != nil {
			return 1
		}
		return 0
	})

	s, spawner := newLifecycleStartupServer(t)

	// Config-fence window: SignalShutdownRequested has run, BeginDrain has not.
	s.SignalShutdownRequested()
	require.True(t, s.stopUnderWay())
	require.False(t, s.drainBegan.Load())
	require.NoError(t, s.ctx.Err())
	require.False(t, s.stopping.Load())
	require.False(t, s.stopEntered.Load())

	require.NoError(t, s.runPluginPhaseWithin(t.Context(), []plugin.PluginConfig{
		{Name: beforeDrainPlugin, Internal: true, Encoder: plugin.EncodingJSON},
	}, s.currentConfigureConfig()), "phase during config fence before BeginDrain must still be admitted")
	assert.Equal(t, int64(1), beforeStarts.Load())
	require.NotNil(t, spawner.pm)
	require.NotNil(t, spawner.pm.GetProcess(beforeDrainPlugin))

	// Post-fence drain seal: BeginDrain seals startup-phase admission while
	// s.ctx is still live and Server.Stop has not entered.
	s.BeginDrain()
	require.True(t, s.drainBegan.Load())
	require.NoError(t, s.ctx.Err(), "s.ctx must stay live during drain")
	require.False(t, s.stopping.Load(), "s.stopping must stay false during drain")
	require.False(t, s.stopEntered.Load(), "s.stopEntered must stay false before Server.Stop")

	err := s.runPluginPhaseWithin(t.Context(), []plugin.PluginConfig{
		{Name: afterDrainPlugin, Internal: true, Encoder: plugin.EncodingJSON},
	}, s.currentConfigureConfig())
	require.ErrorIs(t, err, transaction.ErrShutdown)
	assert.Equal(t, int64(0), afterStarts.Load(), "refused phase after BeginDrain must start no plugin")
	assert.Nil(t, spawner.pm.GetProcess(afterDrainPlugin), "refused phase must not register a process")
}

// TestValidateFailureDeclsBoundsAndControlChars verifies the Stage 1
// command-failures check across every numeric boundary, required/optional field
// rule, one-line control-character ban, duplicate detection, and error clamping,
// exercised through both validateFailureDecls and JudgeDeclaration.
//
// VALIDATES: AC-4 bounds (0..64 entries, 1..512 bytes for message/fix, 0..512
// bytes for why), control-character ban (\n, \r, \t, 0x1b, 0x7f), duplicate
// detection, and clamped refusals through stage1Checks.
// PREVENTS: unbounded or control-character-bearing plugin failure strings
// entering the command registry or daemon logs.
func TestValidateFailureDeclsBoundsAndControlChars(t *testing.T) {
	const (
		validCmd     = "show ok"
		validFix     = "ze show status"
		validMsg     = "failed"
		sameErrorMsg = "same error"
		over512Err   = "513 bytes (max 512)"
	)

	makeDistinctFailures := func(count int) []rpc.CommandFailureDecl {
		out := make([]rpc.CommandFailureDecl, count)
		for i := range count {
			out[i] = rpc.CommandFailureDecl{
				Message: "failure " + strconv.Itoa(i),
				Fix:     validFix,
			}
		}
		return out
	}

	at512 := strings.Repeat("a", command.MaxFailureMessageBytes)
	at513 := strings.Repeat("a", command.MaxFailureMessageBytes+1)

	cases := []struct {
		name     string
		commands []rpc.CommandDecl
		wantErr  []string
	}{
		{
			name:     "nil failures valid",
			commands: []rpc.CommandDecl{{Name: validCmd}},
		},
		{
			name:     "empty slice failures valid",
			commands: []rpc.CommandDecl{{Name: validCmd, Failures: []rpc.CommandFailureDecl{}}},
		},
		{
			name:     "64 distinct failures at bound",
			commands: []rpc.CommandDecl{{Name: validCmd, Failures: makeDistinctFailures(command.MaxFailuresPerCommand)}},
		},
		{
			name:     "65 failures past bound",
			commands: []rpc.CommandDecl{{Name: validCmd, Failures: makeDistinctFailures(command.MaxFailuresPerCommand + 1)}},
			wantErr:  []string{validCmd, "65", "64"},
		},
		{
			name: "512 bytes valid for message why and fix",
			commands: []rpc.CommandDecl{{
				Name:     validCmd,
				Failures: []rpc.CommandFailureDecl{{Message: at512, Why: at512, Fix: at512}},
			}},
		},
		{
			name: "513 bytes invalid for message",
			commands: []rpc.CommandDecl{{
				Name:     validCmd,
				Failures: []rpc.CommandFailureDecl{{Message: at513, Fix: validFix}},
			}},
			wantErr: []string{"message", over512Err},
		},
		{
			name: "513 bytes invalid for why",
			commands: []rpc.CommandDecl{{
				Name:     validCmd,
				Failures: []rpc.CommandFailureDecl{{Message: validMsg, Why: at513, Fix: validFix}},
			}},
			wantErr: []string{"why", over512Err},
		},
		{
			name: "513 bytes invalid for fix",
			commands: []rpc.CommandDecl{{
				Name:     validCmd,
				Failures: []rpc.CommandFailureDecl{{Message: validMsg, Fix: at513}},
			}},
			wantErr: []string{"fix", over512Err},
		},
		{
			name: "empty message invalid",
			commands: []rpc.CommandDecl{{
				Name:     validCmd,
				Failures: []rpc.CommandFailureDecl{{Message: "", Fix: validFix}},
			}},
			wantErr: []string{"empty message"},
		},
		{
			name: "whitespace-only message invalid",
			commands: []rpc.CommandDecl{{
				Name:     validCmd,
				Failures: []rpc.CommandFailureDecl{{Message: "   ", Fix: validFix}},
			}},
			wantErr: []string{"empty message"},
		},
		{
			name: "empty fix invalid",
			commands: []rpc.CommandDecl{{
				Name:     validCmd,
				Failures: []rpc.CommandFailureDecl{{Message: validMsg, Fix: ""}},
			}},
			wantErr: []string{"empty fix"},
		},
		{
			name: "whitespace-only fix invalid",
			commands: []rpc.CommandDecl{{
				Name:     validCmd,
				Failures: []rpc.CommandFailureDecl{{Message: validMsg, Fix: "   "}},
			}},
			wantErr: []string{"empty fix"},
		},
		{
			name: "empty why valid",
			commands: []rpc.CommandDecl{{
				Name:     validCmd,
				Failures: []rpc.CommandFailureDecl{{Message: validMsg, Why: "", Fix: validFix}},
			}},
		},
		{
			name: "whitespace-only why invalid",
			commands: []rpc.CommandDecl{{
				Name:     validCmd,
				Failures: []rpc.CommandFailureDecl{{Message: validMsg, Why: "   ", Fix: validFix}},
			}},
			wantErr: []string{"whitespace-only why"},
		},
		{
			name: "newline in message invalid",
			commands: []rpc.CommandDecl{{
				Name:     validCmd,
				Failures: []rpc.CommandFailureDecl{{Message: "line1\nline2", Fix: validFix}},
			}},
			wantErr: []string{"message", "control character 0x0a"},
		},
		{
			name: "carriage return in why invalid",
			commands: []rpc.CommandDecl{{
				Name:     validCmd,
				Failures: []rpc.CommandFailureDecl{{Message: validMsg, Why: "reason\rmore", Fix: validFix}},
			}},
			wantErr: []string{"why", "control character 0x0d"},
		},
		{
			name: "tab in fix invalid",
			commands: []rpc.CommandDecl{{
				Name:     validCmd,
				Failures: []rpc.CommandFailureDecl{{Message: validMsg, Fix: "ze\tshow status"}},
			}},
			wantErr: []string{"fix", "control character 0x09"},
		},
		{
			name: "escape in message invalid",
			commands: []rpc.CommandDecl{{
				Name:     validCmd,
				Failures: []rpc.CommandFailureDecl{{Message: "bad \x1b[31mred", Fix: validFix}},
			}},
			wantErr: []string{"message", "control character 0x1b"},
		},
		{
			name: "DEL in fix invalid",
			commands: []rpc.CommandDecl{{
				Name:     validCmd,
				Failures: []rpc.CommandFailureDecl{{Message: validMsg, Fix: "ze show\x7f"}},
			}},
			wantErr: []string{"fix", "control character 0x7f"},
		},
		{
			name: "duplicate entry in same command invalid",
			commands: []rpc.CommandDecl{{
				Name: validCmd,
				Failures: []rpc.CommandFailureDecl{
					{Message: sameErrorMsg, Why: "same why", Fix: validFix},
					{Message: sameErrorMsg, Why: "same why", Fix: validFix},
				},
			}},
			wantErr: []string{"duplicate failure", sameErrorMsg},
		},
		{
			name: "same message and fix with different why valid",
			commands: []rpc.CommandDecl{{
				Name: validCmd,
				Failures: []rpc.CommandFailureDecl{
					{Message: sameErrorMsg, Why: "first why", Fix: validFix},
					{Message: sameErrorMsg, Why: "second why", Fix: validFix},
				},
			}},
		},
		{
			name: "same failure on two different commands valid",
			commands: []rpc.CommandDecl{
				{Name: "show first", Failures: []rpc.CommandFailureDecl{{Message: validMsg, Fix: validFix}}},
				{Name: "show second", Failures: []rpc.CommandFailureDecl{{Message: validMsg, Fix: validFix}}},
			},
		},
		{
			name: "empty command path invalid",
			commands: []rpc.CommandDecl{{
				Name:     "   ",
				Failures: []rpc.CommandFailureDecl{{Message: validMsg, Fix: validFix}},
			}},
			wantErr: []string{"no command path"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := validateFailureDecls(tc.commands)
			judgement := JudgeDeclaration("failure-bounds-plugin", &rpc.DeclareRegistrationInput{
				ProtocolVersion: rpc.ProtocolVersion,
				Commands:        tc.commands,
			})
			verdict := verdictNamed(t, judgement, "command-failures")

			if len(tc.wantErr) == 0 {
				require.NoError(t, err)
				require.NoError(t, verdict.Err)
				return
			}
			require.Error(t, err)
			require.Error(t, verdict.Err)
			for _, want := range tc.wantErr {
				assert.Contains(t, err.Error(), want)
				assert.Contains(t, verdict.Err.Error(), want)
			}
		})
	}

	t.Run("long untrusted strings are clamped in refusal", func(t *testing.T) {
		longName := strings.Repeat("z", 4096)
		longMsg := strings.Repeat("m", 4096)
		err := validateFailureDecls([]rpc.CommandDecl{{
			Name: longName,
			Failures: []rpc.CommandFailureDecl{
				{Message: longMsg, Fix: validFix},
			},
		}})
		require.Error(t, err)
		assert.Less(t, len(err.Error()), 512, "refusal must clamp untrusted plugin strings: %q", err.Error())
	})
}

// TestCommandHelpIncludesDeclaredFailures verifies end-to-end Stage 1 failure
// registration through BuildCommandHelp / CommandHelpResponse for both visible
// and hidden commands, omission for undeclared commands, withdrawal on
// releasePluginRegistrations, clean restart re-registration, Stage 1 rollback
// on later failure, and error-without-panic on conflict.
//
// VALIDATES: AC-1, AC-2, AC-4 live daemon command failure lifecycle and help
// surface exposure.
// PREVENTS: declared failures missing from daemon help, leaking into undeclared
// commands, or outliving a stopped or failed plugin to block restart.
func TestCommandHelpIncludesDeclaredFailures(t *testing.T) {
	snap := registry.Snapshot()
	registry.Reset()
	t.Cleanup(func() { registry.Restore(snap) })
	t.Cleanup(command.EmptyFailuresForTest())

	const (
		pluginName     = "lifecycle-failures"
		visibleCmd     = "clear lifecycle failure visible"
		hiddenCmd      = "request lifecycle failure hidden"
		undeclaredCmd  = "show lifecycle failure none"
		rollbackPlugin = "lifecycle-failures-rollback"
		rollbackCmd    = "show lifecycle failure rollback"
		conflictPlugin = "lifecycle-failures-conflict"
		conflictCmd    = "show lifecycle failure conflict"
		statusFix      = "ze show status"
	)

	visibleFailures := []sdk.CommandFailureDecl{
		{
			Message: "selected output dispatcher failed fatally",
			Why:     "The dispatcher stopped deciding output for every destination.",
			Fix:     "ze request plugin restart bgp-rib",
		},
		{
			Message: "an ordinary destination has no deciding refresh worker",
			Fix:     "ze show bgp rib status",
		},
	}
	hiddenFailures := []sdk.CommandFailureDecl{
		{
			Message: "replay target session is not active",
			Fix:     "ze show bgp peer list",
		},
	}

	registerLifecyclePlugin(t, pluginName, nil, func(conn net.Conn) int {
		p := sdk.NewWithConn(pluginName, conn)
		err := p.Run(context.Background(), &sdk.Registration{
			Commands: []sdk.CommandDecl{
				{
					Name:      visibleCmd,
					ShortHelp: "Visible command with declared failures.",
					Failures:  visibleFailures,
				},
				{
					Name:      hiddenCmd,
					ShortHelp: "Hidden command with declared failures.",
					Failures:  hiddenFailures,
				},
				{
					Name:      undeclaredCmd,
					ShortHelp: "Visible command without failures.",
				},
			},
		})
		if err != nil {
			return 1
		}
		return 0
	})

	s, spawner := newLifecycleStartupServer(t)
	// The hidden command is hidden by ze:hidden on its node (AC-100).
	bindCommandNodes(s.dispatcher.Registry(),
		commandNodeFixture{path: visibleCmd, summary: "Visible command with declared failures."},
		commandNodeFixture{path: hiddenCmd, summary: "Hidden command with declared failures.", hidden: true},
		commandNodeFixture{path: undeclaredCmd, summary: "Visible command without failures."},
	)
	configs := []plugin.PluginConfig{{Name: pluginName, Internal: true, Encoder: plugin.EncodingJSON}}
	require.NoError(t, s.runPluginPhase(configs))

	ctx := &CommandContext{Server: s}

	// Visible command with failures emits "failures" in CommandHelpResponse.
	visResp, err := CommandHelpResponse(ctx, systemCommandHelpArgs(t, visibleCmd), leafName)
	require.NoError(t, err)
	visData, ok := visResp.Data.(plugin.Map)
	require.True(t, ok)
	wantVisible := []command.CommandFailure{
		{Message: visibleFailures[0].Message, Why: visibleFailures[0].Why, Fix: visibleFailures[0].Fix},
		{Message: visibleFailures[1].Message, Fix: visibleFailures[1].Fix},
	}
	assert.Equal(t, wantVisible, visData[fieldFailures])

	// Hidden command with failures answers exact lookup in CommandHelpResponse
	// while remaining omitted from visible command entries.
	hidResp, err := CommandHelpResponse(ctx, systemCommandHelpArgs(t, hiddenCmd), leafName)
	require.NoError(t, err)
	hidData, ok := hidResp.Data.(plugin.Map)
	require.True(t, ok)
	wantHidden := []command.CommandFailure{
		{Message: hiddenFailures[0].Message, Fix: hiddenFailures[0].Fix},
	}
	assert.Equal(t, wantHidden, hidData[fieldFailures])

	hidden := s.dispatcher.Registry().Lookup(hiddenCmd)
	require.NotNil(t, hidden)
	assert.True(t, hidden.Hidden, "hidden command's row must be marked hidden, so no client tree lists it")
	offered := make(map[string]bool)
	for _, completion := range s.dispatcher.Registry().Complete("") {
		offered[completion.Value] = true
	}
	assert.True(t, offered[visibleCmd], "visible command must be offered")
	assert.False(t, offered[hiddenCmd], "hidden command must stay out of visible entries")

	// Undeclared command omits "failures" key completely.
	noneResp, err := CommandHelpResponse(ctx, systemCommandHelpArgs(t, undeclaredCmd), leafName)
	require.NoError(t, err)
	noneData, ok := noneResp.Data.(plugin.Map)
	require.True(t, ok)
	_, hasFailures := noneData[fieldFailures]
	assert.False(t, hasFailures, "undeclared command must omit failures key")

	// Stopping / rolling back the plugin removes its declared failures via
	// releasePluginRegistrations.
	require.NotNil(t, spawner.pm)
	proc := spawner.pm.GetProcess(pluginName)
	require.NotNil(t, proc)
	require.NoError(t, s.rollbackStartupProcess(proc))

	assert.Nil(t, command.FailuresForCommand(visibleCmd))
	assert.Nil(t, command.FailuresForCommand(hiddenCmd))
	afterStop := BuildCommandHelp(CommandHelpText{Name: visibleCmd, Source: pluginName})
	afterStopData, ok := afterStop.Data.(plugin.Map)
	require.True(t, ok)
	_, stillHasFailures := afterStopData[fieldFailures]
	assert.False(t, stillHasFailures, "failures must disappear after releasePluginRegistrations")

	// Restarting the plugin re-registers failures cleanly without conflict.
	require.NoError(t, s.runPluginPhase(configs), "plugin must restart cleanly after failure withdrawal")
	assert.Equal(t, wantVisible, command.FailuresForCommand(visibleCmd))
	assert.Equal(t, wantHidden, command.FailuresForCommand(hiddenCmd))

	// Stage 1 failure after registerPluginFailures unwinds written failures.
	rbProc := process.NewProcess(plugin.PluginConfig{Name: rollbackPlugin, Internal: true})
	rbSink := &engineStartupSink{s: s, proc: rbProc}
	rbErr := rbSink.onRegistration(&rpc.DeclareRegistrationInput{
		ProtocolVersion: rpc.ProtocolVersion,
		Commands: []rpc.CommandDecl{{
			Name:     rollbackCmd,
			Failures: []rpc.CommandFailureDecl{{Message: "should unwind", Fix: statusFix}},
		}},
		Families: []rpc.FamilyDecl{
			{Name: "not-ipv4/failures", Mode: "both", AFI: uint16(family.AFIIPv4), SAFI: 205},
		},
	})
	require.Error(t, rbErr)
	assert.Contains(t, rbErr.Error(), "family")
	assert.Nil(t, command.FailuresForCommand(rollbackCmd), "failed Stage 1 must unwind command failures")

	// Conflicting Stage 1 failure declaration returns an error without panicking
	// and preserves the existing in-tree declaration.
	existing := command.CommandFailure{Message: "existing in-tree failure", Fix: statusFix}
	command.RegisterFailures([]string{conflictCmd}, existing)
	cfProc := process.NewProcess(plugin.PluginConfig{Name: conflictPlugin, Internal: true})
	cfSink := &engineStartupSink{s: s, proc: cfProc}
	var cfErr error
	require.NotPanics(t, func() {
		cfErr = cfSink.onRegistration(&rpc.DeclareRegistrationInput{
			ProtocolVersion: rpc.ProtocolVersion,
			Commands: []rpc.CommandDecl{{
				Name:     conflictCmd,
				Failures: []rpc.CommandFailureDecl{{Message: "conflicting plugin failure", Fix: statusFix}},
			}},
		})
	})
	require.Error(t, cfErr)
	assert.Contains(t, cfErr.Error(), conflictPlugin)
	assert.Contains(t, cfErr.Error(), conflictCmd)
	assert.Equal(t, []command.CommandFailure{existing}, command.FailuresForCommand(conflictCmd))
	assert.Empty(t, s.registry.LookupCommand(conflictCmd), "refused plugin must not leave registry rows behind")
}
