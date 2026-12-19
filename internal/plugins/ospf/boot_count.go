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

// bootCounter gets an engine's durable boot counts: the first one, and one more each
// time an interface uses up its low word. A save is a disk write that nobody can cut
// short, so it runs on one worker, and neither the plugin start, the routing
// activation, a config apply nor a signer waits for it.
//
// start and next wake the worker, with at most one request unanswered, and the first
// request starts it. stop ends it. stop does not join the worker, because the write in
// progress may outlast the shutdown: once stop has returned, the worker does nothing
// more to the engine, and it exits when that write answers.
//
// Safe for concurrent use. Lock order: effects, then engine.mu, then authStore.mu,
// then mu.
type bootCounter struct {
	e    *engine
	wake chan struct{}

	// effects is held for everything the worker does to the engine and to the report
	// bus, so stop excludes it.
	effects sync.Mutex
	stopped bool
	// reported is the subject of the warning on the report bus, "" when there is none.
	reported string
	// late says why the count asked for is late, as the warning words it. It is "" while
	// nothing is late.
	late string

	mu      sync.Mutex
	running bool
	// asked is set while a request is unanswered.
	asked bool
	// held is set once the engine has its first count.
	held bool
	// reserve is a saved count the signer has not taken yet, when reserved is set.
	reserve  uint32
	reserved bool
}

func newBootCounter(e *engine) *bootCounter {
	return &bootCounter{e: e, wake: make(chan struct{}, 1)}
}

// start asks for the engine's first boot count, and does not wait for it. It does
// nothing when the count is held or asked for already.
//
// It answers an error when a read of the saved count shows that no save can work: the
// store is unavailable or unreadable, or the count is corrupt or used up. A save that
// fails for another reason shows only in the write, so the worker reports it and tries
// again while the interfaces stay silent.
func (b *bootCounter) start() error {
	b.mu.Lock()
	begun := b.asked || b.held
	b.mu.Unlock()
	if begun {
		return nil
	}
	err := checkSavedBootCount(b.e.ctx, b.e.state)
	if err == nil {
		b.request()
		return nil
	}
	if errors.Is(err, context.DeadlineExceeded) {
		b.request()
		b.reportSlowRead()
		return nil
	}
	return fmt.Errorf("ospf: initialize durable boot count: %w", err)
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
	b.request()
	return 0, errBootCountPending
}

// request wakes the worker unless a request is unanswered already.
func (b *bootCounter) request() {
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

// run is the worker. It ends when the engine's context does.
func (b *bootCounter) run() {
	for {
		select {
		case <-b.e.ctx.Done():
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

// save gets one new count, and tries again until it has one or the engine ends, which
// it reports as false. A failed try can have saved a count whose answer was lost. The
// next try then skips a number, and a skipped number keeps the order RFC 7474 Section
// 2 asks for.
func (b *bootCounter) save() (uint32, bool) {
	wait := bootCountRetryMin
	for {
		slow := time.AfterFunc(bootCountReportAfter, b.reportSlow)
		count, err := b.e.incrementBootCount()
		slow.Stop()
		if b.e.ctx.Err() != nil {
			return 0, false
		}
		if err == nil {
			return count, true
		}
		b.reportFailure(err)
		select {
		case <-b.e.ctx.Done():
			return 0, false
		case <-time.After(wait):
		}
		wait = min(wait*2, bootCountRetryMax)
	}
}

// deliver hands a saved count to the signer. The first one also starts the interfaces
// that waited for it.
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
	if !first {
		b.reserve = count
		b.reserved = true
	}
	b.mu.Unlock()
	b.late = ""
	if first {
		b.e.auth.setBootCount(count, b.next)
		b.e.startHeldInterfaces()
	}
	if b.reported != "" {
		b.e.log.Info("ospf: the boot count is saved, and the interfaces that waited for it send now")
	}
	b.clearReport()
}

// stop ends the worker's effects on the engine and drops its warning. The caller MUST
// cancel the engine's context after it, which ends the worker, and MUST NOT hold
// engine.mu.
func (b *bootCounter) stop() {
	b.effects.Lock()
	defer b.effects.Unlock()
	b.stopped = true
	b.clearReport()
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
	b.warn()
}

// reconfigured brings the warning in line with a config the engine has just applied. A
// reload can take away the last interface that waits for a late count, and add one that
// does. The caller MUST NOT hold engine.mu.
func (b *bootCounter) reconfigured() {
	b.effects.Lock()
	defer b.effects.Unlock()
	if b.stopped {
		return
	}
	if b.late == "" {
		return
	}
	b.warn()
}

// warn logs at WARN that OSPF holds packets back, and queues the same warning for the
// daemon's report bus. While no interface waits it takes the warning back instead: a
// reload asks for the count before the engine has the new config, and reconfigured calls
// again once it has. Callers MUST hold effects.
func (b *bootCounter) warn() {
	silent, graceHold := b.e.silentInterfaces()
	if len(silent) == 0 {
		b.clearReport()
		return
	}
	names := strings.Join(silent, ", ")
	why := "OSPF signs its packets there, and each one carries a boot count that ze saves first; "
	if graceHold {
		why = "OSPF announces its graceful restart before it sends anything else, and the signed announcement carries a boot count " +
			"that ze saves first, so the interfaces that sign nothing wait too, at most until the grace period ends; "
	}
	b.e.mu.Lock()
	instance := b.e.cfg.InstanceID
	b.e.mu.Unlock()
	issue := opererr.New("OSPF sends nothing on "+names+", so no adjacency comes up there", why+b.late, "ze doctor")
	subject := bootCountSubject(instance)
	reportErr := issueQueue.Load().RaiseWarning(codeOSPFBootCountPending, subject,
		issue.Problem()+": "+issue.Why(), issue.Fix(), bootCountReportFailed(b.e.log, subject))
	if reportErr == nil {
		b.reported = subject
	}
	b.e.log.LogAttrs(context.Background(), slog.LevelWarn, issue.Problem(),
		issue.LogAttrs(slog.String("code", codeOSPFBootCountPending), slog.Int("instance", int(instance)),
			issuequeue.Outcome(reportErr))...)
}

// clearReport takes the warning off the report bus. Callers MUST hold effects.
func (b *bootCounter) clearReport() {
	if b.reported == "" {
		return
	}
	failed := bootCountReportFailed(b.e.log, b.reported)
	if err := issueQueue.Load().ClearWarning(codeOSPFBootCountPending, b.reported, failed); err != nil {
		failed(err)
	}
	b.reported = ""
}

// bootCountSubject names the instance a pending boot count belongs to.
func bootCountSubject(instance uint8) string {
	subject := textbuf.New()
	defer subject.Release()
	return subject.Str("OSPFv2 instance ").Uint8(instance).String()
}
