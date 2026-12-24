// Design: docs/architecture/ddos/cp-survival-5-detect-0-umbrella.md -- two-stage DDoS detector

package detect

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/netip"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/component/plugin/issuequeue"
	"github.com/ze-software/ze/internal/component/trafficstat"
	"github.com/ze-software/ze/internal/core/ddosevent"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/core/stats"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/ze"
)

const (
	fixShowDoctor         = "ze show doctor"
	fixShowInterface      = "ze show interface"
	subjectBaseline       = "baseline"
	subjectVictimFallback = "victim"
)

func fitSubject(s string) string {
	if s == "" {
		return subjectVictimFallback
	}
	if len(s) <= rpc.ReportSubjectMax {
		return s
	}
	cut := rpc.ReportSubjectMax
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut]
}

var loggerPtr atomic.Pointer[slog.Logger]

func setLogger(l *slog.Logger) {
	if l != nil {
		loggerPtr.Store(l)
	}
}

func logger() *slog.Logger {
	if l := loggerPtr.Load(); l != nil {
		return l
	}
	return slog.Default()
}

type detector struct {
	mu sync.Mutex
	// emitMu orders the event-bus fan-out. It is the ONLY lock held across an
	// Emit, and d.mu is never held across one.
	//
	// Why a second lock exists: the fan-out is synchronous and sequential on the
	// emitting goroutine (plugin/server engine_event.go engineEventSubscribers.invokeHandler), and
	// it reaches responders that reconcile the kernel inside their handler
	// (ddos-local onDetected -> firewall.ApplyAll -> netlink socket). Holding d.mu
	// across that parked the detector's whole state -- the rate tick, Stop, and
	// the baseline save all take d.mu -- behind a netlink round trip.
	//
	// Why the generation guard survives the move: emitDetected and
	// emitCharacterized compare attackGen and emit under emitMu, and the tick
	// stages its Cleared under d.mu (advancing attackGen) but publishes it under
	// emitMu too. So a Cleared can never interleave between a stale check and its
	// emit -- it either wins the generation race (the check drops the emit) or
	// waits for emitMu and lands after. Either way ddos-local never keeps a drop
	// with no matching Cleared.
	//
	// What emitMu does NOT give back is the atomicity of a STATE WRITE with the
	// generation it belongs to: attackGen moves under d.mu, which the emitters
	// have released. Any state an emitter records after its fan-out must re-check
	// the generation under d.mu (markDetectedEmitted does, and it is the only
	// such write).
	//
	// LOCK ORDER: emitMu -> d.mu. Never take emitMu while holding d.mu.
	emitMu   sync.Mutex
	cfg      *Config
	bus      ze.EventBus
	dispatch dispatchFunc
	state    stateClient
	issues   *issuequeue.Queue
	baseline *baseline
	// baselineBps is a parallel rolling baseline over bytes/sec, feeding the
	// bandwidth trigger. Same type and poisoning guard as the PPS baseline; its
	// floor is bytes/sec (cfg.BpsFloor is bits/sec, divided by 8 at construction).
	baselineBps *baseline
	// saveMu serializes baseline persistence so the periodic save (spawned off the
	// tick) never races the save-on-Stop on the same file.
	saveMu sync.Mutex
	sm     *stats.Hysteresis
	// tickNum counts samples of the rate FEED, one per second. startup-grace and
	// the periodic baseline save are both stated in seconds, so both read it.
	tickNum int
	// evalTicks is check-interval expressed in feed samples: the detector folds
	// this many samples and evaluates their peak. interval holds the open fold.
	// Both are guarded by d.mu.
	//
	// Config.Validate refuses check-interval outside 1 to 3600, so newDetector's
	// floor of one only catches a Config built without it. Evaluating every
	// sample is what that Config asked for, and a zero here would mean the
	// detector evaluates on every sample too -- by accident, with nothing naming
	// the case.
	evalTicks int
	interval  intervalPeak

	peakRxPps     float64
	peakRxBps     float64
	attackIface   string
	justTriggered bool
	bpsTriggered  bool // last active-transition tick was bandwidth-driven (PPS alone would not have fired)

	wg                   sync.WaitGroup
	sourceAbsentOnce     sync.Once // trafficusage (fast target) absent, logged once
	flowSourceAbsentOnce sync.Once // flowexport recent-flow (characterization) absent, logged once
	// detectedEmitted and attackGen are guarded by d.mu and MUST move together: a
	// plain bool, not an atomic, precisely so no writer can set the flag outside
	// the critical section that owns the generation. emitCleared advances the
	// generation and clears the flag; markDetectedEmitted sets it only while the
	// generation still matches. Setting it outside that pairing lets a Detected
	// whose fan-out spans a clear put the flag back to true for an attack that has
	// ended (see markDetectedEmitted).
	detectedEmitted bool
	attackGen       uint64 // bumped on each activate and clear; guards stale async emits
	// attackTarget is the victim the current generation's AttackDetected names,
	// guarded by d.mu. recordAttackTarget writes it in the same critical section
	// that checks the generation, so emitCleared carries exactly the target the
	// Detected for this attack carried, and ddos-observe closes the incident it
	// opened. It stays empty when no Detected was published for the attack.
	attackTarget ddosevent.VectorTuple

	// ctx bounds every characterization goroutine to the detector's lifetime;
	// Stop cancels it so in-flight source queries unwind promptly at shutdown or
	// reconfigure instead of running out their per-query timeout. stopped (under
	// d.mu) fences onAttackStart from spawning a new goroutine once Stop has begun
	// waiting, so wg.Go can never race wg.Wait.
	ctx     context.Context
	cancel  context.CancelFunc
	stopped bool

	// pending holds the events this tick decided to publish. Staged under d.mu,
	// emitted by emitPending after the tick releases it.
	pending pendingEmits

	// lastRates is the newest sample of the rate feed, guarded by d.mu. It names every
	// device of the router. The feed makes a new slice for each sample.
	lastRates []trafficstat.InterfaceEntry

	// feed records what the rate feed delivered, for the blind-detector
	// diagnostic (blind.go). Every field is guarded by d.mu.
	feed feedWatch
}

// pendingEmits carries the events a tick staged while holding d.mu. At most one
// of each per tick: the Ongoing branch runs only while the state machine is
// active, and the Cleared branch only on the transition out of it.
type pendingEmits struct {
	ongoing *ddosevent.AttackOngoing
	cleared *ddosevent.AttackCleared
}

// intervalPeak accumulates the rate feed inside one check-interval.
//
// The evaluation reads the PEAK of the interval and not the sample the interval
// closes on. A flood shorter than check-interval is the attack shape the
// detector exists to catch, and sampling the closing tick alone would make every
// one of them invisible. The threshold is compared against the same statistic
// the baseline is built from, because applyTick feeds this peak to both.
//
// Peak PPS and peak BPS carry their own interface, for the reason applyTick
// states: on a multi-interface box the amplified link need not be the top-PPS
// one.
type intervalPeak struct {
	ticks    int
	pps      float64
	bps      float64
	ppsIface string
	bpsIface string
}

// add folds one feed sample into the open interval.
func (p *intervalPeak) add(pps, bps float64, ppsIface, bpsIface string) {
	p.ticks++
	if pps > p.pps {
		p.pps = pps
		p.ppsIface = ppsIface
	}
	if bps > p.bps {
		p.bps = bps
		p.bpsIface = bpsIface
	}
}

func newDetector(cfg *Config, bus ze.EventBus, dispatch dispatchFunc) *detector {
	return newDetectorWithState(cfg, bus, dispatch, nil)
}

func newDetectorWithState(cfg *Config, bus ze.EventBus, dispatch dispatchFunc, state stateClient) *detector {
	d := &detector{
		cfg:         cfg,
		bus:         bus,
		dispatch:    dispatch,
		state:       state,
		baseline:    newBaseline(cfg.BaselineWindow, cfg.ThresholdMultiplier, cfg.AbsoluteFloor),
		baselineBps: newBaseline(cfg.BaselineWindow, cfg.BpsThresholdMultiplier, cfg.BpsFloor/8.0),
		evalTicks:   max(1, cfg.CheckInterval),
	}
	d.sm = stats.NewHysteresis(cfg.ConfirmDuration, cfg.ClearConsecutive)
	d.sm.OnConfirmed = d.onAttackStart
	d.sm.OnCleared = d.emitCleared
	d.ctx, d.cancel = context.WithCancel(context.Background())
	d.feed.now = time.Now
	return d
}

// setIssueQueue attaches the plugin's report-bus queue to the detector.
func (d *detector) setIssueQueue(q *issuequeue.Queue) {
	d.issues = q
}

// Stop cancels in-flight characterization and waits for the goroutines to unwind.
// Called at plugin shutdown and before a reconfigure replaces the detector, so a
// slow source query cannot outlive the detector that spawned it. Setting stopped
// under d.mu before Wait fences onAttackStart (which spawns under d.mu) from
// adding to the WaitGroup after Wait has started -- a late trafficstat tick
// delivered after Unsubscribe would otherwise panic "WaitGroup reused".
func (d *detector) Stop() {
	d.stopContext(context.Background())
}

// stopContext is Stop with a caller-supplied context for the final state RPC.
func (d *detector) stopContext(ctx context.Context) {
	d.mu.Lock()
	d.stopped = true
	d.mu.Unlock()
	if d.cancel != nil {
		d.cancel()
	}
	d.wg.Wait()
	// Persist after in-flight work unwinds and (in production) after the caller has
	// unsubscribed, so the baselines are quiescent. Called on both reconfigure and
	// shutdown, so a config change also preserves the warmed baseline.
	d.saveBaselineContext(ctx)
}

// restore loads the persisted baselines from the daemon's managed zefs store
// into the live baselines so a restart/reconfigure resumes detection without
// re-warming over BaselineWindow. No-op when no state client is attached or the
// store/key is absent or rejected (warm fresh). Called once after OnStarted,
// before subscribing to rates.
func (d *detector) restore() {
	d.restoreContext(context.Background())
}

func (d *detector) restoreContext(ctx context.Context) {
	blob, ok := loadBaselinesWithIssues(ctx, d.state, d.issues)
	if !ok {
		return
	}
	rp := d.baseline.restore(blob.Pps)
	rb := d.baselineBps.restore(blob.Bps)
	if rp || rb {
		logger().Info("ddos-detect: baseline restored from disk",
			"pps-ready", d.baseline.Ready(), "bps-ready", d.baselineBps.Ready())
	}
}

// savePeriodicBaseline is the crash-safety save a tick spawns. It runs under
// the detector's own context, so stopContext's cancel ends a put that waits on
// a slow store, where it used to hold stopContext's wg.Wait for the whole
// state call timeout. Nothing is lost by ending it: the final save stopContext
// performs next carries the same baselines.
func (d *detector) savePeriodicBaseline() {
	d.saveBaselineContext(d.ctx)
}

// saveBaselineContext persists both baselines. The snapshot is taken under
// d.mu; the SDK state RPC runs off the lock so a slow store never stalls the
// rate tick (R-4). Best-effort: saveBaselines is a no-op when no state client
// or store is available.
func (d *detector) saveBaselineContext(ctx context.Context) {
	d.mu.Lock()
	pps := d.baseline.snapshot()
	bps := d.baselineBps.snapshot()
	d.mu.Unlock()
	// Serialize concurrent saves (periodic vs on-stop) so they never overlap on the
	// store. Held only around the state RPC, never with d.mu, so the tick is free.
	d.saveMu.Lock()
	defer d.saveMu.Unlock()
	if err := saveBaselines(ctx, d.state, pps, bps); err != nil {
		msg := report.FitMessage("DDoS detector could not save its rolling baseline snapshot to the daemon state store; detection continues in memory, but a restart or reload will re-warm from zero. Cause: " + err.Error())
		failed := func(rErr error) {
			logger().Warn("DDoS detector could not deliver the baseline-save failure report to the daemon; check daemon health",
				"code", codeDoctorDDoSDetectBaselineSaveFailed, "error", rErr, "fix", fixShowDoctor)
		}
		qErr := d.issues.RaiseError(codeDoctorDDoSDetectBaselineSaveFailed, subjectBaseline, msg, fixShowDoctor, failed)
		logger().Warn("DDoS detector could not save its rolling baseline snapshot; detection continues in memory, but a restart or reload will re-warm from zero",
			"code", codeDoctorDDoSDetectBaselineSaveFailed, "error", err, "fix", fixShowDoctor, issuequeue.Outcome(qErr))
	}
}

// onRates accepts pre-computed per-interface rates from the trafficstat
// service, the detector's only rate feed.
func (d *detector) onRates(entries []trafficstat.InterfaceEntry) {
	if !d.cfg.Enabled {
		return
	}
	// The fan-out runs after tickRates has released d.mu (see the emitMu field
	// doc). Splitting the locked part into its own function is what keeps the
	// unlock on a defer, so a later edit cannot add an early return that leaks it.
	d.emitPending(d.tickRates(entries))
}

func (d *detector) tickRates(entries []trafficstat.InterfaceEntry) pendingEmits {
	d.mu.Lock()
	defer d.mu.Unlock()

	// Track the peak packet rate and the peak bandwidth INDEPENDENTLY: on a
	// multi-interface box the amplified (high-BPS, moderate-PPS) interface is
	// often not the top-PPS one, so binding maxBps to the max-PPS interface would
	// blind the bandwidth trigger to exactly the amplification floods it exists to
	// catch. Each is attributed to its own interface.
	var maxPps, maxBps float64
	var maxPpsIface, maxBpsIface string
	ifaces := 0
	for i := range entries {
		e := &entries[i]
		ifaces++

		if e.RxPps > maxPps {
			maxPps = e.RxPps
			maxPpsIface = e.Name
		}
		if e.RxBps > maxBps {
			maxBps = e.RxBps
			maxBpsIface = e.Name
		}
	}

	d.lastRates = entries
	d.observeFeed(maxPps, maxBps, ifaces)
	return d.tick(maxPps, maxBps, maxPpsIface, maxBpsIface)
}

// tick advances the feed clock by one sample and evaluates when the sample
// closes a check-interval. Caller holds d.mu (tickRates does).
//
// The trafficstat rate feed publishes once a second and check-interval is in
// seconds, so evalTicks samples make one interval and the evaluation reads their
// peak.
// Every leaf that counts ticks against the THRESHOLD -- confirm-duration,
// clear-consecutive-checks, baseline-window -- therefore counts evaluations, one
// per check-interval, which is what baseline.go's slowAdaptSamples comment
// already describes. startup-grace stays in seconds, because it reads tickNum.
func (d *detector) tick(maxPps, maxBps float64, maxPpsIface, maxBpsIface string) pendingEmits {
	d.tickNum++

	// The periodic baseline save follows the FEED sample, not the evaluation.
	// baselineSaveInterval is a count of one-second ticks and the trigger is a
	// modulo, so at a check-interval that does not divide it no evaluation would
	// ever land on a multiple and the crash-safety save would stop running.
	// Spawned off the tick: savePeriodicBaseline re-acquires d.mu once the caller has
	// released it, so file I/O never runs under the lock (R-4). Guarded by
	// d.stopped (mirrors onAttackStart) so it never races Stop's wg.Wait.
	if d.tickNum%baselineSaveInterval == 0 && !d.stopped {
		d.wg.Go(d.savePeriodicBaseline)
	}

	d.interval.add(maxPps, maxBps, maxPpsIface, maxBpsIface)
	if d.interval.ticks < d.evalTicks {
		// Inside the interval nothing is evaluated. Drain like every other exit:
		// leaving a staged event behind would publish it out of order once the
		// interval closes (see drainPending).
		return d.drainPending()
	}

	peak := d.interval
	d.interval = intervalPeak{}
	return d.applyTick(peak.pps, peak.bps, peak.ppsIface, peak.bpsIface)
}

// applyTick runs the baseline and the state machine for one evaluation, over the
// peak of the check-interval that just closed, and returns the events the
// evaluation decided to publish. Caller must hold d.mu (tick does) and the
// result MUST reach emitPending after that lock is released: nothing is emitted
// here, because a fan-out under d.mu parks the detector behind the responders'
// kernel reconcile (see the emitMu field doc).
func (d *detector) applyTick(maxPps, maxBps float64, maxPpsIface, maxBpsIface string) pendingEmits {
	threshold := d.baseline.Threshold()
	ppsAbove := maxPps > threshold

	// Bandwidth trigger: catch low-PPS/high-bandwidth amplification (NTP/memcached/
	// CLDAP) that the PPS threshold misses. Gated on a ready BPS baseline so it never
	// fires during warm-up (bandwidth is more FP-prone than packet rate). bps-floor is
	// configured in bits/sec; the BPS baseline floor is bytes/sec (RxBps is bytes/sec),
	// so newDetector already divided it by 8.
	//
	// Computed BEFORE the startup grace below, because grace consults it.
	bpsAbove := false
	if d.cfg.BpsTriggerEnable && d.baselineBps.Ready() {
		bpsAbove = maxBps > d.baselineBps.Threshold()
	}

	// Startup grace discards the opening ticks so a cold PPS baseline cannot fire
	// on its own warm-up. Two facts escape it, and each one is evidence a cold
	// baseline did not produce: a packet rate well clear of the absolute floor, and
	// a bandwidth trigger that is armed and firing. The bandwidth half matters most
	// after a restart, where restore can leave the BPS baseline Ready at tick 1
	// while grace still runs. Amplification is the one attack shape that is low PPS
	// and high bandwidth, so the packet-rate escape alone is blind to exactly the
	// class the BPS trigger exists to catch.
	if d.tickNum <= d.cfg.StartupGrace {
		ppsQuiet := maxPps < d.cfg.AbsoluteFloor*5
		if ppsQuiet && !bpsAbove {
			// Drain like every other exit: returning the zero value here would
			// strand an event a previous tick staged. Inert today (nothing stages
			// across ticks), and the exit that breaks the discipline is the one a
			// later staging site will forget about.
			return d.drainPending()
		}
	}

	above := ppsAbove || bpsAbove
	// Attribute a new detection to the bandwidth path only when the packet-rate path
	// would not have fired on its own (drives ze_ddos_detect_bps_trigger_total).
	d.bpsTriggered = bpsAbove && !ppsAbove

	st := d.sm.State()
	attacking := st == stats.HysteresisActive || st == stats.HysteresisClearing
	d.baseline.Add(maxPps, attacking || above)
	d.baselineBps.Add(maxBps, attacking || above)

	if above {
		if maxPps > d.peakRxPps {
			d.peakRxPps = maxPps
		}
		if maxBps > d.peakRxBps {
			d.peakRxBps = maxBps
		}
		// Attribute the incident to the interface that drove THIS detection so
		// characterization targets the right link: the bandwidth path points at the
		// amplified interface (which need not be the top-PPS one), the packet path
		// at the top-PPS interface. bpsTriggered means only the BPS path fired.
		if d.bpsTriggered {
			d.attackIface = maxBpsIface
		} else {
			d.attackIface = maxPpsIface
		}
	}

	d.justTriggered = false
	d.sm.Tick(above)

	if d.sm.State() == stats.HysteresisActive && !d.justTriggered && d.detectedEmitted {
		d.pending.ongoing = &ddosevent.AttackOngoing{
			Interface:  d.attackIface,
			Target:     ddosevent.VectorTuple{DstPrefix: netip.Prefix{}},
			CurrentPps: maxPps,
			CurrentBps: maxBps,
			Observable: true,
		}
	}

	return d.drainPending()
}

// drainPending removes and returns the events this tick staged. Caller holds
// d.mu. Every exit from applyTick goes through it, so no staged event is left
// behind for a later tick to publish out of order.
func (d *detector) drainPending() pendingEmits {
	p := d.pending
	d.pending = pendingEmits{}
	return p
}

// emitPending publishes the events a tick staged. Caller must NOT hold d.mu:
// this is the fan-out, and it runs under emitMu only (see the emitMu field doc
// for why, and for how the generation guard survives).
func (d *detector) emitPending(p pendingEmits) {
	if p.ongoing == nil && p.cleared == nil {
		return
	}
	d.emitMu.Lock()
	defer d.emitMu.Unlock()
	if p.ongoing != nil {
		if _, err := ddosevent.Ongoing.Emit(d.bus, p.ongoing); err != nil {
			logger().Warn("ddos-detect: emit ongoing failed", "error", err)
		}
	}
	if p.cleared != nil {
		if _, err := ddosevent.Cleared.Emit(d.bus, p.cleared); err != nil {
			logger().Warn("ddos-detect: emit cleared failed", "error", err)
		}
	}
}

// onAttackStart fires once on the idle/confirming -> active transition, under
// d.mu (called from onRates via the state machine). It snapshots the attack
// context and launches characterization on its own goroutine so the rate tick
// and the detector mutex are never blocked by the engine round-trip. The emit
// happens from characterizeAndEmit once the target is resolved (or falls back).
func (d *detector) onAttackStart() {
	d.justTriggered = true
	if d.bpsTriggered {
		incBpsTrigger()
	}
	d.attackGen++
	// Do not spawn once Stop has begun waiting on the WaitGroup (a late
	// trafficstat tick can still reach here after Unsubscribe returns, because
	// trafficstat invokes subscribers outside its lock). Both this and Stop run
	// under d.mu, so the flag fences wg.Go against wg.Wait.
	if d.stopped {
		return
	}
	gen := d.attackGen
	ifaceName := d.attackIface
	peakPps := d.peakRxPps
	peakBps := d.peakRxBps
	// Snapshot the threshold under d.mu so severity grades against the baseline
	// as it was at trigger time, not whatever it drifts to during the query.
	threshold := d.baseline.Threshold()
	d.wg.Go(func() {
		d.characterizeAndEmit(gen, ifaceName, peakPps, peakBps, threshold)
	})
}

// emitCleared advances the attack generation and STAGES the Cleared event. It
// runs under d.mu (the state machine calls it from applyTick), so it must not
// emit here: the tick publishes it through emitPending once d.mu is released.
// Advancing attackGen under d.mu while publishing under emitMu is what keeps the
// generation guard sound -- see the emitMu field doc.
func (d *detector) emitCleared() {
	d.attackGen++
	d.detectedEmitted = false
	d.pending.cleared = &ddosevent.AttackCleared{
		Interface:  d.attackIface,
		Target:     d.attackTarget,
		Observable: true,
	}
	d.peakRxPps = 0
	d.peakRxBps = 0
	d.attackIface = ""
	d.attackTarget = ddosevent.VectorTuple{}
}

// classifyDirection resolves whether the victim is an address this box terminates
// (local, INPUT hook) or one it forwards (remote, FORWARD hook), via the iface
// backend. It asks the network instance the attack comes in on, because an address that
// is local in one instance can be a forwarded host in another. When the attacked device
// ifaceName cannot be placed (instanceOfDevice), it asks the default instance first,
// then each named one. instance names the one that has the address: it is empty for the
// default instance and for a remote victim. An unresolved victim or a backend error
// yields remote -- the fail-safe, since a local INPUT drop cannot protect an address
// the box does not own.
func (d *detector) classifyDirection(ifaceName string, victim netip.Prefix) (direction ddosevent.Direction, instance string) {
	if !victim.IsValid() {
		return ddosevent.DirectionRemote, ""
	}
	registry := networkinstance.GetRegistry()
	named := registry.NamedRefs()
	if len(named) > 0 {
		if attacked, placed := d.instanceOfDevice(ifaceName, registry); placed {
			return d.directionIn(attacked, victim)
		}
	}
	var unread error
	local, err := iface.AddressIsLocal(networkinstance.Ref{}, victim.Addr())
	if err != nil {
		unread = err
	}
	if local {
		return ddosevent.DirectionLocal, ""
	}
	// With no backend every other instance would only repeat the same error.
	if !errors.Is(unread, iface.ErrNoBackendLoaded) {
		for _, ref := range named {
			local, err := iface.AddressIsLocal(ref, victim.Addr())
			if err != nil {
				unread = errors.Join(unread, fmt.Errorf("network instance %s: %w", ref.Name(), err))
				continue
			}
			if !local {
				continue
			}
			if unread != nil {
				logger().Warn("DDoS detector found the victim address in a network instance and could not check every instance before it, so another instance that has the same address may be the attacked one",
					"code", codeDoctorDDoSDetectDirectionFallback, "victim", victim, "instance", ref.Name(), "error", unread, "fix", fixShowInterface)
			}
			return ddosevent.DirectionLocal, ref.Name()
		}
	}
	if unread != nil {
		d.reportDirectionFallback(victim, unread)
	}
	return ddosevent.DirectionRemote, ""
}

// directionIn is classifyDirection for an attack that comes in on the instance attacked. It
// asks no other instance.
func (d *detector) directionIn(attacked networkinstance.Ref, victim netip.Prefix) (direction ddosevent.Direction, instance string) {
	name := ""
	if !attacked.IsDefault() {
		name = attacked.Name()
	}
	local, err := iface.AddressIsLocal(attacked, victim.Addr())
	if err != nil {
		if name != "" {
			err = fmt.Errorf("network instance %s: %w", name, err)
		}
		d.reportDirectionFallback(victim, err)
		return ddosevent.DirectionRemote, ""
	}
	if !local {
		return ddosevent.DirectionRemote, ""
	}
	return ddosevent.DirectionLocal, name
}

// reportDirectionFallback says that the victim counts as remote because a network
// instance could not be asked for its addresses. cause holds each failed read.
func (d *detector) reportDirectionFallback(victim netip.Prefix, cause error) {
	subject := fitSubject(victim.String())
	msg := report.FitMessage("DDoS detector could not check whether victim prefix " + victim.String() + " is local to this router, so it assumed remote (FORWARD hook); mitigation for a locally terminated victim may miss the INPUT hook until interface state is readable. Cause: " + cause.Error())
	failed := func(rErr error) {
		logger().Warn("DDoS detector could not deliver the direction-fallback report to the daemon; check daemon health",
			"code", codeDoctorDDoSDetectDirectionFallback, "victim", victim, "error", rErr, "fix", fixShowInterface)
	}
	qErr := d.issues.RaiseError(codeDoctorDDoSDetectDirectionFallback, subject, msg, fixShowInterface, failed)
	logger().Warn("DDoS detector could not check whether victim address is local, assuming remote (FORWARD hook); mitigation for a locally terminated victim may miss the INPUT hook",
		"code", codeDoctorDDoSDetectDirectionFallback, "victim", victim, "error", cause, "fix", fixShowInterface, issuequeue.Outcome(qErr))
}
