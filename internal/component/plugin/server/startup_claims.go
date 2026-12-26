// Design: docs/architecture/api/process-protocol.md — Stage 1 declaration, Stage 2 configure
// Overview: startup.go — the startup phases and the peer-start signal this resolution is ordered against
// Related: startup_autoload.go — how the prospective plugin set is assembled

package server

import (
	"errors"
	"slices"
	"strings"

	plugin "github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/networkinstance"
)

// claimScope keys an exclusive-role claim by its network-instance scope and
// opaque role token. Single-name process claimants live in the value set.
type claimScope struct {
	instance networkinstance.Scope
	token    string
}

// errUnbackedClaim reports that a plugin stood its own default behavior down for
// a claimant that never reached Running. It is NOT fatal and is never returned:
// it exists to give that consequence one stable, greppable phrase in the ERROR
// log verifyAdvertisedClaims emits (which records why fatal was rejected).
var errUnbackedClaim = errors.New("plugin startup: exclusive role claimed by a plugin that is not running")

// advertiseClaims returns the exclusive runtime roles claimed by OTHER plugins
// in this daemon's startup set, for delivery to forPlugin on its Stage-2
// configure callback (rpc.ConfigureInput.Claims).
//
// Why here, and not from a runtime callback. A plugin that must stand its own
// default behavior down for another plugin has to know BEFORE it can receive
// its first runtime event. The post-startup callback cannot carry that: it is
// fanned out on detached goroutines and deliberately not waited on
// (sendPostStartupToAll in poststartup.go, which records why waiting
// deadlocks), and signalStartupComplete fans it out only after
// activateBootRoutingPlugins, whose dispatch runs the BGP plugin's
// OnRoutingActivate handler, which starts the peers (Reactor.StartPeers).
// SignalPluginStartupComplete starts none: it only releases the reactor's wait
// for the plugin phases. So a decision taken there races the first session
// establishment. Stage
// 2 is part of the sequential handshake driven by runStartupHandshake: it has
// returned before the plugin sends Stage 5 ready, which is before the phase
// completes, which is before peers start. There is no window.
//
// The claimant does not have to have handshaked yet -- that is the point.
// bgp-adj-rib-in is configured in an earlier dependency tier than bgp-rs
// (bgp-rs declares it as an OptionalDependency, so TopologicalTiers orders the
// dependency first), so a fact sourced from bgp-rs's own registration RPC would
// arrive too late for bgp-adj-rib-in. The claim is read from the plugin's
// static registration instead, which is populated by init() before any startup
// phase runs. runPluginPhase marks every plugin of a phase loaded before the
// tier handshake begins (startup.go, step (a)), and explicitly configured
// plugins are known from the config, so the prospective set is complete and
// stable at every plugin's Stage 2.
//
// forPlugin is excluded from its own answer: a claim expresses "I take this
// role over from another plugin's default", never "from my own".
func (s *Server) advertiseClaims(forPlugin string) []string {
	var tokens []string
	seen := make(map[string]bool)
	prospective := s.prospectivePlugins()

	forPluginScope := networkinstance.DefaultScope()
	for _, pp := range prospective {
		if pp.process == forPlugin {
			if sc, err := scopeFromInstanceName(pp.networkInstance); err == nil {
				forPluginScope = sc
			}
			break
		}
	}

	for _, pp := range prospective {
		if pp.process == forPlugin {
			continue
		}
		claimInst, err := scopeFromInstanceName(pp.networkInstance)
		if err != nil {
			claimInst = networkinstance.DefaultScope()
		}
		for _, token := range s.claimsForPlugin(pp) {
			if token == "" {
				continue
			}
			s.recordAdvertisedClaimInInstance(claimInst, token, pp.process)
			if !forPluginScope.IsDefault() && claimInst != forPluginScope {
				continue
			}
			if forPluginScope.IsDefault() && !claimInst.IsDefault() {
				continue
			}
			if seen[token] {
				continue
			}
			seen[token] = true
			tokens = append(tokens, token)
		}
	}

	slices.Sort(tokens)
	return tokens
}

// prospectivePlugin is one plugin the engine knows will be part of this daemon,
// under both the names it answers to.
//
// The two differ whenever the operator renames an implementation:
// `bus { endpoint rs { internal bgp-rs; } }` yields PluginConfig{Name: "rs",
// Run: "bgp-rs"}, so the ProcessManager and every log line say "rs" while the
// compile-time registration is filed under "bgp-rs". Looking a claim up by the
// process name alone silently finds nothing, and -- worse -- checking that a
// claimant is running by its registry name finds no process and would report a
// live claimant as unbacked.
type prospectivePlugin struct {
	process         string   // the name ProcessManager.Get keys on
	networkInstance string   // pinned VRF name for external endpoints; "" for unpinned
	registry        []string // candidate names registry.ClaimsFor keys on
}

// prospectivePlugins returns every plugin the engine already knows will be part
// of this daemon: explicitly configured ones (known from the config before any
// phase runs), ones marked loaded by a startup phase (marked before that phase's
// handshake begins), and ones with a spawned process. The three sources overlap;
// the union is deduplicated by process name, merging registry-name candidates.
func (s *Server) prospectivePlugins() []prospectivePlugin {
	index := make(map[string]int)
	var out []prospectivePlugin

	add := func(process, networkInstance string, registryNames ...string) {
		if process == "" {
			return
		}
		normInst := normalizePeerInstance(networkInstance)
		i, ok := index[process]
		if !ok {
			index[process] = len(out)
			out = append(out, prospectivePlugin{
				process:         process,
				networkInstance: normInst,
				registry:        []string{process},
			})
			i = len(out) - 1
		} else if out[i].networkInstance == "" && normInst != "" {
			out[i].networkInstance = normInst
		}
		for _, rn := range registryNames {
			if rn != "" && !slices.Contains(out[i].registry, rn) {
				out[i].registry = append(out[i].registry, rn)
			}
		}
	}

	// One rule answers "which registry row does this process config name", and
	// plugin.RegistryNames is it: the process name plus the implementation its
	// run/use spelling resolves to (`use bgp-rs`, `run ze.bgp-rs`,
	// `run ze plugin bgp-adj-rib-in`).
	addConfig := func(p plugin.PluginConfig) {
		add(p.Name, p.NetworkInstance, plugin.RegistryNames(p)...)
	}

	if s.config != nil {
		for i := range s.config.Plugins {
			addConfig(s.config.Plugins[i])
		}
	}

	// Auto-loaded plugins are registered under their own name (getConfigPathPlugins
	// builds PluginConfig{Name: <registry name>} with no Run), so process name and
	// registry name coincide.
	s.loadedPluginsMu.Lock()
	for name := range s.loadedPlugins {
		add(name, "")
	}
	s.loadedPluginsMu.Unlock()

	if pm := s.procManager.Load(); pm != nil {
		for _, proc := range pm.AllProcesses() {
			if proc != nil {
				addConfig(proc.Config())
			}
		}
	}

	slices.SortFunc(out, func(a, b prospectivePlugin) int {
		return strings.Compare(a.process, b.process)
	})
	return out
}

// claimsForPlugin returns the exclusive roles a plugin declares. A runtime
// declaration (Stage 1 declare-registration) wins when the plugin has already
// handshaked, because an external plugin has no compile-time registry row at
// all; otherwise the static registration is used under every candidate name,
// which is what makes the answer available before the claimant has started.
func (s *Server) claimsForPlugin(pp prospectivePlugin) []string {
	if pm := s.procManager.Load(); pm != nil {
		if proc := pm.Get(pp.process); proc != nil {
			if reg := proc.Registration(); reg != nil && len(reg.Claims) > 0 {
				return reg.Claims
			}
		}
	}

	var out []string
	for _, name := range pp.registry {
		for _, token := range registry.ClaimsFor(name) {
			if !slices.Contains(out, token) {
				out = append(out, token)
			}
		}
	}
	return out
}

// recordAdvertisedClaim remembers that the engine told some plugin that token
// is claimed in the default network instance, and by whom, so
// verifyAdvertisedClaims can check the claimant actually came up.
func (s *Server) recordAdvertisedClaim(token, claimant string) {
	s.recordAdvertisedClaimInInstance(networkinstance.DefaultScope(), token, claimant)
}

// recordAdvertisedClaimInInstance records claimant as holding token in
// instance.
func (s *Server) recordAdvertisedClaimInInstance(instance networkinstance.Scope, token, claimant string) {
	if err := instance.Validate(); err != nil {
		return
	}
	if token == "" {
		return
	}
	if claimant == "" {
		return
	}
	scope := claimScope{instance: instance, token: token}
	s.advertisedClaimsMu.Lock()
	defer s.advertisedClaimsMu.Unlock()
	if s.advertisedClaims == nil {
		s.advertisedClaims = make(map[claimScope]map[string]bool)
	}
	if s.advertisedClaims[scope] == nil {
		s.advertisedClaims[scope] = make(map[string]bool)
	}
	s.advertisedClaims[scope][claimant] = true
}

// RecordClaim records a dynamic runtime exclusive-role claim held by single-name
// claimant in instance. Returns an error if instance is unstated or token or
// claimant is empty. Safe for concurrent use.
func (s *Server) RecordClaim(instance networkinstance.Scope, token, claimant string) error {
	if err := instance.Validate(); err != nil {
		return err
	}
	if token == "" {
		return errors.New("exclusive claim token must not be empty")
	}
	if claimant == "" {
		return errors.New("exclusive claim claimant must not be empty")
	}
	s.recordAdvertisedClaimInInstance(instance, token, claimant)
	return nil
}

// RetractClaim dynamically removes single-name claimant's claim on token in
// instance without affecting other claimants or other network instances.
// Safe for concurrent use.
func (s *Server) RetractClaim(instance networkinstance.Scope, token, claimant string) error {
	if err := instance.Validate(); err != nil {
		return err
	}
	if token == "" {
		return errors.New("exclusive claim token must not be empty")
	}
	if claimant == "" {
		return errors.New("exclusive claim claimant must not be empty")
	}
	scope := claimScope{instance: instance, token: token}
	s.advertisedClaimsMu.Lock()
	defer s.advertisedClaimsMu.Unlock()
	claimants := s.advertisedClaims[scope]
	if len(claimants) == 0 {
		return nil
	}
	delete(claimants, claimant)
	if len(claimants) == 0 {
		delete(s.advertisedClaims, scope)
	}
	return nil
}

// ReplaceClaims atomically updates the set of exclusive-role tokens held by
// single-name claimant in instance, adding new claims and retracting dropped
// claims without disturbing claimant's claims in other network instances or
// other claimants in instance. Safe for concurrent use.
func (s *Server) ReplaceClaims(instance networkinstance.Scope, claimant string, tokens []string) error {
	if err := instance.Validate(); err != nil {
		return err
	}
	if claimant == "" {
		return errors.New("exclusive claim claimant must not be empty")
	}
	desired := make(map[string]bool, len(tokens))
	for _, token := range tokens {
		if token != "" {
			desired[token] = true
		}
	}
	s.advertisedClaimsMu.Lock()
	defer s.advertisedClaimsMu.Unlock()
	for scope, claimants := range s.advertisedClaims {
		if scope.instance != instance {
			continue
		}
		if !claimants[claimant] {
			continue
		}
		if desired[scope.token] {
			continue
		}
		delete(claimants, claimant)
		if len(claimants) == 0 {
			delete(s.advertisedClaims, scope)
		}
	}
	if len(desired) == 0 {
		return nil
	}
	if s.advertisedClaims == nil {
		s.advertisedClaims = make(map[claimScope]map[string]bool)
	}
	for token := range desired {
		scope := claimScope{instance: instance, token: token}
		if s.advertisedClaims[scope] == nil {
			s.advertisedClaims[scope] = make(map[string]bool)
		}
		s.advertisedClaims[scope][claimant] = true
	}
	return nil
}

// advertisedClaimants copies the advertised-claim index out from under its
// lock across all network instances, as token -> deduplicated claimant process
// names. It returns nil when nothing was ever advertised. Safe for concurrent
// use.
func (s *Server) advertisedClaimants() map[string][]string {
	s.advertisedClaimsMu.Lock()
	defer s.advertisedClaimsMu.Unlock()

	if len(s.advertisedClaims) == 0 {
		return nil
	}
	advertised := make(map[string][]string, len(s.advertisedClaims))
	for scope, claimants := range s.advertisedClaims {
		for claimant := range claimants {
			if !slices.Contains(advertised[scope.token], claimant) {
				advertised[scope.token] = append(advertised[scope.token], claimant)
			}
		}
	}
	return advertised
}

// advertisedClaimantsInInstance copies the active claim index for instance out
// from under its lock, as token -> claimant process names. Returns nil when
// instance is unstated or holds no claims. Safe for concurrent use.
func (s *Server) advertisedClaimantsInInstance(instance networkinstance.Scope) map[string][]string {
	if instance.Name() == "" {
		return nil
	}
	s.advertisedClaimsMu.Lock()
	defer s.advertisedClaimsMu.Unlock()

	if len(s.advertisedClaims) == 0 {
		return nil
	}
	var advertised map[string][]string
	for scope, claimants := range s.advertisedClaims {
		if scope.instance != instance {
			continue
		}
		if advertised == nil {
			advertised = make(map[string][]string)
		}
		for claimant := range claimants {
			advertised[scope.token] = append(advertised[scope.token], claimant)
		}
	}
	return advertised
}

// UnheldRoles returns the advertised exclusive-role tokens in the default
// network instance that NO process in procs holds, sorted. It is the engine
// RETRACTING, for one event, a promise it made before any peer started.
//
// Safe for concurrent use.
func (s *Server) UnheldRoles(procs []*process.Process, eligible func(string, *process.Process) bool) []string {
	return s.UnheldRolesInInstance(networkinstance.DefaultScope(), procs, eligible)
}

// UnheldRolesInInstance returns the exclusive-role tokens claimed for instance
// that NO process in procs holds, sorted. Claims in other network instances do
// not affect instance, and a VRF-pinned claimant only satisfies its pinned
// instance.
//
// Safe for concurrent use.
func (s *Server) UnheldRolesInInstance(instance networkinstance.Scope, procs []*process.Process, eligible func(string, *process.Process) bool) []string {
	advertised := s.advertisedClaimantsInInstance(instance)
	if len(advertised) == 0 {
		return nil
	}
	normInst := peerInstanceFromScope(instance)

	var unheld []string
	for token, claimants := range advertised {
		held := false
		for _, proc := range procs {
			if !procPermittedForInstance(proc, normInst) {
				continue
			}
			if slices.Contains(claimants, proc.Name()) && (eligible == nil || eligible(token, proc)) {
				held = true
				break
			}
		}
		if held {
			continue
		}
		unheld = append(unheld, token)
	}

	slices.Sort(unheld)
	return unheld
}

// unbackedClaims returns the advertised role tokens whose every claimant failed
// to reach Running, sorted. An empty result means every advertisement is
// honored (or nothing was ever advertised, the overwhelmingly common case).
func (s *Server) unbackedClaims() []string {
	advertised := s.advertisedClaimants()
	if len(advertised) == 0 {
		return nil
	}

	pm := s.procManager.Load()
	var unbacked []string
	for token, claimants := range advertised {
		backed := false
		for _, claimant := range claimants {
			if pm == nil {
				break
			}
			proc := pm.Get(claimant)
			if proc != nil && proc.Running() && proc.Stage() >= plugin.StageRunning {
				backed = true
				break
			}
		}
		if !backed {
			unbacked = append(unbacked, token)
		}
	}

	slices.Sort(unbacked)
	return unbacked
}

// verifyAdvertisedClaims reports, loudly, that a plugin was told a role is
// claimed but the claimant never reached Running.
//
// Advertising a claim at Stage 2 is a promise about a plugin that has not
// started yet, and the plugin that received it has already stood its own
// default behavior down. If the claimant then fails startup, nobody performs
// the role -- for peer-up replay, routes learned before a peer establishes are
// never replayed to it.
//
// It does NOT fail startup. Making it fatal was tried (2026-07-25) and is
// disproportionate: a claimant reaches Running only if its whole startup phase
// succeeded, so ANY unrelated plugin failure in that phase -- an unknown plugin
// name in the operator's config, a plugin dying at Stage 1 -- left bgp-rs short
// of Running and killed a daemon that previously survived. It turned 25 passing
// functional tests red (bgp-redistribute-*, fib-*, forward-*), none of which
// has anything to do with replay ownership. The daemon is already degraded in
// this case; removing it entirely is a worse outcome than the missing replay.
//
// So this is a guard that cannot deny and therefore must speak
// (ai/rules/evidence.md). It used to leave a residual gap: the stood-down plugin
// stayed stood down for the whole process lifetime. UnheldRoles closes that gap
// for every peer-scoped event by retracting the advertisement on the event
// itself. A claimant that never reached Running takes delivery of nothing, so it
// holds no role for any peer. The retraction rides the event instead of arriving
// before StartPeers, which keeps it off the racing post-startup fan-out. This
// line stays because it names the daemon-wide degradation in one place.
//
// Called from signalStartupComplete, after every phase has settled (failed
// plugins are already rolled back) and before SignalPluginStartupComplete, so
// the verdict is reached with complete knowledge of which plugins are running.
func (s *Server) verifyAdvertisedClaims() {
	for _, token := range s.unbackedClaims() {
		logger().Error("exclusive plugin role claimed but no claimant is running; "+
			"the plugin that stood down for it will not perform the role",
			"role", token, "claimants", s.advertisedClaimants()[token],
			"consequence", errUnbackedClaim.Error(), "code", CodeDoctorPluginClaimUnbacked)
	}
}
