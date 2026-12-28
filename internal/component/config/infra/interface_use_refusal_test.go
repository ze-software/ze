// Design: docs/architecture/cli/command-namespacing.md -- a feature of the default instance on an interface of another
// Related: interface_use_coverage_test.go -- which settings are registered

package infra_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	_ "github.com/ze-software/ze/internal/component/plugin/all" // Link all compiled-in schemas and registrations.
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
)

// memberUseAddresses gives the member eth0 of instance red an address, and eth2
// of the default instance another.
const memberUseAddresses = "set interface ethernet eth0 unit 0 ipv4 address 192.0.2.1/24\n" +
	"set interface ethernet eth2 unit 0 ipv4 address 198.51.100.1/24\n"

// useLinuxSchema makes the test read settings that exist only on Linux, on every system.
func useLinuxSchema(t *testing.T) {
	t.Helper()
	t.Cleanup(config.SetSchemaOSForTest("linux"))
}

// judgeMemberUse judges lines, added to memberUseAddresses, with every
// registration of the build. The caller MUST have called useLinuxSchema.
func judgeMemberUse(t *testing.T, lines string) error {
	t.Helper()
	schema, err := config.YANGSchema()
	require.NoError(t, err)
	tree, err := config.NewSetParser(schema).Parse(memberUseAddresses + lines)
	require.NoError(t, err, "parse %s", lines)
	registry, err := ni.NewRegistry([]ni.Instance{{Name: "red", TableID: 1001, Interfaces: []string{"eth0"}}})
	require.NoError(t, err)
	return ni.ValidateInterfaceUses(registry, tree.ToPluginMap(), []string{"ethernet"})
}

// VALIDATES: AC-17: with the real registrations of the whole build, each feature
// of the default instance refuses a member of a named one, and names the
// setting, the member, the instance and the fix. The same setting on an
// interface of the default instance is accepted. Every registered feature and
// kind of value has a case, so a new registration with no case turns this red.
// PREVENTS: a registration whose reader does not see the config an operator
// writes, which the walk over the schema cannot tell.
//
// MUTATION: remove any registration, and its case is accepted. Let the Values of
// one answer nothing, and its case is accepted. Remove a case, and "has no case"
// names its feature.
func TestMemberUseRefused(t *testing.T) {
	useLinuxSchema(t)
	const (
		name    = ni.InterfaceUseName
		pattern = ni.InterfaceUsePattern
		address = ni.InterfaceUseLocalAddress
	)
	type useKey struct {
		feature string
		kind    ni.InterfaceUseKind
	}
	cased := map[useKey]bool{}
	// setting is the path the refusal names. value is what the line writes after
	// it, and is empty when the path holds the interface.
	for _, tc := range []struct {
		feature        string
		kind           ni.InterfaceUseKind
		before         string
		setting, value string
	}{
		{feature: "BGP", kind: name, setting: "bgp peer edge connection bfd interface", value: "eth0"},
		{feature: "BGP", kind: address, setting: "bgp peer edge connection local ip", value: "192.0.2.1"},
		{feature: "BMP", kind: address, setting: "bgp bmp sender collector noc source-address", value: "192.0.2.1"},
		{feature: "IPsec", kind: name, setting: "vpn ipsec interface", value: "eth0"},
		{feature: "IPsec", kind: address, setting: "vpn ipsec site-to-site peer edge local-address", value: "192.0.2.1"},
		{feature: "IS-IS", kind: name, setting: "isis interfaces interface eth0"},
		{feature: "LDP", kind: name, setting: "ldp interfaces", value: "eth0"},
		{feature: "LDP", kind: address, setting: "ldp transport-address", value: "192.0.2.1"},
		{feature: "OSPF", kind: name, setting: "ospf interfaces interface eth0"},
		{feature: "RADIUS authentication", kind: address, setting: "system authentication radius server 203.0.113.10 source-address", value: "192.0.2.1"},
		{feature: "RADIUS for L2TP sessions", kind: address, setting: "l2tp auth radius server 203.0.113.10 source-address", value: "192.0.2.1"},
		{feature: "RPKI", kind: address, setting: "bgp rpki cache-server 203.0.113.1 source-address", value: "192.0.2.1"},
		{feature: "the NTP client", kind: address, before: "set environment ntp enabled true\n", setting: "environment ntp server t1 source-address", value: "192.0.2.1"},
		{feature: "syslog", kind: address, setting: "system log syslog host 203.0.113.60 source-address", value: "192.0.2.1"},
		{feature: "config archive uploads", kind: address, before: "set system archive offsite location https://backup.example.net/ze\n", setting: "system archive offsite source-address", value: "192.0.2.1"},
		{feature: "the system update check", kind: address, before: "set system update-check url https://updates.example.net/ze.json\n", setting: "system update-check source-address", value: "192.0.2.1"},
		{feature: "an outbound connection to the MCP OAuth authorization server", kind: address, before: "set environment mcp auth-mode oauth\nset environment mcp oauth authorization-server https://as.example.net\n", setting: "environment mcp oauth source-address", value: "192.0.2.1"},
		{feature: "a URL-sourced policy address group", kind: address, before: "set policy address-group feed url https://lists.example.net/drop.txt\n", setting: "policy address-group feed source-address", value: "192.0.2.1"},
		{feature: "RSVP-TE", kind: name, setting: "rsvp-te interface eth0"},
		{feature: "RSVP-TE", kind: address, setting: "rsvp-te router-id", value: "192.0.2.1"},
		{feature: "TACACS+", kind: address, setting: "system authentication tacacs server 203.0.113.20 source-address", value: "192.0.2.1"},
		{feature: "VRRP", kind: name, setting: "interface ethernet eth0 unit 0 ipv4 vrrp group web"},
		{feature: "a BFD session with no network-instance, or with network-instance default,", kind: name, setting: "bfd single-hop-session 203.0.113.1 interface eth0"},
		{feature: "a BFD session with no network-instance, or with network-instance default,", kind: address, setting: "bfd single-hop-session 203.0.113.1 interface eth2 local", value: "192.0.2.1"},
		{feature: "a BGP health check", kind: name, setting: "bgp healthcheck probe web ip-setup interface", value: "eth0"},
		{feature: "a DHCP client", kind: name, setting: "interface ethernet eth0 unit 0 ipv4 dhcp enabled", value: "true"},
		{feature: "a firewall flowtable", kind: name, setting: "firewall table edge flowtable fast device", value: "eth0"},
		{
			feature: "a link-local connection to a plugin hub", kind: name,
			setting: "bus hub client north address", value: "fe80::1%eth0",
		},
		{
			feature: "a link-local connection to a registry mirror", kind: name,
			setting: "container registry docker.io mirror address", value: "fe80::1%eth0",
		},
		{
			feature: "a link-local connection to an NTP server", kind: name, before: "set environment ntp enabled true\n",
			setting: "environment ntp server a address", value: "fe80::1%eth0",
		},
		{
			feature: "a link-local connection to an RPKI cache", kind: name,
			setting: "bgp rpki cache-server fe80::1%eth0", value: "trusted-network true",
		},
		{
			feature: "a link-local connection to the Flowtriq API", kind: name, before: "set ddos flowtriq enabled true\n",
			setting: "ddos flowtriq api-base", value: `"https://[fe80::1%25eth0]/api/v1"`,
		},
		{
			feature: "a link-local connection to the authorization server of MCP", kind: name, before: "set environment mcp auth-mode oauth\n",
			setting: "environment mcp oauth authorization-server", value: `"https://[fe80::1%25eth0]/issuer"`,
		},
		{
			feature: "a link-local connection to the server of a system URL", kind: name,
			before:  "set system peeringdb source-address auto\n",
			setting: "system peeringdb url", value: `"https://[fe80::1%25eth0]"`,
		},
		{
			feature: "a link-local connection to the server of an address group list", kind: name,
			setting: "policy address-group feed url", value: `"http://[fe80::1%25eth0]/list"`,
		},
		{
			feature: "a link-local connection to the syslog server", kind: name,
			setting: "system log syslog host fe80::1%eth0", value: "source-address auto",
		},
		{
			feature: "a link-local next hop of a static route", kind: name,
			setting: "static table default route 2001:db8::/32 next hop fe80::1%eth0",
		},
		{feature: "a routing rule", kind: name, setting: "routing rule lab input-interface", value: "eth0"},
		{feature: "a static route", kind: name, setting: "static table default route 10.0.0.0/8 next interface eth0"},
		{
			feature: "a tproxy listener", kind: address,
			setting: "firewall table edge chain prerouting term t1 then tproxy to-address", value: "192.0.2.1",
		},
		{feature: "the DHCP server", kind: name, before: "set service dhcp-server enabled true\n", setting: "service dhcp-server listen-interface", value: "eth0"},
		{
			feature: "the DHCP server", kind: address, before: "set service dhcp-server enabled true\n",
			setting: "service dhcp-server shared-network lan subnet 192.0.2.0/24 server-identifier", value: "192.0.2.1",
		},
		{
			feature: "the DNS name servers of the router", kind: address,
			setting: "system name-server 192.0.2.53 source-address", value: "192.0.2.1",
		},
		{
			feature: "the DNS resolver", kind: address, before: "set service dns-resolver enabled true\n",
			setting: "service dns-resolver forward server 198.51.100.53 source-address", value: "192.0.2.1",
		},
		{
			feature: "the DNS resolver", kind: name, before: "set service dns-resolver enabled true\n",
			setting: "service dns-resolver forward dns-source received-interface", value: "eth0",
		},
		{feature: "the DNS server list of an L2TP pool", kind: name, setting: "l2tp pool ipv4 dns-source received-interface", value: "eth0"},
		{
			feature: "the DNS server list of a router advertisement", kind: name,
			setting: "interface ethernet eth2 unit 0 ipv6 router-advertisement rdnss dns-source received-interface", value: "eth0",
		},
		{feature: "the DNS server list of the router", kind: name, setting: "system dns-source received-interface", value: "eth0"},
		{feature: "the Flowtriq reporter", kind: address, before: "set ddos flowtriq enabled true\nset ddos flowtriq api-base https://flowtriq.example.net/api/v1\n", setting: "ddos flowtriq source-address", value: "192.0.2.1"},
		{feature: "the IRR check of source addresses", kind: name, setting: "firewall irr interface eth0"},
		{feature: "the IRR client", kind: address, before: "set system irr server whois.example.test\n", setting: "system irr source-address", value: "192.0.2.1"},
		{feature: "the PeeringDB client", kind: address, before: "set system peeringdb url https://peeringdb.example.test\n", setting: "system peeringdb source-address", value: "192.0.2.1"},
		{feature: "the PPPoE access server", kind: name, setting: "pppoe interface eth0"},
		{feature: "the RIR delegation-source client", kind: address, before: "set system rir delegation-source ripencc url https://mirror.example.net/ripe\n", setting: "system rir delegation-source ripencc source-address", value: "192.0.2.1"},
		{feature: "the TFTP server", kind: name, before: "set service tftp-server enabled true\n", setting: "service tftp-server listen-interface", value: "eth0"},
		{feature: "the connection to a plugin hub", kind: address, setting: "bus hub client north source-address", value: "192.0.2.1"},
		{feature: "the container image registry client", kind: address, setting: "container registry docker.io source-address", value: "192.0.2.1"},
		{
			feature: "the container image registry mirror client", kind: address,
			before:  "set container registry docker.io source-address auto\nset container registry docker.io mirror address 203.0.113.10\n",
			setting: "container registry docker.io mirror source-address", value: "192.0.2.1",
		},
		{feature: "the export to a flow collector", kind: address, setting: "flow-export collector lab source-address", value: "192.0.2.1"},
		{feature: "the image server", kind: name, before: "set service image-server enabled true\n", setting: "service image-server listen-interface", value: "eth0"},
		{feature: "the local address of a tunnel", kind: address, setting: "interface tunnel t0 encapsulation gre local ip", value: "192.0.2.1"},
		{feature: "the parent device of an XFRM interface", kind: name, setting: "interface xfrm x0 dev", value: "eth0"},
		{feature: "the published port of a container", kind: address, setting: "container instance shop port web public-address", value: "192.0.2.1"},
		{feature: "the router address OSPF advertises", kind: address, setting: "ospf router-address", value: "192.0.2.1"},
		{feature: "the underlay interface of a tunnel", kind: name, setting: "interface tunnel t0 encapsulation gre local interface", value: "eth0"},
	} {
		cased[useKey{tc.feature, tc.kind}] = true
		line := strings.TrimSpace("set " + tc.setting + " " + tc.value)
		t.Run(tc.setting, func(t *testing.T) {
			err := judgeMemberUse(t, tc.before+line)
			refusal, ok := errors.AsType[*opererr.Error](err)
			require.True(t, ok, "want an operator refusal, got %v", err)
			assert.True(t, strings.HasPrefix(refusal.Problem(), tc.setting+": "), "problem %q", refusal.Problem())
			assert.Contains(t, refusal.Problem(), `interface "eth0"`)
			assert.True(t, strings.HasSuffix(refusal.Problem(), " to network instance red"), "problem %q", refusal.Problem())
			assert.Equal(t, tc.feature+" works in the default network instance only", refusal.Why())
			assert.Equal(t, "delete network instance red interface eth0", refusal.Fix())

			outside := strings.NewReplacer("eth0", "eth2", "192.0.2.1", "198.51.100.1").Replace(line)
			require.NoError(t, judgeMemberUse(t, tc.before+outside), "eth2 is in the default instance")
		})
	}
	for _, use := range ni.InterfaceUses() {
		assert.True(t, cased[useKey{use.Feature, use.Kind}], "%s, kind %d, has no case: add one", use.Feature, use.Kind)
	}
}

// VALIDATES: AC-17: a setting that works on a member of a named instance is
// accepted there: a policy route, which joins the instance, and what acts on the
// device or on its link state, below the instance.
// PREVENTS: a member that loses its traffic control, its sampling or its
// hardware settings because a registration covers too much.
//
// MUTATION: register one of these paths with ni.RegisterInterfaceUse, and its
// row is refused.
func TestMemberUseAccepted(t *testing.T) {
	useLinuxSchema(t)
	for _, line := range []string{
		"set policy route web interface eth0",
		"set policy statement edge rule one when interface eth0",
		"set interface ethernet eth0 unit 0 mirror ingress eth2",
		"set interface ethernet eth2 unit 0 mirror egress eth0",
		"set interface ethernet eth2 unit 0 ipv4 vrrp group web track interface eth0",
		"set interface pppoe-client wan source-interface eth0",
		"set traffic control interface eth0",
		"set traffic usage interfaces interface eth0",
		"set flow-export sampling interface eth0",
		"set system tuning ethtool eth0",
		"set system tuning irq-affinity eth0",
	} {
		t.Run(line, func(t *testing.T) {
			require.NoError(t, judgeMemberUse(t, line))
		})
	}
}

// VALIDATES: AC-17 for a listen address: the load of a config refuses a real
// service that listens on an address only a member of a named instance holds.
// The same config with the wildcard address loads.
// PREVENTS: a management service that starts where nobody reaches it. No feature
// registers its listen address, so TestMemberUseRefused cannot hold this case.
//
// MUTATION: remove the registration of refuseListenerAddresses, and the first load
// is not refused for the address. Return an error at the end of
// validateNetworkInstanceTree, and the second load is refused.
func TestMemberListenAddressRefused(t *testing.T) {
	t.Cleanup(config.SetSchemaOSForTest("linux"))
	load := func(address string) error {
		_, err := config.LoadConfig(`interface {
	backend kernel;
	dummy d0 { unit 0 { ipv4 { address [ 192.0.2.1/24 ]; } } }
}
environment { ssh { enabled true; server main { ip `+address+`; port 2222; } } }
network { instance red { table 1001; interface [ d0 ]; } }
`, "test.conf", nil)
		return err
	}
	const refused = `address 192.0.2.1 is only on interface "d0", which belongs to network instance red`
	require.ErrorContains(t, load("192.0.2.1"), refused)
	require.NoError(t, load("0.0.0.0"), "the wildcard address answers in the default instance")
}

// TestInterfaceUseLiftedForFirewallRules proves that firewall term
// input-interface and output-interface matches accept interfaces enslaved to
// named network instances (by name, wildcard, and policy interface-group),
// while firewall flowtables and tproxy listeners on enslaved interfaces remain
// refused.
func TestInterfaceUseLiftedForFirewallRules(t *testing.T) {
	useLinuxSchema(t)
	for _, tc := range []struct {
		name, line string
	}{
		{"input-interface exact", "set firewall table edge chain forward term t1 when input-interface eth0"},
		{"input-interface wildcard", `set firewall table edge chain forward term t1 when input-interface "eth0*"`},
		{"output-interface exact", "set firewall table edge chain postrouting term t1 when output-interface eth0"},
		{"output-interface wildcard", `set firewall table edge chain postrouting term t1 when output-interface "eth0*"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			require.NoError(t, judgeMemberUse(t, tc.line))
		})
	}
}
