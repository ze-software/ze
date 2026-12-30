// Design: docs/architecture/isis/isis-5-adjacency.md -- engine <-> adjacency-circuit wiring.
// Related: server.go -- the engine struct, dispatcher, and lifecycle this extends
// Related: events.go -- the eventSink the circuits emit session events through
//
// RFC: standards/rfc/short/rfc5308.md sec 2/3 -- IPv6 interface-address scope (TLV 232
//   link-local in the IIH, non-link-local in the LSP) and the no-link-local-in-
//   TLV-236 rule applied by the connected/interface helpers below (isis-12).
//
// This file holds the engine's adjacency-circuit management: building a circuit
// per opened interface, running its Hello-send + hold-timer-sweep goroutine,
// tearing it down on a circuit-down event, publishing the adjacency metrics, and
// rendering the `show isis neighbor` snapshot. It is split out of server.go so
// the dispatcher/lifecycle file stays focused.

package isis

import (
	"context"
	"errors"
	"log/slog"
	"net/netip"
	"slices"
	"time"

	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/component/plugin/issuequeue"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/plugins/isis/adjacency"
	"github.com/ze-software/ze/internal/plugins/isis/circuit"
	"github.com/ze-software/ze/internal/plugins/isis/transport"
	"github.com/ze-software/ze/internal/plugins/isis/types"
)

// circuitBinding pairs an adjacency circuit with the exact raw circuit it
// describes. Its zero value has no circuit and no transport owner.
type circuitBinding struct {
	circuit *circuit.Circuit
	raw     transport.CircuitID
}

// launchCircuitGoroutine builds the adjacency circuit for an opened interface and
// runs its Hello-send and hold-timer-sweep loop. The circuit owns the adjacency
// table; the receive fan routes IIHs into it by ifindex. The goroutine stops on
// ctx cancellation (engine shutdown) OR on the per-circuit stop channel, which
// onCircuitDown/closeCircuit close when the circuit is removed (link-down,
// disable, or reconcile-remove). This bounds the goroutine to the circuit's
// lifetime (the goroutine-lifecycle rule: long-lived workers, no per-event leak):
// before the fix the loop only watched e.ctx.Done() and kept ticking after the
// circuit was torn down, and a reopen of the same interface stacked a second
// goroutine on it.
func (e *engine) launchCircuitGoroutine(ic InterfaceConfig) {
	e.launchCircuitGoroutineForRaw(ic, transport.CircuitID{})
}

// launchCircuitGoroutineForRaw is launchCircuitGoroutine scoped to an optional
// expected raw CircuitID. When expectedRaw is non-zero (from onCircuitUp), it
// refuses to publish if expectedRaw has already retired or been replaced by a
// newer raw handle. It reports whether a new binding and worker were published.
func (e *engine) launchCircuitGoroutineForRaw(ic InterfaceConfig, expectedRaw transport.CircuitID) bool {
	if expectedRaw != (transport.CircuitID{}) {
		if !expectedRaw.IsOpen() {
			return false
		}
	}
	c, raw := e.buildCircuit(ic)
	if c == nil {
		// The transport reported no open circuit (e.g. a fake without a real
		// socket on a path that did not open). Nothing to run.
		return false
	}
	if expectedRaw != (transport.CircuitID{}) {
		if raw != expectedRaw {
			return false
		}
	}

	// Publication MUST hold circuitLifecycleMu through worker admission, paired
	// with onCircuitDown holding it through the old worker and state cleanup.
	// Build outside it: retirement may need to finish while construction waits
	// for the config lock; raw.IsOpen below rechecks that metadata snapshot.
	e.circuitLifecycleMu.Lock()
	defer e.circuitLifecycleMu.Unlock()

	name := ic.Name
	// Stop any goroutine still bound to this interface name before launching the
	// new one, so a reopen (link-up after a down, or a reconcile re-add) can never
	// run two hello+sweep goroutines for a single circuit. Defensive: a clean
	// down already closed and cleared the channel via onCircuitDown.
	stop := make(chan struct{})
	done := make(chan struct{})
	// reload carries a committed parameter change into the running Hello sender.
	// applyCircuitParams writes the new values into the circuit and then signals
	// here, so the tickers restart at the new period instead of the circuit being
	// rebuilt. Depth 1 with a non-blocking send: a second commit that lands before
	// the loop wakes needs no second wake, because the loop reads the circuit's
	// current schedules when it does wake.
	reload := make(chan struct{}, 1)
	e.circuitsMu.Lock()
	if !raw.IsOpen() {
		e.circuitsMu.Unlock()
		return false
	}
	// Idempotency guard: if openCircuit and onCircuitUp race on the exact same
	// raw CircuitID, leave the already-published binding and live worker intact.
	if cur, ok := e.circuits[c.IfIndex()]; ok {
		if cur.raw == raw {
			e.circuitsMu.Unlock()
			return false
		}
	}
	if prev, ok := e.circuitStop[name]; ok {
		close(prev)
	}
	prevDone := e.circuitDone[name]
	e.circuits[c.IfIndex()] = circuitBinding{circuit: c, raw: raw}
	e.circuitByName[name] = c
	e.circuitStop[name] = stop
	e.circuitDone[name] = done
	e.circuitReload[name] = reload
	e.circuitsMu.Unlock()
	if prevDone != nil {
		<-prevDone
	}

	// One Hello timer for each schedule the circuit publishes: a broadcast circuit
	// runs one for each level it forms, so a per-level `hello-interval` sends the
	// Level-1 and the Level-2 IIH at periods of their own, and a point-to-point
	// circuit runs one because its IIH serves both levels (circuit.HelloSchedules).
	schedules := c.HelloSchedules()
	// Only the goroutine below sends Hellos for this circuit, so it alone owns
	// the warner (helloSendWarn is not safe for concurrent use).
	helloWarn := newHelloSendWarn(e.log, name, e.networkInstance)
	sendHello := func(level adjacency.Level, when string) {
		helloWarn.observe(level, when, c.SendHello(level))
	}

	e.wg.Go(func() {
		defer close(done)
		// A circuit forms at most two levels, so two tickers cover every schedule
		// set. The second channel stays nil for a one-schedule circuit, and a nil
		// channel never fires in a select.
		first := time.NewTicker(schedules[0].Period)
		defer first.Stop()
		var second *time.Ticker
		var secondC <-chan time.Time
		if len(schedules) > 1 {
			second = time.NewTicker(schedules[1].Period)
			defer second.Stop()
			secondC = second.C
		}
		sweep := time.NewTicker(sweepInterval)
		defer sweep.Stop()
		// Send an initial Hello at every level immediately so an adjacency can form
		// before the first tick (ISO/IEC 10589 section 8.2: Hellos are sent on
		// circuit up).
		for _, s := range schedules {
			sendHello(s.Level, "initial hello send")
		}
		for {
			select {
			case <-e.ctx.Done():
				return
			case <-stop:
				// The circuit was removed (link-down/disable/reconcile-remove); exit
				// so the worker does not keep sending Hellos and sweeping an empty
				// table on a gone circuit. A Hello send warning still raised goes
				// with it, so a removed interface leaves no warning behind. On
				// engine shutdown (e.ctx above) the plugin itself is going, and the
				// daemon clears every warning a stopped plugin raised.
				helloWarn.stop()
				return
			case <-reload:
				// A commit changed this circuit's Hello timers. The level SET is not
				// reachable from here (a level or circuit-type change rebuilds the
				// circuit instead), so the schedules keep their count and their levels
				// and only the periods move.
				schedules = c.HelloSchedules()
				first.Reset(schedules[0].Period)
				if second != nil && len(schedules) > 1 {
					second.Reset(schedules[1].Period)
				}
				// Send at once, before the new period starts. A neighbor holds the
				// adjacency only for the holding time the last IIH told it (ISO/IEC
				// 10589 clause 8.2), so a longer interval that waited for its first
				// tick would expire an adjacency the old holding time was arming.
				for _, s := range schedules {
					sendHello(s.Level, "hello send after parameter change")
				}
			case <-first.C:
				sendHello(schedules[0].Level, "hello send")
			case <-secondC:
				sendHello(schedules[1].Level, "hello send")
			case <-sweep.C:
				c.Sweep()
				e.publishAdjMetrics()
			}
		}
	})
	return true
}

// showInterfacesCommand shows each IS-IS circuit and its state, where an operator
// checks the interface whose Hellos do not go out.
const showInterfacesCommand = "ze show isis interface"

// helloSendWarn reports the failed Hello sends of one circuit once per failure
// run. A Hello goes out every hello-interval at each level the circuit forms, so
// a line for each failure would fill the log for as long as the link stays
// broken. The first failure at a level logs at WARN and raises codeHelloSendFailed
// as a warning on the daemon's report bus, through the report queue (issues.go),
// so the raise reaches the daemon whether IS-IS runs in it or forked, and the
// Hello goroutine never waits for the daemon. The next failures at that level
// are only counted here, for the line that ends the run, except that while the
// daemon has refused the run's latest raise, a failure at least
// authFailWarnInterval after it raises again, so a link broken for hours still
// reaches show warnings. The first success after a run logs at Info with the
// count, clears the warning and arms the WARN again; removing the circuit clears
// it too (stop).
//
// Not safe for concurrent use: the circuit's one Hello goroutine
// (launchCircuitGoroutine) owns it, and the report queue's worker touches only
// the refusal each run's raises record. The map holds at most one entry per
// level, so two.
type helloSendWarn struct {
	log      *slog.Logger
	circuit  string
	instance string
	// now is the clock the raise retry window reads: time.Now, which a test
	// replaces.
	now func() time.Time
	// runs holds the open failure run at each level; a level with no entry is
	// sending.
	runs map[adjacency.Level]*helloSendRun
}

// helloSendRun is one level's run of failed Hello sends.
type helloSendRun struct {
	// failures is the length of the run.
	failures uint64
	// raises records the run's warning raises, so one the daemon refused is
	// raised again.
	raises issuequeue.RunRaises
}

// newHelloSendWarn constructs the warner of the circuit on interface circuit
// for network instance instance (empty for the default instance).
func newHelloSendWarn(log *slog.Logger, circuit, instance string) *helloSendWarn {
	return &helloSendWarn{
		log:      log,
		circuit:  circuit,
		instance: instance,
		now:      time.Now,
		runs:     make(map[adjacency.Level]*helloSendRun, 2),
	}
}

// subject is the report bus subject of the warning at level: one per interface
// and level, so a recovery at one level clears only its own warning.
func (w *helloSendWarn) subject(level adjacency.Level) string {
	return w.circuit + " " + level.String()
}

// observe records the outcome of one Hello send at level; when names the send
// (the initial one, a periodic one, one after a parameter change).
func (w *helloSendWarn) observe(level adjacency.Level, when string, err error) {
	if err == nil {
		w.recovered(level)
		return
	}
	// The transport closes a circuit before onCircuitDown closes this sender's
	// stop channel, so a send in that gap finds the circuit gone. The circuit is
	// being removed and the stop channel ends the loop: nothing is wrong to report.
	if errors.Is(err, transport.ErrCircuitNotOpen) {
		return
	}
	run, failing := w.runs[level]
	if !failing {
		run = &helloSendRun{}
		w.runs[level] = run
	}
	run.failures++
	if run.failures == 1 {
		issue := w.problem(level, err)
		reportErr := w.raiseWarning(level, run, issue)
		w.log.LogAttrs(context.Background(), slog.LevelWarn, issue.Problem(),
			issue.LogAttrs(slog.String("code", codeHelloSendFailed),
				slog.String("interface", w.circuit),
				slog.String("level", level.String()),
				slog.String("send", when),
				issuequeue.Outcome(reportErr))...)
		return
	}
	// The run's WARN line is written; only the raise is repeated, and only while
	// the daemon has refused the latest one, at most once per window.
	if !run.raises.RetryDue(w.now(), authFailWarnInterval) {
		return
	}
	if reportErr := w.raiseWarning(level, run, w.problem(level, err)); reportErr != nil {
		w.warnUnlisted(level, reportErr)
	}
}

// problem is the operator error of a failed Hello send at level.
func (w *helloSendWarn) problem(level adjacency.Level, err error) *opererr.Error {
	return opererr.Wrap(err,
		"IS-IS cannot send the "+level.String()+" Hello on interface "+w.circuit,
		"Without Hellos the neighbors on this interface drop their adjacency when the hold time expires; "+
			"the later failures are counted and not logged, and the next Hello that goes out clears this warning",
		showInterfacesCommandFor(w.instance))
}

// raiseWarning queues the run's warning at level and records the raise in the
// run, so a refusal, by the queue now or by the daemon later, arms the retry.
// It answers why the queue did not take the raise.
func (w *helloSendWarn) raiseWarning(level adjacency.Level, run *helloSendRun, issue *opererr.Error) error {
	refused := run.raises.Offer(w.now())
	err := issueQueue.Load().RaiseWarning(codeHelloSendFailed, w.subject(level), issue.Problem(), issue.Fix(),
		func(err error) {
			refused(err)
			w.warnUnlisted(level, err)
		})
	if err != nil {
		refused(err)
	}
	return err
}

// warnUnlisted logs a raise of the Hello send warning that reached no report
// bus. It runs on the report queue's worker as well as on the Hello goroutine,
// and reads only fields that never change.
func (w *helloSendWarn) warnUnlisted(level adjacency.Level, err error) {
	w.log.Warn("isis: the Hello send warning could not be raised, so show warnings does not list it; "+
		"it is raised again while the Hellos keep failing",
		"code", codeHelloSendFailed, "interface", w.circuit, "level", level.String(),
		"error", err, "fix", showInterfacesCommandFor(w.instance))
}

// recovered ends the failure run at level, if one is open, with an Info line
// naming how many Hellos it lost, and clears the run's warning.
func (w *helloSendWarn) recovered(level adjacency.Level) {
	run, failing := w.runs[level]
	if !failing {
		return
	}
	delete(w.runs, level)
	w.log.Info("isis: Hellos go out again on the interface",
		"interface", w.circuit, "level", level.String(), "failed-sends", run.failures)
	w.clearWarning(level)
}

// stop clears the warning of every level still in a failure run, so a removed
// circuit leaves no warning behind. The circuit's Hello goroutine MUST call it
// when the circuit is removed, and MUST send no Hello after it.
func (w *helloSendWarn) stop() {
	for level := range w.runs {
		delete(w.runs, level)
		w.clearWarning(level)
	}
}

// clearWarning queues the clear of the warning observe raised at level. A
// clear the queue or the daemon refuses leaves the warning listed, so it is
// logged at WARN under the same code.
func (w *helloSendWarn) clearWarning(level adjacency.Level) {
	if err := issueQueue.Load().ClearWarning(codeHelloSendFailed, w.subject(level), func(err error) {
		w.warnUncleared(level, err)
	}); err != nil {
		w.warnUncleared(level, err)
	}
}

// warnUncleared logs a clear of the Hello send warning that reached no report
// bus. Like warnUnlisted it runs on either goroutine.
func (w *helloSendWarn) warnUncleared(level adjacency.Level, err error) {
	w.log.Warn("isis: the Hello send warning could not be cleared, so show warnings may still list it",
		"code", codeHelloSendFailed, "interface", w.circuit, "level", level.String(),
		"error", err, "fix", "ze show warnings")
}

// applyCircuitParams writes a committed parameter change into the circuit that is
// already running on ic.Name, so hello-interval, hold-multiplier and priority
// take effect without the circuit being rebuilt. It is the in-place half of
// reconcile; circuitNeedsRebuild names the parameters that cannot be applied this
// way. A name with no live circuit (the transport never opened one) is a no-op.
//
// The engine reads the per-level metric and the per-level election priority from
// e.running on every origination and every election, so those two need no write
// here: reconcile stores the new InterfaceConfig before it calls this.
func (e *engine) applyCircuitParams(ic InterfaceConfig) {
	e.circuitsMu.RLock()
	c := e.circuitByName[ic.Name]
	reload := e.circuitReload[ic.Name]
	e.circuitsMu.RUnlock()
	if c == nil {
		return
	}

	c.SetLevelTimers(levelHelloTimers(ic, adjacency.Level1), levelHelloTimers(ic, adjacency.Level2))
	c.SetPriority(ic.Priority)
	// Wake the Hello sender so the new period replaces the running ticker and an
	// IIH carrying the new holding time goes out now. A full buffer already holds
	// a wake the loop has not consumed, and that wake reads the current values.
	if reload != nil {
		select {
		case reload <- struct{}{}:
		default:
		}
	}
	// The DIS election reads the new priority from e.running. Run it now rather
	// than waiting for the periodic re-election, so the segment converges on the
	// operator's value at commit time. Its "re-originate" answer is discarded
	// because reconcile originates once after the whole diff is applied.
	e.runElection(c)
}

// refreshCircuitProtocols applies node-wide capabilities to every live circuit.
// RFC 1195 Section 4.4: "Thus, the value of the \"protocols supported\" field must
// be identical on every link (i.e., for any one router running IS-IS, all of the
// Hellos and LSPs transmitted by it must contain the same \"protocols supported\" values)."
// The caller MUST invoke this after replacing the configuration on reload.
func (e *engine) refreshCircuitProtocols() {
	e.mu.Lock()
	protocols := e.cfg.Protocols()
	e.mu.Unlock()
	e.circuitsMu.RLock()
	defer e.circuitsMu.RUnlock()
	for name, c := range e.circuitByName {
		c.SetProtocols(protocols)
		select {
		case e.circuitReload[name] <- struct{}{}:
		default:
		}
	}
}

// buildCircuit constructs an adjacency circuit for an opened interface, pulling
// the resolved ifindex / source MAC / MTU from the transport and the System ID /
// area addresses from the active config. Returns nil when the transport has no
// open circuit. The publisher MUST check the returned raw identity under
// circuitsMu before binding it: retirement can follow this metadata snapshot.
func (e *engine) buildCircuit(ic InterfaceConfig) (*circuit.Circuit, transport.CircuitID) {
	ifindex, hwaddr, _, raw, ok := e.transport.CircuitInfo(ic.Name)
	if !ok {
		return nil, transport.CircuitID{}
	}

	e.mu.Lock()
	sysID := e.cfg.SystemID
	areas := areaAddresses(e.cfg.NETs)
	protocols := e.cfg.Protocols()
	var net types.NET
	if len(e.cfg.NETs) > 0 {
		net = e.cfg.NETs[0]
	}
	e.mu.Unlock()

	kind := adjacency.KindBroadcast
	if ic.CircuitType == CircuitPointToPoint {
		kind = adjacency.KindP2P
	}

	cfg := circuit.Config{
		Name:           ic.Name,
		IfIndex:        ifindex,
		SystemID:       sysID,
		NET:            net,
		SNPA:           adjacency.SNPA(hwaddr),
		Areas:          areas,
		IPv4:           interfaceIPv4(ic),
		Protocols:      protocols,
		IPv6LinkLocal:  interfaceIPv6LinkLocal(ic),
		Kind:           kind,
		Levels:         circuitLevels(ic.Level),
		Level1:         levelHelloTimers(ic, adjacency.Level1),
		Level2:         levelHelloTimers(ic, adjacency.Level2),
		Priority:       ic.Priority,
		LocalCircuitID: localCircuitID(ifindex),
	}
	c := circuit.New(cfg, e.transport, time.Now)
	if e.sink != nil {
		c.SetEventSink(e.sink)
	}
	// Install the per-interface (IIH) authentication signer (isis-10), with or
	// without a key chain. It reads the live key store at each Hello, so a chain a
	// later commit adds needs no call here.
	e.installCircuitSigner(c)
	// On an adjacency transition, refresh the metrics AND re-originate the node's
	// own LSP set: an Up neighbor must appear in TLV 22, a lost one must be
	// withdrawn (the Wiring Test: adjacency Up -> origination -> store -> SRM).
	// On a P2P circuit reaching Up, also send the initial CSNP to synchronize the
	// two LSDBs fast (isis-7, AC-11): the onUp closure captures the interface name
	// so the flooder can source a CSNP on exactly that circuit at the Up level.
	name := ic.Name
	c.SetTransitionHooks(
		func(level adjacency.Level) {
			e.publishAdjMetrics()
			// Run the per-level DIS election BEFORE re-originating the own LSP so a
			// new pseudo-node (and the star encoding) is in place when the own LSP is
			// rebuilt (isis-8). On a P2P circuit runElection is a no-op.
			e.runElection(c)
			e.originate()
			// A neighbor can change its protocol set without changing our LSP.
			e.triggerSPF()
			e.onAdjacencyUpFlood(name, level)
		},
		func(adjacency.Level) {
			e.publishAdjMetrics()
			e.runElection(c)
			e.originate()
		},
	)
	return c, raw
}

// onCircuitUp is the transport OnCircuitUp callback: a previously enabled
// interface reopened its raw socket on link-up, link-appeared, or periodic
// rescan. It re-publishes the engine circuit binding and Hello+sweep worker,
// refreshes connected prefixes, and re-originates the own LSPs. During initial
// openCircuit, e.running[name] is set after HandleLinkUp returns, so onCircuitUp
// returns early and openCircuit launches the worker directly. During
// closeCircuit, DisableInterface retires the raw circuit before returning, so
// raw.IsOpen is false. MUST NOT acquire e.lifecycleMu (openCircuit invokes
// HandleLinkUp synchronously while holding e.lifecycleMu).
func (e *engine) onCircuitUp(name string, raw transport.CircuitID) {
	if e.closed.Load() {
		return
	}
	if !raw.IsOpen() {
		return
	}
	e.mu.Lock()
	ic, ok := e.running[name]
	e.mu.Unlock()
	if !ok {
		return
	}
	if !e.launchCircuitGoroutineForRaw(ic, raw) {
		return
	}
	e.refreshConnectedPrefixes()
	e.originate()
}

// onCircuitMoved is the transport OnCircuitMoved callback: an already-open
// circuit rebound to a new kernel control device ifindex (such as a recreated
// VPP LCP TAP) without going down. It re-keys the engine's ifindex binding from
// oldIfIndex to newIfIndex with newID under circuitLifecycleMu and circuitsMu
// while keeping the running *circuit.Circuit's adjacency table, localCircuitID,
// SNPA, and Hello schedules unchanged so existing adjacencies survive.
func (e *engine) onCircuitMoved(oldIfIndex, newIfIndex int, name string, oldID, newID transport.CircuitID) {
	if e.closed.Load() {
		return
	}
	if !newID.IsOpen() {
		return
	}
	e.circuitLifecycleMu.Lock()
	defer e.circuitLifecycleMu.Unlock()

	e.circuitsMu.Lock()
	defer e.circuitsMu.Unlock()

	binding, found := e.circuits[oldIfIndex]
	if !found {
		return
	}
	if binding.raw != oldID {
		return
	}
	if binding.circuit == nil {
		return
	}
	if binding.circuit.Name() != name {
		return
	}
	delete(e.circuits, oldIfIndex)
	binding.circuit.SetIfIndex(newIfIndex)
	e.circuits[newIfIndex] = circuitBinding{circuit: binding.circuit, raw: newID}
}

// onCircuitDown is the transport OnCircuitDown callback: a link went down or the
// interface was disabled (closeCircuit -> DisableInterface routes here too). It
// stops the per-circuit hello+sweep goroutine, tears down every adjacency on the
// circuit (emitting session-down), and removes the circuit from the maps. Closing
// the stop channel here is what bounds the goroutine's lifetime to the circuit's:
// without it the worker leaked, kept sending Hellos on a gone circuit, and a
// reopen would stack a second goroutine on the same interface. The callback
// MUST compare the raw identity under circuitsMu, the publication mutex used by
// launchCircuitGoroutine, before retiring a binding or its worker.
// Retirement MUST hold circuitLifecycleMu through the worker join and all
// name-scoped cleanup, paired with publication retaining it through admission.
// closeCircuit MUST join that mutex after transport disable so a binding
// already removed here cannot let replacement raw transport open before exit.
// circuitsMu is released before waiting or calling reentrant transition hooks.
func (e *engine) onCircuitDown(ifindex int, name string, raw transport.CircuitID) {
	e.circuitLifecycleMu.Lock()
	defer e.circuitLifecycleMu.Unlock()

	e.circuitsMu.Lock()
	binding, found := e.circuits[ifindex]
	if !found {
		// If a concurrent link-down closed the replacement handle after a rebind
		// swapped transport state but before onCircuitMoved re-keyed e.circuits,
		// the binding is still under the retired predecessor's ifindex and both
		// raw identities are already closed.
		if existing := e.circuitByName[name]; existing != nil {
			if prev, ok := e.circuits[existing.IfIndex()]; ok {
				if !prev.raw.IsOpen() {
					if !raw.IsOpen() {
						ifindex = existing.IfIndex()
						binding = prev
						found = true
					}
				}
			}
		}
	}
	if !found {
		e.circuitsMu.Unlock()
		return
	}
	if binding.raw != raw {
		e.circuitsMu.Unlock()
		return
	}
	c := binding.circuit
	if stop, ok := e.circuitStop[name]; ok {
		close(stop)
		delete(e.circuitStop, name)
	}
	done := e.circuitDone[name]
	delete(e.circuitDone, name)
	delete(e.circuitReload, name)
	delete(e.circuits, ifindex)
	delete(e.circuitByName, name)
	e.circuitsMu.Unlock()
	if done != nil {
		<-done
	}
	if c != nil {
		c.Teardown()
		e.publishAdjMetrics()
		// Drop the circuit's SRM/SSN flags from every LSP (isis-6: flags cleared
		// on circuit removal). Purge any pseudo-node LSP this node originated as the
		// DIS on the gone circuit and clear its recorded pseudo-node (isis-8, R-2) so
		// no phantom node lingers, then re-originate so the lost adjacency / star
		// entry leaves TLV 22.
		e.clearCircuitFlags(name)
		e.clearCircuitDIS(name)
		e.originate()
	}
}

// publishAdjMetrics recomputes the adjacency gauges from every live circuit. It
// resets the per-(level,interface) up gauge and the per-level total, then sums
// across circuits. Cheap (circuit count is small) and called on every transition
// and sweep so the gauges track the live state.
func (e *engine) publishAdjMetrics() {
	e.circuitsMu.RLock()
	circuits := make([]*circuit.Circuit, 0, len(e.circuitByName))
	for _, c := range e.circuitByName {
		circuits = append(circuits, c)
	}
	e.circuitsMu.RUnlock()

	upByLevelIface := map[[2]string]int{}
	totalByLevel := map[string]int{}
	for _, c := range circuits {
		for _, row := range c.Table().Snapshot() {
			totalByLevel[row.Level]++
			if row.State == adjacency.StateUp.String() {
				upByLevelIface[[2]string{row.Level, c.Name()}]++
			}
		}
	}
	inst := e.metricInstance()
	e.mu.Lock()
	adjUp := e.adjUp
	adjTotal := e.adjTotal
	for key := range upByLevelIface {
		e.publishedAdjUp[key] = struct{}{}
	}
	allKeys := make([][2]string, 0, len(e.publishedAdjUp))
	for key := range e.publishedAdjUp {
		allKeys = append(allKeys, key)
	}
	e.mu.Unlock()
	for _, key := range allKeys {
		adjUp.With(key[0], key[1], inst).Set(float64(upByLevelIface[key]))
	}
	adjTotal.With(tokenLevel1, inst).Set(float64(totalByLevel[tokenLevel1]))
	adjTotal.With(tokenLevel2, inst).Set(float64(totalByLevel[tokenLevel2]))
}

// neighborRow is one `show isis neighbor` entry across live circuits.
type neighborRow struct {
	Interface  string `json:"interface"`
	SystemID   string `json:"system-id"`
	SNPA       string `json:"snpa,omitempty"`
	Level      string `json:"level"`
	State      string `json:"state"`
	IPv4       string `json:"ipv4"`
	IPv6       string `json:"ipv6"`
	HoldTime   uint16 `json:"hold-time"`
	HoldExpiry int64  `json:"hold-expiry-unix"`
}

// neighborSnapshot returns the merged `show isis neighbor` view across every
// live circuit (the snapshot API consumed by spec-isis-13). Each row carries the
// interface plus the per-neighbor fields. It reads each circuit's table under
// the table read lock and never exposes a live pointer.
func (e *engine) neighborSnapshot(systemID string) []any {
	e.circuitsMu.RLock()
	circuits := make([]*circuit.Circuit, 0, len(e.circuitByName))
	for _, c := range e.circuitByName {
		circuits = append(circuits, c)
	}
	e.circuitsMu.RUnlock()
	slices.SortFunc(circuits, func(a, b *circuit.Circuit) int {
		if a.Name() < b.Name() {
			return -1
		}
		if a.Name() > b.Name() {
			return 1
		}
		return 0
	})

	out := make([]any, 0)
	for _, c := range circuits {
		for _, row := range c.Table().Snapshot() {
			if systemID != "" && row.SystemID != systemID {
				continue
			}
			out = append(out, neighborRow{
				Interface:  c.Name(),
				SystemID:   row.SystemID,
				SNPA:       row.SNPA,
				Level:      row.Level,
				State:      row.State,
				IPv4:       row.IPv4,
				IPv6:       row.IPv6,
				HoldTime:   row.HoldTime,
				HoldExpiry: row.HoldExpiry,
			})
		}
	}
	return out
}

// areaAddresses extracts the distinct area addresses from the configured NETs
// (each NET's area portion). These are originated in TLV 1 and used for the L1
// area match (ISO/IEC 10589 section 8.2.2).
func areaAddresses(nets []types.NET) []types.AreaID {
	out := make([]types.AreaID, 0, len(nets))
	for _, n := range nets {
		area := n.AreaID()
		if !containsArea(out, area) {
			out = append(out, area)
		}
	}
	return out
}

// containsArea reports whether areas already holds a, by value equality.
func containsArea(areas []types.AreaID, a types.AreaID) bool {
	return slices.ContainsFunc(areas, a.Equal)
}

// circuitLevels maps a configured interface level to the adjacency levels the
// circuit forms at.
func circuitLevels(l Level) []adjacency.Level {
	switch l {
	case LevelL1:
		return []adjacency.Level{adjacency.Level1}
	case LevelL2:
		return []adjacency.Level{adjacency.Level2}
	case LevelL1L2:
		return []adjacency.Level{adjacency.Level1, adjacency.Level2}
	default:
		panic("BUG: invalid configured IS-IS level")
	}
}

// levelHelloTimers resolves the Hello timers a circuit runs at a level: the
// per-level `hello-interval` / `hold-multiplier` override when the operator set
// one, else the circuit-wide leaf, else the YANG default. It is the only place
// the override is read, so the circuit-wide value and the per-level value are
// merged once (it mirrors levelMetric and disPriority, which resolve the metric
// and the DIS priority the same way).
//
// A zero override means "not set": ze-isis-conf.yang bounds both leaves away
// from zero (hello-interval 1..65535, hold-multiplier 1..255), so no committed
// config can ask for one.
func levelHelloTimers(ic InterfaceConfig, level adjacency.Level) circuit.LevelTimers {
	t := circuit.LevelTimers{HelloInterval: ic.HelloInterval, HoldMult: ic.HoldMult}
	override := ic.Level1
	if level == adjacency.Level2 {
		override = ic.Level2
	}
	if override.HelloInterval > 0 {
		t.HelloInterval = override.HelloInterval
	}
	if override.HoldMult > 0 {
		t.HoldMult = override.HoldMult
	}
	// An InterfaceConfig from the parser carries the YANG defaults; one built in
	// Go may carry none, and a zero period would panic the Hello ticker.
	if t.HelloInterval == 0 {
		t.HelloInterval = DefaultHelloInterval
	}
	if t.HoldMult == 0 {
		t.HoldMult = DefaultHoldMultiplier
	}
	return t
}

// advertisesIPv6 reports whether an interface contributes IPv6 addresses and
// prefixes. Config.Protocols combines enabled interfaces into the identical
// node-wide Protocols Supported option sent on every circuit and LSP.
func advertisesIPv6(ic InterfaceConfig) bool {
	return slices.Contains(ic.AddressFamily, "ipv6-unicast")
}

// localCircuitID derives the 1-octet local circuit ID from the ifindex (the
// low octet). ISO/IEC 10589 assigns a per-circuit ID locally; the ifindex low
// octet is a stable, unique-enough value within one node for the P2P IIH and
// TLV 240. A future spec may assign IDs explicitly.
func localCircuitID(ifindex int) uint8 { return uint8(ifindex) }

// AddrInfo.Family values returned by the iface resolver, used by the
// interface-address helpers below to split v4 / v6.
const (
	familyIPv4 = "ipv4"
	familyIPv6 = "ipv6"
)

// interfaceIPv4 returns the interface's primary IPv4 address for TLV 132
// origination, resolved via the iface resolver (which maps the logical IS-IS
// interface name to its OS device). It returns an invalid address when the
// interface has no IPv4 or cannot be read; the Hello then omits TLV 132. The
// per-interface config carries no address today, so the OS is the source of
// truth for the interface address.
func interfaceIPv4(ic InterfaceConfig) netip.Addr {
	addrs, err := iface.Addresses(ic.Name)
	if err != nil {
		return netip.Addr{}
	}
	for _, a := range addrs {
		if a.Family != familyIPv4 {
			continue
		}
		if addr, perr := netip.ParseAddr(a.Address); perr == nil && addr.Is4() {
			return addr
		}
	}
	return netip.Addr{}
}

// interfaceIPv6LinkLocal returns the interface's IPv6 LINK-LOCAL address (fe80::)
// for TLV 232 origination in the IIH (RFC 5308 sec 3: a Hello carries only
// link-local addresses), resolved via the iface resolver. It returns an invalid
// address when the interface has no IPv6 link-local address or cannot be read; the IIH then
// omits TLV 232 (isis-12). The link-local address is the IPv6 SPF next-hop a
// neighbor advertises to us.
func interfaceIPv6LinkLocal(ic InterfaceConfig) netip.Addr {
	if !advertisesIPv6(ic) {
		return netip.Addr{}
	}
	addrs, err := iface.Addresses(ic.Name)
	if err != nil {
		return netip.Addr{}
	}
	for _, a := range addrs {
		if a.Family != familyIPv6 || !a.LinkLocal {
			continue
		}
		if addr, perr := netip.ParseAddr(a.Address); perr == nil && addr.Is6() {
			return addr.WithZone("") // strip any scope; the ifindex is carried separately
		}
	}
	return netip.Addr{}
}

// interfaceIPv6Prefixes returns the named interface's connected NON-LINK-LOCAL
// IPv6 prefixes (network-masked) for TLV 236 advertisement (isis-12). Link-local
// (fe80::/10) prefixes are excluded (RFC 5308 sec 2: link-local prefixes MUST NOT
// be advertised in TLV 236). A missing interface or read error yields an empty
// slice. Mirrors interfaceIPv4Prefixes for IPv6.
func interfaceIPv6Prefixes(name string) []netip.Prefix {
	addrs, err := iface.Addresses(name)
	if err != nil {
		return nil
	}
	out := make([]netip.Prefix, 0, len(addrs))
	for _, a := range addrs {
		if a.Family != familyIPv6 || a.LinkLocal {
			continue // RFC 5308 sec 2: no link-local prefixes in TLV 236
		}
		addr, perr := netip.ParseAddr(a.Address)
		if perr != nil || !addr.Is6() {
			continue
		}
		p := netip.PrefixFrom(addr.WithZone(""), a.PrefixLength)
		if !p.IsValid() {
			continue
		}
		out = append(out, p.Masked())
	}
	return out
}

// interfaceIPv6NonLinkLocal returns the interface's NON-LINK-LOCAL IPv6 host
// addresses for the LSP TLV 232 (RFC 5308 sec 3: an LSP carries only
// non-link-local addresses). Mirrors interfaceIPv6LinkLocal but for the LSP
// scope. A missing interface or read error yields an empty slice.
func interfaceIPv6NonLinkLocal(name string) []netip.Addr {
	addrs, err := iface.Addresses(name)
	if err != nil {
		return nil
	}
	out := make([]netip.Addr, 0, len(addrs))
	for _, a := range addrs {
		if a.Family != familyIPv6 || a.LinkLocal {
			continue
		}
		addr, perr := netip.ParseAddr(a.Address)
		if perr != nil || !addr.Is6() {
			continue
		}
		out = append(out, addr.WithZone(""))
	}
	return out
}
