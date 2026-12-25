// Design: docs/architecture/api/process-protocol.md -- tier-ordered startup, and the plugin only an optional dependency loads
// Related: startup_optional.go -- optionalOnlyStartups, dropOptionalStartup, holdDownOnReject, restoreHeldDown
// Related: startup_api_count.go -- the API readiness shares these tests count

package server

import (
	"context"
	"errors"
	"maps"
	"net"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command/commandtest"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/instancekey"
	"github.com/ze-software/ze/internal/core/instancekey/keytest"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	optOwner        = "opt-owner"
	optOwnerRoot    = "opt-owner-root"
	optSibling      = "opt-sibling"
	optSiblingRoot  = "opt-sibling-root"
	optProvider     = "opt-provider"
	optProviderRoot = "opt-provider-root"
	optProviderUser = "opt-dependent"
	optLater        = "opt-later"
	optLaterRoot    = "opt-later-root"
	optLaterUser    = "opt-later-user"
	optLaterUseRoot = "opt-later-user-root"

	optFamOwner    = "opt-fam-owner"
	optFamHelper   = "opt-fam-helper"
	optFamProvider = "opt-fam-provider"
	optFamily      = "opt-test-afi/opt-test-safi"
)

// runningStartupPlugin is the engine of a plugin that completes its
// handshake and runs until its connection closes.
func runningStartupPlugin(name string) func(net.Conn) int {
	return func(conn net.Conn) int {
		p := sdk.NewWithConn(name, conn)
		if err := p.Run(context.Background(), &sdk.Registration{}); err != nil {
			return 1
		}
		return 0
	}
}

// refusingStartupPlugin is the engine of a plugin that refuses its config at
// Stage 2, so its handshake fails.
func refusingStartupPlugin(name string) func(net.Conn) int {
	return func(conn net.Conn) int {
		p := sdk.NewWithConn(name, conn)
		p.OnConfigure(func([]sdk.ConfigSection) error {
			return errors.New(name + " refuses its config")
		})
		if err := p.Run(context.Background(), &sdk.Registration{}); err != nil {
			return 1
		}
		return 0
	}
}

// switchableStartupPlugin is the engine of a plugin that refuses its config at
// Stage 2 while refuse holds, and completes its handshake otherwise, so one
// registration can fail at boot and start on a later attempt.
func switchableStartupPlugin(name string, refuse *atomic.Bool) func(net.Conn) int {
	return func(conn net.Conn) int {
		p := sdk.NewWithConn(name, conn)
		p.OnConfigure(func([]sdk.ConfigSection) error {
			if refuse.Load() {
				return errors.New(name + " refuses its config")
			}
			return nil
		})
		if err := p.Run(context.Background(), &sdk.Registration{}); err != nil {
			return 1
		}
		return 0
	}
}

func registerOptionalStub(t *testing.T, reg *registry.Registration) {
	t.Helper()
	r := *reg
	if r.Description == "" {
		r.Description = "optional startup test plugin"
	}
	if r.RunEngine == nil {
		r.RunEngine = runningStartupPlugin(r.Name)
	}
	r.CLIHandler = func([]string) int { return 0 }
	require.NoError(t, registry.Register(r))
}

// registerOptionalStartupFixture registers, in an isolated registry, an owner
// that loads from its config section and pulls a provider and that provider's
// hard dependent as optional dependencies, a sibling that loads from its own
// section in the provider's tier, and a provider that fails its handshake at
// Stage 2 unless providerRuns. hardEdge makes the owner's edge to the
// provider a hard one. Two plugins no boot config loads come with it, for the
// reload tests: one with a section of its own, and one whose section pulls
// the provider as an optional dependency.
func registerOptionalStartupFixture(t *testing.T, hardEdge, providerRuns bool) {
	t.Helper()
	var providerEngine func(net.Conn) int
	if !providerRuns {
		providerEngine = refusingStartupPlugin(optProvider)
	}
	registerOptionalStartupFixtureWith(t, hardEdge, providerEngine)
}

// registerOptionalStartupFixtureWith is registerOptionalStartupFixture with
// the provider's engine given, or the running stub when it is nil.
func registerOptionalStartupFixtureWith(t *testing.T, hardEdge bool, providerEngine func(net.Conn) int) {
	t.Helper()
	snap := registry.Snapshot()
	registry.Reset()
	t.Cleanup(func() { registry.Restore(snap) })

	owner := registry.Registration{
		Name:                 optOwner,
		Description:          "owner that can run without its optional providers",
		ConfigRoots:          []string{optOwnerRoot},
		OptionalDependencies: []string{optProvider, optProviderUser},
	}
	if hardEdge {
		owner.Dependencies = []string{optProvider}
		owner.OptionalDependencies = []string{optProviderUser}
	}
	registerOptionalStub(t, &owner)
	registerOptionalStub(t, &registry.Registration{Name: optSibling, ConfigRoots: []string{optSiblingRoot}})
	registerOptionalStub(t, &registry.Registration{
		Name: optProvider, ConfigRoots: []string{optProviderRoot}, RunEngine: providerEngine,
	})
	registerOptionalStub(t, &registry.Registration{Name: optProviderUser, Dependencies: []string{optProvider}})
	registerOptionalStub(t, &registry.Registration{Name: optLater, ConfigRoots: []string{optLaterRoot}})
	registerOptionalStub(t, &registry.Registration{
		Name: optLaterUser, ConfigRoots: []string{optLaterUseRoot}, OptionalDependencies: []string{optProvider},
	})
}

// apiCountReactor records how the plugin server moves the reactor's API
// readiness count: the net count, the lowest it went, and the signals.
// Safe for concurrent use: the handshake workers of a tier signal at once.
type apiCountReactor struct {
	*mockReactor
	mu      sync.Mutex
	count   int
	lowest  int
	signals int
}

func newAPICountReactor() *apiCountReactor {
	return &apiCountReactor{mockReactor: &mockReactor{}}
}

func (r *apiCountReactor) AddAPIProcessCount(n int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.count += n
	r.lowest = min(r.lowest, r.count)
}

func (r *apiCountReactor) SignalAPIReady() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.signals++
}

// totals answers the net count, the lowest it reached, and the signals.
func (r *apiCountReactor) totals() (count, lowest, signals int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.count, r.lowest, r.signals
}

// bootOptionalStartup runs the boot startup for a config holding paths and
// families, with reactor as the server's reactor when it is not nil, and
// answers the server, its process manager and the startup error.
func bootOptionalStartup(t *testing.T, paths, families []string, reactor plugin.ReactorLifecycle) (*Server, *process.ProcessManager, error) {
	t.Helper()
	return bootOptionalStartupWith(t, paths, families, reactor, nil)
}

// bootOptionalStartupWith is bootOptionalStartup with endpoints as the
// config's bus endpoints, written or added by dependency resolution.
func bootOptionalStartupWith(
	t *testing.T, paths, families []string, reactor plugin.ReactorLifecycle, endpoints []plugin.PluginConfig,
) (*Server, *process.ProcessManager, error) {
	t.Helper()
	s, spawner := newLifecycleStartupServer(t)
	s.config.Plugins = endpoints
	s.config.ConfiguredPaths = paths
	s.config.ConfiguredFamilies = families
	if reactor != nil {
		s.reactor = reactor
	}

	s.wg.Add(1)
	s.runPluginStartup()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	err := s.WaitForStartupComplete(ctx)
	return s, spawner.pm, err
}

// failReadyWork makes the ready work after the handshake (ProcessGenerationReady)
// fail for name, and restores the hooks when t ends.
func failReadyWork(t *testing.T, name string) {
	t.Helper()
	engineOperationMu.Lock()
	previous := processGenerationReady
	processGenerationReady = append(append([]ProcessGenerationReady(nil), previous...),
		func(_ context.Context, _ *Server, proc *process.Process) error {
			if proc.Name() != name {
				return nil
			}
			return errors.New(name + " ready work fails")
		})
	engineOperationMu.Unlock()
	t.Cleanup(func() {
		engineOperationMu.Lock()
		processGenerationReady = previous
		engineOperationMu.Unlock()
	})
}

func assertLeftOut(t *testing.T, pm *process.ProcessManager, names ...string) {
	t.Helper()
	for _, name := range names {
		assert.Nil(t, pm.Get(keytest.Default(name)), "%s must not run", name)
		stop, recorded := pm.StopOf(keytest.Default(name))
		require.True(t, recorded, "%s must carry a stop record for ze doctor", name)
		assert.Equal(t, process.StopHandshakeFailed, stop.Cause, "%s stop cause", name)
	}
}

func assertRunning(t *testing.T, pm *process.ProcessManager, names ...string) {
	t.Helper()
	for _, name := range names {
		proc := pm.Get(keytest.Default(name))
		require.NotNil(t, proc, "%s must run", name)
		assert.Equal(t, plugin.StageRunning, proc.Stage(), "%s must complete its handshake", name)
	}
}

// TestBootStartsWithoutAFailedOptionalOnlyPlugin boots a config whose section
// owner pulls, as optional dependencies, a provider that fails its handshake
// and a plugin that hard-depends on that provider.
//
// VALIDATES: ze starts. The owner and the provider's tier sibling run; the
// provider and its hard dependent do not, and each carries a stop record,
// which `ze doctor` reports under doctor-plugin-stopped
// (plan/records/ruling-optional-plugin-boot-failure.md). Neither plugin left
// out signaled, so each share is taken back once and the reactor's count
// equals the signals of the plugins that run.
// PREVENTS: a plugin only an optional dependency loads (bgp-rib's connected,
// connected's interface on Linux) failing its tier, its siblings and the
// daemon start; a hard dependent of a failed provider starting without it;
// peers held for the API timeout by a share nobody will signal.
func TestBootStartsWithoutAFailedOptionalOnlyPlugin(t *testing.T) {
	registerOptionalStartupFixture(t, false, false)
	reactor := newAPICountReactor()

	_, pm, err := bootOptionalStartup(t, []string{optOwnerRoot, optSiblingRoot}, nil, reactor)
	require.NoError(t, err, "a failed optional-only plugin must not fail the daemon start")
	require.NotNil(t, pm)

	assertRunning(t, pm, optOwner, optSibling)
	assertLeftOut(t, pm, optProvider, optProviderUser)
	stop, _ := pm.StopOf(keytest.Default(optProviderUser))
	assert.Contains(t, stop.Detail, optProvider, "the dependent's record names the provider that did not start")

	count, lowest, signals := reactor.totals()
	assert.Equal(t, 2, signals, "the owner and the sibling signal")
	assert.Equal(t, signals, count, "the count must equal the signals of the plugins that run")
	assert.GreaterOrEqual(t, lowest, 0, "the count must never go below zero")
}

// TestBootLeavesOutAnOptionalOnlyPluginWhoseReadyWorkFails is the other
// order: the provider completes its handshake, signals, and then its ready
// work fails.
//
// VALIDATES: the ready work belongs to the start the carve-out covers, so ze
// starts without the provider and without its hard dependent, which was
// already running. Both signaled before they were left out, so no share is
// taken back: the count still equals the signals.
// PREVENTS: a ready-work failure of a plugin the config does not name
// stopping ze; a share taken back after its signal, which releases the peers
// one plugin early; a hard dependent left running without its provider.
func TestBootLeavesOutAnOptionalOnlyPluginWhoseReadyWorkFails(t *testing.T) {
	registerOptionalStartupFixture(t, false, true)
	failReadyWork(t, optProvider)
	reactor := newAPICountReactor()

	_, pm, err := bootOptionalStartup(t, []string{optOwnerRoot, optSiblingRoot}, nil, reactor)
	require.NoError(t, err, "a failed optional-only plugin must not fail the daemon start")
	require.NotNil(t, pm)

	assertRunning(t, pm, optOwner, optSibling)
	assertLeftOut(t, pm, optProvider, optProviderUser)

	count, lowest, signals := reactor.totals()
	assert.Equal(t, 4, signals, "all four plugins signaled before two were left out")
	assert.Equal(t, signals, count, "a share whose plugin signaled is never taken back")
	assert.GreaterOrEqual(t, lowest, 0, "the count must never go below zero")
}

// TestBootFamilyPhaseTakesEachShareBackOnce boots a family phase that leaves
// an optional-only provider out in its first tier and then fails in its
// second, when the family owner refuses its config.
//
// VALIDATES: the failed phase takes back only the shares still unsettled,
// the owner's: the provider's share was taken back when it was left out, and
// the helper's stays, because the helper signaled. The count ends equal to
// the signals, and never goes below zero.
// PREVENTS: the phase's take-back counting the left-out provider a second
// time, which puts the count one below the signals received.
func TestBootFamilyPhaseTakesEachShareBackOnce(t *testing.T) {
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
	reactor := newAPICountReactor()

	_, pm, _ := bootOptionalStartup(t, nil, []string{optFamily}, reactor)
	require.NotNil(t, pm)
	assertLeftOut(t, pm, optFamProvider)

	count, lowest, signals := reactor.totals()
	assert.Equal(t, 1, signals, "only the helper signals")
	assert.Equal(t, signals, count, "each share is settled once: signaled, or taken back once")
	assert.GreaterOrEqual(t, lowest, 0, "the count must never go below zero")
}

// TestBootFailsWhenARequiredPluginFails is the polarity that makes the tests
// above discriminate: the same failing provider fails the start when the
// config holds its section, and when the owner names it as a hard dependency.
//
// VALIDATES: the carve-out covers only a plugin an optional edge alone loads;
// a written section and a hard dependency stay fail-closed (DESIGN-HISTORY.md,
// Plugin system, "ANY plugin failure aborts the whole startup tier").
// PREVENTS: a start that keeps running without every plugin that fails.
func TestBootFailsWhenARequiredPluginFails(t *testing.T) {
	cases := []struct {
		name     string
		hardEdge bool
		paths    []string
	}{
		{name: "provider section written", paths: []string{optOwnerRoot, optSiblingRoot, optProviderRoot}},
		{name: "hard dependency", hardEdge: true, paths: []string{optOwnerRoot, optSiblingRoot}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			registerOptionalStartupFixture(t, tc.hardEdge, false)

			_, pm, err := bootOptionalStartup(t, tc.paths, nil, nil)
			require.Error(t, err, "a required plugin's failure must fail the start")
			assert.Contains(t, err.Error(), optProvider, "the startup error names the failed plugin")
			if pm != nil {
				assert.Nil(t, pm.Get(keytest.Default(optOwner)), "the owner must not run without its required provider")
			}
		})
	}
}

// TestOptionalOnlyStartupsIsBootOnly asks the classifier directly, over the
// phase and the reasons boot records (getConfigPathPlugins).
//
// VALIDATES: at boot it answers the provider and its hard dependent, which
// boot recorded as dependencies, never the owner or a section owner; a plugin
// whose reason is not recorded is required; for the scope a reload's auto-load
// (startAutoLoaded) and a recovery (runPluginRecoveryPhase) start under, which
// leave initialBoot false, it answers nothing, so a reload whose config cannot
// be served stays refused.
// PREVENTS: a classifier that infers again what boot already recorded, a
// plugin with no recorded reason taken for optional, and a reload or a
// compensation that starts with a failed plugin left out and reports success.
func TestOptionalOnlyStartupsIsBootOnly(t *testing.T) {
	registerOptionalStartupFixture(t, false, false)
	s, _ := newLifecycleStartupServer(t)
	s.config.ConfiguredPaths = []string{optOwnerRoot, optSiblingRoot}

	phase, err := s.getConfigPathPlugins()
	require.NoError(t, err)
	require.ElementsMatch(t, []string{optOwner, optSibling, optProvider, optProviderUser}, configNames(phase))

	boot := configureConfig{initialBoot: true}
	got := s.optionalOnlyStartups(phase, boot)
	assert.Equal(t, map[instancekey.Key]bool{keytest.Default(optProvider): true, keytest.Default(optProviderUser): true}, got)

	tree := map[string]any{}
	assert.Nil(t, s.optionalOnlyStartups(phase, configureConfig{tree: tree}), "a reload keeps every plugin required")
	assert.Nil(t, s.optionalOnlyStartups(phase, configureConfig{tree: tree, recovering: true}), "a recovery keeps every plugin required")

	s.clearAutoLoadReason(keytest.Default(optProvider))
	got = s.optionalOnlyStartups(phase, boot)
	assert.Equal(t, map[instancekey.Key]bool{keytest.Default(optProviderUser): true}, got,
		"a plugin whose reason is not recorded is required; its dependent stays optional")
}

// configNames answers the process label of every config in plugins, in order.
func configNames(plugins []plugin.PluginConfig) []string {
	names := make([]string, len(plugins))
	for i, p := range plugins {
		names[i] = p.Name
	}
	return names
}

// TestBootFamilyPhaseSkipsAPluginPhaseOneLeftOut boots a config whose section
// owner (phase 1) and family owner (phase 3) both pull, as an optional
// dependency, a provider that fails its handshake.
//
// VALIDATES: phase 1 leaves the provider out, and phase 3 does not select it
// again although its rollback dropped its loaded mark: the provider's engine
// runs once, both owners run, and the reactor's count ends equal to the
// signals of the plugins that run.
// PREVENTS: phase 3 starting the left-out provider a second time, which adds
// an API readiness share the ledger already settled, so the share is never
// signaled nor taken back and the peers wait out the API timeout.
func TestBootFamilyPhaseSkipsAPluginPhaseOneLeftOut(t *testing.T) {
	snap := registry.Snapshot()
	registry.Reset()
	t.Cleanup(func() { registry.Restore(snap) })
	var providerStarts atomic.Int32
	refusing := refusingStartupPlugin(optProvider)
	registerOptionalStub(t, &registry.Registration{
		Name: optOwner, ConfigRoots: []string{optOwnerRoot}, OptionalDependencies: []string{optProvider},
	})
	registerOptionalStub(t, &registry.Registration{
		Name: optProvider,
		RunEngine: func(conn net.Conn) int {
			providerStarts.Add(1)
			return refusing(conn)
		},
	})
	registerOptionalStub(t, &registry.Registration{
		Name: optFamOwner, Families: []string{optFamily}, OptionalDependencies: []string{optProvider},
	})
	reactor := newAPICountReactor()

	_, pm, err := bootOptionalStartup(t, []string{optOwnerRoot}, []string{optFamily}, reactor)
	require.NoError(t, err, "a failed optional-only plugin must not fail the daemon start")
	require.NotNil(t, pm)

	assertRunning(t, pm, optOwner, optFamOwner)
	assertLeftOut(t, pm, optProvider)
	assert.Equal(t, int32(1), providerStarts.Load(), "a plugin phase 1 left out is never started again by phase 3")

	count, lowest, signals := reactor.totals()
	assert.Equal(t, 2, signals, "the section owner and the family owner signal")
	assert.Equal(t, signals, count, "the count must equal the signals of the plugins that run")
	assert.GreaterOrEqual(t, lowest, 0, "the count must never go below zero")
}

// bootDroppedProvider boots the optional fixture with a provider that refuses
// its config while the answered flag holds, which it does at boot, so the
// boot leaves it out. With impliedEndpoint the owner is a written bus
// endpoint and the provider the endpoint dependency resolution added for it
// (config.ExpandDependencies, plugin.PluginConfig.Implied), started in the
// explicit phase; otherwise both are auto-loaded in the config-path phase. It
// answers the server, its process manager, the reload reactor holding the
// running config, and the flag.
func bootDroppedProvider(t *testing.T, impliedEndpoint bool) (*Server, *process.ProcessManager, *removalRecoveryReactor, *atomic.Bool) {
	t.Helper()
	refuse := &atomic.Bool{}
	refuse.Store(true)
	registerOptionalStartupFixtureWith(t, false, switchableStartupPlugin(optProvider, refuse))
	reactor := &removalRecoveryReactor{}
	reactor.tree = map[string]any{
		optOwnerRoot:   map[string]any{"enabled": true},
		optSiblingRoot: map[string]any{"enabled": true},
	}
	var endpoints []plugin.PluginConfig
	if impliedEndpoint {
		endpoints = []plugin.PluginConfig{
			{Name: optOwner, Internal: true, Encoder: plugin.EncodingJSON},
			{Name: optProvider, CompiledPlugin: optProvider, Internal: true, Encoder: plugin.EncodingJSON, Implied: true},
		}
	}
	s, pm, err := bootOptionalStartupWith(t, []string{optOwnerRoot, optSiblingRoot}, nil, reactor, endpoints)
	require.NoError(t, err)
	require.NotNil(t, pm)
	assertLeftOut(t, pm, optProvider)
	s.SetShutdownFunc(func() {})
	return s, pm, reactor, refuse
}

// bootDropReloadCase is one reload that needs the provider boot left out: the
// root it adds (the provider's own section, or the section of a plugin that
// pulls the provider), and whether the provider is an implied endpoint.
type bootDropReloadCase struct {
	name            string
	root            string
	impliedEndpoint bool
}

func bootDropReloadCases() []bootDropReloadCase {
	var cases []bootDropReloadCase
	for _, implied := range []bool{false, true} {
		for _, root := range []string{optProviderRoot, optLaterUseRoot} {
			name := "auto-loaded/" + root
			if implied {
				name = "implied-endpoint/" + root
			}
			cases = append(cases, bootDropReloadCase{name: name, root: root, impliedEndpoint: implied})
		}
	}
	return cases
}

// withRoot answers a copy of running that also holds root.
func withRoot(running map[string]any, root string) map[string]any {
	tree := map[string]any{root: map[string]any{"enabled": true}}
	maps.Copy(tree, running)
	return tree
}

// TestReloadNotNeedingABootDropLeavesItDown selects the start set of a reload
// that adds a plugin with no edge to the provider boot left out.
//
// VALIDATES: the reload starts its own plugin and never the provider, and the
// provider's stop record stays, so `ze doctor` keeps reporting it.
// PREVENTS: a reload that starts a down plugin it does not need.
func TestReloadNotNeedingABootDropLeavesItDown(t *testing.T) {
	s, pm, reactor, _ := bootDroppedProvider(t, false)
	running := reactor.GetConfigTree()

	entries, err := s.selectReloadAutoLoadWithReasons(running, withRoot(running, optLaterRoot), []string{optLaterRoot}, nil, nil, false)
	require.NoError(t, err, "a reload that does not need the provider is served")
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		names = append(names, entry.Config.Name)
	}
	assert.Equal(t, []string{optLater}, names, "the reload starts its own plugin and never the provider")
	assertLeftOut(t, pm, optProvider)
}

// TestReloadNeedingABootDropStartsIt reloads a config that needs the provider
// boot left out, once the provider can start: the config writes its section,
// or adds a plugin that pulls it as an optional dependency.
//
// VALIDATES: the reload treats the provider like any plugin that is not
// loaded: it starts it as a required plugin and is served, the provider runs,
// and its stop record is gone.
// It runs for an auto-loaded provider and for an endpoint dependency
// resolution added beside a written one, which the config holds.
// PREVENTS: a reload refused, or accepted with the section unserved, because
// the plugin it needs was left out at boot, or because the configured-name
// skip takes a down endpoint for a running one.
func TestReloadNeedingABootDropStartsIt(t *testing.T) {
	for _, tc := range bootDropReloadCases() {
		t.Run(tc.name, func(t *testing.T) {
			root := tc.root
			s, pm, reactor, refuse := bootDroppedProvider(t, tc.impliedEndpoint)
			refuse.Store(false)
			candidate := withRoot(reactor.GetConfigTree(), root)

			require.NoError(t, s.ReloadConfig(t.Context(), candidate), "a reload whose plugins all start is served")
			assertRunning(t, pm, optProvider)
			// The supervisor of the generation that reached running clears the
			// record (superviseProcess), on its own goroutine.
			assert.Eventually(t, func() bool {
				_, down := pm.StopOf(keytest.Default(optProvider))
				return !down
			}, 5*time.Second, 10*time.Millisecond, "a provider that runs carries no stop record")
			assert.Equal(t, candidate, reactor.GetConfigTree(), "the reload's config runs")
		})
	}
}

// TestRefusedReloadKeepsABootDropDown reloads a config that needs the provider
// boot left out while the provider still fails.
//
// VALIDATES: the reload is refused; the running config, the owner and the
// sibling are unchanged; the provider is down again with its configured name
// and its stop record, so `ze doctor` still reports it under
// doctor-plugin-stopped; and once its failure is corrected, `ze request
// plugin restart` starts it.
// It runs for an auto-loaded provider and for an endpoint dependency
// resolution added beside a written one.
// PREVENTS: the rollback of the reload's failed start erasing the stop record
// and the restart handle the boot left (Unconfigure), which hides the
// plugin from doctor and makes the restart answer that it is not configured.
func TestRefusedReloadKeepsABootDropDown(t *testing.T) {
	for _, tc := range bootDropReloadCases() {
		t.Run(tc.name, func(t *testing.T) {
			root := tc.root
			s, pm, reactor, refuse := bootDroppedProvider(t, tc.impliedEndpoint)
			running := reactor.GetConfigTree()
			owner := pm.Get(keytest.Default(optOwner))
			sibling := pm.Get(keytest.Default(optSibling))

			require.Error(t, s.ReloadConfig(t.Context(), withRoot(running, root)), "a plugin the reload needs failed, so it is refused")
			assert.Equal(t, running, reactor.GetConfigTree(), "the running config keeps serving")
			assert.Same(t, owner, pm.Get(keytest.Default(optOwner)), "the owner is not restarted")
			assert.Same(t, sibling, pm.Get(keytest.Default(optSibling)), "the sibling is not restarted")
			assertRunning(t, pm, optOwner, optSibling)
			assertLeftOut(t, pm, optProvider)
			assert.Contains(t, pm.ConfiguredKeys(), keytest.Default(optProvider), "the provider stays configured")

			refuse.Store(false)
			resp := restartByCommand(t, &CommandContext{Server: s}, commandtest.Args("name", optProvider))
			require.Equal(t, plugin.StatusDone, resp.Status, "the restart handle survives the refused reload: %s", resp.Error)
			assertRunning(t, pm, optProvider)
		})
	}
}
