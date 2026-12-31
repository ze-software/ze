//go:build ze_bgp && ze_cos && ze_lg && ze_vpp

package all

import (
	"maps"
	"slices"
	"strings"
	"testing"

	gyang "github.com/openconfig/goyang/pkg/yang"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/yang"
)

// This guard runs where every module is registered because a list's
// positional slots depend on the modules that augment it. The owner module
// supplies its own children first, followed by the augments
// (docs/architecture/config/syntax.md, "Child order"). The reviewed table
// depends on ze_cos for the ethernet, dummy, veth, bridge, and bond augments, on
// ze_bgp for the filter plugins that augment policy match, on ze_lg for
// environment/looking-glass/server, and on ze_vpp for the ze-iface-vpp-conf
// interface/wireguard source-address augment.

// positionalMeaningChangeReview is the reviewed truth for one list whose
// positional one-line entry means something else under the definition order
// than under the rule before it: the slots a positional line reached before
// and reaches now, as positionalSlots spells them, and why the change is
// accepted, with what a line written for the old order does now.
type positionalMeaningChangeReview struct {
	slots  string
	reason string
}

// positionalMeaningChangesReviewed names every list of the full build whose
// positional one-line entry means something else under the definition order
// than under the rule before it. Each reason says what a line written for the
// old order does now: refused, because a value lands on a child whose type
// rejects it or that holds no value of its own, or accepted with another
// meaning, with the line and both readings. Each value is judged against the
// child it lands on (refuseInlineSlot and validateInlineListChildValue, from
// parseListInlineEntry and setInlineLastChild). A list whose slots change and
// is not named here fails TestPositionalListOrderChangesInFullBuild, and so
// does a name here whose slots no longer change or now change differently, so
// the table cannot go stale.
//
// Census of 2026-11-18 for every entry below: a search of test/, examples/,
// docs/, etc/, website/ and internal/ (testdata and Go strings included) for
// an entry of the list written `<list> <key> <value> ...` found no Ze config
// writing a positional line for any of them, so no file changes meaning. The
// hits were set-form paths (`set interface ethernet eth9 unit 0 ...`), which
// address each value by keyword, and other daemons' configs.
var positionalMeaningChangesReviewed = map[string]positionalMeaningChangeReview{
	"container/instance/environment": {
		slots: "secret last:value -> value last:secret",
		reason: "choice env-value declares leaf value before leaf secret, so " +
			"definition order gives the first value to value where name order " +
			"gave it to secret. Accepted with another meaning: environment FOO " +
			"bar; set the masked secret under the old rule and sets the plain " +
			"value under definition order. The list arrived with the container " +
			"plugin on 2026-12-20, after definition order became the rule, and a " +
			"census of 2026-12-20 over test/, examples/, docs/, website/, deploy/ " +
			"and internal/ found no config writing a positional one-line " +
			"container environment entry",
	},
	"container/registry": {
		slots: "transport trust-anchor mirror authentication description last:source-address -> source-address transport trust-anchor mirror authentication last:description",
		reason: "uses zt:source-address stands before the list's own leaves in definition " +
			"order, so source-address takes the first positional slot while transport, " +
			"trust-anchor, mirror, authentication, and last:description shift right by one. " +
			"No repository config writes a positional one-line container registry entry",
	},
	"environment/looking-glass/server": {
		slots: "tls ip network-instance last:port -> ip port network-instance last:tls",
		reason: "The listener grouping is declared before tls. Its ip, port and " +
			"network-instance take the first three slots, and tls only takes a value " +
			"in the last slot. Refused: an old line such as server main true 127.0.0.1; " +
			"now gives the TLS flag to ip and the IP address to port. " +
			"No repository config uses this positional line. " +
			"Under the definition order, and before network-instance joined the grouping, " +
			"the third value was tls: server main 0.0.0.0 8443 false; gave tls false. The " +
			"parser now reads it as network-instance false, with tls at its default true. " +
			"The check of the whole configuration then refuses false as an instance the " +
			"config does not declare. When an instance has that name, the entry is refused " +
			"because the looking glass listens in the default instance only",
	},
	"interface/bond": {
		slots: "member mode hash-policy min-links primary primary-reselect fail-over-mac " +
			"miimon up-delay down-delay -> member mode hash-policy min-links primary " +
			"primary-reselect fail-over-mac miimon up-delay down-delay last:class-of-service",
		reason: "The CoS augment appends class-of-service after bond's own children, so it " +
			"is now the last child, where name order ended on unit (a list that holds no " +
			"inline value). The ten plain slots are the same in both orders. Refused under " +
			"name order and accepted by the parser now: a bracket at any position, which " +
			"goes to class-of-service as one string and never to member (bond bond0 " +
			"[ eth1 eth2 ]; sets class-of-service to \"[ eth1 eth2 ]\"). An eleventh plain " +
			"value lands on lacp, a container, and is refused in both orders. The list " +
			"arrived on 2026-12-21, after definition order became the rule, and a census of " +
			"2026-12-21 over test/, examples/, docs/, etc/, website/ and internal/ found no " +
			"config writing a positional one-line bond entry",
	},
	"interface/bridge": {
		slots: "stp member class-of-service description disable -> " +
			"stp member description mtu os-name disable last:class-of-service",
		reason: "The old rule puts the grouping and augment children in name order " +
			"after stp and member. Definition order puts the interface-common leaves " +
			"after stp and member, then appends the CoS leaf after the unit list. " +
			"Accepted with another meaning: bridge br0 true lan gold; sets " +
			"class-of-service under the old rule and description under definition order",
	},
	"interface/dummy": {
		slots: "class-of-service description disable -> description mtu os-name disable last:class-of-service",
		reason: "The old rule puts the grouping and augment children in name order. " +
			"Definition order puts the interface-common leaves first, then appends " +
			"the CoS leaf after the unit list. Accepted with another meaning: " +
			"dummy dum0 gold; sets class-of-service under the old rule and " +
			"description under definition order",
	},
	"interface/ethernet": {
		slots: "class-of-service description disable -> description mtu os-name disable last:class-of-service",
		reason: "The old rule puts the grouping and augment children in name order. " +
			"Definition order puts the interface-common leaves first, then appends " +
			"the CoS leaf after the unit list. Accepted with another meaning: " +
			"ethernet eth0 gold; sets class-of-service under the old rule and " +
			"description under definition order",
	},
	"interface/pppoe-client": {
		slots: "source-interface last:os-name -> source-interface last:disable",
		reason: "uses interface-common is the list's last statement, so the last child " +
			"is now the grouping's last leaf (disable) where name order ended on " +
			"os-name. Only a bracket reaches the last child: authentication, a " +
			"container, refuses a second plain value in both orders. Refused: " +
			"pppoe-client ppp0 eth0 [ wan0 ]; gave os-name the string \"[ wan0 ]\" and " +
			"now gives it to disable (type empty), which takes only true",
	},
	"interface/veth": {
		slots: "peer class-of-service description disable -> peer description mtu os-name disable last:class-of-service",
		reason: "The old rule puts the grouping and augment children in name order " +
			"after peer. Definition order puts the interface-common leaves after " +
			"peer, then appends the CoS leaf after the unit list. Accepted with " +
			"another meaning: veth veth0 veth1 gold; sets class-of-service under " +
			"the old rule and description under definition order",
	},
	"interface/wireguard": {
		slots: "listen-port fwmark private-key -> listen-port fwmark private-key last:source-address",
		reason: "The ze-iface-vpp-conf augment appends source-address after the firewall-wireguard " +
			"uses policy:source-access container leaves, so source-address is now the last child where " +
			"name order ended on unit (a list that holds no inline value). Only a bracket reaches " +
			"last:source-address; all three plain positional slots (listen-port, fwmark, private-key) " +
			"stay unchanged, and no repository config uses a bracketed positional line on interface wireguard",
	},
	"interface/xfrm": {
		slots: "if-id dev description disable mtu os-name -> if-id dev description mtu os-name disable",
		reason: "uses interface-common at its position, after if-id and dev: disable " +
			"moves after mtu and os-name, as the grouping declares it, where name " +
			"order put it before them. Refused: an old line's fourth value was for " +
			"disable (type empty, which takes only true) and now lands on mtu (uint16 " +
			"68..16000), which refuses true (xfrm xfrm0 7 eth0 ipsec true 1400 " +
			"xfrm7;); a line of three values or fewer reads the same",
	},
	"bus/hub/server": {
		slots: "secret certificate last:port -> ip port network-instance secret certificate",
		reason: "uses zt:listener is declared before secret and certificate, so ip, port " +
			"and network-instance take the first three values, where the old rule put the list's own " +
			"leaves first (secret, certificate, then the client list, which ends the " +
			"slots) and the grouping's by name after them; old last:port took only a " +
			"bracket, which port's uint16 refused. Refused for every usable old line " +
			"but one shape: its secret (32 characters at least, minTokenLength) now " +
			"lands on ip (zt:ip-address), and its certificate name on port (uint16). " +
			"Accepted with another meaning when the secret is itself an IPv6 literal " +
			"of 32 to 39 characters and the certificate, if written, a number up to " +
			"65535: server main 2001:0db8:0000:0000:0000:0000:0000:0001 443; read " +
			"secret 2001:0db8:0000:0000:0000:0000:0000:0001 and certificate 443, and " +
			"now reads ip 2001:0db8:0000:0000:0000:0000:0000:0001 and port 443 with no " +
			"secret. server main 10.0.0.1 1790; parses in both orders, but its old " +
			"reading (secret 10.0.0.1) was refused at load as shorter than 32 " +
			"characters. Under the definition order, and before network-instance joined " +
			"the grouping, the third value was secret and the fourth certificate. server " +
			"main 10.0.0.1 1790 <secret>; now gives the secret to network-instance, which " +
			"takes 1 to 15 characters while a usable secret has at least 32, so the line " +
			"is refused. The refusal does not print the value (positionalLeaf in the " +
			"config package)",
	},
	"policy/address-group": {
		slots: "cidr invert country dns dynamic external refresh-interval retry-interval source-address ttl-floor last:url -> " +
			"cidr invert country dns refresh-interval retry-interval ttl-floor url source-address dynamic last:external",
		reason: "The firewall augment appends the presence containers dynamic and external after the " +
			"address-group augment leaves (country, dns, refresh-interval, " +
			"retry-interval, ttl-floor, url, source-address), where name order placed dynamic and external " +
			"between dns and refresh-interval. Refused: an address-group accepts at most one " +
			"source (cidr, country, dns, url, dynamic, or external), so any positional line " +
			"populating multiple source slots is refused at verify; no repository " +
			"config writes a positional one-line policy address-group",
	},
	"network/instance/static/route": {
		slots: "description metric distance tag blackhole last:reject -> description metric distance tag last:reject",
		reason: "the list is the grouping of static/table/route in a network instance, so its " +
			"slots differ from the old rule as they do there. Nobody wrote it under the old " +
			"rule: the list came after the definition order",
	},
	"routing/table/static/route": {
		slots: "description metric distance tag blackhole last:reject -> description metric distance tag",
		reason: "augment \"/rt:routing/rt:table\" uses static-routes and appends case local " +
			"(a non-presence container) to choice action after reject. Under the old " +
			"name-sorted rule blackhole took the fifth value, next ended the slots, " +
			"and reject stood last; under definition order next comes fifth and ends " +
			"the slots after tag, while local replaces reject as the last child " +
			"without taking a scalar value. Refused: an old line's fifth value or " +
			"bracketed last value now lands on next or local, neither of which holds " +
			"a scalar value; a line of four values or fewer reads the same, and no " +
			"repository config writes a positional one-line routing table static route",
	},
	"static/table/route": {
		slots: "description metric distance tag blackhole last:reject -> description metric distance tag last:reject",
		reason: "choice action declares case forward (container next), then discard " +
			"(the presence container blackhole), then unreachable (the presence " +
			"container reject); the old rule expanded the cases by name, so blackhole " +
			"took the fifth value and next ended the slots. Under the definition order " +
			"next comes fifth and ends the slots after tag; reject is the last child in " +
			"both orders. Refused: an old line's fifth value set blackhole (route " +
			"10.0.0.0/8 lab 10 1 7 drop;) and now lands on next, a container, which " +
			"holds no value of its own; a line of four values or fewer, or one whose " +
			"bracket goes to reject, reads the same",
	},
	"environment/ntp/server": {
		slots: "address network-instance last:source-address -> address source-address last:network-instance",
		reason: "network-instance was appended after uses zt:source-address on environment ntp server; " +
			"the old rule ordered grouped leaves behind direct children, whereas definition order " +
			"keeps source-address before network-instance so existing positional entries do not shift",
	},
	"system/authentication/tacacs/server": {
		slots: "port key network-instance last:source-address -> port key source-address last:network-instance",
		reason: "network-instance was appended after uses zt:source-address on tacacs server; " +
			"the old rule ordered grouped leaves behind direct children, whereas definition order " +
			"keeps source-address before network-instance so existing positional entries do not shift",
	},
	"system/log/syslog/host": {
		slots: "port facility network-instance last:source-address -> port source-address facility last:network-instance",
		reason: "uses zt:source-address stands between port and facility and network-instance was appended " +
			"after facility; definition order preserves port, source-address, and facility ahead of network-instance",
	},
	"system/rir/delegation-source": {
		slots: "url file source-address last:verify-md5 -> url source-address file last:verify-md5",
		reason: "uses zt:source-address stands before the address-group augment leaves (file, verify-md5), " +
			"so source-address takes the second slot ahead of file in definition order while verify-md5 remains " +
			"last. No repository config writes a positional one-line system rir delegation-source entry",
	},
}

// sharedListSlots pins, for each list that takes some of its children from a
// grouping placed among its own leaves, the slots a positional one-line entry
// reaches. Each value but listenerSlots was read from the YANG as it stood before
// those children moved into groupings (commit 5916dd6dc3). The previous-order rule puts every
// grouped child after the list's own, so the census reports these lists although no
// line changed meaning. Moving a uses statement, or a leaf inside its grouping,
// fails here with the list named.
//
// relay-profile, which gives the hub rights on this device, joined bus/hub/client
// after its other leaves. Values one to five keep their child. A sixth value and
// any after it, or a bracket, went to ca, whose pattern refused them, and now go
// to relay-profile as one string.
var sharedListSlots = map[string]string{
	"bfd/multi-hop-session":                                              "peer local network-instance min-ttl profile last:shutdown",
	"bfd/single-hop-session":                                             "peer local interface network-instance profile last:shutdown",
	"bgp/bmp/sender/collector":                                           "address port source-address last:network-instance",
	"bgp/group/bus/send/message":                                         "to",
	"bgp/group/peer/bus/send/message":                                    "to",
	"bgp/group/peer/session/capability/add-path/family":                  addPathSlots,
	"bgp/group/session/capability/add-path/family":                       addPathSlots,
	"bgp/peer/bus/send/message":                                          "to",
	"bgp/peer/session/capability/add-path/family":                        addPathSlots,
	"bgp/rpki/cache-server":                                              "port preference source-address trusted-network tls last:network-instance",
	"bgp/route-server/bus/send/message":                                  "to",
	"bus/endpoint":                                                       "internal process external network-instance encoding delivery-queue-max rib receive last:send",
	"bus/endpoint/send/message":                                          "to",
	"bus/hub/client":                                                     "address port secret source-address ca last:relay-profile",
	"bus/participant":                                                    "rib receive last:send",
	"bus/participant/send/message":                                       "to",
	"environment/api-server/grpc/server":                                 listenerSlots,
	"environment/api-server/rest/server":                                 listenerSlots,
	"environment/bmp/server":                                             listenerSlots,
	"environment/gnmi/server":                                            listenerSlots,
	"environment/l2tp/server":                                            listenerSlots,
	"environment/mcp/server":                                             listenerSlots,
	"environment/ssh/server":                                             listenerSlots,
	"environment/web/server":                                             listenerSlots,
	"flow-export/collector":                                              flowCollectorSlots,
	"service/as112/ipv4-anycast-listener":                                listenerSlots,
	"service/as112/ipv6-anycast-listener":                                listenerSlots,
	"service/dns-resolver/listener":                                      listenerSlots,
	"service/geodns/listener":                                            listenerSlots,
	"telemetry/prometheus/server":                                        listenerSlots,
	"interface/bond/unit":                                                interfaceUnitSlots,
	"interface/bond/unit/ipv4/vrrp/group":                                vrrpIPv4Slots,
	"interface/bond/unit/ipv6/vrrp/group":                                vrrpIPv6Slots,
	"interface/bridge/unit":                                              interfaceUnitSlots,
	"interface/bridge/unit/ipv4/vrrp/group":                              vrrpIPv4Slots,
	"interface/bridge/unit/ipv6/vrrp/group":                              vrrpIPv6Slots,
	"interface/dummy/unit":                                               interfaceUnitSlots,
	"interface/dummy/unit/ipv4/vrrp/group":                               vrrpIPv4Slots,
	"interface/dummy/unit/ipv6/vrrp/group":                               vrrpIPv6Slots,
	"interface/ethernet/unit":                                            interfaceUnitSlots,
	"interface/ethernet/unit/ipv4/vrrp/group":                            vrrpIPv4Slots,
	"interface/ethernet/unit/ipv6/vrrp/group":                            vrrpIPv6Slots,
	"interface/loopback/unit":                                            interfaceUnitSlots,
	"interface/tunnel/unit":                                              interfaceUnitSlots,
	"interface/veth/unit":                                                interfaceUnitSlots,
	"interface/veth/unit/ipv4/vrrp/group":                                vrrpIPv4Slots,
	"interface/veth/unit/ipv6/vrrp/group":                                vrrpIPv6Slots,
	"interface/wireguard/unit":                                           interfaceUnitSlots,
	"interface/xfrm/unit":                                                interfaceUnitSlots,
	"isis/key-chains/key":                                                "algorithm secret",
	"l2tp/auth/radius/server":                                            "address port accounting-port key require-message-authenticator source-address last:source-listener",
	"mrt/routes/geo/peer":                                                geoPeerSlots,
	"network/instance/bgp/group/bus/send/message":                        "to",
	"network/instance/bgp/group/peer/bus/send/message":                   "to",
	"network/instance/bgp/group/peer/session/capability/add-path/family": addPathSlots,
	"network/instance/bgp/group/session/capability/add-path/family":      addPathSlots,
	"network/instance/bgp/peer/bus/send/message":                         "to",
	"network/instance/bgp/peer/session/capability/add-path/family":       addPathSlots,
	"network/instance/isis/key-chains/key":                               "algorithm secret",
	"network/instance/ospf/address-family/ipv4-multicast/areas/area/virtual-link": ospfVirtualLinkSlots,
	"network/instance/ospf/address-family/ipv4-multicast/interfaces/interface":    ospfInterfaceSlots,
	"network/instance/ospf/address-family/ipv4-unicast/areas/area/virtual-link":   ospfVirtualLinkSlots,
	"network/instance/ospf/address-family/ipv4-unicast/interfaces/interface":      ospfInterfaceSlots,
	"network/instance/ospf/address-family/ipv6-multicast/areas/area/virtual-link": ospfVirtualLinkSlots,
	"network/instance/ospf/address-family/ipv6-multicast/interfaces/interface":    ospfInterfaceSlots,
	"network/instance/ospf/address-family/ipv6-unicast/areas/area/virtual-link":   ospfVirtualLinkSlots,
	"network/instance/ospf/address-family/ipv6-unicast/interfaces/interface":      ospfInterfaceSlots,
	"network/instance/ospf/address-family/ipv6/areas/area/virtual-link":           ospfVirtualLinkSlots,
	"network/instance/ospf/address-family/ipv6/interfaces/interface":              ospfInterfaceSlots,
	"network/instance/ospf/areas/area":                                            "area-type no-summary default-cost",
	"network/instance/ospf/areas/area/virtual-link":                               ospfVirtualLinkSlots,
	"network/instance/ospf/interfaces/interface":                                  ospfInterfaceSlots,
	"network/instance/ospf/key-chains/key":                                        "algorithm secret",
	"ospf/address-family/ipv4-multicast/areas/area":                               "area-type",
	"ospf/address-family/ipv4-multicast/areas/area/virtual-link":                  ospfVirtualLinkSlots,
	"ospf/address-family/ipv4-multicast/interfaces/interface":                     ospfInterfaceSlots,
	"network/instance/static/route/next/hop":                                      staticHopSlots,
	"ospf/address-family/ipv4-unicast/areas/area":                                 "area-type",
	"ospf/address-family/ipv4-unicast/areas/area/virtual-link":                    ospfVirtualLinkSlots,
	"ospf/address-family/ipv4-unicast/interfaces/interface":                       ospfInterfaceSlots,
	"ospf/address-family/ipv6-multicast/areas/area":                               "area-type",
	"ospf/address-family/ipv6-multicast/areas/area/virtual-link":                  ospfVirtualLinkSlots,
	"ospf/address-family/ipv6-multicast/interfaces/interface":                     ospfInterfaceSlots,
	"ospf/address-family/ipv6-unicast/areas/area":                                 "area-type",
	"ospf/address-family/ipv6-unicast/areas/area/virtual-link":                    ospfVirtualLinkSlots,
	"ospf/address-family/ipv6-unicast/interfaces/interface":                       ospfInterfaceSlots,
	"ospf/address-family/ipv6/areas/area":                                         "area-type",
	"ospf/address-family/ipv6/areas/area/virtual-link":                            ospfVirtualLinkSlots,
	"ospf/address-family/ipv6/interfaces/interface":                               ospfInterfaceSlots,
	"ospf/areas/area":                                  "area-type no-summary default-cost",
	"ospf/areas/area/virtual-link":                     ospfVirtualLinkSlots,
	"ospf/interfaces/interface":                        ospfInterfaceSlots,
	"ospf/key-chains/key":                              "algorithm secret",
	"network/instance/redistribute/destination/import": "filters last:final",
	"redistribute/destination/import":                  "filters last:final",
	"routing/table/static/route/next/hop":              staticHopSlots,
	"static/table/route/next/hop":                      staticHopSlots,
	"system/authentication/radius/server":              "port key require-message-authenticator source-address last:network-instance",
}

const (
	addPathSlots       = "direction last:mode"
	flowCollectorSlots = "address port source-address max-datagram-size protocol polling-interval " +
		"template-refresh sub-agent-id observation-domain last:agent-address"
	geoPeerSlots = "latitude longitude retransmission-allowed retention-years ruleset-reference " +
		"note-well last:non-technical-measures"
	interfaceUnitSlots = "vlan-id description disable route-priority sysctl-profile"
	// listenerSlots is a list whose leaves all come from the grouping listener.
	// Its first two values are the ones it had before network-instance joined
	// the grouping, so a line of two values keeps its meaning.
	listenerSlots        = "ip port last:network-instance"
	ospfInterfaceSlots   = "area enabled network-type cost hello-interval dead-interval poll-interval priority"
	ospfVirtualLinkSlots = "hello-interval dead-interval retransmit-interval last:transmit-delay"
	staticHopSlots       = "interface weight last:bfd"
	vrrpIPv4Slots        = "vrid virtual-address priority preempt preempt-delay-seconds " +
		"advertise-interval-milliseconds version checksum accept-mode"
	vrrpIPv6Slots = "vrid virtual-address priority preempt preempt-delay-seconds " +
		"advertise-interval-milliseconds accept-mode"
)

// TestPositionalListOrderChangesInFullBuild: every keyed list of the full
// build that reads its one-line entry by slot (parseListInlineEntry; a list
// with a ze:row-codec hands the line to its codec instead), sends each value of such a line to the same child
// under the definition order as under the rule it replaced, or is named in
// positionalMeaningChangesReviewed with exactly the slots it changes, or is
// pinned in sharedListSlots to the slots it had before a grouping. The lists of
// listenerSlots are the exception: they always took their leaves from the
// grouping, and had "ip last:port" before network-instance joined it. Method:
// walk the production schema beside goyang entries rebuilt independently
// from the selected modules' exact YANG, then derive each list's previous order
// from those entries
// (previousListOrder, across every module that defines the list), and compare
// the slots a positional line reaches in each order (positionalSlots), asking
// the parser which children take a value (slotProbe).
//
// VALIDATES: A-1, R-3, D-6 of spec-config-yang-definition-order, over the
// modules a full build carries.
// PREVENTS: a positional line silently read into other leaves, after this
// change or after a later YANG edit or a new augmenting plugin, with no list
// reviewed.
func TestPositionalListOrderChangesInFullBuild(t *testing.T) {
	probe := newSlotProbe(t)
	schema, err := config.YANGSchema()
	if err != nil {
		t.Fatalf("YANGSchema: %v", err)
	}
	resolved, err := yang.DefaultLoader()
	if err != nil {
		t.Fatalf("DefaultLoader: %v", err)
	}
	roots := positionalReferenceRoots(t, resolved)

	changed := map[string]string{}
	for _, name := range schema.Children() {
		probe.meaningChanges(schema.Get(name), definersOf(roots, name), name, changed)
	}
	for _, path := range slices.Sorted(maps.Keys(sharedListSlots)) {
		node, lookupErr := schema.Lookup(path)
		if lookupErr != nil {
			if _, declaredErr := schema.LookupDeclared(path); declaredErr == nil {
				continue // pruned for this system, as below
			}
			t.Errorf("%s: sharedListSlots names it and the schema does not hold it: %v", path, lookupErr)
			continue
		}
		list, isList := node.(*config.ListNode)
		if !isList {
			t.Errorf("%s: sharedListSlots names it and it is not a list", path)
			continue
		}
		if got := strings.Join(probe.positionalSlots(list, list.Children()), " "); got != sharedListSlots[path] {
			t.Errorf("%s: a positional line reaches %q, sharedListSlots pins %q", path, got, sharedListSlots[path])
		}
	}
	for _, path := range slices.Sorted(maps.Keys(changed)) {
		if _, pinned := sharedListSlots[path]; pinned {
			continue
		}
		review, named := positionalMeaningChangesReviewed[path]
		if !named {
			t.Errorf("%s: positional slots change (%s) and positionalMeaningChangesReviewed does not name it", path, changed[path])
			continue
		}
		if review.slots != changed[path] {
			t.Errorf("%s: positional slots change as %q, the review states %q", path, changed[path], review.slots)
		}
	}
	for _, path := range slices.Sorted(maps.Keys(positionalMeaningChangesReviewed)) {
		// A reviewed list the YANG declares for another system is not judged
		// here: pppoe-client and xfrm carry ze:os "linux", so the schema of
		// any other system prunes them. Only that case is skipped, a path
		// Lookup misses and LookupDeclared still resolves; a path no module
		// declares falls through and fails below, so the table cannot go stale.
		if _, lookupErr := schema.Lookup(path); lookupErr != nil {
			if _, declaredErr := schema.LookupDeclared(path); declaredErr == nil {
				continue
			}
		}
		if _, found := changed[path]; !found {
			t.Errorf("%s: positionalMeaningChangesReviewed names it, but its positional slots no longer change", path)
		}
	}
}

// positionalReferenceRoots resolves the shipped source texts independently of
// the compiled reader. The old ordering algorithm reads those raw statements
// and dirs so it can still catch a compiler change that misplaces a child.
func positionalReferenceRoots(t *testing.T, resolved *yang.Resolved) []*gyang.Entry {
	t.Helper()
	parsed := gyang.NewModules()
	seen := map[string]bool{}
	for _, name := range resolved.ModuleNames() {
		module, found := resolved.Module(name)
		if !found {
			t.Fatalf("selected module %s is missing", name)
		}
		haveMain := false
		for _, source := range module.Sources {
			if source.Name == name {
				// The linked participant module renders its main source
				// on request; its declaration only holds the source name.
				main, found := resolved.ModuleSource(name)
				if !found {
					t.Fatalf("selected module %s has no main source", name)
				}
				source = main
				haveMain = true
			}
			if source.Text == "" {
				t.Fatalf("selected module %s source %s has no text", name, source.File)
			}
			if seen[source.Text] {
				continue
			}
			if err := parsed.Parse(source.Text, source.File); err != nil {
				t.Fatalf("parse selected source %s: %v", source.File, err)
			}
			seen[source.Text] = true
		}
		if !haveMain {
			t.Fatalf("selected module %s has no main source", name)
		}
	}
	if failures := parsed.Process(); len(failures) != 0 {
		t.Fatalf("resolve selected sources for positional comparison: %v", failures)
	}

	var roots []*gyang.Entry
	for _, name := range resolved.ConfModuleNames() {
		module := parsed.Modules[name]
		if module == nil {
			t.Fatalf("selected conf module %s is missing from the reference", name)
		}
		roots = append(roots, gyang.ToEntry(module))
	}
	return roots
}

// slotRefusal is the text refuseInlineSlot (config/parser_list.go) gives a
// one-line value that lands on a child holding no value of its own.
const slotRefusal = "which holds no value of its own"

// slotProbe asks the parser whether a one-line list entry may give a child a
// value, so the test reads that rule from its one producer
// (inlineSlotTakesValue, behind refuseInlineSlot) instead of a copy. Answers
// are cached per node. Not safe for concurrent use.
type slotProbe struct {
	t     *testing.T
	takes map[config.Node]bool
}

// newSlotProbe answers a probe whose reading of the parser is checked first:
// a plain container must be refused and a string leaf accepted, so a reworded
// refusal fails here instead of reading every child as taking a value.
func newSlotProbe(t *testing.T) *slotProbe {
	t.Helper()
	probe := &slotProbe{t: t, takes: map[config.Node]bool{}}
	if probe.takesValue("block", config.Container()) {
		t.Fatalf("a one-line value on a plain container is no longer refused with %q: refuseInlineSlot changed", slotRefusal)
	}
	if !probe.takesValue("text", config.Leaf(config.TypeString)) {
		t.Fatalf("a one-line value on a string leaf is refused with %q", slotRefusal)
	}
	return probe
}

// takesValue answers whether child, named name, takes the value of a one-line
// list entry: a one-child list holding it parses `probe k x;`, and the parser
// refuses x with slotRefusal exactly when the child holds no value of its own.
// A parse, or a refusal of x by the child's own type, is a slot that takes a
// value.
func (p *slotProbe) takesValue(name string, child config.Node) bool {
	if takes, known := p.takes[child]; known {
		return takes
	}
	schema := config.NewSchema()
	schema.Define("probe", config.List(config.TypeString, config.Field(name, child)))
	_, err := config.NewParser(schema).Parse("probe k x;")
	takes := err == nil || !strings.Contains(err.Error(), slotRefusal)
	p.takes[child] = takes
	return takes
}

// meaningChanges records, under its path, every keyed list at or under node
// whose positional slots differ between the previous order and Children().
// definers are the goyang entries that define node, in module-name order
// (more than one where two -conf modules define the same node). Recursion is
// bounded by the schema's depth.
func (p *slotProbe) meaningChanges(node config.Node, definers []*gyang.Entry, path string, changed map[string]string) {
	lister, ok := node.(interface {
		Children() []string
		Get(name string) config.Node
	})
	if !ok {
		return
	}
	// A list with a registered row codec never reads its one-line entry by
	// slot: parseListInlineEntry hands the whole tail to the codec
	// (parseCodecRow), so neither order reaches any child and no line
	// changes meaning. Its children are still walked below.
	if list, isList := node.(*config.ListNode); isList && list.KeyName != "" && list.RowCodec == "" && len(definers) > 0 {
		before := p.positionalSlots(list, previousListOrder(definers, list))
		after := p.positionalSlots(list, list.Children())
		if !slices.Equal(before, after) {
			changed[path] = strings.Join(before, " ") + " -> " + strings.Join(after, " ")
		}
	}
	for _, name := range lister.Children() {
		p.meaningChanges(lister.Get(name), definersOf(definers, name), config.AppendPath(path, name), changed)
	}
}

// positionalSlots answers the children the values of a positional line land
// on, for a list whose children come in order, as parseListInlineEntry
// assigns them: one value to each child before the last while each takes a
// value (the first that does not refuses the line), and the rest, or a
// bracket, to the last child, marked "last:", when it takes a value. Two
// orders with equal slots read every positional line alike.
func (p *slotProbe) positionalSlots(list *config.ListNode, order []string) []string {
	if len(order) == 0 {
		return nil
	}
	var slots []string
	for _, name := range order[:len(order)-1] {
		if !p.takesValue(name, list.Get(name)) {
			break
		}
		slots = append(slots, name)
	}
	if last := order[len(order)-1]; p.takesValue(last, list.Get(last)) {
		slots = append(slots, "last:"+last)
	}
	return slots
}

// previousListOrder answers the child order the converter gave a list before
// the definition order. Each definer, in module-name order, contributed its
// children by that rule (the deleted yangChildOrder and flattenChoiceCases):
// the leaf, leaf-list, container, list, choice and anyxml statements of the
// list's own statement in source order, then every other child (from a `uses`
// or an `augment`) by name; the key left out; a choice expanded case by case
// by name, each case's nodes by name. A later definer's children followed
// those of the earlier ones, a name already present keeping its place, as
// Schema.Define merges them (mergeNode). Children the schema pruned (ze:os)
// are left out, as Children() leaves them.
func previousListOrder(definers []*gyang.Entry, list *config.ListNode) []string {
	var order []string
	for _, entry := range definers {
		for _, name := range previousDefinerOrder(entry) {
			if !slices.Contains(order, name) {
				order = append(order, name)
			}
		}
	}
	return slices.DeleteFunc(order, func(name string) bool { return list.Get(name) == nil })
}

// previousDefinerOrder answers the children one module's entry for a list
// contributed under the rule previousListOrder describes.
func previousDefinerOrder(entry *gyang.Entry) []string {
	var names []string
	seen := map[string]bool{}
	if entry.Node != nil {
		for _, sub := range entry.Node.Statement().SubStatements() {
			if !slices.Contains([]string{"leaf", "leaf-list", "container", "list", "choice", "anyxml"}, sub.Keyword) {
				continue
			}
			if seen[sub.Argument] || entry.Dir[sub.Argument] == nil {
				continue
			}
			seen[sub.Argument] = true
			names = append(names, sub.Argument)
		}
	}
	var rest []string
	for name := range entry.Dir {
		if !seen[name] {
			rest = append(rest, name)
		}
	}
	slices.Sort(rest)
	var order []string
	for _, name := range append(names, rest...) {
		if name == entry.Key {
			continue
		}
		if child := entry.Dir[name]; child.IsChoice() {
			order = append(order, previousChoiceOrder(child)...)
			continue
		}
		order = append(order, name)
	}
	return order
}

// previousChoiceOrder answers the data nodes of a choice as the deleted
// flattenChoiceCases did: cases by name, each case's nodes by name, a nested
// choice the same way. Recursion is bounded by the schema's depth.
func previousChoiceOrder(choice *gyang.Entry) []string {
	var order []string
	for _, caseName := range slices.Sorted(maps.Keys(choice.Dir)) {
		member := choice.Dir[caseName]
		if !member.IsCase() {
			order = append(order, caseName)
			continue
		}
		for _, name := range slices.Sorted(maps.Keys(member.Dir)) {
			if inner := member.Dir[name]; inner.IsChoice() {
				order = append(order, previousChoiceOrder(inner)...)
				continue
			}
			order = append(order, name)
		}
	}
	return order
}

// definersOf answers, for each block of blocks holding a child name, that
// child's entry, looking through choices and cases as the schema flattens
// them; a block that holds none is skipped.
func definersOf(blocks []*gyang.Entry, name string) []*gyang.Entry {
	var out []*gyang.Entry
	for _, block := range blocks {
		if child := childEntry(block, name); child != nil {
			out = append(out, child)
		}
	}
	return out
}

// childEntry answers the data node name of block, a direct child or one
// inside a case of one of its choices. Recursion is bounded by the schema's
// depth.
func childEntry(block *gyang.Entry, name string) *gyang.Entry {
	if child := block.Dir[name]; child != nil && !child.IsChoice() {
		return child
	}
	for _, member := range block.Dir {
		if !member.IsChoice() {
			continue
		}
		for _, inCase := range member.Dir {
			if inCase.IsCase() {
				if child := childEntry(inCase, name); child != nil {
					return child
				}
				continue
			}
			if inCase.Name == name {
				return inCase
			}
		}
	}
	return nil
}
