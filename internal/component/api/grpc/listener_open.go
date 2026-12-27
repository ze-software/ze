// Design: docs/architecture/bfd.md -- a listener follows the VRF device of its instance
// Overview: server.go -- GRPCServer Start, Serve, and Reconfigure

package grpc

import (
	"context"
	"errors"
	"fmt"
	"net"
	"slices"

	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/core/vrffollow"
	"github.com/ze-software/ze/internal/core/vrfnet"
)

// errNoFollower refuses a named network instance when the gRPC server has no
// Follower and could never learn that a lost VRF device returned.
var errNoFollower = errors.New("this gRPC server follows no VRF device, so it can listen in the default network instance only")

type grpcSocketOpener func(ctx context.Context, device, network, address string) (net.Listener, error)

func resolveGRPCConfigEndpoints(cfg GRPCConfig) ([]vrfnet.Endpoint, error) {
	if len(cfg.Listeners) > 0 {
		out := make([]vrfnet.Endpoint, len(cfg.Listeners))
		for i, ep := range cfg.Listeners {
			if err := ep.Validate(); err != nil {
				return nil, fmt.Errorf("gRPC server: %w", err)
			}
			out[i] = ep
		}
		return out, nil
	}
	if len(cfg.ListenAddrs) == 0 {
		return nil, errors.New("at least one listen address is required")
	}
	if slices.Contains(cfg.ListenAddrs, "") {
		return nil, errors.New("listen address must not be empty")
	}
	out := make([]vrfnet.Endpoint, 0, len(cfg.ListenAddrs))
	for _, addr := range cfg.ListenAddrs {
		ep, err := vrfnet.NewEndpoint(networkinstance.DefaultScope(), addr)
		if err != nil {
			return nil, err
		}
		out = append(out, ep)
	}
	return out, nil
}

func (s *GRPCServer) openListener(ctx context.Context, endpoint vrfnet.Endpoint) (net.Listener, error) {
	if err := endpoint.Validate(); err != nil {
		return nil, fmt.Errorf("listen gRPC API: %w", err)
	}
	if endpoint.Scope().IsDefault() {
		raw, err := s.openSocket(ctx, "", endpoint.TCPNetwork(), endpoint.Address())
		if err != nil {
			return nil, fmt.Errorf("listen %s: %w", endpoint, err)
		}
		return raw, nil
	}
	if s.follower == nil {
		return nil, fmt.Errorf("listen %s: %w", endpoint, errNoFollower)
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
		return nil, fmt.Errorf("listen gRPC API: %w", err)
	}
	return ln, nil
}

func refuseAbsentDevice(endpoint vrfnet.Endpoint, cause error) error {
	var problem textbuf.Buffer
	return opererr.Wrap(cause,
		problem.Str("gRPC API cannot listen on ").Str(endpoint.String()).String(),
		"the network instance has lost its device, so nothing could reach the gRPC API there",
		networkinstance.MissingDeviceFix())
}

func (s *GRPCServer) noteWaiting(endpoint vrfnet.Endpoint, cause error) {
	vrffollow.ReportWaiting(vrffollow.WaitingReport{
		Logger:   logger,
		Source:   "api.grpc",
		Service:  "gRPC API",
		Endpoint: endpoint,
	}, cause)
}

func resolvedGRPCEndpoint(configured vrfnet.Endpoint, ln net.Listener) vrfnet.Endpoint {
	ep, err := vrfnet.NewEndpoint(configured.Scope(), ln.Addr().String())
	if err != nil {
		return configured
	}
	return ep
}

func grpcEndpointDiff(oldEps, newEps []vrfnet.Endpoint) (keep, add, remove []vrfnet.Endpoint) {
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
