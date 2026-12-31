// Design: docs/architecture/api/commands.md — per-command declarations: value kinds of `| limit` keys
// Related: registry_walk_test.go — the walk of the registered `| limit` keys this table must cover
//
// The `| limit` key census of AC-13 (spec-cli-command-rationalization-families,
// Design presentation, "The `| limit` key census"): one row per key, naming the
// handler that judged the key before the dispatcher did, with values that
// handler accepted and values it refused, each read from that handler's code
// before the change (the per-scope AC-13 reading tables of 2026-12-11). The
// kind the key declares today must accept every accepted value and refuse every
// refused one, so moving the judgment from the handler to the dispatcher widens
// nothing and narrows nothing. For selectors introduced with a kind, the
// row records the owning parser's contract from the start.
//
// nowRefused holds the exceptions AC-13 allows, each a value the handler took
// and answered with no rows or another question's answer, which the kind now
// refuses. A `name`-kind key whose owner now refuses a name it does not hold is
// NOT such a row: the kind accepts the unknown name (it is in accepts) and the
// owner refuses it at answer time, proved by the owner's own tests.
//
// widened holds the opposite exceptions AC-46 makes on purpose, each a value
// the handler refused that the kind now accepts, its row's comment saying why.
//
// Where the kind the code declares differs from the kind the spec census names,
// the row holds the code's kind in kind and the census's in censusKind: the
// handler accepted a set the census kind would not (AC-13 wins over an unread
// census row, spec "The `| limit` key census"). The test asserts the code's
// kind; the spec census owes the correction.

package registrywalk

import (
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/command"
)

// censusRow is one `| limit` key of the census.
type censusRow struct {
	command string
	// protocol is the protocol provider whose key the row is, "" for the
	// command's own key (spec-show-rib-14 D-5).
	protocol string
	key      string
	// kind is the value kind the code declares for the key.
	kind string
	// censusKind is the kind the spec census names when it differs from kind,
	// "" when they agree.
	censusKind string
	// handler names the original judge or the parser of a new key.
	handler string
	// accepts are values the handler accepted and the kind accepts.
	accepts []string
	// canonical maps an accepted value to the canonical spelling the kind
	// answers for it, where the reading tables state one.
	canonical map[string]string
	// refuses are values the handler refused and the kind refuses.
	refuses []string
	// nowRefused are the AC-13 exceptions: values the handler accepted that the
	// kind now refuses, each a silent wrong answer this spec fixes or a
	// narrowing the reading tables mark.
	nowRefused []string
	// widened are values the old handler refused and the kind now accepts on
	// purpose, under AC-46 of spec-cli-command-rationalization-families;
	// the row's comment gives the reason.
	widened []string
	// enumerated, when set, replaces literal accepted values by the values the
	// kind's own enumeration answers, for a kind whose values include run-time
	// state of the host (the link types of the interfaces present).
	enumerated bool
}

// nameOverlong is one byte over the bound of the name kind (255 bytes).
var nameOverlong = strings.Repeat("n", 256)

// nameNarrowing is what the name kind refuses of a value a handler that took
// any text accepted: a second word (reachable only quoted), a control
// character, and a value over 255 bytes. None names anything an owner holds.
var nameNarrowing = []string{"two words", "ctl\x01char", nameOverlong}

// ospfAddressFamilyRow is the row of one OSPF command whose `address-family`
// key selects the running OSPFv3 instances.
func ospfAddressFamilyRow(path, handler string) censusRow {
	return censusRow{
		command: path, key: "address-family", kind: "ospf-address-family", handler: handler,
		accepts:   []string{"ipv6-unicast", "ipv6-multicast", "ipv4-unicast", "ipv4-multicast", "IPV6-UNICAST"},
		canonical: map[string]string{"IPV6-UNICAST": "ipv6-unicast"},
		refuses:   []string{"", "ipv6", "bogus"},
	}
}

// ospfRouterIDRow checks the same four-octet identifier on both versions.
func ospfRouterIDRow(path string) censusRow {
	return censusRow{
		command: path, key: "router-id", kind: "ospf-router-id",
		handler: "plugins/ospf parseOSPFRowLimits",
		accepts: []string{"192.0.2.1", "10.0.0.255"},
		refuses: []string{"", "192.0.2", "192.0.2.256", "192.0.2.1/32", "2001:db8::1"},
	}
}

// igpInterfaceRow checks the name syntax. The plugin checks membership
// against its configured interfaces after the dispatcher accepts the name.
func igpInterfaceRow(path, key, handler string) censusRow {
	return censusRow{
		command: path, key: key, kind: command.ValueKindName, handler: handler,
		accepts: []string{"Eth0", "eth0.100", "nosuch"},
		refuses: []string{"", "two words", "ctl\x01char", nameOverlong},
	}
}

// nameRow is the row of a `name`-kind key whose handler took any non-empty
// text: the kind accepts the given names and an unknown one, refuses the
// empty value the pipe partition refused before, and narrows nameNarrowing.
func nameRow(path, key, handler string, names ...string) censusRow {
	return censusRow{
		command: path, key: key, kind: command.ValueKindName, handler: handler,
		accepts:    append(slices.Clone(names), "nosuch"),
		refuses:    []string{""},
		nowRefused: nameNarrowing,
	}
}

// l2tpIDRow is the row of an L2TP command whose `id` key takes a non-zero
// 16-bit tunnel or session ID.
func l2tpIDRow(path, handler string) censusRow {
	return censusRow{
		command: path, key: "id", kind: "l2tp-id", censusKind: command.ValueKindUnsignedID, handler: handler,
		accepts: []string{"1", "65535", "007"},
		refuses: []string{"", "0", "65536", "abc", "-1", "+1"},
	}
}

// pluginNameRow is the row of a `plugin` key judged by the plugin-name form;
// a well-formed name no running process holds is the owner's to refuse.
func pluginNameRow(path, handler string) censusRow {
	return censusRow{
		command: path, key: "plugin", kind: "plugin-name", handler: handler,
		refuses: []string{""},
	}
}

// censusTable is the `| limit` key census, one row per key.
func censusTable() []censusRow {
	peerSelectorAccepts := []string{"192.0.2.1", "2001:DB8::1", "192.0.2.1:179", "edge1"}
	peerSelectorCanonical := map[string]string{"2001:DB8::1": "2001:db8::1", "192.0.2.1:179": "192.0.2.1"}
	// A selector naming more than one peer, or none by name or address, which
	// the IRR and route-server handlers matched against no peer and answered
	// with no rows.
	peerSelectorNowRefused := []string{"*", "!192.0.2.1", "!edge1", "192.0.2.1,192.0.2.2", "as65001", "192.0.2.*", "!*"}

	return []censusRow{
		// BGP: show bgp peer (bgp/plugins/cmd/peer).
		{
			command: "show bgp peer", key: "family", kind: "address-family",
			handler:   "bgp/plugins/cmd/peer summary.go parseLimitFamilies + validateFamilyArg",
			accepts:   []string{"ipv4/unicast", "IPv4/Unicast", "ipv6/unicast"},
			canonical: map[string]string{"IPv4/Unicast": "ipv4/unicast"},
			refuses:   []string{"", strings.Repeat("a", 33), "ipv4;rm -rf /", "ipv4 unicast", "ipv4\n", "ipv4", "l2vpn", "foo/bar"},
		},
		{
			// A name such as as65001 remains literal, including in an exclusion.
			command: "show bgp peer", key: "name", kind: "peer-name",
			handler: "bgp/plugins/cmd/peer peer.go peerLimitSelectors (selector.ParsePeerName)",
			accepts: []string{"edge1", "!edge1", "as65001", "!as65001"},
			refuses: []string{
				"*", "192.0.2.1", "!192.0.2.1", "192.0.2.*", "192.0.2.1,192.0.2.2",
				"!*", "!", "192.0.2.1,,192.0.2.2", "192.0.2.1,edge1", "!192.0.2.1,192.0.2.2",
				"two words", "!two words", "ctl\x01char", "192.0.2.0/24", "!192.0.2.0/24",
			},
		},
		{
			command: "show bgp peer", key: "ip", kind: "peer-ip",
			handler: "bgp/plugins/cmd/peer peer.go peerLimitSelectors (selector.ParsePeerIP)",
			accepts: []string{
				"192.0.2.1", " 192.0.2.1 ", "! 192.0.2.1", "2001:DB8::1", "fe80::1%eth0",
				"*", "!192.0.2.1", "192.0.2.*", "192.0.2.1,192.0.2.2",
			},
			canonical: map[string]string{
				"2001:DB8::1": "2001:db8::1",
				" 192.0.2.1 ": "192.0.2.1",
				"! 192.0.2.1": "!192.0.2.1",
			},
			refuses: []string{"edge1", "192.0.2.1:179", "as65001", "192.0.2.0/24", "!*", "!", "192.0.2.1,,192.0.2.2", "192.0.2.1,edge1", "!192.0.2.1,192.0.2.2"},
		},
		{
			command: "show bgp peer", key: "asn", kind: "as-number",
			handler:   "bgp/plugins/cmd/peer peer.go peerLimitSelectors (remote AS)",
			accepts:   []string{"65001", "1.10", "4294967295"},
			canonical: map[string]string{"1.10": "65546"},
			refuses:   []string{"as65001", "edge1", "4294967296"},
		},
		// BGP: the bgp provider of show rib (bgp/plugins/cmd/rib
		// show_rib_provider.go ribProviderKeys), each key under the provider
		// census key `show rib | limit protocol bgp | <key>` (spec-show-rib-14
		// D-5). Until spec-show-rib-4 the first seven were keys of BGP's own
		// RIB command; each row keeps the handler that judged it there, and
		// its values.
		{
			command: "show rib", protocol: "bgp", key: "peer", kind: "peer-selection",
			handler:    "bgp/plugins/rib rib_pipeline.go selector.ParseDefault",
			accepts:    []string{"*", "192.0.2.1", "192.0.2.1,192.0.2.2", "as64501", "192.0.2.*", "edge1", "!192.0.2.1", "!edge1"},
			nowRefused: []string{"!*", "!", "!192.0.2.1,192.0.2.2", "192.0.2.1,,192.0.2.2", "a,b"},
		},
		{
			// New on 2026-12-12 (commands.md Design decisions): the routes
			// learned from the peers whose remote AS is the number.
			command: "show rib", protocol: "bgp", key: "asn", kind: "as-number",
			handler:   "bgp/plugins/rib rib_pipeline.go parsePipelineOperations (as<N> selector, selectsPeer PeerASN)",
			accepts:   []string{"65001", "1.10"},
			canonical: map[string]string{"1.10": "65546"},
			refuses:   []string{"as65001", "foo", "4294967296"},
		},
		{
			command: "show rib", protocol: "bgp", key: "path", kind: "rib-path-pattern",
			handler: "bgp/plugins/rib rib_pipeline.go validatePathPattern",
			accepts: []string{"64501", "64501,64502", "^64501,64502$", "1.11", " 64501 , 64502"},
			refuses: []string{"abc", "64501$,64502", "64501 $", "$"},
		},
		{
			command: "show rib", protocol: "bgp", key: "regexp", kind: "as-path-regexp",
			handler: "bgp/plugins/rib rib_pipeline_predicate.go compileASPathRegexp",
			accepts: []string{"_64501_", "^64501 [0-9]+$"},
			refuses: []string{strings.Repeat("1", 513), "[", "("},
		},
		{
			command: "show rib", protocol: "bgp", key: "community", kind: "community",
			handler: "bgp/plugins/rib rib_pipeline.go attribute.ParseCommunity",
			accepts: []string{"65000:100", "4259840100", "0x0000ff01", "no-export"},
			refuses: []string{"65536:7", "1:2:3", "0xzz", "not-a-community"},
		},
		{
			command: "show rib", protocol: "bgp", key: "community-list", kind: command.ValueKindName,
			handler: "bgp/plugins/rib rib_pipeline_policy.go bindInspectionPolicies",
			accepts: []string{"customers", "nosuch-list"},
			refuses: []string{""},
		},
		{
			command: "show rib", protocol: "bgp", key: "as-path-list", kind: command.ValueKindName,
			handler: "bgp/plugins/rib rib_pipeline_policy.go bindInspectionPolicies",
			accepts: []string{"transit", "nosuch-list"},
			refuses: []string{""},
		},
		{
			// New on the bgp provider (spec-show-rib-4 C-1): the ORIGIN path
			// attribute (RFC 4271 Section 5.1.1), the parser's contract from
			// the start; bgp-rib's narrowing is spec-show-rib-5's (C-6).
			command: "show rib", protocol: "bgp", key: "origin", kind: "bgp-origin",
			handler: "bgp/plugin register_rib_filter_kinds.go checkBGPOrigin (attribute.OriginFromText, exact lowercase)",
			accepts: []string{"igp", "egp", "incomplete"},
			refuses: []string{"IGP", "?", "foo"},
		},
		{
			// New on the bgp provider (spec-show-rib-4 C-1): the RFC 6811
			// Section 2 validation state, as attribute.OriginValidationState
			// writes it.
			command: "show rib", protocol: "bgp", key: "rpki", kind: "rpki-validation-state",
			handler: "bgp/plugin register_rib_filter_kinds.go checkRPKIValidationState",
			accepts: []string{"valid", "invalid", "not-found"},
			refuses: []string{"VALID", "notfound", "unknown"},
		},
		{
			// New on the bgp provider (spec-show-rib-4 C-1): the stale mark,
			// gr (RFC 4724) or llgr (RFC 9494).
			command: "show rib", protocol: "bgp", key: "stale", kind: "bgp-stale",
			handler: "bgp/plugin register_rib_filter_kinds.go checkBGPStale",
			accepts: []string{"gr", "llgr"},
			refuses: []string{"GR", "stale", "true"},
		},
		// BMP provider keys (spec-show-rib-6): same value kinds as BGP for the
		// five monitored-route narrowing keys forwarded to bgp-rib.
		{
			command: "show rib", protocol: "bmp", key: "peer", kind: "peer-selection",
			handler:    "bgp/plugins/bmp show_rib_provider.go -> bgp/plugins/rib showProtocolPipeline",
			accepts:    []string{"*", "192.0.2.1", "192.0.2.1,192.0.2.2", "as64501", "192.0.2.*", "edge1", "!192.0.2.1", "!edge1"},
			nowRefused: []string{"!*", "!", "!192.0.2.1,192.0.2.2", "192.0.2.1,,192.0.2.2", "a,b"},
		},
		{
			command: "show rib", protocol: "bmp", key: "asn", kind: "as-number",
			handler:   "bgp/plugins/bmp show_rib_provider.go -> bgp/plugins/rib showProtocolPipeline",
			accepts:   []string{"65001", "1.10"},
			canonical: map[string]string{"1.10": "65546"},
			refuses:   []string{"as65001", "foo", "4294967296"},
		},
		{
			command: "show rib", protocol: "bmp", key: "path", kind: "rib-path-pattern",
			handler: "bgp/plugins/bmp show_rib_provider.go -> bgp/plugins/rib showProtocolPipeline",
			accepts: []string{"64501", "64501,64502", "^64501,64502$", "1.11", " 64501 , 64502"},
			refuses: []string{"abc", "64501$,64502", "64501 $", "$"},
		},
		{
			command: "show rib", protocol: "bmp", key: "regexp", kind: "as-path-regexp",
			handler: "bgp/plugins/bmp show_rib_provider.go -> bgp/plugins/rib showProtocolPipeline",
			accepts: []string{"_64501_", "^64501 [0-9]+$"},
			refuses: []string{strings.Repeat("1", 513), "[", "("},
		},
		{
			command: "show rib", protocol: "bmp", key: "community", kind: "community",
			handler: "bgp/plugins/bmp show_rib_provider.go -> bgp/plugins/rib showProtocolPipeline",
			accepts: []string{"65000:100", "4259840100", "0x0000ff01", "no-export"},
			refuses: []string{"65536:7", "1:2:3", "0xzz", "not-a-community"},
		},
		{
			command: "show bgp healthcheck", key: "name", kind: command.ValueKindName,
			handler: "bgp/plugins/healthcheck healthcheck.go | limit name handler",
			accepts: []string{"web", "nosuch"},
			refuses: []string{""},
		},
		{
			command: "show bgp reject-asn", key: "name", kind: command.ValueKindName,
			handler: "bgp/plugins/filter_path_asn command.go showRejectASN",
			accepts: []string{"bogons", "nosuch"},
			refuses: []string{""},
		},
		// BGP children.
		{
			command: "show bgp rpki", key: "prefix", kind: "ip-prefix",
			handler:   "bgp/plugins/rpki rpki_command.go parseRPKILimits (net.ParseCIDR)",
			accepts:   []string{"192.0.2.0/24", "192.0.2.1/24", "2001:db8::1/32"},
			canonical: map[string]string{"192.0.2.1/24": "192.0.2.0/24", "2001:db8::1/32": "2001:db8::/32"},
			refuses:   []string{"192.0.2.1", "64500", "foo"},
		},
		{
			command: "show bgp rpki", key: "asn", kind: "as-number",
			handler:   "bgp/plugins/rpki rpki_command.go parseRPKILimits (asn.Parse)",
			accepts:   []string{"64500", "0", "4294967295", "1.10"},
			canonical: map[string]string{"1.10": "65546"},
			refuses:   []string{"4294967296", "as64500", "-1", "192.0.2.0/24"},
		},
		{
			command: "show bgp irr", key: "peer", kind: "peer-selector",
			handler:    "bgp/plugins/filter_irr command.go parseIRRLimits + matchesIRRPeer",
			accepts:    peerSelectorAccepts,
			canonical:  peerSelectorCanonical,
			refuses:    []string{""},
			nowRefused: peerSelectorNowRefused,
		},
		{
			command: "show bgp irr", key: "asn", kind: "nonzero-as-number",
			handler:   "bgp/plugins/filter_irr command.go asn.Parse and not 0",
			accepts:   []string{"1", "64500", "1.10"},
			canonical: map[string]string{"1.10": "65546"},
			refuses:   []string{"0", "0.0", "foo"},
		},
		{
			// Kind disagreement: the spec census names peer-selection; the
			// route-server handler matched a peer's name or address only, so
			// the code declares peer-selector.
			command: "show bgp rs", key: "peer", kind: "peer-selector", censusKind: "peer-selection",
			handler:    "bgp/plugins/rs server_handlers.go parseRSLimitPeers + matchesRSPeerSelector",
			accepts:    peerSelectorAccepts,
			canonical:  peerSelectorCanonical,
			refuses:    []string{""},
			nowRefused: peerSelectorNowRefused,
		},
		{
			command: "show policy chain", key: "peer", kind: "peer-selection",
			handler: "bgp/plugins/cmd/policy handler.go filterPeersByPolicySelector",
			accepts: []string{"*", "192.0.2.1", "edge1"},
		},
		{
			command: "show policy test", key: "peer", kind: "peer-selection",
			handler: "bgp/plugins/cmd/policy handler.go filterPeersByPolicySelector",
			accepts: []string{"*", "192.0.2.1", "edge1"},
		},
		{
			// Kind disagreement: the spec census names peer-selection; the
			// capture rings parse the value with netip.ParseAddr and dropped
			// the filter when it did not parse, answering every peer's
			// messages, so the code declares ip-address and a non-address is
			// the AC-13 exception.
			command: "show capture", key: "peer", kind: command.ValueKindIPAddress, censusKind: "peer-selection",
			handler:    "plugins/diag/cmd capture_common.go capturePeerFilter",
			accepts:    []string{"192.0.2.1", "2001:db8::1"},
			nowRefused: []string{"edge1", "*"},
		},
		// Access: L2TP, PPPoE, subscribers, config store, IPsec.
		l2tpIDRow("show l2tp tunnel", "l2tp/cmd l2tp.go parseIDArg"),
		l2tpIDRow("show l2tp tunnel history", "l2tp/cmd l2tp.go parseIDArg"),
		l2tpIDRow("show l2tp reliable", "l2tp/cmd l2tp.go parseIDArg"),
		l2tpIDRow("show l2tp session", "l2tp/cmd session_teardown.go parseTeardownID"),
		l2tpIDRow("show l2tp session history", "l2tp/cmd session_teardown.go parseTeardownID"),
		l2tpIDRow("show l2tp session traffic", "l2tp/cmd session_teardown.go parseTeardownID"),
		l2tpIDRow("show l2tp observer", "l2tp/cmd session_teardown.go parseTeardownID"),
		{
			command: "show l2tp cqm", key: "login", kind: "subscriber-login", censusKind: command.ValueKindName,
			handler:    "l2tp/cmd l2tp.go optionalSingleLimitLogin",
			accepts:    []string{"alice", "alice smith"},
			refuses:    []string{""},
			nowRefused: []string{"ctl\x01char", strings.Repeat("l", 254)},
		},
		{
			command: "show l2tp echo", key: "login", kind: "subscriber-login", censusKind: command.ValueKindName,
			handler:    "l2tp/cmd l2tp.go optionalSingleLimitLogin",
			accepts:    []string{"alice", "alice smith"},
			refuses:    []string{""},
			nowRefused: []string{"ctl\x01char", strings.Repeat("l", 254)},
		},
		{
			command: "show pppoe session", key: "id", kind: "pppoe-session-id", censusKind: command.ValueKindUnsignedID,
			handler: "l2tp/pppoe/cmd pppoe.go parseIDArg",
			accepts: []string{"1", "65535", "007"},
			refuses: []string{"", "0", "65536", "70000", "abc"},
		},
		{
			command: "show subscriber", key: "id", kind: command.ValueKindName, censusKind: command.ValueKindUnsignedID,
			handler:    "l2tp/subscriber/cmd subscriber.go subscriberByID",
			accepts:    []string{"l2tp-0123456789abcdef0123456789abcdef", "test-1"},
			refuses:    []string{""},
			nowRefused: nameNarrowing,
		},
		{
			command: "show config cat", key: "id", kind: "config-store-key", censusKind: command.ValueKindUnsignedID,
			handler: "config/storage store.go ReadFile (CheckName, validKey(resolveKey))",
			accepts: []string{"ze.conf", "my config.conf", "a/b.conf", "meta/web/key", "file/active/ze.conf"},
			refuses: []string{"", ".", "a/..", "a..b.conf", "meta/../x", "meta/a//b", "file/", "\xff"},
		},
		{
			command: "show vpn ipsec", key: "peer", kind: command.ValueKindName,
			handler:    "ike/cmd show_ipsec.go showVPNIPsecPeerDetail",
			accepts:    []string{"site-a", "nosuch"},
			refuses:    []string{"", nameOverlong},
			nowRefused: []string{"two words", "ctl\x01char"},
		},
		{
			command: "show vpn ipsec dataplane sa", key: "spi", kind: "ipsec-spi",
			handler:   "ike/cmd show_dataplane.go dataplaneSPISelector",
			accepts:   []string{"1", "4294967295", "0100"},
			canonical: map[string]string{"0100": "100"},
			refuses:   []string{"0", "4294967296", "-1", "not-a-number"},
		},
		// Forwarding: firewall and traffic.
		nameRow("show traffic control", "name", "traffic/cmd traffic.go handleShowTraffic", "eth0"),
		nameRow("show traffic stat", "name", "trafficstat/cmd traffic.go parseTrafficStatFilter", "eth0"),
		nameRow("monitor traffic stat", "name", "trafficstat/cmd traffic.go parseTrafficStatFilter", "eth0"),
		nameRow("show traffic feature", "name", "trafficfeature/cmd traffic_feature.go handleShowTrafficFeature", "192.0.2.1"),
		nameRow("show traffic usage", "name", "plugins/trafficusage show.go handleShowTrafficUsage", "eth0"),
		nameRow("show firewall ruleset", "name", "plugins/firewall/nft cmd_show.go handleShowFirewallRuleset", "filter"),
		nameRow("show firewall group", "name", "plugins/firewall/nft cmd_show.go handleShowFirewallGroup", "web-servers"),
		nameRow("show firewall irr prefix", "name", "firewall/plugins/irr command.go limitNameFromPipe", "AS-EXAMPLE"),
		{
			command: "show policy address-group", key: "name", kind: "address-group-name",
			handler: "plugins/addressgroup register_cmd.go checkAddressGroupName",
			accepts: []string{"blocklist", "cdn_1", "nosuch"},
			refuses: []string{"", "-leading", "two words", "ctl\x01char", "has.dot"},
		},
		// Forwarding: interfaces, routes, kernel tables.
		nameRow("show interface", "name", "iface/cmd show_interface.go iface.GetInterface", "eth0", "lo"),
		{
			// interface-type is judged against the types Ze knows and the
			// link types present now, and accepts any word when the list
			// cannot be read, so its accepted values depend on the host:
			// the kind's own enumeration.
			command: "show interface", key: "type", kind: "interface-type",
			handler:    "iface/cmd show_interface.go filterInterfacesByType",
			enumerated: true,
		},
		nameRow("show interface rate", "name", "iface rate_command.go rateAnswer", "eth0"),
		nameRow("monitor interface rate", "name", "iface/cmd interface_rate.go monitorRateNames", "eth0"),
		{
			command: "show route", key: "prefix", kind: "route-prefix",
			handler: "iface/cmd show_route.go (default, netip.ParsePrefix)",
			accepts: []string{"default", "10.0.0.0/8", "10.0.0.1/8", "2001:db8::/32"},
			refuses: []string{"10.0.0.0", "DEFAULT", "foo"},
		},
		{
			command: "show neighbor", key: "family", kind: "neighbor-family",
			handler: "iface/cmd show_neighbor.go iface.ParseNeighborFamily",
			accepts: []string{"ipv4", "ipv6", "any", "all"},
			refuses: []string{"IPV4", "ipv5", "inet"},
		},
		nameRow("show routing rule", "name", "plugins/routingtable cmd_show.go parseRoutingRuleShowPipe", "tproxy-v4"),
		{
			command: "show routing rule", key: "family", kind: "routing-rule-family",
			handler:   "plugins/routingtable cmd_show.go parseRoutingRuleShowPipe (parseRuleFamily, lowered)",
			accepts:   []string{"ipv4", "ipv6", "IPV6"},
			canonical: map[string]string{"IPV6": "ipv6"},
			refuses:   []string{"", "any", "inet", "unspecified", "ipv4/unicast"},
		},
		nameRow("show routing rule", "table", "plugins/routingtable cmd_show.go parseRoutingRuleShowPipe", "tproxy"),
		nameRow("show network instance", "name", "plugins/networkinstance cmd_show.go instanceView.rows", "default"),
		{
			// The handler refuses an ID no network instance has.
			command: "show network instance", key: "table", kind: command.ValueKindUnsignedID,
			handler: "plugins/networkinstance cmd_show.go instanceView.rows",
			accepts: []string{"254", "1000", "1999"},
			refuses: []string{"", "main", "-1", "4294967296"},
		},
		{
			// New on show rib (spec-show-rib-3-sysrib): its shared keys, each
			// with the kind the system RIB declares, the parser's contract
			// from the start. Before spec-show-rib-4, BGP's own RIB command
			// judged | limit protocol in bgp/plugins/rib showProtocolPipeline
			// (redistevents.ProtocolIDOf), with these values.
			command: "show rib", key: "protocol", kind: "route-protocol",
			handler: "ribrows query.go Query.addLimit (redistevents.ProtocolIDOf)",
			accepts: []string{"bgp"},
			refuses: []string{"foo", "BGP"},
		},
		{
			// Before spec-show-rib-4, BGP's own RIB command judged | limit
			// family in bgp/plugins/rib rib_pipeline.go newFamilyFilter (raw string
			// equality), which answered ipv4 and foo with no rows (AC-11
			// exception); the kind refuses both, as below.
			command: "show rib", key: "family", kind: "address-family",
			handler: "ribrows query.go Query.addLimit (family.LookupFamily, no shorthand)",
			accepts: []string{"ipv4/unicast"},
			refuses: []string{"ipv4", "foo"},
		},
		{
			// Before spec-show-rib-4: bgp/plugins/rib
			// rib_pipeline_covering.go convertLongestMatchAddress, same values.
			command: "show rib", key: "longest-match", kind: command.ValueKindIPAddressNoZone,
			handler: "ribrows query.go Query.addLimit (an address, no zone)",
			accepts: []string{"192.0.2.1", "2001:db8::1"},
			refuses: []string{"192.0.2.0/24", "fe80::1%eth0", "foo"},
		},
		{
			// Before spec-show-rib-4: bgp/plugins/rib
			// rib_pipeline_covering.go parseCoveringAddress, same values.
			command: "show rib", key: "covering", kind: command.ValueKindIPAddressNoZone,
			handler: "ribrows query.go Query.addLimit (an address, no zone)",
			accepts: []string{"192.0.2.1", "2001:db8::1"},
			refuses: []string{"192.0.2.0/24", "fe80::1%eth0", "foo"},
		},
		{
			command: "show rib", key: "next-hop", kind: command.ValueKindIPAddressNoZone,
			handler: "ribrows query.go Query.addLimit (an address, no zone)",
			accepts: []string{"192.0.2.1", "2001:db8::1"},
			refuses: []string{"192.0.2.0/24", "fe80::1%eth0", "foo"},
		},
		{
			// Before spec-show-rib-4: bgp/plugins/rib
			// rib_pipeline_covering.go parseExactPrefix, same values.
			command: "show rib", key: "exact", kind: "exact-prefix",
			handler: "ribrows query.go Query.addLimit (netip.ParsePrefix, host bits refused)",
			accepts: []string{"10.0.0.0/8", "2001:db8::/32", "::/0"},
			refuses: []string{"10.1.2.3", "fe80::%eth0/64", "10.0.0.1/8", "10.0.0.0/33", "not-a-prefix"},
		},
		{
			command: "show rib", key: "longer", kind: "network-prefix",
			handler:   "ribrows query.go Query.addLimit (netip.ParsePrefix, masked)",
			accepts:   []string{"10.0.0.0/8", "10.0.0.1/8", "2001:db8::/32"},
			canonical: map[string]string{"10.0.0.1/8": "10.0.0.0/8"},
			refuses:   []string{"10.0.0.1", "10.0.0.0/33", "foo"},
		},
		{
			// Before spec-show-rib-4, BGP's own RIB command judged | limit
			// prefix in bgp/plugins/rib rib_pipeline.go newPrefixFilter
			// (strings.HasPrefix), which took any text; the over-long, spaced
			// and control-character values below were its narrowing to a
			// bounded one-word kind. The spec census of
			// spec-cli-command-rationalization-families named ip-prefix for
			// it; the code declared route-prefix-text, as here.
			command: "show rib", key: "prefix", kind: "route-prefix-text",
			handler:   "ribrows query.go Query.addLimit (prefix text, matched by its start)",
			accepts:   []string{"10.0.0.0/8", "10.0.", "10.0.0.1/8", "2001:db8:", "foo"},
			canonical: map[string]string{"10.0.0.1/8": "10.0.0.1/8"},
			refuses:   []string{"", strings.Repeat("1", 256), "10.0. 1", "ctl\x01char"},
		},
		{
			// The daemon's routing-table registry resolves a configured
			// name; this binary configures none, so only default resolves.
			command: "show rib", key: "table", kind: "routing-table",
			handler: "ribrows query.go Query.addLimit (routingtable.Registry.Resolve)",
			accepts: []string{"default"},
			refuses: []string{"nosuch", "254", "", "two words"},
		},
		{
			// This binary configures no table and holds no route, so the main table
			// is the only one that exists.
			command: "show rib", key: "table-id", kind: "routing-table-id",
			handler: "sysrib register_route_value_kinds.go checkRoutingTableID",
			accepts: []string{"254"},
			refuses: []string{"", "main", "default", "-1", "1999", "4294967296"},
		},
		{
			// The spec's Value kinds table says a name the sysctl registry
			// holds; the handler took any non-empty word, so the kind is
			// judged by form and the owner refuses an unknown key.
			command: "show sysctl keys", key: "key", kind: "sysctl-key",
			handler: "sysctl register.go describeKey",
			accepts: []string{
				"net.ipv4.conf.<iface>.forwarding", "net.ipv4.tcp_rmem", "net/ipv4/ip_forward",
				"net.ipv4.conf.eth0.100.forwarding", "net.ipv4.ip_forward.", ".net.ipv4.ip_forward",
				"net//ipv4/ip_forward", "net.ze.nosuch",
			},
			refuses:    []string{""},
			nowRefused: []string{"net..ipv4", "../etc/passwd", "net.ipv4 x", "net\x01ipv4", strings.Repeat("k", 257)},
		},
		nameRow("show sysctl profiles", "profile", "sysctl register.go describeProfile", "router"),
		// Container (plugins/container): each handler takes the one `| limit
		// name` value as typed, and the owner refuses a name no configured
		// container holds (unknownContainerError).
		nameRow("show container list", "name", "plugins/container state_view.go extractSingleLimitName", "web"),
		nameRow("show container log", "name", "plugins/container state_view.go extractSingleLimitName", "web"),
		nameRow("monitor container log", "name", "plugins/container register_stream.go monitorLogFilter", "web"),
		// IGP: IS-IS and OSPF.
		{
			command: "show isis neighbor", key: "system-id", kind: "isis-system-id",
			handler:   "plugins/isis types.ParseSystemID",
			accepts:   []string{"0001.0002.000a", "0001.0002.000A"},
			canonical: map[string]string{"0001.0002.000A": "0001.0002.000a"},
			refuses:   []string{"", "0001.0002.00gg", "0001.0002.000a.00-01"},
		},
		igpInterfaceRow("show isis interface", "name", "plugins/isis show_views.go showInterface"),
		{
			command: "show isis database", key: "lsp-id", kind: "isis-lsp-id",
			handler:   "plugins/isis types.ParseLSPID",
			accepts:   []string{"0001.0002.000a.00-01", "0001.0002.000A.0B-0C"},
			canonical: map[string]string{"0001.0002.000A.0B-0C": "0001.0002.000a.0b-0c"},
			refuses:   []string{"", "0001.0002.000a", "0001.0002.000a.00", "0001.0002.000a.00-gg"},
		},
		ospfRouterIDRow("show ospf neighbor"),
		igpInterfaceRow("show ospf neighbor", "interface", "plugins/ospf parseOSPFRowLimits"),
		igpInterfaceRow("show ospf interface", "name", "plugins/ospf parseOSPFRowLimits"),
		ospfRouterIDRow("show ospf ipv6 neighbor"),
		igpInterfaceRow("show ospf ipv6 neighbor", "interface", "plugins/ospf parseOSPFRowLimits"),
		igpInterfaceRow("show ospf ipv6 interface", "name", "plugins/ospf parseOSPFRowLimits"),
		{
			command: "show ospf database", key: "type", kind: "ospf-lsa-type",
			handler: "plugins/ospf cmd_pipes.go ospfDatabaseTypeMap",
			accepts: []string{
				"router", "network", "summary", "asbr-summary", "external", "nssa-external",
				"opaque-link", "opaque-area", "opaque-as", "ROUTER",
			},
			canonical: map[string]string{"ROUTER": "router"},
			refuses:   []string{"bogus", "inter-area-prefix", "extended"},
		},
		{
			command: "show ospf ipv6 database", key: "type", kind: "ospfv3-lsa-type",
			handler: "plugins/ospf cmd_pipes.go ospfV3DatabaseTypeMap",
			accepts: []string{
				"router", "network", "inter-area-prefix", "summary-network", "summary", "inter-area-router",
				"summary-asbr", "asbr-summary", "as-external", "external", "nssa", "nssa-external", "link",
				"intra-area-prefix", "grace", "extended",
			},
			refuses: []string{"opaque-area", "bogus"},
		},
		{
			command: "show ospf ipv6 database", key: "scope", kind: "ospf-lsa-scope",
			handler: "plugins/ospf decode_view_v3.go v3ScopeSelector",
			accepts: []string{"all", "link", "link-local", "area", "as"},
			refuses: []string{"", "reserved"},
		},
		ospfAddressFamilyRow("show ospf ipv6 database", "plugins/ospf register_multiaf.go selectInstances"),
		ospfAddressFamilyRow("show ospf database router-information", "plugins/ospf ri_show.go selectInstances"),
		ospfAddressFamilyRow("show ospf ipv6 interface", "plugins/ospf row_limits.go parseOSPFRowLimits"),
		ospfAddressFamilyRow("show ospf ipv6 neighbor", "plugins/ospf row_limits.go parseOSPFRowLimits"),
		ospfAddressFamilyRow("show ospf ipv6 spf", "plugins/ospf debug_wiring.go parseOSPFV3SimpleLimit"),
		ospfAddressFamilyRow("show ospf ipv6 graceful-restart", "plugins/ospf debug_wiring.go parseOSPFV3SimpleLimit"),
		ospfAddressFamilyRow("show ospf ipv6 segment-routing", "plugins/ospf debug_wiring.go parseOSPFV3SimpleLimit"),
		ospfAddressFamilyRow("show ospf ipv6 database router-information", "plugins/ospf ri_show.go selectInstances"),
		// Managed: the fleet.
		{
			command: "show fleet devices", key: "label", kind: "fleet-label", censusKind: command.ValueKindName,
			handler: "managed cmd_devices.go splitFleetLabel",
			accepts: []string{"site=lon", "a=b=c"},
			refuses: []string{"missing-equals", "=west", "site="},
		},
		nameRow("show fleet device", "name", "managed cmd_devices.go requireFleetDeviceLimit", "edge1"),
		nameRow("show fleet device inventory", "name", "managed cmd_devices.go fleetDeviceLimit", "edge1"),
		nameRow("show fleet device health", "name", "managed cmd_devices.go fleetDeviceLimit", "edge1"),
		nameRow("show fleet divergence", "name", "managed cmd_divergence_show.go divergenceShowLimitName", "edge1"),
		{
			// The owner now refuses `nosuch`, which answered no rows; the kind
			// accepts it.
			command: "show fleet sample latest", key: "device", kind: command.ValueKindName,
			handler: "managed cmd_history.go applyLatestLimit",
			accepts: []string{"edge1", "nosuch"},
			refuses: []string{""},
		},
		{
			command: "show fleet sample latest", key: "figure", kind: "sample-figure",
			handler: "managed cmd_history.go validateFigureValue",
			accepts: []string{"cpu-used"},
			refuses: []string{"bogus-metric"},
		},
		{
			command: "show fleet sample latest", key: "label", kind: "fleet-label", censusKind: command.ValueKindName,
			handler: "managed cmd_history.go parseLabelPipeValue",
			accepts: []string{"region=west"},
			refuses: []string{"missing-equals", "=west"},
		},
		{
			command: "show fleet sample latest", key: "rank", kind: "sample-figure", censusKind: command.ValueKindUnsignedID,
			handler: "managed cmd_history.go validateFigureValue",
			accepts: []string{"cpu-used"},
			refuses: []string{"bogus-metric", "5"},
		},
		{
			command: "show fleet sample series", key: "declared", kind: command.ValueKindBoolean,
			handler: "managed cmd_history.go applySeriesLimit",
			accepts: []string{"true", "false"},
			refuses: []string{"yes", "TRUE", ""},
		},
		{
			command: "show fleet sample series", key: "device", kind: command.ValueKindName,
			handler: "managed cmd_history.go applySeriesLimit",
			accepts: []string{"edge1", "nosuch"},
			refuses: []string{""},
		},
		{
			command: "show fleet sample series", key: "figure", kind: "sample-figure",
			handler: "managed cmd_history.go validateFigureValue",
			accepts: []string{"cpu-used"},
			refuses: []string{"bogus-metric"},
		},
		{
			command: "show fleet sample series", key: "from", kind: "sample-time",
			handler: "managed cmd_history.go parseSeriesInstant",
			accepts: []string{"2026-11-24T00:00:00Z", "2026-11-24T00:00:00.5+00:00"},
			refuses: []string{"not-a-time", "2026-11-24T02:00:00+02:00"},
		},
		{
			command: "show fleet sample series", key: "until", kind: "sample-time",
			handler: "managed cmd_history.go parseSeriesInstant",
			accepts: []string{"2026-11-24T00:00:00Z", "2026-11-24T00:00:00.5+00:00"},
			refuses: []string{"not-a-time", "2026-11-24T02:00:00+02:00"},
		},
		{
			command: "show fleet sample series", key: "label", kind: "fleet-label", censusKind: command.ValueKindName,
			handler: "managed cmd_history.go parseLabelPipeValue",
			accepts: []string{"region=west"},
			refuses: []string{"=west", "missing-equals"},
		},
		{
			command: "show fleet sample series", key: "label-absent", kind: command.ValueKindName,
			handler: "managed cmd_history.go applySeriesLimit",
			accepts: []string{"region", "site"},
			refuses: []string{""},
		},
		{
			command: "show fleet sample series", key: "version", kind: command.ValueKindName,
			handler: "managed cmd_history.go applySeriesLimit",
			accepts: []string{"1.0.0", "2.1.0-rc1"},
			refuses: []string{""},
		},
		{
			command: "show fleet audit", key: "actor", kind: command.ValueKindName,
			handler: "managed cmd_audit.go setAuditFilter",
			accepts: []string{"service:managed-hub", "device:edge1"},
			refuses: []string{""},
		},
		{
			command: "show fleet audit", key: "cursor", kind: "page-token",
			handler: "managed cmd_audit.go setAuditCursor (any non-empty word; the handler reads it)",
			accepts: []string{"bad!!!"},
			refuses: []string{""},
		},
		{
			command: "show fleet audit", key: "outcome", kind: "fleet-audit-outcome",
			handler: "managed hub audit.go FleetAuditOutcomes",
			accepts: []string{"success", "error", "holding", "rejected"},
			refuses: []string{"bogus", "SUCCESS"},
		},
		{
			command: "show fleet audit", key: "device", kind: command.ValueKindName,
			handler: "managed cmd_audit.go parseAuditPipeQuery",
			accepts: []string{"edge1", "nosuch"},
			refuses: []string{""},
		},
		{
			command: "show fleet audit", key: "since", kind: "fleet-audit-time",
			handler: "managed cmd_audit.go parseAuditInstant",
			accepts: []string{"2026-11-28T00:00:00Z", "2026-11-28T02:00:00+02:00"},
			refuses: []string{"yesterday", "2026-11-28"},
		},
		{
			command: "show fleet audit", key: "until", kind: "fleet-audit-time",
			handler: "managed cmd_audit.go parseAuditInstant",
			accepts: []string{"2026-11-28T00:00:00Z", "2026-11-28T02:00:00+02:00"},
			refuses: []string{"yesterday", "2026-11-28"},
		},
		{
			command: "show fleet audit", key: "type", kind: "audit-type",
			handler: "plugin/server audit.go ValidFleetAuditEventType",
			accepts: []string{"config.fetch", "x.y-z"},
			refuses: []string{"config", "Config.Fetch", ".fetch"},
		},
		{
			command: "show fleet audit", key: "task", kind: "fleet-task-id",
			handler: "managed register_value_kinds.go checkFleetTaskID (managedhub.IsValidTaskIDFormat)",
			accepts: []string{"task-1", "task-42", "task-x0123456789abcdef0123456789abcdef"},
			refuses: []string{"", "task-0", "task-abc", "task-x123", "task-x0123456789ABCDEF0123456789ABCDEF", "bogus"},
		},
		{
			command: "show fleet alarm", key: "cursor", kind: "page-token",
			handler: "managed cmd_alarms.go (any non-empty word; the server decodes it)",
			accepts: []string{"bad!!!"},
			refuses: []string{""},
		},
		{
			command: "show fleet alarm", key: "device", kind: command.ValueKindName,
			handler: "managed cmd_alarms.go (any non-empty word)",
			accepts: []string{"edge1", "nosuch"},
			refuses: []string{""},
		},
		{
			command: "show fleet alarm", key: "hidden", kind: command.ValueKindBoolean,
			handler: "managed cmd_alarms.go (true or false)",
			accepts: []string{"true", "false"},
			refuses: []string{"yes", "TRUE"},
		},
		{
			command: "show fleet alarm", key: "kind", kind: "alarm-kind",
			handler: "plugin/server LookupAlarmKind",
			accepts: []string{"device-offline"},
			refuses: []string{"bogus"},
		},
		{
			command: "show fleet alarm", key: "severity", kind: "alarm-severity",
			handler: "plugin/server ParseAlarmSeverity",
			accepts: []string{"critical", "warning", "informational"},
			refuses: []string{"CRITICAL", "bogus"},
		},
		nameRow("show fleet alarm history", "name", "managed cmd_alarms.go parseAlarmHistoryLimitArg", "edge1"),
		{
			command: "show fleet alarm history", key: "cursor", kind: "page-token",
			handler: "managed cmd_alarms.go (any non-empty word; the server decodes it)",
			accepts: []string{"bad!!!"},
			refuses: []string{""},
		},
		{
			command: "show fleet task", key: "actor", kind: command.ValueKindName,
			handler: "managed cmd_tasks.go parseTaskPipeQuery",
			accepts: []string{"alice", "service:managed-hub", "nosuch"},
			refuses: []string{""},
		},
		{
			command: "show fleet task", key: "cursor", kind: "page-token",
			handler: "managed cmd_tasks.go (any non-empty word; the server decodes it)",
			accepts: []string{"bad!!!"},
			refuses: []string{""},
		},
		{
			command: "show fleet task", key: "device", kind: command.ValueKindName,
			handler: "managed cmd_tasks.go parseTaskPipeQuery",
			accepts: []string{"edge1", "nosuch"},
			refuses: []string{""},
		},
		{
			command: "show fleet task", key: "id", kind: "fleet-task-id",
			handler: "managed register_value_kinds.go checkFleetTaskID (managedhub.IsValidTaskIDFormat)",
			accepts: []string{"task-1", "task-42", "task-x0123456789abcdef0123456789abcdef"},
			refuses: []string{"", "task-0", "task-abc", "task-x123", "task-x0123456789ABCDEF0123456789ABCDEF", "bogus"},
		},
		{
			command: "show fleet task", key: "kind", kind: "fleet-task-kind",
			handler: "managed register_value_kinds.go checkFleetTaskKind (managedhub.KnownTaskKinds)",
			accepts: []string{"config-push", "rollout-batch", "diagnostic-run", "divergence-resolution", "relayed-command", "software-update"},
			refuses: []string{"", "bogus", "CONFIG-PUSH"},
		},
		{
			command: "show fleet task", key: "state", kind: "fleet-task-state",
			handler: "managed register_value_kinds.go checkFleetTaskState (managedhub.AllTaskStates)",
			accepts: []string{"pending", "running", "waiting", "succeeded", "failed", "canceled", "partly-failed"},
			refuses: []string{"", "bogus", "RUNNING"},
		},
		// Services.
		nameRow("show flow export", "name", "plugins/flowexport cmd_show.go", "collector1"),
		{
			command: "show flow recent", key: "dst", kind: command.ValueKindPrefixOrAddress,
			handler: "plugins/flowexport cmd_show.go parseDstPrefix",
			accepts: []string{"203.0.113.0/24", "203.0.113.42"},
			refuses: []string{"foo"},
		},
		{
			command: "show bfd", key: "address", kind: command.ValueKindIPAddress,
			handler: "bfd/cmd bfd.go handleShowBFD (netip.ParseAddr)",
			accepts: []string{"192.0.2.1", "2001:db8::1"},
			refuses: []string{"not-an-ip"},
		},
		nameRow("show bfd profile", "name", "bfd/cmd bfd.go handleShowProfile", "fast"),
		nameRow("show dns cache record", "name", "resolve/cmd show_dns.go", "example.com"),
		nameRow("show pki certificate", "name", "pki show.go lookupCert", "web"),
		nameRow("show pki certificate pem", "name", "pki show.go lookupCert", "web"),
		nameRow("show pki certificate bundle pem", "name", "pki show.go lookupCert", "web"),
		nameRow("show pki certificate fingerprint", "name", "pki show.go lookupCert", "web"),
		nameRow("show vrrp", "name", "plugins/vrrp cmd_show.go parseVRRPShowPipe", "eth0"),
		nameRow("show env get", "name", "plugins/env env_data.go dataGet", "ze.log.level"),
		nameRow("show crashes", "name", "plugins/crashes selection.go CrashSelection", "crash-1"),
		nameRow("show debug profile", "name", "plugins/debug debug.go runShowProfile", "default"),
		nameRow("show debug profile", "module", "plugins/debug show.go showEntries", "bgp"),
		{
			command: "show thanks licence", key: "name", kind: "credited-work", censusKind: command.ValueKindName,
			handler:    "plugins/thanks thanks.go licenceHandler",
			accepts:    []string{"Go", "a work with spaces"},
			refuses:    []string{""},
			nowRefused: []string{"ctl\x01char", nameOverlong},
		},
		{
			command: "thanks licence", key: "name", kind: "credited-work", censusKind: command.ValueKindName,
			handler:    "plugins/thanks thanks.go licenceHandler",
			accepts:    []string{"Go", "a work with spaces"},
			refuses:    []string{""},
			nowRefused: []string{"ctl\x01char", nameOverlong},
		},
		nameRow("show skill", "name", "plugins/skills main.go showSkill", "ze-spec"),
		// System and meta.
		// `show metrics label` holds no row: it is a ze:modifier group of
		// `show metrics`, not a command, and no registration names it; the
		// child boundary of `show metrics` keeps a line typing the group with
		// the command's declarations (claimedByParentGroup).
		nameRow("show metrics", "name", "cmd/show show.go metric name filter", "ze_bgp_peers"),
		{
			command: "show system trace", key: "id", kind: "trace-snapshot-id", censusKind: command.ValueKindUnsignedID,
			handler: "cmd/show trace.go flightrec.SnapshotByID",
			accepts: []string{"trace-3"},
			refuses: []string{"", "3", "foo"},
		},
		nameRow("show warnings", "source", "cmd/show show.go source filter (EqualFold)", "bgp"),
		nameRow("show errors", "source", "cmd/show show.go source filter (EqualFold)", "bgp"),
		nameRow("show errors", "operation", "cmd/show show.go operation filter", "op-1"),
		{
			command: "show audit", key: "action", kind: "audit-action",
			handler: "cmd/show audit.go (any word, exact match)",
			accepts: []string{"commit"},
			refuses: []string{""},
		},
		nameRow("show audit", "actor", "cmd/show audit.go actor filter", "admin"),
		{
			command: "show audit", key: "surface", kind: "audit-surface",
			handler: "cmd/show audit.go (any word, exact match)",
			accepts: []string{"ssh"},
			refuses: []string{""},
		},
		{
			command: "show audit", key: "since", kind: "audit-time",
			handler: "cmd/show audit.go time.Parse(time.RFC3339)",
			accepts: []string{"2026-09-15T10:00:00Z"},
			refuses: []string{"yesterday", "2026-09-15"},
		},
		{
			command: "show audit", key: "until", kind: "audit-time",
			handler: "cmd/show audit.go time.Parse(time.RFC3339)",
			accepts: []string{"2026-09-15T10:00:00Z"},
			refuses: []string{"yesterday", "2026-09-15"},
		},
		nameRow("show audit", "operation", "cmd/show audit.go operation filter", "op-1"),
		{
			// AC-13 exception: a namespace the event registry does not hold
			// answered no rows (the ring records registered namespaces only).
			command: "show event recent", key: "namespace", kind: "event-namespace",
			handler:    "cmd/show show.go namespace filter (exact match)",
			refuses:    []string{""},
			nowRefused: []string{"nosuch-namespace"},
		},
		nameRow("show event recent", "operation", "cmd/show show.go operation filter", "op-1"),
		pluginNameRow("show system goroutines", "plugin/server runtime_inspect.go InspectPlugin"),
		{
			command: "show system goroutines", key: "mode", kind: "goroutine-mode",
			handler: "cmd/show goroutines.go",
			accepts: []string{"summary", "blocked", "full"},
			refuses: []string{"bogus"},
		},
		pluginNameRow("show system profile", "cmd/show plugin_inspect.go"),
		pluginNameRow("show runtime memory", "cmd/show plugin_inspect.go"),
		pluginNameRow("show system memory", "cmd/show plugin_inspect.go"),
		{
			// The drift set is run-time state the CLI process cannot read, so
			// the kind judges the form and drift.Check refuses an unregistered
			// subsystem, as before.
			command: "show system drift", key: "subsystem", kind: "subsystem-name",
			handler: "cmd/show drift.go drift.Check",
			accepts: []string{"nosuch"},
			refuses: []string{""},
		},
		{
			command: "show system bad-packets", key: "protocol", kind: "bad-packet-protocol",
			handler:   "core/badpacket badpacket.go (any word, EqualFold)",
			accepts:   []string{"bgp", "BGP"},
			canonical: map[string]string{"BGP": "bgp"},
			refuses:   []string{""},
		},
		nameRow("show system reload", "operation", "cmd/show reload_status.go operation filter", "op-1"),
		{
			command: "show log recent", key: "level", kind: "log-level",
			handler:   "core/slogutil slogutil.go parseLevel",
			accepts:   []string{"disabled", "debug", "info", "warn", "warning", "err", "error", "INFO"},
			canonical: map[string]string{"INFO": "info"},
			refuses:   []string{"bogus"},
		},
		nameRow("show log recent", "component", "plugins/log/cmd handlers.go component filter", "bgp"),
		pluginNameRow("show log recent", "plugins/log/cmd handlers.go InspectPlugin"),
		nameRow("show log recent", "operation", "plugins/log/cmd handlers.go operation filter", "op-1"),
		nameRow("show log recent", "host", "plugins/log/cmd handlers.go host filter", "router-1"),
		{
			command: "show log recent", key: "state", kind: "log-state",
			handler:   "plugins/log/cmd register.go checkLogState",
			accepts:   []string{"pending", "PENDING"},
			canonical: map[string]string{"PENDING": "pending"},
			refuses:   []string{"bogus"},
		},
		{
			command: "show system kernel log", key: "level", kind: "kernel-log-level",
			handler: "plugins/host-cmd/cmd show_kernel_log_linux.go",
			accepts: []string{
				"emerg", "alert", "crit", "err", "warning", "notice", "info", "debug",
				"0", "1", "2", "3", "4", "5", "6", "7",
			},
			canonical: map[string]string{"3": "err"},
			refuses:   []string{"ERR", "8", "warn"},
		},
		{
			command: "show data cat", key: "key", kind: "store-key", censusKind: command.ValueKindName,
			handler: "config/storage store.go ReadKey (storage.ValidKey)",
			accepts: []string{"meta/x", "a b", "..x", strings.Repeat("k", 300)},
			refuses: []string{"", ".", "..", "/meta/x", "meta/", "meta//x", "meta/./x", "meta/../x", "\xff"},
		},
		// Monitor streams: monitor bgp (bgp/plugins/cmd/monitor) and monitor
		// event (plugin/server event_monitor.go), whose in-path filter words
		// moved onto | limit.
		{
			// The old parser refused only an empty value, ! alone and a
			// double exclusion; the rest reached the peer filter, which
			// matched no peer with a selector selector.Parse refuses.
			command: "monitor bgp", key: "peer", kind: "peer-selection",
			handler: "bgp/plugins/cmd/monitor monitor.go parseMonitorArgs (peer)",
			// A peer name longer than 255 bytes, which config refuses for every
			// peer, is refused too: the old parser streamed nothing for it.
			accepts:    []string{"*", "192.0.2.1", "edge1", "!192.0.2.1", "as65001", "192.0.2.*", "192.0.2.1,192.0.2.2"},
			refuses:    []string{"", "!", "!!192.0.2.1"},
			nowRefused: []string{"!*", "192.0.2.1,,192.0.2.2", "!192.0.2.1,192.0.2.2", strings.Repeat("p", 256)},
		},
		{
			// AC-46 widens what the old parser took: both monitors' event keys
			// take one event-selection syntax (pluginserver.SplitEventSelection),
			// whose exclusion after ! replaced monitor event's include and
			// exclude words, and whose types are trimmed of the spaces around
			// them, as monitor event's parser trimmed them.
			command: "monitor bgp", key: "event", kind: "bgp-event-selection",
			handler: "bgp/plugins/cmd/monitor monitor.go parseMonitorArgs (event, events.IsValidEvent on the BGP namespace)",
			// A space before the leading ! is trimmed with the rest, so
			// " !keepalive" leaves keepalive out; a ! inside the list is refused.
			accepts: []string{"update", "update,state", "open,notification,keepalive"},
			refuses: []string{"", "bogus", "update,", "update,,state", "update,bogus", "sent", "cache", "!", "!!keepalive", "update, ", "update, !keepalive"},
			widened: []string{"!keepalive", "update, state", " !keepalive"},
		},
		{
			// AC-46 widens what the old parser took: it compared the
			// direction as typed, so RECEIVED was refused; every value kind
			// matches case-insensitively, so the kind lowers it, as monitor
			// event's parser did.
			command: "monitor bgp", key: "direction", kind: "event-direction",
			handler:   "bgp/plugins/cmd/monitor monitor.go parseMonitorArgs (direction)",
			accepts:   []string{"received", "sent"},
			canonical: map[string]string{"received": "received", "RECEIVED": "received", "Sent": "sent"},
			refuses:   []string{"", "both", "in", "receive"},
			widened:   []string{"RECEIVED", "Sent"},
		},
		{
			// The old parser refused "", "!" and "!!" alone, and a selector
			// over 253 bytes; the rest reached the peer filter. The kind
			// bounds a peer name, excluded or not, at the 255 bytes config
			// allows any peer name, so a name of 254 or 255 bytes, which a
			// configured peer can carry, is widened, and a longer one stays
			// refused. A list of addresses is bounded by its addresses alone.
			command: "monitor event", key: "peer", kind: "peer-selection",
			handler:    "plugin/server event_monitor.go ParseEventMonitorArgs (peer)",
			accepts:    []string{"*", "192.0.2.1", "edge1", "!192.0.2.1", "as65001", "192.0.2.*", "192.0.2.1,192.0.2.2"},
			refuses:    []string{"", "!", "!!", strings.Repeat("p", 256), "!" + strings.Repeat("p", 256)},
			nowRefused: []string{"!*", "!!192.0.2.1", "192.0.2.1,,192.0.2.2", "!192.0.2.1,192.0.2.2"},
			widened:    []string{strings.Repeat("p", 254), strings.Repeat("p", 255), "!" + strings.Repeat("p", 255)},
		},
		{
			// include <types> is the selection, exclude <types> the selection
			// after !. The old parser trimmed the spaces around each type,
			// reachable only quoted, and so does the kind, before it reads the
			// leading !: " !keepalive", which include refused as the type
			// !keepalive, leaves keepalive out, and a ! inside the list stays
			// refused.
			command: "monitor event", key: "event", kind: "event-selection",
			handler: "plugin/server event_monitor.go ParseEventMonitorArgs (include, exclude: parseEventTypeList)",
			accepts: []string{"update", "update,state", "!keepalive", "!update,state", "update, state"},
			refuses: []string{"", "bogus", "update,", "update,bogus", "sent", "!", "!!keepalive", "update, ", "update, !keepalive"},
			widened: []string{" !keepalive"},
		},
		{
			command: "monitor event", key: "direction", kind: "event-direction",
			handler:   "plugin/server event_monitor.go ParseEventMonitorArgs (direction, lowered)",
			accepts:   []string{"received", "sent", "RECEIVED", "Sent"},
			canonical: map[string]string{"RECEIVED": "received", "Sent": "sent"},
			refuses:   []string{"", "both", "in"},
		},
	}
}

// censusKey is how a row and a registered key are matched. A protocol
// provider's key is keyed by the provider's canonical line, `show rib | limit
// protocol bgp | <key>`, so it never collides with the command's own key of
// the same name (spec-show-rib-14 D-5).
func censusKey(path, protocol, key string) string {
	if protocol == "" {
		return path + " | " + key
	}
	return path + " | limit protocol " + protocol + " | " + key
}

// registeredLimits answers every registered `| limit` key by censusKey.
func registeredLimits(t *testing.T, walk registryWalk) map[string]keyedLimit {
	t.Helper()
	registered := make(map[string]keyedLimit)
	for _, limit := range walk.allLimits(t) {
		at := censusKey(limit.command, limit.protocol, limit.key)
		if _, held := registered[at]; held {
			continue
		}
		registered[at] = limit
	}
	return registered
}

// checkCensusRow asserts one row against the kind its key declares.
func checkCensusRow(t *testing.T, row censusRow, limit keyedLimit) {
	t.Helper()
	at := censusKey(row.command, row.protocol, row.key)
	if limit.kind != row.kind {
		t.Fatalf("%s: the code declares kind %q, the census row holds %q", at, limit.kind, row.kind)
	}
	kind, registered := command.LookupValueKind(row.kind)
	if !registered {
		t.Fatalf("%s: value kind %q is registered by no package", at, row.kind)
	}
	if _, verdict, _ := kind.Check(kind.Example); verdict != command.ValueAccepted {
		t.Errorf("%s: kind %s refuses its own example %q", at, row.kind, kind.Example)
	}
	accepts := row.accepts
	if row.enumerated {
		if kind.Enumerate == nil {
			t.Fatalf("%s: kind %s declares no enumeration", at, row.kind)
		}
		accepts = kind.Enumerate()
	}
	for _, value := range accepts {
		canonical, verdict, _ := kind.Check(value)
		if verdict != command.ValueAccepted {
			t.Errorf("%s: kind %s refuses %q, which %s accepted", at, row.kind, value, row.handler)
			continue
		}
		if want, stated := row.canonical[value]; stated && canonical != want {
			t.Errorf("%s: kind %s answers %q for %q, want %q", at, row.kind, canonical, value, want)
		}
	}
	for _, value := range row.refuses {
		if _, verdict, _ := kind.Check(value); verdict == command.ValueAccepted {
			t.Errorf("%s: kind %s accepts %q, which %s refused", at, row.kind, value, row.handler)
		}
	}
	for _, value := range row.nowRefused {
		if _, verdict, _ := kind.Check(value); verdict == command.ValueAccepted {
			t.Errorf("%s: kind %s accepts %q, an AC-13 exception it must refuse", at, row.kind, value)
		}
	}
	for _, value := range row.widened {
		canonical, verdict, _ := kind.Check(value)
		if verdict != command.ValueAccepted {
			t.Errorf("%s: kind %s refuses %q, an AC-46 widening it must accept", at, row.kind, value)
			continue
		}
		if want, stated := row.canonical[value]; stated && canonical != want {
			t.Errorf("%s: kind %s answers %q for %q, want %q", at, row.kind, canonical, value, want)
		}
	}
}

// TestCensusKindsJudgeAsTheirHandlers asserts, per census key, that the kind
// the key declares is the row's, and that it accepts every value the key's
// handler accepted and refuses every value it refused, and each AC-13
// exception the row names.
//
// VALIDATES: AC-13, each key's kind accepts what its handler accepted, no more
// and no less, with the canonical answer the reading tables state, and the
// kind's own example is a value it accepts.
// PREVENTS: a move of the judgment from a handler to the dispatcher that
// widens or narrows what an operator may type.
func TestCensusKindsJudgeAsTheirHandlers(t *testing.T) {
	walk := readRegistryWalk(t)
	registered := registeredLimits(t, walk)
	for _, row := range censusTable() {
		at := censusKey(row.command, row.protocol, row.key)
		t.Run(at, func(t *testing.T) {
			limit, found := registered[at]
			if !found {
				t.Fatalf("%s: the census row names a | limit key no registration declares (handler before: %s)",
					at, row.handler)
			}
			checkCensusRow(t, row, limit)
		})
	}
}

// TestCensusKindsTableCoversEveryKey walks every registered `| limit` key and
// refuses one the census table holds no row for, so a key added later owes
// its row. A key a child answers through an ancestor's identical `| limit`
// operation is covered by the ancestor's row.
//
// VALIDATES: AC-13, "fails on a census key the table does not hold".
// PREVENTS: a `| limit` key whose kind no test compares with what its handler
// accepted.
func TestCensusKindsTableCoversEveryKey(t *testing.T) {
	walk := readRegistryWalk(t)
	rows := make(map[string]bool)
	for _, row := range censusTable() {
		at := censusKey(row.command, row.protocol, row.key)
		if rows[at] {
			t.Errorf("%s: the census table holds two rows", at)
		}
		rows[at] = true
	}
	var lines []string
	for _, limit := range walk.allLimits(t) {
		at := censusKey(limit.command, limit.protocol, limit.key)
		if rows[at] {
			continue
		}
		if limit.inheritedFrom != "" && rows[censusKey(limit.inheritedFrom, limit.protocol, limit.key)] {
			continue
		}
		kind := limit.kind
		if kind == "" {
			kind = "(untyped)"
		}
		lines = append(lines, at+" | "+kind+" | "+limit.channel.String())
	}
	if len(lines) == 0 {
		return
	}
	slices.Sort(lines)
	lines = slices.Compact(lines)
	t.Errorf("%d registered | limit keys have no census row (census key | kind | channel):\n%s",
		len(lines), strings.Join(lines, "\n"))
}
