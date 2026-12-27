package network

import (
	"context"
	"errors"
	"io"
	"net"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/core/iprule"
	"github.com/ze-software/ze/internal/core/vrfnet"
	"github.com/ze-software/ze/internal/test/userns"
	"github.com/ze-software/ze/internal/test/vrftest"
)

// onSocket runs fn on the descriptor of a connection or a listener.
func onSocket(t *testing.T, socket any, fn func(fd int) error) {
	t.Helper()
	var raw interface {
		Control(func(fd uintptr)) error
	}
	var err error
	switch s := socket.(type) {
	case *net.TCPConn:
		raw, err = s.SyscallConn()
	case *net.TCPListener:
		raw, err = s.SyscallConn()
	default:
		t.Fatalf("%T is no TCP socket", socket)
	}
	if err != nil {
		t.Fatal(err)
	}
	var optionErr error
	if err := raw.Control(func(fd uintptr) { optionErr = fn(int(fd)) }); err != nil {
		t.Fatal(err)
	}
	if optionErr != nil {
		t.Fatal(optionErr)
	}
}

// boundDevice answers the device a listener is bound to, and "" for none.
func boundDevice(t *testing.T, listener net.Listener) string {
	t.Helper()
	var device string
	onSocket(t, listener, func(fd int) error {
		name, err := unix.GetsockoptString(fd, unix.SOL_SOCKET, unix.SO_BINDTODEVICE)
		device = name
		return err
	})
	return device
}

// mustNameDevice fails the test unless err is there and names the device.
func mustNameDevice(t *testing.T, what string, err error, device string) {
	t.Helper()
	if err == nil {
		t.Errorf("%s: no error for the missing device %s", what, device)
		return
	}
	if !strings.Contains(err.Error(), device) {
		t.Errorf("%s: error %q does not name %s", what, err, device)
	}
}

// VALIDATES: spec-vrf-3-linux-instances AC-16 -- the production dialer and listener with
// the device of an instance, an MD5 key and a TTL of 255 with a minimum of 255, IPv4 and
// IPv6. The same address and port is open in the default instance at the same time, on
// a socket that is bound to no device. A key that is wrong gets no connection, and a
// device that is missing is an error that names it.
// Method: one address in both instances. Each listener sends its own word, so the word
// says which one took the connection.
// PREVENTS: a device that replaces the MD5 or TTL options of the socket, and a peer of
// an instance that reaches the default one.
func TestDialAndListenOnDevice(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	red := vrftest.AddDevice(t, "red", 1000, vrfnet.OwnedAliasPrefix+"test")
	vrftest.AddDummy(t, "member", red, "192.0.2.1/24", "2001:db8::1/64")
	vrftest.AddDummy(t, "outside", nil, "192.0.2.1/24", "2001:db8::1/64")
	// The kernel asks the local table first, where equal addresses of two instances
	// meet. Ze moves that rule behind the l3mdev rule when an instance exists.
	for _, family := range []int{unix.AF_INET, unix.AF_INET6} {
		if err := (iprule.Local{Family: family, WithInstance: true}).Add(); err != nil {
			t.Fatal(err)
		}
		if err := (iprule.Local{Family: family}).Delete(); err != nil {
			t.Fatal(err)
		}
	}
	for _, host := range []string{"192.0.2.1", "2001:db8::1"} {
		t.Run(host, func(t *testing.T) { dialAndListenOnDevice(t, host) })
	}
}

func dialAndListenOnDevice(t *testing.T, host string) {
	const key = "instance key"
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	ip := net.ParseIP(host)
	anyPort := net.JoinHostPort(host, "0")

	factory := RealListenerFactory{Device: "red", MD5Peers: []MD5Peer{{Addr: ip, Key: key}}, ListenTTL: 255}
	inside, err := factory.Listen(ctx, "tcp", anyPort)
	if err != nil {
		t.Fatalf("listen in red: %v", err)
	}
	defer closeOrLog(t, inside)
	address := inside.Addr().String()
	outside, err := RealListenerFactory{}.Listen(ctx, "tcp", address)
	if err != nil {
		t.Fatalf("the same address %s in the default instance: %v", address, err)
	}
	defer closeOrLog(t, outside)
	if in, out := boundDevice(t, inside), boundDevice(t, outside); in != "red" || out != "" {
		t.Errorf("the listeners are bound to %q and %q, want red and none", in, out)
	}

	cases := []struct {
		name     string
		listener net.Listener
		dialer   *RealDialer
		minTTL   uint8
	}{
		{"red", inside, &RealDialer{Device: "red", PeerAddr: ip, MD5Key: key, OutTTL: 255}, 255},
		{"default", outside, &RealDialer{}, 0},
	}
	for _, tc := range cases {
		conn, err := tc.dialer.DialContext(ctx, "tcp", address)
		if err != nil {
			t.Fatalf("dial in %s: %v", tc.name, err)
		}
		listener, isTCP := tc.listener.(*net.TCPListener)
		if !isTCP {
			t.Fatalf("the listener in %s is a %T, want a TCP listener", tc.name, tc.listener)
		}
		if err := listener.SetDeadline(time.Now().Add(5 * time.Second)); err != nil {
			t.Fatal(err)
		}
		accepted, err := tc.listener.Accept()
		if err != nil {
			t.Fatalf("the listener in %s got no connection: %v", tc.name, err)
		}
		for _, end := range []net.Conn{conn, accepted} {
			if tc.minTTL != 0 {
				onSocket(t, end, func(fd int) error { return SetIPMinTTL(fd, ip, tc.minTTL) })
			}
			if err := end.SetDeadline(time.Now().Add(5 * time.Second)); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := io.WriteString(accepted, tc.name); err != nil {
			t.Errorf("write in %s: %v", tc.name, err)
		}
		closeOrLog(t, accepted)
		if got, err := io.ReadAll(conn); err != nil || string(got) != tc.name {
			t.Errorf("read %q in %s, error %v", got, tc.name, err)
		}
		closeOrLog(t, conn)
	}

	wrong := &RealDialer{Device: "red", PeerAddr: ip, MD5Key: "another key", Timeout: time.Second}
	if conn, err := wrong.DialContext(ctx, "tcp", address); err == nil {
		closeOrLog(t, conn)
		t.Error("a dial with a wrong key connected")
	}

	conn, err := (&RealDialer{Device: "blue"}).DialContext(ctx, "tcp", address)
	mustNameDevice(t, "dial", err, "blue")
	if err == nil {
		closeOrLog(t, conn)
	}
	listener, err := RealListenerFactory{Device: "blue"}.Listen(ctx, "tcp", anyPort)
	mustNameDevice(t, "listen", err, "blue")
	if err == nil {
		closeOrLog(t, listener)
	}
}

// bindUDP opens a UDP socket on every address of the family and the given port, 0 for a
// free one, in the instance with this device, or in the default one when device is empty.
// It answers the port, and the error of the bind to the port alone. The socket stays open
// until the test ends.
func bindUDP(t *testing.T, family int, device string, port int, reuse bool) (int, error) {
	t.Helper()
	fd, err := unix.Socket(family, unix.SOCK_DGRAM|unix.SOCK_CLOEXEC, 0)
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
	if reuse {
		if err := unix.SetsockoptInt(fd, unix.SOL_SOCKET, unix.SO_REUSEADDR, 1); err != nil {
			t.Fatal(err)
		}
	}
	var address unix.Sockaddr = &unix.SockaddrInet4{Port: port}
	if family == unix.AF_INET6 {
		if err := unix.SetsockoptInt(fd, unix.IPPROTO_IPV6, unix.IPV6_V6ONLY, 1); err != nil {
			t.Fatal(err)
		}
		address = &unix.SockaddrInet6{Port: port}
	}
	if err := unix.Bind(fd, address); err != nil {
		return 0, err
	}
	held, err := unix.Getsockname(fd)
	if err != nil {
		t.Fatal(err)
	}
	switch name := held.(type) {
	case *unix.SockaddrInet4:
		return name.Port, nil
	case *unix.SockaddrInet6:
		return name.Port, nil
	default:
		t.Fatalf("the socket has an address of type %T", held)
		return 0, nil
	}
}

// VALIDATES: spec-vrf-3-linux-instances AC-16 -- a UDP port that is open on a socket bound
// to no device is refused on one bound to a VRF device, and the other way round, unless both
// set SO_REUSEADDR. Two VRF devices share a port with no option. IPv4 and IPv6 are the same.
// Method: the expectation comes from udp_lib_lport_inuse and udp_lib_lport_inuse2 in
// net/ipv4/udp.c of Linux v7.3 (lines 146-148 and 183-185): two sockets collide when one of
// them does not reuse and one of them is bound to no device. No VRF is read there. TCP
// differs: inet_csk_get_port has the VRF in the key of its port table
// (net/ipv4/inet_connection_sock.c, line 513), and TestDialAndListenOnDevice proves that.
// PREVENTS: a UDP service of an instance that cannot start beside one of the default
// instance, because its author took the VRF for a border between their ports.
//
// MUTATION: take SO_REUSEADDR out of bindUDP, and "both reuse" is refused. Take vrfnet.Bind
// out of it, and "two instances" is refused.
func TestUDPPortInsideAndOutsideAnInstance(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	vrftest.AddDevice(t, "red", 1000, vrfnet.OwnedAliasPrefix+"red")
	vrftest.AddDevice(t, "blue", 1001, vrfnet.OwnedAliasPrefix+"blue")
	type socket struct {
		device string
		reuse  bool
	}
	for _, tc := range []struct {
		name          string
		first, second socket
		refused       bool
	}{
		{"outside, then red", socket{}, socket{device: "red"}, true},
		{"red, then outside", socket{device: "red"}, socket{}, true},
		{"outside reuses, then red", socket{reuse: true}, socket{device: "red"}, true},
		{"outside, then red reuses", socket{}, socket{device: "red", reuse: true}, true},
		{"red reuses, then outside", socket{device: "red", reuse: true}, socket{}, true},
		{"red, then outside reuses", socket{device: "red"}, socket{reuse: true}, true},
		{"outside, then red, both reuse", socket{reuse: true}, socket{device: "red", reuse: true}, false},
		{"red, then outside, both reuse", socket{device: "red", reuse: true}, socket{reuse: true}, false},
		{"two instances", socket{device: "red"}, socket{device: "blue"}, false},
		{"red twice", socket{device: "red"}, socket{device: "red"}, true},
	} {
		for _, family := range []struct {
			name string
			id   int
		}{{"IPv4", unix.AF_INET}, {"IPv6", unix.AF_INET6}} {
			t.Run(tc.name+", "+family.name, func(t *testing.T) {
				port, err := bindUDP(t, family.id, tc.first.device, 0, tc.first.reuse)
				if err != nil {
					t.Fatalf("the first socket: %v", err)
				}
				_, err = bindUDP(t, family.id, tc.second.device, port, tc.second.reuse)
				if tc.refused {
					if !errors.Is(err, unix.EADDRINUSE) {
						t.Errorf("the second socket on port %d: %v, want %v", port, err, unix.EADDRINUSE)
					}
					return
				}
				if err != nil {
					t.Errorf("the second socket on port %d: %v, want it open", port, err)
				}
			})
		}
	}
}

// VALIDATES: spec-vrf-3-linux-instances AC-20 -- a prefix that only a member of a named
// instance holds is not connected to the default instance, and the address of the
// instance's own device is not local to it. The same prefix on an interface of the
// default instance counts. An interface in a VRF device that Ze did not make counts.
// Without an instance the answer is that of the host's address table, and with one a
// point-to-point address keeps the prefix length the host gives it.
// PREVENTS: a BGP peer of the default instance that takes a next hop as connected
// because an interface of `red` has the subnet.
func TestConnectedPrefixesLeaveOutMembers(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	hand := vrftest.AddDevice(t, "hand", 900, "")
	vrftest.AddDummy(t, "handmember", hand, "203.0.113.1/24")
	outside := vrftest.AddDummy(t, "outside", nil, "198.51.100.1/24", "2001:db8:1::1/64")
	pointToPoint := &netlink.Addr{
		IPNet: &net.IPNet{IP: net.IPv4(10, 0, 0, 1), Mask: net.CIDRMask(32, 32)},
		Peer:  &net.IPNet{IP: net.IPv4(10, 0, 0, 2), Mask: net.CIDRMask(30, 32)},
	}
	if err := netlink.AddrAdd(outside, pointToPoint); err != nil {
		t.Fatal(err)
	}

	read := func() []string {
		t.Helper()
		prefixes, err := InterfacePrefixes()
		if err != nil {
			t.Fatal(err)
		}
		out := make([]string, 0, len(prefixes))
		for _, prefix := range prefixes {
			// The kernel gives each interface a link-local address of its own choice.
			if !prefix.Addr().IsLinkLocalUnicast() {
				out = append(out, prefix.String())
			}
		}
		slices.Sort(out)
		return out
	}
	before := read()
	for _, want := range []string{"203.0.113.1/24", "198.51.100.1/24", "2001:db8:1::1/64", "10.0.0.1/30"} {
		if !slices.Contains(before, want) {
			t.Errorf("without an instance %s is missing: %v", want, before)
		}
	}

	red := vrftest.AddDevice(t, "red", 1000, vrfnet.OwnedAliasPrefix+"test")
	vrftest.AddAddress(t, red, "10.255.0.1/32")
	vrftest.AddDummy(t, "member", red, "192.0.2.1/24", "2001:db8:2::1/64")
	if after := read(); !slices.Equal(after, before) {
		t.Errorf("an instance changes the addresses of the default one:\n before %v\n after  %v", before, after)
	}

	shared := netip.MustParsePrefix("192.0.2.0/24")
	if slices.Contains(ConnectedPrefixes(), shared) {
		t.Error("the subnet of a member is connected to the default instance")
	}
	vrftest.AddAddress(t, outside, "192.0.2.2/24")
	if !slices.Contains(ConnectedPrefixes(), shared) {
		t.Error("the subnet is not connected although an interface of the default instance has it")
	}
}

// VALIDATES: spec-vrf-4e-2-bgp-vrf-engine AC-40 -- InterfacePrefixesInInstance
// and InterfaceAddrsInInstance isolate default, named VRFs with overlapping
// addresses, and unknown/unowned VRFs on a real Linux netns.
// PREVENTS: A named VRF reading default or sibling VRF addresses, or an absent
// VRF falling back to the default instance.
func TestInstanceAddressReadersIsolateVRFs(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	hand := vrftest.AddDevice(t, "hand", 900, "")
	vrftest.AddDummy(t, "handmem", hand, "203.0.113.9/24")
	vrftest.AddDummy(t, "outside", nil, "192.0.2.1/24", "198.51.100.1/24")

	red := vrftest.AddDevice(t, "red", 1001, vrfnet.OwnedAliasPrefix+"red")
	vrftest.AddAddress(t, red, "10.255.1.1/32")
	vrftest.AddDummy(t, "redmem", red, "192.0.2.1/24", "2001:db8:1::1/64")

	blue := vrftest.AddDevice(t, "blue", 1002, vrfnet.OwnedAliasPrefix+"blue")
	vrftest.AddAddress(t, blue, "10.255.2.1/32")
	vrftest.AddDummy(t, "bluemem", blue, "192.0.2.1/24", "2001:db8:2::1/64")

	readGlobal := func(instance string) []string {
		t.Helper()
		prefixes, err := InterfacePrefixesInInstance(instance)
		if err != nil {
			t.Fatalf("InterfacePrefixesInInstance(%q): %v", instance, err)
		}
		out := make([]string, 0, len(prefixes))
		for _, prefix := range prefixes {
			if !prefix.Addr().IsLinkLocalUnicast() {
				out = append(out, prefix.String())
			}
		}
		slices.Sort(out)
		return out
	}

	defEmpty := readGlobal("")
	defNamed := readGlobal("default")
	if !slices.Equal(defEmpty, defNamed) {
		t.Errorf("default instance mismatch: %v vs %v", defEmpty, defNamed)
	}
	for _, want := range []string{"192.0.2.1/24", "198.51.100.1/24", "203.0.113.9/24"} {
		if !slices.Contains(defEmpty, want) {
			t.Errorf("default instance missing %s: %v", want, defEmpty)
		}
	}
	for _, forbidden := range []string{"10.255.1.1/32", "10.255.2.1/32", "2001:db8:1::1/64", "2001:db8:2::1/64"} {
		if slices.Contains(defEmpty, forbidden) {
			t.Errorf("default instance leaked VRF prefix %s: %v", forbidden, defEmpty)
		}
	}

	wantRed := []string{"10.255.1.1/32", "192.0.2.1/24", "2001:db8:1::1/64"}
	if gotRed := readGlobal("red"); !slices.Equal(gotRed, wantRed) {
		t.Errorf("red prefixes = %v, want %v", gotRed, wantRed)
	}

	wantBlue := []string{"10.255.2.1/32", "192.0.2.1/24", "2001:db8:2::1/64"}
	if gotBlue := readGlobal("blue"); !slices.Equal(gotBlue, wantBlue) {
		t.Errorf("blue prefixes = %v, want %v", gotBlue, wantBlue)
	}

	for _, absent := range []string{"missing", "hand"} {
		if got := readGlobal(absent); len(got) != 0 {
			t.Errorf("absent/unowned instance %q returned %v, want empty", absent, got)
		}
		detecting, err := AddressInDetectionInInstance(absent, netip.MustParseAddr("2001:db8:1::1"))
		if err != nil {
			t.Errorf("AddressInDetectionInInstance(%q): %v", absent, err)
		}
		if detecting {
			t.Errorf("absent/unowned instance %q reported DAD running", absent)
		}
	}
}

// VALIDATES: spec-vrf-4e-2-bgp-vrf-engine A-2 -- two Linux VRFs (red and blue)
// with the exact same local/peer IP and port hold distinct TCP-MD5 keys on
// their SO_BINDTODEVICE sockets: each VRF accepts its own key and rejects the
// sibling VRF's key on both IPv4 and IPv6.
// PREVENTS: TCP-MD5 keys colliding across VRFs with overlapping peer IPs or
// failing on VRF-bound IPv4/IPv6 sockets.
func TestDialAndListenDistinctMD5KeysAcrossVRFs(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	red := vrftest.AddDevice(t, "red", 1001, vrfnet.OwnedAliasPrefix+"red")
	vrftest.AddDummy(t, "redmem", red, "192.0.2.1/24", "2001:db8::1/64")
	blue := vrftest.AddDevice(t, "blue", 1002, vrfnet.OwnedAliasPrefix+"blue")
	vrftest.AddDummy(t, "bluemem", blue, "192.0.2.1/24", "2001:db8::1/64")
	for _, family := range []int{unix.AF_INET, unix.AF_INET6} {
		if err := (iprule.Local{Family: family, WithInstance: true}).Add(); err != nil {
			t.Fatal(err)
		}
		if err := (iprule.Local{Family: family}).Delete(); err != nil {
			t.Fatal(err)
		}
	}
	for _, host := range []string{"192.0.2.1", "2001:db8::1"} {
		t.Run(host, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
			defer cancel()
			ip := net.ParseIP(host)
			anyPort := net.JoinHostPort(host, "0")

			const redKey = "red-vrf-md5-key"
			const blueKey = "blue-vrf-md5-key"

			redL, err := RealListenerFactory{Device: "red", MD5Peers: []MD5Peer{{Addr: ip, Key: redKey}}}.Listen(ctx, "tcp", anyPort)
			if err != nil {
				t.Fatalf("listen in red: %v", err)
			}
			defer closeOrLog(t, redL)
			address := redL.Addr().String()

			blueL, err := RealListenerFactory{Device: "blue", MD5Peers: []MD5Peer{{Addr: ip, Key: blueKey}}}.Listen(ctx, "tcp", address)
			if err != nil {
				t.Fatalf("listen in blue on same %s: %v", address, err)
			}
			defer closeOrLog(t, blueL)

			for _, tc := range []struct {
				name     string
				listener net.Listener
				goodKey  string
				wrongKey string
			}{
				{"red", redL, redKey, blueKey},
				{"blue", blueL, blueKey, redKey},
			} {
				conn, err := (&RealDialer{Device: tc.name, PeerAddr: ip, MD5Key: tc.goodKey, Timeout: 5 * time.Second}).DialContext(ctx, "tcp", address)
				if err != nil {
					t.Fatalf("dial in %s with own key: %v", tc.name, err)
				}
				accepted, err := tc.listener.Accept()
				if err != nil {
					closeOrLog(t, conn)
					t.Fatalf("accept in %s: %v", tc.name, err)
				}
				if _, err := io.WriteString(accepted, tc.name); err != nil {
					t.Errorf("write in %s: %v", tc.name, err)
				}
				closeOrLog(t, accepted)
				if got, err := io.ReadAll(conn); err != nil || string(got) != tc.name {
					t.Errorf("read %q in %s, err %v", got, tc.name, err)
				}
				closeOrLog(t, conn)

				badConn, err := (&RealDialer{Device: tc.name, PeerAddr: ip, MD5Key: tc.wrongKey, Timeout: time.Second}).DialContext(ctx, "tcp", address)
				if err == nil {
					closeOrLog(t, badConn)
					t.Errorf("dial in %s with sibling key %q unexpectedly connected", tc.name, tc.wrongKey)
				}
			}
		})
	}
}
