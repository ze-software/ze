// Design: docs/architecture/bgp/interface-event-reactions.md -- whether the kernel lets Ze use a local address
// Related: address_presence_unix.go -- the bind that asks the kernel
// Related: instance_sockets_linux_test.go -- inHost, the neighbor of the TCP test

package network

import (
	"context"
	"io"
	"net"
	"net/netip"
	"os"
	"runtime"
	"testing"
	"time"

	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/core/vrfnet"
	"github.com/ze-software/ze/internal/test/userns"
	"github.com/ze-software/ze/internal/test/vrftest"
)

// expectPresence asks about addr in the instance with this device and compares the answer.
// Only an unknown answer may carry an error, and it must.
func expectPresence(t *testing.T, what, addr, device string, want AddressPresence) {
	t.Helper()
	got, err := ProbeLocalAddress(netip.MustParseAddr(addr), device)
	if got != want {
		t.Errorf("%s: the answer for %s in %q is %d, want %d (error %v)", what, addr, device, got, want, err)
	}
	if (err != nil) != (got == AddressPresenceUnknown) {
		t.Errorf("%s: the answer for %s in %q is %d with the error %v", what, addr, device, got, err)
	}
}

func setKernelValue(t *testing.T, path, value string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(value), 0o600); err != nil {
		t.Fatal(err)
	}
}

func removeAddress(t *testing.T, link netlink.Link, address string) {
	t.Helper()
	entry, err := netlink.ParseAddr(address)
	if err != nil {
		t.Fatal(err)
	}
	if err := netlink.AddrDel(link, entry); err != nil {
		t.Fatalf("remove %s from %s: %v", address, link.Attrs().Name, err)
	}
}

// addVeth makes a pair of interfaces and sets the near one up.
func addVeth(t *testing.T, nearName, farName string) (near, far netlink.Link) {
	t.Helper()
	attributes := netlink.NewLinkAttrs()
	attributes.Name = nearName
	if err := netlink.LinkAdd(&netlink.Veth{LinkAttrs: attributes, PeerName: farName}); err != nil {
		t.Fatal(err)
	}
	near, err := netlink.LinkByName(nearName)
	if err != nil {
		t.Fatal(err)
	}
	far, err = netlink.LinkByName(farName)
	if err != nil {
		t.Fatal(err)
	}
	if err := netlink.LinkSetUp(near); err != nil {
		t.Fatal(err)
	}
	return near, far
}

// VALIDATES: spec-bgp-local-address-lifecycle A-2 -- the bind answers whether the kernel lets
// Ze use an address: present while an interface holds it, absent after its removal, for IPv4
// and IPv6. A link-local address is present with the zone of its interface only, and with no
// zone the kernel gives no answer about it. An IPv6 address in duplicate address detection is
// absent until the detection ends. With ip_nonlocal_bind each address is present (R-2).
// PREVENTS: a peer that waits for an address the kernel would let it use, and one that dials
// from an address the kernel refuses.
//
// MUTATION: send zone 0 in bindLocalAddress, and "its own zone" is unknown. Drop the
// EADDRNOTAVAIL branch of ProbeLocalAddress, and each absent address is unknown.
func TestLocalAddressPresentAnswers(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	left := vrftest.AddDummy(t, "left", nil, "192.0.2.1/24", "2001:db8::1/64", "fe80::1/64")
	vrftest.AddDummy(t, "right", nil)

	expectPresence(t, "held", "192.0.2.1", "", AddressPresent)
	expectPresence(t, "held", "2001:db8::1", "", AddressPresent)
	expectPresence(t, "the loopback network", "127.0.0.2", "", AddressPresent)
	expectPresence(t, "never held", "192.0.2.2", "", AddressAbsent)
	expectPresence(t, "never held", "2001:db8::2", "", AddressAbsent)
	expectPresence(t, "its own zone", "fe80::1%left", "", AddressPresent)
	expectPresence(t, "the zone of another interface", "fe80::1%right", "", AddressAbsent)
	expectPresence(t, "a zone with no interface", "fe80::1%gone", "", AddressAbsent)
	expectPresence(t, "no zone", "fe80::1", "", AddressPresenceUnknown)

	removeAddress(t, left, "192.0.2.1/24")
	removeAddress(t, left, "2001:db8::1/64")
	expectPresence(t, "removed", "192.0.2.1", "", AddressAbsent)
	expectPresence(t, "removed", "2001:db8::1", "", AddressAbsent)

	t.Run("duplicate address detection", func(t *testing.T) {
		const address = "2001:db8:1::1"
		// A dummy interface does no detection. A pair of interfaces does.
		near, far := addVeth(t, "near", "far")
		if err := netlink.LinkSetUp(far); err != nil {
			t.Fatal(err)
		}
		const probes = "/proc/sys/net/ipv6/conf/near/dad_transmits"
		add := func() {
			t.Helper()
			entry, err := netlink.ParseAddr(address + "/64")
			if err != nil {
				t.Fatal(err)
			}
			if err := netlink.AddrAdd(near, entry); err != nil {
				t.Fatal(err)
			}
		}
		// One probe each second: the detection outlives the questions below.
		setKernelValue(t, probes, "60")
		add()
		detecting, err := AddressInDetection(netip.MustParseAddr(address))
		if err != nil {
			t.Fatal(err)
		}
		if !detecting {
			t.Fatal("the control: the address is not in duplicate address detection")
		}
		expectPresence(t, "in detection", address, "", AddressAbsent)

		removeAddress(t, near, address+"/64")
		setKernelValue(t, probes, "1")
		add()
		for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(50 * time.Millisecond) {
			presence, err := ProbeLocalAddress(netip.MustParseAddr(address), "")
			if presence == AddressPresent {
				return
			}
			if presence != AddressAbsent {
				t.Fatalf("the answer during the detection is %d (error %v), want absent", presence, err)
			}
			if time.Now().After(deadline) {
				t.Fatal("the address is still absent long after its detection should have ended")
			}
		}
	})

	t.Run("ip_nonlocal_bind", func(t *testing.T) {
		setKernelValue(t, "/proc/sys/net/ipv4/ip_nonlocal_bind", "1")
		setKernelValue(t, "/proc/sys/net/ipv6/ip_nonlocal_bind", "1")
		expectPresence(t, "ip_nonlocal_bind", "192.0.2.2", "", AddressPresent)
		expectPresence(t, "ip_nonlocal_bind", "2001:db8::2", "", AddressPresent)
	})
}

// VALIDATES: spec-bgp-local-address-lifecycle A-3 -- the answer is that of one network
// instance. An address of a member of red is present in red and absent in the default
// instance, and an address outside is the reverse, for IPv4 and IPv6. An instance whose
// device is missing gives no answer, with an error that names the device.
// PREVENTS: a peer of one instance that starts because another instance has its address.
//
// MUTATION: remove vrfnet.Bind from bindLocalAddress, and red answers as the default instance.
func TestLocalAddressPresentPerInstance(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	red := vrftest.AddDevice(t, "red", 1000, vrfnet.OwnedAliasPrefix+"test")
	vrftest.AddDummy(t, "member", red, "192.0.2.1/24", "2001:db8::1/64", "fe80::1/64")
	vrftest.AddDummy(t, "outside", nil, "198.51.100.1/24", "2001:db8:1::1/64")
	for _, member := range []string{"192.0.2.1", "2001:db8::1"} {
		expectPresence(t, "a member", member, "red", AddressPresent)
		expectPresence(t, "a member", member, "", AddressAbsent)
		expectPresence(t, "no device", member, "blue", AddressPresenceUnknown)
		_, err := ProbeLocalAddress(netip.MustParseAddr(member), "blue")
		mustNameDevice(t, member, err, "blue")
	}
	for _, outside := range []string{"198.51.100.1", "2001:db8:1::1"} {
		expectPresence(t, "outside", outside, "", AddressPresent)
		expectPresence(t, "outside", outside, "red", AddressAbsent)
	}
	expectPresence(t, "the zone of a member", "fe80::1%member", "red", AddressPresent)
}

// VALIDATES: spec-bgp-local-address-lifecycle A-7 -- an interface that goes down keeps its
// IPv4 address and loses its IPv6 address, as long as keep_addr_on_down is 0.
// PREVENTS: a design that rests on a kernel which does something else.
//
// MUTATION: the test pins the kernel, so its break is in the test: remove LinkSetDown, and
// the IPv6 address is present.
func TestLocalAddressPresentOnDownInterface(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	link := vrftest.AddDummy(t, "uplink", nil, "192.0.2.1/24", "2001:db8::1/64")
	for _, scope := range []string{"all", "uplink"} {
		setKernelValue(t, "/proc/sys/net/ipv6/conf/"+scope+"/keep_addr_on_down", "0")
	}
	expectPresence(t, "up", "192.0.2.1", "", AddressPresent)
	expectPresence(t, "up", "2001:db8::1", "", AddressPresent)
	if err := netlink.LinkSetDown(link); err != nil {
		t.Fatal(err)
	}
	expectPresence(t, "down", "192.0.2.1", "", AddressPresent)
	expectPresence(t, "down", "2001:db8::1", "", AddressAbsent)
}

// VALIDATES: spec-bgp-local-address-lifecycle A-1 -- an established TCP connection survives
// the removal of its local address, for IPv4 and IPv6. Neither end is reset while the address
// is away, and what both ends wrote meanwhile arrives once the address is back.
// Method: a host in a namespace of its own accepts a connection of RealDialer. The address
// goes, both ends write, and the host has sent its word again at least twice before the
// address comes back.
// PREVENTS: a design that rests on a kernel which does something else.
//
// MUTATION: the test pins the kernel, so its break is in the test: leave the address away,
// and neither word arrives.
func TestEstablishedTCPSurvivesAddressLoss(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	near, far := addVeth(t, "near", "far")
	fromHost := inHost(t, far)
	for _, tc := range []struct {
		name, local, prefix string
		family              int
		host                unix.Sockaddr
		peer                string
	}{
		{
			"IPv4", "192.0.2.1", "/24", unix.AF_INET,
			&unix.SockaddrInet4{Port: socketTestPort, Addr: [4]byte{192, 0, 2, 9}}, "192.0.2.9",
		},
		{
			"IPv6", "2001:db8::1", "/64", unix.AF_INET6,
			&unix.SockaddrInet6{Port: socketTestPort, Addr: [16]byte{0x20, 0x01, 0x0d, 0xb8, 15: 9}}, "2001:db8::9",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			vrftest.AddAddress(t, near, tc.local+tc.prefix)
			listener := fromHost(tc.family, unix.SOCK_STREAM, 0)
			if err := unix.Bind(listener, tc.host); err != nil {
				t.Fatal(err)
			}
			if err := unix.Listen(listener, 1); err != nil {
				t.Fatal(err)
			}
			address := netip.AddrPortFrom(netip.MustParseAddr(tc.peer), socketTestPort).String()
			survivesAddressLoss(t, near, tc.local, tc.prefix, listener, address)
		})
	}
}

func survivesAddressLoss(t *testing.T, near netlink.Link, local, prefix string, listener int, address string) {
	const (
		tcpEstablished = 1 // TCP_ESTABLISHED of the kernel.
		back           = 30 * time.Second
	)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	router, err := (&RealDialer{LocalAddr: &net.TCPAddr{IP: net.ParseIP(local)}}).DialContext(ctx, "tcp", address)
	if err != nil {
		t.Fatalf("dial the host: %v", err)
	}
	defer closeOrLog(t, router)
	timeout := unix.NsecToTimeval(patient.Nanoseconds())
	if err := unix.SetsockoptTimeval(listener, unix.SOL_SOCKET, unix.SO_RCVTIMEO, &timeout); err != nil {
		t.Fatal(err)
	}
	host, _, err := unix.Accept(listener)
	if err != nil {
		t.Fatalf("the host got no connection: %v", err)
	}
	defer func() {
		if err := unix.Close(host); err != nil {
			t.Error(err)
		}
	}()

	fromRouter := func(word string) {
		t.Helper()
		if _, err := io.WriteString(router, word); err != nil {
			t.Fatalf("the router cannot write: %v", err)
		}
	}
	fromHost := func(word string) {
		t.Helper()
		if _, err := unix.Write(host, []byte(word)); err != nil {
			t.Fatalf("the host cannot write: %v", err)
		}
	}
	bothArrive := func(word string, wait time.Duration) {
		t.Helper()
		if !arrives(t, host, wait, func(packet []byte) bool { return string(packet) == word }) {
			t.Errorf("%q of the router did not reach the host", word)
		}
		if err := router.SetReadDeadline(time.Now().Add(wait)); err != nil {
			t.Fatal(err)
		}
		got := make([]byte, len(word))
		if _, err := io.ReadFull(router, got); err != nil || string(got) != word {
			t.Errorf("the router got %q, want %q (error %v)", got, word, err)
		}
	}
	fromRouter("before")
	fromHost("before")
	bothArrive("before", patient)
	if t.Failed() {
		t.Fatal("the control: the connection does not work with its address in place")
	}

	removeAddress(t, near, local+prefix)
	expectPresence(t, "removed", local, "", AddressAbsent)
	fromRouter("during")
	fromHost("during")
	state := func(fd int) *unix.TCPInfo {
		t.Helper()
		info, err := unix.GetsockoptTCPInfo(fd, unix.IPPROTO_TCP, unix.TCP_INFO)
		if err != nil {
			t.Fatal(err)
		}
		return info
	}
	for deadline := time.Now().Add(back); state(host).Retransmits < 2; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("the host did not send its word again: %+v", state(host))
		}
	}
	if got := state(host).State; got != tcpEstablished {
		t.Errorf("without the address the state of the host's end is %d, want established", got)
	}
	onSocket(t, router, func(fd int) error {
		if got := state(fd).State; got != tcpEstablished {
			t.Errorf("without the address the state of the router's end is %d, want established", got)
		}
		return nil
	})

	vrftest.AddAddress(t, near, local+prefix)
	bothArrive("during", back)
}
