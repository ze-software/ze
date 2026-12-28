// Design: docs/architecture/ospf/ospf-4-component-config.md -- multi-VRF OSPF engine container
// Related: register.go -- SDK lifecycle hooks driving ospfRuntime
// Related: multi_instance.go -- per-VRF RFC 6549 OSPFv2 instanceManager
// Related: register_multiaf.go -- per-VRF RFC 5838 OSPFv3 v6EngineSet
// Related: config_transaction.go -- multi-instance ospfTransactionConfig
// Related: drain.go -- concurrent multi-VRF stop/restart drain

package ospf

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
	"github.com/ze-software/ze/internal/core/metrics"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/vrffollow"
	ospfredistribute "github.com/ze-software/ze/internal/plugins/ospf/redistribute"
	"github.com/ze-software/ze/internal/plugins/ospf/transport"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// ospfRuntimeOptions customizes runOSPFEngineWithOptions for tests without
// adding package-level mutable hooks. Zero values take production defaults.
type ospfRuntimeOptions struct {
	onRuntime func(*ospfRuntime)
	vrfLinks  func() (map[string]int, error)
	vrfClock  clock.Clock
}

// desiredOSPFVRF is the target configuration of one network instance derived
// from a parsed ospfTransactionConfig.
type desiredOSPFVRF struct {
	name   string
	table  uint32
	cfg    ospfConfig
	export exportChainConfig
}

// vrfOSPF owns one network instance's OSPFv2 instanceManager (RFC 6549) and
// OSPFv3 v6EngineSet (RFC 5838) together with its per-table redistribution
// consumer (carrying its isolated exportChain) and producer replay handle.
type vrfOSPF struct {
	name      string
	table     uint32
	base      *engine
	instances *instanceManager
	v6set     *v6EngineSet

	mu                sync.Mutex
	wired             bool
	redistConsumer    *ospfredistribute.Consumer
	redistSource      *ospfredistribute.Source
	redistReplayUnsub func()

	vrfFollowMu       sync.Mutex
	vrfFollowWithdraw func()
	vrfFollowRetired  bool
	vrfIndexKnown     bool
	vrfIndex          int
	vrfReopenPending  bool
}

// isNamed reports whether v serves a named network instance rather than the
// default instance.
func (v *vrfOSPF) isNamed() bool {
	return isNamedInstanceName(v.name)
}

// consumer returns the redistribution consumer registered for v, or nil before
// startWiring or after shutdown/retire.
func (v *vrfOSPF) consumer() *ospfredistribute.Consumer {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.redistConsumer
}

// startWiring binds v's per-table redistribution consumer (installing exportCfg
// before ReregisterConsumer so any immediate observer replay uses the configured
// chain), wires v's per-table redistribution producer Source, and starts v's
// per-table default-route Loc-RIB watcher.
func (v *vrfOSPF) startWiring(exportCfg exportChainConfig) {
	consumer := ospfredistribute.NewConsumer(v.base)
	consumer.SetNetworkInstance(metricInstanceLabel(v.name))
	// IPv6 redistributed routes originate OSPFv3 AS-External-LSAs through the default
	// IPv6-unicast engine; IPv4 routes divert to the IPv4-over-OSPFv3 engine ONLY when
	// that AF is actually running (RFC 5838 §2.7, AC-13). The injectors resolve the live
	// engine from v.v6set, and the IPv4-over-v3 injector reports itself inactive when its
	// AF engine is absent, so injectorFor falls back to the OSPFv2 engine and IPv4
	// redistribution still originates a Type 5.
	consumer.SetV6Injector(v6InjectorAF{set: v.v6set, af: afIPv6Unicast})
	consumer.SetV4OverV3Injector(v6InjectorAF{set: v.v6set, af: afIPv4Unicast})
	if reg := getMetricsRegistry(); reg != nil {
		consumer.SetMetrics(reg)
	}
	exportCfg.installOn(consumer)
	if replaced := configredist.ReregisterConsumer(v.table, consumer); replaced {
		logger().Info("ospf: rewired redistribution consumer for engine instance",
			"instance", v.name, "table", v.table)
	}

	source := ospfredistribute.NewSourceForTable(getEventBus(), v.table)
	v.base.wireRedistProducer(source)
	// The Source answers the orchestrator's ReplayRequest with its current
	// route set tagged with v.table, so a reload, a rollback or a late-joining
	// peer gets this VRF's SPF routes without waiting for the next SPF delta.
	unsub := source.SubscribeReplay()

	v.mu.Lock()
	prevUnsub := v.redistReplayUnsub
	v.redistConsumer = consumer
	v.redistSource = source
	v.redistReplayUnsub = unsub
	v.wired = true
	v.mu.Unlock()

	if prevUnsub != nil {
		prevUnsub()
	}

	// Watch this instance's Loc-RIB default route so a conditional
	// `default-information originate` reacts live when a non-OSPF default
	// appears or disappears in v.table alone.
	v.base.watchDefaultRoute()
}

// rejudge re-evaluates all routes offered to v's redistribution consumer
// against its currently installed export chain.
func (v *vrfOSPF) rejudge(ctx context.Context) {
	c := v.consumer()
	if c == nil {
		return
	}
	c.Rejudge(ctx)
}

// applyEngines reconciles v's OSPFv2 instances and OSPFv3 address families live.
func (v *vrfOSPF) applyEngines(cfg ospfConfig) error {
	if err := v.instances.reconcile(cfg); err != nil {
		return err
	}
	return v.v6set.apply(cfg.v6Families(), cfg.multiAF())
}

// detachRedistribution unregisters v's redistribution consumer (only if still the
// registered instance for v.table), detaches its producer Source, and drops its
// replay subscription.
func (v *vrfOSPF) detachRedistribution() {
	v.mu.Lock()
	v.wired = false
	consumer := v.redistConsumer
	v.redistConsumer = nil
	v.redistSource = nil
	unsub := v.redistReplayUnsub
	v.redistReplayUnsub = nil
	v.mu.Unlock()

	if v.base != nil {
		v.base.wireRedistProducer(nil)
	}
	if consumer != nil {
		configredist.UnregisterConsumer(v.table, consumer)
	}
	if unsub != nil {
		unsub()
	}
}

// retire closes v when a config reload or rollback removes this network instance
// (or replaces its routing table): withdraws from vrffollow, unregisters its
// redistribution consumer, drops its replay subscription, and retires every
// OSPFv2 and OSPFv3 engine so routes are withdrawn from v.table's Loc-RIB or
// forked sink and sink contexts are closed cleanly.
func (v *vrfOSPF) retire() {
	v.detachFollower()
	v.detachRedistribution()
	if v.instances != nil {
		v.instances.retireAll()
	}
	if v.v6set != nil {
		v.v6set.retireAll()
	}
}

// shutdown closes v on plugin process exit, preserving graceful-restart FIB
// retention across a planned daemon restart.
func (v *vrfOSPF) shutdown() {
	v.detachFollower()
	v.detachRedistribution()
	if v.instances != nil {
		v.instances.shutdownAll()
	}
	if v.v6set != nil {
		v.v6set.shutdownAll()
	}
}

// attachFollower records withdraw for v's vrffollow registration. If v was
// already retired or already registered, it immediately withdraws the extra
// handle without leaking it.
func (v *vrfOSPF) attachFollower(withdraw func()) {
	if withdraw == nil {
		return
	}
	v.vrfFollowMu.Lock()
	if v.vrfFollowRetired {
		v.vrfFollowMu.Unlock()
		withdraw()
		return
	}
	if v.vrfFollowWithdraw != nil {
		v.vrfFollowMu.Unlock()
		withdraw()
		return
	}
	v.vrfFollowWithdraw = withdraw
	v.vrfFollowMu.Unlock()
}

// detachFollower marks v retired for vrffollow callbacks (blocking until any
// in-flight onVRFDevice call completes) and unregisters v from the follower.
func (v *vrfOSPF) detachFollower() {
	v.vrfFollowMu.Lock()
	v.vrfFollowRetired = true
	withdraw := v.vrfFollowWithdraw
	v.vrfFollowWithdraw = nil
	v.vrfFollowMu.Unlock()
	if withdraw != nil {
		withdraw()
	}
}

// onVRFDevice reacts to vrffollow observations of v's named VRF device ifindex
// (0 when the device does not exist). When the device disappears, active OSPFv2
// and OSPFv3 sockets close cleanly. When the device appears with a new ifindex,
// any stale sockets from the prior index close and all enabled OSPFv2 and
// OSPFv3 interfaces reopen (retrying via vrffollow backoff on transient errors)
// without disturbing default or any other VRF (spec-vrf-4f AC-6 / parent AC-10).
func (v *vrfOSPF) onVRFDevice(index int) error {
	v.vrfFollowMu.Lock()
	defer v.vrfFollowMu.Unlock()
	if v.vrfFollowRetired {
		return nil
	}
	if index == 0 {
		if !v.vrfIndexKnown || v.vrfIndex != 0 {
			v.vrfIndexKnown = true
			v.vrfIndex = 0
			v.vrfReopenPending = false
			if err := v.closeOpenInterfaces(); err != nil {
				logger().Warn("ospf: close transports after VRF device disappeared",
					"code", diagnostic.CodeDoctorInternalDefect, "instance", v.name, "error", err)
			}
		}
		return nil
	}
	if !v.vrfIndexKnown {
		v.vrfIndexKnown = true
		v.vrfIndex = index
		if err := v.openPendingInterfaces(); err != nil {
			v.vrfReopenPending = true
			return err
		}
		return nil
	}
	changed := v.vrfIndex != index
	if changed {
		if err := v.closeOpenInterfaces(); err != nil {
			logger().Warn("ospf: close transports before VRF device reopen",
				"code", diagnostic.CodeDoctorInternalDefect, "instance", v.name, "old-index", v.vrfIndex, "index", index, "error", err)
		}
		v.vrfIndex = index
		v.vrfReopenPending = true
	}
	if !v.vrfReopenPending {
		return nil
	}
	if err := v.openPendingInterfaces(); err != nil {
		return err
	}
	v.vrfReopenPending = false
	logger().Info("ospf: reopened transports on VRF device", "instance", v.name, "index", index)
	return nil
}

// closeOpenInterfaces closes every open OSPFv2 and OSPFv3 interface socket
// owned by v while keeping interfaces enabled for reopening.
func (v *vrfOSPF) closeOpenInterfaces() error {
	var errs []error
	if v.instances != nil {
		for _, id := range v.instances.sortedIDs() {
			if eng, ok := v.instances.engineFor(id); ok && eng.transport != nil {
				if err := eng.transport.CloseOpenInterfaces(); err != nil {
					errs = append(errs, err)
				}
			}
		}
	}
	if v.v6set != nil {
		for _, af := range v.v6set.runningAFs() {
			if eng, ok := v.v6set.engineFor(af); ok && eng.transport != nil {
				if err := eng.transport.CloseOpenInterfaces(); err != nil {
					errs = append(errs, err)
				}
			}
		}
	}
	return errors.Join(errs...)
}

// openPendingInterfaces opens every enabled-but-closed OSPFv2 and OSPFv3
// interface owned by v, returning joined errors so vrffollow retries with
// backoff.
func (v *vrfOSPF) openPendingInterfaces() error {
	var errs []error
	if v.instances != nil {
		for _, id := range v.instances.sortedIDs() {
			if eng, ok := v.instances.engineFor(id); ok && eng.transport != nil {
				if err := eng.transport.OpenPendingInterfaces(); err != nil {
					errs = append(errs, err)
				}
			}
		}
	}
	if v.v6set != nil {
		for _, af := range v.v6set.runningAFs() {
			if eng, ok := v.v6set.engineFor(af); ok && eng.transport != nil {
				if err := eng.transport.OpenPendingInterfaces(); err != nil {
					errs = append(errs, err)
				}
			}
		}
	}
	return errors.Join(errs...)
}

// ospfRuntime owns every configured network instance's vrfOSPF container inside
// the single `ospf` plugin process (Option B2), together with one process-wide
// RFC 7474 bootCounter and a lazy vrffollow.Follower shared across named VRFs.
type ospfRuntime struct {
	plugin      *sdk.Plugin
	bootCounter *bootCounter
	vrfLinks    func() (map[string]int, error)
	vrfClock    clock.Clock

	mu        sync.Mutex
	instances map[string]*vrfOSPF
	started   bool
	activated bool

	followerMu      sync.Mutex
	follower        *vrffollow.Follower
	followerStop    func()
	followerStopped bool
	lastLookErr     string

	retiredMu   sync.Mutex
	retiredTxID string
	retired     map[string]ospfInstanceTxConfig
}

// newOSPFRuntimeWithOptions constructs an empty multi-VRF OSPF runtime
// container honoring optional test hooks in opts.
func newOSPFRuntimeWithOptions(p *sdk.Plugin, opts ospfRuntimeOptions) *ospfRuntime {
	links := opts.vrfLinks
	if links == nil {
		links = vrffollow.LinkIndexes
	}
	clk := opts.vrfClock
	if clk == nil {
		clk = clock.RealClock{}
	}
	return &ospfRuntime{
		plugin:      p,
		bootCounter: newSharedBootCounter(p),
		vrfLinks:    links,
		vrfClock:    clk,
		instances:   make(map[string]*vrfOSPF),
	}
}

// wireV4Engine constructs one OSPFv2 engine bound to (instance, table) over a
// fresh raw transport, wiring default-only opaque/SR consumers, metrics, and
// the event bus.
func (rt *ospfRuntime) wireV4Engine(instance string, table uint32) (*engine, error) {
	e, err := newEngineForInstance(transport.New(transport.NewBackend()), v4Codec{}, afIPv4Unicast, instance, table)
	if err != nil {
		return nil, err
	}
	e.state = rt.plugin
	if rt.bootCounter != nil {
		e.bootCounter.stop()
		e.bootCounter = rt.bootCounter
	}
	log := logger()
	// Register the RFC 3623 Grace-LSA opaque consumer (Opaque type 3, link scope)
	// for EVERY network instance (default and named VRFs). The consumer is
	// engine-independent ((*engine).graceOnReceive, opaqueInstanceAll), so
	// ErrOpaqueTypeRegistered on subsequent engines is expected.
	if err := registerGraceConsumer(e); err != nil && !errors.Is(err, ErrOpaqueTypeRegistered) {
		log.Warn("ospf: Graceful Restart opaque consumer registration", "code", diagnostic.CodeDoctorInternalDefect, "error", err)
	}
	if !isNamedInstanceName(instance) {
		// Register the RFC 3630 / RFC 5392 TE opaque consumers (Opaque type 1 + 6) for
		// default-instance OSPFv2 engines (spec-ospf-ext-2, default only per P-11).
		if err := registerTEConsumer(e); err != nil && !errors.Is(err, ErrOpaqueTypeRegistered) {
			log.Warn("ospf: TE opaque consumer registration", "code", diagnostic.CodeDoctorInternalDefect, "error", err)
		}
		// Register the RFC 7770 Router Information opaque consumer (Opaque type 4) for
		// default-instance OSPFv2 engines (spec-ospf-ext-3, default only per P-11).
		if err := registerRIConsumer(e); err != nil && !errors.Is(err, ErrOpaqueTypeRegistered) {
			log.Warn("ospf: Router Information opaque consumer registration", "code", diagnostic.CodeDoctorInternalDefect, "error", err)
		}
		// Register the RFC 7684 Extended Prefix (Opaque type 7) and Extended Link (Opaque type
		// 8) opaque consumers for default-instance OSPFv2 engines (spec-ospf-ext-4, P-11).
		if err := registerExtConsumers(e); err != nil && !errors.Is(err, ErrOpaqueTypeRegistered) {
			log.Warn("ospf: Extended Prefix/Link opaque consumer registration", "code", diagnostic.CodeDoctorInternalDefect, "error", err)
		}
		// Register the RFC 8665 Segment Routing TLV builders into the RI (Opaque type
		// 4) and Extended Prefix/Link (Opaque types 7/8) carriers (spec-ospf-ext-5).
		// Default instance only (P-11).
		if err := registerSRConsumer(e); err != nil && !errors.Is(err, ErrOpaqueTypeRegistered) {
			log.Warn("ospf: Segment Routing TLV registration", "code", diagnostic.CodeDoctorInternalDefect, "error", err)
		}
	}
	if reg := getMetricsRegistry(); reg != nil {
		e.transport.SetMetrics(reg)
		e.setMetrics(reg)
		e.setBFDMetrics(reg)
		if !isNamedInstanceName(instance) {
			// spec-ospf-ext-5: the ze_ospf_sr_* series are process-global (af-labeled),
			// registered once across all engine instances.
			setSRMetrics(reg)
			// spec-ospf-ext-14: the six ze_ospf_debug_* / ze_ospfv3_debug_* series are
			// process-global, registered once (NOT via setMetrics: the v6 series would trip
			// the ze_ospf_-only naming guard on setMetrics/setBFDMetrics).
			setDebugMetrics(reg)
		}
	}
	if eb := getEventBus(); eb != nil {
		e.setEventSink(newEventSink(eb))
	}
	return e, nil
}

// newVRF builds a fresh vrfOSPF for (name, table) with its own RFC 6549
// instanceManager and RFC 5838 v6EngineSet. Named instances get a nil IPsec
// dataplane on v6EngineSet so removeLeftovers() never runs against kernel XFRM.
func (rt *ospfRuntime) newVRF(name string, table uint32) (*vrfOSPF, error) {
	named := isNamedInstanceName(name)
	if !named {
		name = ni.DefaultName
		table = ni.DefaultTableID
	} else if err := ni.ValidateTableID(name, table); err != nil {
		return nil, err
	}

	base, err := rt.wireV4Engine(name, table)
	if err != nil {
		return nil, err
	}

	var mInstances metrics.GaugeVec
	if reg := getMetricsRegistry(); reg != nil {
		mInstances = reg.GaugeVec("ze_ospf_instances", "Number of configured OSPFv2 instances (RFC 6549), one full engine each.", []string{labelNetworkInstance})
	}
	instMgr := newInstanceManager(base, func(uint8) *engine {
		e, err := rt.wireV4Engine(name, table)
		if err != nil {
			panic("BUG: ospf: validated table rejected for child instance: " + err.Error())
		}
		return e
	}, mInstances)

	v6set, err := newV6EngineSetForInstance(name, table)
	if err != nil {
		instMgr.shutdownAll()
		return nil, err
	}
	v6set.state = rt.plugin

	return &vrfOSPF{
		name:      name,
		table:     table,
		base:      base,
		instances: instMgr,
		v6set:     v6set,
	}, nil
}

// defaultRuntime returns the default instance's (base, instanceManager, v6set),
// or (nil, nil, nil) when no default-instance OSPF runtime exists.
func (rt *ospfRuntime) defaultRuntime() (*engine, *instanceManager, *v6EngineSet) {
	rt.mu.Lock()
	v := rt.instances[ni.DefaultName]
	rt.mu.Unlock()
	if v == nil {
		return nil, nil, nil
	}
	return v.base, v.instances, v.v6set
}

// instance returns the vrfOSPF for name (ni.DefaultName for default), or nil
// when absent.
func (rt *ospfRuntime) instance(name string) *vrfOSPF {
	if !isNamedInstanceName(name) {
		name = ni.DefaultName
	}
	rt.mu.Lock()
	v := rt.instances[name]
	rt.mu.Unlock()
	return v
}

// desiredOSPFVRFs expands cfg into the map of desired per-instance targets.
// When no named instances exist and either default was explicitly delivered
// (including removal `{}`) or includeIdleDefault is true, an idle default entry
// is kept so Stage 2 `{}` and default-root removal preserve idle Instance 0.
// When only named instances are configured and no top-level `ospf` block is
// present, no default entry is created.
func desiredOSPFVRFs(cfg *ospfTransactionConfig, includeIdleDefault bool) map[string]desiredOSPFVRF {
	desired := make(map[string]desiredOSPFVRF, len(cfg.instances)+1)
	if cfg.cfg.Present() {
		desired[ni.DefaultName] = desiredOSPFVRF{
			name:   ni.DefaultName,
			table:  ni.DefaultTableID,
			cfg:    cfg.cfg,
			export: cfg.export,
		}
	} else if len(cfg.instances) == 0 && (cfg.hasDefault || includeIdleDefault) {
		desired[ni.DefaultName] = desiredOSPFVRF{
			name:   ni.DefaultName,
			table:  ni.DefaultTableID,
			cfg:    cfg.cfg,
			export: cfg.export,
		}
	}
	for name := range cfg.instances {
		inst := cfg.instances[name]
		desired[name] = desiredOSPFVRF{
			name:   name,
			table:  inst.table,
			cfg:    inst.cfg,
			export: inst.export,
		}
	}
	return desired
}

// stageConfig applies next before OnRoutingActivate without opening any raw
// sockets. Existing instances absent from next (or with a changed table ID)
// are retired cleanly.
func (rt *ospfRuntime) stageConfig(next *ospfTransactionConfig) error {
	desired := desiredOSPFVRFs(next, true)

	rt.mu.Lock()
	var toRetire []*vrfOSPF
	for name, existing := range rt.instances {
		want, keep := desired[name]
		if !keep {
			delete(rt.instances, name)
			toRetire = append(toRetire, existing)
			continue
		}
		if existing.table != want.table {
			delete(rt.instances, name)
			toRetire = append(toRetire, existing)
		}
	}
	started := rt.started
	rt.mu.Unlock()

	for _, v := range toRetire {
		v.retire()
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
		v.instances.setConfig(want.cfg)
		v.v6set.configure(want.cfg.v6Families(), want.cfg.multiAF())
		if started {
			v.mu.Lock()
			wired := v.wired
			v.mu.Unlock()
			if wired {
				want.export.installOn(v.consumer())
			} else {
				v.startWiring(want.export)
			}
		}
	}
	return nil
}

// installLiveConfig reconciles every default and named vrfOSPF entry to next
// after routing activation. Removed instances (or instances whose table ID
// changed) are retired cleanly (unregistering consumers and withdrawing routes);
// new instances are created, wired, and started; existing instances install
// their export chain, rejudge offered routes, and reconcile their engines.
func (rt *ospfRuntime) installLiveConfig(next *ospfTransactionConfig) error {
	desired := desiredOSPFVRFs(next, false)

	rt.mu.Lock()
	var toRetire []*vrfOSPF
	for name, existing := range rt.instances {
		want, keep := desired[name]
		if !keep {
			delete(rt.instances, name)
			toRetire = append(toRetire, existing)
			continue
		}
		if existing.table != want.table {
			delete(rt.instances, name)
			toRetire = append(toRetire, existing)
		}
	}
	rt.mu.Unlock()

	for _, v := range toRetire {
		v.retire()
	}

	var errs []error
	for _, name := range slices.Sorted(maps.Keys(desired)) {
		want := desired[name]
		rt.mu.Lock()
		v := rt.instances[name]
		rt.mu.Unlock()

		if v == nil {
			created, err := rt.newVRF(name, want.table)
			if err != nil {
				errs = append(errs, err)
				continue
			}
			created.startWiring(want.export)
			rt.mu.Lock()
			rt.instances[name] = created
			rt.mu.Unlock()

			if err := rt.activateVRF(created, want.cfg); err != nil {
				errs = append(errs, err)
				continue
			}
			created.rejudge(context.Background())
			continue
		}

		want.export.installOn(v.consumer())
		// Offered routes must be judged under the same config as the engines,
		// including both a rollback and the self-undo of a failed install.
		v.rejudge(context.Background())
		if err := v.applyEngines(want.cfg); err != nil {
			errs = append(errs, err)
		}
	}
	if len(errs) == 0 {
		return nil
	}
	if len(errs) == 1 {
		return errs[0]
	}
	return errors.Join(errs...)
}

// applyConfig is the ConfigTx installer for multi-VRF OSPF. Before
// OnRoutingActivate it stages configs without opening raw sockets. After
// activation it reconciles all instances atomically with self-undo on failure
// (wrapping sdk.ErrRunningConfigLost if undo also fails).
func (rt *ospfRuntime) applyConfig(cfgMu *sync.Mutex, active, next *ospfTransactionConfig) error {
	cfgMu.Lock()
	previous := *active
	*active = *next
	cfgMu.Unlock()

	rt.mu.Lock()
	live := rt.activated
	rt.mu.Unlock()

	installSegmentRouting(&previous, next)
	if !live {
		if err := rt.stageConfig(next); err != nil {
			cfgMu.Lock()
			*active = previous
			cfgMu.Unlock()
			installSegmentRouting(next, &previous)
			_ = rt.stageConfig(&previous) //nolint:errcheck // best-effort staging restore before returning parse/stage error
			return err
		}
		return nil
	}

	applyErr := rt.installLiveConfig(next)
	if applyErr == nil {
		return nil
	}

	// A failing apply MUST undo its own partial work before it answers:
	// the transaction's rollback does not reach a plugin whose own apply
	// failed (pkg/plugin/sdk/config_tx_gate.go). Put the running config,
	// its export chains, Segment Routing, and every VRF's engines back.
	cfgMu.Lock()
	*active = previous
	cfgMu.Unlock()
	installSegmentRouting(next, &previous)
	if undoErr := rt.installLiveConfig(&previous); undoErr != nil {
		// The engines could not be put back either: say so, which opens
		// the rollback gate so OnConfigRollback tries again, and answers
		// the error that restarts the plugin when that fails too.
		return runningEnginesLost(applyErr, undoErr)
	}
	return applyErr
}

// startAll runs Stage 3 OnStarted initialization and redistribution/watcher
// wiring across every staged network instance (creating an idle default entry
// when Stage 2 delivered no config root at all).
func (rt *ospfRuntime) startAll(cfg *ospfTransactionConfig) error {
	rt.mu.Lock()
	rt.started = true
	empty := len(rt.instances) == 0
	rt.mu.Unlock()

	if empty {
		if err := rt.stageConfig(cfg); err != nil {
			return err
		}
	}

	desired := desiredOSPFVRFs(cfg, true)
	for _, v := range rt.sortedInstances() {
		want := desired[v.name]
		if want.cfg.Present() {
			// The base engine runs Instance 0 only, so it asks for what those interfaces need.
			if err := v.base.initializeState(want.cfg.forInstance(0)); err != nil {
				return err
			}
		}
		v.startWiring(want.export)
	}
	return nil
}

// activateAll runs Stage 4 OnRoutingActivate across all staged network
// instances in deterministic order, opening raw sockets and neighbor state
// machines for OSPFv2 and OSPFv3.
func (rt *ospfRuntime) activateAll(cfg *ospfTransactionConfig) error {
	rt.mu.Lock()
	rt.activated = true
	rt.mu.Unlock()

	desired := desiredOSPFVRFs(cfg, true)
	for _, v := range rt.sortedInstances() {
		want := desired[v.name]
		if err := rt.activateVRF(v, want.cfg); err != nil {
			return err
		}
		v.rejudge(context.Background())
	}
	return nil
}

// activateVRF starts v's OSPFv2 instanceManager and OSPFv3 v6EngineSet for cfg.
func (rt *ospfRuntime) activateVRF(v *vrfOSPF, cfg ospfConfig) error {
	log := logger()
	if !cfg.Present() {
		// Config-apply remains a live startup path even when this handshake
		// had no OSPF configuration. The base subscription sees no enrolled
		// interfaces until reconcile has initialized its durable state.
		v.instances.mu.Lock()
		v.instances.started = true
		v.instances.mu.Unlock()
		v.v6set.mu.Lock()
		v.v6set.started = true
		v.v6set.mu.Unlock()
		v.base.subscribeIfaceEvents(getEventBus())
		log.Warn("ospf: no config present, engine idle",
			"code", codeOSPFRouterIDMissing, "instance", v.name, "fix", "ze doctor")
		return nil
	}
	// Stand up the base (Instance 0) engine and one engine per configured non-zero
	// Instance ID (RFC 6549), each subscribing to interface events and opening its own
	// transport. The base engine keeps the redistribution consumer and default-route
	// watcher wired in OnStarted.
	if err := v.instances.start(cfg); err != nil {
		return err
	}
	log.Info("ospf: engine started",
		"instance", v.name,
		"router-id", cfg.RouterID.String(),
		"interfaces", v.base.transport.OpenInterfaceCount())
	// Bring up every configured OSPFv3 address family (RFC 5838): one engine per AF.
	if err := v.v6set.start(cfg.v6Families(), cfg.multiAF()); err != nil {
		return fmt.Errorf("ospf: opening ipv6 interfaces: %w", err)
	}
	if v.isNamed() {
		v.attachFollower(rt.registerFollow(v))
	}
	return nil
}

// registerFollow registers a named vrfOSPF on the shared vrffollow.Follower,
// lazily starting the follower worker on the first named instance so default-
// only OSPF runs zero extra goroutines.
func (rt *ospfRuntime) registerFollow(v *vrfOSPF) func() {
	rt.followerMu.Lock()
	if rt.followerStopped {
		rt.followerMu.Unlock()
		return nil
	}
	if rt.follower == nil {
		f := vrffollow.NewFollower(vrffollow.FollowerInputs{
			Bus:    getEventBus(),
			Clock:  rt.vrfClock,
			Links:  rt.vrfLinks,
			Looked: rt.onFollowLooked,
			Unread: rt.onFollowUnread,
		})
		rt.follower = f
		rt.followerStop = f.Start()
	}
	f := rt.follower
	rt.followerMu.Unlock()
	return f.Register(v.name, v.onVRFDevice)
}

// triggerFollowLook triggers an immediate vrffollow look when a follower is
// running. Used by tests to drive deterministic device-index checks.
func (rt *ospfRuntime) triggerFollowLook() {
	rt.followerMu.Lock()
	f := rt.follower
	rt.followerMu.Unlock()
	if f != nil {
		f.Look()
	}
}

// stopFollower stops the shared vrffollow.Follower worker and waits for it to
// exit. MUST be called without holding rt.mu or any vrfOSPF.vrfFollowMu.
func (rt *ospfRuntime) stopFollower() {
	rt.followerMu.Lock()
	rt.followerStopped = true
	stop := rt.followerStop
	rt.followerStop = nil
	rt.follower = nil
	rt.followerMu.Unlock()
	if stop != nil {
		stop()
	}
}

const ospfDoctorFix = "ze show doctor"

func (rt *ospfRuntime) onFollowLooked(err error) {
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
		raiseErr := issueQueue.Load().RaiseError(diagnostic.CodeDoctorInternalDefect, "ospf-vrf-follower-look",
			"OSPF could not inspect or reopen kernel VRF devices: "+text, ospfDoctorFix,
			internalDefectRaiseFailed(logger(), "ospf-vrf-follower-look", ospfDoctorFix))
		logger().Warn("ospf: VRF device follower look failed",
			"code", diagnostic.CodeDoctorInternalDefect, "error", err, "fix", ospfDoctorFix,
			issuequeue.Outcome(raiseErr))
	}
}

func (rt *ospfRuntime) onFollowUnread(err error) {
	raiseErr := issueQueue.Load().RaiseError(diagnostic.CodeDoctorInternalDefect, "ospf-vrf-follower-unread",
		"OSPF could not read a link event and checked all VRF devices: "+err.Error(), ospfDoctorFix,
		internalDefectRaiseFailed(logger(), "ospf-vrf-follower-unread", ospfDoctorFix))
	logger().Warn("ospf compares the VRF device of every named instance, because it cannot tell which link changed",
		"code", diagnostic.CodeDoctorInternalDefect, "error", err, "fix", ospfDoctorFix,
		issuequeue.Outcome(raiseErr))
}

// drainTargets collects the active drain engines and configured drain wait for
// every active network instance, ordered deterministically by instance name.
func (rt *ospfRuntime) drainTargets(cfg *ospfTransactionConfig) []vrfDrainTarget {
	return rt.drainTargetsFor(cfg, nil)
}

// drainTargetsFor collects the active drain engines and configured drain wait
// for active network instances. When instances is non-empty (instance-scoped
// reload drain), only those named instances are collected so default and
// surviving instances remain untouched.
func (rt *ospfRuntime) drainTargetsFor(cfg *ospfTransactionConfig, instances []string) []vrfDrainTarget {
	var filter map[string]struct{}
	if len(instances) > 0 {
		filter = make(map[string]struct{}, len(instances))
		for _, inst := range instances {
			filter[inst] = struct{}{}
		}
	}
	list := rt.sortedInstances()
	out := make([]vrfDrainTarget, 0, len(list))
	for _, v := range list {
		if filter != nil {
			if _, ok := filter[v.name]; !ok {
				continue
			}
		}
		engines := collectDrainEngines(v.instances, v.v6set)
		if len(engines) == 0 {
			continue
		}
		var waitSec uint32
		if !v.isNamed() {
			waitSec = cfg.cfg.DrainOnShutdownSec
		} else if instCfg, ok := cfg.instances[v.name]; ok {
			waitSec = instCfg.cfg.DrainOnShutdownSec
		}
		out = append(out, vrfDrainTarget{engines: engines, waitSec: waitSec})
	}
	return out
}

// retireInstancesForTx retires every named network instance in names ahead of
// Zone 2 dataplane teardown, withdrawing routes, closing sockets, detaching
// vrffollow, and deleting instance gauges while retaining the running config
// snapshot under txID so rollbackRetired can restore them if Zone 2 or later
// phases fail.
func (rt *ospfRuntime) retireInstancesForTx(txID string, names []string, cfgMu *sync.Mutex, active *ospfTransactionConfig) {
	if len(names) == 0 {
		return
	}
	cfgMu.Lock()
	activeCopy := *active
	cfgMu.Unlock()

	snap := make(map[string]ospfInstanceTxConfig, len(names))
	toRetire := make([]*vrfOSPF, 0, len(names))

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
		toRetire = append(toRetire, v)
		if instCfg, hasCfg := activeCopy.instances[name]; hasCfg {
			snap[name] = instCfg
		}
	}
	rt.mu.Unlock()

	rt.retiredMu.Lock()
	rt.retiredTxID = txID
	rt.retired = snap
	rt.retiredMu.Unlock()

	for _, v := range toRetire {
		v.retire()
	}
}

// rollbackRetired restores any network instances retired during txID after
// Zone 2 recreates their VRF devices and routing tables. Idempotent if a
// subsequent ConfigTx rollback or self-undo also reconciles the instance.
func (rt *ospfRuntime) rollbackRetired(txID string) error {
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
			existing.retire()
			existing = nil
		} else {
			rt.mu.Unlock()
		}

		if existing != nil {
			instCfg.export.installOn(existing.consumer())
			if live {
				existing.rejudge(context.Background())
				if err := existing.applyEngines(instCfg.cfg); err != nil {
					errs = append(errs, err)
				}
			} else {
				existing.instances.setConfig(instCfg.cfg)
				existing.v6set.configure(instCfg.cfg.v6Families(), instCfg.cfg.multiAF())
			}
			continue
		}

		created, err := rt.newVRF(name, instCfg.table)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if started {
			created.startWiring(instCfg.export)
		}
		rt.mu.Lock()
		rt.instances[name] = created
		rt.mu.Unlock()

		if live {
			if err := rt.activateVRF(created, instCfg.cfg); err != nil {
				errs = append(errs, err)
				continue
			}
			created.rejudge(context.Background())
		} else {
			created.instances.setConfig(instCfg.cfg)
			created.v6set.configure(instCfg.cfg.v6Families(), instCfg.cfg.multiAF())
		}
	}
	return errors.Join(errs...)
}

// clearRetired drops any retained pre-teardown retire snapshot once txID commits.
func (rt *ospfRuntime) clearRetired(txID string) {
	rt.retiredMu.Lock()
	if txID == "" || rt.retiredTxID == txID {
		rt.retired = nil
		rt.retiredTxID = ""
	}
	rt.retiredMu.Unlock()
}

// sortedInstances returns a snapshot of all live vrfOSPF entries in sorted
// instance-name order.
func (rt *ospfRuntime) sortedInstances() []*vrfOSPF {
	rt.mu.Lock()
	names := slices.Sorted(maps.Keys(rt.instances))
	out := make([]*vrfOSPF, 0, len(names))
	for _, name := range names {
		out = append(out, rt.instances[name])
	}
	rt.mu.Unlock()
	return out
}

// allInstances returns a snapshot of all live vrfOSPF containers ordered
// deterministically by instance name.
func (rt *ospfRuntime) allInstances() []*vrfOSPF {
	return rt.sortedInstances()
}

// executeCommand dispatches any OSPF operational command (`show`, `clear`,
// `request`, `debug`, and the hidden `show rib ospf` provider) scoped to
// instance. Bare `show rib ospf` aggregates routes across every configured
// instance; `show network instance <name> rib ospf` and all instance-scoped
// commands target strictly that instance and refuse an unconfigured one.
func (rt *ospfRuntime) executeCommand(instance sdk.CommandInstance, cmd string, cmdArgs []string, pipes []sdk.PipeOperation) (string, any, error) {
	if cmd == cmdShowRIBProvider {
		return rt.showRIBProvider(instance, pipes)
	}
	if isNamedInstance(instance) {
		v := rt.instance(instance.Name)
		if v == nil {
			return rpc.StatusError, "", unconfiguredOSPFInstanceError(instance.Name)
		}
		return executeOSPFCommand(v.base, v.instances, v.v6set, cmd, cmdArgs, pipes)
	}
	e, inst, v6 := rt.defaultRuntime()
	if e == nil {
		return rpc.StatusError, "", unconfiguredDefaultOSPFInstanceError()
	}
	return executeOSPFCommand(e, inst, v6, cmd, cmdArgs, pipes)
}

// unconfiguredOSPFInstanceError refuses an operational command targeting a
// named network instance that has no `ospf` block configured.
func unconfiguredOSPFInstanceError(name string) error {
	quoted := configtext.QuoteCommandWord(name)
	return opererr.New(
		"OSPF is not configured in network instance "+name,
		"This network instance has no ospf block configured, so OSPF has no state or routes for it.",
		"set network instance "+quoted+" ospf router-id 192.0.2.1",
	)
}

// unconfiguredDefaultOSPFInstanceError refuses an operational command targeting
// the default network instance when OSPF is configured only inside named
// instances.
func unconfiguredDefaultOSPFInstanceError() error {
	return opererr.New(
		"OSPF is not configured in the default network instance",
		"Only named network instances hold an ospf block, so the default instance has no OSPF state.",
		"ze show network instance",
	)
}

// interfaceAddressDoctorFindings collects runtime interface-address-read
// findings across every active network instance in deterministic order.
func (rt *ospfRuntime) interfaceAddressDoctorFindings() []rpc.DoctorCheckDiagnostic {
	var findings []rpc.DoctorCheckDiagnostic
	for _, v := range rt.sortedInstances() {
		if v.instances == nil {
			continue
		}
		findings = append(findings, v.instances.interfaceAddressDoctorFindingsForInstance(v.name)...)
	}
	return findings
}

// grStateDoctorFindings validates persisted graceful-restart state across
// default and every configured named network instance whose restarter is
// enabled.
func (rt *ospfRuntime) grStateDoctorFindings(p *sdk.Plugin, cfg *ospfTransactionConfig) []rpc.DoctorCheckDiagnostic {
	var findings []rpc.DoctorCheckDiagnostic
	if v := rt.instance(ni.DefaultName); v != nil && v.base != nil && grRestarterConfigured(&cfg.cfg) {
		if err := checkGRStateForInstance(p.StateKeys(v.base.ctx), ""); err != nil {
			findings = append(findings, rpc.DoctorCheckDiagnostic{
				Code:     codeOSPFGracefulRestartNVS,
				Severity: doctorSeverityWarning,
				Message:  "ospf graceful-restart state unavailable: " + err.Error(),
				Fix:      "ze show ospf graceful-restart",
			})
		}
	}
	for _, name := range slices.Sorted(maps.Keys(cfg.instances)) {
		instCfg := cfg.instances[name]
		if !grRestarterConfigured(&instCfg.cfg) {
			continue
		}
		v := rt.instance(name)
		if v == nil {
			continue
		}
		if v.base == nil {
			continue
		}
		if err := checkGRStateForInstance(p.StateKeys(v.base.ctx), name); err != nil {
			findings = append(findings, rpc.DoctorCheckDiagnostic{
				Code:     codeOSPFGracefulRestartNVS,
				Severity: doctorSeverityWarning,
				Message:  "ospf graceful-restart state unavailable in network instance " + name + ": " + err.Error(),
				Fix:      "ze show network instance " + configtext.QuoteCommandWord(name) + " ospf graceful-restart",
			})
		}
	}
	return findings
}

// shutdownAll stops the shared vrffollow.Follower, stops the shared RFC 7474
// bootCounter, and shuts down every network instance cleanly on plugin exit,
// unregistering all redistribution consumers and replay subscriptions while
// preserving any graceful-restart FIB retention.
func (rt *ospfRuntime) shutdownAll() {
	rt.stopFollower()
	if rt.bootCounter != nil {
		rt.bootCounter.stop()
	}

	rt.mu.Lock()
	names := slices.Sorted(maps.Keys(rt.instances))
	list := make([]*vrfOSPF, 0, len(names))
	for _, name := range names {
		list = append(list, rt.instances[name])
		delete(rt.instances, name)
	}
	rt.mu.Unlock()

	for _, v := range list {
		v.shutdown()
	}
}
