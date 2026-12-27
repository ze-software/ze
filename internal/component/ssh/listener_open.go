// Design: docs/architecture/bfd.md -- a listener follows the VRF device of its instance
// Overview: ssh.go -- Start and Reconfigure, which open and close these listeners
// Related: listener_start.go -- hands an opened listener to the SSH library

package ssh

import (
	"context"
	"errors"
	"fmt"
	"net"
	"slices"
	"sync"

	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/sourceaccess"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/core/vrffollow"
	"github.com/ze-software/ze/internal/core/vrfnet"
)

// errNoFollower refuses a named instance in a process that has no Follower, where a listener
// would never learn that its device was made again.
var errNoFollower = errors.New("this SSH server follows no VRF device, so it can listen in the default network instance only")

// socketOpener opens a listening socket on device, the VRF device of a named network
// instance. An empty device is the default instance.
type socketOpener func(ctx context.Context, device, network, address string) (net.Listener, error)

// waitingListeners holds each listener that has no socket, because the VRF device of its
// instance is absent or its address cannot be opened there. Its own lock is held for no call
// out of this type, so the callback of a listener can take it while another goroutine closes
// that listener. Safe for concurrent use.
type waitingListeners struct {
	mu        sync.Mutex
	endpoints map[vrfnet.Endpoint]struct{}
}

func (w *waitingListeners) add(endpoint vrfnet.Endpoint) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.endpoints == nil {
		w.endpoints = make(map[vrfnet.Endpoint]struct{})
	}
	w.endpoints[endpoint] = struct{}{}
}

func (w *waitingListeners) remove(endpoint vrfnet.Endpoint) {
	w.mu.Lock()
	defer w.mu.Unlock()
	delete(w.endpoints, endpoint)
}

func (w *waitingListeners) has(endpoint vrfnet.Endpoint) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	_, waits := w.endpoints[endpoint]
	return waits
}

// placedListener is a listener that knows the network instance it is in, for the log.
type placedListener struct {
	net.Listener
	scope networkinstance.Scope
}

// listenerText is the address that listener is bound to, with its network instance when that is
// a named one.
func listenerText(listener net.Listener) string {
	address := listener.Addr().String()
	placed, ok := listener.(placedListener)
	if !ok {
		return address
	}
	endpoint, err := vrfnet.NewEndpoint(placed.scope, address)
	if err != nil {
		return address
	}
	return endpoint.String()
}

// configuredEndpoints answers where the config puts the listeners. A config that names none
// has one, at Listen in the default instance.
func (s *Server) configuredEndpoints() ([]vrfnet.Endpoint, error) {
	if len(s.config.Listeners) > 0 {
		return slices.Clone(s.config.Listeners), nil
	}
	return defaultInstanceEndpoints(s.config.Listen)
}

// defaultInstanceEndpoints is the listener set of a config that names no listener.
func defaultInstanceEndpoints(address string) ([]vrfnet.Endpoint, error) {
	endpoint, err := vrfnet.NewEndpoint(networkinstance.DefaultScope(), address)
	if err != nil {
		return nil, err
	}
	return []vrfnet.Endpoint{endpoint}, nil
}

// openListeners opens a listener at every endpoint, or none. On the first failure it closes
// what it opened and answers an error that names the endpoint, so a caller never holds a
// partial set. Each listener is wrapped in a sourceaccess.Listener, so a refused source is
// closed before the SSH banner.
//
// A listener of a named network instance outlives the VRF device of that instance. With a
// context of vrffollow.WithWait it can open while the device does not exist, and then has a
// socket when the device is made. It never opens in another instance.
func (s *Server) openListeners(ctx context.Context, endpoints []vrfnet.Endpoint) ([]net.Listener, error) {
	policy := s.currentSourceAccess()
	opened := make([]net.Listener, 0, len(endpoints))
	for _, endpoint := range endpoints {
		listener, err := s.openListener(ctx, endpoint)
		if err != nil {
			closeListeners(opened)
			return nil, err
		}
		opened = append(opened, sourceaccess.NewListener(listener, policy, &s.accessCounts))
	}
	return opened, nil
}

func (s *Server) openListener(ctx context.Context, endpoint vrfnet.Endpoint) (net.Listener, error) {
	if err := endpoint.Validate(); err != nil {
		return nil, fmt.Errorf("bind SSH server: %w", err)
	}
	if endpoint.Scope().IsDefault() {
		listener, err := s.openSocket(ctx, endpoint.Device(), endpoint.TCPNetwork(), endpoint.Address())
		if err != nil {
			return nil, fmt.Errorf("bind SSH server on %s: %w", endpoint, err)
		}
		return listener, nil
	}
	if s.config.Follower == nil {
		return nil, fmt.Errorf("bind SSH server on %s: %w", endpoint, errNoFollower)
	}
	listener, err := vrffollow.Listen(ctx, vrffollow.ListenerInputs{
		Follower: s.config.Follower,
		Endpoint: endpoint,
		Network:  endpoint.TCPNetwork(),
		Open:     s.openSocket,
		Waiting:  func(cause error) { s.noteWaiting(endpoint, cause) },
	})
	if errors.Is(err, vrffollow.ErrNoDevice) {
		return nil, refuseAbsentDevice(endpoint, err)
	}
	if err != nil {
		return nil, fmt.Errorf("bind SSH server: %w", err) // err names the endpoint
	}
	return listener, nil
}

// refuseAbsentDevice is the answer to a commit that opens endpoint while the VRF device of its
// instance does not exist. A commit under network or interface makes the device before SSH
// moves, and each other commit does not.
func refuseAbsentDevice(endpoint vrfnet.Endpoint, cause error) error {
	var problem textbuf.Buffer
	return opererr.Wrap(cause,
		problem.Str("SSH cannot listen on ").Str(endpoint.String()).String(),
		"the network instance has lost its device, so nothing could reach SSH there",
		networkinstance.MissingDeviceFix())
}

// noteWaiting is what a listener of a named instance calls, once for each cause, when it has
// no socket, and with nil when it has one again or is closed. The goroutine that calls it can
// be one that closes the listener and holds s.mu, so it takes no lock but the one of
// s.waiting.
func (s *Server) noteWaiting(endpoint vrfnet.Endpoint, cause error) {
	if cause == nil {
		s.waiting.remove(endpoint)
	} else {
		s.waiting.add(endpoint)
	}
	vrffollow.ReportWaiting(vrffollow.WaitingReport{
		Logger:   s.logger,
		Source:   componentSSH,
		Service:  "SSH",
		Endpoint: endpoint,
	}, cause)
}

// setServed records the serving set: the first listener answers Address, and endpoints
// answers Addresses. When listeners is empty, every listener is closed while the server
// stays alive for a later Reconfigure. The caller MUST hold s.mu.
func (s *Server) setServed(endpoints []vrfnet.Endpoint, listeners []net.Listener) {
	recorded := slices.Clone(endpoints)
	for i, endpoint := range recorded {
		if i >= len(listeners) {
			break
		}
		if listeners[i] == nil {
			continue
		}
		if s.waiting.has(endpoint) {
			continue
		}
		if _, port, err := net.SplitHostPort(endpoint.Address()); err == nil && port == "0" {
			if bound, err := vrfnet.NewEndpoint(endpoint.Scope(), listeners[i].Addr().String()); err == nil {
				recorded[i] = bound
			}
		}
	}
	s.endpoints = recorded
	if len(listeners) == 0 {
		s.listener = nil
		s.extraListeners = nil
	} else {
		s.listener = listeners[0]
		s.extraListeners = slices.Clone(listeners[1:])
	}
	s.warnIfNoDefaultListener(recorded)
}

// ListeningOn answers the address of the first listener that has a socket, with its network
// instance when that is a named one. It answers false when no listener has a socket. Safe for
// concurrent use.
func (s *Server) ListeningOn() (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, endpoint := range s.endpoints {
		if s.waiting.has(endpoint) {
			continue
		}
		return listenerText(placedListener{Listener: s.listenerAt(i), scope: endpoint.Scope()}), true
	}
	return "", false
}
