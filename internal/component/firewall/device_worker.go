// Design: docs/architecture/firewall/README.md -- the rules are loaded again when an interface has another device
// Related: binding.go -- bindTables, which finds the devices of a look
// Related: binding_report.go -- deviceDoubts, what a look could not tell
// Related: reapply.go -- ReapplyBackendWithCause, the pass that a look starts
// Related: engine.go -- runEngine, which starts and stops the worker
// Related: sourced_restore.go -- registerRestore, which wakes it at the end of a commit

package firewall

import (
	"errors"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	ifaceevents "github.com/ze-software/ze/internal/core/iface/events"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/sdk"
	"github.com/ze-software/ze/pkg/ze"
)

// deviceLookInterval is how often the worker looks with no event. The resolver of the
// interfaces drops what it knew at the same event that wakes the worker, and can do so after
// the look. The interface component also hears of the end of a commit after the firewall. The
// next tick finds what such a look missed. A test replaces it.
var deviceLookInterval = 5 * time.Second

// deviceLookRest is the least time between the end of a look and the next one that an event
// starts. On a router where many sessions connect again, the events would otherwise keep the
// worker looking without a pause. The end of a commit does not wait for it, because the rules
// are right within a second of it. A test replaces it.
var deviceLookRest = time.Second

// refusedLoadTicks is how many ticks pass before rules that the dataplane refused are loaded
// again for the same devices: 30 seconds.
const refusedLoadTicks = 6

const reapplyDeviceFix = "correct what the error names. Ze then loads the rules by itself, and a commit loads them at once"

// deviceEvents are the events after which an interface can have another device, or none. A
// device that is deleted comes as down.
var deviceEvents = []string{ifaceevents.EventCreated, ifaceevents.EventUp, ifaceevents.EventDown}

// deviceWorker loads the tables of every owner again when an interface that the running ones
// name has another device. It is one goroutine, which lives as long as the firewall engine:
// startDeviceWorker starts it, and the engine MUST call stop and then wait. lookSoon,
// lookAfterCommit and stop are safe for concurrent use.
type deviceWorker struct {
	// wake has one slot: a look that has not started yet sees what every event before it did.
	wake        chan struct{}
	commitEnded chan struct{} // One slot too. Its look does not wait for a rest.
	ending      chan struct{}
	done        chan struct{}
	stopOnce    sync.Once
	unsubscribe []func()
	refused     *refusedLoad // Of the goroutine alone.
}

// heldRules is what the dataplane holds after loads that failed (Backend.Apply). A later value
// is the worse one.
type heldRules uint8

const (
	heldUnspecified heldRules = iota
	heldBefore                // The tables of LastApplied.
	heldUnknown               // Those, or the ones that were tried: the answer did not come.
	heldLost                  // Neither for certain.
)

func heldAfter(err error) heldRules {
	if errors.Is(err, sdk.ErrRunningConfigLost) {
		return heldLost
	}
	if IsMissingAnswer(err) {
		return heldUnknown
	}
	return heldBefore
}

// refusedLoad is the last try, when the dataplane did not take it.
type refusedLoad struct {
	load      uint64   // The running tables then, by their number in loadCount.
	tried     []Table  // Those tables with the devices that were tried.
	names     []string // The interfaces whose device differed.
	held      heldRules
	ticksLeft int // Until the next try.
	problem   string
	finding   ReapplyFinding
}

// startDeviceWorker starts the worker of one run of the engine. bus is nil in a process with no
// event bus, and the worker then looks at each tick and at the end of each commit.
func startDeviceWorker(bus ze.EventBus) *deviceWorker {
	w := &deviceWorker{
		wake:        make(chan struct{}, 1),
		commitEnded: make(chan struct{}, 1),
		ending:      make(chan struct{}),
		done:        make(chan struct{}),
	}
	if bus != nil {
		for _, event := range deviceEvents {
			w.unsubscribe = append(w.unsubscribe, bus.Subscribe(ifaceevents.Namespace, event, func(any) { w.lookSoon() }))
		}
	}
	go w.run(time.NewTicker(deviceLookInterval), deviceLookRest)
	return w
}

// stop tells the worker to end. It does not wait for a look in progress, which can read the
// interfaces for seconds, so that the engine flushes its tables at once. A load that the look
// still starts is one more reconcile of the registry, and does nothing once the backend is
// closed. The engine MUST call wait after it. A second call does nothing.
func (w *deviceWorker) stop() {
	w.stopOnce.Do(func() {
		for _, end := range w.unsubscribe {
			end()
		}
		close(w.ending)
	})
}

// wait returns when the worker has ended. It MUST be called when the engine returns, and it
// calls stop itself, for an engine that returns before it did.
func (w *deviceWorker) wait() {
	w.stop()
	<-w.done
}

// lookSoon wakes the worker, after its rest when it has just looked.
func (w *deviceWorker) lookSoon() { requestLook(w.wake) }

// lookAfterCommit wakes the worker at once.
func (w *deviceWorker) lookAfterCommit() { requestLook(w.commitEnded) }

func requestLook(slot chan<- struct{}) {
	select {
	case slot <- struct{}{}:
	default: // A look that has not started is waiting already.
	}
}

// run loops until stop. An event that comes during a rest stays in the slot of wake, and
// starts a look at the end of the rest. The end of a commit does not wait for it.
func (w *deviceWorker) run(ticker *time.Ticker, rest time.Duration) {
	defer close(w.done)
	defer ticker.Stop()
	defer w.forgetRefusal()
	wake := w.wake
	var rested <-chan time.Time
	for {
		select {
		case <-w.ending:
			return
		case <-wake:
			w.look()
			wake, rested = nil, time.After(rest)
		case <-w.commitEnded:
			w.look()
			wake, rested = nil, time.After(rest)
		case <-rested:
			wake, rested = w.wake, nil
		case <-ticker.C:
			w.tick()
		}
	}
}

func (w *deviceWorker) tick() {
	if w.refused != nil {
		w.refused.ticksLeft--
	}
	w.look()
}

// look compares the devices of the running tables with those that their interfaces have now,
// and loads the tables again when one differs. It asks without reconcileMu, so no load and no
// commit waits for its questions. Another pass can therefore run meanwhile: then this look
// finds a difference that is gone, and its load writes nothing, or the next look finds one.
//
// It also loads the tables when a flowtable device went. The backend finds them equal and
// writes nothing, and the binding then says that the device is gone. Without that, a device
// that comes back with the index that it had would be no difference, and a kernel before v6.16
// does not put it back by itself.
//
// It reports what it could not tell, because those rules run. So an operator reads of a second
// card with the same MAC address when the card comes, and not at the next commit.
func (w *deviceWorker) look() {
	if LastQueuedReason() != QueuedNone {
		return // The pass that ends the queue finds the devices.
	}
	backend := ActiveBackendName()
	if backend == "" {
		return
	}
	if settling, ok := GetBackend().(SettlingBackend); ok && !settling.InterfacesSettled() {
		return // The pass that follows the restored interfaces binds them.
	}
	load := loadCount.Load() // Before the tables, so a pass between the two makes this look the older one.
	running := LastApplied()
	looked := slices.Clone(running)
	doubts := bindTables(looked, running, backend)
	doubts.load = load
	doubts.lost = nil // The pass that loads the rules says it.
	doubts.report()

	names := movedInterfaces(running, looked)
	if w.refused.owesLoad(load) {
		names = slices.Compact(slices.Sorted(slices.Values(slices.Concat(names, w.refused.names))))
	}
	if len(names) == 0 {
		w.forgetRefusal()
		return
	}
	if w.refused.waits(load, looked) {
		return
	}
	select {
	case <-w.ending:
		return
	default: // The engine runs.
	}
	w.reload(backend, load, looked, names)
}

// movedInterfaces answers the interfaces whose device in looked is not what running says,
// sorted. Both hold the same tables in the same order.
func movedInterfaces(running, looked []Table) []string {
	moved := make(map[string]struct{})
	for i := range looked {
		for name, now := range looked[i].Binding {
			if running[i].Binding[name] != now {
				moved[name] = struct{}{}
			}
		}
	}
	return slices.Sorted(maps.Keys(moved))
}

// owesLoad reports whether the dataplane can hold other tables than the running ones, so that
// they MUST be loaded even when each interface has its device again. A pass that succeeded
// since settled that. A nil r refused nothing.
func (r *refusedLoad) owesLoad(load uint64) bool {
	if r == nil {
		return false
	}
	if r.load != load {
		return false
	}
	return r.held > heldBefore
}

// waits reports whether these very tables failed less than 30 seconds ago. Lost rules do not
// wait, because the router can be open. A nil r refused nothing.
func (r *refusedLoad) waits(load uint64, looked []Table) bool {
	if r == nil {
		return false
	}
	if r.held == heldLost {
		return false
	}
	if r.ticksLeft <= 0 {
		return false
	}
	if r.load != load {
		return false
	}
	return slices.EqualFunc(r.tried, looked, func(tried, now Table) bool {
		return bindingEqual(tried.Binding, now.Binding)
	})
}

// reload runs one pass of every owner's tables, which binds them again. A failure is raised
// under codeDoctorFirewallReapply, and logged once while it stays the same. names MUST NOT be
// empty.
func (w *deviceWorker) reload(backend string, load uint64, looked []Table, names []string) {
	said, held := "", heldUnspecified
	if w.refused != nil && w.refused.load == load {
		said, held = w.refused.problem, w.refused.held
	}
	refused := &refusedLoad{load: load, tried: looked, names: names, ticksLeft: refusedLoadTicks}
	err := ReapplyBackendWithCause(backend, ReapplyCause{ReportFailure: func(err error) ReapplyFinding {
		// A refusal leaves what was there before it, which an earlier failure can have made
		// unknown.
		refused.held = max(held, heldAfter(err))
		refused.problem = refusedLoadProblem(backend, names, refused.held, err)
		refused.finding = ReapplyFinding{Source: reportSourceFirewall, Code: codeDoctorFirewallReapply, Subject: names[0]}
		if refused.problem != said {
			loggerPtr.Load().Error("firewall: "+refused.problem,
				"backend", backend, "interfaces", strings.Join(names, ", "), "error", err,
				"code", codeDoctorFirewallReapply, "fix", reapplyDeviceFix)
		}
		report.RaiseWarningFix(reportSourceFirewall, codeDoctorFirewallReapply, names[0],
			report.FitMessage(refused.problem), reapplyDeviceFix)
		return refused.finding
	}})
	if err == nil {
		w.refused = nil // The pass took the finding back.
		return
	}
	w.refused = refused
	if refused.held == heldLost && held != heldLost {
		w.lookSoon() // Once more at once, and then at each look.
	}
}

// forgetRefusal takes the finding back when nothing is left to load.
func (w *deviceWorker) forgetRefusal() {
	if w.refused == nil {
		return
	}
	withdrawReapplyFinding(w.refused.finding)
	w.refused = nil
}

// refusedLoadProblem says, for the operator, what the rules do after a load that failed with
// err, when the dataplane holds held.
func refusedLoadProblem(backend string, names []string, held heldRules, err error) string {
	var tb textbuf.Buffer
	tb.Str("the device of interface ").Join(names, ", ").Str(" changed, and the ").Str(backend).Str(" dataplane ")
	switch held {
	case heldLost:
		tb.Str("lost its firewall rules when Ze loaded them again, so traffic can pass that they stop. Ze tries again every 5 seconds: ")
	case heldUnknown:
		tb.Str("gave no answer when Ze loaded the rules again, so they can act on the device from before or on the new one. Ze tries again every 30 seconds: ")
	case heldBefore:
		tb.Str("refused the rules when Ze loaded them again, so they still act on the device from before. Ze tries again every 30 seconds: ")
	case heldUnspecified:
		panic("BUG: firewall: a load that failed without saying what the dataplane holds")
	default:
		panic("BUG: firewall: unknown heldRules")
	}
	return tb.Err(CauseOf(err)).String()
}
