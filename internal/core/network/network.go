// Package network provides injectable abstractions for network operations.
//
// Production code uses RealDialer and RealListenerFactory which delegate
// directly to the standard library with zero overhead beyond interface dispatch.
// Simulation and testing code can inject mock networks for deterministic execution.
//
// Design: docs/architecture/chaos-web-dashboard.md — simulation infrastructure
// Detail: md5_linux.go — TCP MD5 setsockopt for Linux
// Detail: md5_freebsd.go — TCP MD5 setsockopt for FreeBSD
// Detail: md5_darwin.go — TCP MD5 unsupported on macOS
// Detail: md5_other.go — TCP MD5 fallback for other platforms
// Related: guard.go -- default HTTP transport and Go resolver guard
// Related: source.go -- SourceAddress used by RealDialer.SetSourceAddress
// Related: source_vrf.go -- NormalizeDevice and VRF-bound UDP source helpers
package network

import (
	"context"
	"fmt"
	"net"
	"net/netip"
	"strings"
	"syscall"
	"time"

	"github.com/ze-software/ze/internal/core/network/source"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/core/vrfnet"
)

// Dialer abstracts outbound TCP connection creation.
//
// Production code uses RealDialer. Simulation code provides mock dialers
// that return mock connections (e.g., net.Pipe-based) without real TCP.
type Dialer interface {
	// DialContext connects to the address on the named network using the
	// provided context. Same semantics as net.Dialer.DialContext.
	DialContext(ctx context.Context, network, address string) (net.Conn, error)
}

// ListenerFactory abstracts inbound TCP listener creation.
//
// Production code uses RealListenerFactory. Simulation code provides mock
// factories that return mock listeners accepting mock connections.
type ListenerFactory interface {
	// Listen announces on the local network address.
	Listen(ctx context.Context, network, address string) (net.Listener, error)
}

// MD5Peer holds the MD5 key for a specific peer address.
// Used by RealListenerFactory to apply TCP_MD5SIG per peer on the listener socket.
type MD5Peer struct {
	Addr net.IP
	Key  string
}

// TCPMD5KeyMaxOctets is the longest TCP MD5 key Ze takes, in octets. It is the
// room Linux gives the key in its TCP_MD5SIG option (TCP_MD5SIG_MAXKEYLEN). The
// configuration refuses a longer password on every platform, so a file checked
// on one host loads on another.
//
// RFC 2385 Section 4.5: "It is strongly recommended that an implementation be able to support at minimum a key composed of a string of printable ASCII of 80 bytes or less, as this is current practice."
const TCPMD5KeyMaxOctets = 80

// TCPMD5Supported reports whether a TCP MD5 password (RFC 2385) that Ze is
// given takes effect on this platform. It is true on Linux alone. FreeBSD takes
// the key from setkey(8), and every other platform refuses the dial and the
// listen (setTCPMD5Sig).
func TCPMD5Supported() bool { return tcpMD5Supported() }

const (
	listenExampleIP         = "192.0.2.1"
	listenLocalhostV4       = "127.0.0.1"
	listenLocalhostV6       = "::1"
	minCandidateDialTimeout = 50 * time.Millisecond
	protoTCP                = "tcp"
	protoTCP4               = "tcp4"
	protoTCP6               = "tcp6"
	protoUDP                = "udp"
	protoUDP4               = "udp4"
	protoUDP6               = "udp6"
)

// RealDialer implements Dialer using Ze's single LookupHost seam and net.Dialer.
// Supports optional local address binding, connection timeout, per-candidate
// address checks, raw socket Control hooks, TCP MD5 authentication (RFC 2385),
// outgoing TTL / Hop Limit control for GTSM (RFC 5082), and VRF device binding.
type RealDialer struct {
	// LocalAddr is the local address to bind to for outgoing connections.
	// If nil, the OS chooses the local address.
	LocalAddr *net.TCPAddr

	// Timeout is the maximum duration for name lookup and connect combined.
	// Zero means no timeout (context deadline controls).
	Timeout time.Duration

	// PeerAddr is the remote peer IP for TCP MD5 socket option.
	// Required when MD5Key is set.
	PeerAddr net.IP

	// MD5Key is the TCP MD5 authentication password (RFC 2385).
	// When non-empty, TCP_MD5SIG is set on the socket before connect.
	MD5Key string

	// OutTTL is the outgoing IPv4 TTL or IPv6 Hop Limit.
	// Zero leaves the OS default unchanged.
	OutTTL uint8

	// Device is the device of the named network instance to connect from. Empty is
	// the default instance, and binds the socket to no device. A device that does
	// not exist fails the dial.
	Device string

	// Control, if non-nil, is called after creating the raw socket and applying
	// Ze's socket options (Device, MD5Key, OutTTL), before connecting.
	Control func(network, address string, c syscall.RawConn) error

	// CheckAddr, if non-nil, is called with each resolved numeric address
	// before opening a socket to it. Returning an error skips that candidate
	// without connecting.
	CheckAddr func(addr netip.Addr) error
}

// DialContext resolves host names through LookupHost (never Go's default
// resolver or /etc/resolv.conf) and dials the resulting numeric addresses
// directly. Concrete LocalAddr values restrict candidates to that address
// family. UDP dials the first matching address; TCP tries each candidate in
// order, sharing the remaining deadline fairly across candidates.
func (d *RealDialer) DialContext(ctx context.Context, nw, address string) (net.Conn, error) {
	proto, isIP := dialIPProto(nw)
	if !isIP {
		nd := d.buildNetDialer(nw, d.Timeout)
		return nd.DialContext(ctx, nw, address)
	}

	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return nil, err
	}

	srcAddr, err := d.localSourceAddr()
	if err != nil {
		return nil, err
	}

	if err := checkSourceMatchesNetwork(nw, srcAddr); err != nil {
		return nil, err
	}

	dialCtx := ctx
	if d.Timeout > 0 {
		var cancel context.CancelFunc
		dialCtx, cancel = context.WithTimeout(ctx, d.Timeout)
		defer cancel()
	}

	addrs, err := LookupHost(dialCtx, host)
	if err != nil {
		return nil, err
	}

	candidates, err := source.FilterAddrsForSource(host, nw, srcAddr, addrs)
	if err != nil {
		return nil, err
	}

	nd := d.buildNetDialer(proto, 0)
	if proto == protoUDP {
		return d.dialUDPFirst(dialCtx, &nd, candidates[0], port)
	}
	return d.dialTCPCandidates(dialCtx, &nd, candidates, port)
}

func dialIPProto(nw string) (string, bool) {
	switch nw {
	case protoTCP, protoTCP4, protoTCP6:
		return protoTCP, true
	case protoUDP, protoUDP4, protoUDP6:
		return protoUDP, true
	default:
		return "", false
	}
}

func (d *RealDialer) localSourceAddr() (netip.Addr, error) {
	if d.LocalAddr == nil {
		return netip.Addr{}, nil
	}
	if d.LocalAddr.IP == nil {
		return netip.Addr{}, nil
	}
	addr, ok := netip.AddrFromSlice(d.LocalAddr.IP)
	if !ok {
		return netip.Addr{}, fmt.Errorf("invalid local address %v", d.LocalAddr.IP)
	}
	return addr.Unmap(), nil
}

func checkSourceMatchesNetwork(nw string, srcAddr netip.Addr) error {
	if !srcAddr.IsValid() {
		return nil
	}
	_, err := source.FilterAddrsForSource("", nw, srcAddr, []netip.Addr{srcAddr})
	return err
}

func (d *RealDialer) needsSocketOpts() bool {
	if d.MD5Key != "" {
		return true
	}
	if d.OutTTL != 0 {
		return true
	}
	return NormalizeDevice(d.Device) != ""
}

func (d *RealDialer) needsControl() bool {
	if d.needsSocketOpts() {
		return true
	}
	return d.Control != nil
}

func (d *RealDialer) buildNetDialer(proto string, timeout time.Duration) net.Dialer {
	nd := net.Dialer{Timeout: timeout}
	if d.LocalAddr != nil {
		if proto == protoUDP {
			nd.LocalAddr = &net.UDPAddr{
				IP:   d.LocalAddr.IP,
				Port: d.LocalAddr.Port,
				Zone: d.LocalAddr.Zone,
			}
		} else {
			nd.LocalAddr = d.LocalAddr
		}
	}
	if !d.needsControl() {
		return nd
	}

	peerIP := d.PeerAddr
	password := d.MD5Key
	outTTL := d.OutTTL
	device := NormalizeDevice(d.Device)
	hasSocketOpts := d.needsSocketOpts()
	userControl := d.Control
	nd.Control = func(ctrlNetwork, controlAddress string, c syscall.RawConn) error {
		if hasSocketOpts {
			var sysErr error
			if err := c.Control(func(fd uintptr) {
				if device != "" {
					if err := vrfnet.Bind(int(fd), device); err != nil {
						sysErr = err
						return
					}
				}
				if password != "" {
					var md5Err error
					if device == "" {
						md5Err = setTCPMD5Sig(int(fd), peerIP, password)
					} else {
						md5Err = setTCPMD5SigInDevice(int(fd), peerIP, password, device)
					}
					if md5Err != nil {
						sysErr = md5Err
						return
					}
				}
				if outTTL != 0 {
					ttlIP := controlAddressIP(controlAddress, peerIP)
					if ttlIP == nil {
						sysErr = fmt.Errorf("ttl peer address %q is not an IP address", controlAddress)
						return
					}
					if err := setIPTTL(int(fd), ttlIP, outTTL); err != nil {
						if !IsIPTTLUnsupported(err) {
							sysErr = err
							return
						}
					}
				}
			}); err != nil {
				return fmt.Errorf("raw conn control: %w", err)
			}
			if sysErr != nil {
				return sysErr
			}
		}
		if userControl != nil {
			return userControl(ctrlNetwork, controlAddress, c)
		}
		return nil
	}
	return nd
}

func candidateNetwork(proto string, addr netip.Addr) string {
	if addr.Unmap().Is4() {
		if proto == protoUDP {
			return protoUDP4
		}
		return protoTCP4
	}
	if proto == protoUDP {
		return protoUDP6
	}
	return protoTCP6
}

func (d *RealDialer) dialUDPFirst(ctx context.Context, nd *net.Dialer, addr netip.Addr, port string) (net.Conn, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	unmapped := addr.Unmap()
	if d.CheckAddr != nil {
		if err := d.CheckAddr(unmapped); err != nil {
			return nil, err
		}
	}
	target := net.JoinHostPort(unmapped.String(), port)
	return nd.DialContext(ctx, candidateNetwork(protoUDP, unmapped), target)
}

func (d *RealDialer) dialTCPCandidates(ctx context.Context, nd *net.Dialer, candidates []netip.Addr, port string) (net.Conn, error) {
	deadline, hasDeadline := ctx.Deadline()
	var firstErr error
	for i, addr := range candidates {
		if err := ctx.Err(); err != nil {
			if firstErr != nil {
				return nil, firstErr
			}
			return nil, err
		}
		unmapped := addr.Unmap()
		if d.CheckAddr != nil {
			if err := d.CheckAddr(unmapped); err != nil {
				if firstErr == nil {
					firstErr = err
				}
				continue
			}
		}

		attemptCtx := ctx
		var attemptCancel context.CancelFunc
		if hasDeadline {
			attemptDeadline := candidateDialDeadline(time.Now(), deadline, len(candidates)-i)
			if attemptDeadline.Before(deadline) {
				attemptCtx, attemptCancel = context.WithDeadline(ctx, attemptDeadline)
			}
		}

		target := net.JoinHostPort(unmapped.String(), port)
		conn, err := nd.DialContext(attemptCtx, candidateNetwork(protoTCP, unmapped), target)
		if attemptCancel != nil {
			attemptCancel()
		}
		if err == nil {
			return conn, nil
		}
		if firstErr == nil {
			firstErr = err
		}
	}
	return nil, firstErr
}

// candidateDialDeadline divides remaining time across remainingCandidates so
// one unresponsive address cannot consume the caller's entire deadline before
// later candidates are tried.
func candidateDialDeadline(now, deadline time.Time, remainingCandidates int) time.Time {
	if remainingCandidates <= 1 {
		return deadline
	}
	remaining := deadline.Sub(now)
	if remaining <= 0 {
		return now
	}
	share := remaining / time.Duration(remainingCandidates)
	if share < minCandidateDialTimeout {
		share = min(minCandidateDialTimeout, remaining/2)
	}
	if share <= 0 {
		return deadline
	}
	return now.Add(share)
}

// SetSourceAddress configures the local source address for outgoing connections.
// SourceUnstated and SourceListener return an error without modifying LocalAddr,
// and an invalid or unspecified concrete address (0.0.0.0, ::, ::0, ::ffff:0:0)
// is rejected. SourceAuto clears LocalAddr so the OS selects the source.
// Every service configuring an outbound source-address routes it through here
// for uniform validation.
func (d *RealDialer) SetSourceAddress(src SourceAddress) error {
	laddr, err := src.LocalTCPAddr()
	if err != nil {
		return err
	}
	d.LocalAddr = laddr
	return nil
}

func controlAddressIP(address string, fallback net.IP) net.IP {
	host, _, err := net.SplitHostPort(address)
	if err == nil {
		if ip := net.ParseIP(host); ip != nil {
			return ip
		}
	}
	return fallback
}

// RealListenerFactory implements ListenerFactory using net.ListenConfig.
// Supports TCP MD5 authentication (RFC 2385) for configured peers.
type RealListenerFactory struct {
	// MD5Peers maps peer addresses that require TCP MD5 authentication.
	// When non-empty, TCP_MD5SIG is set on the listener socket for each peer
	// before bind, so the kernel validates MD5 on incoming SYN packets.
	MD5Peers []MD5Peer

	// ListenTTL is the outgoing IP TTL / IPv6 Hop Limit applied to the listen
	// socket (GTSM, RFC 5082). Zero leaves the OS default. When any peer on
	// this listener uses GTSM it is set to 255 so the kernel's SYN-ACK to an
	// inbound (peer-initiated) connection carries TTL 255 and survives the
	// peer's receive-side TTL gate. BGP asks for no other value: a lower one
	// would shorten the reach of the SYN-ACK to every neighbor of the port. The
	// accepted socket's per-peer TTL is then applied in connectionEstablished.
	ListenTTL uint8

	// Device is the device of the named network instance to listen in. Empty is the
	// default instance, and binds the socket to no device. A device that does not
	// exist fails the listen.
	Device string
}

// RefuseListenName builds the Section 3 operator refusal for a listener given
// a hostname instead of an IP address. surface names the owning command or
// service (defaulting to "listener" when empty); host and port preserve what
// the operator wrote.
func RefuseListenName(surface, host, port string) *opererr.Error {
	subject := surface
	if subject == "" {
		subject = "listener"
	}
	var problem textbuf.Buffer
	problem.Str(subject).Str(` cannot listen on the name "`).Str(host).Byte('"')

	example := listenExampleIP
	if port != "" {
		example = net.JoinHostPort(listenExampleIP, port)
	}
	var fix textbuf.Buffer
	fix.Str("listen on ").Str(example)

	return opererr.New(
		problem.String(),
		"a listener opens an address of this machine, and Ze looks up no name for it",
		fix.String(),
	)
}

// Listen opens a listener through RealListenerFactory, admitting only an IP
// literal, an empty host (such as ":8080"), or "localhost" (rewritten to a
// numeric loopback address without consulting Go's resolver), and refusing any
// other hostname before opening a socket.
func Listen(ctx context.Context, nw, address string) (net.Listener, error) {
	return (RealListenerFactory{}).Listen(ctx, nw, address)
}

// Listen creates a real listener using net.ListenConfig after checking address
// so Go's resolver is never invoked. Empty hosts and IP literals pass through;
// "localhost" is rewritten to 127.0.0.1 (or ::1 for tcp6/udp6); any other
// hostname is refused before opening any socket.
func (f RealListenerFactory) Listen(ctx context.Context, nw, address string) (net.Listener, error) {
	resolvedAddress, err := prepareListenAddress(nw, address)
	if err != nil {
		return nil, err
	}
	lc := net.ListenConfig{}
	if f.needsControl() {
		peers := f.MD5Peers
		listenTTL := f.ListenTTL
		device := f.Device
		lc.Control = func(_, _ string, c syscall.RawConn) error {
			var sysErr error
			if err := c.Control(func(fd uintptr) {
				if device != "" {
					if err := vrfnet.Bind(int(fd), device); err != nil {
						sysErr = err
						return
					}
				}
				for _, p := range peers {
					var md5Err error
					if device == "" {
						md5Err = setTCPMD5Sig(int(fd), p.Addr, p.Key)
					} else {
						md5Err = setTCPMD5SigInDevice(int(fd), p.Addr, p.Key, device)
					}
					if md5Err != nil {
						sysErr = fmt.Errorf("md5 for peer %s: %w", p.Addr, md5Err)
						return
					}
				}
				if listenTTL != 0 {
					if err := setListenIPTTL(int(fd), listenTTL); err != nil {
						if !IsIPTTLUnsupported(err) {
							sysErr = err
							return
						}
					}
				}
			}); err != nil {
				return fmt.Errorf("listener raw conn control: %w", err)
			}
			return sysErr
		}
	}
	return lc.Listen(ctx, nw, resolvedAddress)
}

func (f RealListenerFactory) needsControl() bool {
	if len(f.MD5Peers) > 0 {
		return true
	}
	if f.ListenTTL != 0 {
		return true
	}
	return f.Device != ""
}

func prepareListenAddress(nw, address string) (string, error) {
	switch nw {
	case "unix", "unixpacket", "unixgram":
		return address, nil
	case protoTCP, protoTCP4, protoTCP6, protoUDP, protoUDP4, protoUDP6:
		host, port, err := net.SplitHostPort(address)
		if err != nil {
			return "", err
		}
		if host == "" {
			return address, nil
		}
		if _, err := netip.ParseAddr(host); err == nil {
			return address, nil
		}
		if isLocalhostListenHost(host) {
			return net.JoinHostPort(localhostListenIP(nw), port), nil
		}
		return "", RefuseListenName("", host, port)
	default:
		if address == "" {
			return address, nil
		}
		if _, err := netip.ParseAddr(address); err == nil {
			return address, nil
		}
		if isLocalhostListenHost(address) {
			return localhostListenIP(nw), nil
		}
		return "", RefuseListenName("", address, "")
	}
}

func isLocalhostListenHost(host string) bool {
	trimmed := strings.TrimSuffix(host, ".")
	return strings.EqualFold(trimmed, "localhost")
}

func localhostListenIP(nw string) string {
	switch nw {
	case protoTCP6, protoUDP6, "ip6":
		return listenLocalhostV6
	default:
		if strings.HasPrefix(nw, "ip6:") {
			return listenLocalhostV6
		}
		return listenLocalhostV4
	}
}
