// RFC: standards/rfc/short/rfc5880.md -- the state of a session outlives its sockets (Section 6.8.1)
// Design: docs/architecture/bfd.md -- a loop follows the device its sockets are bound to
// Overview: engine.go -- Loop
// Related: ../transport/replaceable.go -- the transport that holds the sockets of the moment

package engine

import (
	"errors"

	"github.com/ze-software/ze/internal/component/bfd/transport"
	"github.com/ze-software/ze/internal/core/clock"
)

var (
	// errFixedSockets says that a loop keeps the transports it was made with (NewLoop).
	errFixedSockets = errors.New("bfd: the sockets of this loop cannot be replaced")
	// errSocketsOpen says that a loop has sockets already.
	errSocketsOpen = errors.New("bfd: the loop has sockets already")
	// errLoopStopped says that a loop was stopped.
	errLoopStopped = errors.New("bfd: the loop was stopped")
)

// socketSet is the two transports of a loop whose sockets can change.
type socketSet struct {
	control *transport.Replaceable
	echo    *transport.Replaceable
}

// NewReplaceableLoop answers a loop with no socket. OpenSockets and CloseSockets change its
// sockets, and its sessions stay: their state, discriminators, counters, timers and clients.
//
// While it has no socket the loop signs, sends, counts and reports no packet. Its timers
// run, so a session that hears nothing goes Down after its Detection Time.
func NewReplaceableLoop(clk clock.Clock) *Loop {
	sockets := &socketSet{control: transport.NewReplaceable(), echo: transport.NewReplaceable()}
	l := NewLoopWithEcho(sockets.control, sockets.echo, clk)
	l.sockets = sockets
	return l
}

// OpenSockets starts control and echo, and gives them to the loop together. echo is nil for a
// loop that sends no Echo packets. When one does not start, the loop has no socket, and the
// other one is stopped. The loop MUST have no socket (CloseSockets).
//
// OpenSockets, CloseSockets and Stop MUST NOT run at the same time as each other.
func (l *Loop) OpenSockets(control, echo transport.Transport) error {
	if l.sockets == nil {
		return errFixedSockets
	}
	if l.stopped.Load() {
		return errLoopStopped
	}
	if l.sockets.control.HasSocket() {
		return errSocketsOpen
	}
	if err := control.Start(); err != nil {
		return err
	}
	if echo != nil {
		if err := echo.Start(); err != nil {
			// The caller holds no other record of a control socket that does not close.
			return errors.Join(err, control.Stop())
		}
	}

	l.mu.Lock()
	defer l.mu.Unlock()
	l.sockets.control.Attach(control)
	if echo != nil {
		l.sockets.echo.Attach(echo)
	}
	return nil
}

// CloseSockets takes the sockets from the loop and closes them. It does nothing when there
// are none. The error says that a socket did not close: the loop does not use it any more.
//
// RFC 5880 Section 6.8.1: "Once session state is created, and at least one BFD Control packet
// is received from the remote end, it MUST be preserved for at least one Detection Time (see
// section 6.8.4) subsequent to the receipt of the last BFD Control packet, regardless of the
// session state." So no session is touched here.
func (l *Loop) CloseSockets() error {
	if l.sockets == nil {
		return errFixedSockets
	}
	// Under the lock no send is between its question for a socket and the write.
	l.mu.Lock()
	control, hasControl := l.sockets.control.Detach()
	echo, hasEcho := l.sockets.echo.Detach()
	for _, entry := range l.entries {
		// No packet is refused from now on. The refusals of the last moments were about
		// the sockets that go.
		clearSendWarnings(entry)
	}
	l.mu.Unlock()

	// A close waits for the receiver of the socket, so it holds no lock.
	var errs []error
	if hasControl {
		errs = append(errs, control.Stop())
	}
	if hasEcho {
		errs = append(errs, echo.Stop())
	}
	return errors.Join(errs...)
}

// hasControlSocketLocked reports whether a Control packet has a socket to leave from. The
// caller MUST hold l.mu, and MUST ask before it builds the packet.
func (l *Loop) hasControlSocketLocked() bool {
	if l.sockets == nil {
		return true
	}
	return l.sockets.control.HasSocket()
}

// hasEchoSocketLocked is hasControlSocketLocked for an Echo packet.
func (l *Loop) hasEchoSocketLocked() bool {
	if l.sockets == nil {
		return true
	}
	return l.sockets.echo.HasSocket()
}
