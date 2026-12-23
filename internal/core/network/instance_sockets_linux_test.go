// Design: docs/architecture/iface/management.md -- which sockets get the packets of a network instance
// Related: instance_linux_test.go -- one TCP port and one UDP port inside and outside, and MD5 in an instance

package network

import (
	"errors"
	"net"
	"os"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/vishvananda/netlink"
	"github.com/vishvananda/netns"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/core/vrfnet"
	"github.com/ze-software/ze/internal/test/userns"
	"github.com/ze-software/ze/internal/test/vrftest"
)

const (
	socketTestPort = 7003
	// socketTestProtocol is a protocol number for experiments (RFC 3692), which no part
	// of the kernel handles.
	socketTestProtocol = 253
	neighborSolicit    = 135 // The ICMPv6 type of RFC 4861.
	quiet              = 200 * time.Millisecond
	patient            = 3 * time.Second
)

// The kernel's three values that let a socket with no device take packets of an instance.
const (
	acceptRaw = "/proc/sys/net/ipv4/raw_l3mdev_accept"
	acceptTCP = "/proc/sys/net/ipv4/tcp_l3mdev_accept"
	acceptUDP = "/proc/sys/net/ipv4/udp_l3mdev_accept"
)

func setAccept(t *testing.T, path, value string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(value), 0o600); err != nil {
		t.Fatal(err)
	}
}

// openSocket opens a socket that is closed when the test ends. A device binds it there.
func openSocket(t *testing.T, family, kind, protocol int, device string) int {
	t.Helper()
	fd, err := unix.Socket(family, kind|unix.SOCK_CLOEXEC, protocol)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := unix.Close(fd); err != nil {
			t.Error(err)
		}
	})
	if device != "" {
		if err := vrfnet.Bind(fd, device); err != nil {
			t.Fatal(err)
		}
	}
	return fd
}

// arrives reports whether a packet that match takes comes to fd within wait. A nil match
// takes every packet.
func arrives(t *testing.T, fd int, wait time.Duration, match func(packet []byte) bool) bool {
	t.Helper()
	buffer := make([]byte, 2048)
	for deadline := time.Now().Add(wait); ; {
		left := time.Until(deadline)
		if left <= 0 {
			return false
		}
		timeout := unix.NsecToTimeval(max(left, time.Millisecond).Nanoseconds())
		if err := unix.SetsockoptTimeval(fd, unix.SOL_SOCKET, unix.SO_RCVTIMEO, &timeout); err != nil {
			t.Fatal(err)
		}
		count, _, err := unix.Recvfrom(fd, buffer, 0)
		if errors.Is(err, unix.EAGAIN) {
			return false
		}
		if err != nil {
			t.Fatal(err)
		}
		if match == nil || match(buffer[:count]) {
			return true
		}
	}
}

// inHost makes the namespace of a host that holds far, and answers how to open a socket
// there. The caller MUST be locked to its thread.
func inHost(t *testing.T, far netlink.Link) func(family, kind, protocol int) int {
	t.Helper()
	router, err := netns.Get()
	if err != nil {
		t.Fatal(err)
	}
	host, err := netns.New() // The thread is in it now.
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := errors.Join(host.Close(), router.Close()); err != nil {
			t.Error(err)
		}
	})
	there := func(do func()) {
		t.Helper()
		if err := netns.Set(host); err != nil {
			t.Fatal(err)
		}
		defer func() {
			if err := netns.Set(router); err != nil {
				t.Fatal(err)
			}
		}()
		do()
	}
	if err := netns.Set(router); err != nil {
		t.Fatal(err)
	}
	if err := netlink.LinkSetNsFd(far, int(host)); err != nil {
		t.Fatal(err)
	}
	there(func() {
		link, err := netlink.LinkByName(far.Attrs().Name)
		if err != nil {
			t.Fatal(err)
		}
		if err := netlink.LinkSetUp(link); err != nil {
			t.Fatal(err)
		}
		vrftest.AddAddress(t, link, "192.0.2.9/24")
		vrftest.AddAddress(t, link, "2001:db8::9/64")
	})
	return func(family, kind, protocol int) int {
		t.Helper()
		var fd int
		there(func() { fd = openSocket(t, family, kind, protocol, "") })
		return fd
	}
}

// VALIDATES: spec-vrf-3-linux-instances AC-7, AC-16, AC-17, AC-22 -- what the kernel does with
// the sockets around a member. In a new network namespace raw_l3mdev_accept is 1, and the
// values for TCP and UDP are 0. With a value of 0 a socket that is bound to no device gets no
// packet of the instance, and with 1 it does. A raw socket and a packet socket on the member
// get its packets with the value at 0. Neighbor discovery stays on the member: a raw ICMPv6
// socket with no device receives it whatever the value, and one on the VRF device does not.
// A bound socket keeps the index of a deleted device, also when the name is there again.
// Method: a host in a namespace of its own sends to the address of the member. The receipt
// with the value at 1 is the control of the silence with the value at 0.
// PREVENTS: a design of Ze that rests on a kernel which does something else.
//
// Three facts that the spec lists for this test are proven in instance_linux_test.go: one TCP
// address and port on both sides and an MD5 key with no interface index
// (TestDialAndListenOnDevice), and a UDP port on both sides, which needs SO_REUSEADDR
// (TestUDPPortInsideAndOutsideAnInstance).
//
// MUTATION: the test pins the kernel, so its breaks are in the test: write 1 where a value
// is closed, and "no device" receives. Leave the member out of red, and each value is without
// effect. Of Ze it has vrfnet.Bind: let that bind nothing, and the socket on the VRF device
// receives the neighbor solicitation.
func TestInstanceSocketsNetNS(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	for path, want := range map[string]string{acceptRaw: "1", acceptTCP: "0", acceptUDP: "0"} {
		value, err := os.ReadFile(path)
		if errors.Is(err, os.ErrNotExist) {
			t.Skipf("this kernel has no %s (CONFIG_NET_L3_MASTER_DEV)", path)
		}
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.TrimSpace(string(value)); got != want {
			t.Errorf("%s is %s in a new network namespace, want %s", path, got, want)
		}
	}
	setAccept(t, acceptRaw, "0")

	red := vrftest.AddDevice(t, "red", 1000, vrfnet.OwnedAliasPrefix+"red")
	attributes := netlink.NewLinkAttrs()
	attributes.Name = "member"
	if err := netlink.LinkAdd(&netlink.Veth{LinkAttrs: attributes, PeerName: "hostend"}); err != nil {
		t.Fatal(err)
	}
	member, err := netlink.LinkByName("member")
	if err != nil {
		t.Fatal(err)
	}
	far, err := netlink.LinkByName("hostend")
	if err != nil {
		t.Fatal(err)
	}
	if err := netlink.LinkSetMaster(member, red); err != nil {
		t.Fatal(err)
	}
	if err := netlink.LinkSetUp(member); err != nil {
		t.Fatal(err)
	}
	vrftest.AddAddress(t, member, "192.0.2.1/24")
	vrftest.AddAddress(t, member, "2001:db8::1/64")
	fromHost := inHost(t, far)

	ipv4 := &unix.SockaddrInet4{Port: socketTestPort, Addr: [4]byte{192, 0, 2, 1}}
	ipv6 := &unix.SockaddrInet6{Port: socketTestPort, Addr: [16]byte{0x20, 0x01, 0x0d, 0xb8, 15: 1}}
	send := func(fd int, to unix.Sockaddr) {
		t.Helper()
		if err := unix.Sendto(fd, []byte("x"), 0, to); err != nil {
			t.Fatal(err)
		}
	}

	// It comes first, because the kernel asks for the address of a neighbor once.
	isSolicit := func(packet []byte) bool { return len(packet) > 0 && packet[0] == neighborSolicit }
	noDevice := openSocket(t, unix.AF_INET6, unix.SOCK_RAW, unix.IPPROTO_ICMPV6, "")
	onRed := openSocket(t, unix.AF_INET6, unix.SOCK_RAW, unix.IPPROTO_ICMPV6, "red")
	udp6 := fromHost(unix.AF_INET6, unix.SOCK_DGRAM, 0)
	send(udp6, ipv6)
	if !arrives(t, noDevice, patient, isSolicit) {
		t.Error("a raw ICMPv6 socket with no device did not get the neighbor solicitation of a member")
	}
	if arrives(t, onRed, quiet, isSolicit) {
		t.Error("a raw ICMPv6 socket on the VRF device got the neighbor solicitation of a member")
	}

	udp4 := fromHost(unix.AF_INET, unix.SOCK_DGRAM, 0)
	t.Run("UDP", func(t *testing.T) {
		for _, tc := range []struct {
			name           string
			family, sender int
			wildcard, to   unix.Sockaddr
		}{
			{"IPv4", unix.AF_INET, udp4, &unix.SockaddrInet4{Port: socketTestPort}, ipv4},
			{"IPv6", unix.AF_INET6, udp6, &unix.SockaddrInet6{Port: socketTestPort}, ipv6},
		} {
			fd := openSocket(t, tc.family, unix.SOCK_DGRAM, 0, "")
			if tc.family == unix.AF_INET6 {
				if err := unix.SetsockoptInt(fd, unix.IPPROTO_IPV6, unix.IPV6_V6ONLY, 1); err != nil {
					t.Fatal(err)
				}
			}
			if err := unix.Bind(fd, tc.wildcard); err != nil {
				t.Fatal(err)
			}
			for value, want := range map[string]bool{"0": false, "1": true} {
				setAccept(t, acceptUDP, value)
				send(tc.sender, tc.to)
				wait := quiet
				if want {
					wait = patient
				}
				if got := arrives(t, fd, wait, nil); got != want {
					t.Errorf("%s with the value %s: a socket with no device gets a packet of red: %v, want %v", tc.name, value, got, want)
				}
			}
		}
	})

	t.Run("TCP", func(t *testing.T) {
		listener := openSocket(t, unix.AF_INET, unix.SOCK_STREAM, 0, "")
		if err := unix.Bind(listener, &unix.SockaddrInet4{Port: socketTestPort}); err != nil {
			t.Fatal(err)
		}
		if err := unix.Listen(listener, 1); err != nil {
			t.Fatal(err)
		}
		for value, want := range map[string]error{"0": unix.ECONNREFUSED, "1": nil} {
			setAccept(t, acceptTCP, value)
			client := fromHost(unix.AF_INET, unix.SOCK_STREAM, 0)
			timeout := unix.NsecToTimeval(patient.Nanoseconds())
			if err := unix.SetsockoptTimeval(client, unix.SOL_SOCKET, unix.SO_SNDTIMEO, &timeout); err != nil {
				t.Fatal(err)
			}
			if err := unix.Connect(client, ipv4); !errors.Is(err, want) {
				t.Errorf("with the value %s: connect to a listener with no device answers %v, want %v", value, err, want)
			}
		}
	})

	t.Run("raw", func(t *testing.T) {
		for _, tc := range []struct {
			name   string
			family int
			to     unix.Sockaddr
		}{
			{"IPv4", unix.AF_INET, &unix.SockaddrInet4{Addr: ipv4.Addr}},
			{"IPv6", unix.AF_INET6, &unix.SockaddrInet6{Addr: ipv6.Addr}},
		} {
			outside := openSocket(t, tc.family, unix.SOCK_RAW, socketTestProtocol, "")
			onMember := openSocket(t, tc.family, unix.SOCK_RAW, socketTestProtocol, "member")
			sender := fromHost(tc.family, unix.SOCK_RAW, socketTestProtocol)

			setAccept(t, acceptRaw, "0")
			send(sender, tc.to)
			if !arrives(t, onMember, patient, nil) {
				t.Errorf("%s with the value 0: a raw socket on the member did not get its packet", tc.name)
			}
			if arrives(t, outside, quiet, nil) {
				t.Errorf("%s with the value 0: a raw socket with no device got a packet of red", tc.name)
			}
			setAccept(t, acceptRaw, "1")
			send(sender, tc.to)
			if !arrives(t, outside, patient, nil) {
				t.Errorf("%s with the value 1, the control: a raw socket with no device did not get the packet of red", tc.name)
			}
		}
	})

	t.Run("a packet socket on a member", func(t *testing.T) {
		const ipOctets = 20
		networkOrder := func(value uint16) uint16 { return value<<8 | value>>8 }
		fd := openSocket(t, unix.AF_PACKET, unix.SOCK_DGRAM, int(networkOrder(unix.ETH_P_IP)), "")
		if err := unix.Bind(fd, &unix.SockaddrLinklayer{Protocol: networkOrder(unix.ETH_P_IP), Ifindex: member.Attrs().Index}); err != nil {
			t.Fatal(err)
		}
		send(udp4, ipv4)
		toRouter := func(packet []byte) bool {
			return len(packet) >= ipOctets && net.IP(packet[16:ipOctets]).Equal(net.IP(ipv4.Addr[:]))
		}
		if !arrives(t, fd, patient, toRouter) {
			t.Error("a packet socket on a member did not get its packet")
		}
	})

	t.Run("the index of a deleted device", func(t *testing.T) {
		blue := vrftest.AddDevice(t, "blue", 1001, vrfnet.OwnedAliasPrefix+"blue")
		fd := openSocket(t, unix.AF_INET, unix.SOCK_DGRAM, 0, "blue")
		if err := netlink.LinkDel(blue); err != nil {
			t.Fatal(err)
		}
		again := vrftest.AddDevice(t, "blue", 1001, vrfnet.OwnedAliasPrefix+"blue")
		held, err := unix.GetsockoptInt(fd, unix.SOL_SOCKET, unix.SO_BINDTOIFINDEX)
		if err != nil {
			t.Fatal(err)
		}
		if held != blue.Attrs().Index || held == again.Attrs().Index {
			t.Errorf("the socket is bound to the index %d, want %d of the deleted device and not %d of the new one", held, blue.Attrs().Index, again.Attrs().Index)
		}
	})
}
