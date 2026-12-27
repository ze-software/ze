// Design: docs/architecture/bfd.md -- a listener follows the VRF device of its instance
// Design: docs/architecture/web-interface.md -- per-instance self-signed TLS certificates
// Overview: server.go -- LGServer ListenAndServe, Reconfigure, and getCertificate

package lg

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"strings"

	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/selfcert"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/core/vrffollow"
	"github.com/ze-software/ze/internal/core/vrfnet"
)

// errNoFollower refuses a named network instance when the looking glass has no
// Follower and could never learn that a lost VRF device returned.
var errNoFollower = errors.New("this looking glass follows no VRF device, so it can listen in the default network instance only")

type lgSocketOpener func(ctx context.Context, device, network, address string) (net.Listener, error)

// lgCertSet holds the parsed TLS certificate(s) currently served by LGServer.
// When byInstance is nil, primary is served on every TLS listener (named PKI
// certificate or default-only self-signed certificate). When byInstance is
// non-nil, each named network instance serves its own self-signed certificate
// and default-instance listeners serve primary.
type lgCertSet struct {
	primary    *tls.Certificate
	byInstance map[string]*tls.Certificate
}

func buildLGCertSet(defaultCertPEM, defaultKeyPEM []byte, byInstance map[string]selfcert.PEMPair) (*lgCertSet, error) {
	set := &lgCertSet{}
	if len(defaultCertPEM) > 0 || len(defaultKeyPEM) > 0 {
		if len(defaultCertPEM) == 0 {
			return nil, errLgServerTlsEnabledButCertificate
		}
		if len(defaultKeyPEM) == 0 {
			return nil, errLgServerTlsEnabledButCertificate
		}
		pair, err := tls.X509KeyPair(defaultCertPEM, defaultKeyPEM)
		if err != nil {
			return nil, fmt.Errorf("lg server: parse TLS key pair: %w", err)
		}
		set.primary = &pair
	}
	if len(byInstance) > 0 {
		set.byInstance = make(map[string]*tls.Certificate, len(byInstance))
		for inst, pemPair := range byInstance {
			if len(pemPair.CertPEM) == 0 {
				return nil, fmt.Errorf("instance %s: %w", inst, errLgServerTlsEnabledButCertificate)
			}
			if len(pemPair.KeyPEM) == 0 {
				return nil, fmt.Errorf("instance %s: %w", inst, errLgServerTlsEnabledButCertificate)
			}
			pair, err := tls.X509KeyPair(pemPair.CertPEM, pemPair.KeyPEM)
			if err != nil {
				return nil, fmt.Errorf("lg server: instance %s: parse TLS key pair: %w", inst, err)
			}
			set.byInstance[inst] = &pair
		}
	}
	if set.primary == nil && len(set.byInstance) == 0 {
		return nil, errLgServerTlsEnabledButCertificate
	}
	return set, nil
}

func listenAddrEndpoint(listen ListenAddr) (vrfnet.Endpoint, error) {
	if listen.Endpoint.Validate() == nil {
		return listen.Endpoint, nil
	}
	if listen.Addr == "" {
		return vrfnet.Endpoint{}, errLgServerListenAddressMustNot
	}
	return vrfnet.NewEndpoint(networkinstance.DefaultScope(), listen.Addr)
}

// parseLGEndpointKey parses the map key accepted by UpdateListenerTLS into a
// typed Endpoint. Keys are either a bare address (default network instance) or
// "<addr> in network instance <name>" (the form Endpoint.String produces).
func parseLGEndpointKey(key string) (vrfnet.Endpoint, error) {
	if addr, instance, hasInstance := strings.Cut(key, " in network instance "); hasInstance {
		scope, err := networkinstance.NamedScope(instance)
		if err != nil {
			return vrfnet.Endpoint{}, err
		}
		return vrfnet.NewEndpoint(scope, addr)
	}
	return vrfnet.NewEndpoint(networkinstance.DefaultScope(), key)
}

func (s *LGServer) openListener(ctx context.Context, endpoint vrfnet.Endpoint) (net.Listener, error) {
	if err := endpoint.Validate(); err != nil {
		return nil, fmt.Errorf("lg server bind: %w", err)
	}
	if endpoint.Scope().IsDefault() {
		raw, err := s.openSocket(ctx, "", endpoint.TCPNetwork(), endpoint.Address())
		if err != nil {
			return nil, fmt.Errorf("lg server bind %s: %w", endpoint, err)
		}
		return raw, nil
	}
	if s.follower == nil {
		return nil, fmt.Errorf("lg server bind %s: %w", endpoint, errNoFollower)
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
		return nil, fmt.Errorf("lg server bind: %w", err)
	}
	return ln, nil
}

func refuseAbsentDevice(endpoint vrfnet.Endpoint, cause error) error {
	var problem textbuf.Buffer
	return opererr.Wrap(cause,
		problem.Str("looking glass cannot listen on ").Str(endpoint.String()).String(),
		"the network instance has lost its device, so nothing could reach the looking glass there",
		networkinstance.MissingDeviceFix())
}

func (s *LGServer) noteWaiting(endpoint vrfnet.Endpoint, cause error) {
	vrffollow.ReportWaiting(vrffollow.WaitingReport{
		Logger:   s.logger,
		Source:   "lg",
		Service:  "looking glass",
		Endpoint: endpoint,
	}, cause)
}

func resolvedLGEndpoint(configured vrfnet.Endpoint, ln net.Listener) vrfnet.Endpoint {
	ep, err := vrfnet.NewEndpoint(configured.Scope(), ln.Addr().String())
	if err != nil {
		return configured
	}
	return ep
}

func lgEndpointDiff(oldEps, newEps []vrfnet.Endpoint) (keep, add, remove []vrfnet.Endpoint) {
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
