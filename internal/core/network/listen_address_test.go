package network

import (
	"errors"
	"net/netip"
	"strings"
	"syscall"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// useInterfaceAddresses makes the host answer held for each network instance, or
// fail to answer with readErr, for one test.
func useInterfaceAddresses(t *testing.T, held map[string][]InterfaceAddress, readErr error) {
	t.Helper()
	old := interfaceAddresses
	interfaceAddresses = func(instance string) ([]InterfaceAddress, error) { return held[instance], readErr }
	t.Cleanup(func() { interfaceAddresses = old })
}

// onInterface is one address the host has.
func onInterface(name, prefix string) InterfaceAddress {
	return InterfaceAddress{Interface: name, Prefix: netip.MustParsePrefix(prefix)}
}

// refusedSite is a peer whose local address no interface holds.
func refusedSite(local, remote string) ListenSite {
	site := ListenSite{
		Network:        "tcp",
		Endpoint:       netip.AddrPortFrom(netip.MustParseAddr(local), 179),
		Owner:          "bgp peer paris",
		AddressSetting: "bgp peer paris connection local ip",
	}
	if remote != "" {
		site.Remote = netip.MustParseAddr(remote)
	}
	return site
}

// TestAddressRefusalSetsTheOneAddressFacingThePeer checks the refusals Ze can fix.
//
// Method: a listener refused with EADDRNOTAVAIL, over hosts where exactly one
// address is in the network of the far end. The fix MUST be the set command with
// that address, on the last line, and the text MUST list the addresses with their
// interfaces.
//
// VALIDATES: the operator can type the fix as it is printed.
// PREVENTS: "fix: ip -brief address show", a command that fixes nothing and that
// an appliance has no shell to run.
func TestAddressRefusalSetsTheOneAddressFacingThePeer(t *testing.T) {
	cases := []struct {
		name   string
		held   []InterfaceAddress
		local  string
		remote string
		fix    string
		names  string
	}{
		{
			"the only address", []InterfaceAddress{onInterface("lo", "127.0.0.1/8"), onInterface("eth0", "192.0.2.1/24")},
			"192.0.2.10", "192.0.2.3", "set bgp peer paris connection local ip 192.0.2.1", "This router has 192.0.2.1/24 on eth0. 192.0.2.1 is in the network of 192.0.2.3",
		},
		{
			"one of two networks", []InterfaceAddress{onInterface("eth0", "192.0.2.1/24"), onInterface("eth1", "198.51.100.1/24")},
			"192.0.2.10", "198.51.100.7", "set bgp peer paris connection local ip 198.51.100.1", "192.0.2.1/24 on eth0, 198.51.100.1/24 on eth1",
		},
		{
			"the same address on two interfaces", []InterfaceAddress{onInterface("eth0", "192.0.2.1/24"), onInterface("eth1", "192.0.2.1/24")},
			"192.0.2.10", "192.0.2.3", "set bgp peer paris connection local ip 192.0.2.1", "192.0.2.1/24 on eth0, 192.0.2.1/24 on eth1",
		},
		{
			"ipv6", []InterfaceAddress{onInterface("eth0", "fe80::1/64"), onInterface("eth0", "2001:db8::1/64"), onInterface("eth0", "192.0.2.1/24")},
			"2001:db8::10", "2001:db8::3", "set bgp peer paris connection local ip 2001:db8::1", "This router has 2001:db8::1/64 on eth0. ",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			useInterfaceAddresses(t, map[string][]InterfaceAddress{"": tc.held}, nil)
			site := refusedSite(tc.local, tc.remote)
			cause := listenRefusal("tcp", site.Endpoint, syscall.EADDRNOTAVAIL)
			refusal := ListenError(site, cause)

			assert.Equal(t, tc.fix, refusal.Fix())
			assert.Contains(t, refusal.Why(), "no interface on this host holds the address "+tc.local)
			assert.Contains(t, refusal.Why(), tc.names)
			assert.NotContains(t, refusal.Why(), "127.0.0.1", "no other router reaches a loopback address")
			assert.ErrorIs(t, refusal, syscall.EADDRNOTAVAIL)
			lines := strings.Split(refusal.Error(), "\n")
			assert.Equal(t, "fix: "+tc.fix, lines[len(lines)-1])
		})
	}
}

// TestAddressRefusalNeverGuessesAnAddress checks the refusals only the operator
// can settle.
//
// Method: hosts where no address, or more than one, is in the network of the far
// end, a listener with no far end, and a host that cannot list its addresses. The
// fix MUST name the setting and leave its value open, and `show interface` MUST be
// in the explanation, never on the fix line.
//
// VALIDATES: Ze proposes no address it guessed.
// PREVENTS: an operator who types a printed address that belongs to another link.
func TestAddressRefusalNeverGuessesAnAddress(t *testing.T) {
	const open = "set bgp peer paris connection local ip <address>"
	cases := []struct {
		name    string
		held    []InterfaceAddress
		readErr error
		remote  string
		says    string
	}{
		{"two addresses face the peer", []InterfaceAddress{onInterface("eth0", "192.0.2.1/24"), onInterface("eth0", "192.0.2.2/24")}, nil, "192.0.2.3", "192.0.2.1/24 on eth0, 192.0.2.2/24 on eth0"},
		{"no address faces the peer", []InterfaceAddress{onInterface("eth0", "198.51.100.1/24")}, nil, "192.0.2.3", "This router has 198.51.100.1/24 on eth0"},
		{"the address is the peer's own", []InterfaceAddress{onInterface("eth0", "192.0.2.3/24")}, nil, "192.0.2.3", "192.0.2.3/24 on eth0"},
		{"no far end", []InterfaceAddress{onInterface("eth0", "192.0.2.1/24")}, nil, "", "192.0.2.1/24 on eth0"},
		{"no address at all", nil, nil, "192.0.2.3", "This router has no other IPv4 address to use"},
		{"unreadable", nil, errors.New("netlink receive: no buffer space available"), "192.0.2.3", "cannot list the addresses to use in its place (netlink receive: no buffer space available)"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			useInterfaceAddresses(t, map[string][]InterfaceAddress{"": tc.held}, tc.readErr)
			site := refusedSite("192.0.2.10", tc.remote)
			refusal := ListenError(site, listenRefusal("tcp", site.Endpoint, syscall.EADDRNOTAVAIL))

			assert.Equal(t, open, refusal.Fix())
			assert.Contains(t, refusal.Why(), tc.says)
			assert.Contains(t, refusal.Why(), "Check with `show interface`")
		})
	}
}

// TestAddressRefusalReadsTheInstanceOfTheListener checks a listener of a named
// network instance.
//
// VALIDATES: the addresses and the fix come from the instance the socket opens in.
// PREVENTS: a fix that sets an address of the default instance, where the same
// network exists too.
func TestAddressRefusalReadsTheInstanceOfTheListener(t *testing.T) {
	useInterfaceAddresses(t, map[string][]InterfaceAddress{
		"":    {onInterface("eth0", "192.0.2.1/24")},
		"red": {onInterface("eth1", "192.0.2.77/24")},
	}, nil)
	site := refusedSite("192.0.2.10", "192.0.2.3")
	site.Instance = "red"
	site.AddressSetting = "network instance red bgp peer paris connection local ip"
	refusal := ListenError(site, listenRefusal("tcp", site.Endpoint, syscall.EADDRNOTAVAIL))

	assert.Equal(t, "set network instance red bgp peer paris connection local ip 192.0.2.77", refusal.Fix())
	assert.Contains(t, refusal.Why(), "no interface in network instance red holds the address 192.0.2.10")
	assert.Contains(t, refusal.Why(), "That network instance has 192.0.2.77/24 on eth1")
	assert.NotContains(t, refusal.Why(), "192.0.2.1/24")
}

// TestAddressRefusalBoundsTheList checks a router with many addresses.
//
// VALIDATES: the refusal names refusedAddressesNamedMax addresses and counts the
// rest, and an address past the bound can still be the fix.
// PREVENTS: a refusal of thousands of lines on a router with a VLAN per customer.
func TestAddressRefusalBoundsTheList(t *testing.T) {
	held := make([]InterfaceAddress, 0, refusedAddressesNamedMax+2)
	for i := range refusedAddressesNamedMax + 1 {
		held = append(held, InterfaceAddress{Interface: "eth0", Prefix: netip.PrefixFrom(netip.AddrFrom4([4]byte{198, 18, byte(i), 1}), 24)})
	}
	held = append(held, onInterface("eth1", "192.0.2.1/24"))
	useInterfaceAddresses(t, map[string][]InterfaceAddress{"": held}, nil)
	site := refusedSite("192.0.2.10", "192.0.2.3")
	refusal := ListenError(site, listenRefusal("tcp", site.Endpoint, syscall.EADDRNOTAVAIL))

	assert.Equal(t, refusedAddressesNamedMax, strings.Count(refusal.Why(), " on eth"))
	assert.Contains(t, refusal.Why(), ", and 2 more. ")
	assert.Equal(t, "set bgp peer paris connection local ip 192.0.2.1", refusal.Fix())
}

// TestAddressRefusalWithoutASetting checks a caller that names no setting.
//
// VALIDATES: the fix is the change to make, in words, with no half command.
// PREVENTS: "fix: set  192.0.2.1".
func TestAddressRefusalWithoutASetting(t *testing.T) {
	useInterfaceAddresses(t, map[string][]InterfaceAddress{"": {onInterface("eth0", "192.0.2.1/24")}}, nil)
	site := ListenSite{Network: "tcp", Endpoint: netip.MustParseAddrPort("192.0.2.10:22"), Owner: "ssh"}
	refusal := ListenError(site, listenRefusal("tcp", site.Endpoint, syscall.EADDRNOTAVAIL))

	assert.Equal(t, "add 192.0.2.10 to an interface, or configure an address that an interface has", refusal.Fix())
	assert.Contains(t, refusal.Why(), "This router has 192.0.2.1/24 on eth0. Check with `show interface`")
}

// TestInterfaceAddressesInInstanceNamesTheInterface checks the reader against the
// host it runs on.
//
// VALIDATES: the addresses are those InterfacePrefixes answers, each with a name.
// PREVENTS: a list the refusal prints that differs from the one BGP reads.
func TestInterfaceAddressesInInstanceNamesTheInterface(t *testing.T) {
	prefixes, err := InterfacePrefixes()
	require.NoError(t, err)
	named, err := interfaceAddressesInInstance("")
	require.NoError(t, err)
	got := make([]netip.Prefix, 0, len(named))
	for _, address := range named {
		assert.NotEmpty(t, address.Interface)
		got = append(got, address.Prefix)
	}
	assert.ElementsMatch(t, prefixes, got)

	absent, err := interfaceAddressesInInstance("ze-absent0")
	require.NoError(t, err)
	assert.Empty(t, absent, "an absent instance MUST NOT answer the addresses of the default one")
}

// TestAddressRefusalOfAnAddressAnInterfaceHas checks an IPv6 address the kernel
// keeps and lets nobody use, because another host has it too.
//
// VALIDATES: the refusal names the interface that has the address and proposes no
// other address, although one faces the peer.
// PREVENTS: "no interface holds the address" about an address `show interface`
// lists, and a fix that hides a duplicate address.
func TestAddressRefusalOfAnAddressAnInterfaceHas(t *testing.T) {
	duplicate := onInterface("eth0", "2001:db8::10/64")
	duplicate.Unusable = true
	useInterfaceAddresses(t, map[string][]InterfaceAddress{"": {duplicate, onInterface("eth0", "2001:db8::1/64")}}, nil)
	site := refusedSite("2001:db8::10", "2001:db8::3")
	refusal := ListenError(site, listenRefusal("tcp", site.Endpoint, syscall.EADDRNOTAVAIL))

	assert.Contains(t, refusal.Why(), "the interface eth0 has the address 2001:db8::10, but the kernel lets no program use it")
	assert.NotContains(t, refusal.Error(), "no interface")
	assert.Equal(t, "remove 2001:db8::10 from the other host that has it, or configure another address on eth0", refusal.Fix())
}

// TestAddressRefusalProposesNoUnusableAddress checks a candidate in the peer's
// network that no socket can use.
//
// VALIDATES: such an address is neither named nor proposed.
// PREVENTS: a fix whose commit is refused again.
func TestAddressRefusalProposesNoUnusableAddress(t *testing.T) {
	duplicate := onInterface("eth0", "2001:db8::1/64")
	duplicate.Unusable = true
	useInterfaceAddresses(t, map[string][]InterfaceAddress{"": {duplicate}}, nil)
	site := refusedSite("2001:db8::10", "2001:db8::3")
	refusal := ListenError(site, listenRefusal("tcp", site.Endpoint, syscall.EADDRNOTAVAIL))

	assert.Equal(t, "set bgp peer paris connection local ip <address>", refusal.Fix())
	assert.NotContains(t, refusal.Why(), "2001:db8::1/64")
}

// TestAddressRefusalOfAnAddressThatComes checks a listener that waits.
//
// VALIDATES: the refusal proposes no other address and does not read the table.
// PREVENTS: a fix that replaces a right address, and a dump of every address of
// the router under the lock of the reactor.
func TestAddressRefusalOfAnAddressThatComes(t *testing.T) {
	old := interfaceAddresses
	t.Cleanup(func() { interfaceAddresses = old })
	interfaceAddresses = func(string) ([]InterfaceAddress, error) {
		t.Error("the address table was read")
		return nil, nil
	}
	site := refusedSite("192.0.2.10", "192.0.2.3")
	site.AddressComing = true
	refusal := ListenError(site, listenRefusal("tcp", site.Endpoint, syscall.EADDRNOTAVAIL))

	assert.Contains(t, refusal.Why(), "no interface on this host can use the address 192.0.2.10 yet")
	assert.Equal(t, "ze show interface", refusal.Fix())
}

// TestAddressRefusalOfAnAddressThatJustCame checks an address that an interface got
// after the bind.
//
// VALIDATES: the refusal says that the address is there now.
// PREVENTS: an invented duplicate, on an IPv4 address too.
func TestAddressRefusalOfAnAddressThatJustCame(t *testing.T) {
	useInterfaceAddresses(t, map[string][]InterfaceAddress{"": {onInterface("eth0", "192.0.2.10/24")}}, nil)
	site := refusedSite("192.0.2.10", "192.0.2.3")
	refusal := ListenError(site, listenRefusal("tcp", site.Endpoint, syscall.EADDRNOTAVAIL))

	assert.Contains(t, refusal.Why(), "the interface eth0 has the address 192.0.2.10 now")
	assert.NotContains(t, refusal.Error(), "other host")
	assert.Equal(t, "commit the change again, or start Ze again", refusal.Fix())
}

// TestAddressRefusalOfAConfiguredAddress checks an address that the interface
// configuration has, before and after an interface gets it.
//
// VALIDATES: while no interface has it, the refusal proposes no other. Once an
// interface has it and another host does too, the refusal names that cause.
// PREVENTS: "not in place yet" about a duplicate address, for ever.
func TestAddressRefusalOfAConfiguredAddress(t *testing.T) {
	site := refusedSite("2001:db8::10", "2001:db8::3")
	site.AddressConfigured = true
	cause := listenRefusal("tcp", site.Endpoint, syscall.EADDRNOTAVAIL)

	useInterfaceAddresses(t, map[string][]InterfaceAddress{"": {onInterface("eth0", "2001:db8::1/64")}}, nil)
	absent := ListenError(site, cause)
	assert.Contains(t, absent.Why(), "no interface on this host has the address 2001:db8::10 yet")
	assert.Equal(t, "ze show interface", absent.Fix())

	duplicate := onInterface("eth0", "2001:db8::10/64")
	duplicate.Unusable = true
	useInterfaceAddresses(t, map[string][]InterfaceAddress{"": {duplicate}}, nil)
	assert.Contains(t, ListenError(site, cause).Fix(), "from the other host that has it")
}
