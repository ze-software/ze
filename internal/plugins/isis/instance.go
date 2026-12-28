// Design: docs/architecture/isis/isis-4-component-config.md -- multi-VRF IS-IS engine container
// Related: register.go -- SDK lifecycle hooks driving isisRuntime
// Related: server.go -- per-instance IS-IS engine
// Related: config_tx.go -- runtimeConfig carrying default and named instances

package isis

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"sync"

	configredist "github.com/ze-software/ze/internal/component/config/redistribute"
	"github.com/ze-software/ze/internal/component/plugin/issuequeue"
	"github.com/ze-software/ze/internal/core/clock"
	"github.com/ze-software/ze/internal/core/configtext"
	"github.com/ze-software/ze/internal/core/diagnostic"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/vrffollow"
	isisredistribute "github.com/ze-software/ze/internal/plugins/isis/redistribute"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// engineFactory builds one per-instance IS-IS engine bound to instance and
// routing table table.
type engineFactory func(instance string, table uint32) (*engine, error)

// isisRuntimeOptions customizes runISISPluginWithOptions for tests without
// adding package-level mutable hooks. Zero values take production defaults.
type isisRuntimeOptions struct {
	buildEngine engineFactory
	clock       clock.Clock
	links       func() (map[string]int, error)
	onRuntime   func(*isisRuntime)
}

// desiredVRF is the target state of one network instance derived from a
// parsed runtimeConfig.
type desiredVRF struct {
	name   string
	table  uint32
	cfg    Config
	export exportChainConfig
}

// vrfISIS holds one network instance's IS-IS engine together with its
// per-instance redistribution consumer, producer, replay subscription, and
// vrffollow registration.
type vrfISIS struct {
	name  string // ni.DefaultName ("default") or VRF name
	table uint32 // 254 for default; 1000..1999 for named instances
	eng   *engine

	mu                sync.Mutex
	wired             bool
	active            bool
	redistConsumer    *isisredistribute.Consumer
	redistSource      *isisredistribute.Source
	redistReplayUnsub func()
	withdrawFollow    func()
	vrfSeen           bool
	lastVRFIfIndex    int
}

// isNamed reports whether v serves a named network instance rather than the
// default instance.
func (v *vrfISIS) isNamed() bool {
	return isNamedInstanceName(v.name)
}

// consumer returns the redistribution consumer registered for v, or nil before
// startWiring or after close.
func (v *vrfISIS) consumer() *isisredistribute.Consumer {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.redistConsumer
}

// setActive marks whether routing activation has completed for v. vrffollow
// callbacks do not open raw sockets before activation.
func (v *vrfISIS) setActive(active bool) {
	v.mu.Lock()
	v.active = active
	v.mu.Unlock()
}

// startWiring binds v's redistribution consumer (with exportCfg installed
// before registration so late-join replays use the configured chain), producer
// Source for v.table, replay subscription, and -- for default only (P-11) --
// BGP-LS and SRv6 locator-origin publishing, or -- for named instances only
// (AC-4 / AC-10) -- vrffollow device-recreation recovery.
func (v *vrfISIS) startWiring(p *sdk.Plugin, exportCfg exportChainConfig, rt *isisRuntime) {
	if !v.isNamed() {
		v.eng.startBGPLS()
		v.eng.startLocatorOrigin(p)
	}

	consumer := isisredistribute.NewConsumer(v.eng)
	consumer.SetNetworkInstance(metricInstanceLabel(v.name))
	if reg := getMetricsRegistry(); reg != nil {
		consumer.SetMetrics(reg)
	}
	exportCfg.installOn(consumer)
	if replaced := configredist.ReregisterConsumer(v.table, consumer); replaced {
		logger().Info("isis: rewired redistribution consumer for engine instance",
			"instance", v.name, "table", v.table)
	}

	source := isisredistribute.NewSourceForTable(getEventBus(), v.table)
	v.eng.wireRedistProducer(source)
	unsub := source.SubscribeReplay()

	v.mu.Lock()
	prevUnsub := v.redistReplayUnsub
	v.redistConsumer = consumer
	v.redistSource = source
	v.redistReplayUnsub = unsub
	v.wired = true
	needsFollow := v.isNamed() && v.withdrawFollow == nil
	v.mu.Unlock()

	if prevUnsub != nil {
		prevUnsub()
	}
	if needsFollow {
		withdraw := rt.registerFollow(v)
		v.mu.Lock()
		if v.wired && v.withdrawFollow == nil {
			v.withdrawFollow = withdraw
			withdraw = nil
		}
		v.mu.Unlock()
		if withdraw != nil {
			withdraw()
		}
	}
}

// rejudge re-evaluates all routes offered to v's redistribution consumer
// against its currently installed export chain.
func (v *vrfISIS) rejudge(ctx context.Context) {
	c := v.consumer()
	if c == nil {
		return
	}
	c.Rejudge(ctx)
}

// onVRFDevice handles a vrffollow look for this named instance's VRF device.
// index is the device's current kernel ifindex, or 0 when absent. When the VRF
// device disappears (0), live circuits close without discarding config; when it
// returns under a new ifindex (0 -> N or old -> new), circuits reopen so IS-IS
// recovers without an operator commit (spec-vrf-4g AC-4 / AC-10).
func (v *vrfISIS) onVRFDevice(index int) error {
	v.mu.Lock()
	if !v.active {
		v.vrfSeen = true
		v.lastVRFIfIndex = index
		v.mu.Unlock()
		return nil
	}
	if index == 0 {
		wasUp := v.vrfSeen && v.lastVRFIfIndex > 0
		v.vrfSeen = true
		v.lastVRFIfIndex = 0
		v.mu.Unlock()
		if wasUp {
			v.eng.closeRunningCircuits()
		}
		return nil
	}
	if !v.vrfSeen {
		v.vrfSeen = true
		v.lastVRFIfIndex = index
		v.mu.Unlock()
		if v.eng.hasAllEnabledCircuitsOpen() {
			return nil
		}
		if err := v.eng.reopenCircuits(); err != nil {
			v.mu.Lock()
			v.lastVRFIfIndex = 0
			v.mu.Unlock()
			return err
		}
		return nil
	}
	if index == v.lastVRFIfIndex {
		v.mu.Unlock()
		return nil
	}
	v.mu.Unlock()

	if err := v.eng.reopenCircuits(); err != nil {
		return err
	}
	v.mu.Lock()
	v.lastVRFIfIndex = index
	v.mu.Unlock()
	return nil
}

// close shuts down v cleanly: withdraws its vrffollow registration, unregisters
// its redistribution consumer (only if still the registered instance), drops
// its replay subscription, and shuts down its engine (closing sockets and
// removing all installed routes from its Loc-RIB table or forked sink).
func (v *vrfISIS) close() {
	v.mu.Lock()
	v.active = false
	v.wired = false
	withdraw := v.withdrawFollow
	v.withdrawFollow = nil
	consumer := v.redistConsumer
	v.redistConsumer = nil
	unsub := v.redistReplayUnsub
	v.redistReplayUnsub = nil
	v.mu.Unlock()

	if withdraw != nil {
		withdraw()
	}
	if consumer != nil {
		configredist.UnregisterConsumer(v.table, consumer)
	}
	if unsub != nil {
		unsub()
	}
	if v.eng != nil {
		v.eng.shutdown()
		if v.isNamed() {
			v.eng.deleteInstanceGauges()
		}
	}
}

// isisRuntime owns every configured network instance's IS-IS engine inside the
// single `isis` plugin process (Option B2) together with the shared
// vrffollow.Follower for named instances.
type isisRuntime struct {
	buildEngine engineFactory
	plugin      *sdk.Plugin
	clock       clock.Clock
	links       func() (map[string]int, error)

	mu        sync.Mutex
	instances map[string]*vrfISIS
	started   bool
	activated bool

	followerMu   sync.Mutex
	follower     *vrffollow.Follower
	stopFollower func()
	lastLookErr  string

	retiredMu   sync.Mutex
	retiredTxID string
	retired     map[string]vrfRuntimeConfig
}

// newISISRuntime constructs an empty multi-VRF IS-IS runtime container.
func newISISRuntime(p *sdk.Plugin, opts isisRuntimeOptions) *isisRuntime {
	clk := opts.clock
	if clk == nil {
		clk = clock.RealClock{}
	}
	links := opts.links
	if links == nil {
		links = vrffollow.LinkIndexes
	}
	return &isisRuntime{
		buildEngine: opts.buildEngine,
		plugin:      p,
		clock:       clk,
		links:       links,
		instances:   make(map[string]*vrfISIS),
	}
}

// newVRF builds and wires shared process-wide handles (metrics, event sink)
// onto a new per-instance IS-IS engine.
func (rt *isisRuntime) newVRF(name string, table uint32) (*vrfISIS, error) {
	eng, err := rt.buildEngine(name, table)
	if err != nil {
		return nil, err
	}
	if reg := getMetricsRegistry(); reg != nil {
		eng.transport.SetMetrics(reg)
		eng.setMetrics(reg)
	}
	if eb := getEventBus(); eb != nil {
		eng.setEventSink(newInstanceEventSink(eb, name))
	}
	return &vrfISIS{
		name:  name,
		table: table,
		eng:   eng,
	}, nil
}

// defaultEngine returns the default network instance's engine and true, or
// (nil, false) when no default-instance IS-IS engine is configured.
func (rt *isisRuntime) defaultEngine() (*engine, bool) {
	rt.mu.Lock()
	v, ok := rt.instances[ni.DefaultName]
	rt.mu.Unlock()
	if !ok {
		return nil, false
	}
	return v.eng, true
}

// instance returns the vrfISIS for name (ni.DefaultName for default), or nil
// when absent.
func (rt *isisRuntime) instance(name string) *vrfISIS {
	if !isNamedInstanceName(name) {
		name = ni.DefaultName
	}
	rt.mu.Lock()
	v := rt.instances[name]
	rt.mu.Unlock()
	return v
}

// allInstances returns a snapshot of every live vrfISIS across all configured
// network instances, default first (when present) then named instances in
// sorted name order.
func (rt *isisRuntime) allInstances() []*vrfISIS {
	rt.mu.Lock()
	names := slices.Sorted(maps.Keys(rt.instances))
	out := make([]*vrfISIS, 0, len(names))
	if def, ok := rt.instances[ni.DefaultName]; ok {
		out = append(out, def)
	}
	for _, name := range names {
		if name == ni.DefaultName {
			continue
		}
		out = append(out, rt.instances[name])
	}
	rt.mu.Unlock()
	return out
}

// executeCommand dispatches all 9 IS-IS show/clear commands to the target
// network instance's vrfISIS (or across all instances for bare `show rib isis`).
// Querying a named instance that has no IS-IS block configured is refused with
// an opererr.Error naming the instance and exact configuration command, never
// falling back to the default engine.
func (rt *isisRuntime) executeCommand(instance sdk.CommandInstance, cmd string, pipes []sdk.PipeOperation) (string, any, error) {
	if cmd == cmdShowRIBProvider {
		return rt.showRIBProvider(instance, pipes)
	}
	if isNamedInstance(instance) {
		v := rt.instance(instance.Name)
		if v == nil {
			return rpc.StatusError, "", unconfiguredInstanceError(instance.Name)
		}
		return v.eng.executeCommand(cmd, pipes)
	}
	e, ok := rt.defaultEngine()
	if !ok {
		return rpc.StatusError, "", unconfiguredDefaultInstanceError()
	}
	return e.executeCommand(cmd, pipes)
}

// unconfiguredInstanceError refuses an operational command targeting a named
// network instance that has no `isis` block configured.
func unconfiguredInstanceError(name string) error {
	quoted := configtext.QuoteCommandWord(name)
	return opererr.New(
		"IS-IS is not configured in network instance "+name,
		"This network instance has no isis block configured, so IS-IS has no state or routes for it.",
		"set network instance "+quoted+" isis net 49.0001.0000.0000.0001.00",
	)
}

// unconfiguredDefaultInstanceError refuses an operational command targeting the
// default network instance when IS-IS is configured only inside named instances.
func unconfiguredDefaultInstanceError() error {
	return opererr.New(
		"IS-IS is not configured in the default network instance",
		"Only named network instances hold an isis block, so the default instance has no IS-IS state.",
		"ze show network instance",
	)
}

// allEngines returns a snapshot of every live engine across all configured
// network instances, ordered deterministically by instance name.
func (rt *isisRuntime) allEngines() []*engine {
	return rt.drainEnginesFor(nil)
}

// drainEnginesFor returns live engines filtered to instances when non-empty
// (for repeatable instance-scoped reload drains), or all live engines when
// empty (for whole-daemon shutdown/restart).
func (rt *isisRuntime) drainEnginesFor(instances []string) []*engine {
	var filter map[string]struct{}
	if len(instances) > 0 {
		filter = make(map[string]struct{}, len(instances))
		for _, inst := range instances {
			filter[inst] = struct{}{}
		}
	}
	rt.mu.Lock()
	names := slices.Sorted(maps.Keys(rt.instances))
	out := make([]*engine, 0, len(names))
	for _, name := range names {
		if filter != nil {
			if _, ok := filter[name]; !ok {
				continue
			}
		}
		out = append(out, rt.instances[name].eng)
	}
	rt.mu.Unlock()
	return out
}

// retireInstancesForTx closes every named network instance in names ahead of
// Zone 2 dataplane teardown, withdrawing vrffollow, unregistering
// redistribution consumers, closing L2 sockets, withdrawing Loc-RIB/sink routes,
// and deleting instance gauges while retaining the running config snapshot
// under txID for rollbackRetired.
func (rt *isisRuntime) retireInstancesForTx(txID string, names []string, cfgMu *sync.Mutex, active *runtimeConfig) {
	if len(names) == 0 {
		return
	}
	cfgMu.Lock()
	activeCopy := *active
	cfgMu.Unlock()

	snap := make(map[string]vrfRuntimeConfig, len(names))
	toClose := make([]*vrfISIS, 0, len(names))

	rt.mu.Lock()
	for _, name := range names {
		if !isNamedInstanceName(name) {
			continue
		}
		v, ok := rt.instances[name]
		if !ok {
			continue
		}
		delete(rt.instances, name)
		toClose = append(toClose, v)
		if instCfg, hasCfg := activeCopy.instances[name]; hasCfg {
			snap[name] = instCfg
		}
	}
	rt.mu.Unlock()

	rt.retiredMu.Lock()
	rt.retiredTxID = txID
	rt.retired = snap
	rt.retiredMu.Unlock()

	for _, v := range toClose {
		v.close()
	}
}

// rollbackRetired restores any network instances retired during txID after
// Zone 2 recreates their VRF devices and routing tables.
func (rt *isisRuntime) rollbackRetired(txID string) error {
	rt.retiredMu.Lock()
	if len(rt.retired) == 0 {
		rt.retiredMu.Unlock()
		return nil
	}
	if txID != "" && rt.retiredTxID != "" && rt.retiredTxID != txID {
		rt.retiredMu.Unlock()
		return nil
	}
	snap := rt.retired
	rt.retired = nil
	rt.retiredTxID = ""
	rt.retiredMu.Unlock()

	var errs []error
	for _, name := range slices.Sorted(maps.Keys(snap)) {
		instCfg := snap[name]
		rt.mu.Lock()
		existing := rt.instances[name]
		started := rt.started
		live := rt.activated
		if existing != nil && existing.table != instCfg.table {
			delete(rt.instances, name)
			rt.mu.Unlock()
			existing.close()
			existing = nil
		} else {
			rt.mu.Unlock()
		}

		if existing != nil {
			instCfg.export.installOn(existing.consumer())
			if live {
				if res := existing.eng.reconcile(instCfg.cfg); res.err != nil {
					errs = append(errs, res.err)
				}
				existing.rejudge(context.Background())
			} else {
				existing.eng.setConfig(instCfg.cfg)
			}
			continue
		}

		created, err := rt.newVRF(name, instCfg.table)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if started {
			created.startWiring(rt.plugin, instCfg.export, rt)
		}
		rt.mu.Lock()
		rt.instances[name] = created
		rt.mu.Unlock()

		created.eng.setConfig(instCfg.cfg)
		if live {
			if instCfg.cfg.Present() {
				if err := created.eng.openCircuits(); err != nil {
					errs = append(errs, fmt.Errorf("isis (%s): opening circuits: %w", name, err))
					continue
				}
			}
			created.setActive(true)
			created.rejudge(context.Background())
		}
	}
	return errors.Join(errs...)
}

// clearRetired drops any retained pre-teardown retire snapshot once txID commits.
func (rt *isisRuntime) clearRetired(txID string) {
	rt.retiredMu.Lock()
	if txID == "" || rt.retiredTxID == txID {
		rt.retired = nil
		rt.retiredTxID = ""
	}
	rt.retiredMu.Unlock()
}

// desiredInstances expands cfg into the map of desired per-instance targets.
// When includeIdleDefault is true and no named instances exist, an empty
// default entry is retained so Stage 2 configure with `{}` still initializes an
// idle default engine.
func desiredInstances(cfg runtimeConfig, includeIdleDefault bool) map[string]desiredVRF {
	desired := make(map[string]desiredVRF, len(cfg.instances)+1)
	if cfg.hasDefault {
		desired[ni.DefaultName] = desiredVRF{
			name:   ni.DefaultName,
			table:  ni.DefaultTableID,
			cfg:    cfg.cfg,
			export: cfg.export,
		}
	} else if includeIdleDefault && len(cfg.instances) == 0 {
		desired[ni.DefaultName] = desiredVRF{
			name:   ni.DefaultName,
			table:  ni.DefaultTableID,
			cfg:    cfg.cfg,
			export: cfg.export,
		}
	}
	for name := range cfg.instances {
		desired[name] = desiredVRF{
			name:   name,
			table:  cfg.instances[name].table,
			cfg:    cfg.instances[name].cfg,
			export: cfg.instances[name].export,
		}
	}
	return desired
}

// stageConfig applies next before OnRoutingActivate without opening any raw L2
// socket. Existing instances absent from next are closed cleanly.
func (rt *isisRuntime) stageConfig(next runtimeConfig) error {
	desired := desiredInstances(next, true)

	rt.mu.Lock()
	var toClose []*vrfISIS
	for name, existing := range rt.instances {
		want, keep := desired[name]
		if !keep {
			delete(rt.instances, name)
			toClose = append(toClose, existing)
			continue
		}
		if existing.table != want.table {
			delete(rt.instances, name)
			toClose = append(toClose, existing)
		}
	}
	started := rt.started
	rt.mu.Unlock()

	for _, v := range toClose {
		v.close()
	}

	for _, name := range slices.Sorted(maps.Keys(desired)) {
		want := desired[name]
		rt.mu.Lock()
		v := rt.instances[name]
		rt.mu.Unlock()

		if v == nil {
			created, err := rt.newVRF(name, want.table)
			if err != nil {
				return err
			}
			v = created
			rt.mu.Lock()
			rt.instances[name] = v
			rt.mu.Unlock()
		}
		v.eng.setConfig(want.cfg)
		if started {
			v.mu.Lock()
			wired := v.wired
			v.mu.Unlock()
			if wired {
				want.export.installOn(v.consumer())
			} else {
				v.startWiring(rt.plugin, want.export, rt)
			}
		}
	}
	return nil
}

// installLiveConfig reconciles every default and named vrfISIS entry to next
// after routing activation. Added instances are created, wired, and activated;
// removed instances are closed cleanly (including UnregisterConsumer and
// vrffollow withdrawal); changed instances reconcile incrementally.
func (rt *isisRuntime) installLiveConfig(next runtimeConfig) error {
	desired := desiredInstances(next, false)

	rt.mu.Lock()
	var toClose []*vrfISIS
	for name, existing := range rt.instances {
		want, keep := desired[name]
		if !keep {
			delete(rt.instances, name)
			toClose = append(toClose, existing)
			continue
		}
		if existing.table != want.table {
			delete(rt.instances, name)
			toClose = append(toClose, existing)
		}
	}
	rt.mu.Unlock()

	for _, v := range toClose {
		v.close()
	}

	var applyErr error
	for _, name := range slices.Sorted(maps.Keys(desired)) {
		want := desired[name]
		rt.mu.Lock()
		v := rt.instances[name]
		rt.mu.Unlock()

		isNew := v == nil
		if isNew {
			created, err := rt.newVRF(name, want.table)
			if err != nil {
				applyErr = errors.Join(applyErr, err)
				continue
			}
			v = created
			v.startWiring(rt.plugin, want.export, rt)
			rt.mu.Lock()
			rt.instances[name] = v
			rt.mu.Unlock()
		} else {
			want.export.installOn(v.consumer())
		}
		if res := v.eng.reconcile(want.cfg); res.err != nil {
			applyErr = errors.Join(applyErr, res.err)
		}
		if isNew {
			v.setActive(true)
		}
	}
	return applyErr
}

// applyConfig is the ConfigTx installer for multi-VRF IS-IS. Before
// OnRoutingActivate it stages configs without opening raw sockets. After
// activation it reconciles all instances atomically with self-undo on failure
// (wrapping sdk.ErrRunningConfigLost if undo also fails) and rejudges every
// consumer's offered routes against its new export chain.
func (rt *isisRuntime) applyConfig(next, previous runtimeConfig) error {
	rt.mu.Lock()
	live := rt.activated
	rt.mu.Unlock()

	if !live {
		return rt.stageConfig(next)
	}

	if err := rt.installLiveConfig(next); err != nil {
		undoErr := rt.installLiveConfig(previous)
		rt.rejudgeAll(context.Background())
		if undoErr != nil {
			return runningConfigLost(err, undoErr)
		}
		return err
	}
	rt.rejudgeAll(context.Background())
	return nil
}

// rejudgeAll re-evaluates redistributed routes across every active instance's
// consumer against its current export chain.
func (rt *isisRuntime) rejudgeAll(ctx context.Context) {
	rt.mu.Lock()
	list := make([]*vrfISIS, 0, len(rt.instances))
	for _, v := range rt.instances {
		list = append(list, v)
	}
	rt.mu.Unlock()
	for _, v := range list {
		v.rejudge(ctx)
	}
}

// startAll runs OnStarted wiring for every staged network instance (or creates
// an idle default instance if Stage 2 delivered no root at all).
func (rt *isisRuntime) startAll(cfg runtimeConfig) error {
	rt.mu.Lock()
	rt.started = true
	empty := len(rt.instances) == 0
	rt.mu.Unlock()

	if empty {
		if err := rt.stageConfig(cfg); err != nil {
			return err
		}
	}

	desired := desiredInstances(cfg, true)
	rt.mu.Lock()
	names := slices.Sorted(maps.Keys(rt.instances))
	list := make([]*vrfISIS, 0, len(names))
	for _, name := range names {
		list = append(list, rt.instances[name])
	}
	rt.mu.Unlock()

	for _, v := range list {
		v.startWiring(rt.plugin, desired[v.name].export, rt)
	}
	return nil
}

// activateAll runs OnRoutingActivate across all staged network instances in
// deterministic order, opening raw circuits and publishing initial LSPs (and
// default-only locator-origin snapshots).
func (rt *isisRuntime) activateAll(cfg runtimeConfig) error {
	log := logger()
	desired := desiredInstances(cfg, true)

	rt.mu.Lock()
	rt.activated = true
	names := slices.Sorted(maps.Keys(rt.instances))
	list := make([]*vrfISIS, 0, len(names))
	for _, name := range names {
		list = append(list, rt.instances[name])
	}
	rt.mu.Unlock()

	for _, v := range list {
		want := desired[v.name]
		if !want.cfg.Present() {
			v.setActive(true)
			log.Warn("isis: no net configured, engine idle",
				"code", codeNETMissing, "instance", v.name, "fix", "ze doctor")
			if !v.isNamed() {
				v.eng.publishLocatorOrigin()
			}
			continue
		}
		v.eng.setConfig(want.cfg)
		if err := v.eng.openCircuits(); err != nil {
			if v.isNamed() {
				return fmt.Errorf("isis (%s): opening circuits: %w", v.name, err)
			}
			return fmt.Errorf("isis: opening circuits: %w", err)
		}
		v.setActive(true)
		if !v.isNamed() {
			v.eng.publishLocatorOrigin()
		}
		log.Info("isis: engine started",
			"instance", v.name,
			"system-id", want.cfg.SystemID.String(),
			"level", want.cfg.Level.String(),
			"circuits", v.eng.transport.OpenCircuitCount())
	}
	return nil
}

// registerFollow registers a named vrfISIS on the shared vrffollow.Follower,
// lazily starting the follower worker on the first named instance so default-
// only IS-IS runs zero extra goroutines.
func (rt *isisRuntime) registerFollow(v *vrfISIS) func() {
	rt.followerMu.Lock()
	if rt.follower == nil {
		f := vrffollow.NewFollower(vrffollow.FollowerInputs{
			Bus:    getEventBus(),
			Clock:  rt.clock,
			Links:  rt.links,
			Looked: rt.onFollowLooked,
			Unread: rt.onFollowUnread,
		})
		rt.follower = f
		rt.stopFollower = f.Start()
	}
	f := rt.follower
	rt.followerMu.Unlock()
	return f.Register(v.name, v.onVRFDevice)
}

// triggerFollowLook triggers an immediate vrffollow look when a follower is
// running. Used by tests to drive deterministic device-index checks.
func (rt *isisRuntime) triggerFollowLook() {
	rt.followerMu.Lock()
	f := rt.follower
	rt.followerMu.Unlock()
	if f != nil {
		f.Look()
	}
}

func (rt *isisRuntime) onFollowLooked(err error) {
	rt.followerMu.Lock()
	if err == nil {
		rt.lastLookErr = ""
		rt.followerMu.Unlock()
		return
	}
	text := err.Error()
	same := text == rt.lastLookErr
	rt.lastLookErr = text
	rt.followerMu.Unlock()
	if !same {
		raiseErr := issueQueue.Load().RaiseError(diagnostic.CodeDoctorInternalDefect, "isis-vrf-follower-look",
			"IS-IS could not inspect kernel VRF devices: "+text, "ze show doctor",
			internalDefectRaiseFailed(logger(), "isis-vrf-follower-look", "ze show doctor"))
		logger().Warn("isis: VRF device follower look failed",
			"code", diagnostic.CodeDoctorInternalDefect, "error", err, "fix", "ze show doctor",
			issuequeue.Outcome(raiseErr))
	}
}

func (rt *isisRuntime) onFollowUnread(err error) {
	raiseErr := issueQueue.Load().RaiseError(diagnostic.CodeDoctorInternalDefect, "isis-vrf-follower-unread",
		"IS-IS could not read a link event and checked all VRF devices: "+err.Error(), "ze show doctor",
		internalDefectRaiseFailed(logger(), "isis-vrf-follower-unread", "ze show doctor"))
	logger().Warn("isis: VRF device follower could not read link event; checking all instances",
		"code", diagnostic.CodeDoctorInternalDefect, "error", err, "fix", "ze show doctor",
		issuequeue.Outcome(raiseErr))
}

// stopVRFFollower stops the shared vrffollow worker and waits for it to exit.
func (rt *isisRuntime) stopVRFFollower() {
	rt.followerMu.Lock()
	stop := rt.stopFollower
	rt.stopFollower = nil
	rt.follower = nil
	rt.followerMu.Unlock()
	if stop != nil {
		stop()
	}
}

// shutdownAll stops the vrffollow worker and shuts down every network instance
// cleanly, unregistering all redistribution consumers and replay subscriptions.
func (rt *isisRuntime) shutdownAll() {
	rt.stopVRFFollower()

	rt.mu.Lock()
	list := make([]*vrfISIS, 0, len(rt.instances))
	for name, v := range rt.instances {
		list = append(list, v)
		delete(rt.instances, name)
	}
	rt.mu.Unlock()

	for _, v := range list {
		v.close()
	}
}
