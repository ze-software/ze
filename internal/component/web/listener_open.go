// Design: docs/architecture/bfd.md -- a listener follows the VRF device of its instance
// Design: docs/architecture/web-interface.md -- per-instance self-signed TLS certificates
// Overview: server.go -- WebServer ListenAndServe, Reconfigure, and getCertificate

package web

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/selfcert"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/core/vrffollow"
	"github.com/ze-software/ze/internal/core/vrfnet"
)

// errNoFollower refuses a named network instance when the web server has no
// Follower and could never learn that a lost VRF device returned.
var errNoFollower = errors.New("this web server follows no VRF device, so it can listen in the default network instance only")

// webSocketOpener opens a listening socket on device (empty for default).
type webSocketOpener func(ctx context.Context, device, network, address string) (net.Listener, error)

// webCertSet holds the parsed TLS certificate(s) currently served by WebServer.
// When byInstance is nil, primary is served for every listener (named PKI
// certificate or default-only self-signed certificate). When byInstance is
// non-nil, each named network instance serves its own self-signed certificate
// and default-instance listeners serve primary.
type webCertSet struct {
	primary    *tls.Certificate
	byInstance map[string]*tls.Certificate
}

func buildWebCertSet(defaultCertPEM, defaultKeyPEM []byte, byInstance map[string]selfcert.PEMPair) (*webCertSet, error) {
	set := &webCertSet{}
	if len(defaultCertPEM) > 0 || len(defaultKeyPEM) > 0 {
		if len(defaultCertPEM) == 0 {
			return nil, errWebServerCertificateAndKeyPem
		}
		if len(defaultKeyPEM) == 0 {
			return nil, errWebServerCertificateAndKeyPem
		}
		cert, err := tls.X509KeyPair(defaultCertPEM, defaultKeyPEM)
		if err != nil {
			return nil, fmt.Errorf("web server: parse TLS key pair: %w", err)
		}
		set.primary = &cert
	}
	if len(byInstance) > 0 {
		set.byInstance = make(map[string]*tls.Certificate, len(byInstance))
		for inst, pair := range byInstance {
			if len(pair.CertPEM) == 0 {
				return nil, fmt.Errorf("instance %s: %w", inst, errWebServerCertificateAndKeyPem)
			}
			if len(pair.KeyPEM) == 0 {
				return nil, fmt.Errorf("instance %s: %w", inst, errWebServerCertificateAndKeyPem)
			}
			cert, err := tls.X509KeyPair(pair.CertPEM, pair.KeyPEM)
			if err != nil {
				return nil, fmt.Errorf("web server: instance %s: parse TLS key pair: %w", inst, err)
			}
			set.byInstance[inst] = &cert
		}
	}
	if set.primary == nil && len(set.byInstance) == 0 {
		return nil, errWebServerCertificateAndKeyPem
	}
	return set, nil
}

// webListenNetwork selects tcp6 for bracketed IPv6 addresses so Go sets
// IPV6_V6ONLY, matching RegisterListenerV6Only("web"), and tcp4 otherwise.
func webListenNetwork(addr string) string {
	if strings.Contains(addr, "[") {
		return "tcp6"
	}
	return "tcp4"
}

func resolveWebConfigEndpoints(cfg WebConfig) ([]vrfnet.Endpoint, error) {
	if len(cfg.Listeners) > 0 {
		out := make([]vrfnet.Endpoint, len(cfg.Listeners))
		for i, ep := range cfg.Listeners {
			if err := ep.Validate(); err != nil {
				return nil, fmt.Errorf("web server: %w", err)
			}
			out[i] = ep
		}
		return out, nil
	}
	if len(cfg.ListenAddrs) == 0 {
		return nil, errWebServerAtLeastOneListen
	}
	if slices.Contains(cfg.ListenAddrs, "") {
		return nil, errWebServerListenAddressMustNot
	}
	out := make([]vrfnet.Endpoint, 0, len(cfg.ListenAddrs))
	for _, addr := range cfg.ListenAddrs {
		ep, err := vrfnet.NewEndpoint(networkinstance.DefaultScope(), addr)
		if err != nil {
			return nil, fmt.Errorf("web server: %w", err)
		}
		out = append(out, ep)
	}
	return out, nil
}

func (s *WebServer) openListener(ctx context.Context, endpoint vrfnet.Endpoint) (net.Listener, error) {
	if err := endpoint.Validate(); err != nil {
		return nil, fmt.Errorf("web server bind: %w", err)
	}
	transport := webListenNetwork(endpoint.Address())
	if endpoint.Scope().IsDefault() {
		raw, err := s.openSocket(ctx, "", transport, endpoint.Address())
		if err != nil {
			return nil, fmt.Errorf("web server bind %s: %w", endpoint, err)
		}
		return raw, nil
	}
	if s.follower == nil {
		return nil, fmt.Errorf("web server bind %s: %w", endpoint, errNoFollower)
	}
	ln, err := vrffollow.Listen(ctx, vrffollow.ListenerInputs{
		Follower: s.follower,
		Endpoint: endpoint,
		Network:  transport,
		Open:     s.openSocket,
		Waiting:  func(cause error) { s.noteWaiting(endpoint, cause) },
	})
	if errors.Is(err, vrffollow.ErrNoDevice) {
		return nil, refuseAbsentDevice(endpoint, err)
	}
	if err != nil {
		return nil, fmt.Errorf("web server bind: %w", err)
	}
	return ln, nil
}

func refuseAbsentDevice(endpoint vrfnet.Endpoint, cause error) error {
	var problem textbuf.Buffer
	return opererr.Wrap(cause,
		problem.Str("web server cannot listen on ").Str(endpoint.String()).String(),
		"the network instance has lost its device, so nothing could reach the web server there",
		networkinstance.MissingDeviceFix())
}

func (s *WebServer) noteWaiting(endpoint vrfnet.Endpoint, cause error) {
	vrffollow.ReportWaiting(vrffollow.WaitingReport{
		Logger:   s.logger,
		Source:   authServiceWeb,
		Service:  authServiceWeb,
		Endpoint: endpoint,
	}, cause)
}

func resolvedEndpoint(configured vrfnet.Endpoint, ln net.Listener) vrfnet.Endpoint {
	ep, err := vrfnet.NewEndpoint(configured.Scope(), ln.Addr().String())
	if err != nil {
		return configured
	}
	return ep
}

// webEndpointDiff computes which endpoints to keep, add, and remove when
// transitioning from oldEps to newEps. Endpoints are compared by both network
// instance and address.
func webEndpointDiff(oldEps, newEps []vrfnet.Endpoint) (keep, add, remove []vrfnet.Endpoint) {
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
