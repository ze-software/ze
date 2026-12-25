// Design: docs/architecture/api/process-protocol.md -- tier-ordered startup, and the plugin only an optional dependency loads
// Related: startup_optional.go -- dropOptionalStartup, reportOptionalStartupsLeftOut, holdDownOnReject, restoreHeldDown
// Related: reload_tx.go -- finishWithLock, which settles an older scope when a newer one is accepted

package server

import (
	"context"
	"errors"
	"net"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command/commandtest"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/instancekey/keytest"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	leftOutLine      = "ze started without plugin"
	startupFailedLog = "plugin startup failed"
)

// filterDeclaringStartupPlugin is the engine of a plugin that declares one
// import filter at Stage 1, so the Stage 1 filter judge reads it.
func filterDeclaringStartupPlugin(name string) func(net.Conn) int {
	return func(conn net.Conn) int {
		p := sdk.NewWithConn(name, conn)
		if err := p.Run(context.Background(), &sdk.Registration{
			Filters: []sdk.FilterDecl{{Name: "g", Direction: rpc.FilterImport}},
		}); err != nil {
			return 1
		}
		return 0
	}
}

// TestBootFailsWhenAnOptionalOnlyPluginRefusesALoadedChain boots a config whose
// section owner pulls, as an optional dependency, a provider the Stage 1 judge
// refuses because a chain the loaded config holds names a filter it does not
// declare. A family owner waits for phase 3.
//
// VALIDATES: the boot fails with the refused chain as its startup error, at
// the phase that met it: phase 3 never starts its plugin, and no line says ze
// started without the provider; the failure itself is logged.
// PREVENTS: an optional-only plugin's refused chain recorded as the startup
// error while the phase carries on (dropOptionalStartup answering nil), so
// later phases start plugins, "ze started without plugin" is logged, and ze
// then exits on the recorded refusal.
func TestBootFailsWhenAnOptionalOnlyPluginRefusesALoadedChain(t *testing.T) {
	snap := registry.Snapshot()
	registry.Reset()
	t.Cleanup(func() { registry.Restore(snap) })
	previous := registry.SetFilterDeclarationCheck(func(name string, _ []registry.DeclaredFilter) error {
		if name != optProvider {
			return nil
		}
		return registry.RefuseLoadedChain(errors.New(chainRefusedMessage))
	})
	t.Cleanup(func() { registry.SetFilterDeclarationCheck(previous) })
	var familyStarts atomic.Int32
	running := runningStartupPlugin(optFamOwner)
	registerOptionalStub(t, &registry.Registration{
		Name: optOwner, ConfigRoots: []string{optOwnerRoot}, OptionalDependencies: []string{optProvider},
	})
	registerOptionalStub(t, &registry.Registration{Name: optProvider, RunEngine: filterDeclaringStartupPlugin(optProvider)})
	registerOptionalStub(t, &registry.Registration{
		Name: optFamOwner, Families: []string{optFamily},
		RunEngine: func(conn net.Conn) int {
			familyStarts.Add(1)
			return running(conn)
		},
	})
	logs := captureServerWarnLogs(t)

	_, _, err := bootOptionalStartup(t, []string{optOwnerRoot}, []string{optFamily}, nil)

	require.Error(t, err, "a loaded chain the plugin refuses fails the boot")
	assert.ErrorIs(t, err, registry.ErrLoadedChainRefused)
	assert.Equal(t, int32(0), familyStarts.Load(), "the phase that met the refused chain fails, so phase 3 never starts")
	assert.Contains(t, logs.String(), startupFailedLog, "the provider's failure is logged")
	assert.NotContains(t, logs.String(), leftOutLine, "a boot that fails never says ze started without a plugin")
}

// TestBootReportsALeftOutPluginOnlyOnceTheBootSucceeds boots a config that
// leaves an optional-only provider out, once with a reactor that accepts the
// loaded config and once with one that refuses it at the completion step
// (SignalPluginStartupComplete), after every plugin phase.
//
// VALIDATES: the line saying ze started without the provider is written when
// the boot succeeds, and never when the completion step refuses the boot.
// PREVENTS: the line written before signalStartupComplete, which can still
// refuse the boot, so an operator reads that ze started and ze exits.
func TestBootReportsALeftOutPluginOnlyOnceTheBootSucceeds(t *testing.T) {
	for _, refuse := range []bool{false, true} {
		name := "boot-succeeds"
		if refuse {
			name = "completion-refuses"
		}
		t.Run(name, func(t *testing.T) {
			registerOptionalStartupFixture(t, false, false)
			var reactor plugin.ReactorLifecycle
			if refuse {
				reactor = &startupRefusingReactor{mockReactor: &mockReactor{}, refusal: errors.New("the reactor refuses the loaded config")}
			}
			logs := captureServerWarnLogs(t)

			_, pm, err := bootOptionalStartup(t, []string{optOwnerRoot, optSiblingRoot}, nil, reactor)

			require.NotNil(t, pm)
			assertLeftOut(t, pm, optProvider)
			assert.Contains(t, logs.String(), startupFailedLog, "the provider's failure is logged")
			if refuse {
				require.Error(t, err, "the completion step refuses the boot")
				assert.NotContains(t, logs.String(), leftOutLine, "a refused boot never says ze started without a plugin")
				return
			}
			require.NoError(t, err)
			assert.Contains(t, logs.String(), leftOutLine+" "+optProvider, "a boot that succeeds names the plugin it started without")
		})
	}
}

// TestFailedFamilyPhaseReportsNoLeftOutPluginWhenCompletionRefuses boots a
// family phase that leaves an optional-only provider out and then fails,
// which records no startup failure, with a reactor that refuses the loaded
// config at the completion step.
//
// VALIDATES: the failed family phase reports the plugins ze started without
// only after the completion step, so a refused boot logs no such line.
// PREVENTS: the phase-3-failure path writing the line before
// signalStartupComplete refuses the boot.
func TestFailedFamilyPhaseReportsNoLeftOutPluginWhenCompletionRefuses(t *testing.T) {
	snap := registry.Snapshot()
	registry.Reset()
	t.Cleanup(func() { registry.Restore(snap) })
	registerOptionalStub(t, &registry.Registration{
		Name:                 optFamOwner,
		Families:             []string{optFamily},
		Dependencies:         []string{optFamHelper},
		OptionalDependencies: []string{optFamProvider},
		RunEngine:            refusingStartupPlugin(optFamOwner),
	})
	registerOptionalStub(t, &registry.Registration{Name: optFamHelper})
	registerOptionalStub(t, &registry.Registration{Name: optFamProvider, RunEngine: refusingStartupPlugin(optFamProvider)})
	reactor := &startupRefusingReactor{mockReactor: &mockReactor{}, refusal: errors.New("the reactor refuses the loaded config")}
	logs := captureServerWarnLogs(t)

	_, pm, err := bootOptionalStartup(t, nil, []string{optFamily}, reactor)

	require.Error(t, err, "the completion step refuses the boot")
	require.NotNil(t, pm)
	assertLeftOut(t, pm, optFamProvider)
	assert.Contains(t, logs.String(), startupFailedLog, "the provider's failure is logged")
	assert.NotContains(t, logs.String(), leftOutLine, "a refused boot never says ze started without a plugin")
}

// TestBootLeftOutLineNamesThePluginThatRunsWithoutIt boots an owner that
// pulls a plugin as an optional dependency, that plugin hard-depending on a
// provider that fails its handshake: boot leaves both out.
//
// VALIDATES: the line for the provider names the owner, the plugin that runs
// without it, never the plugin boot left out with it.
// PREVENTS: "only opt-later loads it, so opt-later runs without it" for a
// plugin that does not run either (interface under connected, on Linux).
func TestBootLeftOutLineNamesThePluginThatRunsWithoutIt(t *testing.T) {
	snap := registry.Snapshot()
	registry.Reset()
	t.Cleanup(func() { registry.Restore(snap) })
	registerOptionalStub(t, &registry.Registration{
		Name: optOwner, ConfigRoots: []string{optOwnerRoot}, OptionalDependencies: []string{optLater},
	})
	registerOptionalStub(t, &registry.Registration{Name: optLater, Dependencies: []string{optProvider}})
	registerOptionalStub(t, &registry.Registration{Name: optProvider, RunEngine: refusingStartupPlugin(optProvider)})
	logs := captureServerWarnLogs(t)

	_, pm, err := bootOptionalStartup(t, []string{optOwnerRoot}, nil, nil)

	require.NoError(t, err)
	assertRunning(t, pm, optOwner)
	assertLeftOut(t, pm, optProvider, optLater)
	assert.Contains(t, logs.String(), leftOutLine+" "+optProvider+", which did not start: only "+optOwner+" loads it",
		"the provider's line names the owner, which runs")
	assert.NotContains(t, logs.String(), "only "+optLater+" loads it", "a plugin left out is never named as the one that runs without it")
}

// TestAcceptedReloadKeepsWhatARejectedOlderScopeStarted starts the provider
// boot left out in an older reload scope, accepts a newer reload built on it,
// and rejects the older scope: before the newer acceptance, and after it.
//
// VALIDATES: the provider the accepted config needs keeps running, the same
// process, with no stop record, and the accepted config runs.
// PREVENTS: the older scope's rejection, settled by the newer acceptance
// (finishWithLock) or arriving after it, ending its held-down record as
// rejected, which stops the provider and restores the stale boot stop record.
func TestAcceptedReloadKeepsWhatARejectedOlderScopeStarted(t *testing.T) {
	for _, rejectFirst := range []bool{true, false} {
		name := "accepted-first"
		if rejectFirst {
			name = "rejected-first"
		}
		t.Run(name, func(t *testing.T) {
			s, pm, reactor, refuse := bootDroppedProvider(t, false)
			refuse.Store(false)
			older := withRoot(reactor.GetConfigTree(), optProviderRoot)
			newer := withRoot(older, optLaterRoot)
			olderCtx, finishOlder := s.DeferReloadAcceptance(t.Context())
			defer finishOlder(false) //nolint:errcheck // Cleanup; the completion outcome is asserted below.
			require.NoError(t, s.ReloadConfig(olderCtx, older))
			assertRunning(t, pm, optProvider)
			provider := pm.Get(keytest.Default(optProvider))

			if rejectFirst {
				newerCtx, finishNewer := s.DeferReloadAcceptance(t.Context())
				defer finishNewer(false) //nolint:errcheck // Cleanup; the completion outcome is asserted below.
				require.NoError(t, s.ReloadConfig(newerCtx, newer))
				require.NoError(t, finishOlder(false))
				require.NoError(t, finishNewer(true))
			} else {
				require.NoError(t, s.ReloadConfig(t.Context(), newer))
				require.NoError(t, finishOlder(false))
			}

			assert.Equal(t, newer, reactor.GetConfigTree(), "the accepted config runs")
			assert.Same(t, provider, pm.Get(keytest.Default(optProvider)), "the provider the accepted config needs keeps running")
			assertRunning(t, pm, optProvider, optLater)
			assert.Eventually(t, func() bool {
				_, down := pm.StopOf(keytest.Default(optProvider))
				return !down
			}, 5*time.Second, 10*time.Millisecond, "a provider that runs carries no stop record")
		})
	}
}

// TestRejectedScopeHoldsDownABootDropItStarted starts the provider boot left
// out in a reload whose own start succeeds, then the hub refuses the reload
// at a later step (the scope is rejected).
//
// VALIDATES: the running config keeps serving and the provider ends as boot
// left it: down, configured, with its boot stop record and the auto-load
// reason boot recorded; once its failure is corrected, `ze request plugin
// restart` starts it. It runs for an auto-loaded provider and for an endpoint
// dependency resolution added beside a written one.
// PREVENTS: a refused reload that started the provider leaving it running for
// a config that does not run, unknown to `ze doctor` and to the restart, or
// stripped of its reason, so `| implied` drops it and a later removal of the
// plugin that loaded it never stops it.
func TestRejectedScopeHoldsDownABootDropItStarted(t *testing.T) {
	for _, tc := range bootDropReloadCases() {
		t.Run(tc.name, func(t *testing.T) {
			s, pm, reactor, refuse := bootDroppedProvider(t, tc.impliedEndpoint)
			bootStop, _ := pm.StopOf(keytest.Default(optProvider))
			bootReason, bootRecorded := s.AutoLoadReasonFor(keytest.Default(optProvider))
			require.True(t, bootRecorded, "boot keeps the reason of the provider it left out")
			running := reactor.GetConfigTree()
			refuse.Store(false)
			ctx, finish := s.DeferReloadAcceptance(t.Context())
			defer finish(false) //nolint:errcheck // Cleanup; the completion outcome is asserted below.
			require.NoError(t, s.ReloadConfig(ctx, withRoot(running, tc.root)))
			assertRunning(t, pm, optProvider)

			require.NoError(t, finish(false), "the hub refuses the reload at a later step")

			assert.Equal(t, running, reactor.GetConfigTree(), "the running config keeps serving")
			assertLeftOut(t, pm, optProvider)
			stop, _ := pm.StopOf(keytest.Default(optProvider))
			assert.Equal(t, bootStop.Detail, stop.Detail, "the boot stop record returns")
			assert.Contains(t, pm.ConfiguredKeys(), keytest.Default(optProvider), "the provider stays configured")
			reason, recorded := s.AutoLoadReasonFor(keytest.Default(optProvider))
			require.True(t, recorded, "the reason boot recorded returns")
			assert.Equal(t, bootReason, reason)

			resp := restartByCommand(t, &CommandContext{Server: s}, commandtest.Args("name", optProvider))
			require.Equal(t, plugin.StatusDone, resp.Status, "the restart handle survives the refused reload: %s", resp.Error)
			assertRunning(t, pm, optProvider)
		})
	}
}

// TestReloadRemovingTheLoaderDropsABootDrop boots a config that leaves the
// owner's optional provider and its hard dependent out, then reloads a config
// without the owner's section.
//
// VALIDATES: boot keeps the dependency reason of each plugin it left out, so
// the reload that stops the owner stops reporting both: neither is configured
// nor carries a stop record, and neither keeps a reason; the sibling runs on
// and the reload's config runs.
// PREVENTS: the boot rollback erasing the reason (releaseStoppedProcess), so
// collectOrphanedDependencies spares the plugins left out after their loader
// went, and `ze doctor` keeps raising doctor-plugin-stopped with a restart
// fix for plugins nothing needs.
func TestReloadRemovingTheLoaderDropsABootDrop(t *testing.T) {
	s, pm, reactor, _ := bootDroppedProvider(t, false)
	assertLeftOut(t, pm, optProvider, optProviderUser)
	reason, recorded := s.AutoLoadReasonFor(keytest.Default(optProvider))
	require.True(t, recorded, "boot keeps the reason of the provider it left out")
	assert.Equal(t, AutoLoadReasonDependency, reason.Kind)
	assert.Equal(t, optOwner, reason.Source)
	sibling := pm.Get(keytest.Default(optSibling))
	candidate := map[string]any{optSiblingRoot: map[string]any{"enabled": true}}

	require.NoError(t, s.ReloadConfig(t.Context(), candidate))

	assert.Equal(t, candidate, reactor.GetConfigTree(), "the reload's config runs")
	assert.Same(t, sibling, pm.Get(keytest.Default(optSibling)), "the sibling runs on")
	assert.Nil(t, pm.Get(keytest.Default(optOwner)), "the owner of the removed section stops")
	for _, name := range []string{optProvider, optProviderUser} {
		_, down := pm.StopOf(keytest.Default(name))
		assert.False(t, down, "%s: a plugin nothing needs carries no stop record", name)
		assert.NotContains(t, pm.ConfiguredKeys(), keytest.Default(name), "%s: a plugin nothing needs is no longer configured", name)
		_, recorded := s.AutoLoadReasonFor(keytest.Default(name))
		assert.False(t, recorded, "%s: a plugin nothing needs keeps no reason", name)
	}
}
