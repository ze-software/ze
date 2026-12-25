// Design: docs/architecture/api/process-protocol.md -- config reload restarts configured down plugins (AC-3, AC-12, D-B)
// Related: reload.go -- reloadConfig, reloadRestartDownNames, restartDownPluginsForReload
// Related: ../process/stopped.go -- ProcessManager.StoppedKeys
// Related: restart.go -- lateCleanupRecord, openPolicyOwedRecord
// Related: startup_optional.go -- optionalLeftOut, holdDownOnReject, restoreHeldDown

package server

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config/transaction"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/instancekey/keytest"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	reloadDownWait    = 10 * time.Second
	reloadDownPoll    = 10 * time.Millisecond
	reloadDownKeyMode = "mode"
	reloadDownValOld  = "old"
)

type reloadDownPluginOpts struct {
	name              string
	configRoots       []string
	wantsConfigRoots  []string
	dependencies      []string
	commandName       string
	policy            rpc.FailurePolicy
	wantsValidateOpen bool
	capsFn            func(gen int64) []sdk.CapabilityDecl
	crashGen1         <-chan struct{}
	exitThroughGen    int64
	failConfigureFrom int64
	refuseVerify      *atomic.Bool
	onStart           func(name string, gen int64)
	onConfigure       func(gen int64, sections []sdk.ConfigSection)
	onVerify          func(gen int64, sections []sdk.ConfigSection)
	onApply           func(gen int64, diff []sdk.ConfigDiffSection)
}

func registerReloadDownPlugin(t *testing.T, opts reloadDownPluginOpts) *atomic.Int64 {
	t.Helper()

	starts := &atomic.Int64{}
	var commands []sdk.CommandDecl
	if opts.commandName != "" {
		commands = []sdk.CommandDecl{{Name: opts.commandName}}
	}

	require.NoError(t, registry.Register(registry.Registration{
		Name:         opts.name,
		Description:  "reload down-plugin test plugin",
		ConfigRoots:  opts.configRoots,
		Dependencies: opts.dependencies,
		Commands:     commands,
		CLIHandler:   func([]string) int { return 0 },
		RunEngine: func(conn net.Conn) int {
			gen := starts.Add(1)
			if opts.onStart != nil {
				opts.onStart(opts.name, gen)
			}
			p := sdk.NewWithConn(opts.name, conn)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			if gen == 1 && opts.crashGen1 != nil {
				go crashOnSignal(opts.crashGen1, cancel)
			}
			if opts.exitThroughGen > 0 && gen <= opts.exitThroughGen {
				p.OnAllPluginsReady(func() error {
					cancel()
					return nil
				})
			}
			p.OnConfigure(func(sections []sdk.ConfigSection) error {
				if opts.onConfigure != nil {
					opts.onConfigure(gen, sections)
				}
				if opts.failConfigureFrom > 0 && gen >= opts.failConfigureFrom {
					return errors.New("simulated configure refusal on restart")
				}
				return nil
			})
			if opts.capsFn != nil {
				p.DeclareCapabilitiesFrom(func([]sdk.ConfigSection) (sdk.CapabilityDeclaration, error) {
					return sdk.CapabilityDeclaration{Capabilities: opts.capsFn(gen)}, nil
				})
			}
			if opts.wantsValidateOpen {
				p.OnValidateOpen(func(*sdk.ValidateOpenInput) *sdk.ValidateOpenOutput {
					return &sdk.ValidateOpenOutput{Accept: true}
				})
			}
			if len(opts.wantsConfigRoots) > 0 {
				p.OnConfigVerify(func(sections []sdk.ConfigSection) error {
					if opts.onVerify != nil {
						opts.onVerify(gen, sections)
					}
					if opts.refuseVerify != nil && opts.refuseVerify.Load() {
						return errors.New("simulated verify refusal")
					}
					return nil
				})
				p.OnConfigApply(func(diff []sdk.ConfigDiffSection) error {
					if opts.onApply != nil {
						opts.onApply(gen, diff)
					}
					return nil
				})
			}
			if opts.commandName != "" {
				p.OnExecuteCommand(func(_, _ string, _ []string, _ string, _ []sdk.PipeOperation) (string, any, error) {
					return rpc.StatusDone, map[string]any{"generation": gen}, nil
				})
			}

			reg := &sdk.Registration{
				FailurePolicy: opts.policy,
				WantsConfig:   opts.wantsConfigRoots,
				Commands:      commands,
			}
			if err := p.Run(ctx, reg); err != nil {
				return 1
			}
			return 0
		},
	}))

	return starts
}

func newReloadDownServer(t *testing.T, initialTree map[string]any) (*Server, *lifecycleTestSpawner, *removalRecoveryReactor) {
	t.Helper()

	s, spawner := newLifecycleStartupServer(t)
	s.SetShutdownFunc(func() {})
	reactor := &removalRecoveryReactor{tree: initialTree}
	s.reactor = reactor
	return s, spawner, reactor
}

func waitPluginRetired(t *testing.T, pm *process.ProcessManager, name string, wantCause process.StopCause) {
	t.Helper()

	require.Eventually(t, func() bool {
		if pm.Get(keytest.Default(name)) != nil {
			return false
		}
		stop, down := pm.StopOf(keytest.Default(name))
		if !down {
			return false
		}
		return stop.Cause == wantCause
	}, reloadDownWait, reloadDownPoll, "plugin %s did not retire with stop cause %v", name, wantCause)
}

func hasStoppedWarning(name string) bool {
	warnings := report.Warnings()
	for i := range warnings {
		if warnings[i].Code == diagnostic.CodeDoctorPluginStopped && warnings[i].Subject == name {
			return true
		}
	}
	return false
}

// TestReloadRestartsDownPlugin verifies that a config reload with an empty
// diff restarts a configured plugin holding a stop record through
// restartPluginReplacement, delivers the running config, restores its command,
// and clears its stop record and doctor-plugin-stopped warning.
//
// VALIDATES: AC-3 (D-B) -- empty-diff reload restarts a retired down plugin.
// PREVENTS: reloadConfig's empty-diff fast path leaving a retired plugin down.
func TestReloadRestartsDownPlugin(t *testing.T) {
	snap := registry.Snapshot()
	registry.Reset()
	t.Cleanup(func() { registry.Restore(snap) })
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)

	const (
		name        = "reload-down-empty"
		root        = "reload-down-empty-root"
		commandName = "show reload-down-empty status"
	)

	crash := make(chan struct{})
	var (
		mu             sync.Mutex
		gen2ConfigData string
	)
	starts := registerReloadDownPlugin(t, reloadDownPluginOpts{
		name:             name,
		wantsConfigRoots: []string{root},
		commandName:      commandName,
		policy:           rpc.FailureIgnore,
		crashGen1:        crash,
		onConfigure: func(gen int64, sections []sdk.ConfigSection) {
			if gen != 2 {
				return
			}
			mu.Lock()
			defer mu.Unlock()
			for _, sec := range sections {
				if sec.Root == root {
					gen2ConfigData = sec.Data
				}
			}
		},
	})

	runningTree := map[string]any{root: map[string]any{reloadDownKeyMode: "v1"}}
	s, spawner, _ := newReloadDownServer(t, runningTree)
	require.NoError(t, s.runPluginPhase([]plugin.PluginConfig{
		{Name: name, Internal: true, Encoder: plugin.EncodingJSON},
	}))
	s.dispatcher.Registry().Freeze()

	close(crash)
	waitPluginRetired(t, spawner.pm, name, process.StopPolicyExit)
	require.Equal(t, keytest.Defaults(name), spawner.pm.StoppedKeys())
	require.Nil(t, s.dispatcher.Registry().Lookup(commandName), "retired plugin command must be unregistered")
	require.True(t, hasStoppedWarning(name), "retired plugin must carry doctor-plugin-stopped warning")

	require.NoError(t, s.ReloadConfig(t.Context(), runningTree))

	assert.Equal(t, int64(2), starts.Load(), "empty-diff reload must spawn generation 2")
	proc := spawner.pm.Get(keytest.Default(name))
	require.NotNil(t, proc, "restarted plugin must hold its manager slot")
	assert.Equal(t, plugin.StageRunning, proc.Stage())

	_, stillDown := spawner.pm.StopOf(keytest.Default(name))
	assert.False(t, stillDown, "restarted plugin stop record must clear")
	assert.Empty(t, spawner.pm.StoppedKeys(), "StoppedKeys must be empty once down plugin restarted")
	assert.False(t, hasStoppedWarning(name), "doctor-plugin-stopped warning must clear once running")

	cmd := s.dispatcher.Registry().Lookup(commandName)
	require.NotNil(t, cmd, "restarted plugin command must be registered again")
	assert.Same(t, proc, cmd.Process, "command must dispatch to generation 2")

	mu.Lock()
	gotData := gen2ConfigData
	mu.Unlock()
	assert.Contains(t, gotData, `"v1"`, "restarted plugin must receive the running config at Stage 2")
}

// TestReloadWithDiffRestartsDownPluginBeforeVerify verifies that a config
// reload carrying a diff restarts a configured down plugin BEFORE building the
// affected set, so the restarted plugin receives verify and apply of the diff.
//
// VALIDATES: AC-3 (D-B) -- restarted down plugin participates in verify and apply.
// PREVENTS: committing a config change whose owning plugin was down and never verified it.
func TestReloadWithDiffRestartsDownPluginBeforeVerify(t *testing.T) {
	snap := registry.Snapshot()
	registry.Reset()
	t.Cleanup(func() { registry.Restore(snap) })
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)

	const (
		name = "reload-down-diff"
		root = "reload-down-diff-root"
	)

	crash := make(chan struct{})
	var (
		mu             sync.Mutex
		gen2ConfigData string
		gen2VerifyData string
		gen2ApplyCount int
	)
	starts := registerReloadDownPlugin(t, reloadDownPluginOpts{
		name:             name,
		configRoots:      []string{root},
		wantsConfigRoots: []string{root},
		policy:           rpc.FailureIgnore,
		crashGen1:        crash,
		onConfigure: func(gen int64, sections []sdk.ConfigSection) {
			if gen != 2 {
				return
			}
			mu.Lock()
			defer mu.Unlock()
			for _, sec := range sections {
				if sec.Root == root {
					gen2ConfigData = sec.Data
				}
			}
		},
		onVerify: func(gen int64, sections []sdk.ConfigSection) {
			if gen != 2 {
				return
			}
			mu.Lock()
			defer mu.Unlock()
			for _, sec := range sections {
				if sec.Root == root {
					gen2VerifyData = sec.Data
				}
			}
		},
		onApply: func(gen int64, diff []sdk.ConfigDiffSection) {
			if gen != 2 {
				return
			}
			mu.Lock()
			defer mu.Unlock()
			for _, sec := range diff {
				if sec.Root == root {
					gen2ApplyCount++
				}
			}
		},
	})

	runningTree := map[string]any{root: map[string]any{reloadDownKeyMode: "v1"}}
	candidateTree := map[string]any{root: map[string]any{reloadDownKeyMode: "v2"}}
	s, spawner, reactor := newReloadDownServer(t, runningTree)
	require.NoError(t, s.runPluginPhase([]plugin.PluginConfig{
		{Name: name, Internal: true, Encoder: plugin.EncodingJSON},
	}))

	close(crash)
	waitPluginRetired(t, spawner.pm, name, process.StopPolicyExit)

	require.NoError(t, s.ReloadConfig(t.Context(), candidateTree))

	assert.Equal(t, int64(2), starts.Load())
	proc := spawner.pm.Get(keytest.Default(name))
	require.NotNil(t, proc)
	assert.Equal(t, plugin.StageRunning, proc.Stage())

	_, stillDown := spawner.pm.StopOf(keytest.Default(name))
	assert.False(t, stillDown)

	mu.Lock()
	gotConfig := gen2ConfigData
	gotVerify := gen2VerifyData
	gotApply := gen2ApplyCount
	mu.Unlock()

	var cfgMap, verifyMap map[string]any
	require.NoError(t, json.Unmarshal([]byte(gotConfig), &cfgMap))
	require.NoError(t, json.Unmarshal([]byte(gotVerify), &verifyMap))
	cfgRoot, ok := cfgMap[root].(map[string]any)
	require.True(t, ok, "Stage 2 Configure section must wrap root %q: %v", root, cfgMap)
	verifyRoot, ok := verifyMap[root].(map[string]any)
	require.True(t, ok, "Verify section must wrap root %q: %v", root, verifyMap)
	assert.Equal(t, "v1", cfgRoot[reloadDownKeyMode], "Stage 2 Configure must deliver the running config")
	assert.Equal(t, "v2", verifyRoot[reloadDownKeyMode], "restarted plugin must verify the candidate diff")
	assert.Equal(t, 1, gotApply, "restarted plugin must apply the candidate diff")
	assert.Equal(t, candidateTree, reactor.GetConfigTree())
}

// TestReloadRefusedWhenDownPluginDoesNotStart verifies that when a configured
// down plugin fails to start during reload, the reload is refused before
// anything of the candidate is applied, the stop record stands naming the new
// failure cause, and the refusal names the plugin and its restart command.
//
// VALIDATES: AC-3 survivor -- failed down-plugin restart refuses the reload whole.
// PREVENTS: partial candidate apply when a down plugin fails to restart, or
// losing the new start-failure cause in doctor-plugin-stopped.
func TestReloadRefusedWhenDownPluginDoesNotStart(t *testing.T) {
	snap := registry.Snapshot()
	registry.Reset()
	t.Cleanup(func() { registry.Restore(snap) })
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)

	const (
		downName = "reload-down-fails"
		downRoot = "reload-down-fails-root"
		liveName = "reload-live-sibling"
		liveRoot = "reload-live-sibling-root"
	)

	crash := make(chan struct{})
	var liveVerifyCalls, liveApplyCalls atomic.Int64

	downStarts := registerReloadDownPlugin(t, reloadDownPluginOpts{
		name:              downName,
		wantsConfigRoots:  []string{downRoot},
		policy:            rpc.FailureIgnore,
		crashGen1:         crash,
		failConfigureFrom: 2,
	})
	registerReloadDownPlugin(t, reloadDownPluginOpts{
		name:             liveName,
		wantsConfigRoots: []string{liveRoot},
		policy:           rpc.FailureIgnore,
		onVerify: func(int64, []sdk.ConfigSection) {
			liveVerifyCalls.Add(1)
		},
		onApply: func(int64, []sdk.ConfigDiffSection) {
			liveApplyCalls.Add(1)
		},
	})

	runningTree := map[string]any{
		downRoot: map[string]any{"v": reloadDownValOld},
		liveRoot: map[string]any{"v": reloadDownValOld},
	}
	candidateTree := map[string]any{
		downRoot: map[string]any{"v": reloadDownValOld},
		liveRoot: map[string]any{"v": "new"},
	}
	s, spawner, reactor := newReloadDownServer(t, runningTree)
	require.NoError(t, s.runPluginPhase([]plugin.PluginConfig{
		{Name: downName, Internal: true, Encoder: plugin.EncodingJSON},
		{Name: liveName, Internal: true, Encoder: plugin.EncodingJSON},
	}))

	close(crash)
	waitPluginRetired(t, spawner.pm, downName, process.StopPolicyExit)

	err := s.ReloadConfig(t.Context(), candidateTree)
	require.Error(t, err, "reload must be refused when down plugin fails to start")
	assert.Contains(t, err.Error(), downName, "refusal must name the down plugin")
	assert.Contains(t, err.Error(), process.RestartCommand(downName), "refusal must name the restart command")

	assert.Equal(t, int64(2), downStarts.Load(), "reload must have attempted generation 2")
	assert.Nil(t, spawner.pm.Get(keytest.Default(downName)), "failed replacement must not remain in slot")
	assert.Equal(t, int64(0), liveVerifyCalls.Load(), "nothing of candidate may reach verify when down restart fails")
	assert.Equal(t, int64(0), liveApplyCalls.Load(), "nothing of candidate may be applied when down restart fails")
	assert.Equal(t, runningTree, reactor.GetConfigTree(), "running config tree must remain unchanged")

	stop, down := spawner.pm.StopOf(keytest.Default(downName))
	require.True(t, down, "failed restart must keep plugin recorded stopped")
	assert.Equal(t, process.StopRestartFailed, stop.Cause, "stop record must reflect the new restart failure cause")
	assert.Contains(t, stop.Detail, "simulated configure refusal on restart")

	event := serverEventOf(CodeDoctorConfigReloadRefused)
	require.NotNil(t, event, "refused reload must raise doctor-config-reload-refused")
	assert.Equal(t, process.RestartCommand(downName), event.Fix)
}

// TestReloadKeepsRespawnLimitDisable verifies that a config reload never lifts
// a respawn-limit disable, refuses the reload naming the plugin and
// `ze request plugin restart <name>`, preserves StopRespawnLimit, and leaves
// manual operator restart able to recover the plugin.
//
// VALIDATES: AC-3 survivor -- reload never lifts a respawn-limit disable.
// PREVENTS: a reload or managed push restarting a crash-looping plugin without
// explicit operator intervention.
func TestReloadKeepsRespawnLimitDisable(t *testing.T) {
	snap := registry.Snapshot()
	registry.Reset()
	t.Cleanup(func() { registry.Restore(snap) })
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)

	const (
		name     = "reload-respawn-bound"
		liveName = "reload-bound-sibling"
		liveRoot = "reload-bound-sibling-root"
	)

	// Generations 1..RespawnLimit+1 exit immediately on post-startup:
	// generation 1 + RespawnLimit automatic respawns = RespawnLimit+1 total starts,
	// and the (RespawnLimit+1)th exit hits the per-window respawn limit and disables the plugin.
	exitThrough := int64(process.RespawnLimit + 1)
	starts := registerReloadDownPlugin(t, reloadDownPluginOpts{
		name:           name,
		policy:         rpc.FailureRestart,
		exitThroughGen: exitThrough,
	})
	var liveApplyCalls atomic.Int64
	registerReloadDownPlugin(t, reloadDownPluginOpts{
		name:             liveName,
		wantsConfigRoots: []string{liveRoot},
		policy:           rpc.FailureIgnore,
		onApply: func(int64, []sdk.ConfigDiffSection) {
			liveApplyCalls.Add(1)
		},
	})

	runningTree := map[string]any{liveRoot: map[string]any{"v": reloadDownValOld}}
	candidateTree := map[string]any{liveRoot: map[string]any{"v": "new"}}
	s, spawner, reactor := newReloadDownServer(t, runningTree)
	require.NoError(t, s.runPluginPhase([]plugin.PluginConfig{
		{Name: name, Internal: true, Encoder: plugin.EncodingJSON},
		{Name: liveName, Internal: true, Encoder: plugin.EncodingJSON},
	}))
	s.sendPostStartupToAll()

	waitPluginRetired(t, spawner.pm, name, process.StopRespawnLimit)
	require.Equal(t, exitThrough, starts.Load(), "plugin must exhaust its per-window respawn limit")

	// Both empty-diff and diff reloads must refuse without lifting the disable.
	for _, tc := range []struct {
		label string
		tree  map[string]any
	}{
		{label: "empty-diff", tree: runningTree},
		{label: "with-diff", tree: candidateTree},
	} {
		report.ResetForTest()
		err := s.ReloadConfig(t.Context(), tc.tree)
		require.Error(t, err, "%s reload must be refused while plugin is disabled", tc.label)
		assert.ErrorIs(t, err, process.ErrProcessDisabled, "%s refusal must preserve ErrProcessDisabled", tc.label)
		assert.ErrorIs(t, err, transaction.ErrRestartRefused, "%s refusal must preserve ErrRestartRefused", tc.label)
		assert.Contains(t, err.Error(), name)
		assert.Contains(t, err.Error(), process.RestartCommand(name))
		assert.Equal(t, exitThrough, starts.Load(), "%s reload must not spawn a new generation", tc.label)
		assert.Equal(t, int64(0), liveApplyCalls.Load(), "%s reload must not apply candidate", tc.label)
		assert.Equal(t, runningTree, reactor.GetConfigTree())

		stop, down := spawner.pm.StopOf(keytest.Default(name))
		require.True(t, down, "%s reload must keep plugin stopped", tc.label)
		assert.Equal(t, process.StopRespawnLimit, stop.Cause, "%s reload must preserve StopRespawnLimit", tc.label)

		event := serverEventOf(CodeDoctorConfigReloadRefused)
		require.NotNil(t, event)
		assert.Equal(t, process.RestartCommand(name), event.Fix)
	}

	// Explicit operator restart (reenable = true) lifts the disable and recovers generation 7.
	require.NoError(t, s.txLock.acquire(t.Context()))
	replacement, err := s.restartPluginReplacementReenabled(keytest.Default(name))
	s.txLock.release()
	require.NoError(t, err)
	require.NotNil(t, replacement)
	assert.Equal(t, exitThrough+1, starts.Load())
	assert.Equal(t, plugin.StageRunning, replacement.Stage())
}

// TestReloadRemovingDownPluginClearsItsRecordsOnAcceptOnly verifies that a
// reload removing a configured down plugin does not restart it (R-5), keeps
// its configured entry, stop record, and owed OPEN-policy record intact if the
// reload is rejected (either at verify or at outer acceptance), and clears all
// three only once the reload scope is accepted.
//
// VALIDATES: AC-3 survivor, AC-11 survivor, R-5.
// PREVENTS: restarting a plugin the candidate removes, or clearing its stop
// and OPEN-policy records before reload acceptance.
func TestReloadRemovingDownPluginClearsItsRecordsOnAcceptOnly(t *testing.T) {
	snap := registry.Snapshot()
	registry.Reset()
	t.Cleanup(func() { registry.Restore(snap) })
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)

	const (
		downName    = "reload-remove-down"
		downRoot    = "reload-remove-down-root"
		blockerName = "reload-remove-blocker"
		blockerRoot = "reload-remove-blocker-root"
	)

	crash := make(chan struct{})
	var refuseVerify atomic.Bool

	downStarts := registerReloadDownPlugin(t, reloadDownPluginOpts{
		name:              downName,
		configRoots:       []string{downRoot},
		wantsConfigRoots:  []string{downRoot},
		policy:            rpc.FailureIgnore,
		wantsValidateOpen: true,
		crashGen1:         crash,
		capsFn: func(int64) []sdk.CapabilityDecl {
			return []sdk.CapabilityDecl{{
				Code:     openPolicyRoleCode,
				Encoding: sdk.CapEncodingHex,
				Payload:  openPolicyRoleProv,
				Peers:    []string{openPolicyPeerA},
			}}
		},
	})
	registerReloadDownPlugin(t, reloadDownPluginOpts{
		name:             blockerName,
		configRoots:      []string{blockerRoot},
		wantsConfigRoots: []string{blockerRoot},
		policy:           rpc.FailureIgnore,
		refuseVerify:     &refuseVerify,
	})

	runningTree := map[string]any{
		downRoot:    map[string]any{"enabled": true},
		blockerRoot: map[string]any{"v": reloadDownValOld},
	}
	s, spawner, _ := newReloadDownServer(t, runningTree)
	require.NoError(t, s.runPluginPhase([]plugin.PluginConfig{
		{Name: downName, Internal: true, Encoder: plugin.EncodingJSON},
		{Name: blockerName, Internal: true, Encoder: plugin.EncodingJSON},
	}))

	close(crash)
	waitPluginRetired(t, spawner.pm, downName, process.StopPolicyExit)
	require.True(t, s.openPolicyOwed.owed(downName), "retired OPEN-policy validator must be owed")
	require.True(t, hasInjectedRoleCap(s.GetPluginCapabilitiesForSelectors(openPolicyPeerA), downName, 0x00))

	// Case 1: Reload removes downRoot while blocker refuses verify.
	refuseVerify.Store(true)
	err := s.ReloadConfig(t.Context(), map[string]any{
		blockerRoot: map[string]any{"v": "rejected"},
	})
	require.Error(t, err, "reload must fail when sibling refuses verify")
	assert.Equal(t, int64(1), downStarts.Load(), "removed down plugin must never be restarted (R-5)")
	assert.Contains(t, spawner.pm.ConfiguredKeys(), keytest.Default(downName))
	_, stillDown := spawner.pm.StopOf(keytest.Default(downName))
	assert.True(t, stillDown, "verify-rejected reload must preserve stop record")
	assert.True(t, s.openPolicyOwed.owed(downName), "verify-rejected reload must preserve owed OPEN policy")
	assert.True(t, hasInjectedRoleCap(s.GetPluginCapabilitiesForSelectors(openPolicyPeerA), downName, 0x00))

	// Case 2: Reload removes downRoot and passes verify, then outer acceptance scope rejects.
	refuseVerify.Store(false)
	rejectCtx, finishReject := s.DeferReloadAcceptance(t.Context())
	require.NoError(t, s.ReloadConfig(rejectCtx, map[string]any{
		blockerRoot: map[string]any{"v": reloadDownValOld},
	}))
	assert.Equal(t, int64(1), downStarts.Load(), "removed down plugin must never be restarted (R-5)")
	require.NoError(t, finishReject(false))

	assert.Contains(t, spawner.pm.ConfiguredKeys(), keytest.Default(downName), "scope-rejected reload must keep configured entry")
	_, stillDown = spawner.pm.StopOf(keytest.Default(downName))
	assert.True(t, stillDown, "scope-rejected reload must preserve stop record")
	assert.True(t, s.openPolicyOwed.owed(downName), "scope-rejected reload must preserve owed OPEN policy")
	assert.True(t, hasInjectedRoleCap(s.GetPluginCapabilitiesForSelectors(openPolicyPeerA), downName, 0x00))

	// Case 3: Reload removes downRoot and outer acceptance scope accepts.
	acceptCtx, finishAccept := s.DeferReloadAcceptance(t.Context())
	defer finishAccept(false) //nolint:errcheck // Cleanup; accepted outcome is asserted below.
	require.NoError(t, s.ReloadConfig(acceptCtx, map[string]any{
		blockerRoot: map[string]any{"v": reloadDownValOld},
	}))
	require.NoError(t, finishAccept(true))

	assert.Equal(t, int64(1), downStarts.Load(), "removed down plugin must never be restarted (R-5)")
	assert.NotContains(t, spawner.pm.ConfiguredKeys(), keytest.Default(downName), "accepted reload must clear configured entry")
	_, stillDown = spawner.pm.StopOf(keytest.Default(downName))
	assert.False(t, stillDown, "accepted reload must clear stop record")
	assert.False(t, s.openPolicyOwed.owed(downName), "accepted reload must clear owed OPEN policy")
	assert.Empty(t, s.GetPluginCapabilitiesForSelectors(openPolicyPeerA), "accepted reload must clear kept capabilities")
}

// TestReloadAllRunningEmptyDiffStartsNothing verifies that an empty-diff
// reload when every configured plugin is already running remains a no-op that
// starts nothing and sends no verify or apply callbacks.
//
// VALIDATES: AC-3 -- the no-change fast path still does nothing when nothing is down.
// PREVENTS: an empty-diff reload churning live plugins when no stop record exists.
func TestReloadAllRunningEmptyDiffStartsNothing(t *testing.T) {
	snap := registry.Snapshot()
	registry.Reset()
	t.Cleanup(func() { registry.Restore(snap) })

	const (
		name = "reload-all-running"
		root = "reload-all-running-root"
	)

	var verifyCalls, applyCalls atomic.Int64
	starts := registerReloadDownPlugin(t, reloadDownPluginOpts{
		name:             name,
		wantsConfigRoots: []string{root},
		policy:           rpc.FailureIgnore,
		onVerify:         func(int64, []sdk.ConfigSection) { verifyCalls.Add(1) },
		onApply:          func(int64, []sdk.ConfigDiffSection) { applyCalls.Add(1) },
	})

	runningTree := map[string]any{root: map[string]any{reloadDownKeyMode: "v1"}}
	s, spawner, _ := newReloadDownServer(t, runningTree)
	require.NoError(t, s.runPluginPhase([]plugin.PluginConfig{
		{Name: name, Internal: true, Encoder: plugin.EncodingJSON},
	}))

	first := spawner.pm.Get(keytest.Default(name))
	require.NotNil(t, first)
	require.Empty(t, spawner.pm.StoppedKeys())

	require.NoError(t, s.ReloadConfig(t.Context(), runningTree))

	assert.Equal(t, int64(1), starts.Load(), "no-change reload with all plugins running must start nothing")
	assert.Same(t, first, spawner.pm.Get(keytest.Default(name)), "running process pointer must remain unchanged")
	assert.Equal(t, int64(0), verifyCalls.Load())
	assert.Equal(t, int64(0), applyCalls.Load())
}

// TestReloadDoesNotStartWhileCleanupOwed verifies that a reload refuses to
// start a down plugin whose stopped predecessor still owes its runtime
// cleanup, keeps doctor-plugin-stopped showing CleanupOwed, and starts the
// plugin on the next reload once that cleanup completes.
//
// VALIDATES: AC-12 -- reload passes through restartPluginProcess and honors
// lateCleanupRecord.
// PREVENTS: a reload starting a replacement whose name-keyed state a late
// cleanup of its predecessor would strip.
func TestReloadDoesNotStartWhileCleanupOwed(t *testing.T) {
	snap := registry.Snapshot()
	registry.Reset()
	t.Cleanup(func() { registry.Restore(snap) })
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)

	const (
		name = "reload-cleanup-owed"
		root = "reload-cleanup-owed-root"
	)

	crash := make(chan struct{})
	starts := registerReloadDownPlugin(t, reloadDownPluginOpts{
		name:             name,
		wantsConfigRoots: []string{root},
		policy:           rpc.FailureIgnore,
		crashGen1:        crash,
	})

	runningTree := map[string]any{root: map[string]any{reloadDownKeyMode: "v1"}}
	s, spawner, _ := newReloadDownServer(t, runningTree)
	require.NoError(t, s.runPluginPhase([]plugin.PluginConfig{
		{Name: name, Internal: true, Encoder: plugin.EncodingJSON},
	}))

	close(crash)
	waitPluginRetired(t, spawner.pm, name, process.StopPolicyExit)

	// Record a stopped predecessor whose runtime cleanup has not finished yet.
	stuckPredecessor := process.NewProcess(plugin.PluginConfig{Name: name, Internal: true})
	s.lateCleanups.owe(stuckPredecessor)
	require.True(t, s.cleanupOwed(keytest.Default(name)))

	err := s.ReloadConfig(t.Context(), runningTree)
	require.Error(t, err, "reload must be refused while stopped predecessor owes cleanup")
	assert.ErrorIs(t, err, errReplacedCleanupLate)
	assert.ErrorIs(t, err, transaction.ErrRestartRefused)
	assert.Contains(t, err.Error(), name)
	assert.Contains(t, err.Error(), "cleanup")
	assert.Contains(t, err.Error(), process.RestartCommand(name))
	assert.Equal(t, int64(1), starts.Load(), "reload must not start plugin while cleanup is owed")
	assert.Nil(t, spawner.pm.Get(keytest.Default(name)))

	stop, down := spawner.pm.StopOf(keytest.Default(name))
	require.True(t, down)
	assert.True(t, stop.CleanupOwed, "stop record must show CleanupOwed after late-cleanup refusal")

	docSnap, snapErr := s.doctorSnapshot()
	require.NoError(t, snapErr)
	foundOwed := false
	for i := range docSnap.Plugins {
		if docSnap.Plugins[i].Name == name {
			foundOwed = docSnap.Plugins[i].Down && docSnap.Plugins[i].CleanupOwed
		}
	}
	assert.True(t, foundOwed, "doctor snapshot must show plugin down with CleanupOwed")

	// Once the late cleanup finishes, the next reload starts generation 2.
	stuckPredecessor.RunRuntimeCleanupOnce(func() {})
	require.NoError(t, s.ReloadConfig(t.Context(), runningTree))

	assert.Equal(t, int64(2), starts.Load(), "next reload after cleanup finishes must start generation 2")
	proc := spawner.pm.Get(keytest.Default(name))
	require.NotNil(t, proc)
	assert.Equal(t, plugin.StageRunning, proc.Stage())
	_, stillDown := spawner.pm.StopOf(keytest.Default(name))
	assert.False(t, stillDown)
}

// TestReloadRestartsDownPluginsInDependencyOrder verifies that when multiple
// configured down plugins are restarted by a reload, dependencies restart
// before their dependents.
//
// VALIDATES: AC-3 (D-B) -- down plugins are ordered in dependency tiers.
// PREVENTS: restarting a dependent before its down prerequisite is running.
func TestReloadRestartsDownPluginsInDependencyOrder(t *testing.T) {
	snap := registry.Snapshot()
	registry.Reset()
	t.Cleanup(func() { registry.Restore(snap) })

	const (
		baseName = "reload-dep-z-base"
		topName  = "reload-dep-a-top"
	)

	crashBase := make(chan struct{})
	crashTop := make(chan struct{})

	var (
		mu          sync.Mutex
		restartSeq  []string
		recordPhase atomic.Bool
	)
	recordStart := func(pluginName string, _ int64) {
		if !recordPhase.Load() {
			return
		}
		mu.Lock()
		restartSeq = append(restartSeq, pluginName)
		mu.Unlock()
	}

	registerReloadDownPlugin(t, reloadDownPluginOpts{
		name:      baseName,
		policy:    rpc.FailureIgnore,
		crashGen1: crashBase,
		onStart:   recordStart,
	})
	registerReloadDownPlugin(t, reloadDownPluginOpts{
		name:         topName,
		dependencies: []string{baseName},
		policy:       rpc.FailureIgnore,
		crashGen1:    crashTop,
		onStart:      recordStart,
	})

	runningTree := map[string]any{}
	s, spawner, _ := newReloadDownServer(t, runningTree)
	require.NoError(t, s.runPluginPhase([]plugin.PluginConfig{
		{Name: topName, Internal: true, Encoder: plugin.EncodingJSON},
		{Name: baseName, Internal: true, Encoder: plugin.EncodingJSON},
	}))

	close(crashBase)
	close(crashTop)
	waitPluginRetired(t, spawner.pm, baseName, process.StopPolicyExit)
	waitPluginRetired(t, spawner.pm, topName, process.StopPolicyExit)

	recordPhase.Store(true)
	require.NoError(t, s.ReloadConfig(t.Context(), runningTree))

	mu.Lock()
	gotOrder := append([]string(nil), restartSeq...)
	mu.Unlock()
	assert.Equal(t, []string{baseName, topName}, gotOrder,
		"dependency base must restart before its dependent even when lexically later")
}

// TestReloadLeavesBootOptionalDropDownWhenNotNeeded verifies that a never-started
// boot-dropped optional-only plugin in s.optionalLeftOut is excluded from D-B's
// unconditional reload restart so an empty-diff or unrelated reload still runs
// without it under doctor-plugin-stopped.
//
// VALIDATES: AC-3 survivor and 2026-11-28 optional-drop decision.
// PREVENTS: every unrelated reload failing on a boot-dropped optional plugin.
func TestReloadLeavesBootOptionalDropDownWhenNotNeeded(t *testing.T) {
	s, pm, reactor, _ := bootDroppedProvider(t, false)
	running := reactor.GetConfigTree()

	// Empty-diff reload leaves the never-started boot-dropped optional plugin down.
	require.NoError(t, s.ReloadConfig(t.Context(), running))
	assertLeftOut(t, pm, optProvider)

	// Unrelated diff reload also leaves the boot-dropped optional plugin down.
	candidate := withRoot(running, optLaterRoot)
	require.NoError(t, s.ReloadConfig(t.Context(), candidate))
	assertRunning(t, pm, optLater)
	assertLeftOut(t, pm, optProvider)
}

// TestReloadAfterDrainBeganRefused verifies AC-15 at reloadConfig: once
// BeginDrain has sealed post-fence admission (while s.ctx is still live and
// s.stopping / s.stopEntered are false), ReloadConfig returns
// transaction.ErrShutdown and starts or restarts no plugin, even when a
// configured plugin is down with a stop record.
//
// VALIDATES: AC-15 -- post-fence drain seal refuses reloads (empty-diff and
// with-diff) before Server.Stop runs.
// PREVENTS: a reload during the stop drain restarting a down plugin or
// applying a candidate config before teardown.
func TestReloadAfterDrainBeganRefused(t *testing.T) {
	snap := registry.Snapshot()
	registry.Reset()
	t.Cleanup(func() { registry.Restore(snap) })
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)

	const (
		downName = "reload-after-drain-down"
		downRoot = "reload-after-drain-down-root"
		liveName = "reload-after-drain-live"
		liveRoot = "reload-after-drain-live-root"
	)

	crash := make(chan struct{})
	var liveVerifyCalls, liveApplyCalls atomic.Int64

	downStarts := registerReloadDownPlugin(t, reloadDownPluginOpts{
		name:             downName,
		wantsConfigRoots: []string{downRoot},
		policy:           rpc.FailureIgnore,
		crashGen1:        crash,
	})
	registerReloadDownPlugin(t, reloadDownPluginOpts{
		name:             liveName,
		wantsConfigRoots: []string{liveRoot},
		policy:           rpc.FailureIgnore,
		onVerify:         func(int64, []sdk.ConfigSection) { liveVerifyCalls.Add(1) },
		onApply:          func(int64, []sdk.ConfigDiffSection) { liveApplyCalls.Add(1) },
	})

	runningTree := map[string]any{
		downRoot: map[string]any{reloadDownKeyMode: reloadDownValOld},
		liveRoot: map[string]any{reloadDownKeyMode: reloadDownValOld},
	}
	candidateTree := map[string]any{
		downRoot: map[string]any{reloadDownKeyMode: reloadDownValOld},
		liveRoot: map[string]any{reloadDownKeyMode: "new"},
	}

	s, spawner, reactor := newReloadDownServer(t, runningTree)
	require.NoError(t, s.runPluginPhase([]plugin.PluginConfig{
		{Name: downName, Internal: true, Encoder: plugin.EncodingJSON},
		{Name: liveName, Internal: true, Encoder: plugin.EncodingJSON},
	}))

	close(crash)
	waitPluginRetired(t, spawner.pm, downName, process.StopPolicyExit)
	require.Equal(t, int64(1), downStarts.Load())

	// Seal post-fence admission via BeginDrain while s.ctx is still live.
	s.BeginDrain()
	require.True(t, s.drainBegan.Load())
	require.NoError(t, s.ctx.Err(), "s.ctx must stay live during drain")
	require.False(t, s.stopping.Load(), "s.stopping must stay false during drain")
	require.False(t, s.stopEntered.Load(), "s.stopEntered must stay false before Server.Stop")

	for _, tc := range []struct {
		label string
		tree  map[string]any
	}{
		{label: "empty-diff", tree: runningTree},
		{label: "with-diff", tree: candidateTree},
	} {
		t.Run(tc.label, func(t *testing.T) {
			err := s.ReloadConfig(t.Context(), tc.tree)
			require.ErrorIs(t, err, transaction.ErrShutdown)
			assert.Equal(t, int64(1), downStarts.Load(), "refused reload must not restart down plugin")
			assert.Nil(t, spawner.pm.Get(keytest.Default(downName)), "down plugin must stay out of slot")
			assert.Equal(t, int64(0), liveVerifyCalls.Load(), "refused reload must not run verify")
			assert.Equal(t, int64(0), liveApplyCalls.Load(), "refused reload must not run apply")
			assert.Equal(t, runningTree, reactor.GetConfigTree(), "running config tree must stay unchanged")
		})
	}
}

// TestFencedReloadCompletesAfterStopSignalBeforeDrain verifies the config-fence
// half of AC-15: after SignalShutdownRequested() and BEFORE BeginDrain(), an
// admitted ReloadConfig is NOT aborted by stopUnderWay() and completes its
// verify and apply cleanly, committing its diff; once BeginDrain() runs
// afterward, a subsequent ReloadConfig is refused with transaction.ErrShutdown.
//
// VALIDATES: AC-15 -- config-fence preservation between SignalShutdownRequested
// and BeginDrain, followed by post-fence admission seal at BeginDrain.
// PREVENTS: gating reloadConfig on stopUnderWay(), which would abort already-
// admitted commit reloads and confirmed-commit reverts during the config fence.
func TestFencedReloadCompletesAfterStopSignalBeforeDrain(t *testing.T) {
	snap := registry.Snapshot()
	registry.Reset()
	t.Cleanup(func() { registry.Restore(snap) })

	const (
		name = "reload-fenced-completes"
		root = "reload-fenced-completes-root"
	)

	var verifyCalls, applyCalls atomic.Int64
	registerReloadDownPlugin(t, reloadDownPluginOpts{
		name:             name,
		configRoots:      []string{root},
		wantsConfigRoots: []string{root},
		policy:           rpc.FailureIgnore,
		onVerify:         func(int64, []sdk.ConfigSection) { verifyCalls.Add(1) },
		onApply:          func(int64, []sdk.ConfigDiffSection) { applyCalls.Add(1) },
	})

	runningTree := map[string]any{root: map[string]any{reloadDownKeyMode: "v1"}}
	fencedTree := map[string]any{root: map[string]any{reloadDownKeyMode: "v2"}}
	postDrainTree := map[string]any{root: map[string]any{reloadDownKeyMode: "v3"}}

	s, _, reactor := newReloadDownServer(t, runningTree)
	require.NoError(t, s.runPluginPhase([]plugin.PluginConfig{
		{Name: name, Internal: true, Encoder: plugin.EncodingJSON},
	}))

	// Enter the config fence: SignalShutdownRequested ran, BeginDrain has not.
	s.SignalShutdownRequested()
	require.True(t, s.stopUnderWay(), "stopUnderWay must be true in the config fence")
	require.False(t, s.drainBegan.Load(), "BeginDrain must not have run yet")
	require.NoError(t, s.ctx.Err(), "s.ctx must stay live in the config fence")

	require.NoError(t, s.ReloadConfig(t.Context(), fencedTree),
		"an admitted reload during the config fence before BeginDrain must complete cleanly")
	assert.Equal(t, int64(1), verifyCalls.Load(), "fenced reload must run verify")
	assert.Equal(t, int64(1), applyCalls.Load(), "fenced reload must run apply")
	assert.Equal(t, fencedTree, reactor.GetConfigTree(), "fenced reload must commit its diff")

	// Once BeginDrain seals post-fence admission, later reloads are refused.
	s.BeginDrain()
	err := s.ReloadConfig(t.Context(), postDrainTree)
	require.ErrorIs(t, err, transaction.ErrShutdown)
	assert.Equal(t, int64(1), verifyCalls.Load(), "post-drain reload must not run verify")
	assert.Equal(t, int64(1), applyCalls.Load(), "post-drain reload must not run apply")
	assert.Equal(t, fencedTree, reactor.GetConfigTree(), "post-drain reload must leave committed tree intact")
}
