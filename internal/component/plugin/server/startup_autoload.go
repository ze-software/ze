// Design: docs/architecture/api/process-protocol.md — plugin auto-loading
// Overview: startup.go — plugin startup phases
// Related: config.go — ServerConfig with ConfiguredPaths, ConfiguredFamilies, DataPlane, and ConfigNeedHolds
// Related: autoload_reasons.go — offline implied-endpoint evaluation and Server auto-load reason store

package server

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/transaction"
	plugin "github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/mplsfib"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// encoderJSON is the wire encoder every auto-loaded internal plugin speaks.
const encoderJSON = "json"

// Auto-load reason kinds classifying why Ze auto-loaded an internal endpoint.
const (
	AutoLoadReasonConfigPath = "config-path"
	AutoLoadReasonFamily     = "family"
	AutoLoadReasonDependency = "dependency"
	AutoLoadReasonConfigNeed = "config-need"
	AutoLoadReasonDataPlane  = "data-plane"
)

// AutoLoadReason states why an internal endpoint was auto-loaded without an
// explicit bus > endpoint block.
type AutoLoadReason struct {
	Kind   string
	Source string
	Detail string
}

// ImpliedBy returns the human-readable reason describing what implied the
// endpoint.
func (r AutoLoadReason) ImpliedBy() string {
	if r.Detail != "" {
		return r.Detail
	}
	if r.Source == "" {
		return r.Kind
	}
	var tb textbuf.Buffer
	return tb.Str(r.Kind).Str(": ").Str(r.Source).String()
}

// AutoLoadedEndpoint pairs one auto-loaded endpoint's PluginConfig with the
// typed reason that selected it.
type AutoLoadedEndpoint struct {
	Config plugin.PluginConfig
	Reason AutoLoadReason
}

func autoLoadedConfigs(entries []AutoLoadedEndpoint) []plugin.PluginConfig {
	if len(entries) == 0 {
		return nil
	}
	out := make([]plugin.PluginConfig, len(entries))
	for i := range entries {
		out[i] = entries[i].Config
	}
	return out
}

// getUnclaimedFamilyPlugins returns plugins to auto-load for configured families
// that are NOT claimed by any explicit plugin, with their dependencies.
// Uses registry.LookupFamily for family-based detection (not name-based).
//
// An error is a dependency the set cannot resolve (a
// *registry.MissingDependencyError or a cycle): the caller MUST refuse startup
// on it and MUST NOT start the set without the dependency.
func (s *Server) getUnclaimedFamilyPlugins() ([]plugin.PluginConfig, error) {
	entries, err := s.getUnclaimedFamilyAutoLoaded()
	if err != nil {
		return nil, err
	}
	s.recordAutoLoadReasons(entries)
	return autoLoadedConfigs(entries), nil
}

// getUnclaimedFamilyAutoLoaded returns the family-triggered auto-loaded
// endpoints together with their typed reasons.
func (s *Server) getUnclaimedFamilyAutoLoaded() ([]AutoLoadedEndpoint, error) {
	needed, seedReasons := s.unclaimedFamilyPluginsWithReasons()
	if len(needed) == 0 {
		return nil, nil
	}
	return s.resolveAutoLoadWithReasons(needed, seedReasons, s.config.ConfigNeedHolds, AutoLoadReasonFamily)
}

// unclaimedFamilyPlugins answers the internal plugin names that decode a
// configured family no explicit plugin has claimed yet.
func (s *Server) unclaimedFamilyPlugins() []string {
	needed, _ := s.unclaimedFamilyPluginsWithReasons()
	return needed
}

func (s *Server) unclaimedFamilyPluginsWithReasons() ([]string, map[string]AutoLoadReason) {
	seen := make(map[string]bool)
	reasons := make(map[string]AutoLoadReason)
	var needed []string

	for _, fam := range s.config.ConfiguredFamilies {
		// Family-based check: skip if already claimed by explicit plugin
		if s.registry != nil && s.registry.LookupFamily(fam) != "" {
			logger().Debug("fam already claimed, skipping auto-load",
				"family", fam, "claimed_by", s.registry.LookupFamily(fam))
			continue
		}

		// Get internal plugin for this fam
		pluginName := plugin.GetPluginForFamily(fam)
		if pluginName == "" {
			continue // No internal plugin for this fam
		}

		// Avoid duplicates
		if seen[pluginName] {
			continue
		}
		seen[pluginName] = true
		reasons[pluginName] = AutoLoadReason{
			Kind:   AutoLoadReasonFamily,
			Source: fam,
			Detail: "address family " + fam,
		}

		logger().Debug("auto-loading plugin for unclaimed fam",
			"plugin", pluginName, "family", fam)
		needed = append(needed, pluginName)
	}

	return needed, reasons
}

// getConfigPathPlugins returns plugins to auto-load based on config section presence.
// Matches ConfiguredPaths (present config containers) against ConfigRoots declared
// by registered plugins. Paths on both sides use the config package's PathSep ("/").
// A plugin with ConfigRoots: ["fib/kernel"] loads when the config has
// fib { kernel { } }.
//
// An error is a hard dependency the set cannot resolve (a
// *registry.MissingDependencyError or a cycle): the caller MUST refuse startup
// on it and MUST NOT start any plugin of the set.
func (s *Server) getConfigPathPlugins() ([]plugin.PluginConfig, error) {
	entries, err := s.getConfigPathAutoLoaded()
	if err != nil {
		return nil, err
	}
	s.recordAutoLoadReasons(entries)
	return autoLoadedConfigs(entries), nil
}

// getConfigPathAutoLoaded selects config-path, data-plane, dependency, and
// config-need auto-loaded endpoints with their typed reasons.
func (s *Server) getConfigPathAutoLoaded() ([]AutoLoadedEndpoint, error) {
	// refuse-by-default: guards runPluginStartup -- no configured path is a server that asks for no auto-load at all (the reactor's self-hosted server), the data-plane writer included
	if len(s.config.ConfiguredPaths) == 0 {
		return nil, nil
	}

	pathSet := make(map[string]bool, len(s.config.ConfiguredPaths))
	for _, p := range s.config.ConfiguredPaths {
		pathSet[p] = true
	}

	// The plugins the config's roots select, from the one registry answer the
	// validate and commit doors also resolve (config.VerifyPluginConfig).
	pm := s.procManager.Load()
	var needed []string
	seedReasons := make(map[string]AutoLoadReason)
	for _, pluginName := range registry.PluginsForConfigPaths(s.config.ConfiguredPaths) {
		if s.isPluginLoaded(pluginName) {
			continue
		}
		if s.hasConfiguredPlugin(pluginName) {
			continue
		}
		if pm != nil && pm.Get(pluginName) != nil {
			continue
		}
		matchedRoot := firstMatchingConfigRoot(pluginName, pathSet)
		seedReasons[pluginName] = AutoLoadReason{
			Kind:   AutoLoadReasonConfigPath,
			Source: matchedRoot,
			Detail: "config section " + matchedRoot,
		}
		needed = append(needed, pluginName)
		logger().Debug("auto-loading plugin for config path", "plugin", pluginName, "root", matchedRoot)
	}

	// The judgement runs even when no config root selected a plugin: an
	// explicit bus endpoint is a producer that will run too, and its writer
	// starts in this phase, before the explicit phase starts the producer.
	//
	// With no answer about the config needs, the resolution below refuses a set
	// that has one, so nothing is judged from them here.
	var held []string
	if s.config.ConfigNeedHolds != nil {
		producers, err := registry.HeldNeedProducers(slices.Concat(needed, s.configuredCompiledPlugins()), s.config.ConfigNeedHolds)
		if err != nil {
			return nil, err
		}
		held = producers
	}
	needed, err := s.appendDataPlaneWriterWithReason(needed, held, s.config.DataPlane, seedReasons)
	if err != nil {
		return nil, err
	}
	if len(needed) == 0 {
		return nil, nil
	}

	// nil: no name in needed is configured (the loop above skips one, and a
	// configured writer is a chosen FIB, so none is added for it), so nothing
	// here was declared by an `external` block.
	//
	// A failed resolution refuses the boot. Starting the plugins without their
	// hard dependency is a daemon that looks up and does not work: the
	// dependency is a Registration.Dependencies edge precisely because the
	// plugin cannot run alone (*registry.MissingDependencyError says which tag).
	//
	// ConfigNeedHolds answers for the boot config, so an optional provider is
	// pulled only when the config holds the need that names it.
	return s.resolveAutoLoadWithReasons(needed, seedReasons, s.config.ConfigNeedHolds, AutoLoadReasonConfigPath)
}

// appendDataPlaneWriterWithReason returns needed plus the plugin that programs the
// configured data plane, when some plugin that will run declares that its
// routes reach forwarding only through one (Registration.NeedsDataPlane) and no
// data-plane writer is in the set already. The plugins that will run are
// needed and the compiled-in plugins the config declares
// (configuredCompiledPlugins): an explicit `bus { endpoint isis { internal
// isis; } }`, in-process or `process separate`, is a producer as much as an
// `isis { }` block is.
//
// A route producer names no FIB plugin, and no package holds a list of them:
// the writer DECLARES the data plane it programs and the registry answers.
// So `static { route ... }` with no `fib { ... }` block starts and programs
// its routes, and a VPP deployment gets the VPP writer for the same config.
//
// An explicit `fib { ... }` block wins by arriving first: its plugin is a
// config path, so it is already in needed and bootChosenFIB finds it.
// An unresolvable data plane refuses the entire selection before any route
// producer starts. Both boot and reload MUST propagate that refusal.
// reasons, when not nil, records why each added writer was loaded.
//
// held are the producers that own the configuration of a held need
// (registry.HeldNeedProducers). They count, and the resolution of the
// dependencies is what adds them to the set.
func (s *Server) appendDataPlaneWriterWithReason(needed, held []string, dataPlane string, reasons map[string]AutoLoadReason) ([]string, error) {
	chosenFIB := s.bootChosenFIB(needed)
	producers := slices.Concat(needed, s.configuredCompiledPlugins(), held)
	// The judgement boot, reload, and `ze doctor` share.
	writer, err := registry.JudgeDataPlaneWriter(producers, chosenFIB, dataPlane)
	if err != nil {
		// The judgement refuses the empty data plane of an unread selector too.
		// The operator then needs why the selector was not read.
		if s.config.DataPlaneRefusal != nil {
			return nil, s.config.DataPlaneRefusal
		}
		return nil, err
	}
	if writer == "" {
		return needed, nil
	}
	producer := producers[slices.IndexFunc(producers, registry.NeedsDataPlane)]
	if reasons != nil {
		var tb textbuf.Buffer
		reasons[writer] = AutoLoadReason{
			Kind:   AutoLoadReasonDataPlane,
			Source: dataPlane,
			Detail: tb.Str("data plane ").Str(dataPlane).Str(" for ").Str(producer).String(),
		}
	}
	logger().Info("auto-loading the FIB plugin for the configured data plane",
		"plugin", writer, "data-plane", dataPlane)
	return append(needed, writer), nil
}

// configuredCompiledPlugins answers the compiled registration identity of every
// plugin the boot config declares (a `bus > endpoint` block, `--plugin`, or a
// dependency the loader expanded): the plugins the explicit phase starts after
// the config-path phase. A foreign program an `external { run }` block names is
// left out: it is not the compiled registration that shares its name, and it
// declares its own needs over the protocol (config.dependencyRequest).
func (s *Server) configuredCompiledPlugins() []string {
	names := make([]string, 0, len(s.config.Plugins))
	for i := range s.config.Plugins {
		names = append(names, plugin.RegistryNames(s.config.Plugins[i])...)
	}
	return names
}

// bootChosenFIB returns the registered ProgramsFIB plugin names already
// present in needed, loaded/running, or configured at boot.
func (s *Server) bootChosenFIB(needed []string) []string {
	var chosen []string
	for _, name := range registry.Names() {
		if !registry.ProgramsFIB(name) {
			continue
		}
		if slices.Contains(needed, name) {
			chosen = append(chosen, name)
			continue
		}
		if s.isPluginLoaded(name) {
			chosen = append(chosen, name)
			continue
		}
		if s.hasConfiguredPlugin(name) {
			chosen = append(chosen, name)
		}
	}
	return chosen
}

// ConfigDataPlane answers the data plane a config tree selects through the
// declared primary DataPlaneSelector (and its YANG schema default when
// omitted). Startup, reload, `ze doctor` and `show mpls forwarding` read it
// here, so they agree on every configuration.
//
// The refusal is not nil when no plugin registers the selector, or when it
// cannot be read. The caller MUST report it when it needs the data plane, and
// MUST NOT read it as "no data plane".
func ConfigDataPlane(tree map[string]any) (string, *opererr.Error) {
	schema, err := config.YANGSchema()
	if err != nil {
		return "", unreadDataPlane(err)
	}
	plane, err := config.ResolvePrimaryDataPlaneFromMap(tree, schema)
	if err != nil {
		return "", unreadDataPlane(err)
	}
	return plane, nil
}

// unreadDataPlane is the refusal ConfigDataPlane answers for cause. Only a
// build with no selector is repaired by another build. For any other cause the
// fix is the one the config door gives for a selector it cannot read.
func unreadDataPlane(cause error) *opererr.Error {
	fix := "ze config validate"
	if errors.Is(cause, config.ErrNoPrimaryDataPlane) {
		fix = "install a ze build that includes the interface component, then restart ze"
	}
	return opererr.Wrap(cause,
		"the data plane that the configuration selects could not be read",
		"ze cannot tell which forwarding plane holds the routes and labels",
		fix)
}

// autoLoadForNewConfigPaths starts plugins for newly added config sections.
// Called during config reload when the diff shows new top-level keys.
// Navigates into the nested config tree using paths from the diff,
// matches against ConfigRoots, starts matching plugins via runPluginPhase.
// Returns the names of successfully started plugins so the caller can roll them
// back if the subsequent transaction fails. Startup failures are returned so
// reload fails closed instead of accepting config without its owner plugin.
func (s *Server) autoLoadForNewConfigPaths(ctx context.Context, newTree map[string]any, addedRoots []string) ([]string, error) {
	plugins, err := s.selectAutoLoad(newTree, addedRoots)
	if err != nil {
		return nil, err
	}
	recovery, _ := ctx.Value(removalRecoveryContextKey{}).(bool)
	return s.startAutoLoaded(ctx, plugins, newTree, recovery)
}

// selectAutoLoad answers the complete set autoLoadForNewConfigPaths starts for
// the added roots: the owners of every new path, the data-plane writer, the
// providers of held needs, and everything those depend on, minus what already
// runs. It starts nothing, so reload compensation can order the whole set
// before executing any of it.
func (s *Server) selectAutoLoad(newTree map[string]any, addedRoots []string) ([]plugin.PluginConfig, error) {
	entries, err := s.selectAutoLoadWithReasons(newTree, addedRoots)
	if err != nil {
		return nil, err
	}
	s.recordAutoLoadReasons(entries)
	return autoLoadedConfigs(entries), nil
}

// selectAutoLoadWithReasons returns the reload auto-load selection paired with
// typed AutoLoadReason entries.
func (s *Server) selectAutoLoadWithReasons(newTree map[string]any, addedRoots []string) ([]AutoLoadedEndpoint, error) {
	var runningTree map[string]any
	if s.reactor != nil {
		runningTree = s.reactor.GetConfigTree()
	}
	sel, hasSel := s.currentRunningSelection()
	return s.selectReloadAutoLoadWithReasons(runningTree, newTree, addedRoots, nil, sel, hasSel)
}

// startAutoLoaded starts plugins that selectAutoLoad chose, and expands nothing.
// Both modes receive the exact selected tree under ctx; recovery alone grants
// the restoration startup's explicit fatal-policy exemption.
func (s *Server) startAutoLoaded(ctx context.Context, plugins []plugin.PluginConfig, newTree map[string]any, recovery bool) ([]string, error) {
	return s.startAutoLoadedWithMode(ctx, plugins, newTree, recovery, false)
}

// startAutoLoadedWithMode starts plugins that selectAutoLoad chose. When
// deferRoutingActivate is true, plugins declaring DeferRoutingActivate finish
// Stage 5 runtime-ready without receiving routing-activate or post-startup yet;
// the caller (reloadConfig) activates them in ascending (distance, name) order
// with start-to-start stagger once the transaction and management hook settle.
func (s *Server) startAutoLoadedWithMode(ctx context.Context, plugins []plugin.PluginConfig, newTree map[string]any, recovery, deferRoutingActivate bool) ([]string, error) {
	if len(plugins) == 0 {
		return nil, nil
	}

	if s.reactor != nil {
		s.reactor.AddAPIProcessCount(len(plugins))
	}

	var startErr error
	if recovery {
		startErr = s.runPluginRecoveryPhase(ctx, plugins, newTree)
	} else {
		// A plugin held down (left out at boot, or failed since) starts here as
		// a required one; a rejected reload holds it down again.
		s.holdDownOnReject(ctx, plugins, true)
		startErr = s.runPluginPhaseWithin(ctx, plugins, configureConfig{
			tree: newTree, running: runningBeforeReload(ctx), restore: restoreReloadFrom(ctx),
			candidate: transaction.ReloadOriginFrom(ctx).Cause == transaction.ReloadApplies,
		})
	}
	started := make([]string, len(plugins))
	for i := range plugins {
		started[i] = plugins[i].Name
	}

	if startErr != nil {
		logger().Error("config reload: auto-load plugin startup failed", "error", startErr,
			"code", CodeDoctorConfigReloadRefused)
		if s.reactor != nil {
			s.reactor.AddAPIProcessCount(-len(plugins))
		}
		stopErr := s.autoStopStartedPlugins(started, !recovery)
		refusal := errors.Join(fmt.Errorf("config-path auto-load startup: %w", reloadChainRefusal(startErr)), stopErr)
		raiseReloadRefused(reloadRefusalMessage(autoLoadRefusalProblem(recovery,
			"did not all start, so ze stopped them"), started, refusal), refusal)
		return nil, refusal
	}

	// Tell the reactor that a plugin phase has settled.
	if s.reactor != nil {
		if err := s.reactor.SignalPluginStartupComplete(); err != nil {
			logger().Error("config reload: the reactor refused the config after the auto-loaded plugins started", "error", err,
				"code", CodeDoctorConfigReloadRefused)
			stopErr := s.autoStopStartedPlugins(started, !recovery)
			refusal := errors.Join(fmt.Errorf("config-path auto-load post-startup: %w", err), stopErr)
			raiseReloadRefused(reloadRefusalMessage(autoLoadRefusalProblem(recovery,
				"started, and ze then refused the configuration, so it stopped them"), started, refusal), refusal)
			return nil, refusal
		}
	}

	if !deferRoutingActivate {
		stagger := s.RoutingStagger()
		if recovery {
			stagger = 0
		}
		if err := s.activateRoutingNames(ctx, started, newTree, stagger); err != nil {
			logger().Error("config reload: routing protocol activation refused", "error", err,
				"code", CodeDoctorConfigReloadRefused)
			stopErr := s.autoStopStartedPlugins(started, !recovery)
			refusal := errors.Join(fmt.Errorf("config-path auto-load routing activate: %w", err), stopErr)
			raiseReloadRefused(reloadRefusalMessage(autoLoadRefusalProblem(recovery,
				"started, and routing activation failed, so ze stopped them"), started, refusal), refusal)
			return nil, refusal
		}
		s.sendPostStartupToNames(started)
		return started, nil
	}

	// Non-deferred plugins receive post-startup immediately; deferred routing
	// plugins receive routing-activate and post-startup together once the
	// reload transaction and management hook complete.
	var nonDeferred []string
	pm := s.procManager.Load()
	for _, name := range started {
		if pm != nil {
			if proc := pm.Get(name); proc != nil {
				if reg := proc.Registration(); reg != nil && reg.DeferRoutingActivate {
					continue
				}
			}
		}
		nonDeferred = append(nonDeferred, name)
	}
	if len(nonDeferred) > 0 {
		s.sendPostStartupToNames(nonDeferred)
	}

	return started, nil
}

// autoLoadRefusalProblem says which plugins failed and what that left, for
// the event of a refused auto-load. A reload's own start leaves ze on the
// configuration it was running. A recovery start (reload compensation, or
// removal recovery) was itself restoring that configuration, so its failure
// leaves the restore incomplete, and the event says so rather than claim the
// configuration ze kept.
func autoLoadRefusalProblem(recovery bool, outcome string) string {
	if recovery {
		return "the plugins ze restarted to restore the configuration it was running " + outcome +
			", and the restore did not complete"
	}
	return "the plugins the new configuration needs " + outcome +
		", and ze keeps the configuration it was running"
}

// navigateNestedMap descends into a nested map using a config path (e.g., "bgp/peer").
// Returns the map at the path, or nil if the path doesn't exist or isn't a map.
func navigateNestedMap(m map[string]any, dottedPath string) map[string]any {
	parts := config.SplitPath(dottedPath)
	current := m
	for _, part := range parts {
		v, ok := current[part]
		if !ok {
			return nil
		}
		sub, ok := v.(map[string]any)
		if !ok {
			return nil
		}
		current = sub
	}
	return current
}

// collectContainerMapPaths recursively collects config container paths from a map.
// Only descends into map[string]any children (containers), skipping leaf values.
func collectContainerMapPaths(m map[string]any, prefix string, paths *[]string) {
	for k, v := range m {
		sub, ok := v.(map[string]any)
		if !ok {
			continue // Leaf value, not a container.
		}
		path := config.AppendPath(prefix, k)
		*paths = append(*paths, path)
		collectContainerMapPaths(sub, path, paths)
	}
}

// collectProcessesForRemovedConfigPaths returns every process that removal of
// the config roots would stop, including transitive orphan dependencies.
// tree is the config the removal leaves (the new tree of a reload, the
// restored tree of a compensation): an owner one of whose roots it still
// holds keeps running (rootRemovalStopsOwner). It does not change process or
// registry state.
func (s *Server) collectProcessesForRemovedConfigPaths(removedRoots []string, tree map[string]any) map[string]bool {
	var runningTree map[string]any
	if s.reactor != nil {
		runningTree = s.reactor.GetConfigTree()
	}
	sel, hasSel := s.currentRunningSelection()
	return s.collectReloadStopProcesses(runningTree, tree, nil, removedRoots, sel, hasSel)
}

// rootRemovalStopsOwner reports whether removing the paths in removedSet stops
// the plugin that owns roots: one of its roots (or an ancestor of one) was
// removed, and tree, the config the removal leaves, holds none of them. A
// plugin owning several roots serves every one of them, so it stops only with
// the last: the firewall owns `firewall` and `system/conntrack`, and stopping
// it on `system conntrack` alone would run its stop flush over the tables the
// remaining `firewall {}` block still configures. Presence is the test
// removal recovery uses (config.DeclaredRootPaths, restoreRemovedPlugin): a root
// that crosses the list of network instances is held while one of them has the
// block.
func rootRemovalStopsOwner(roots []string, removedSet map[string]bool, tree map[string]any) bool {
	removed := false
	for _, root := range roots {
		if removedSet[root] || parentRemoved(root, removedSet) {
			removed = true
			continue
		}
		if len(config.DeclaredRootPaths(tree, root)) > 0 {
			return false
		}
	}
	return removed
}

// stopCollectedProcesses reverses the startup dependency tiers so each running
// producer can finish its removal callback while its dependencies and FIB
// writer remain live. Configured down plugins with no live process are recorded
// on the active reload acceptance scope so finishRemovalScope drops them only
// when the reload is accepted. After stopping any ProgramsFIB process, it emits
// mplsfib.WriterStopped so remaining data-plane label writers trigger one more
// targeted label replay once the displaced writer has unsubscribed (AC-24).
func (s *Server) stopCollectedProcesses(stopped map[string]bool) error {
	return s.stopCollectedProcessesMode(stopped, true, true)
}

func (s *Server) stopCollectedProcessesMode(stopped map[string]bool, provisional, handleProcessless bool) error {
	pm := s.procManager.Load()
	if pm == nil {
		return nil
	}
	var scope *reloadAcceptance
	if provisional {
		scope = s.currentRemovalScope()
	}
	configured := pm.ConfiguredNames()
	selected := make([]plugin.PluginConfig, 0, len(stopped))
	var processless []string
	for name := range stopped {
		proc := pm.Get(name)
		if proc == nil {
			if handleProcessless && slices.Contains(configured, name) {
				processless = append(processless, name)
			}
			continue
		}
		selected = append(selected, proc.Config())
	}
	tiers, err := registry.TopologicalGraphTiers(stopOrderGraph(selected))
	if err != nil {
		return fmt.Errorf("config reload: order plugin removal: %w", err)
	}
	// A stopped plugin's insertions and peer-output roles leave the peers. The stop runs
	// after the reload re-parsed the peers with the plugin still loaded, so
	// its members are still on them, and only a rebuild once it is gone
	// removes them (announcePeerDeclarationsChanged, deferred to this reload).
	withdrawn := false
	stoppedFIB := false
	for _, tier := range slices.Backward(tiers) {
		for _, name := range tier {
			proc := pm.Get(name)
			if proc == nil {
				continue
			}
			logger().Info("config reload: stopping plugin", "plugin", name)
			declared := !declaredPeerMetadata(proc).empty()
			cfg := proc.Config()
			isFIB := cfg.IsCompiled() && registry.ProgramsFIB(cfg.CompiledIdentity())
			if err := s.stopProcessRemoval(proc, provisional); err != nil {
				return fmt.Errorf("config reload: remove plugin %q: %w", name, err)
			}
			s.clearAutoLoadReason(name)
			withdrawn = withdrawn || declared
			stoppedFIB = stoppedFIB || isFIB
		}
	}
	for _, name := range processless {
		s.recordUnconfigureOnAccept(scope, name)
	}
	if withdrawn {
		if err := s.announcePeerDeclarationsChanged(nil); err != nil {
			return err
		}
	}
	if stoppedFIB && s.engineSubscribers != nil {
		if _, err := mplsfib.WriterStopped.Emit(s); err != nil {
			logger().Warn("config reload: emit mpls-fib writer-stopped signal failed",
				"error", err, "code", CodeDoctorConfigReloadRefused)
		}
	}
	return nil
}

// autoStopPluginNames stops the exact plugin processes that a failed reload
// auto-loaded, directly as non-provisional removals so they never enter
// committed-removal recovery on scope rejection. Unlike
// collectProcessesForRemovedConfigPaths, the input is already a plugin name
// list, not config roots such as "fib/kernel".
func (s *Server) autoStopPluginNames(pluginNames []string) error {
	return s.autoStopStartedPlugins(pluginNames, true)
}

func (s *Server) autoStopStartedPlugins(pluginNames []string, unconfigureProcessless bool) error {
	stopped := make(map[string]bool, len(pluginNames))
	for _, name := range pluginNames {
		if !s.hasConfiguredPlugin(name) {
			stopped[name] = true
		}
	}
	if err := s.stopCollectedProcessesMode(stopped, false, unconfigureProcessless); err != nil {
		return &transaction.IncompleteRollbackError{Cause: err}
	}
	return nil
}

// collectOrphanCandidates returns the set of plugin names that the stopped
// plugins depended on (hard or optional). Pure helper -- no process state,
// no side effects -- so it can be unit-tested without the full server wiring.
// Takes a lookup function so tests can inject a registry stub.
//
// An optional dep is collected identically to a hard dep: if plugin X was
// pulled in only because plugin Y declared it optionally and Y is now gone,
// X is orphan-eligible.
func collectOrphanCandidates(stopped map[string]bool, lookup func(string) *registry.Registration) map[string]bool {
	candidates := make(map[string]bool)
	for name := range stopped {
		reg := lookup(name)
		if reg == nil {
			continue
		}
		for _, dep := range reg.Dependencies {
			candidates[dep] = true
		}
		for _, dep := range reg.OptionalDependencies {
			candidates[dep] = true
		}
	}
	return candidates
}

// pluginDependsOn reports whether plugin `dependent` declares `candidate` in
// either its hard or optional dependency list. Pure helper for testability.
func pluginDependsOn(reg *registry.Registration, candidate string) bool {
	if reg == nil {
		return false
	}
	return slices.Contains(reg.Dependencies, candidate) ||
		slices.Contains(reg.OptionalDependencies, candidate)
}

// collectOrphanedDependencies expands stopped with dependency-only plugins
// (running or configured down with AutoLoadReasonDependency) that have no
// remaining dependents. Both stopped and remaining processes are resolved by
// their compiled registration identity so aliased compiled plugins participate
// accurately and foreign external programs never borrow compiled dependency
// edges. Any candidate whose recorded AutoLoadReason is not
// AutoLoadReasonDependency is spared. It does not change process state.
func (s *Server) collectOrphanedDependencies(pm *process.ProcessManager, stopped map[string]bool) map[string]bool {
	result := make(map[string]bool, len(stopped))
	for name := range stopped {
		result[name] = true
	}

	lookupStopped := func(name string) *registry.Registration {
		if proc := pm.Get(name); proc != nil {
			return registryRow(proc.Config())
		}
		if regName := pm.RegistrationOf(name); regName != "" {
			return registry.LookupWithoutYANG(regName)
		}
		if s.config != nil {
			for i := range s.config.Plugins {
				cfg := &s.config.Plugins[i]
				if cfg.Name == name {
					return registryRow(*cfg)
				}
			}
		}
		return registry.LookupWithoutYANG(name)
	}

	for {
		added := false
		for candidate := range collectOrphanCandidates(result, lookupStopped) {
			if result[candidate] {
				continue
			}
			if s.hasConfiguredPlugin(candidate) {
				continue
			}
			candProc := pm.Get(candidate)
			if candProc != nil {
				if candProc.RegistrationName() != candidate {
					continue
				}
			} else if pm.RegistrationOf(candidate) != candidate {
				continue
			}
			reason, recorded := s.AutoLoadReasonFor(candidate)
			if recorded && reason.Kind != AutoLoadReasonDependency {
				continue
			}
			if candProc == nil && !recorded {
				continue
			}

			hasDependent := false
			for _, proc := range pm.AllProcesses() {
				if result[proc.Name()] {
					continue
				}
				if proc.RegistrationName() == candidate {
					continue
				}
				if pluginDependsOn(registryRow(proc.Config()), candidate) {
					hasDependent = true
					break
				}
			}
			if !hasDependent {
				cfgs := pm.ConfiguredConfigs()
				for i := range cfgs {
					cfg := &cfgs[i]
					if result[cfg.Name] {
						continue
					}
					if pm.Get(cfg.Name) != nil {
						continue
					}
					if cfg.CompiledIdentity() == candidate {
						continue
					}
					if pluginDependsOn(registryRow(*cfg), candidate) {
						hasDependent = true
						break
					}
				}
			}
			if !hasDependent {
				result[candidate] = true
				added = true
			}
		}
		if !added {
			return result
		}
	}
}

// stopOrphanedDependencies stops dependency-only plugins that have no remaining dependents.
func (s *Server) stopOrphanedDependencies(pm *process.ProcessManager, stopped map[string]bool) error {
	orphaned := s.collectOrphanedDependencies(pm, stopped)
	for name := range stopped {
		delete(orphaned, name)
	}
	if err := s.stopCollectedProcesses(orphaned); err != nil {
		return err
	}
	for name := range orphaned {
		stopped[name] = true
	}
	return nil
}

// parentRemoved checks if any parent path of a config path was removed.
func parentRemoved(path string, removed map[string]bool) bool {
	for i, c := range path {
		if c == '/' && removed[path[:i]] {
			return true
		}
	}
	return false
}

// resolveAutoLoadWithReasons resolves dependencies for needed and pairs every
// selected plugin with its typed AutoLoadReason.
func (s *Server) resolveAutoLoadWithReasons(
	needed []string,
	seedReasons map[string]AutoLoadReason,
	needHolds registry.NeedHolds,
	kind string,
) ([]AutoLoadedEndpoint, error) {
	resolved, err := registry.ResolveDependencies(needed, nil, needHolds)
	if err != nil {
		return nil, err
	}

	reasons := attributeResolvedReasons(needed, resolved, seedReasons, needHolds)

	// A plugin an earlier boot phase left out is not started again by a later
	// one: its rollback dropped its loaded mark, so only this record skips it,
	// and a second start would add an API readiness share the ledger already
	// settled, holding the peers for the API timeout. Only an optional edge
	// reaches it (leftOutRegistrations). After boot the record skips nothing:
	// a reload starts such a plugin as any other that is not loaded.
	var leftOut map[string]bool
	if !s.startupComplete() {
		leftOut = s.leftOutRegistrations()
	}

	// Build plugin configs for all resolved names not already running.
	var entries []AutoLoadedEndpoint
	pm2 := s.procManager.Load()
	for _, name := range resolved {
		if leftOut[name] {
			logger().Debug("auto-load skips a plugin an earlier boot phase left out", "plugin", name, "trigger", kind)
			continue
		}
		if s.isPluginLoaded(name) {
			continue
		}
		if s.hasConfiguredPlugin(name) {
			continue
		}
		if pm2 != nil && pm2.Get(name) != nil {
			continue
		}

		reason := reasons[name]
		if reason.Kind == "" {
			reason.Kind = kind
		}
		logger().Debug("auto-loading plugin for "+kind,
			"plugin", name, "reason_kind", reason.Kind, "reason_source", reason.Source)

		entries = append(entries, AutoLoadedEndpoint{
			Config: plugin.PluginConfig{
				Name:     name,
				Encoder:  encoderJSON,
				Internal: true,
			},
			Reason: reason,
		})
	}

	return entries, nil
}

// refuseUnresolvableDeferredAutoLoad resolves the dependencies of every plugin
// the unclaimed families will auto-load, before boot starts any plugin. Those
// sets start in startup phase 3, after the config-path and explicit plugins are
// already running, so a refusal found only there would leave a half-started
// daemon. The answer is the first *registry.MissingDependencyError (or cycle)
// found; nil means every set resolves.
//
// No explicit plugin has declared its families yet, so the family set here is
// every configured family's internal plugin. An external plugin that claims a
// family at Stage 1 could make phase 3 skip a plugin this check resolved; that
// plugin is compiled into this build, and a hard dependency of it missing from
// the same build is refused here anyway, because the build cannot run it.
func (s *Server) refuseUnresolvableDeferredAutoLoad() error {
	deferredSets := [][]string{
		s.unclaimedFamilyPlugins(),
	}
	for _, needed := range deferredSets {
		if len(needed) == 0 {
			continue
		}
		// nil external: every configured name was excluded while collecting.
		if _, err := registry.ResolveDependencies(needed, nil, s.config.ConfigNeedHolds); err != nil {
			return err
		}
	}

	return nil
}

// isRegistrationRunning reports whether any process currently held by pm runs
// the compiled registration identity registration (under its own name or an
// operator alias). A foreign external program sharing the same endpoint name
// returns false.
func (s *Server) isRegistrationRunning(pm *process.ProcessManager, registration string) bool {
	if pm == nil {
		return false
	}
	if registration == "" {
		return false
	}
	return len(pm.Blocks(registration)) > 0
}

// appendHeldNeedProviders answers each registered provider of a
// ConfigNeed that pulls its provider (registry.ConfigNeed.PullsProvider: a
// need of alternatives pulls none) and that needHolds answers true for,
// declared by a plugin running
// answers as running. A reload can turn on a need of an owner that is already
// running (enrichment set to true under a running flow export), and no config
// root is added for it, so the provider the need now names is what reload
// must start. Only the providers are added, never the owner: resolving the
// running owner again would also pull every member of its closure that is not
// running, which reload never asked for. A provider this build does not
// register adds nothing, because the refusal at verify
// (config.refuseAbsentOptionalProviders) already refused a config holding a
// need with no registered provider. seen holds the names the caller already holds.
// needHolds MUST NOT be nil.
func appendHeldNeedProviders(seen map[string]bool, needHolds registry.NeedHolds, running func(string) bool) []string {
	return appendHeldNeedProvidersWithReasons(nil, seen, needHolds, running, nil)
}

func appendHeldNeedProvidersWithReasons(
	needed []string,
	seen map[string]bool,
	needHolds registry.NeedHolds,
	running func(string) bool,
	reasons map[string]AutoLoadReason,
) []string {
	for _, name := range registry.Names() {
		deps, ok := registry.StartupDepsOf(name)
		if !ok {
			continue
		}
		if len(deps.ConfigNeeds) == 0 {
			continue
		}
		if !running(deps.Name) {
			continue
		}
		for _, need := range deps.ConfigNeeds {
			if !need.PullsProvider() {
				continue
			}
			if !needHolds(deps.Name, need) {
				continue
			}
			for _, provider := range need.Providers {
				if seen[provider] {
					continue
				}
				if !registry.Has(provider) {
					continue
				}
				seen[provider] = true
				if reasons != nil {
					reasons[provider] = configNeedAutoLoadReason(deps.Name, need)
				}
				needed = append(needed, provider)
			}
		}
	}
	return needed
}

// reloadChainRefusal adds the operator's next step to a reload whose new
// plugin refused, at Stage 1, a chain the candidate config holds
// (registry.ErrLoadedChainRefused). The defect is the config, not the plugin:
// the caller refuses the whole reload before anything is applied, so the
// running config stays in force, which is what the message says. Startup
// refuses the same chain through refuseStartupOnLoadedChain. Any other error
// is returned unchanged.
func reloadChainRefusal(err error) error {
	if !errors.Is(err, registry.ErrLoadedChainRefused) {
		return err
	}
	return fmt.Errorf("%w; the reload is refused and the running config stays in force: correct the chain "+
		"reference in the config, or the plugin's filter declaration, then reload again", err)
}
