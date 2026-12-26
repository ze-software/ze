// Design: docs/architecture/resolve.md -- default HTTP transport and Go resolver guard
// Related: network.go -- shared RealDialer wired into the default transport
// Related: lookup.go -- single name lookup that replaces Go's default resolver

package network

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	defaultHTTPDialTimeout = 30 * time.Second
	dnsStatusNoError       = "NOERROR"
	dnsStatusNXDomain      = "NXDOMAIN"
)

// ErrGoResolverRefused is returned by Go's replaced net.DefaultResolver after
// EnforceNoResolvConf is installed so any unconverted or vendored caller fails
// loudly instead of consulting /etc/resolv.conf.
var ErrGoResolverRefused = errors.New("default DNS resolver is disabled in Ze; use network.LookupHost instead")

var (
	guardMu      sync.Mutex
	hostResolver = captureInitialHostResolver()
)

func captureInitialHostResolver() *net.Resolver {
	if net.DefaultResolver != nil {
		return net.DefaultResolver
	}
	return &net.Resolver{}
}

// HTTPTransportOption configures a transport built by NewHTTPTransport.
type HTTPTransportOption func(*httpTransportConfig) error

type httpTransportConfig struct {
	localAddr *net.TCPAddr
	timeout   time.Duration
	checkAddr func(addr netip.Addr) error
}

// WithDialSource binds outgoing TCP connections of the HTTP transport to src.
// SourceUnstated, SourceListener, and unspecified addresses are refused.
func WithDialSource(src SourceAddress) HTTPTransportOption {
	return func(cfg *httpTransportConfig) error {
		laddr, err := src.LocalTCPAddr()
		if err != nil {
			return err
		}
		cfg.localAddr = laddr
		return nil
	}
}

// WithDialTimeout sets the combined lookup and TCP connect timeout on the
// transport's dialer. Values <= 0 are refused.
func WithDialTimeout(timeout time.Duration) HTTPTransportOption {
	return func(cfg *httpTransportConfig) error {
		if timeout <= 0 {
			return fmt.Errorf("http transport dial timeout must be positive, got %s", timeout)
		}
		cfg.timeout = timeout
		return nil
	}
}

// WithDialCheckAddr installs a per-candidate address check called with each
// resolved numeric IP before connecting.
func WithDialCheckAddr(check func(addr netip.Addr) error) HTTPTransportOption {
	return func(cfg *httpTransportConfig) error {
		cfg.checkAddr = check
		return nil
	}
}

// CloneDefaultHTTPTransport clones http.DefaultTransport (preserving its
// certpath.Enforce TLS policy, HTTP/2 support, and timeouts) and wires its
// DialContext through RealDialer so host names resolve exclusively via
// LookupHost.
func CloneDefaultHTTPTransport() *http.Transport {
	guardMu.Lock()
	base, ok := http.DefaultTransport.(*http.Transport)
	if !ok {
		guardMu.Unlock()
		panic("BUG: http.DefaultTransport was replaced with a non-*http.Transport value")
	}
	cloned := base.Clone()
	guardMu.Unlock()

	dialer := &RealDialer{Timeout: defaultHTTPDialTimeout}
	cloned.DialContext = dialer.DialContext
	cloned.Dial = nil //nolint:staticcheck // clear deprecated Dial hook so DialContext always runs
	return cloned
}

// NewHTTPTransport clones http.DefaultTransport (preserving its
// certpath.Enforce TLS policy and HTTP/2 settings) and wires DialContext
// through a RealDialer configured by opts.
func NewHTTPTransport(opts ...HTTPTransportOption) (*http.Transport, error) {
	cfg := httpTransportConfig{
		timeout: defaultHTTPDialTimeout,
	}
	for _, opt := range opts {
		if opt == nil {
			continue
		}
		if err := opt(&cfg); err != nil {
			return nil, err
		}
	}
	tr := CloneDefaultHTTPTransport()
	dialer := &RealDialer{
		LocalAddr: cfg.localAddr,
		Timeout:   cfg.timeout,
		CheckAddr: cfg.checkAddr,
	}
	tr.DialContext = dialer.DialContext
	return tr, nil
}

// EnforceNoResolvConf installs Ze's process-wide /etc/resolv.conf guard:
//  1. Replaces http.DefaultTransport.(*http.Transport).DialContext with
//     RealDialer so every default http.Client and cloned transport resolves
//     names through LookupHost.
//  2. Replaces net.DefaultResolver with a PreferGo + StrictErrors resolver
//     whose Dial sends no packet and returns ErrGoResolverRefused naming
//     network.LookupHost. PreferGo is required so macOS never bypasses Dial
//     through the OS resolver.
//
// Programs call EnforceNoResolvConf first in main, beside
// certpath.EnforceDefaultTransport. Returns a one-shot restore function for
// tests. Safe for concurrent use.
func EnforceNoResolvConf() func() {
	guardMu.Lock()
	transport, ok := http.DefaultTransport.(*http.Transport)
	if !ok {
		guardMu.Unlock()
		panic("BUG: http.DefaultTransport was replaced before main installed the no-resolv.conf guard")
	}
	prevResolver := net.DefaultResolver
	prevDialContext := transport.DialContext
	prevDial := transport.Dial //nolint:staticcheck // preserve deprecated field for exact test restoration

	dialer := &RealDialer{Timeout: defaultHTTPDialTimeout}
	transport.DialContext = dialer.DialContext
	transport.Dial = nil //nolint:staticcheck // ensure DialContext takes precedence
	net.DefaultResolver = &net.Resolver{
		PreferGo:     true,
		StrictErrors: true,
		Dial:         refusedGoResolverDial,
	}
	guardMu.Unlock()

	var once sync.Once
	return func() {
		once.Do(func() {
			guardMu.Lock()
			net.DefaultResolver = prevResolver
			transport.DialContext = prevDialContext
			transport.Dial = prevDial //nolint:staticcheck // restore exact previous value
			guardMu.Unlock()
		})
	}
}

func refusedGoResolverDial(_ context.Context, _, _ string) (net.Conn, error) {
	return nil, ErrGoResolverRefused
}

// EnableHostResolverForTooling restores the host OS resolver for developer
// tooling (./le and test harnesses) and registers an adapter backed by it as
// the process DNSClient. Shipped ze programs MUST NOT call this function.
// Returns a one-shot restore function. Safe for concurrent use.
func EnableHostResolverForTooling() func() {
	guardMu.Lock()
	prevResolver := net.DefaultResolver
	net.DefaultResolver = hostResolver
	guardMu.Unlock()

	restoreClient := RegisterDNSClient(&hostDNSClient{resolver: hostResolver})

	var once sync.Once
	return func() {
		once.Do(func() {
			restoreClient()
			guardMu.Lock()
			net.DefaultResolver = prevResolver
			guardMu.Unlock()
		})
	}
}

type hostDNSClient struct {
	resolver *net.Resolver
}

func (c *hostDNSClient) Resolve(ctx context.Context, name string, qtype uint16) ([]string, uint32, string, error) {
	switch qtype {
	case DNSTypeA:
		return lookupHostIPRecords(ctx, c.resolver, "ip4", name)
	case DNSTypeAAAA:
		return lookupHostIPRecords(ctx, c.resolver, "ip6", name)
	case DNSTypePTR:
		addr, ok := parseReverseARPA(name)
		if !ok {
			return nil, 0, "", fmt.Errorf("host resolver: invalid PTR name %q", name)
		}
		names, err := c.resolver.LookupAddr(ctx, addr.String())
		if err != nil {
			if isHostResolverNotFound(err) {
				return nil, 0, dnsStatusNXDomain, nil
			}
			return nil, 0, "", err
		}
		return names, 0, dnsStatusNoError, nil
	case DNSTypeTXT:
		records, err := c.resolver.LookupTXT(ctx, name)
		if err != nil {
			if isHostResolverNotFound(err) {
				return nil, 0, dnsStatusNXDomain, nil
			}
			return nil, 0, "", err
		}
		return records, 0, dnsStatusNoError, nil
	default:
		return nil, 0, "", fmt.Errorf("host resolver: unsupported DNS record type %d", qtype)
	}
}

func lookupHostIPRecords(ctx context.Context, resolver *net.Resolver, nw, name string) ([]string, uint32, string, error) {
	ips, err := resolver.LookupIP(ctx, nw, name)
	if err != nil {
		if isHostResolverNotFound(err) {
			return nil, 0, dnsStatusNXDomain, nil
		}
		return nil, 0, "", err
	}
	records := make([]string, 0, len(ips))
	for _, ip := range ips {
		if addr, ok := netip.AddrFromSlice(ip); ok {
			records = append(records, addr.Unmap().String())
		}
	}
	return records, 0, dnsStatusNoError, nil
}

func isHostResolverNotFound(err error) bool {
	if dnsErr, ok := errors.AsType[*net.DNSError](err); ok {
		return dnsErr.IsNotFound
	}
	return false
}

func parseReverseARPA(name string) (netip.Addr, bool) {
	lower := strings.ToLower(strings.TrimSuffix(name, "."))
	if prefix, ok := strings.CutSuffix(lower, ".in-addr.arpa"); ok {
		return parseIPv4ReverseARPA(prefix)
	}
	if prefix, ok := strings.CutSuffix(lower, ".ip6.arpa"); ok {
		return parseIPv6ReverseARPA(prefix)
	}
	return netip.Addr{}, false
}

func parseIPv4ReverseARPA(prefix string) (netip.Addr, bool) {
	parts := strings.Split(prefix, ".")
	if len(parts) != 4 {
		return netip.Addr{}, false
	}
	var octets [4]byte
	for i, part := range parts {
		val, err := strconv.ParseUint(part, 10, 8)
		if err != nil {
			return netip.Addr{}, false
		}
		octets[3-i] = byte(val)
	}
	return netip.AddrFrom4(octets), true
}

func parseIPv6ReverseARPA(prefix string) (netip.Addr, bool) {
	parts := strings.Split(prefix, ".")
	if len(parts) != 32 {
		return netip.Addr{}, false
	}
	var octets [16]byte
	for i, part := range parts {
		if len(part) != 1 {
			return netip.Addr{}, false
		}
		val, err := strconv.ParseUint(part, 16, 4)
		if err != nil {
			return netip.Addr{}, false
		}
		byteIdx := 15 - (i / 2)
		if i%2 == 0 {
			octets[byteIdx] |= byte(val)
		} else {
			octets[byteIdx] |= byte(val) << 4
		}
	}
	return netip.AddrFrom16(octets), true
}
