// Design: docs/architecture/fleet-config.md -- how many commands of its hub a device runs at once
// Related: relay.go -- relaySession, which gives the pool each command it admits

package managed

import (
	"sync"

	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
)

// relaySlots is how many commands of its hub a device runs at once.
const relaySlots = 4

// relayWork runs one command to its end, its answer included. It MUST dispatch
// under watch.
type relayWork func(watch *plugindispatch.InvocationWatch)

// RelayPool runs the commands a hub sends to this device, relaySlots at a time.
// It belongs to the daemon and not to a connection, so a hub that connects again
// gets no more than relaySlots.
//
// One worker is one slot. A command takes a slot when it is accepted, and gives
// it back when its call returned and nothing it started still runs: the
// dispatcher answers a canceled command before its handler returned
// (plugindispatch.InvocationWatch). So a handler that never returns keeps its
// slot.
//
// Start it with NewRelayPool. The owner MUST call Close when the daemon stops,
// after the last client that uses the pool returned. Safe for concurrent use.
type RelayPool struct {
	// accepted holds the commands no worker took yet. It has room for one in
	// each slot, so the send of a command that took a slot never waits.
	accepted chan relayWork

	mu     sync.Mutex
	taken  int
	closed bool // guard: nothing is sent on accepted once it is closed
}

// NewRelayPool starts the workers of a daemon that runs commands for its hub.
func NewRelayPool() *RelayPool {
	p := &RelayPool{accepted: make(chan relayWork, relaySlots)}
	for range relaySlots {
		go p.serve()
	}
	return p
}

// Close ends each worker once it is idle. It does not wait for a command that
// still runs. Calls after the first do nothing.
func (p *RelayPool) Close() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return
	}
	p.closed = true
	close(p.accepted)
}

// submit gives work a slot, and answers false when none is free or the pool is
// closed. It never waits, so the reader of a connection may call it.
func (p *RelayPool) submit(work relayWork) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return false
	}
	if p.taken == relaySlots {
		return false
	}
	p.taken++
	p.accepted <- work
	return true
}

// serve is one worker. It ends when Close closed the queue and it is empty.
func (p *RelayPool) serve() {
	for work := range p.accepted {
		watch := &plugindispatch.InvocationWatch{}
		work(watch)
		<-watch.Idle()
		p.release()
	}
}

func (p *RelayPool) release() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.taken--
}
