// Design: docs/architecture/core-design.md — TCP listener management
// Overview: reactor.go — BGP reactor event loop and peer management

package reactor

import (
	"context"
	"errors"
	"net"
	"runtime"
	"sync"

	"github.com/ze-software/ze/internal/core/clock"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/network"
	"github.com/ze-software/ze/internal/core/syncutil"
	"github.com/ze-software/ze/internal/core/taskguard"
)

// Listener errors.
var (
	ErrAlreadyListening = errors.New("already listening")
	ErrNotListening     = errors.New("not listening")
)

// connectionHandler is called for each accepted connection.
type connectionHandler func(conn net.Conn)

// Listener accepts incoming BGP connections.
//
// It listens on a TCP address and calls the handler for each
// accepted connection. The handler is responsible for determining
// if the connection is from a configured peer.
type Listener struct {
	addr string
	// nextHandler answers the handler of the next accepted connection
	// (SetHandlerSource). Guarded by mu.
	nextHandler     func() connectionHandler
	clock           clock.Clock
	listenerFactory network.ListenerFactory

	listener net.Listener
	running  bool

	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup

	mu sync.RWMutex
}

// NewListener creates a new listener for the given address.
// Address format: "host:port" (e.g., "0.0.0.0:179", "127.0.0.1:1179").
func NewListener(addr string) *Listener {
	return &Listener{
		addr:            addr,
		clock:           clock.RealClock{},
		listenerFactory: network.RealListenerFactory{},
	}
}

// SetClock sets the clock used for deadline calculations.
// Must be called before Start.
func (l *Listener) SetClock(c clock.Clock) {
	l.clock = c
}

// SetListenerFactory sets the factory used to create listeners.
// Must be called before Start.
func (l *Listener) SetListenerFactory(f network.ListenerFactory) {
	l.listenerFactory = f
}

// md5Peers returns the TCP-MD5 entries the listening socket is opened with, or
// nil when it has none. A socket with an entry is always opened by a
// network.RealListenerFactory (newListenerFactory). The result holds passwords
// and MUST NOT reach a log line.
func (l *Listener) md5Peers() []network.MD5Peer {
	factory, isReal := l.listenerFactory.(network.RealListenerFactory)
	// refuse-by-default: guards settleListenersLocked -- another factory cannot install a key, so its socket holds none
	if !isReal {
		return nil
	}
	return factory.MD5Peers
}

// SetHandler sets one handler for every connection.
func (l *Listener) SetHandler(h connectionHandler) {
	l.SetHandlerSource(func() connectionHandler { return h })
}

// SetHandlerSource sets the function that answers the handler of each
// connection. The accept loop calls it once for each connection, in the order
// it accepted them, and runs the handler on a goroutine of its own. So the
// source can number the connections, and once Wait has returned it has been
// called for every connection this listener accepted. next MUST NOT block: it
// holds up the accept loop.
func (l *Listener) SetHandlerSource(next func() connectionHandler) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.nextHandler = next
}

// Running returns true if the listener is accepting connections.
func (l *Listener) Running() bool {
	l.mu.RLock()
	defer l.mu.RUnlock()
	return l.running
}

// Addr returns the listener's address, or nil if not listening.
func (l *Listener) Addr() net.Addr {
	l.mu.RLock()
	defer l.mu.RUnlock()
	if l.listener != nil {
		return l.listener.Addr()
	}
	return nil
}

// Start begins listening with a background context.
func (l *Listener) Start() error {
	return l.StartWithContext(context.Background())
}

// StartWithContext begins listening with the given context.
func (l *Listener) StartWithContext(ctx context.Context) error {
	l.mu.Lock()
	defer l.mu.Unlock()

	if l.running {
		return ErrAlreadyListening
	}

	ln, err := l.listenerFactory.Listen(ctx, "tcp", l.addr)
	if err != nil {
		return err
	}

	l.listener = ln
	l.running = true
	l.ctx, l.cancel = context.WithCancel(ctx)

	l.wg.Add(1)
	go l.acceptLoop()

	return nil
}

// Stop signals the listener to stop accepting connections.
func (l *Listener) Stop() {
	l.mu.Lock()
	cancel := l.cancel
	ln := l.listener
	l.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	if ln != nil {
		_ = ln.Close()
	}
}

// Wait waits for the listener to stop.
func (l *Listener) Wait(ctx context.Context) error {
	return syncutil.WaitGroupWait(ctx, &l.wg)
}

// acceptLoop accepts connections until stopped.
//
// Uses close-on-cancel pattern: a goroutine watches ctx.Done() and closes
// the net.Listener to unblock Accept(). This replaces the previous 100ms
// SetDeadline polling approach, providing instant cancellation response
// on all listener types (TCP, Unix, mock listeners for simulation).
func (l *Listener) acceptLoop() {
	defer l.wg.Done()
	defer l.cleanup()

	// Close listener on context cancellation to unblock Accept().
	go func() {
		defer func() {
			if r := recover(); r != nil {
				buf := make([]byte, 4096)
				n := runtime.Stack(buf, false)
				reportEngineDefect("listener cancellation",
					"The BGP listener cancellation worker recovered from an internal panic.")
				sessionLogger().Error("listener cancel goroutine panic recovered",
					"code", diagnostic.CodeDoctorInternalDefect,
					"addr", l.addr,
					"panic", r,
					"stack", string(buf[:n]),
				)
			}
		}()
		<-l.ctx.Done()
		l.mu.RLock()
		ln := l.listener
		l.mu.RUnlock()
		if ln != nil {
			// refuse-by-default: guards Listener.Stop -- the listener may already be closed by Stop() while unblocking Accept() on context cancel
			if err := ln.Close(); err != nil {
				// Expected: listener may already be closed by Stop().
				sessionLogger().Debug("listener close on cancel", "err", err)
			}
		}
	}()

	var retry network.AcceptRetry
	for {
		conn, err := l.listener.Accept()
		if err != nil {
			// Distinguish shutdown from transient accept errors.
			if l.ctx.Err() != nil {
				return // Shutdown requested — exit cleanly.
			}
			reportAcceptFailure(l.addr, err)
			sessionLogger().Warn("accept error", "code", codeDoctorBGPAcceptFailed, "fix", "ss -ltnp", "err", err, "addr", l.addr)
			if !retry.Wait(l.ctx.Done()) {
				return // Shutdown requested during the pause.
			}
			continue
		}
		retry.Accepted()

		// Get handler
		l.mu.RLock()
		next := l.nextHandler
		l.mu.RUnlock()
		var handler connectionHandler
		if next != nil {
			handler = next()
		}

		if handler != nil {
			go l.safeHandle(conn, handler)
		} else {
			// refuse-by-default: guards Listener.SetHandler -- closing an accepted connection while no handler is registered is best-effort teardown
			if err := conn.Close(); err != nil {
				sessionLogger().Debug("close unhandled conn", "err", err)
			}
		}
	}
}

// safeHandle wraps a connection handler with panic recovery so that a panic
// in one connection's handler doesn't kill the accept loop or leak connections.
func (l *Listener) safeHandle(conn net.Conn, handler connectionHandler) {
	defer bgpPanics().accept.Contain(
		func() taskguard.Context { return taskguard.Context{Unit: conn.RemoteAddr().String()} },
		func(*taskguard.Panic) {
			// refuse-by-default: guards taskguard.Panic -- closing a connection during contained handler panic recovery is best-effort cleanup
			if err := conn.Close(); err != nil {
				sessionLogger().Debug("close after a contained handler panic", "err", err)
			}
		})
	handler(conn)
}

// cleanup runs when listener stops.
func (l *Listener) cleanup() {
	l.mu.Lock()
	defer l.mu.Unlock()

	if l.listener != nil {
		_ = l.listener.Close()
		l.listener = nil
	}
	l.running = false
	l.cancel = nil
}
