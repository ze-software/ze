//go:build linux

// Design: docs/architecture/iface/management.md -- bond composition functional driver (VLAN, bridge, VRRP, DHCPv4)
// Related: register_iface_bond_linux.go -- fixture name registrations
// Related: iface_bond_helpers_linux.go -- shared pure-netlink helpers and daemon lifecycle

package fixture

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/insomniacslk/dhcp/dhcpv4"
	"github.com/vishvananda/netlink"
	"github.com/vishvananda/netns"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	bondCompVIP       = "198.51.100.214"
	bondCompVRRPMAC   = "00:00:5e:00:01:2c" // VRID 44 (0x2c)
	bondCompDHCPCIDR  = "198.51.100.226/28"
	bondCompDHCPIP    = "198.51.100.226"
	bondCompDHCPServe = "198.51.100.225"
)

// bondDHCPWorker owns the lifetime of the peer-namespace DHCPv4 responder
// goroutine. Callers MUST call stop to cancel the worker and wait for exit.
type bondDHCPWorker struct {
	cancel context.CancelFunc
	done   chan error
	ns     netns.NsHandle
	iface  string
}

func startBondDHCPWorker(parent context.Context, peerNS netns.NsHandle, ifaceName string) *bondDHCPWorker {
	ctx, cancel := context.WithCancel(parent)
	w := &bondDHCPWorker{
		cancel: cancel,
		done:   make(chan error, 1),
		ns:     peerNS,
		iface:  ifaceName,
	}
	go w.serve(ctx)
	return w
}

func (w *bondDHCPWorker) serve(ctx context.Context) {
	w.done <- runBondDHCPv4Responder(ctx, w.ns, w.iface)
}

// stop cancels the responder worker and waits for its exit error.
func (w *bondDHCPWorker) stop() error {
	w.cancel()
	return <-w.done
}

// ifaceBondComposition validates AC-17, AC-18, AC-19, and AC-20 on a real
// kernel: VLAN + VRRP macvlan on zbcb0.100, bond zbcb1 enslaved to bridge
// zbcbr0, and DHCPv4 client leasing on zbcb2 from an in-process responder in
// the peer namespace with zero address on member zbc2.
func ifaceBondComposition(ctx context.Context, args []string) error {
	if len(args) != 0 {
		return errors.New("plugin/iface-bond-composition takes no arguments")
	}
	peerNS, err := newBondPeerNS()
	if err != nil {
		return err
	}
	defer peerNS.Close()
	defer bondCleanupLinks("zbcb0.100", "zbcb0", "zbcb1", "zbcb2", "zbcbr0", "zbc0", "zbc1", "zbc2")

	for _, pair := range [][2]string{{"zbc0", "zbc0p"}, {"zbc1", "zbc1p"}} {
		if err := addBondVethPair(pair[0], pair[1], nil, nil, true); err != nil {
			return err
		}
	}
	if err := addBondVethPair("zbc2", "zbc2p", nil, peerNS, false); err != nil {
		return err
	}
	peerEnd, err := peerNS.handle.LinkByName("zbc2p")
	if err != nil {
		return err
	}
	peerAddr, err := netlink.ParseAddr("198.51.100.225/28")
	if err != nil {
		return err
	}
	if err := peerNS.handle.AddrAdd(peerEnd, peerAddr); err != nil {
		return fmt.Errorf("address zbc2p: %w", err)
	}
	if err := peerNS.handle.LinkSetUp(peerEnd); err != nil {
		return fmt.Errorf("bring zbc2p up: %w", err)
	}

	dhcpWorker := startBondDHCPWorker(ctx, peerNS.ns, "zbc2p")
	defer func() {
		if err := dhcpWorker.stop(); err != nil {
			var tb textbuf.Buffer
			_ = tb.Str("bond dhcp responder exit: ").Str(err.Error()).Byte('\n').StdErr()
		}
	}()

	const conf = `interface {
	backend kernel;
	ethernet zbc0 {}
	ethernet zbc1 {}
	ethernet zbc2 {}
	bond zbcb0 {
		mode active-backup;
		member [ zbc0 ];
		unit 100 {
			vlan-id 100;
			ipv4 {
				address [ 198.51.100.209/28 ];
				vrrp {
					group vip {
						vrid 44;
						virtual-address [ 198.51.100.214 ];
						priority 200;
						advertise-interval-milliseconds 500;
					}
				}
			}
		}
	}
	bond zbcb1 {
		mode active-backup;
		member [ zbc1 ];
	}
	bridge zbcbr0 {
		member [ zbcb1 ];
	}
	bond zbcb2 {
		mode active-backup;
		member [ zbc2 ];
		unit 0 {
			ipv4 {
				dhcp {
					enabled true;
				}
			}
		}
	}
}
`
	attempts := WaitAttempts(50, bondPollDelay, 300)
	daemon, err := startBondDaemon(ctx, "bond-comp-", conf, attempts)
	if err != nil {
		return err
	}
	defer daemon.stop()

	if err := waitBondVLANAndVRRP(ctx, attempts); err != nil {
		return err
	}
	if err := bondReport("BOND-COMP-VLAN-VRRP zbcb0.100"); err != nil {
		return err
	}

	if err := waitMasters(ctx, attempts, map[string]string{"zbcb1": "zbcbr0"}); err != nil {
		return fmt.Errorf("AC-18 bridge-over-bond: %w", err)
	}
	if err := bondReport("BOND-COMP-BRIDGE zbcb1"); err != nil {
		return err
	}

	if err := waitBondDHCPv4Lease(ctx, attempts); err != nil {
		return err
	}
	memberAddrs, err := linkIPv4CIDRs("zbc2")
	if err != nil {
		return err
	}
	if len(memberAddrs) != 0 {
		return fmt.Errorf("enslaved member zbc2 holds IPv4 address(es) %v (AC-20)", memberAddrs)
	}
	return bondReport("BOND-COMP-DHCP zbcb2 " + bondCompDHCPCIDR)
}

func waitBondVLANAndVRRP(ctx context.Context, attempts int) error {
	last := ""
	ok := Poll(ctx, attempts, bondPollDelay, func() bool {
		bond, err := netlink.LinkByName("zbcb0")
		if err != nil {
			last = "zbcb0: " + err.Error()
			return false
		}
		vlan, err := netlink.LinkByName("zbcb0.100")
		if err != nil {
			last = "zbcb0.100: " + err.Error()
			return false
		}
		if vlan.Attrs().MTU != bond.Attrs().MTU {
			var tb textbuf.Buffer
			last = tb.Str("zbcb0.100 mtu=").Int(int64(vlan.Attrs().MTU)).Str(" want=").Int(int64(bond.Attrs().MTU)).String()
			return false
		}
		macvlan, err := routingLinkByMAC(bondCompVRRPMAC)
		if err != nil {
			last = "vrrp macvlan: " + err.Error()
			return false
		}
		if macvlan.Attrs().ParentIndex != vlan.Attrs().Index {
			var tb textbuf.Buffer
			last = tb.Str("vrrp macvlan parent=").Int(int64(macvlan.Attrs().ParentIndex)).Str(" want=").Int(int64(vlan.Attrs().Index)).String()
			return false
		}
		vips, err := routingIPv4Addresses(macvlan)
		if err != nil {
			last = "vrrp vips: " + err.Error()
			return false
		}
		if !vips[bondCompVIP] {
			last = "vrrp macvlan missing VIP " + bondCompVIP
			return false
		}
		return true
	})
	if !ok {
		return fmt.Errorf("AC-17/AC-19 VLAN+VRRP on zbcb0.100 failed (last: %s)", last)
	}
	return nil
}

func waitBondDHCPv4Lease(ctx context.Context, attempts int) error {
	last := ""
	ok := Poll(ctx, attempts, bondPollDelay, func() bool {
		cidrs, err := linkIPv4CIDRs("zbcb2")
		if err != nil {
			last = err.Error()
			return false
		}
		if !slices.Contains(cidrs, bondCompDHCPCIDR) {
			var tb textbuf.Buffer
			last = tb.Str("zbcb2 addresses=").Str(strings.Join(cidrs, ",")).Str(" want=").Str(bondCompDHCPCIDR).String()
			return false
		}
		return true
	})
	if !ok {
		return fmt.Errorf("AC-20 DHCPv4 lease never landed on zbcb2 (last: %s)", last)
	}
	return nil
}

// runBondDHCPv4Responder runs a minimal RFC 2131 DORA responder on ifaceName
// inside peerNS until ctx is canceled. It restores the original OS thread
// namespace before returning.
func runBondDHCPv4Responder(ctx context.Context, peerNS netns.NsHandle, ifaceName string) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	origNS, err := netns.Get()
	if err != nil {
		return fmt.Errorf("capture current netns: %w", err)
	}
	defer func() {
		_ = netns.Set(origNS)
		_ = origNS.Close()
	}()
	if err := netns.Set(peerNS); err != nil {
		return fmt.Errorf("enter peer netns: %w", err)
	}

	fd, err := unix.Socket(unix.AF_INET, unix.SOCK_DGRAM, unix.IPPROTO_UDP)
	if err != nil {
		return fmt.Errorf("open dhcp socket: %w", err)
	}
	if err := unix.SetsockoptInt(fd, unix.SOL_SOCKET, unix.SO_REUSEADDR, 1); err != nil {
		_ = unix.Close(fd)
		return fmt.Errorf("set SO_REUSEADDR: %w", err)
	}
	if err := unix.SetsockoptInt(fd, unix.SOL_SOCKET, unix.SO_BROADCAST, 1); err != nil {
		_ = unix.Close(fd)
		return fmt.Errorf("set SO_BROADCAST: %w", err)
	}
	if err := unix.SetsockoptString(fd, unix.SOL_SOCKET, unix.SO_BINDTODEVICE, ifaceName); err != nil {
		_ = unix.Close(fd)
		return fmt.Errorf("bind dhcp socket to %s: %w", ifaceName, err)
	}
	if err := unix.Bind(fd, &unix.SockaddrInet4{Port: 67}); err != nil {
		_ = unix.Close(fd)
		return fmt.Errorf("bind dhcp port 67: %w", err)
	}
	file := os.NewFile(uintptr(fd), "bond-dhcp-udp")
	conn, err := net.FilePacketConn(file)
	_ = file.Close()
	if err != nil {
		return fmt.Errorf("wrap dhcp socket: %w", err)
	}
	defer func() { _ = conn.Close() }()

	buf := make([]byte, 1500)
	bcastDst := &net.UDPAddr{IP: net.IPv4bcast, Port: 68}
	for ctx.Err() == nil {
		if err := conn.SetReadDeadline(time.Now().Add(200 * time.Millisecond)); err != nil {
			return err
		}
		n, _, err := conn.ReadFrom(buf)
		if err != nil {
			if ne, ok := errors.AsType[net.Error](err); ok && ne.Timeout() {
				continue
			}
			if errors.Is(err, syscall.EAGAIN) {
				continue
			}
			return fmt.Errorf("read dhcp packet: %w", err)
		}
		req, err := dhcpv4.FromBytes(buf[:n])
		if err != nil {
			continue
		}
		var replyType dhcpv4.MessageType
		// Only DISCOVER and REQUEST receive replies in this minimal DORA responder.
		switch req.MessageType() {
		case dhcpv4.MessageTypeDiscover:
			replyType = dhcpv4.MessageTypeOffer
		case dhcpv4.MessageTypeRequest:
			replyType = dhcpv4.MessageTypeAck
		case dhcpv4.MessageTypeNone,
			dhcpv4.MessageTypeOffer,
			dhcpv4.MessageTypeDecline,
			dhcpv4.MessageTypeAck,
			dhcpv4.MessageTypeNak,
			dhcpv4.MessageTypeRelease,
			dhcpv4.MessageTypeInform:
			continue
		default:
			continue
		}
		reply, err := buildBondDHCPReply(req, replyType)
		if err != nil {
			return err
		}
		if _, err := conn.WriteTo(reply.ToBytes(), bcastDst); err != nil && !strings.Contains(err.Error(), "closed") {
			return fmt.Errorf("send dhcp %s: %w", replyType, err)
		}
	}
	return nil
}

func buildBondDHCPReply(req *dhcpv4.DHCPv4, msgType dhcpv4.MessageType) (*dhcpv4.DHCPv4, error) {
	serverIP := net.ParseIP(bondCompDHCPServe).To4()
	leasedIP := net.ParseIP(bondCompDHCPIP).To4()
	mask := net.IPMask(net.IPv4(255, 255, 255, 240).To4())
	return dhcpv4.NewReplyFromRequest(
		req,
		dhcpv4.WithMessageType(msgType),
		dhcpv4.WithYourIP(leasedIP),
		dhcpv4.WithServerIP(serverIP),
		dhcpv4.WithNetmask(mask),
		dhcpv4.WithOption(dhcpv4.OptServerIdentifier(serverIP)),
		dhcpv4.WithOption(dhcpv4.OptIPAddressLeaseTime(300*time.Second)),
	)
}
