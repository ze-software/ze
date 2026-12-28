// Design: docs/architecture/cli/command-namespacing.md -- settings that name an interface, a local address or a zone
// Related: source_access_schema_test.go -- the probe module and the address types
// Related: interface_use_refusal_test.go -- what each registration refuses

package infra_test

import (
	"path"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/config/yang/model"
	_ "github.com/ze-software/ze/internal/component/plugin/all" // Link all compiled-in schemas and registrations.
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/test/yangtest"
)

// referenceNamesInterface says of each `ze:reference` source whether its values
// name an interface. A source that is not here turns the walk red, so a new one
// is classified before a leaf can use it unseen.
var referenceNamesInterface = map[string]bool{
	"configured-interface":    true,
	"policy-interface-group":  true,
	"pppoe-client-delegation": true,
	"authz-profile":           false,
	"bfd-profile":             false,
	"network-instance":        false,
	"pki-ca":                  false,
	"pki-certificate":         false,
	"policy-address-group":    false,
	"policy-as-path-length":   false,
	"policy-as-path-list":     false,
	"policy-asn-set":          false,
	"policy-community-match":  false,
	"policy-filter":           false,
	"policy-mac-group":        false,
	"policy-mark-group":       false,
	"policy-port-group":       false,
	"policy-prefix-list":      false,
	"policy-reject-asn":       false,
	"routing-table":           false,
}

// addressTypeNames are the types of ze-types whose values are one address.
var addressTypeNames = []string{
	"ip-address", "ipv4-address", "ipv6-address", "ip-with-zone", "scoped-route-address",
}

// interfaceWords are the last words of the names of the leaves that hold an
// interface, a device, an address or a server as plain text.
var interfaceWords = []string{
	"interface", "interfaces", "device", "dev", "bind", "unnumbered", "member",
	"address", "ip", "gateway", "hop", "router", "point",
	"source", "destination", "remote", "local", "server", "host", "hostname",
	"url", "uri", "base", "location", "peer", "endpoint", "target",
}

// interfaceUseExceptions holds each leaf that can name an interface or an
// address and that no feature registers, with its reason. '*' is one path
// segment and a last '...' is everything below. An entry that matches no such
// leaf turns the test red, so the table cannot keep a leaf that is gone.
var interfaceUseExceptions = []struct{ leaf, reason string }{
	// Text in a message, or the content of a route: no socket and no device.
	{"bgp/router-id", "an identifier in the OPEN message"},
	{"bgp/*/session/router-id", "an identifier in the OPEN message"},
	{"bgp/*/*/session/router-id", "an identifier in the OPEN message"},
	{"bgp/*/session/cluster-id", "an identifier in CLUSTER_LIST"},
	{"bgp/*/*/session/cluster-id", "an identifier in CLUSTER_LIST"},
	{"network/instance/bgp/router-id", "an identifier in the OPEN message"},
	{"network/instance/bgp/*/session/router-id", "an identifier in the OPEN message"},
	{"network/instance/bgp/*/*/session/router-id", "an identifier in the OPEN message"},
	{"network/instance/bgp/*/session/cluster-id", "an identifier in CLUSTER_LIST"},
	{"network/instance/bgp/*/*/session/cluster-id", "an identifier in CLUSTER_LIST"},
	{"policy/loop-detection/cluster-id", "an identifier compared with CLUSTER_LIST"},
	{"bgp/update/...", "the content of a route Ze announces"},
	{"bgp/*/update/...", "the content of a route Ze announces"},
	{"bgp/*/*/update/...", "the content of a route Ze announces"},
	{"network/instance/bgp/update/...", "the content of a route Ze announces"},
	{"network/instance/bgp/*/update/...", "the content of a route Ze announces"},
	{"network/instance/bgp/*/*/update/...", "the content of a route Ze announces"},
	{"bgp/*/session/capability/hostname/host", "a name in the OPEN message"},
	{"bgp/*/*/session/capability/hostname/host", "a name in the OPEN message"},
	{"network/instance/bgp/*/session/capability/hostname/host", "a name in the OPEN message"},
	{"network/instance/bgp/*/*/session/capability/hostname/host", "a name in the OPEN message"},
	{"bgp/ls-export/domain/source", "the name of the protocol that publishes the topology"},
	{"policy/statement/rule/set/next-hop", "an attribute a route takes"},
	{"policy/statement/rule/when/interface", "compared with the interface of a route"},
	{"redistribute/destination/import/source", "the name of a protocol"},
	{"network/instance/redistribute/destination/import/source", "the name of a protocol"},
	{"flow-export/collector/agent-address", "an identifier in the datagram"},
	{"ospf/router-id", "an identifier in the OSPF header"},
	{"network/instance/ospf/router-id", "an identifier in the OSPF header"},
	{"ospf/areas/area/virtual-link/remote-router-id", "an identifier of another router"},
	{"network/instance/ospf/areas/area/virtual-link/remote-router-id", "an identifier of another router"},
	{"ospf/address-family/*/areas/area/virtual-link/remote-router-id", "an identifier of another router"},
	{"network/instance/ospf/address-family/*/areas/area/virtual-link/remote-router-id", "an identifier of another router"},
	{"ospf/interfaces/interface/traffic-engineering/inter-as/remote-asbr-ipv4", "the address of another router, in an LSA"},
	{"network/instance/ospf/interfaces/interface/traffic-engineering/inter-as/remote-asbr-ipv4", "the address of another router, in an LSA"},
	{"ospf/interfaces/interface/traffic-engineering/inter-as/remote-asbr-ipv6", "the address of another router, in an LSA"},
	{"network/instance/ospf/interfaces/interface/traffic-engineering/inter-as/remote-asbr-ipv6", "the address of another router, in an LSA"},
	{"network/instance/ospf/router-address", "refused in a named instance by the OSPF config verifier (default-instance only)"},
	{"ldp/lsr-id", "an identifier in the LDP header"},
	{"rsvp-te/interface/address", "the prefix of the link of a registered interface"},
	{"rsvp-te/tunnel/explicit-route/address", "a hop in the EXPLICIT_ROUTE object"},
	{"rsvp-te/bypass/explicit-route/address", "a hop in the EXPLICIT_ROUTE object"},
	{"isis/hostname", "a name in the LSP"},
	{"network/instance/isis/hostname", "a name in the LSP"},
	{"vpn/ipsec/site-to-site/peer/authentication/certificate-url", "a URL the peer fetches"},
	{"service/as112/hostname", "the content of a DNS answer"},
	{"service/as112/location", "the content of a DNS answer"},
	{"service/geodns/nameserver", "the content of a DNS answer"},
	{"service/geodns/host-set/host/address", "the content of a DNS answer"},
	{"service/geodns/host-set/host/srv/target", "the content of a DNS answer"},
	{"service/dhcp-server/pxe/tftp-server", "a value the DHCP server gives a client"},
	{"service/dhcp-server/pxe/boot-script-url", "a value the DHCP server gives a client"},
	{"service/dhcp-server/shared-network/subnet/default-router", "a value the DHCP server gives a client"},
	{"service/dhcp-server/shared-network/subnet/dns-server", "a value the DHCP server gives a client"},
	{"service/dhcp-server/shared-network/subnet/static-mapping/ip-address", "a value the DHCP server gives a client"},
	{"service/dhcp-server/shared-network/subnet/static-mapping/mac-address", "the hardware address of a client"},
	{"l2tp/pool/ipv4/*", "a value the access server gives a subscriber"},
	{"l2tp/pool/named-pool/*", "a value the access server gives a subscriber"},
	{"interface/*/unit/ipv4/dhcp/hostname", "a name in a DHCP message, whose client is registered"},
	{"interface/*/*/unit/ipv4/dhcp/hostname", "a name in a DHCP message, whose client is registered"},
	{"interface/*/unit/ipv6/router-advertisement/rdnss/server", "a value the router advertisement gives a host"},
	{"interface/*/*/unit/ipv6/router-advertisement/rdnss/server", "a value the router advertisement gives a host"},
	{"system/host", "the name of the router"},
	{"container/instance/hostname", "the name of the container"},

	// The address of another machine, in a form that holds no zone, so it names
	// no interface. The routes of the default instance reach it.
	{"bgp/epe/peer/address", "a peer that its BGP session reaches"},
	{"mrt/routes/geo/peer/address", "a peer that its BGP session reaches"},
	{"bgp/bmp/sender/collector/address", "a remote address with no zone"},
	{"flow-export/collector/address", "a remote address with no zone"},
	{"service/dns-resolver/forward/server/ip", "a remote address with no zone"},
	{"system/name-server/address", "a remote address with no zone"},
	{"system/authentication/radius/server/address", "a remote address with no zone"},
	{"system/authentication/tacacs/server/address", "a remote address with no zone"},
	{"system/irr/server", "a remote address with no zone"},
	{"container/instance/name-server", "a remote address with no zone"},
	{"environment/mtu/reference-address", "a remote address with no zone"},
	{"interface/wireguard/peer/endpoint/ip", "a remote address with no zone"},
	{"interface/tunnel/encapsulation/*/remote/ip", "a remote address with no zone"},
	{"l2tp/remote/address", "a remote address with no zone"},
	{"l2tp/relay/remote", "the name of an L2TP remote"},
	{"l2tp/relay-realm/remote", "the name of an L2TP remote"},
	{"l2tp/auth/radius/server/address", "an IPv4 address"},
	{"rsvp-te/tunnel/destination", "an IPv4 address"},
	{"rsvp-te/bypass/merge-point", "an IPv4 address"},
	{"vpn/ipsec/site-to-site/peer/remote-address", "an IPv4 address or a host name"},
	{"policy/route/rule/then/next-hop", "an IPv4 address"},
	{"bfd/*/peer", "a remote address, whose zone the parser refuses"},
	{"ospf/interfaces/interface/nbma-neighbor/address", "a neighbor on a registered interface"},
	{"network/instance/ospf/interfaces/interface/nbma-neighbor/address", "a neighbor on a registered interface"},
	{"ospf/address-family/*/interfaces/interface/nbma-neighbor/router-id", "a neighbor on a registered interface"},
	{"network/instance/ospf/address-family/*/interfaces/interface/nbma-neighbor/router-id", "a neighbor on a registered interface"},
	{"ospf/address-family/*/interfaces/interface/nbma-neighbor/link-local", "a neighbor on a registered interface"},
	{"network/instance/ospf/address-family/*/interfaces/interface/nbma-neighbor/link-local", "a neighbor on a registered interface"},

	// The setting belongs to the interface, so it follows it into its instance,
	// or acts on the device below the instance.
	{"network/instance/interface", "the membership itself"},
	{"firewall/table/chain/term/when/input-interface", "firewall term interface matches support both default and named network instances"},
	{"firewall/table/chain/term/when/output-interface", "firewall term interface matches support both default and named network instances"},
	{"interface/wireguard/source-address", "accepted under backend vpp only, where Ze refuses every named instance"},
	{"policy/interface-group/interface", "each registered use expands the group it names"},
	{"policy/route/interface", "the rule of a member goes to the tables of its instance"},
	{"interface/*/unit/*/address", "the address of the interface itself"},
	{"interface/*/*/unit/*/address", "the address of the interface itself"},
	{"interface/*/unit/*/vrrp/group/virtual-address", "an address of the interface of a registered group"},
	{"interface/*/unit/*/vrrp/group/track/interface/name", "reads the link state, which every instance shows"},
	{"interface/*/unit/ipv4/unnumbered", "the interface component compares the two instances"},
	{"interface/*/*/unit/ipv4/unnumbered", "the interface component compares the two instances"},
	{"interface/*/unit/ipv4/unnumbered-source", "an address of the interface that unnumbered names"},
	{"interface/*/*/unit/ipv4/unnumbered-source", "an address of the interface that unnumbered names"},
	{"interface/*/unit/ipv6/delegated-prefix/source", "the interface component compares the two instances"},
	{"interface/*/*/unit/ipv6/delegated-prefix/source", "the interface component compares the two instances"},
	{"interface/*/unit/ipv6/delegated-prefix/interface-identifier", "the last bits of an address of the interface itself"},
	{"interface/*/*/unit/ipv6/delegated-prefix/interface-identifier", "the last bits of an address of the interface itself"},
	{"interface/*/unit/mirror/ingress", "copies frames between devices, below the instance"},
	{"interface/*/*/unit/mirror/ingress", "copies frames between devices, below the instance"},
	{"interface/*/unit/mirror/egress", "copies frames between devices, below the instance"},
	{"interface/*/*/unit/mirror/egress", "copies frames between devices, below the instance"},
	{"interface/veth/peer", "the other end of the pair Ze makes"},
	{"interface/bridge/member", "the interface component refuses a port that is a member"},
	{"interface/bond/member", "the interface component refuses a port that is a member"},
	{"interface/bond/primary", "one of the ports of the bond"},
	{"interface/pppoe-client/source-interface", "PPPoE frames, below the instance"},
	{"flow-export/sampling/interface/name", "samples frames of the device, below the instance"},
	{"traffic/control/interface/name", "queues frames of the device, below the instance"},
	{"traffic/usage/interfaces/interface/name", "counts frames of the device, below the instance"},
	{"vpp/dpdk/interface/name", "a network card VPP takes from Linux"},
	{"vpp/dpdk/interface/pci-address", "a bus address"},
	{"system/tuning/irq-affinity/interface", "a hardware setting of the device"},
	{"system/tuning/ethtool/interface", "a hardware setting of the device"},
	{"bgp/healthcheck/probe/ip-setup/ip", "put on the registered interface of the probe"},
	{"container/instance/network/address", "an address in the namespace of the container"},
	{"container/network/gateway", "an address of the bridge Ze makes"},

	// No interface and no address.
	{"system/console/device/name", "a serial port"},
	{"container/instance/device/name", "a device file"},
	{"container/instance/tmpfs/destination", "a directory"},
	{"container/instance/volume/destination", "a directory"},
	{"pki/local-ca/location", "a directory"},
	{"fib/p4/target", "Ze opens no connection to it"},
}

// interfaceLeaves is what one walk of a linked schema finds.
type interfaceLeaves struct {
	all       map[string]bool // every config leaf
	named     []string        // the leaves that can name an interface or an address
	listeners []string        // the address of each ze:listener list
	unknown   []string        // each ze:reference source nobody classified, with its leaf
}

// findInterfaceLeaves walks every config module of resolved.
func findInterfaceLeaves(resolved *yang.Resolved) *interfaceLeaves {
	found := &interfaceLeaves{all: map[string]bool{}}
	for _, name := range resolved.ConfModuleNames() {
		found.walk(resolved.ModuleRoot(name), "")
	}
	for _, leaves := range []*[]string{&found.named, &found.listeners, &found.unknown} {
		slices.Sort(*leaves)
		*leaves = slices.Compact(*leaves)
	}
	return found
}

// walk is bounded by the finite linked schema tree.
func (f *interfaceLeaves) walk(parent yang.Cursor, prefix string) {
	for child := range parent.DataChildren() {
		node := child.Node()
		if node.ReadOnly() {
			continue
		}
		leaf := config.AppendPath(prefix, node.Name)
		if !node.IsLeaf() && !node.IsLeafList() {
			f.walk(child, leaf)
			continue
		}
		f.all[leaf] = true
		if listener := parent.Node(); node.Name == "ip" && listener != nil && listener.HasExtension(listenerExtensionName) {
			f.listeners = append(f.listeners, leaf)
			continue
		}
		if f.canNameInterface(parent.Node(), node, leaf) {
			f.named = append(f.named, leaf)
		}
	}
}

// canNameInterface judges one leaf. The first rule reads the schema: the source
// of a ze:reference, then the address types. It cannot see a leaf that is plain
// text, such as `type string` for a server that is an address or a host name.
// The second rule finds those by the last word of their name, and the key of a
// list of interfaces or devices by the name of the list.
//
// Neither rule sees text under a free name. These hold an address or a device
// today: `to` of the firewall snat and dnat actions, which rewrites a packet;
// `image` of a container, whose registry host takes no zone in its reference;
// and a sysctl name such as net.ipv4.conf.eth0.forwarding.
func (f *interfaceLeaves) canNameInterface(parent, node *model.Node, leaf string) bool {
	named := false
	for _, source := range yang.ReferenceSources(node) {
		isInterface, classified := referenceNamesInterface[source]
		if !classified {
			f.unknown = append(f.unknown, source+" of "+leaf)
		}
		named = named || isInterface
	}
	if named {
		return true
	}
	if derivesFromAddressMember(node.Type) { // compared with the address of a packet or a prefix
		return false
	}
	if derivesFromZeType(node.Type, addressTypeNames...) {
		return true
	}
	if !holdsText(node.Type) || derivesFromZeType(node.Type, "mac-address") {
		return false
	}
	if node.Name == "name" && parent != nil && parent.IsList() {
		return slices.Contains([]string{"interface", "device"}, lastWord(parent.Name))
	}
	return strings.HasSuffix(node.Name, "router-id") || node.Name == "lsr-id" ||
		slices.Contains(interfaceWords, lastWord(node.Name))
}

// lastWord answers the text after the last '-' of name.
func lastWord(name string) string {
	return name[strings.LastIndexByte(name, '-')+1:]
}

// derivesFromZeType reports whether typ, or a branch of its union, is one of the
// ze-types typedefs names.
func derivesFromZeType(typ *model.Type, names ...string) bool {
	if typ == nil {
		return false
	}
	for i := range typ.TypedefChain {
		name := typ.TypedefChain[i].Name
		if name.Module == "ze-types" && slices.Contains(names, name.Local) {
			return true
		}
	}
	return slices.ContainsFunc(typ.Union, func(branch *model.Type) bool { return derivesFromZeType(branch, names...) })
}

// holdsText reports whether typ, or a branch of its union, is a string.
func holdsText(typ *model.Type) bool {
	if typ == nil {
		return false
	}
	return typ.Kind == model.TypeString || slices.ContainsFunc(typ.Union, holdsText)
}

// exceptionMatches reports whether leaf is one the exception pattern names.
func exceptionMatches(t *testing.T, pattern, leaf string) bool {
	t.Helper()
	if above, isSubtree := strings.CutSuffix(pattern, "/..."); isSubtree {
		segments := config.SplitPath(leaf)
		depth := len(config.SplitPath(above))
		if len(segments) <= depth {
			return false
		}
		pattern, leaf = above, path.Join(segments[:depth]...)
	}
	matched, err := path.Match(pattern, leaf)
	require.NoError(t, err, "exception %s", pattern)
	return matched
}

// unregisteredLeaves answers the leaves of found that no registration covers.
func unregisteredLeaves(found *interfaceLeaves) []string {
	covered := map[string]bool{}
	for _, use := range ni.InterfaceUses() {
		for _, leaf := range use.SchemaPaths {
			covered[leaf] = true
		}
	}
	return slices.DeleteFunc(slices.Clone(found.named), func(leaf string) bool { return covered[leaf] })
}

// VALIDATES: AC-17, "no setting is forgotten": each config leaf that can name an
// interface, a device, an address or a server is registered with
// ni.RegisterInterfaceUse, or stands in interfaceUseExceptions with its reason.
// Each registered path is a leaf of the schema. The leaves come from the schema,
// so a leaf added tomorrow turns this red with no edit of the test, which the
// probe module proves for each rule.
// PREVENTS: a new feature that commits on an interface of a named instance and
// then does nothing there, or carries traffic from one instance to the other.
//
// MUTATION: remove "bgp/rpki/cache-server/address" from register_cache_zone.go,
// or any other registration, and its leaf is reported. Remove an entry of the
// exceptions, and its leaf is reported. Misspell a registered path, and "is not
// in the schema" names it. In canNameInterface remove the loop over the
// references, the test of addressTypeNames, the test of the list name or the
// last return, and the probe misses its leaf.
func TestInterfaceUsesCoverSchemaLeaves(t *testing.T) {
	resolved, err := yang.DefaultLoader()
	require.NoError(t, err)
	found := findInterfaceLeaves(resolved)

	// The control comes first: without the feature tags most modules are absent,
	// and a clean answer would prove nothing.
	for _, leaf := range []string{
		"bgp/peer/connection/local/ip",
		"bgp/rpki/cache-server/address",
		"environment/ntp/server/address",
		"firewall/table/flowtable/device",
		"interface/tunnel/encapsulation/gre/local/interface",
		"isis/interfaces/interface/name",
		"static/table/route/next/hop/address",
	} {
		require.Contains(t, found.named, leaf,
			"the walk did not find this leaf. Run the test with the feature tags: ./le test unit")
	}
	require.NotEmpty(t, found.listeners, "the walk found no listen address")
	assert.Empty(t, found.unknown, "classify these ze:reference sources in referenceNamesInterface")

	for _, use := range ni.InterfaceUses() {
		for _, leaf := range use.SchemaPaths {
			assert.True(t, found.all[leaf], "%s registers %s, which is not in the schema", use.Feature, leaf)
		}
	}

	matched := make([]bool, len(interfaceUseExceptions))
	for _, leaf := range unregisteredLeaves(found) {
		excused := false
		for i, exception := range interfaceUseExceptions {
			if exceptionMatches(t, exception.leaf, leaf) {
				matched[i], excused = true, true
			}
		}
		assert.True(t, excused, "%s can name an interface or an address, and nothing judges it for network instances: "+
			"call ni.RegisterInterfaceUse in the package that reads it, or give its reason in interfaceUseExceptions", leaf)
	}
	for i, exception := range interfaceUseExceptions {
		assert.NotEmpty(t, exception.reason, "%s has no reason", exception.leaf)
		assert.True(t, matched[i], "the exception %s matches no unregistered leaf: remove it", exception.leaf)
	}

	// A module nobody registered has each of its leaves reported, by each rule.
	probe := yangtest.CompilePluginModule(t, "ze-probe-interface-conf.yang", `module ze-probe-interface-conf {
		namespace "urn:ze:probe:interface:conf";
		prefix probeinterface;
		import ze-extensions { prefix ze; }
		import ze-types { prefix zt; }
		container probe-uses {
			leaf underlay { type zt:configured-interface; }
			leaf from { type zt:ip-address; }
			leaf exit-device { type string; }
			leaf comment { type string; }
			list interface {
				key "name";
				leaf name { type string; }
			}
			list server {
				key "name";
				ze:listener;
				leaf name { type string; }
				uses zt:listener;
			}
		}
	}`)
	probed, err := yang.LinkWithBusParticipants(append(yang.RegisteredCompiledModules(), probe), yang.BusParticipantTargets())
	require.NoError(t, err)
	withProbe := findInterfaceLeaves(probed)
	assert.Contains(t, withProbe.listeners, "probe-uses/server/ip")
	reported := slices.DeleteFunc(unregisteredLeaves(withProbe), func(leaf string) bool {
		return !strings.HasPrefix(leaf, "probe-uses/")
	})
	assert.Equal(t, []string{
		"probe-uses/exit-device", "probe-uses/from", "probe-uses/interface/name", "probe-uses/underlay",
	}, reported)
}
