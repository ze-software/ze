// Design: docs/architecture/plugin/plugin-relationships.md -- a plugin another running plugin requires keeps running, shown as implied
// Related: autoload_reasons.go -- the reason store, AutoLoadedEndpoints and attributeResolvedReasons
// Related: reload_dataplane_writer.go -- the reload stop collectors that keep what a survivor requires
// Related: startup_autoload.go -- collectOrphanedDependencies, the expansion the keep runs after

package server

import (
	"fmt"
	"slices"

	"github.com/ze-software/ze/internal/component/config"
	plugin "github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/diagnostic"
)

// hasWrittenPlugin reports whether the operator wrote an endpoint (a `bus`
// block or a `--plugin` argument) whose compiled registration identity or
// endpoint name matches name. An endpoint dependency resolution added beside
// the written ones (plugin.PluginConfig.Implied) is configured, so
// hasConfiguredPlugin answers true for it, but it is not written: `| implied`
// lists it with the plugin that pulled it.
func (s *Server) hasWrittenPlugin(name string) bool {
	if name == "" {
		return false
	}
	if s.config == nil {
		return false
	}
	for _, p := range s.config.Plugins {
		if p.Implied {
			continue
		}
		if p.CompiledIdentity() == name {
			return true
		}
		if p.Name == name {
			return true
		}
	}
	return false
}

// recordImpliedEndpointReasons records why each endpoint that dependency
// resolution added beside the written ones runs, so `| implied` lists it. A
// written endpoint's dependencies are resolved at config load
// (config.ExpandDependencies) and start with the written endpoints, so no
// auto-load path ever records a reason for them. The attribution is the one
// boot auto-load gives: an added endpoint that owns a config section the
// config holds is implied by that section, any other by the first written or
// section-owning plugin whose dependency closure reaches it.
func (s *Server) recordImpliedEndpointReasons() {
	if s.config == nil {
		return
	}
	implied := make(map[string]bool)
	var written, resolved []string
	for _, p := range s.config.Plugins {
		id := p.CompiledIdentity()
		if id == "" {
			continue
		}
		resolved = append(resolved, id)
		if p.Implied {
			implied[id] = true
			continue
		}
		written = append(written, id)
	}
	if len(implied) == 0 {
		return
	}

	pathSet := make(map[string]bool, len(s.config.ConfiguredPaths))
	for _, p := range s.config.ConfiguredPaths {
		pathSet[p] = true
	}
	seedReasons := make(map[string]AutoLoadReason)
	var roots []string
	for _, name := range registry.PluginsForConfigPaths(s.config.ConfiguredPaths) {
		if !implied[name] {
			continue
		}
		matchedRoot := firstMatchingConfigRoot(name, pathSet)
		seedReasons[name] = AutoLoadReason{
			Kind:   AutoLoadReasonConfigPath,
			Source: matchedRoot,
			Detail: reasonPrefixConfigSection + matchedRoot,
		}
		roots = append(roots, name)
	}
	// The family rule comes after the section rule, as EvaluateImpliedEndpoints
	// orders them, so the daemon and the offline view name one reason.
	for _, family := range s.config.ConfiguredFamilies {
		name := plugin.GetPluginForFamily(family)
		if !implied[name] {
			continue
		}
		if _, seeded := seedReasons[name]; seeded {
			continue
		}
		seedReasons[name] = AutoLoadReason{
			Kind:   AutoLoadReasonFamily,
			Source: family,
			Detail: "address family " + family,
		}
		roots = append(roots, name)
	}
	roots = append(roots, written...)

	reasons := attributeResolvedReasons(roots, resolved, seedReasons, s.config.ConfigNeedHolds)
	entries := make([]AutoLoadedEndpoint, 0, len(implied))
	for _, p := range s.config.Plugins {
		if !p.Implied {
			continue
		}
		entries = append(entries, AutoLoadedEndpoint{Config: p, Reason: reasons[p.CompiledIdentity()]})
	}
	s.recordAutoLoadReasons(entries)
}

// keepRequiredProcesses answers stopping without every plugin that a plugin
// which keeps running, or that this reload starts (starting), still requires.
// A reload stops the owner of a removed config section and, after it, the
// dependencies nothing else needs; neither step asks whether a survivor's own
// dependency set holds the plugin, so a removed `connected { }` block would
// stop the connected routes the BGP RIB resolves next hops through. This is
// that question, asked of the registry: what registry.DependencyClosure
// pulls for the survivors stays.
//
// stopping MUST already hold the orphan expansion
// (collectOrphanedDependencies), so the survivors are the plugins that keep
// running however the stop set is read. The resolution is transitive, so one
// pass keeps a kept plugin's own dependencies too.
//
// tree is the config the stop leaves, and its needs decide which optional
// dependencies the survivors pull. A nil tree is the removal of every
// section (rootRemovalStopsOwner reads it so): it holds no need, so only hard
// and unconditional optional dependencies keep a plugin, never
// config.ConfigNeedHolds' nil, which DependencyClosure refuses.
//
// An error is a survivor whose dependencies do not resolve, so what the
// survivors require is unknown. A reload refuses on it before any stop
// executes (selectReloadAutoLoadWithReasons); keepRequiredOrAll states what
// the stop collectors answer then.
func (s *Server) keepRequiredProcesses(
	pm *process.ProcessManager,
	stopping map[string]bool,
	starting []string,
	tree map[string]any,
) (map[string]bool, error) {
	if pm == nil {
		return stopping, nil
	}
	if len(stopping) == 0 {
		return stopping, nil
	}
	survivors := append(survivingRegistrations(pm, stopping), starting...)
	var required []string
	if len(survivors) > 0 {
		resolved, err := registry.DependencyClosure(survivors, nil, remainingNeedHolds(tree))
		if err != nil {
			return stopping, fmt.Errorf("resolve the plugins the running plugins require: %w", err)
		}
		required = resolved
	}

	stop := make(map[string]bool, len(stopping))
	for name := range stopping {
		regName := pm.RegistrationOf(reloadKey(name))
		if proc := pm.Get(reloadKey(name)); proc != nil {
			regName = proc.RegistrationName()
		}
		// The writer judgement alone decides a FIB plugin's stop: a displaced
		// writer stops whatever depends on the data plane it programmed.
		if registry.ProgramsFIB(regName) {
			stop[name] = true
			continue
		}
		if regName == "" {
			stop[name] = true
			continue
		}
		// A plugin whose own section tree holds owns that section, whatever
		// reason it was recorded under. The orphan pass reads the recorded
		// reason, which reattributeAutoLoadReasons moves only after the stop,
		// so one reload that writes `connected { }` and removes the plugin
		// that pulled connected would otherwise stop the block's owner.
		if heldConfigRoot(regName, tree) != "" {
			continue
		}
		if slices.Contains(required, regName) {
			continue
		}
		stop[name] = true
	}
	return stop, nil
}

// survivingRegistrations answers the sorted compiled registration identities
// of every plugin pm runs or holds configured that stopping does not name. A
// foreign external program has no compiled registration and declares its
// dependencies over the protocol, so it answers nothing here.
func survivingRegistrations(pm *process.ProcessManager, stopping map[string]bool) []string {
	var names []string
	for _, proc := range pm.AllProcesses() {
		if stopping[proc.Name()] {
			continue
		}
		if reg := registryRow(proc.Config()); reg != nil {
			names = append(names, reg.Name)
		}
	}
	for _, cfg := range pm.ConfiguredConfigs() {
		if stopping[cfg.Name] {
			continue
		}
		if reg := registryRow(cfg); reg != nil {
			names = append(names, reg.Name)
		}
	}
	slices.Sort(names)
	return slices.Compact(names)
}

// remainingNeedHolds answers config.ConfigNeedHolds for the config a stop
// leaves. A nil tree leaves no config, so it answers for an empty one: no need
// holds.
func remainingNeedHolds(tree map[string]any) registry.NeedHolds {
	if tree == nil {
		return config.ConfigNeedHolds(map[string]any{})
	}
	return config.ConfigNeedHolds(tree)
}

// reattributeAutoLoadReasons brings the recorded reason of every running
// plugin the operator did not write in line with tree, the config a reload or
// its compensation leaves running. It runs where the stops have executed,
// never in the collectors, so a preview or a refused reload records nothing.
// Two reasons move, and both decide a later stop as well as what `| implied`
// shows:
//
//   - A plugin recorded for a config section tree no longer holds runs only
//     because a plugin that keeps running requires it (keepRequiredProcesses
//     kept it). It is recorded as that plugin's dependency, so the orphan pass
//     stops it with the last plugin that requires it.
//   - A plugin recorded as a dependency that owns a section tree now holds is
//     recorded for that section, so stopping the plugin that pulled it never
//     stops a block the operator wrote.
func (s *Server) reattributeAutoLoadReasons(tree map[string]any) {
	pm := s.procManager.Load()
	if pm == nil {
		return
	}
	// The same identity keepRequiredProcesses resolves from: every running or
	// configured plugin by its compiled registration, aliases included. A
	// reason is recorded under the registration name only (an alias is a
	// written endpoint), so the loop below finds none for an alias. The names
	// mean the default network instance until a reload holds pairs
	// (spec-vrf-4e-1, Phase 5).
	running := survivingRegistrations(pm, nil)

	var entries []AutoLoadedEndpoint
	for _, name := range running {
		if s.hasWrittenPlugin(name) {
			continue
		}
		reason, recorded := s.AutoLoadReasonFor(reloadKey(name))
		if !recorded {
			continue
		}
		heldRoot := heldConfigRoot(name, tree)
		if reason.Kind == AutoLoadReasonConfigPath && heldRoot == "" {
			if required, ok := requiredByOthers(name, running, tree); ok {
				logger().Info("config reload: keeping plugin a running plugin still requires",
					"plugin", name, "implied-by", required.ImpliedBy())
				entries = append(entries, impliedEntry(name, required))
			}
			continue
		}
		if heldRoot == "" {
			continue
		}
		// The section that the reason names can go while the plugin keeps
		// another one, such as its block in a network instance.
		sourceGone := reason.Kind == AutoLoadReasonConfigPath && navigateNestedMap(tree, reason.Source) == nil
		if sourceGone || reason.Kind == AutoLoadReasonDependency {
			entries = append(entries, impliedEntry(name, AutoLoadReason{
				Kind:   AutoLoadReasonConfigPath,
				Source: heldRoot,
				Detail: reasonPrefixConfigSection + heldRoot,
			}))
		}
	}
	s.recordAutoLoadReasons(entries)
}

// impliedEntry pairs an auto-loaded compiled plugin with reason, in the shape
// recordAutoLoadReasons takes.
func impliedEntry(name string, reason AutoLoadReason) AutoLoadedEndpoint {
	return AutoLoadedEndpoint{
		Config: plugin.PluginConfig{
			Name:           name,
			CompiledPlugin: name,
			Encoder:        encoderJSON,
			Internal:       true,
		},
		Reason: reason,
	}
}

// heldConfigRoot answers the path of the first config section name owns that
// tree holds, or "" when it holds none of them. A block in a network instance
// answers the path that names the instance.
func heldConfigRoot(name string, tree map[string]any) string {
	reg := registry.Lookup(name)
	if reg == nil {
		return ""
	}
	for _, root := range reg.ConfigRoots {
		if held := config.DeclaredRootPaths(tree, root); len(held) > 0 {
			return held[0]
		}
	}
	return ""
}

// requiredByOthers answers the dependency reason under which the other
// running plugins require name, and false when none of them does. A
// resolution that fails answers false with a warning: the reason stays as it
// was, and the plugin keeps running either way.
func requiredByOthers(name string, running []string, tree map[string]any) (AutoLoadReason, bool) {
	others := make([]string, 0, len(running))
	for _, other := range running {
		if other != name {
			others = append(others, other)
		}
	}
	if len(others) == 0 {
		return AutoLoadReason{}, false
	}
	needHolds := remainingNeedHolds(tree)
	resolved, err := registry.DependencyClosure(others, nil, needHolds)
	if err != nil {
		logger().Warn("config reload: could not resolve what the running plugins require; the recorded reason stays",
			"plugin", name, "error", err, "code", diagnostic.CodeDoctorInternalDefect)
		return AutoLoadReason{}, false
	}
	if !slices.Contains(resolved, name) {
		return AutoLoadReason{}, false
	}
	reason := attributeResolvedReasons(others, resolved, nil, needHolds)[name]
	if reason.Kind == "" {
		return AutoLoadReason{}, false
	}
	return reason, true
}
