// Design: docs/architecture/appliance/remote-operations.md -- registered SSH subsystem ownership.
// Related: ssh.go -- shared session admission and authentication identity.
// Upstream: charm.land/ssh v0.4.3, session.go subsystem dispatch bypasses Wish middleware;
// https://github.com/charmbracelet/ssh/blob/main/session.go.

package ssh

import (
	"cmp"
	"context"
	"errors"
	"io"
	"net/netip"
	"slices"

	"charm.land/ssh"
	"charm.land/wish/v2"

	"github.com/ze-software/ze/internal/component/config/confirm"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/sourceaccess"
)

// SubsystemHandler runs one channel synchronously. It must honor ctx, must not
// retain the channel or identity, and must finish its mutations before returning.
type SubsystemHandler func(ctx context.Context, channel io.ReadWriteCloser, caller plugin.CallerIdentity) error

// SessionSubsystemContext carries the authenticated SSH session identity,
// network metadata (RemoteAddr as peer host:port string, LocalAddr as the bound
// router IP or invalid when unavailable), and raw bidirectional stream for a
// long-lived session subsystem (such as ze-cli).
type SessionSubsystemContext struct {
	Context         context.Context
	Channel         io.ReadWriteCloser
	User            string
	Authorizer      plugin.Authorizer
	RemoteAddr      string
	LocalAddr       netip.Addr
	LocalPort       uint16
	NetworkInstance string
	SupportsConfirm bool
	// Monitored is what `commit monitored` watches: the connection of this
	// session. It is nil on a server with no RouterHeartbeat. The handler MUST give
	// it only to an editor of the configuration that the daemon runs.
	Monitored confirm.MonitoredSession
	Server    *Server
}

// SessionSubsystemHandler runs one long-lived SSH subsystem session until
// the client disconnects, the handler finishes, or Context is canceled on
// server shutdown.
type SessionSubsystemHandler func(SessionSubsystemContext) error

const (
	errSubsystemBeforeStart    = "SSH subsystems must register before the server starts"
	errSubsystemNameEmpty      = "SSH subsystem name is empty"
	errSubsystemHandlerMissing = "SSH subsystem handler is missing"
	errSubsystemAlreadyReg     = "SSH subsystem name is already registered"
)

// RegisterSubsystem registers a per-server handler before Start. The server owns
// session admission, panic containment, channel timeout, and the handler's join.
func (s *Server) RegisterSubsystem(name string, handler SubsystemHandler) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.wish != nil {
		return errors.New(errSubsystemBeforeStart)
	}
	if name == "" {
		return errors.New(errSubsystemNameEmpty)
	}
	if handler == nil {
		return errors.New(errSubsystemHandlerMissing)
	}
	if s.subsystems == nil {
		s.subsystems = make(map[string]SubsystemHandler)
	}
	if _, exists := s.subsystems[name]; exists {
		return errors.New(errSubsystemAlreadyReg)
	}
	if _, exists := s.sessionSubsystems[name]; exists {
		return errors.New(errSubsystemAlreadyReg)
	}
	s.subsystems[name] = handler
	return nil
}

// RegisterSessionSubsystem registers a long-lived session subsystem handler
// before Start. Unlike RegisterSubsystem, it imposes no 45-second channel
// timeout and tracks active sessions in Server.models so Server.Stop drains
// them before releasing storage.
func (s *Server) RegisterSessionSubsystem(name string, handler SessionSubsystemHandler) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.wish != nil {
		return errors.New(errSubsystemBeforeStart)
	}
	if name == "" {
		return errors.New(errSubsystemNameEmpty)
	}
	if handler == nil {
		return errors.New(errSubsystemHandlerMissing)
	}
	if s.sessionSubsystems == nil {
		s.sessionSubsystems = make(map[string]SessionSubsystemHandler)
	}
	if _, exists := s.subsystems[name]; exists {
		return errors.New(errSubsystemAlreadyReg)
	}
	if _, exists := s.sessionSubsystems[name]; exists {
		return errors.New(errSubsystemAlreadyReg)
	}
	s.sessionSubsystems[name] = handler
	return nil
}

// subsystemOptions is called with s.mu held during Start. Each handler gets the
// same session counter and panic guard as shell/exec, explicitly: the upstream
// subsystem dispatcher does not invoke the Wish middleware chain.
func (s *Server) subsystemOptions() []ssh.Option {
	opts := make([]ssh.Option, 0, len(s.subsystems)+len(s.sessionSubsystems))
	for _, entry := range s.sortedSubsystems() {
		handler := entry.handler
		serve := func(sess ssh.Session) { s.serveSubsystem(sess, handler) }
		wrapped := s.panicMiddleware()(s.maxSessionsMiddleware()(serve))
		opts = append(opts, wish.WithSubsystem(entry.name, ssh.SubsystemHandler(wrapped)))
	}
	models := s.models
	for _, entry := range s.sortedSessionSubsystems() {
		handler := entry.handler
		serve := func(sess ssh.Session) { s.serveSessionSubsystem(sess, models, handler) }
		wrapped := s.panicMiddleware()(s.maxSessionsMiddleware()(serve))
		opts = append(opts, wish.WithSubsystem(entry.name, ssh.SubsystemHandler(wrapped)))
	}
	return opts
}

type namedSubsystem struct {
	name    string
	handler SubsystemHandler
}

type namedSessionSubsystem struct {
	name    string
	handler SessionSubsystemHandler
}

func (s *Server) sortedSubsystems() []namedSubsystem {
	out := make([]namedSubsystem, 0, len(s.subsystems))
	for name, handler := range s.subsystems {
		out = append(out, namedSubsystem{name: name, handler: handler})
	}
	slices.SortFunc(out, func(a, b namedSubsystem) int { return cmp.Compare(a.name, b.name) })
	return out
}

func (s *Server) sortedSessionSubsystems() []namedSessionSubsystem {
	out := make([]namedSessionSubsystem, 0, len(s.sessionSubsystems))
	for name, handler := range s.sessionSubsystems {
		out = append(out, namedSessionSubsystem{name: name, handler: handler})
	}
	slices.SortFunc(out, func(a, b namedSessionSubsystem) int { return cmp.Compare(a.name, b.name) })
	return out
}

func (s *Server) serveSessionSubsystem(sess ssh.Session, models *modelSessions, handler SessionSubsystemHandler) {
	if models == nil {
		io.WriteString(sess.Stderr(), "error: SSH server is not ready; reconnect to the daemon\n") //nolint:errcheck // Best-effort refusal.
		sess.Exit(1)                                                                               //nolint:errcheck // No session was admitted.
		return
	}
	if !models.admit() {
		io.WriteString(sess.Stderr(), "error: SSH server is stopping; reconnect when the daemon is ready\n") //nolint:errcheck // Best-effort refusal.
		sess.Exit(1)                                                                                         //nolint:errcheck // No session was admitted.
		return
	}
	defer models.finish()

	remoteAddr := sshRemoteAddr(sess.RemoteAddr())
	origin := sshCommitOrigin(sess, remoteAddr, true)
	ctx, cancel := context.WithCancel(sess.Context())
	defer cancel()

	transport, _ := sess.Context().Value(ssh.ContextKeyConn).(io.Closer)
	owner := subsystemChannelOwner{
		ctx:       ctx,
		cancel:    cancel,
		closing:   models.closingChan(),
		transport: transport,
		channel:   sess,
		finished:  make(chan struct{}),
		joined:    make(chan struct{}),
	}
	go owner.runSession()
	defer owner.finish()

	ctx = sourceaccess.WithCommitOrigin(ctx, origin)
	err := handler(SessionSubsystemContext{
		Context:         ctx,
		Channel:         sess,
		User:            sess.User(),
		Authorizer:      getSessionAuthorizer(sess),
		RemoteAddr:      remoteAddr,
		LocalAddr:       origin.LocalAddr,
		LocalPort:       origin.LocalPort,
		NetworkInstance: origin.NetworkInstance,
		SupportsConfirm: origin.SupportsConfirm,
		Monitored:       s.monitoredSession(ctx, origin),
		Server:          s,
	})
	if err != nil {
		io.WriteString(sess.Stderr(), err.Error()+"\n") //nolint:errcheck // The peer may have disconnected.
		sess.Exit(1)                                    //nolint:errcheck // The peer may have disconnected.
		return
	}
	sess.Exit(0) //nolint:errcheck // The peer may have disconnected after receiving the result.
}

func (s *Server) serveSubsystem(sess ssh.Session, handler SubsystemHandler) {
	transport, ok := sess.Context().Value(ssh.ContextKeyConn).(io.Closer)
	if !ok {
		io.WriteString(sess.Stderr(), "SSH subsystem has no transport owner; reconnect to the daemon\n") //nolint:errcheck // Best-effort refusal before invoking the handler.
		sess.Exit(1)                                                                                     //nolint:errcheck // Best-effort refusal.
		return
	}
	timeout := s.subsystemTimeout
	if timeout <= 0 {
		timeout = subsystemTimeoutDefault
	}
	ctx, cancel := context.WithTimeout(sess.Context(), timeout)
	defer cancel()
	owner := subsystemChannelOwner{ctx: ctx, transport: transport, channel: sess, finished: make(chan struct{}), joined: make(chan struct{})}
	go owner.run()
	defer owner.finish()
	remoteAddr := sshRemoteAddr(sess.RemoteAddr())
	ctx = sourceaccess.WithCommitOrigin(
		ctx,
		sshCommitOrigin(sess, remoteAddr, false),
	)
	err := handler(ctx, sess, plugin.CallerIdentity{
		Username: sess.User(), RemoteAddr: remoteAddr,
		Authorizer: getSessionAuthorizer(sess), Surface: componentSSH,
	})
	if err != nil {
		io.WriteString(sess.Stderr(), err.Error()+"\n") //nolint:errcheck // The peer may have disconnected.
		sess.Exit(1)                                    //nolint:errcheck // The peer may have disconnected.
		return
	}
	if ctx.Err() != nil {
		err = opererr.New("SSH operation ended before its receipt was delivered", "The result may already be applied; check the device before retrying", "show config running")
		io.WriteString(sess.Stderr(), err.Error()+"\n") //nolint:errcheck // The peer may have disconnected.
		sess.Exit(1)                                    //nolint:errcheck // The peer may have disconnected.
		return
	}
	sess.Exit(0) //nolint:errcheck // The peer may have disconnected after receiving the result.
}

// subsystemChannelOwner interrupts blocked intake/output on cancellation. Its
// handler always joins it; it never owns or launches a configuration mutation.
type subsystemChannelOwner struct {
	ctx       context.Context
	cancel    context.CancelFunc // optional; cancels session subsystem context when closing fires
	closing   <-chan struct{}    // optional; closed by modelSessions.seal on Server.Stop
	transport io.Closer
	channel   io.Closer
	finished  chan struct{}
	joined    chan struct{}
}

func (o *subsystemChannelOwner) run() {
	defer close(o.joined)
	select {
	case <-o.ctx.Done():
		// Channel.Close writes an SSH packet and can block behind a peer that
		// stopped reading. Closing its transport first bounds that write too.
		o.transport.Close() //nolint:errcheck // Timeout terminates the stalled connection.
		o.channel.Close()   //nolint:errcheck // Release the channel after its transport closed.
	case <-o.finished:
	}
}

func (o *subsystemChannelOwner) runSession() {
	defer close(o.joined)
	select {
	case <-o.closing:
		if o.cancel != nil {
			o.cancel()
		}
		if o.transport != nil {
			o.transport.Close() //nolint:errcheck // Server stop terminates stalled subsystem connections.
		}
		if o.channel != nil {
			o.channel.Close() //nolint:errcheck // Release the channel after its transport closed.
		}
	case <-o.ctx.Done():
		select {
		case <-o.closing:
			if o.transport != nil {
				o.transport.Close() //nolint:errcheck // Server stop terminates stalled subsystem connections.
			}
		default:
		}
		if o.channel != nil {
			o.channel.Close() //nolint:errcheck // Unblock any pending channel read on session end.
		}
	case <-o.finished:
	}
}

func (o *subsystemChannelOwner) finish() {
	close(o.finished)
	<-o.joined
}
