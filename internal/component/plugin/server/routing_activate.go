// Design: docs/architecture/hub-architecture.md -- management-before-routing boot staging and distance-ordered staggered routing activation
// Design: docs/architecture/config/apply-ordering.md -- management and routing apply order
// Related: startup.go -- runPluginStartup, signalStartupComplete
// Related: stage1_checks.go -- Stage-1 routing-distance validation
// Related: reload.go -- live reload management hook and auto-load routing activation

package server

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/transaction"
	plugin "github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/clock"
	"github.com/ze-software/ze/internal/core/instancekey"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

type managementApplyHookContextKey struct{}

// WithManagementApplyHook attaches a hub management-plane apply hook to ctx so
// Server.ReloadConfigWithSelection and Server.ReloadConfigWithFilterRestore
// invoke it at the Zone 2 -> Zone 3 boundary (after addressing settles and
// before routing protocols apply) and retain its undo closure for rollback.
func WithManagementApplyHook(ctx context.Context, hook transaction.ManagementApplyHook) context.Context {
	if hook == nil {
		return ctx
	}
	return context.WithValue(ctx, managementApplyHookContextKey{}, hook)
}

func managementApplyHookFrom(ctx context.Context) transaction.ManagementApplyHook {
	if ctx == nil {
		return nil
	}
	hook, _ := ctx.Value(managementApplyHookContextKey{}).(transaction.ManagementApplyHook)
	return hook
}

// SetClock injects the clock used for boot and live-reload routing activation
// stagger waits. A nil clock resets to clock.RealClock{}.
func (s *Server) SetClock(clk clock.Clock) {
	if clk == nil {
		clk = clock.RealClock{}
	}
	s.lifecycleMu.Lock()
	s.clk = clk
	s.lifecycleMu.Unlock()
}

func (s *Server) clock() clock.Clock {
	s.lifecycleMu.Lock()
	clk := s.clk
	s.lifecycleMu.Unlock()
	// refuse-by-default: guards activateRoutingProcesses -- a server built without SetClock uses the real wall clock
	if clk == nil {
		return clock.RealClock{}
	}
	return clk
}

// SetRoutingStagger configures the start-to-start stagger interval between
// successive routing protocol activations. A negative duration is clamped to 0
// (disabling stagger).
func (s *Server) SetRoutingStagger(d time.Duration) {
	if d < 0 {
		d = 0
	}
	s.lifecycleMu.Lock()
	s.routingStagger = d
	s.lifecycleMu.Unlock()
}

// RoutingStagger returns the configured inter-protocol routing stagger interval.
func (s *Server) RoutingStagger() time.Duration {
	s.lifecycleMu.Lock()
	d := s.routingStagger
	s.lifecycleMu.Unlock()
	return d
}

// SetOnManagementReady installs the Stage 2 hub management callback invoked
// immediately after Stage 1 (interface-stage plugins and prerequisites) finishes
// and strictly before Stage 3 (remaining plugins and routing activation) begins.
func (s *Server) SetOnManagementReady(fn func(context.Context) error) {
	s.lifecycleMu.Lock()
	s.onManagementReady = fn
	s.lifecycleMu.Unlock()
}

func (s *Server) runManagementReady(ctx context.Context) error {
	s.lifecycleMu.Lock()
	fn := s.onManagementReady
	s.lifecycleMu.Unlock()
	// refuse-by-default: guards runPluginStartup and StartWithContext -- a server without a Stage 2 management callback has no management plane to start
	if fn == nil {
		return nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return fn(ctx)
}

// validateRoutingDistanceDecl enforces Stage-1 routing-distance rules
// fail-closed with an operator error naming the plugin, invalid key, and fix.
func validateRoutingDistanceDecl(pluginName string, input *rpc.DeclareRegistrationInput, site stage1Site) error {
	if input == nil {
		return nil
	}
	if input.RoutingDistanceKey != "" {
		if !registry.ValidRoutingDistanceKey(input.RoutingDistanceKey) {
			return opererr.New(
				"plugin \""+pluginName+"\" declared invalid routing-distance-key \""+input.RoutingDistanceKey+"\"",
				"routing-distance-key must match [a-z][a-z0-9-]* (1..64 bytes) and name a leaf under rib/distance",
				"set routing-distance-key to a valid rib/distance leaf name in Stage 1 declare-registration")
		}
		schema, err := config.YANGSchema()
		if err != nil {
			return opererr.Wrap(err,
				"plugin \""+pluginName+"\" routing-distance-key validation failed: could not load YANG schema",
				"Stage-1 routing-distance-key validation requires the linked YANG schema",
				"check YANG schema registration and retry")
		}
		if schema != nil {
			if node := schema.LookupTokenPath([]string{"rib", "distance"}); node != nil {
				if distNode, ok := node.(*config.ContainerNode); ok {
					child := distNode.Get(input.RoutingDistanceKey)
					if child == nil {
						return opererr.New(
							"plugin \""+pluginName+"\" declared unknown routing-distance-key \""+input.RoutingDistanceKey+"\"",
							"key \""+input.RoutingDistanceKey+"\" is not a leaf under rib/distance in the linked YANG schema (known keys: "+strings.Join(distNode.Children(), ", ")+")",
							"set routing-distance-key to a valid rib/distance leaf or augment rib/distance in the plugin YANG module")
					}
					if child.Kind() != config.NodeLeaf {
						return opererr.New(
							"plugin \""+pluginName+"\" declared non-leaf routing-distance-key \""+input.RoutingDistanceKey+"\"",
							"key \""+input.RoutingDistanceKey+"\" is not a leaf under rib/distance in the linked YANG schema (known keys: "+strings.Join(distNode.Children(), ", ")+")",
							"set routing-distance-key to a valid rib/distance leaf or augment rib/distance in the plugin YANG module")
					}
				}
			}
		}
		return nil
	}
	if input.DeferRoutingActivate {
		if site.compiledIn {
			id := site.compiledIdentity
			if id == "" {
				id = pluginName
			}
			if reg := registry.LookupWithoutYANG(id); reg != nil && reg.RoutingDistance.ResolveKey != nil {
				return nil
			}
		}
		return opererr.New(
			"plugin \""+pluginName+"\" declared defer-routing-activate without routing-distance-key",
			"a plugin that defers routing activation must declare which rib/distance leaf orders its activation",
			"declare routing-distance-key matching a leaf under rib/distance in Stage 1 declare-registration")
	}
	return nil
}

// partitionBootStages splits the selected boot plugins into Stage 1
// (plugins declaring ApplyStageInterface plus their transitive prerequisites
// from selectedPluginGraph) and Stage 3 (all remaining config-path and explicit
// plugins). Firewall and routing protocols are never pulled into Stage 1.
func partitionBootStages(configPhase, explicitPhase []plugin.PluginConfig) (stage1, stage3Config, stage3Explicit []plugin.PluginConfig) {
	graph := selectedPluginGraph(configPhase, explicitPhase)
	inStage1 := make(map[instancekey.Key]bool)
	queue := make([]instancekey.Key, 0, len(graph))

	seed := func(group []plugin.PluginConfig) {
		for _, cfg := range group {
			if !cfg.IsCompiled() {
				continue
			}
			reg := registry.LookupWithoutYANG(cfg.CompiledIdentity())
			if reg == nil {
				continue
			}
			if reg.ApplyStage != registry.ApplyStageInterface {
				continue
			}
			key := plugin.ConfigKey(&cfg)
			if inStage1[key] {
				continue
			}
			inStage1[key] = true
			queue = append(queue, key)
		}
	}
	seed(configPhase)
	seed(explicitPhase)

	for len(queue) > 0 {
		deps := graph[queue[0]]
		queue = queue[1:]
		for _, dep := range deps {
			if inStage1[dep] {
				continue
			}
			inStage1[dep] = true
			queue = append(queue, dep)
		}
	}

	for _, cfg := range configPhase {
		if inStage1[plugin.ConfigKey(&cfg)] {
			stage1 = append(stage1, cfg)
		} else {
			stage3Config = append(stage3Config, cfg)
		}
	}
	for _, cfg := range explicitPhase {
		if inStage1[plugin.ConfigKey(&cfg)] {
			stage1 = append(stage1, cfg)
		} else {
			stage3Explicit = append(stage3Explicit, cfg)
		}
	}
	return stage1, stage3Config, stage3Explicit
}

// resolveProcessDistanceKey resolves the rib/distance leaf key for a live
// plugin process from its Stage-1 declaration or compiled registration without
// hardcoding any protocol names.
func resolveProcessDistanceKey(proc *process.Process, tree map[string]any) (key string, isRouting bool, err error) {
	if proc == nil {
		return "", false, nil
	}
	reg := proc.Registration()
	if reg != nil && reg.RoutingDistanceKey != "" {
		return reg.RoutingDistanceKey, true, nil
	}
	cfg := proc.Config()
	if cfg.IsCompiled() {
		if compiled := registry.LookupWithoutYANG(cfg.CompiledIdentity()); compiled != nil && compiled.RoutingDistance.IsDeclared() {
			if compiled.RoutingDistance.Key != "" {
				return compiled.RoutingDistance.Key, true, nil
			}
			if compiled.RoutingDistance.ResolveKey != nil {
				resolved, resolveErr := compiled.RoutingDistance.ResolveKey(tree)
				if resolveErr != nil {
					return "", true, opererr.Wrap(resolveErr,
						"plugin \""+proc.Name()+"\" could not resolve its routing distance key",
						"administrative-distance ordering requires a valid rib/distance key from the configuration",
						"ze config validate")
				}
				if !registry.ValidRoutingDistanceKey(resolved) {
					return "", true, opererr.New(
						"plugin \""+proc.Name()+"\" resolved invalid routing distance key \""+resolved+"\"",
						"routing distance key must match [a-z][a-z0-9-]* (1..64 bytes)",
						"ze config validate")
				}
				return resolved, true, nil
			}
		}
	}
	if reg != nil && reg.DeferRoutingActivate {
		return "", true, opererr.New(
			"plugin \""+proc.Name()+"\" deferred routing activation without a routing distance key",
			"a plugin that defers routing activation must declare a routing-distance-key or compiled distance resolver",
			"ze config validate")
	}
	return "", false, nil
}

// isRoutingProcess reports whether proc declares a routing distance (either at
// Stage 1 or via its compiled registration).
func isRoutingProcess(proc *process.Process) bool {
	if proc == nil {
		return false
	}
	if reg := proc.Registration(); reg != nil {
		if reg.RoutingDistanceKey != "" {
			return true
		}
		if reg.DeferRoutingActivate {
			return true
		}
	}
	cfg := proc.Config()
	if cfg.IsCompiled() {
		if compiled := registry.LookupWithoutYANG(cfg.CompiledIdentity()); compiled != nil && compiled.RoutingDistance.IsDeclared() {
			return true
		}
	}
	return false
}

// resolveRoutingDistancesForProcesses resolves numeric rib/distance priorities
// for every routing protocol in procs against tree and schema (defaulting to
// config.YANGSchema() when schema is nil). Enforces Assumption A-4: if
// rib/distance is absent from schema and >1 routing protocol is configured,
// fails closed; if 1 routing protocol is configured, assigns distance 0.
func resolveRoutingDistancesForProcesses(procs []*process.Process, tree map[string]any, schema *config.Schema) (map[instancekey.Key]int, error) {
	keys := make(map[instancekey.Key]string)
	for _, proc := range procs {
		key, isRouting, err := resolveProcessDistanceKey(proc, tree)
		if err != nil {
			return nil, err
		}
		if !isRouting {
			continue
		}
		keys[proc.Key()] = key
	}
	if len(keys) == 0 {
		return map[instancekey.Key]int{}, nil
	}

	distances, err := config.ResolveRIBDistances(tree, schema)
	if err != nil {
		return nil, opererr.Wrap(err,
			"could not resolve rib distance configuration",
			"routing apply ordering requires valid rib/distance values",
			"ze config validate")
	}
	out := make(map[instancekey.Key]int, len(keys))
	if len(distances) == 0 {
		if len(keys) > 1 {
			return nil, opererr.New(
				"cannot order multiple routing protocols without rib/distance schema",
				"rib/distance is absent from the linked YANG schema while multiple routing protocols are configured",
				"include ze-rib-conf (ze_rib) in the build or configure at most one routing protocol")
		}
		for owner := range keys {
			out[owner] = 0
		}
		return out, nil
	}
	for owner, key := range keys {
		dist, ok := distances[key]
		if !ok {
			return nil, opererr.New(
				"plugin \""+owner.Name()+"\" references unknown rib/distance key \""+key+"\"",
				"key \""+key+"\" is not present in rib/distance",
				"configure a valid rib/distance leaf or fix the plugin's routing-distance-key declaration")
		}
		out[owner] = int(dist)
	}
	return out, nil
}

type routingActivateTarget struct {
	proc     *process.Process
	distance int
}

// bootRoutingPlugin is a plugin that finished a boot phase's handshake and
// waits for its routing activation. optional is what the phase answered for it
// (optionalOnlyStartups). Both are kept from that phase because a plugin its
// supervisor retires leaves the process manager and loses the auto-load reason
// that answer is read from.
type bootRoutingPlugin struct {
	proc     *process.Process
	optional bool
}

// recordBootRouting keeps proc for the boot's routing activation when it
// declared that it waits for one. A process whose key states no instance is not
// kept. Only the boot startup goroutine calls it.
func (s *Server) recordBootRouting(proc *process.Process, optional bool) {
	reg := proc.Registration()
	if reg == nil {
		return
	}
	if !reg.DeferRoutingActivate {
		return
	}
	if proc.Key().Validate() != nil {
		return
	}
	if s.bootRouting == nil {
		s.bootRouting = make(map[instancekey.Key]bootRoutingPlugin)
	}
	s.bootRouting[proc.Key()] = bootRoutingPlugin{proc: proc, optional: optional}
}

// withRetiredBootRouting answers procs with every recorded boot routing plugin
// whose key procs does not hold: one that ended, and was retired or is being
// restarted, before the boot pass read the process manager.
func (s *Server) withRetiredBootRouting(procs []*process.Process) []*process.Process {
	held := make(map[instancekey.Key]bool, len(procs))
	for _, proc := range procs {
		held[proc.Key()] = true
	}
	for key, recorded := range s.bootRouting {
		if held[key] {
			continue
		}
		procs = append(procs, recorded.proc)
	}
	return procs
}

// judgeEndedAtBoot answers nil when the boot goes on although proc, a routing
// plugin, ended before its activation, and the refusal of the boot otherwise.
// cause is the failed send, or nil when proc had already left its slot.
//
// What becomes of the plugin decides, never how far its supervisor has come:
//
//   - It runs again. Its replacement holds the slot, or its failure policy
//     restarts it and no stop is recorded. The replacement's admission activates
//     it, so the boot goes on.
//   - It stays down and only an optional dependency loaded it. Ze starts without
//     it, and its stop record reports it under doctor-plugin-stopped.
//   - It stays down and the configuration requires it. Ze does not start without
//     it (plan/records/ruling-optional-plugin-boot-failure.md), as it does not
//     when such a plugin fails its handshake.
//
// A plugin that no policy restarts can still be in the middle of a retirement or
// of an operator's restart, which empties the slot before it settles it. The
// restart controller is held until either has settled, so it is joined first. A
// plugin its policy restarts is not waited for: the next protocol owes it no
// wait. Its restart can then still fail after the boot, as any running plugin's
// can, and its stop is recorded.
func (s *Server) judgeEndedAtBoot(ctx context.Context, proc *process.Process, cause error) error {
	name := proc.Name()
	pm := s.procManager.Load()
	if pm == nil {
		return fmt.Errorf("routing activate %s: no process manager holds the plugin", name)
	}
	if pluginFailurePolicy(proc).AllowsRestart() {
		// refuse-by-default: guards activateRoutingProcesses -- no recorded stop means the restart its policy owes is pending or under way, and its admission activates the replacement
		if _, down := pm.StopOf(proc.Key()); !down {
			return nil
		}
	}
	controller, err := s.restartControllers.waitFor(ctx, proc.Key())
	if err != nil {
		return err
	}
	defer controller.release()
	if current := pm.Get(proc.Key()); current != nil {
		if current != proc {
			return nil
		}
	}
	if s.bootRouting[proc.Key()].optional {
		return nil
	}
	return opererr.Wrap(cause,
		"routing plugin \""+name+"\" ended before ze could activate its routing",
		"the configuration requires this plugin and nothing starts it again, so ze does not start without it; the log lines of the plugin say why it ended",
		"ze doctor")
}

// activateBootRoutingPlugins collects every running plugin carrying
// DeferRoutingActivate: true and dispatches SendRoutingActivate in ascending
// (distance, pluginName) order with the server's configured start-to-start stagger.
// A plugin of that kind that ended since its handshake is judged in its place in
// that order (judgeEndedAtBoot).
func (s *Server) activateBootRoutingPlugins(ctx context.Context) error {
	pm := s.procManager.Load()
	if pm == nil {
		return nil
	}
	var tree map[string]any
	if s.reactor != nil {
		tree = s.reactor.GetConfigTree()
	}
	procs := s.withRetiredBootRouting(pm.AllProcesses())
	err := s.activateRoutingProcesses(ctx, procs, tree, s.RoutingStagger(), true)
	s.bootRouting = nil
	return err
}

// activateRoutingNames dispatches SendRoutingActivate to the named live
// processes carrying DeferRoutingActivate: true in ascending (distance, name)
// order with start-to-start stagger.
func (s *Server) activateRoutingNames(ctx context.Context, names []string, tree map[string]any, stagger time.Duration) error {
	if len(names) == 0 {
		return nil
	}
	pm := s.procManager.Load()
	if pm == nil {
		return nil
	}
	procs := make([]*process.Process, 0, len(names))
	seen := make(map[string]bool, len(names))
	for _, name := range names {
		if seen[name] {
			continue
		}
		seen[name] = true
		if proc := pm.Get(reloadKey(name)); proc != nil {
			procs = append(procs, proc)
		}
	}
	return s.activateRoutingProcesses(ctx, procs, tree, stagger, false)
}

// activateRoutingProcesses resolves administrative distances for all processes
// in procs declaring DeferRoutingActivate: true, sorts them by ascending
// (distance, pluginName), and invokes SendRoutingActivate with start-to-start
// stagger measured on s.clock().
//
// A replacement whose admission has not joined its runtime restoration is left
// out: its route installs can still be refused, a restoration that fails stops
// it, and its own admission activates it (activateReplacementRouting). Boot
// sets routingActivationStarted before it reads the holds, and admission ends
// its hold before it reads that flag, so the admission of a replacement this
// pass skipped always finds the flag set.
//
// boot is true for the boot pass alone. There a process that ended is judged by
// what becomes of its plugin (judgeEndedAtBoot), whether its supervisor has
// already taken it out of its manager slot or has yet to act. A reload holds the
// transaction lock, so no supervisor can act before the reload has ended: there
// every failed send refuses the reload.
func (s *Server) activateRoutingProcesses(ctx context.Context, procs []*process.Process, tree map[string]any, stagger time.Duration, boot bool) error {
	deferred := make([]*process.Process, 0, len(procs))
	for _, proc := range procs {
		if proc == nil {
			continue
		}
		reg := proc.Registration()
		if reg == nil {
			continue
		}
		if !reg.DeferRoutingActivate {
			continue
		}
		deferred = append(deferred, proc)
	}
	if len(deferred) == 0 {
		return nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	priorities, err := resolveRoutingDistancesForProcesses(deferred, tree, nil)
	if err != nil {
		return err
	}

	targets := make([]routingActivateTarget, len(deferred))
	for i, proc := range deferred {
		targets[i] = routingActivateTarget{
			proc:     proc,
			distance: priorities[proc.Key()],
		}
	}
	slices.SortStableFunc(targets, func(a, b routingActivateTarget) int {
		if c := cmp.Compare(a.distance, b.distance); c != 0 {
			return c
		}
		return cmp.Compare(a.proc.Name(), b.proc.Name())
	})

	clk := s.clock()
	var prevStart time.Time
	activated := false
	for _, target := range targets {
		// Judged before the stagger, so a skipped replacement costs no wait.
		if target.proc.RoutingActivationHeld() {
			continue
		}
		if activated && stagger > 0 {
			wait := min(stagger-clk.Now().Sub(prevStart), stagger)
			if wait > 0 {
				if err := waitRoutingActivateStagger(ctx, clk, wait); err != nil {
					return err
				}
			}
		}
		// Judged after the stagger, because the wait is where a plugin can end.
		if boot {
			if !s.holdsManagerSlot(target.proc) {
				if err := s.judgeEndedAtBoot(ctx, target.proc, nil); err != nil {
					return err
				}
				continue
			}
		}
		if !target.proc.BeginRoutingActivation() {
			continue
		}
		prevStart = clk.Now()
		activated = true
		err := sendRoutingActivate(ctx, target.proc)
		if err == nil {
			continue
		}
		if !boot {
			return err
		}
		if !endedWithoutAnswer(target.proc, err) {
			return err
		}
		// The supervisor logs the exit and raises it on the report bus
		// (applyFailurePolicy), so it is not reported a second time here.
		if err := s.judgeEndedAtBoot(ctx, target.proc, err); err != nil {
			return err
		}
	}
	return nil
}

// endedWithoutAnswer reports whether err, the failure of a routing-activate sent
// to proc, came from the end of the plugin rather than from its refusal. An
// *rpc.RPCCallError is an answer the plugin wrote, so it is a refusal even when
// the plugin ended after it.
//
// It MUST be asked after the failed send. Before the send, PluginEnded reads the
// startup connection of an in-process plugin whose bridge is not active yet, and
// can answer true for a live plugin.
func endedWithoutAnswer(proc *process.Process, err error) bool {
	if _, refused := errors.AsType[*rpc.RPCCallError](err); refused {
		return false
	}
	return proc.PluginEnded()
}

// holdsManagerSlot reports whether proc is still the process its plugin name
// stands for. A restart empties the slot and then puts the replacement in it, and
// a retirement empties it and then records the stop.
func (s *Server) holdsManagerSlot(proc *process.Process) bool {
	pm := s.procManager.Load()
	// refuse-by-default: guards activateRoutingProcesses -- a server with no process manager runs no plugin, so proc is not its process
	if pm == nil {
		return false
	}
	return pm.Get(proc.Key()) == proc
}

// sendRoutingActivate delivers routing-activate to proc. The caller MUST own
// the process's one activation (Process.BeginRoutingActivation).
func sendRoutingActivate(ctx context.Context, proc *process.Process) error {
	conn := proc.Conn()
	if conn == nil {
		return fmt.Errorf("routing activate %s: plugin has no connection", proc.Name())
	}
	if err := conn.SendRoutingActivate(ctx); err != nil {
		return fmt.Errorf("routing activate %s: %w", proc.Name(), err)
	}
	return nil
}

// routingActivateHook answers the activation a config transaction runs for
// proc, a routing protocol the same reload started. The transaction runs what
// consumes the protocol's resources once the hook succeeds, so a process that
// is still held is an error, and one that is already activated is a success.
func routingActivateHook(proc *process.Process) func(context.Context) error {
	return func(ctx context.Context) error {
		if proc.RoutingActivationHeld() {
			return fmt.Errorf("routing activate %s: plugin has not finished its runtime restoration", proc.Name())
		}
		if !proc.BeginRoutingActivation() {
			return nil
		}
		return sendRoutingActivate(ctx, proc)
	}
}

func waitRoutingActivateStagger(ctx context.Context, clk clock.Clock, wait time.Duration) error {
	if wait <= 0 {
		return nil
	}
	timer := clk.NewTimer(wait)
	defer timer.Stop()
	select {
	case <-timer.C():
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// ReloadRoutingStaggerAllowance returns the upper-bound inter-protocol stagger
// duration owed by a live reload targeting candidateTree:
// max(0, distinctRoutingProtocols-1) * RoutingStagger().
// Hub callers add this allowance to the outer reload context timeout so
// multi-protocol staggered commits never falsely time out.
func (s *Server) ReloadRoutingStaggerAllowance(candidateTree map[string]any) time.Duration {
	if s == nil {
		return 0
	}
	stagger := s.RoutingStagger()
	if stagger <= 0 {
		return 0
	}
	seen := make(map[string]struct{})
	if pm := s.procManager.Load(); pm != nil {
		for _, proc := range pm.AllProcesses() {
			if isRoutingProcess(proc) {
				seen[proc.Name()] = struct{}{}
			}
		}
	}
	if candidateTree != nil {
		var paths []string
		collectContainerMapPaths(candidateTree, "", &paths)
		for _, name := range registry.PluginsForConfigPaths(paths) {
			if reg := registry.LookupWithoutYANG(name); reg != nil && reg.RoutingDistance.IsDeclared() {
				seen[name] = struct{}{}
			}
		}
	}
	if len(seen) < 2 {
		return 0
	}
	return time.Duration(len(seen)-1) * stagger
}
