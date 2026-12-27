// Design: docs/architecture/bfd.md -- a listener follows the VRF device of its instance
// Overview: server.go -- gNMI Server Serve and Reconfigure

package gnmi

import (
	"context"
	"errors"
	"fmt"
	"net"

	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/core/vrffollow"
	"github.com/ze-software/ze/internal/core/vrfnet"
)

// errNoFollower refuses a named network instance when the gNMI server has no
// Follower and could never learn that a lost VRF device returned.
var errNoFollower = errors.New("this gNMI server follows no VRF device, so it can listen in the default network instance only")

type gnmiSocketOpener func(ctx context.Context, device, network, address string) (net.Listener, error)

func resolveGNMIConfigEndpoints(cfg Config) ([]vrfnet.Endpoint, error) {
	if len(cfg.Listeners) > 0 {
		out := make([]vrfnet.Endpoint, len(cfg.Listeners))
		for i, ep := range cfg.Listeners {
			if err := ep.Validate(); err != nil {
				return nil, fmt.Errorf("gnmi: %w", err)
			}
			out[i] = ep
		}
		return out, nil
	}
	if cfg.ListenAddr == "" {
		return nil, errors.New("gnmi: listen address is required")
	}
	ep, err := vrfnet.NewEndpoint(networkinstance.DefaultScope(), cfg.ListenAddr)
	if err != nil {
		return nil, fmt.Errorf("gnmi: %w", err)
	}
	return []vrfnet.Endpoint{ep}, nil
}

func (s *Server) openListener(ctx context.Context, endpoint vrfnet.Endpoint) (net.Listener, error) {
	if err := endpoint.Validate(); err != nil {
		return nil, fmt.Errorf("gnmi: listen: %w", err)
	}
	if endpoint.Scope().IsDefault() {
		raw, err := s.openSocket(ctx, "", endpoint.TCPNetwork(), endpoint.Address())
		if err != nil {
			return nil, fmt.Errorf("gnmi: listen %s: %w", endpoint, err)
		}
		return raw, nil
	}
	if s.follower == nil {
		return nil, fmt.Errorf("gnmi: listen %s: %w", endpoint, errNoFollower)
	}
	ln, err := vrffollow.Listen(ctx, vrffollow.ListenerInputs{
		Follower: s.follower,
		Endpoint: endpoint,
		Network:  endpoint.TCPNetwork(),
		Open:     s.openSocket,
		Waiting:  func(cause error) { s.noteWaiting(endpoint, cause) },
	})
	if errors.Is(err, vrffollow.ErrNoDevice) {
		return nil, refuseAbsentDevice(endpoint, err)
	}
	if err != nil {
		return nil, fmt.Errorf("gnmi: listen %s: %w", endpoint, err)
	}
	return ln, nil
}

func refuseAbsentDevice(endpoint vrfnet.Endpoint, cause error) error {
	var problem textbuf.Buffer
	return opererr.Wrap(cause,
		problem.Str("gNMI cannot listen on ").Str(endpoint.String()).String(),
		"the network instance has lost its device, so nothing could reach gNMI there",
		networkinstance.MissingDeviceFix())
}

// noteWaiting updates the server's waiting-listener state and reports the
// transition to the log and operational report bus. Takes only s.waitingMu
// (never s.mu) as required by vrffollow.ListenerInputs.Waiting.
func (s *Server) noteWaiting(endpoint vrfnet.Endpoint, cause error) {
	s.waitingMu.Lock()
	if s.waiting == nil {
		s.waiting = make(map[vrfnet.Endpoint]bool)
	}
	if cause != nil {
		s.waiting[endpoint] = true
	} else {
		delete(s.waiting, endpoint)
	}
	s.waitingMu.Unlock()

	vrffollow.ReportWaiting(vrffollow.WaitingReport{
		Logger:   logger,
		Source:   gnmiDoctorService,
		Service:  "gNMI",
		Endpoint: endpoint,
	}, cause)
}

func (s *Server) isWaiting(endpoint vrfnet.Endpoint) bool {
	s.waitingMu.RLock()
	defer s.waitingMu.RUnlock()
	return s.waiting[endpoint]
}

func resolvedGNMIEndpoint(configured vrfnet.Endpoint, ln net.Listener) vrfnet.Endpoint {
	ep, err := vrfnet.NewEndpoint(configured.Scope(), ln.Addr().String())
	if err != nil {
		return configured
	}
	return ep
}

func gnmiEndpointDiff(oldEps, newEps []vrfnet.Endpoint) (keep, add, remove []vrfnet.Endpoint) {
	oldSet := make(map[vrfnet.Endpoint]struct{}, len(oldEps))
	for _, ep := range oldEps {
		oldSet[ep] = struct{}{}
	}
	newSet := make(map[vrfnet.Endpoint]struct{}, len(newEps))
	for _, ep := range newEps {
		newSet[ep] = struct{}{}
	}
	for _, ep := range newEps {
		if _, exists := oldSet[ep]; exists {
			keep = append(keep, ep)
		} else {
			add = append(add, ep)
		}
	}
	for _, ep := range oldEps {
		if _, exists := newSet[ep]; !exists {
			remove = append(remove, ep)
		}
	}
	return keep, add, remove
}
