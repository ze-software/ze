// Design: docs/architecture/bfd.md -- a loop follows the device its sockets are bound to
// Related: socket.go -- Transport, the contract this file implements
// Related: udp.go, dual.go -- the sockets it holds in a running router

package transport

import (
	"errors"
	"sync"
	"sync/atomic"
)

// ErrNoSocket is returned by Replaceable.Send while no socket is attached.
var ErrNoSocket = errors.New("bfd: transport has no socket")

// Replaceable is a Transport whose sockets change while the engine uses it. It holds one
// inner transport at a time, or none, and its receive channel stays the same for its whole
// life. Linux keeps a socket on the index of its device, so the sockets of a device that was
// deleted and made again have to be replaced, and the sessions above them do not.
//
// Create it with NewReplaceable. Attach gives it a started transport, Detach takes that one
// back, and Stop ends it. Attach, Detach and Stop MUST NOT run at the same time as each
// other. Send, HasSocket and RX are safe for concurrent use, with those three too.
//
// One goroutine forwards the packets of each inner transport, from Attach until the inner
// transport closes its receive channel. After Detach it releases the packets it gets, except one
// that the engine takes at that moment, so the Stop of an inner transport never waits for the engine.
type Replaceable struct {
	rx         chan Inbound
	current    atomic.Pointer[attachment]
	forwarders sync.WaitGroup
	stopped    atomic.Bool
}

// attachment is one inner transport and what ends the use of it.
type attachment struct {
	inner    Transport
	detached chan struct{}
}

// Compile-time check that Replaceable satisfies the Transport interface.
var _ Transport = (*Replaceable)(nil)

// NewReplaceable answers a Replaceable with no socket.
func NewReplaceable() *Replaceable {
	// Unbuffered: the inner transports have the buffers.
	return &Replaceable{rx: make(chan Inbound)}
}

// Start opens nothing. Attach brings the sockets.
func (r *Replaceable) Start() error { return nil }

// Attach makes inner the transport in use. inner MUST be started, and MUST close its receive
// channel when it is stopped. No other transport can be attached: the caller MUST call Detach
// first. It MUST NOT be called after Stop.
func (r *Replaceable) Attach(inner Transport) {
	next := &attachment{inner: inner, detached: make(chan struct{})}
	if !r.current.CompareAndSwap(nil, next) {
		panic("BUG: bfd: a transport was attached over another one")
	}
	rx := inner.RX()
	r.forwarders.Go(func() { r.forward(next, rx) })
}

// Detach ends the use of the attached transport and answers it, with false when there is
// none. The caller MUST then stop it, and MUST NOT hold a lock that its receiver or the
// engine needs while it does.
func (r *Replaceable) Detach() (Transport, bool) {
	old := r.current.Swap(nil)
	if old == nil {
		return nil, false
	}
	close(old.detached)
	return old.inner, true
}

// HasSocket reports whether a transport is attached.
func (r *Replaceable) HasSocket() bool { return r.current.Load() != nil }

// Send gives out to the attached transport, and answers ErrNoSocket when there is none.
func (r *Replaceable) Send(out Outbound) error {
	attached := r.current.Load()
	if attached == nil {
		return ErrNoSocket
	}
	return attached.inner.Send(out)
}

// RX answers the receive channel, which is the same one for each attached transport. Stop
// closes it.
func (r *Replaceable) RX() <-chan Inbound { return r.rx }

// Stop stops the attached transport, if there is one, and waits for each forwarder. Each
// detached transport MUST be stopped before, or its forwarder never ends. Stop is idempotent.
func (r *Replaceable) Stop() error {
	if !r.stopped.CompareAndSwap(false, true) {
		return nil
	}
	var err error
	if inner, attached := r.Detach(); attached {
		err = inner.Stop()
	}
	r.forwarders.Wait()
	close(r.rx)
	return err
}

// forward gives each packet of rx to the engine until rx closes. After the transport was
// detached it releases a packet that the engine does not take at that moment.
func (r *Replaceable) forward(from *attachment, rx <-chan Inbound) {
	for in := range rx {
		select {
		case <-from.detached:
			in.Release()
		case r.rx <- in:
		}
	}
}
