// Design: docs/architecture/ospf/ospf-12-auth.md -- the durable boot count is got outside the start gates.
// Related: state.go -- initializeState asks for the count, incrementBootCount is the write.
// Related: auth_keystore.go -- authStore refuses to sign until it holds the count.
// Related: instance.go -- startHeldInterfaces starts the interfaces that waited for it.
// RFC: standards/rfc/short/rfc7474.md (Section 2, the boot count and its wrap)
package ospf

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"strings"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/component/plugin/issuequeue"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/zefs"
)

// codeOSPFBootCountPending is the warning raised while interfaces send nothing because
// ze has not saved the boot count they sign with.
const codeOSPFBootCountPending = "doctor-ospf-boot-count-pending"

const (
	// bootCountCheckTimeout is how long the read of the saved count may take in a start or a
	// reload. A read that takes longer refuses nothing: the worker goes on. It bounds the
	// wait of a forked OSPF only. In the daemon's own process the read runs to its end, and
	// an answer that comes late is dropped.
	bootCountCheckTimeout = time.Second
	// bootCountReportAfter is how long one save may take before the operator is told.
	bootCountReportAfter = 5 * time.Second
	// bootCountRetryMin and bootCountRetryMax bound the wait after a failed save. The
	// wait doubles from the first to the second, and the retries end with the engine.
	bootCountRetryMin = time.Second
	bootCountRetryMax = time.Minute
)

// errBootCountPending refuses a new boot count that the daemon has not saved yet.
var errBootCountPending = errors.New("the next boot count is not saved yet")

// bootCounter gets durable RFC 7474 boot counts for one standalone engine or for
// every OSPFv2 engine in the single OSPF plugin process: the first router-global
// count on boot, and one more each time an interface uses up its low word. A save
// is a disk write that nobody can cut short, so it runs on one worker, and neither
// the plugin start, the routing activation, a config apply nor a signer waits for
// it.
//
// start and next wake the worker, with at most one request unanswered, and the first
// request starts it. detach drops one engine (stopping the worker as well when
// standalone); stop ends a shared process-wide worker. Neither joins the worker,
// because the write in progress may outlast shutdown: once detach or stop has
// returned, the worker does nothing more to the detached engine(s), and it exits
// when that write answers.
//
// Safe for concurrent use. Lock order: effects, then engine.mu, then authStore.mu,
// then mu.
type bootCountWaiter struct {
	delivered bool
	// reported is the subject of the warning on the report bus, "" when there is none.
	reported string
}

type bootCounter struct {
	ctx        context.Context
	cancel     context.CancelFunc
	standalone bool
	wake       chan struct{}

	// effects is held for everything the worker does to engines and to the report
	// bus, so detach and stop exclude it.
	effects sync.Mutex
	stopped bool
	engines map[*engine]*bootCountWaiter
	// late says why the count asked for is late, as the warning words it. It is "" while
	// nothing is late.
	late string

	mu      sync.Mutex
	state   stateClient
	running bool
	// asked is set while a request is unanswered.
	asked bool
	// held is set once the router-global first count is saved.
	held bool
	// current is the latest durably saved boot count when held is set.
	current uint32
	// reserve is a saved count the signer has not taken yet, when reserved is set.
	reserve  uint32
	reserved bool
}

// newBootCounter constructs a standalone bootCounter owned by a single engine
// (used by unit tests constructing engines directly outside ospfRuntime).
func newBootCounter() *bootCounter {
	ctx, cancel := context.WithCancel(context.Background())
	return &bootCounter{
		ctx:        ctx,
		cancel:     cancel,
		standalone: true,
		wake:       make(chan struct{}, 1),
		engines:    make(map[*engine]*bootCountWaiter),
	}
}

// newSharedBootCounter constructs one process-wide bootCounter shared across all
// vrfOSPF and RFC 6549 OSPFv2 engines so zefs.KeyOSPFAuthBootCount increments
// once per router boot (RFC 7474 Section 2, spec-vrf-4f AC-8).
func newSharedBootCounter(state stateClient) *bootCounter {
	ctx, cancel := context.WithCancel(context.Background())
	return &bootCounter{
		ctx:     ctx,
		cancel:  cancel,
		state:   state,
		wake:    make(chan struct{}, 1),
		engines: make(map[*engine]*bootCountWaiter),
	}
}

// start registers e for the router's durable boot count and does not wait for a
// disk write. A newly registered engine verifies the saved boot count via the
// read-only checkSavedBootCount before joining, so a store that became corrupt
// or unavailable after boot is caught immediately on reload/undo. Once checked,
// if the count is already held, e receives it immediately without sending a
// second global increment; if a write is already in flight, e joins the waiters.
//
// It answers an error when a read of the saved count shows that no save can work: the
// store is unavailable or unreadable, or the count is corrupt or used up. A save that
// fails for another reason shows only in the write, so the worker reports it and tries
// again while the interfaces stay silent.
func (b *bootCounter) start(e *engine) error {
	b.effects.Lock()
	if b.stopped {
		b.effects.Unlock()
		return nil
	}
	w, known := b.engines[e]
	if !known {
		w = &bootCountWaiter{}
		b.engines[e] = w
	}
	alreadyDelivered := w.delivered
	b.mu.Lock()
	asked := b.asked
	if b.state == nil && e.state != nil {
		b.state = e.state
	}
	state := b.state
	b.mu.Unlock()
	if alreadyDelivered {
		b.effects.Unlock()
		return nil
	}
	if known && asked {
		if b.late != "" {
			b.warnEngine(e, w)
		}
		b.effects.Unlock()
		return nil
	}
	b.effects.Unlock()

	if state == nil {
		state = e.state
	}
	err := checkSavedBootCount(b.ctx, state)
	if err != nil && !errors.Is(err, context.DeadlineExceeded) {
		b.effects.Lock()
		if existing, ok := b.engines[e]; ok && !existing.delivered {
			b.clearEngineReport(e, existing)
			delete(b.engines, e)
		}
		b.effects.Unlock()
		return fmt.Errorf("ospf: initialize durable boot count: %w", err)
	}

	b.effects.Lock()
	if b.stopped {
		b.effects.Unlock()
		return nil
	}
	b.mu.Lock()
	held := b.held
	current := b.current
	asked = b.asked
	b.mu.Unlock()
	if held {
		if existing, ok := b.engines[e]; ok && !existing.delivered {
			existing.delivered = true
			e.auth.setBootCount(current, b.next)
			e.startHeldInterfaces()
		}
		b.effects.Unlock()
		return nil
	}
	if asked {
		if existing, ok := b.engines[e]; ok && b.late != "" {
			b.warnEngine(e, existing)
		}
		b.effects.Unlock()
		return nil
	}
	b.effects.Unlock()

	b.requestInitial(state)
	if errors.Is(err, context.DeadlineExceeded) {
		b.reportSlowRead()
	}
	return nil
}

// checkSavedBootCount reads the saved count and refuses one that cannot be raised. An
// absent count is fine: the first increment creates it.
func checkSavedBootCount(ctx context.Context, client stateClient) error {
	ctx, cancel := context.WithTimeout(ctx, bootCountCheckTimeout)
	defer cancel()
	data, found, err := client.StateGet(ctx, zefs.KeyOSPFAuthBootCount.Key())
	if err != nil {
		return err
	}
	// refuse-by-default: guards bootCounter -- no saved count is the first use, and the first increment creates it
	if !found {
		return nil
	}
	if len(data) != 4 {
		return &rpc.StateError{Status: rpc.StateCorrupt, Message: "the saved OSPF boot count is not four bytes long"}
	}
	if binary.BigEndian.Uint32(data) == math.MaxUint32 {
		return &rpc.StateError{Status: rpc.StatePersistFailed, Message: "the saved OSPF boot count is used up and cannot go higher"}
	}
	return nil
}

// next answers the boot count that follows the one in use, and asks for it when the
// daemon has not saved one. The signer calls it again for its next packet. It never
// waits, because the signer holds the key store's lock.
func (b *bootCounter) next() (uint32, error) {
	b.mu.Lock()
	ready := b.reserved
	count := b.reserve
	b.reserved = false
	b.mu.Unlock()
	if ready {
		return count, nil
	}
	b.requestNext()
	return 0, errBootCountPending
}

// requestInitial wakes the worker for the initial router-global boot count unless
// one is already held or in flight.
func (b *bootCounter) requestInitial(state stateClient) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.state == nil && state != nil {
		b.state = state
	}
	if b.asked {
		return
	}
	if b.held {
		return
	}
	b.asked = true
	if !b.running {
		b.running = true
		go b.run()
	}
	// Never blocks: the worker took the previous wake before it answered that request.
	b.wake <- struct{}{}
}

// requestNext wakes the worker for a follow-up boot count (after a low-word wrap)
// unless a request is unanswered already.
func (b *bootCounter) requestNext() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.asked {
		return
	}
	b.asked = true
	if !b.running {
		b.running = true
		go b.run()
	}
	// Never blocks: the worker took the previous wake before it answered that request.
	b.wake <- struct{}{}
}

// run is the worker. It ends when the bootCounter's context does.
func (b *bootCounter) run() {
	for {
		select {
		case <-b.ctx.Done():
			return
		case <-b.wake:
		}
		count, ok := b.save()
		if !ok {
			return
		}
		b.deliver(count)
	}
}

// save gets one new count, and tries again until it has one or the bootCounter ends,
// which it reports as false. A failed try can have saved a count whose answer was lost.
// The next try then skips a number, and a skipped number keeps the order RFC 7474
// Section 2 asks for.
func (b *bootCounter) save() (uint32, bool) {
	wait := bootCountRetryMin
	for {
		b.mu.Lock()
		state := b.state
		b.mu.Unlock()
		slow := time.AfterFunc(bootCountReportAfter, b.reportSlow)
		count, err := loadOSPFBootCount(b.ctx, state)
		slow.Stop()
		if b.ctx.Err() != nil {
			return 0, false
		}
		if err == nil {
			return count, true
		}
		b.reportFailure(err)
		select {
		case <-b.ctx.Done():
			return 0, false
		case <-time.After(wait):
		}
		wait = min(wait*2, bootCountRetryMax)
	}
}

// deliver hands a saved count to every waiting engine and starts any interfaces
// that waited for it. Follow-up saves (for a low-word wrap) also populate reserve.
func (b *bootCounter) deliver(count uint32) {
	b.effects.Lock()
	defer b.effects.Unlock()
	if b.stopped {
		return
	}
	b.mu.Lock()
	b.asked = false
	first := !b.held
	b.held = true
	b.current = count
	if !first {
		b.reserve = count
		b.reserved = true
	}
	b.mu.Unlock()
	b.late = ""
	for eng, w := range b.engines {
		if !w.delivered {
			w.delivered = true
			eng.auth.setBootCount(count, b.next)
			eng.startHeldInterfaces()
		}
		if w.reported != "" {
			eng.log.Info("ospf: the boot count is saved, and no interface waits for it any more",
				"network-instance", eng.networkInstance)
		}
		b.clearEngineReport(eng, w)
	}
}

// detach removes e from b and clears any pending warning raised for e. When b is
// standalone (owned by e alone), detach also stops the worker. Callers MUST NOT
// hold e.mu.
func (b *bootCounter) detach(e *engine) {
	b.effects.Lock()
	if w, ok := b.engines[e]; ok {
		b.clearEngineReport(e, w)
		delete(b.engines, e)
	}
	stopWorker := b.standalone
	if stopWorker {
		b.stopped = true
	}
	b.effects.Unlock()
	if stopWorker {
		b.cancel()
	}
}

// stop ends the worker's effects on all attached engines, clears their warnings,
// and cancels the worker context. Callers MUST NOT hold any engine.mu.
func (b *bootCounter) stop() {
	b.effects.Lock()
	b.stopped = true
	for eng, w := range b.engines {
		b.clearEngineReport(eng, w)
		delete(b.engines, eng)
	}
	b.effects.Unlock()
	b.cancel()
}

// reportSlow tells the operator that the save in progress takes long.
func (b *bootCounter) reportSlow() {
	b.report("the disk has not finished saving the count after " + bootCountReportAfter.String() +
		", and OSPF starts to send by itself once it has")
}

// reportSlowRead tells the operator that the read of the saved count was late. No save has
// failed, and the worker saves the new count.
func (b *bootCounter) reportSlowRead() {
	b.report("ze could not read the saved count within " + bootCountCheckTimeout.String() +
		", and OSPF starts to send by itself once the new one is saved")
}

// reportFailure tells the operator that a try to save the count failed with cause.
func (b *bootCounter) reportFailure(cause error) {
	b.report("ze could not save the count (" + cause.Error() + "), and OSPF tries again by itself")
}

// report warns that the count is late. cause ends the sentence about the boot count. It
// says nothing once the request is answered.
func (b *bootCounter) report(cause string) {
	b.effects.Lock()
	defer b.effects.Unlock()
	if b.stopped {
		return
	}
	b.mu.Lock()
	waiting := b.asked
	b.mu.Unlock()
	if !waiting {
		return
	}
	b.late = cause
	for eng, w := range b.engines {
		b.warnEngine(eng, w)
	}
}

// reconfigured brings e's warning in line with a config e has just applied. A
// reload can take away the last interface that waits for a late count, and add one that
// does. The caller MUST NOT hold e.mu.
func (b *bootCounter) reconfigured(e *engine) {
	b.effects.Lock()
	defer b.effects.Unlock()
	if b.stopped {
		return
	}
	if b.late == "" {
		return
	}
	w := b.engines[e]
	if w == nil {
		return
	}
	b.warnEngine(e, w)
}

// warnEngine logs at WARN that OSPF holds packets back on e, and queues the same
// warning for the daemon's report bus. While no interface waits it takes the warning
// back instead: a reload asks for the count before the engine has the new config, and
// reconfigured calls again once it has. Callers MUST hold effects.
func (b *bootCounter) warnEngine(e *engine, w *bootCountWaiter) {
	silent, graceHold := e.silentInterfaces()
	if len(silent) == 0 {
		b.clearEngineReport(e, w)
		return
	}
	names := strings.Join(silent, ", ")
	why := "OSPF signs its packets there, and each one carries a boot count that ze saves first; "
	if graceHold {
		why = "OSPF announces its graceful restart before it sends anything else, and the signed announcement carries a boot count " +
			"that ze saves first, so the interfaces that sign nothing wait too, at most until the grace period ends; "
	}
	e.mu.Lock()
	instance := e.cfg.InstanceID
	e.mu.Unlock()
	issue := opererr.New("OSPF sends nothing on "+names+", so no adjacency comes up there", why+b.late, "ze doctor")
	subject := bootCountSubject(e.networkInstance, instance)
	reportErr := issueQueue.Load().RaiseWarning(codeOSPFBootCountPending, subject,
		issue.Problem()+": "+issue.Why(), issue.Fix(), bootCountReportFailed(e.log, subject))
	if reportErr == nil {
		w.reported = subject
	}
	e.log.LogAttrs(context.Background(), slog.LevelWarn, issue.Problem(),
		issue.LogAttrs(slog.String("code", codeOSPFBootCountPending),
			slog.String("network-instance", e.networkInstance),
			slog.Int("instance", int(instance)),
			issuequeue.Outcome(reportErr))...)
}

// clearEngineReport takes e's warning off the report bus. Callers MUST hold effects.
func (b *bootCounter) clearEngineReport(e *engine, w *bootCountWaiter) {
	if w.reported == "" {
		return
	}
	failed := bootCountReportFailed(e.log, w.reported)
	if err := issueQueue.Load().ClearWarning(codeOSPFBootCountPending, w.reported, failed); err != nil {
		failed(err)
	}
	w.reported = ""
}

// bootCountSubject names the instance a pending boot count belongs to. Default-instance
// engines preserve "OSPFv2 instance <id>" verbatim; named network instances include
// their network-instance name so report-bus warnings stay isolated per VRF.
func bootCountSubject(networkInstance string, instance uint8) string {
	subject := textbuf.New()
	defer subject.Release()
	if isNamedInstanceName(networkInstance) {
		return subject.Str("OSPFv2 network instance ").Str(networkInstance).Str(" instance ").Uint8(instance).String()
	}
	return subject.Str("OSPFv2 instance ").Uint8(instance).String()
}
