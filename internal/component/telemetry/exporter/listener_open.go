//go:build ze_telemetry

// Design: docs/architecture/bfd.md -- a listener follows the VRF device of its instance
// Overview: server.go -- Prometheus HTTP server start and Reconfigure

package exporter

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

// errNoFollower refuses a named network instance when the Prometheus exporter
// has no Follower and could never learn that a lost VRF device returned.
var errNoFollower = errors.New("this Prometheus exporter follows no VRF device, so it can listen in the default network instance only")

type exporterSocketOpener func(ctx context.Context, device, network, address string) (net.Listener, error)

func (e endpoint) toVRFEndpoint() (vrfnet.Endpoint, error) {
	var named *string
	if e.Instance != "" {
		named = &e.Instance
	}
	scope, err := networkinstance.ScopeFromWire(named)
	if err != nil {
		return vrfnet.Endpoint{}, err
	}
	return vrfnet.NewEndpoint(scope, e.joinHostPort())
}

func resolveExporterEndpoints(cfg telemetryConfig) ([]vrfnet.Endpoint, error) {
	if len(cfg.VRFEndpoints) > 0 {
		out := make([]vrfnet.Endpoint, len(cfg.VRFEndpoints))
		for i, ep := range cfg.VRFEndpoints {
			if err := ep.Validate(); err != nil {
				return nil, fmt.Errorf("metrics server: %w", err)
			}
			out[i] = ep
		}
		return out, nil
	}
	if len(cfg.Endpoints) == 0 {
		return nil, errors.New("metrics server: at least one endpoint is required")
	}
	out := make([]vrfnet.Endpoint, 0, len(cfg.Endpoints))
	for _, ep := range cfg.Endpoints {
		vrfEp, err := ep.toVRFEndpoint()
		if err != nil {
			return nil, fmt.Errorf("metrics server: %w", err)
		}
		out = append(out, vrfEp)
	}
	return out, nil
}

func (s *server) openListener(ctx context.Context, ep vrfnet.Endpoint) (net.Listener, error) {
	if err := ep.Validate(); err != nil {
		return nil, fmt.Errorf("metrics server listen: %w", err)
	}
	opener := s.openSocket
	if opener == nil {
		opener = vrfnet.Listen
	}
	if ep.Scope().IsDefault() {
		raw, err := opener(ctx, "", ep.TCPNetwork(), ep.Address())
		if err != nil {
			return nil, fmt.Errorf("metrics server listen %s: %w", ep, err)
		}
		return raw, nil
	}
	if s.follower == nil {
		return nil, fmt.Errorf("metrics server listen %s: %w", ep, errNoFollower)
	}
	ln, err := vrffollow.Listen(ctx, vrffollow.ListenerInputs{
		Follower: s.follower,
		Endpoint: ep,
		Network:  ep.TCPNetwork(),
		Open:     opener,
		Waiting:  func(cause error) { s.noteWaiting(ep, cause) },
	})
	if errors.Is(err, vrffollow.ErrNoDevice) {
		return nil, refuseAbsentDevice(ep, err)
	}
	if err != nil {
		return nil, fmt.Errorf("metrics server listen %s: %w", ep, err)
	}
	return ln, nil
}

func refuseAbsentDevice(ep vrfnet.Endpoint, cause error) error {
	var problem textbuf.Buffer
	return opererr.Wrap(cause,
		problem.Str("Prometheus exporter cannot listen on ").Str(ep.String()).String(),
		"the network instance has lost its device, so nothing could scrape Prometheus metrics there",
		networkinstance.MissingDeviceFix())
}

func (s *server) noteWaiting(ep vrfnet.Endpoint, cause error) {
	vrffollow.ReportWaiting(vrffollow.WaitingReport{
		Logger:   loginLog,
		Source:   "telemetry.prometheus",
		Service:  "Prometheus exporter",
		Endpoint: ep,
	}, cause)
}

func resolvedExporterEndpoint(configured vrfnet.Endpoint, ln net.Listener) vrfnet.Endpoint {
	ep, err := vrfnet.NewEndpoint(configured.Scope(), ln.Addr().String())
	if err != nil {
		return configured
	}
	return ep
}

func exporterEndpointDiff(oldEps, newEps []vrfnet.Endpoint) (keep, add, remove []vrfnet.Endpoint) {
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
