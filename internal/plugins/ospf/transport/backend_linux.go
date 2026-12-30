//go:build linux

// Design: docs/architecture/ospf/ospf-3-ip-transport.md -- Linux AF_INET/SOCK_RAW backend
// Related: transport.go -- orchestrator; SendPacketRouted uses SendRouted for virtual links

package transport

import (
	"encoding/binary"
	"errors"
	"fmt"
	"net/netip"
	"sync"
	"time"

	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/core/taskguard"
	"github.com/ze-software/ze/internal/plugins/ospf/types"
)

const (
	rcvTimeout = 500 * time.Millisecond
	rxBufLen   = 65535
)

type linuxBackend struct{}

func NewBackend() Backend { return linuxBackend{} }

var (
	resolveLinuxControl   = iface.ResolveLinuxControl
	resolveIfaceAddresses = iface.Addresses
	ensureIfaceBackend    = iface.EnsureBackend
)

type resolvedInterface struct {
	ifindex int
	osName  string
	local   [4]byte
}

func (linuxBackend) ControlIndex(name string) (int, error) {
	if err := ensureIfaceBackend(); err != nil {
		return 0, fmt.Errorf("ospf/transport: interface %s: %w", name, err)
	}
	dev, err := resolveLinuxControl(name)
	if err != nil {
		return 0, fmt.Errorf("ospf/transport: resolve interface %s: %w", name, err)
	}
	return dev.Index, nil
}

func resolveOSPFInterface(name string) (resolvedInterface, error) {
	// An OSPF-only config has no interface{} block to load the iface backend, but
	// OSPF still needs it to read the Linux control device and IPv4 source.
	// Ensure a default backend is loaded (no-op when an explicit interface{}
	// backend already loaded one). Without this, opening an active interface
	// fails "iface: no backend loaded" even when the link exists.
	if err := ensureIfaceBackend(); err != nil {
		return resolvedInterface{}, fmt.Errorf("ospf/transport: interface %s: %w", name, err)
	}
	dev, err := resolveLinuxControl(name)
	if err != nil {
		return resolvedInterface{}, fmt.Errorf("ospf/transport: resolve interface %s: %w", name, err)
	}
	local, err := interfaceIPv4(name)
	if err != nil {
		return resolvedInterface{}, err
	}
	return resolvedInterface{ifindex: dev.Index, osName: dev.Name, local: local}, nil
}

func (linuxBackend) OpenInterface(name string, recordDrop dropRecorder) (InterfaceHandle, error) {
	resolved, err := resolveOSPFInterface(name)
	if err != nil {
		return nil, err
	}
	rxFD, err := openInterfaceSocket(resolved.osName)
	if err != nil {
		return nil, err
	}
	if err := joinGroup(rxFD, resolved.ifindex, resolved.local, AllSPFRouters); err != nil {
		closeFD(rxFD)
		return nil, err
	}
	tv := unix.Timeval{Sec: int64(rcvTimeout / time.Second), Usec: int64((rcvTimeout % time.Second) / time.Microsecond)}
	if err := unix.SetsockoptTimeval(rxFD, unix.SOL_SOCKET, unix.SO_RCVTIMEO, &tv); err != nil {
		closeFD(rxFD)
		return nil, fmt.Errorf("ospf/transport: setsockopt SO_RCVTIMEO: %w", err)
	}
	txFD, err := openInterfaceSocket(resolved.osName)
	if err != nil {
		closeFD(rxFD)
		return nil, err
	}
	if err := setMulticastOptions(txFD, resolved.ifindex, resolved.local); err != nil {
		closeFD(rxFD)
		closeFD(txFD)
		return nil, err
	}
	li := &linuxInterface{rxFD: rxFD, txFD: txFD, osName: resolved.osName, ifindex: resolved.ifindex, local: resolved.local, recvCh: make(chan RawPacket, 64), stop: make(chan struct{}), recordDrop: recordDrop}
	go li.readLoop()
	return li, nil
}

type linuxInterface struct {
	rxFD       int
	txFD       int
	routedFD   int // lazily-opened TX socket with TTL > 1 for virtual-link (routed) sends; 0 = none
	osName     string
	ifindex    int
	local      [4]byte
	recvCh     chan RawPacket
	stop       chan struct{}
	recordDrop dropRecorder
	sendMu     sync.Mutex
	closed     sync.Once
}

// routedTTL is the TTL applied to virtual-link packets. Unlike the TTL-1 link-local socket,
// virtual-link packets are routed across the transit area (RFC 2328 section 8.1), so they
// need a TTL large enough to traverse it.
const routedTTL = 64

// SendRouted sends a unicast packet on a routed TX socket (TTL routedTTL), distinct from the
// TTL-1 link-local txFD, so a virtual-link packet is routed across the transit area rather
// than dropped at the first hop. The routed socket is opened on first use.
func (li *linuxInterface) SendRouted(dst netip.Addr, payload []byte) error {
	if !dst.Is4() {
		return ErrInvalidDestination
	}
	li.sendMu.Lock()
	defer li.sendMu.Unlock()
	if li.routedFD == 0 {
		fd, err := openRoutedSocket(li.osName)
		if err != nil {
			return err
		}
		li.routedFD = fd
	}
	sa := &unix.SockaddrInet4{Addr: dst.As4()}
	if err := unix.Sendto(li.routedFD, payload, 0, sa); err != nil {
		return fmt.Errorf("ospf/transport: routed sendto %s: %w", dst, err)
	}
	return nil
}

// openRoutedSocket opens an AF_INET/SOCK_RAW proto-89 TX socket bound to the transit egress
// with TTL routedTTL, so virtual-link packets are routed rather than link-local.
func openRoutedSocket(name string) (int, error) {
	fd, err := openInterfaceSocket(name)
	if err != nil {
		return -1, err
	}
	if err := unix.SetsockoptInt(fd, unix.IPPROTO_IP, unix.IP_TTL, routedTTL); err != nil {
		closeFD(fd)
		return -1, fmt.Errorf("ospf/transport: setsockopt routed IP_TTL: %w", err)
	}
	return fd, nil
}

func (li *linuxInterface) IfIndex() int             { return li.ifindex }
func (li *linuxInterface) Recv() <-chan RawPacket   { return li.recvCh }
func (li *linuxInterface) JoinAllSPFRouters() error { return nil }
func (li *linuxInterface) JoinAllDRouters() error {
	return joinGroup(li.rxFD, li.ifindex, li.local, AllDRouters)
}
func (li *linuxInterface) LeaveAllDRouters() error {
	return leaveGroup(li.rxFD, li.ifindex, li.local, AllDRouters)
}

func (li *linuxInterface) Send(dst netip.Addr, payload []byte) error {
	if !dst.Is4() {
		return ErrInvalidDestination
	}
	li.sendMu.Lock()
	defer li.sendMu.Unlock()
	sa := &unix.SockaddrInet4{Addr: dst.As4()}
	if err := unix.Sendto(li.txFD, payload, 0, sa); err != nil {
		return fmt.Errorf("ospf/transport: sendto %s: %w", dst, err)
	}
	return nil
}

func (li *linuxInterface) Close() error {
	var err error
	li.closed.Do(func() {
		close(li.stop)
		err = unix.Close(li.rxFD)
		if txErr := unix.Close(li.txFD); err == nil {
			err = txErr
		}
		if li.routedFD != 0 {
			if rErr := unix.Close(li.routedFD); err == nil {
				err = rErr
			}
		}
	})
	return err
}

func (li *linuxInterface) stopped() bool {
	select {
	case <-li.stop:
		return true
	default:
		return false
	}
}

// readLoop is the socket reader task of one interface. Its guard is deferred
// after the close so it runs first: the panic is logged and recorded before
// close(li.recvCh) tells rxLoop that the reader ended, which takes the
// interface down (receiveEnded).
func (li *linuxInterface) readLoop() {
	defer close(li.recvCh)
	defer receivePanics().read.Contain(li.describeRead, nil)
	var buf [rxBufLen]byte
	for {
		if li.stopped() {
			return
		}
		n, _, err := unix.Recvfrom(li.rxFD, buf[:], 0)
		if err != nil {
			if errors.Is(err, unix.EAGAIN) || errors.Is(err, unix.EINTR) {
				continue
			}
			if errors.Is(err, unix.EBADF) || errors.Is(err, unix.EINVAL) {
				return
			}
			continue
		}
		if !li.deliverDatagram(buf[:n]) {
			continue
		}
	}
}

// describeRead names the interface whose socket reader a contained panic ended.
func (li *linuxInterface) describeRead() taskguard.Context {
	return taskguard.Context{Unit: "interface " + li.osName}
}

func (li *linuxInterface) deliverDatagram(data []byte) bool {
	payload, src, dst, ok := li.receiveIPv4(data)
	if !ok {
		if li.recordDrop != nil {
			li.recordDrop(dropMalformedIPv4)
		}
		return false
	}
	cp := make([]byte, len(payload))
	copy(cp, payload)
	select {
	case li.recvCh <- RawPacket{IfIndex: li.ifindex, Src: src, Dst: dst, HopLimit: data[8], Payload: cp}:
	case <-li.stop:
		return false
	}
	return true
}

// receiveIPv4 checks the IP envelope before delivering any bytes to OSPF.
// The fixed IPv4 header stores total length at 2:4, protocol at 9,
// checksum at 10:12, source at 12:16 and destination at 16:20.
func (li *linuxInterface) receiveIPv4(data []byte) ([]byte, netip.Addr, netip.Addr, bool) {
	payload, src, ok := StripIPv4Header(data)
	if !ok {
		return nil, netip.Addr{}, netip.Addr{}, false
	}
	ihl := len(data) - len(payload)
	if data[0]>>4 != 4 {
		return nil, netip.Addr{}, netip.Addr{}, false
	}
	length := int(binary.BigEndian.Uint16(data[2:4]))
	if length < ihl || length > len(data) {
		return nil, netip.Addr{}, netip.Addr{}, false
	}
	// RFC 2328 Section 8.2: "The IP checksum must be correct."
	// "The IP protocol specified must be OSPF (89)."
	if data[9] != Protocol || !types.InternetChecksumPairValid(data[:ihl], nil) {
		return nil, netip.Addr{}, netip.Addr{}, false
	}
	dst := netip.AddrFrom4([4]byte(data[16:20]))
	// RFC 2328 Section 8.2: "The packet's IP destination address must be the IP
	// address of the receiving interface, or one of the IP multicast addresses
	// AllSPFRouters or AllDRouters."
	if dst != netip.AddrFrom4(li.local) && !isOSPFMulticast(dst) {
		return nil, netip.Addr{}, netip.Addr{}, false
	}
	return data[ihl:length], src, dst, true
}

func openInterfaceSocket(name string) (int, error) {
	fd, err := unix.Socket(unix.AF_INET, unix.SOCK_RAW, Protocol)
	if err != nil {
		return -1, fmt.Errorf("ospf/transport: socket(AF_INET, SOCK_RAW, proto 89) needs CAP_NET_RAW: %w", err)
	}
	if err := unix.SetsockoptString(fd, unix.SOL_SOCKET, unix.SO_BINDTODEVICE, name); err != nil {
		closeFD(fd)
		return -1, fmt.Errorf("ospf/transport: bind socket to interface %s: %w", name, err)
	}
	return fd, nil
}
func interfaceIPv4(name string) ([4]byte, error) {
	addrs, err := resolveIfaceAddresses(name)
	if err != nil {
		return [4]byte{}, fmt.Errorf("ospf/transport: interface %s addresses: %w", name, err)
	}
	for _, addr := range addrs {
		if addr.Family != "" && addr.Family != familyIPv4 {
			continue
		}
		ip, err := netip.ParseAddr(addr.Address)
		// Ze sources OSPF packets from the interface's IPv4 address, so an
		// interface needs one. On an unnumbered unit (iface `ipv4 unnumbered`)
		// that address is the donor's, installed as a /32, which is how this
		// satisfies RFC 2328 section 8.1: "On these interfaces, the IP source
		// should be set to any of the other IP addresses belonging to the
		// router." An unspecified, multicast or broadcast value cannot be a source.
		if err == nil && ip.Is4() && !ip.IsUnspecified() && !ip.IsMulticast() && ip.As4() != [4]byte{255, 255, 255, 255} {
			return ip.As4(), nil
		}
	}
	return [4]byte{}, fmt.Errorf("ospf/transport: interface %s has no IPv4 address", name)
}

func setMulticastOptions(fd, ifindex int, local [4]byte) error {
	// RFC 2328 Appendix A.1: OSPF packets are link-local; unicast DD and
	// retransmission packets use this TX socket too, so set the unicast TTL.
	if err := unix.SetsockoptInt(fd, unix.IPPROTO_IP, unix.IP_TTL, 1); err != nil {
		return fmt.Errorf("ospf/transport: setsockopt IP_TTL: %w", err)
	}
	// RFC 2328 Appendix D.3: OSPF sends link-local multicasts with TTL 1.
	if err := unix.SetsockoptInt(fd, unix.IPPROTO_IP, unix.IP_MULTICAST_TTL, 1); err != nil {
		return fmt.Errorf("ospf/transport: setsockopt IP_MULTICAST_TTL: %w", err)
	}
	// RFC 2328 Appendix D.3: multicast loopback must not create a self-neighbor.
	if err := unix.SetsockoptInt(fd, unix.IPPROTO_IP, unix.IP_MULTICAST_LOOP, 0); err != nil {
		return fmt.Errorf("ospf/transport: setsockopt IP_MULTICAST_LOOP: %w", err)
	}
	// The device is named by ifindex and the source by address, never by the
	// address alone: on an unnumbered link the donor device holds the same
	// address, so the kernel would resolve it to the donor and refuse the
	// socket bound to this device (EINVAL). RFC 2328 Section 8.1: "On these
	// interfaces, the IP source should be set to any of the other IP addresses
	// belonging to the router."
	if err := unix.SetsockoptIPMreqn(fd, unix.IPPROTO_IP, unix.IP_MULTICAST_IF, multicastDevice(ifindex, local, [4]byte{})); err != nil {
		return fmt.Errorf("ospf/transport: setsockopt IP_MULTICAST_IF ifindex %d: %w", ifindex, err)
	}
	return nil
}

func isOSPFMulticast(addr netip.Addr) bool {
	return addr == AllSPFRouters || addr == AllDRouters
}

func joinGroup(fd, ifindex int, local [4]byte, group netip.Addr) error {
	if !group.Is4() || !isOSPFMulticast(group) {
		return ErrInvalidDestination
	}
	if err := unix.SetsockoptIPMreqn(fd, unix.IPPROTO_IP, unix.IP_ADD_MEMBERSHIP, multicastDevice(ifindex, local, group.As4())); err != nil {
		return fmt.Errorf("ospf/transport: join %s on ifindex %d: %w", group, ifindex, err)
	}
	return nil
}

func leaveGroup(fd, ifindex int, local [4]byte, group netip.Addr) error {
	if !group.Is4() || !isOSPFMulticast(group) {
		return ErrInvalidDestination
	}
	if err := unix.SetsockoptIPMreqn(fd, unix.IPPROTO_IP, unix.IP_DROP_MEMBERSHIP, multicastDevice(ifindex, local, group.As4())); err != nil {
		return fmt.Errorf("ospf/transport: leave %s on ifindex %d: %w", group, ifindex, err)
	}
	return nil
}

// multicastDevice names the device by ifindex for a membership or the
// multicast egress. An address alone selects the first device holding it, and
// the borrowed /32 of an unnumbered link is also held by its donor, so a
// membership would land on the donor and the egress would be refused.
func multicastDevice(ifindex int, local, group [4]byte) *unix.IPMreqn {
	return &unix.IPMreqn{Multiaddr: group, Address: local, Ifindex: int32(ifindex)} //nolint:gosec // a kernel ifindex fits int32
}

func closeFD(fd int) {
	if err := unix.Close(fd); err != nil {
		logger().Warn("ospf/transport: close fd", "err", err)
	}
}
