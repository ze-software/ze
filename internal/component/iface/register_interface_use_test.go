// Design: docs/architecture/cli/command-namespacing.md -- a feature of the default instance that names an interface
// Related: register_interface_use.go -- the registration this file judges

package iface

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
)

// VALIDATES: AC-17 for the DNS servers of a router advertisement: an interface
// whose learned servers a unit advertises is refused with the path of the leaf
// when it belongs to a named instance. That holds for a unit of the loopback, of
// each kind of interface and of a cross-connect port. Another interface passes.
// PREVENTS: hosts that get no DNS server, because Ze gives the advertisement
// none of the servers it learns in the named instance.
//
// MUTATION: remove one kind from unitListKinds, and its case is accepted.
// Remove the loopback line or the cross-connect loop, and that case is
// accepted. Read the leaf as one string, and "second interface" is accepted.
func TestInterfaceUsesRouterAdvertisementDNS(t *testing.T) {
	registry, err := ni.NewRegistry([]ni.Instance{{Name: "red", TableID: 1001, Interfaces: []string{"wan0"}}})
	require.NoError(t, err)

	advertise := func(names string) string {
		return `{"unit": {"0": {"ipv6": {"router-advertisement": {"rdnss": {"dns-source": {"received-interface": ` + names + `}}}}}}}`
	}
	const leaf = " unit 0 ipv6 router-advertisement rdnss dns-source received-interface"
	cases := []struct{ name, section, path string }{
		{"loopback", `{"loopback": ` + advertise(`"wan0"`) + `}`, "interface loopback" + leaf},
		{"cross-connect", `{"cross-connect": {"pair": {"port": {"left": ` + advertise(`"wan0"`) + `}}}}`, "interface cross-connect pair port left" + leaf},
		{"second interface", `{"dummy": {"lan0": ` + advertise(`["wan1", "wan0"]`) + `}}`, "interface dummy lan0" + leaf},
		{"quoted interface", `{"dummy": {"lan 0": ` + advertise(`"wan0"`) + `}}`, `interface dummy "lan 0"` + leaf},
		{"outside", `{"dummy": {"lan0": ` + advertise(`"wan1"`) + `}}`, ""},
		{"no advertisement", `{"dummy": {"lan0": {"unit": {"0": {}}}}}`, ""},
	}
	for _, kind := range []string{"ethernet", "dummy", "veth", "bridge", "bond", "tunnel", "wireguard", "xfrm"} {
		cases = append(cases, struct{ name, section, path string }{
			kind, `{"` + kind + `": {"lan0": ` + advertise(`"wan0"`) + `}}`, "interface " + kind + " lan0" + leaf,
		})
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var root map[string]any
			require.NoError(t, json.Unmarshal([]byte(`{"interface": `+tc.section+`}`), &root))

			err := ni.ValidateInterfaceUses(registry, root, []string{"ethernet"})
			if tc.path == "" {
				require.NoError(t, err)
				return
			}
			refusal, ok := errors.AsType[*opererr.Error](err)
			require.True(t, ok, "want an operator refusal, got %v", err)
			assert.Equal(t, tc.path+`: interface "wan0" belongs to network instance red`, refusal.Problem())
			assert.Equal(t, "the DNS server list of a router advertisement works in the default network instance only", refusal.Why())
		})
	}

	assert.Empty(t, raReceivedInterfaceUses(nil), "an absent section names no interface")
}

// VALIDATES: AC-17 for the settings of an interface that work in the default instance only: a
// DHCP client, the underlay interface and the local address of a tunnel, and the parent device
// of an XFRM interface. Each is refused with the path of the setting. A DHCP client counts for
// the unit it is in, so a VLAN counts by its own name.
// PREVENTS: a commit that succeeds and leaves a tunnel or a lease that never works.
//
// MUTATION: remove one use from the init of register_interface_use.go, and its cases are
// accepted. Read the DHCP client of a unit as that of its interface, and "DHCP on a VLAN" is
// accepted, and "DHCP beside the member" is refused.
func TestInterfaceUsesOfAMember(t *testing.T) {
	registry, err := ni.NewRegistry([]ni.Instance{{Name: "red", TableID: 1001, Interfaces: []string{"wan0", "lan0.20"}}})
	require.NoError(t, err)

	const (
		dhcp      = "a DHCP client"
		underlay  = "the underlay interface of a tunnel"
		local     = "the local address of a tunnel"
		parent    = "the parent device of an XFRM interface"
		addresses = `"ethernet": {"wan0": {"unit": {"0": {"ipv4": {"address": ["192.0.2.1/24"]}, "ipv6": {"address": ["2001:db8::1/64"]}}}},` +
			` "lan9": {"unit": {"0": {"ipv4": {"address": ["198.51.100.1/24"]}}}}}`
	)
	cases := []struct{ name, section, path, member, feature string }{
		{"DHCP", `{"ethernet": {"wan0": {"unit": {"0": {"ipv4": {"dhcp": {"enabled": "true"}}}}}}}`, "interface ethernet wan0 unit 0 ipv4 dhcp enabled", "wan0", dhcp},
		{"DHCPv6", `{"veth": {"wan0": {"unit": {"0": {"ipv6": {"dhcpv6": {"enabled": "true"}}}}}}}`, "interface veth wan0 unit 0 ipv6 dhcpv6 enabled", "wan0", dhcp},
		{"DHCP on a VLAN", `{"ethernet": {"lan0": {"unit": {"v": {"vlan-id": "20", "ipv4": {"dhcp": {"enabled": "true"}}}}}}}`, "interface ethernet lan0 unit v ipv4 dhcp enabled", "lan0.20", dhcp},
		{"DHCP beside the member", `{"ethernet": {"lan0": {"unit": {"0": {"ipv4": {"dhcp": {"enabled": "true"}}}}}}}`, "", "", ""},
		{"DHCP off", `{"ethernet": {"wan0": {"unit": {"0": {"ipv4": {"dhcp": {"enabled": "false"}}}}}}}`, "", "", ""},
		{"DHCP not set", `{"ethernet": {"wan0": {"unit": {"0": {"ipv4": {"dhcp": {}}}}}}}`, "", "", ""},
		{"DHCPv6 of a PPPoE client", `{"pppoe-client": {"wan0": {"ipv6": {"dhcpv6": {"enabled": "true"}}}}}`, "", "", ""},
		{"XFRM parent", `{"xfrm": {"xfrm0": {"dev": "wan0"}}}`, "interface xfrm xfrm0 dev", "wan0", parent},
		{"XFRM parent outside", `{"xfrm": {"xfrm0": {"dev": "wan1"}}}`, "", "", ""},
		{"XFRM without a parent", `{"xfrm": {"xfrm0": {}}}`, "", "", ""},
		{"local address outside", `{` + addresses + `, "tunnel": {"t0": {"encapsulation": {"gre": {"local": {"ip": "198.51.100.1"}}}}}}`, "", "", ""},
		{"local address of nobody", `{` + addresses + `, "tunnel": {"t0": {"encapsulation": {"gre": {"local": {"ip": "203.0.113.1"}}}}}}`, "", "", ""},
		{"underlay outside", `{"tunnel": {"t0": {"encapsulation": {"gre": {"local": {"interface": "wan1"}}}}}}`, "", "", ""},
		{"tunnel without a local block", `{"tunnel": {"t0": {"encapsulation": {"gre": {}}}}}`, "", "", ""},
	}
	for kind, address := range map[string]string{
		"gre": "192.0.2.1", "gretap": "192.0.2.1", "ipip": "192.0.2.1", "sit": "192.0.2.1", "vxlan": "192.0.2.1",
		"ip6gre": "2001:db8::1", "ip6gretap": "2001:db8::1", "ip6tnl": "2001:db8::1", "ipip6": "2001:db8::1",
	} {
		cases = append(cases,
			struct{ name, section, path, member, feature string }{
				kind + " underlay", `{"tunnel": {"t0": {"encapsulation": {"` + kind + `": {"local": {"interface": "wan0"}}}}}}`,
				"interface tunnel t0 encapsulation " + kind + " local interface", "wan0", underlay,
			},
			struct{ name, section, path, member, feature string }{
				kind + " local address", `{` + addresses + `, "tunnel": {"t0": {"encapsulation": {"` + kind + `": {"local": {"ip": "` + address + `"}}}}}}`,
				"interface tunnel t0 encapsulation " + kind + " local ip", "wan0", local,
			})
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var root map[string]any
			require.NoError(t, json.Unmarshal([]byte(`{"interface": `+tc.section+`}`), &root))

			err := ni.ValidateInterfaceUses(registry, root, []string{"ethernet", "veth"})
			if tc.path == "" {
				require.NoError(t, err)
				return
			}
			refusal, ok := errors.AsType[*opererr.Error](err)
			require.True(t, ok, "want an operator refusal, got %v", err)
			assert.Contains(t, refusal.Problem(), tc.path+": ")
			assert.Contains(t, refusal.Problem(), `interface "`+tc.member+`"`)
			assert.Equal(t, tc.feature+" works in the default network instance only", refusal.Why())
		})
	}

	assert.Empty(t, dhcpClientUses(nil), "an absent section runs no client")
	assert.Empty(t, tunnelLocalUses(nil, "ip"), "an absent section has no tunnel")
	assert.Empty(t, xfrmParentUses(nil), "an absent section has no XFRM interface")
}
