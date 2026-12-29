// Design: docs/architecture/fleet-config.md -- how many commands of its hub a device runs at once
// Related: relay.go -- relaySession, which gives the pool each command it admits
// Related: relay_operation.go -- relayOperation, one command and its answer
// Related: relay_panic.go -- the panic boundary each command runs under

package managed

import (
	"context"
	"sync"
	"time"

	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// relaySlots is how many commands of its hub a device runs at once.
const relaySlots = 4

// relayStopGrace is how long a command that was ended may take to stop before Ze
// answers in its place. The dispatcher gives its own handlers 100 ms, so it is
// longer than that.
const relayStopGrace = time.Second

// relayReportSource is the source of a report about a command. The dispatcher
// raises its own report of a hung handler under the same one.
const relayReportSource = "command"

// relaySlot is what the pool knows of one command. RelayPool.mu guards every
// field but watch.
type relaySlot struct {
	// watch counts the handlers and the plugin commands that still run for the
	// command.
	watch plugindispatch.InvocationWatch

	free     bool // the slot was given back, so nothing marks it any more
	held     bool // the command was ended and still runs
	reported bool // the operator was told that it still runs
}

// RelayPool runs the commands a hub sends to this device, relaySlots at a time.
// It belongs to the daemon and not to a connection, so a hub that connects again
// gets no more than relaySlots.
//
// One worker is one slot. A command takes a slot when it is accepted, and gives
// it back when its call returned and nothing it started still runs: the
// dispatcher answers a canceled command before its handler returned
// (plugindispatch.InvocationWatch). So a handler that never returns keeps its
// slot. Held counts those, and the operator gets a report of each.
//
// Start it with NewRelayPool. The owner MUST call Close when the daemon stops,
// after the last client that uses the pool returned. Safe for concurrent use.
type RelayPool struct {
	// accepted holds the commands no worker took yet. It has room for one in
	// each slot, so the send of a command that took a slot never waits.
	accepted chan *relayOperation
	// stopGrace is relayStopGrace. A test shortens it before the first command.
	stopGrace time.Duration
	// drained is closed once the pool is closed and every slot is free.
	drained chan struct{}

	mu     sync.Mutex
	active map[*relayOperation]struct{}
	taken  int
	held   int
	closed bool // guard: nothing is sent on accepted once it is closed
}

// NewRelayPool starts the workers of a daemon that runs commands for its hub.
func NewRelayPool() *RelayPool {
	p := &RelayPool{
		accepted:  make(chan *relayOperation, relaySlots),
		stopGrace: relayStopGrace,
		drained:   make(chan struct{}),
		active:    make(map[*relayOperation]struct{}, relaySlots),
	}
	for range relaySlots {
		go p.serve()
	}
	return p
}

// Close ends each worker once it is idle, and waits for the commands that still
// run, at most the stop grace. Go cannot stop a function that does not return, so
// a command that is still there then is left to the end of the process. It cannot
// reach the store of the daemon: a returned store refuses every access. Calls
// after the first do nothing.
func (p *RelayPool) Close() {
	if !p.refuseMore() {
		return
	}
	grace := time.NewTimer(p.stopGrace)
	defer grace.Stop()
	select {
	case <-p.drained:
		return
	case <-grace.C:
	}
	p.mu.Lock()
	taken := p.taken
	p.mu.Unlock()
	logger().Warn("commands of the hub still run while this daemon stops, so it does not wait for them any longer",
		"code", plugindispatch.CodeDoctorCommandHandlerHung, "commands", taken)
}

// refuseMore closes the queue. It answers false when it was closed already.
func (p *RelayPool) refuseMore() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return false
	}
	p.closed = true
	close(p.accepted)
	if p.taken == 0 {
		close(p.drained)
	}
	return true
}

// Held answers how many slots a command keeps that was ended and has not
// stopped. A nil pool, of a daemon that started no hub client, holds none.
func (p *RelayPool) Held() int {
	if p == nil {
		return 0
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.held
}

// submit gives op a slot, and answers false when none is free or the pool is
// closed. held is what Held answers. It never waits, so the reader of a
// connection may call it.
func (p *RelayPool) submit(op *relayOperation) (accepted bool, held int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return false, p.held
	}
	if p.taken == relaySlots {
		return false, p.held
	}
	p.taken++
	if p.active == nil {
		p.active = make(map[*relayOperation]struct{}, relaySlots)
	}
	p.active[op] = struct{}{}
	p.accepted <- op
	return true, p.held
}

// CancelWithdrawn cancels every running command whose context has not ended yet
// because the device's configuration changed what its hub may run, and watches
// each operation's stop grace in its session.
func (p *RelayPool) CancelWithdrawn() {
	if p == nil {
		return
	}
	p.mu.Lock()
	ops := make([]*relayOperation, 0, len(p.active))
	for op := range p.active {
		ops = append(ops, op)
	}
	p.mu.Unlock()
	for _, op := range ops {
		if op.ctx.Err() != nil {
			continue
		}
		op.cancel(errRelayGrantWithdrawn)
		op.session.watchWithdrawn(op)
	}
}

// serve is one worker. It ends when Close closed the queue and it is empty.
func (p *RelayPool) serve() {
	for op := range p.accepted {
		p.run(op)
		p.awaitReturn(op)
		p.release(op)
	}
}

// run is one command and its answer. A panic in either ends this command only:
// the judgment, the rows of the answer and what the command does after its answer
// are all below this boundary.
func (p *RelayPool) run(op *relayOperation) {
	defer op.leave()
	defer relayPanics().command.Contain(op.describe, op.panicked)
	op.run()
}

// awaitReturn waits until nothing op started still runs. It reports op when that
// takes longer than the stop grace.
func (p *RelayPool) awaitReturn(op *relayOperation) {
	idle := op.slot.watch.Idle()
	select {
	case <-idle:
		return
	default:
	}
	p.hold(op)
	grace := time.NewTimer(p.stopGrace)
	defer grace.Stop()
	select {
	case <-idle:
		return
	case <-grace.C:
	}
	p.reportHeld(op)
	<-idle
}

// hold counts op as ended and still running, until release.
func (p *RelayPool) hold(op *relayOperation) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if op.slot.free {
		return
	}
	if op.slot.held {
		return
	}
	op.slot.held = true
	p.held++
}

// reportHeld tells the operator once that op does not stop. The dispatcher
// already did for a handler that passed the dispatcher's own limit.
func (p *RelayPool) reportHeld(op *relayOperation) {
	if !p.claimReport(op) {
		return
	}
	if op.slot.watch.HungReported() {
		return
	}
	name := op.commandName()
	var message textbuf.Buffer
	message.Str("the hub of this device ran ").Str(name).Str(". The command was ended and has not stopped, so it keeps one of the ").
		Int(relaySlots).Str(" places for commands of the hub")
	const fix = "ze " + relayShowBlocked
	report.RaiseErrorContext(context.Background(), relayReportSource, plugindispatch.CodeDoctorCommandHandlerHung,
		name, report.FitMessage(message.String()), fix)
	logger().Error("a command of the hub was ended and has not stopped, so it keeps its place",
		"code", plugindispatch.CodeDoctorCommandHandlerHung, "command", name, "fix", fix)
}

func (p *RelayPool) claimReport(op *relayOperation) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if op.slot.free {
		return false
	}
	if op.slot.reported {
		return false
	}
	op.slot.reported = true
	return true
}

func (p *RelayPool) release(op *relayOperation) {
	p.mu.Lock()
	defer p.mu.Unlock()
	delete(p.active, op)
	op.slot.free = true
	if op.slot.held {
		p.held--
	}
	p.taken--
	if !p.closed {
		return
	}
	if p.taken == 0 {
		close(p.drained)
	}
}
