// Design: docs/guide/config-editor.md -- Start admits listeners before Stop can join.
// Related: ssh.go -- serialized Start/Stop own the listener lifecycle.
// Upstream: charm.land/ssh v0.4.3 (go.mod and vendor/modules.txt).
// https://github.com/charmbracelet/ssh/blob/v0.4.3/server.go

package ssh

import (
	"errors"
	"net"

	"charm.land/ssh"

	"github.com/ze-software/ze/internal/core/vrfnet"
)

// registeredListener completes startup only after Serve has registered its
// listener: the vendor calls Accept strictly after trackListener's Add. Only
// the serving goroutine touches started, including its pre-Accept error path.
// This relies on the pinned server.go's Serve/trackListener/Shutdown ordering
// (vendor/charm.land/ssh/server.go), not an SSH protocol guarantee.
// Later Accept calls need no notification, allocation or synchronization.
type registeredListener struct {
	net.Listener
	started chan error
}

func (l *registeredListener) finishStart(err error) {
	if l.started != nil {
		l.started <- err
		l.started = nil
	}
}

func (l *registeredListener) Accept() (net.Conn, error) {
	l.finishStart(nil)
	return l.Listener.Accept()
}

// serveOpened hands every opened listener to the running SSH server, and logs
// where each one listens. endpoints holds the endpoint of each listener. On a
// failure it closes every listener of the set, served or not: Serve already
// closed the one it refused, and closing a served listener ends its Serve.
//
// The log has no line for a listener that waits for its VRF device: noteWaiting
// said why it does not answer.
func (s *Server) serveOpened(network *ssh.Server, endpoints []vrfnet.Endpoint, opened []net.Listener) error {
	for i, listener := range opened {
		if err := s.serveListener(network, placedListener{Listener: listener, scope: endpoints[i].Scope()}); err != nil {
			closeListeners(opened[:i])
			closeListeners(opened[i+1:])
			return err
		}
	}
	for i, listener := range opened {
		if !s.waiting.has(endpoints[i]) {
			s.logger.Info("SSH server listening", "address", listenerText(placedListener{Listener: listener, scope: endpoints[i].Scope()}))
		}
	}
	return nil
}

// serveListener starts one lifecycle goroutine and waits for actual listener
// admission or Serve's actual early error. Start holds lifecycle until every
// successfully bound primary/extra listener has completed this handshake.
func (s *Server) serveListener(network *ssh.Server, listener net.Listener) error {
	started := make(chan error, 1)
	registered := &registeredListener{Listener: listener, started: started}
	go func() {
		err := network.Serve(registered)
		registered.finishStart(err)
		if err == nil {
			return
		}
		if errors.Is(err, ssh.ErrServerClosed) {
			return
		}
		// Reconfigure closes a listener a reload removed, and a failed
		// Start or Reconfigure closes the set it bound: Serve then answers
		// the closed listener's Accept error, which is the stop, not a fault.
		if errors.Is(err, net.ErrClosed) {
			return
		}
		s.logger.Error("SSH server error", "address", listenerText(listener), "error", err)
	}()
	return <-started
}
