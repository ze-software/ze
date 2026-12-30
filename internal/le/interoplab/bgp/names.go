// Design: docs/architecture/testing/interop.md -- the names, addresses, and
// output tokens the interop scenarios share.
// Related: checkers.go, check_extras.go -- the scenario tables that read them.
package bgp

import (
	"path/filepath"

	"github.com/ze-software/ze/internal/le/linuxle"
)

// Peers. A name is the container's role in a scenario lab. It is the
// PeerConfig name, the stem of the container name, and the peer argument that
// Exec, Query, Logs, Pause, and Unpause take.
const (
	peerFRR        = "frr"
	peerBIRD       = "bird"
	peerGoBGP      = "gobgp"
	peerBMP        = "bmp"
	peerRPKI       = "rpki"
	peerInject     = "inject"
	peerSpeaker    = "speaker"
	peerSpeaker2   = "speaker2"
	peerSpeaker3   = "speaker3"
	peerKeepalived = "keepalived"
	peerStayRTR    = "stayrtr"
	// peerStayRTRStandby is the less-preferred of two StayRTR caches, served
	// from the scenario's vrps-standby.json with the stayrtr image.
	peerStayRTRStandby = "stayrtr-standby"
	peerPMACCT         = "pmacct"
	peerDnsmasq        = "dnsmasq"
	peerDnsmasqB       = "dnsmasq-b"
	peerKea            = "kea"
	// peerZePeer is a second Ze daemon, started from the scenario's
	// ze-peer.conf, for a scenario no third-party daemon can serve.
	peerZePeer = "ze-peer"
)

// birdLabVersion is what `birdc show status` prints for the BIRD the lab builds.
// It MUST match BIRD_VERSION in test/interop/Dockerfile.bird: a checker that
// relies on BIRD source read at that tag refuses any other version.
const birdLabVersion = "BIRD 3.4.1"

// Programs a scenario runs inside a peer container. cmdGoBGP has the spelling
// of peerGoBGP and names a different thing: the client binary, not the
// container it runs in.
const (
	cmdVtysh = "vtysh"
	cmdBirdc = "birdc"
	cmdGoBGP = "gobgp"
	cmdCat   = "cat"
	cmdPing  = "ping"
	// birdcShowProtocols is the birdc argument that lists every protocol with
	// its state, where a check reads that a BGP session is Established.
	birdcShowProtocols = "show protocols"
	// cmdSleep keeps a container's entrypoint alive, or holds a scenario step
	// for a fixed time. cmdDHCPCD is the DHCPv4 client a client peer runs.
	cmdSleep  = "sleep"
	cmdDHCPCD = "dhcpcd"
	// cmdSha256sum, cmdTcpdump and cmdBase64 record a binary's identity, stop a
	// capture and carry its octets out of the container as text.
	cmdSha256sum = "sha256sum"
	cmdTcpdump   = "tcpdump"
	cmdBase64    = "base64"
	// evidenceZeBinarySHA256 is the evidence key that records the sha256sum
	// line of the Ze binary a capture ran.
	evidenceZeBinarySHA256 = "ze-binary-sha256"
	// flagVersion asks a program for the version line the evidence records.
	flagVersion = "--version"
	// zeBinaryPath is where the Ze image installs the daemon binary, and
	// frrConfigPath where an FRR container reads its rendered config.
	zeBinaryPath  = "/usr/local/bin/ze"
	frrConfigPath = "/etc/frr/frr.conf"
	// leBinary is the entrypoint of a harness peer. leTestWord or leMockWord is
	// the first word of its command: a harness program answers as
	// `le test <name>`, and a mock server as `le mock <name>`.
	leBinary   = linuxle.Name
	leTestWord = "test"
	leMockWord = "mock"
)

// signalTERM is the graceful-shutdown signal an opSignal step sends a peer. It
// is the signal every ze shutdown path runs under, so a scenario asserting what
// ze emits on the way down sends this one and never KILL.
const (
	signalTERM = "TERM"
	// signalHUP asks ze to re-read its config file, which is how a scenario
	// changes ze mid-run (prepare.go, ze-reload.conf).
	signalHUP = "HUP"
)

// vtysh commands. FRR takes one after each -c flag.
const (
	frrConfigureTerminal          = "configure terminal"
	frrAddressFamilyIPv4Unicast   = "address-family ipv4 unicast"
	frrShowBFDPeers               = "show bfd peers"
	frrShowISISDatabase           = "show isis database"
	frrShowISISNeighbor           = "show isis neighbor"
	frrShowOSPFDatabase           = "show ip ospf database"
	frrShowOSPFDatabaseNetwork    = "show ip ospf database network"
	frrShowOSPFDatabaseOpaqueArea = "show ip ospf database opaque-area"
	frrShowOSPFDatabaseRouter     = "show ip ospf database router"
	frrShowOSPFNeighbor           = "show ip ospf neighbor"
	frrShowOSPF6Database          = "show ipv6 ospf6 database"
	frrShowOSPF6DatabaseRouter    = "show ipv6 ospf6 database router"
	frrShowOSPF6Neighbor          = "show ipv6 ospf6 neighbor"
	frrShowOSPF6Route             = "show ipv6 route ospf6"
	frrShowZeNeighborJSON         = "show bgp neighbor " + zeLabAddress + " json"
	frrShowAS112PrefixJSON        = "show bgp ipv4 unicast " + as112DirectDelegationPrefix + " json"
)

// FRR 10.7.1's neighbor JSON names the Role it received as remoteRole, and
// bgp_get_name_by_role (bgpd/bgpd.c) prints ROLE_UNDEFINED, no Role received,
// as "undefined".
const (
	frrRemoteRoleKey = "remoteRole"
	frrRoleUndefined = "undefined"
)

// birdc commands. The whole table is what an absence assertion reads, because
// BIRD answers a lookup for a network it does not hold with "Network not
// found" and birdc exits 1.
const (
	birdShowRoute    = "show route"
	birdShowRouteAll = "show route all"
)

// The FRR log file inside the FRR container.
const frrLogPath = "/tmp/frr.log"

// Address families, as FRR spells one in an operation and as the gobgp client
// spells one after -a.
const (
	frrFamilyIPv4VPN        = "ipv4 vpn"
	frrFamilyIPv6Unicast    = "ipv6 unicast"
	gobgpFamilyIPv4         = "ipv4"
	gobgpFamilyIPv4Flowspec = "ipv4-flowspec"
	gobgpFamilyIPv4MUP      = "ipv4-mup"
)

// The gobgp client names no SR Policy family after -a in any release, so an
// SR Policy RIB is read with gobgp-paths, the gRPC ListPath reader
// test/interop/Dockerfile.gobgp builds, which takes a numeric AFI and SAFI
// and prints each path's NLRI and attributes through GoBGP's own String().
// BGP-LS (AFI 16388 / SAFI 71) and Route Target membership (SAFI 132) are read
// the same way, so the checker matches the NLRI GoBGP decoded rather than the
// client's table layout.
const (
	cmdGoBGPPaths     = "gobgp-paths"
	gobgpAFIIPv4      = "1"
	gobgpAFIIPv6      = "2"
	gobgpAFIBGPLS     = "16388"
	gobgpSAFIBGPLS    = "71"
	gobgpSAFISRPolicy = "73"
	gobgpSAFIRTC      = "132"
)

// gobgp client words.
const (
	gobgpGlobal   = "global"
	gobgpRIB      = "rib"
	gobgpAdd      = "add"
	gobgpNeighbor = "neighbor"
	gobgpNextHop  = "nexthop"
	gobgpOrigin   = "origin"
)

// gobgpRoleCapabilityReceived is the line `gobgp neighbor <addr>` prints for
// the RFC 9234 Role capability (code 9) when only the peer sent it. GoBGP
// implements no Role capability (v3.31.0 and v4.10.0 alike), so it names the
// code through BGPCapabilityCode.String and marks it received, not advertised.
const gobgpRoleCapabilityReceived = "UnknownCapability(9):\treceived"

// gobgpDetailEstablished is the state line `gobgp neighbor <addr>` prints for
// an established session. v4.10.0 prints the API enum name
// (cmd/gobgp/neighbor.go: `BGP state = %s` of p.State.SessionState), so the
// detail view no longer carries the word "Established" that v3.31.0 printed.
const gobgpDetailEstablished = "BGP state = SESSION_STATE_ESTABLISHED"

// ip(8) words. The scenarios break and restore a link, read an address, and
// read the IPsec state with them.
// enumeration: exempt (the lab permits these iproute2 operations; these words do not declare Ze CLI verbs)
const (
	containerInterface = "eth0"
	ipActionAdd        = "add"
	ipActionReplace    = "replace"
	ipActionSet        = "set"
	ipFamilyInet       = "inet"
	ipFamilyInet6      = "inet6"
	ipFamilyMPLS       = "mpls"
	ipActionShow       = "show"
	ipObjectAddr       = "addr"
	ipObjectAddress    = "address"
	ipObjectLink       = "link"
	ipObjectRoute      = "route"
	ipObjectXfrm       = "xfrm"
	ipOptionDevice     = "dev"
	ipOptionExact      = "exact"
	// ipLinkAddress is the link-layer (MAC) address attribute of
	// `ip link add` and `ip link set`, not the address object.
	ipLinkAddress = "address"
	ipScopeLink   = "link"
	linkDown      = "down"
)

const (
	cmdShowStatus          = "show status"
	zeOSPFv3IPv4AF         = `"address-family": "ipv4-unicast"`
	zeOSPFv3IPv4InstanceID = `"instance-id": 64`
)

// nft command words. The GTSM scenario counts a rejected segment with them, the
// flowspec scenario reads the ruleset ze lowered, and the BFD scenario drops
// ze's BFD Control traffic.
const (
	cmdNft           = "nft"
	nftActionAdd     = "add"
	nftActionDelete  = "delete"
	nftActionList    = "list"
	nftFamilyInet    = "inet"
	nftFieldDaddr    = "daddr"
	nftObjectChain   = "chain"
	nftObjectRule    = "rule"
	nftObjectRuleset = "ruleset"
	nftObjectTable   = "table"
)

// The BFD failover scenario drops ze's inbound BFD Control packets (RFC 5881
// Section 4, UDP destination port 3784) in this nft table of ze's container.
const (
	bfdLabTable    = "bfdlab"
	bfdLabChain    = "input"
	bfdControlPort = "3784"
	nftProtocolUDP = "udp"
)

// Docker arguments.
const (
	capabilityNetAdmin   = "NET_ADMIN"
	capabilityNetRaw     = "NET_RAW"
	dockerEntrypointFlag = "--entrypoint"

	// zeMountedConfig is where every scenario's ze.conf lands in the ze
	// container. zeMountedReloadConfig is the optional second config a
	// reload scenario swaps in, and zeRunningConfig is the writable copy ze
	// actually reads when a scenario carries one (prepare.go).
	// zeConfigFile is every scenario's ze config, and zeReloadConfigFile the
	// optional second one a reload scenario swaps in mid-run.
	zeConfigFile       = "ze.conf"
	zeReloadConfigFile = "ze-reload.conf"
	// zePeerConfigFile is the optional config of a second Ze daemon (peerZePeer).
	zePeerConfigFile = "ze-peer.conf"

	// frrConfigFile is the primary FRR peer's config, and speakerArgsFile and
	// speaker2ArgsFile the argument files of the two harness speakers. Each
	// is optional in a scenario directory.
	frrConfigFile    = "frr.conf"
	speakerArgsFile  = "speaker-args"
	speaker2ArgsFile = "speaker2-args"
	speaker3ArgsFile = "speaker3-args"

	zeMountedConfig       = "/etc/ze/bgp.conf"
	zeMountedReloadConfig = "/etc/ze/reload.conf"
	zeRunningConfig       = "/run/ze.conf"

	// zeStepReloadConfigPattern matches the further reload configs of a
	// scenario that reloads more than once, beside ze-reload.conf.
	zeStepReloadConfigPattern = "ze-reload-*.conf"
)

// zeMountedStepReloadConfig is where a scenario's ze-reload-<step>.conf lands
// in the ze container: /etc/ze/ under the file's own name.
func zeMountedStepReloadConfig(file string) string {
	return "/etc/ze/" + file
}

// isZeStepReloadConfig reports whether relative, a path inside a scenario
// directory, is one of its ze-reload-<step>.conf files.
func isZeStepReloadConfig(relative string) bool {
	matched, err := filepath.Match(zeStepReloadConfigPattern, relative)
	return err == nil && matched
}

// The ze invocations that zeCommand and opExec build, and the command that
// reads them back out of an operation.
const (
	zeCLICommand       = "cli"
	zeSignalCommand    = "signal"
	zeShowBGPRIB       = "show rib bgp | sent-received"
	zeShowBGPRIBStatus = "show rib bgp | status"
	zeShowBMPPeers     = "show bmp | peers"
)

// interop-bgp subcommands. A peer built from the Ze image runs one as its
// container command (`le test interop-bgp speaker`), and Helper dispatches on
// the same word.
const zeTestCommandSpeaker = "speaker"

// The prefix bgp-addpath-departure-reflector-frr/inject.msg announces twice,
// under Path Identifiers 11 and 12.
const addPathDeparturePrefix = "10.0.0.0/8"

// The import-policy scenarios' prefixes. The IS-IS pair is FRR's loopback, one
// hidden by Ze's `isis filter import` and one the control it is read against;
// the OSPF pair is BIRD's externals, one tagged 100 and one untagged.
const (
	isisImportHiddenPrefix   = "10.77.1.0/24"
	isisImportControlPrefix  = "10.77.2.0/24"
	ospfImportTaggedPrefix   = "10.88.1.0/24"
	ospfImportUntaggedPrefix = "10.88.2.0/24"
)

// Lab addresses. networkHostAddress gives each peer a host number on the
// scenario's own /24, and these are the spellings on the default network.
const (
	zeLabAddress       = "172.30.0.2"
	frrLabAddress      = "172.30.0.3"
	gobgpLabAddress    = "172.30.0.5"
	pmacctLabAddress   = "172.30.0.13"
	vrrpVirtualAddress = "172.30.0.100"
	// nextHopSelfFromZe is FRR's path line for a route Ze sent with its own
	// address as NEXT_HOP; injectorNextHopFromZe is the same route relayed with
	// the raw injector's (172.30.0.9) NEXT_HOP left in place.
	nextHopSelfFromZe     = "172.30.0.2 from 172.30.0.2"
	injectorNextHopFromZe = "172.30.0.9 from 172.30.0.2"
	// vrrpOwnerAddress is both a real address of ze's eth0 and the virtual
	// address of its VRRPv2 group, which makes ze the address owner. It sits
	// above keepalived's source on purpose: see the scenario's ze.conf.
	vrrpOwnerAddress = "172.30.0.60"
)

// vrrpOwnerVirtualInterfaceAddress is the owner address as ze installs it on
// the virtual-MAC interface: a /32. eth0 carries the same address as a /24, so
// this spelling is present only while ze is Master.
const vrrpOwnerVirtualInterfaceAddress = vrrpOwnerAddress + "/32"

// vrrpOwnerDiscardField is the packet-errors key `show vrrp | statistics` counts
// a VRRPv2 advertisement under when the address owner discards it
// (packet.ReasonOwner).
const vrrpOwnerDiscardField = "owner"

// The lab's own BMP collector, `le test interop-bgp bmp-collector`
// (runBMPCollector, helper.go), which a scenario gets when its ze.conf runs the
// BMP sender and it carries no pmbmpd.conf. The collector listens on
// bmpCollectorPort, the port bmp-frr's ze.conf dials, and rewrites
// bmpCollectorStatusPath after every message it reads. The bmp-frr checker
// (check_extras.go) reads that same file, so the path is declared here once.
const (
	bmpCollectorPort       = "11019"
	bmpCollectorStatusPath = "/tmp/bmp-collector.json"
)

// RFC 7854 Section 4.1 message types. The collector declares them itself
// rather than importing Ze's BMP plugin: it is the oracle Ze's sender is judged
// by, so its reading of the wire must not come from the code under test.
const (
	bmpTypeRouteMonitoring  uint8 = 0
	bmpTypeStatisticsReport uint8 = 1
	bmpTypePeerDown         uint8 = 2
	bmpTypePeerUp           uint8 = 3
	bmpTypeInitiation       uint8 = 4
	bmpTypeTermination      uint8 = 5
	bmpTypeRouteMirroring   uint8 = 6
)

// bmpCollectorRequired is what bmp-frr requires the lab collector to have read
// from Ze: the Initiation that opens the BMP session, the Peer Up for the FRR
// session, and a Route Monitoring for FRR's route. The collector stops reading
// once it holds all three, and the checker requires the kind name of each.
var bmpCollectorRequired = []uint8{bmpTypeInitiation, bmpTypePeerUp, bmpTypeRouteMonitoring}

// The pmacct BMP collector: the file its msglog writes, and the JSON tokens the
// RFC 9069 scenario reads out of it.
//
// pmacct decodes the Loc-RIB Peer Up itself, so every needle below is a value
// pmacct printed after parsing ze's bytes rather than a string ze emitted. That
// is what makes the scenario interop evidence. pmacctTableNameGlobal is the
// VRF/Table Name Information TLV (RFC 9069 Section 5.2.1) as pmacct v1.8.0
// (run.go, defaultPMACCTImage) prints it: bmp_log_msg_peer_up
// (src/bmp/bmp_logdump.c) keys and renders each Peer Up Information TLV through
// bmp_tlv_type_print and bmp_tlv_value_print over bmp_peer_up_info_types
// (src/bmp/bmp.h), which names type 3 `vrf_table_name` with string semantics.
// The needle therefore holds only when pmacct parsed ze's Loc-RIB Peer Up,
// found a type 3 TLV in it, and decoded its value as `global`. The image the
// lab ran before that pin printed the same TLV as `bmp_peer_up_info_3` with a
// hex-encoded value, which v1.8.0 never prints, so the needle follows the pin.
const (
	pmacctMsgLogPath        = "/var/log/pmacct/bmp.log"
	pmacctPeerTypeLocRIB    = `"peer_type": 3`
	pmacctPeerTypeLocRIBStr = `"peer_type_str": "Loc-RIB Instance Peer"`
	pmacctLocRIBPeerAS      = `"peer_asn": 65044`
	pmacctLocRIBBGPID       = `"bgp_id": "172.30.0.2"`
	pmacctTableNameGlobal   = `"bmp_peer_up_info_vrf_table_name": "global"`
	pmacctPeerDownReasonSix = `"reason_type": 6`

	// The identity of the BGP SESSION ze runs with FRR, which the scenario
	// overrides away from the router's own on purpose. A Loc-RIB header built
	// from a cached sent OPEN reports these two, and RFC 9069 Section 5.1 asks
	// for the router's global values instead.
	pmacctSessionPeerAS = `"peer_asn": 65099`
	pmacctSessionBGPID  = `"bgp_id": "10.99.99.99"`

	// The two fields the emulated peer carries when ze knows no identity at
	// all. pmacct printed exactly these on 2026-09-04 against a daemon whose
	// OPEN cache was empty, which RFC 9069 Section 1.1 makes a normal state.
	pmacctUnknownPeerAS = `"peer_asn": 0`
	pmacctUnknownBGPID  = `"bgp_id": "0.0.0.0"`

	// One RFC 7854 Section 4.8 Statistics Report, as pmacct decodes ze's
	// bytes. The fields have to be read off ONE message: `is_post` and `is_in`
	// appear on every Route Monitoring line as well, so a needle of their own
	// would pass against a run that sent no Statistics Report at all. Each
	// `grep -F` keeps only the msglog lines that also carry its field, so a
	// line survives the pipeline only when it carries every field. The fields
	// are matched one by one rather than as one contiguous needle because
	// pmacct's field order is not a contract: the image the lab then pulled as
	// `pmacct/pmbmpd:latest` began printing `bmp_rib_type`, `is_filtered` and
	// `bgp_id` between them after 2026-09-06, and the contiguous needle then
	// matched nothing while pmacct decoded every report correctly. The lab now
	// pins `pmacct/pmbmpd:v1.8.0` (run.go, defaultPMACCTImage).
	//
	// It carries four readings. `bmp_msg_type` is the message type pmacct
	// parsed. `peer_ip` and `peer_asn` are the monitored FRR peer the report
	// describes, so a report attributed to nobody fails. `is_post: 0, is_in: 1`
	// is pmacct's reading of the per-peer header flags, which is what RFC 8671
	// Section 6.2 binds: "Statistics report messages ... MUST have the O flag
	// set to zero", and pmacct prints `is_post: 1, is_out: 1` for a header that
	// carries it. `counter_type` and `counter_type_str` are the stat type,
	// named by pmacct's own table rather than by anything ze sent.
	pmacctStatisticsReport = `grep -F '"bmp_msg_type": "stats",' ` + pmacctMsgLogPath +
		` | grep -F '"peer_ip": "172.30.0.3",' | grep -F '"peer_asn": 65045,'` +
		` | grep -F '"peer_type": 0,' | grep -F '"is_post": 0,' | grep -F '"is_in": 1,'` +
		` | grep -F '"counter_type": 13,' | grep -F '"counter_type_str": "` +
		pmacctDuplicateCounterName + `"' | head -n 1`

	// The name pmacct's own stat type table gives RFC 7854 Section 4.8 Stat
	// Type 13. It appears in the pipeline output only on a line that passed
	// every filter above.
	pmacctDuplicateCounterName = "Number of duplicate update messages received"

	// Reports are PERIODIC or they are not reports on a timer: a router that
	// emitted one on connection would satisfy the needle above. The count runs
	// inside the collector because the assertion surface is a file there.
	pmacctStatisticsPeriodic = `test $(grep -c '"bmp_msg_type": "stats"' ` + pmacctMsgLogPath + `) -ge 2 && echo periodic`
)

// The bgp-addpath-best-path-pmacct scenario. One injector session announces
// 10.0.0.0/24 under two ADD-PATH identifiers, the MED 10 path first and the
// MED 50 path second, and pmacct reports what Ze's RFC 9069 Loc-RIB stream says
// the best is. Each command prints the msglog Route Monitoring lines for the
// prefix from one RIB, so a needle matched in its output belongs to that RIB:
// pmacct names it in `bmp_rib_type` (its route lines carry no `peer_type`).
// When nothing matches yet the command still succeeds while the msglog exists,
// so a wait reports the rows it saw instead of a failed probe.
//
// The paths are told apart by AS_PATH, which names each path on its own: the
// Loc-RIB rows carry the winner's stored attributes, `"med"` included, but a
// needle on AS_PATH does not depend on which other attributes pmacct prints.
// The MED 10 path is AS_PATH 65004 65010, the MED 50 path 65004 65050.
const (
	pmacctAddPathLocRIBRows = `grep '"bmp_rib_type": "Loc-Rib"' ` + pmacctMsgLogPath +
		` | grep '"ip_prefix": "10.0.0.0/24"' || test -e ` + pmacctMsgLogPath
	pmacctAddPathAdjInRows = `grep '"bmp_rib_type": "Adj-Rib-In Pre-Policy"' ` + pmacctMsgLogPath +
		` | grep '"ip_prefix": "10.0.0.0/24"' || test -e ` + pmacctMsgLogPath
	pmacctAddPathBetterPath = `"as_path": "65004 65010"`
	pmacctAddPathWorsePath  = `"as_path": "65004 65050"`
)

// Prefixes the inject peer announces to the daemon under test. The first
// carries the standard and extended communities, the second the large
// community and the withdrawal cases, and the third the extra path.
const (
	injectPrefixFirst = "10.10.0.0/24"

	// The RFC 6793 Section 4.2.2 AGGREGATOR downgrade scenario: the prefix the
	// injector announces, and the non-mappable aggregating AS its AGGREGATOR
	// carries. BIRD must report that AS after Ze has forwarded the route over a
	// two-octet session, which is only possible through AS4_AGGREGATOR.
	aggregatorDowngradePrefix = "10.0.0.0/24"
	aggregatorDowngradeAS     = "4200000000"
	injectPrefixSecond        = "10.10.1.0/24"
	injectPrefixThird         = "10.10.2.0/24"

	injectPrefixV6First  = "2001:db8:1::/48"
	injectPrefixV6Second = "2001:db8:2::/48"
	injectPrefixV6Third  = "2001:db8:3::/48"
)

// Prefixes a peer daemon announces to Ze, and the prefixes the scenarios
// derive from them.
const (
	peerPrefixFirst = "10.99.0.0/24"
	// isisRedistFRRPrefix is the loopback FRR advertises into IS-IS in
	// isis-redist-frr, which Ze must redistribute into BGP toward gobgp.
	isisRedistFRRPrefix = "10.98.0.1/32"
	peerPrefixSecond    = "10.99.1.0/24"
	flowspecMatchPrefix = "10.99.5.0/24"
	flowspecOrOfAndRule = "[destination: 10.99.2.0/24][port: >80&<100 >443&<500]"
	medPrefix           = "10.62.0.0/24"
	ospf6NSSAPrefix     = "2001:db8:7e5::/48"
)

// peerPrefixFence is the IPv4 route a lab peer, FRR or GoBGP, announces to Ze
// as a fence: a scenario waits for Ze to hold or relay it, which proves the
// peer's session is up before the scenario reads anything after it.
const peerPrefixFence = "10.20.0.0/24"

// vpnSameAFIUnicastPrefix is the ipv4/unicast route bgp-vpn-gobgp sends beside
// its ipv4/mpls-vpn routes, so both families sharing AFI 1 carry a route.
const vpnSameAFIUnicastPrefix = "10.97.0.0/24"

// The session counters in Ze's peer detail answer. A session that was reset
// and re-established leaves connections-established above one and
// connections-dropped above zero. updates-received counts the UPDATEs the
// session took in.
const (
	zeFieldConnectionsEstablished = "connections-established"
	zeFieldConnectionsDropped     = "connections-dropped"
	zeFieldUpdatesReceived        = "updates-received"
)

// The two prefixes bgp-path-asn-leak-frr sends on one FRR session. They differ
// only in the AS_PATH FRR writes for each, so a reject-asn list that named the
// wrong ASN, or judged the wrong position, moves one of them and never both.
const (
	pathASNCleanPrefix  = "10.71.1.0/24"
	pathASNLeakedPrefix = "10.71.2.0/24"
)

// The AS112 blocks the as112 scenarios carry, and the host route inside each
// one that must not reach a peer.
const (
	as112DirectDelegationPrefix = "192.175.48.0/24"
	// zeGlobalASN is the AS number ze runs under in every scenario ze.conf, and
	// the one RFC 7705 Section 3.3 calls "the globally configured ASN". A
	// local-as scenario asserts its ABSENCE, so it is named rather than spelled.
	zeGlobalASN                    = "65001"
	as112DirectDelegationHostRoute = "192.175.48.1/32"
	as112DNAMERedirectionPrefix    = "192.31.196.0/24"
	as112DNAMERedirectionHostRoute = "192.31.196.1/32"
)

// Communities the bgp-send-community-suppress-frr scenario announces and
// requires the peer never to receive. FRR writes a standard community as
// AS:value and a large community as AS:value:value. BIRD writes the same
// standard communities in parentheses.
const (
	suppressedCommunityFirst      = "65004:100"
	suppressedCommunitySecond     = "65004:200"
	suppressedCommunityThird      = "65004:300"
	suppressedLargeCommunity      = "65004:1:2"
	birdSuppressedCommunityFirst  = "(65004,100)"
	birdSuppressedCommunitySecond = "(65004,200)"
)

// Well-known communities the AS112 scenarios assert.
const (
	communityNoExport = "no-export"
	communityNoPeer   = "no-peer"
)

// Tokens a peer daemon prints, which an assertion matches. Two carry the
// spelling of something else. peerStateEstablished is the session state that
// Ze, BIRD, and gobgp report, and gobgp's output is matched case-folded
// against it, while fieldEstablished is a speaker log field name.
// nextHopScopeGlobal is a scope in FRR's JSON, while gobgpGlobal is a client
// subcommand.
const (
	bfdStatusUp                    = "Status: up"
	birdExtendedCommunityAttribute = "ext_community"
	birdLargeCommunityAttribute    = "large_community"
	birdZeProtocol                 = "ze_peer"
	birdShowZeProtocolAll          = "show protocols all " + birdZeProtocol
	birdShowBFDSessions            = "show bfd sessions"
	birdBFDStateUp                 = "Up"
	frrCapabilityNegotiated        = "advertisedAndReceived"
	peerStateEstablished           = "established"
	nextHopScopeGlobal             = "global"
	ospfNeighborHeading            = "Neighbor"
	ospfStateFull                  = "Full"
	// zeOSPFNeighborFull is how ze's show ospf neighbor JSON names a Full adjacency.
	zeOSPFNeighborFull = `"state": "full"`
	// The donor addresses of ospf-p2p-unnumbered-frr. They sit outside the lab
	// subnet, so the runner's fixture rewrite leaves them alone.
	zeUnnumberedDonor  = "10.255.0.2"
	frrUnnumberedDonor = "10.255.0.3"
)

// IPsec state, as ip xfrm state prints it.
const (
	xfrmAuthTruncSHA256 = "auth-trunc hmac(sha256)"
	xfrmModeTransport   = "mode transport"
	xfrmObjectState     = "state"
	xfrmProtoAH         = "proto ah"
	xfrmProtoESP        = "proto esp"
)

// JSON and log field names the assertions read, and the values they expect.
const (
	fieldError = "error"
	// stateEstablished is how FRR and BIRD spell the BGP session state their
	// CLIs print, which is not how ze spells it in JSON
	// (peerStateEstablishedJSON). GoBGP v4's neighbor detail spells it
	// gobgpDetailEstablished.
	stateEstablished = "Established"

	fieldEstablished = "established"
	// fieldResult and fieldBFDUp are the other two log fields the native
	// speaker's oracle prints, read by every bfd-strict scenario.
	fieldResult = "result"
	fieldBFDUp  = "bfd-up"
	// fieldCaptureComplete says that the speaker's one connection lasted for the
	// whole run.
	fieldCaptureComplete = "capture-complete"
	fieldRoutesIn        = "routes-in"
	fieldRPKI            = "rpki"
	fieldState           = "state"
	fieldPeerState       = "peer-state"
	fieldStatus          = "status"
	fieldTypes           = "types"

	logValueYes = "yes"
)

// RPKI validation states returned by `request bgp rpki validate` (RFC 6811 Section 2).
// enumeration: yang ze-policy-conf/policy/statement/rule/when/rpki-validation-state
const (
	rpkiStateInvalid  = "invalid"
	rpkiStateNotFound = "not-found"
	rpkiStateValid    = "valid"
)

// The native speaker oracles. Each one names the wire defect it must not find.
const (
	speakerOracleNoDuplicateAttribute = "no-duplicate-attribute"
	// speakerOracleBFDStrictHold is the draft-ietf-idr-bgp-bfd-strict-mode
	// oracle: ze must send no KEEPALIVE while the speaker's BFD session is
	// down, and must send one once it is up.
	speakerOracleBFDStrictHold = "bfd-strict-hold"

	// peerStateEstablishedJSON is how `show bgp peer | json` spells the
	// Established lifecycle state (peerStateNameEstablished, reactor/peer.go).
	peerStateEstablishedJSON = `"` + fieldPeerState + `": "` + peerStateEstablished + `"`
	// bfdStateUpJSON and bfdRefcountTwoJSON read `show bfd`: the
	// session state, and the two clients sharing one session (RFC 5882
	// Section 4.4). zeShowBFDSessions is the command that prints both.
	bfdStateUpJSON = `"state": "up"`
	// bfdStateAdminDownJSON is the same field for a session that ze itself shut
	// down (packet.State.String spells it).
	bfdStateAdminDownJSON               = `"state": "admin-down"`
	bfdRefcountTwoJSON                  = `"refcount": 2`
	zeShowBFDSessions                   = "show bfd"
	speakerOracleNoUnrecognizedEVPNType = "no-unrecognized-evpn-type"
	// speakerOracleNoRepeatedLargeCommunity is the RFC 8092 Section 3 oracle:
	// no LARGE_COMMUNITY value is transmitted twice in one UPDATE.
	speakerOracleNoRepeatedLargeCommunity = "no-repeated-large-community"
)

// ExaBGP helper modes and API commands.
const (
	exabgpClearAdjRIBOut = "clear adj-rib out"
	exabgpCommandStatus  = "status"
	exabgpModeEcho       = "echo"
)

// Scenario identities. A scenario directory under test/interop/scenarios has
// the same name, and so does its row in every registry that carries it. A
// scenario named in one registry alone stays a literal there, so a name in
// this block says that two or more rows must move together.
const (
	scenarioAS112OriginASFRR                 = "as112-origin-as-frr"
	scenarioAddPathFRR                       = "bgp-addpath-frr"
	scenarioAddPathZeroIDFRR                 = "addpath-zero-id-frr"
	scenarioBGPLSReceiveGoBGP                = "bgp-ls-receive-gobgp"
	scenarioEVPNFRR                          = "bgp-evpn-frr"
	scenarioEVPNGoBGP                        = "bgp-evpn-gobgp"
	scenarioFlowspecFRR                      = "bgp-flowspec-frr"
	scenarioFlowspecGoBGP                    = "bgp-flowspec-gobgp"
	scenarioGracefulRestartFRR               = "bgp-graceful-restart-frr"
	scenarioGRRetentionBIRD                  = "bgp-gr-retention-bird"
	scenarioGRHelperTimersFRR                = "bgp-gr-helper-timers-frr"
	scenarioGRHelperTimersBIRD               = "bgp-gr-helper-timers-bird"
	scenarioGRMemberASChangeFRR              = "bgp-gr-dynamic-member-as-change-frr"
	scenarioMEDIBGPPostSelectionRemovalGoBGP = "bgp-med-ibgp-post-selection-removal-gobgp"
	scenarioPathASNLeakFRR                   = "bgp-path-asn-leak-frr"
	scenarioRPKIFRR                          = "rpki-frr"
	scenarioShutdownCeaseFRR                 = "shutdown-cease-frr"
	scenarioSRPolicyGoBGP                    = "bgp-sr-policy-gobgp"
	scenarioSRPolicyMalformedReceiveGoBGP    = "bgp-sr-policy-malformed-receive-gobgp"
	scenarioVPNFRR                           = "bgp-vpn-frr"
	scenarioVPNGoBGP                         = "bgp-vpn-gobgp"
	scenarioWireEditAPIOriginBIRD            = "bgp-wire-edit-api-origin-bird"
	scenarioLocRIBPMACCT                     = "bmp-locrib-pmacct"
	scenarioLocRIBReceiverFRR                = "bmp-locrib-receiver-frr"
	scenarioStatisticsPMACCT                 = "bmp-statistics-pmacct"
)

// The looking-glass demo topology. Six /24 links carry two routers each, at
// 10.0.<link>.<router>. Four of the twelve also originate a prefix, so the
// same address is a session peer in one row and a next hop in another.
const (
	lgRouter1A = "10.0.1.1"
	lgRouter1B = "10.0.1.2"
	lgRouter2A = "10.0.2.1"
	lgRouter2B = "10.0.2.2"
	lgRouter3A = "10.0.3.1"
	lgRouter3B = "10.0.3.2"
	lgRouter4A = "10.0.4.1"
	lgRouter4B = "10.0.4.2"
	lgRouter5A = "10.0.5.1"
	lgRouter5B = "10.0.5.2"
	lgRouter6A = "10.0.6.1"
	lgRouter6B = "10.0.6.2"
)

// The prefixes the looking-glass demo injects, and the AS path each branch
// carries. The origin AS identifies the prefix, and the leading AS identifies
// the branch that reaches it. The prefix spellings repeat injectPrefixSecond
// and injectPrefixThird, which belong to a different lab.
const (
	lgPrefixFirst  = "10.10.1.0/24"
	lgPrefixSecond = "10.10.2.0/24"
	lgPrefixThird  = "10.10.3.0/24"

	lgASPathFirstVia1A  = "2914,65100"
	lgASPathFirstVia3A  = "174,65100"
	lgASPathSecondVia1B = "13335,65200"
	lgASPathThirdVia1B  = "13335,65300"
	lgASPathThirdVia3B  = "20940,65300"
)

// The as-path-prepend-two-octet-peer scenario, where ze originates
// prependTwoOctetPrefix toward an FRR that refused the four-octet AS
// capability, with `as-path-prepend 2` on the export chain.
//
// prependTwoOctetASTransPair and prependTwoOctetRealASPair are the two
// renderings a CORRECT run can produce, and the checker accepts either. FRR
// reconstructs the four-octet path from AS4_PATH when the UPDATE carries one
// (RFC 6793 Section 4.2.3) and prints AS_TRANS when it does not, and both say
// the same thing: the local AS was prepended twice.
//
// prependTwoOctetHighHalf and prependTwoOctetLowHalf are the two halves of
// 4200000001 (0xFA56EA01) read as two-octet AS numbers. They are what a reader
// of a two-octet AS_PATH sees when a four-octet segment is spliced into it, so
// neither may appear anywhere in FRR's view of the path.
const (
	prependTwoOctetPrefix      = "10.99.0.0/24"
	prependTwoOctetASTransPair = "23456 23456"
	prependTwoOctetRealASPair  = "4200000001 4200000001"
	prependTwoOctetHighHalf    = "64086"
	prependTwoOctetLowHalf     = "59905"

	frrShowPrependPrefixJSON = "show bgp ipv4 unicast " + prependTwoOctetPrefix + " json"
)

// The bgp-as-migration-local-as scenario, RFC 7705 judged by two other
// implementations. Ze's globally configured AS is 65001 and it originates
// rfc7705Prefix toward both peers.
//
// FRR is AS 65002 and holds an iBGP session to ze. Ze's FRR peer carries
// `migration 65002`, so ze opens with 65001 first, FRR answers Bad Peer AS,
// and ze's next OPEN carries 65002 (RFC 7705 Section 4.2). The session is
// native iBGP, so FRR sees the route with no AS in its path: rfc7705GlobalAS
// is what an external prepend would put there.
//
// BIRD is AS 65003 and peers with ze's Local AS rfc7705LocalAS under
// `local-options [ replace-as ]`, so BIRD's path is that one AS alone
// (RFC 7705 Section 3.3). rfc7705BIRDASPath ends at the newline, so the dual
// form "65020 65001" cannot match it by prefix.
const (
	rfc7705Prefix      = "10.77.5.0/24"
	rfc7705GlobalAS    = "65001"
	rfc7705LocalAS     = "65020"
	rfc7705BIRDASPath  = "bgp_path: " + rfc7705LocalAS + "\n"
	rfc7705BIRDShowAll = "show route for " + rfc7705Prefix + " all"
	// rfc7705GoBGPASNs is the AS_SEQUENCE GoBGP's JSON prints for the Local
	// AS session with no option: 65030 outermost, the global 65001 behind.
	rfc7705GoBGPASNs = "[65030,65001]"
)

// The as-path-mixed-width-relay-frr scenario, where a raw injector announces
// mixedWidthPrefix to ze over a session ze holds to two octets, carrying
// AS_TRANS in AS_PATH and 4200000123 in AS4_PATH, and ze relays the route to an
// FRR that negotiated four octets.
//
// mixedWidthRealPair is the ordered pair only the RFC 6793 Section 4.2.3
// reconstruction can produce: the injector's own AS followed by the four-octet
// AS number that arrived in the AS4_PATH. A relay that widened the AS_PATH and
// dropped the companion prints "65004 23456" instead.
//
// mixedWidthASTrans is the AS number the reconstruction exists to remove, so it
// may appear nowhere in FRR's view of the path.
// mixedWidthRealAS is the same AS number as the tail of mixedWidthRealPair, and
// it is read out of ze's own `show rib bgp | sent-received` rather than out of a peer's table,
// where the AS numbers are a JSON list and no rendering puts a space between
// them.
const (
	mixedWidthPrefix   = "10.0.0.0/24"
	mixedWidthRealPair = "65004 4200000123"
	mixedWidthRealAS   = "4200000123"
	mixedWidthASTrans  = "23456"

	frrShowMixedWidthPrefixJSON = "show bgp ipv4 unicast " + mixedWidthPrefix + " json"
)

// The bgp-rfc9774-as-set-frr scenario, where a raw injector announces
// rfc9774InjectedSetPrefix with an AS_SET in its AS_PATH and then the control
// rfc9774InjectedControlPrefix without one, and ze originates
// rfc9774StaticSetPrefix with a configured AS_SET and then its clean twin
// rfc9774StaticCleanPrefix toward FRR. RFC 9774 Section 3 keeps both set
// prefixes out of FRR's table and the injected one out of ze's own RIB.
//
// rfc9774ReceiveVerdict is the description ze's treat-as-withdraw log line
// carries for the injected route (asPathSetVerdict,
// internal/component/bgp/message/rfc9774.go).
const (
	rfc9774InjectedSetPrefix     = "10.97.74.0/24"
	rfc9774InjectedControlPrefix = "10.97.75.0/24"
	rfc9774StaticSetPrefix       = "10.97.76.0/24"
	rfc9774StaticCleanPrefix     = "10.97.77.0/24"
	rfc9774ReceiveVerdict        = "RFC 9774 Section 3: AS_SET in AS_PATH"
)

// The bgp-attr-set-included-as-set-frr-bird scenario, where a raw injector
// announces attrSetIncludedSetPrefix with an ATTR_SET (RFC 6368) whose
// included AS_PATH holds an AS_SET, then attrSetIncludedASZeroPrefix with an
// ATTR_SET whose included AS_PATH holds AS 0, then the control
// attrSetIncludedControlPrefix. Ze keeps and relays the first, treats the
// second as withdrawn, and relays the control to FRR and BIRD.
//
// attrSetIncludedASSetSegment is the included AS_SET segment as ze relays it
// inside the ATTR_SET (type 1, two four-octet members, 65009 and 65010). The
// UPDATE's own AS_PATH carries no set and no 65009, so its presence in FRR's
// capture means the ATTR_SET reached FRR intact. attrSetIncludedSetNLRI is the
// NLRI of the set route, the proof that its UPDATE is in the capture.
//
// attrSetIncludedASZeroVerdict is the description ze's treat-as-withdraw log
// line carries for the AS 0 route (validateAttrSetDepth,
// internal/component/bgp/message/rfc7606_optional_attrs.go). Code 2 is the
// included AS_PATH.
const (
	attrSetIncludedSetPrefix     = "10.97.80.0/24"
	attrSetIncludedASZeroPrefix  = "10.97.81.0/24"
	attrSetIncludedControlPrefix = "10.97.82.0/24"
	attrSetIncludedASSetSegment  = "01020000fdf10000fdf2"
	attrSetIncludedSetNLRI       = "180a6150"
	attrSetIncludedASZeroVerdict = "malformed ATTR_SET, an included attribute is itself malformed, code (2)"

	attrSetIncludedUpdateDump    = "/tmp/attr-set-included-as-set-updates.mrt"
	attrSetIncludedUpdateDumpHex = "od -An -v -tx1 " + attrSetIncludedUpdateDump + " | tr -d ' \\n'"
)

// The bgp-as-set-accept-frr scenario, where FRR and frr-sink each build a
// summary-only as-set aggregate from contributors the other sends with its own
// extra AS, and send it to ze. Ze's peer for FRR has `session as-set accept`
// and keeps asSetAcceptKeptPrefix; its peer for frr-sink has no leaf and
// treats asSetAcceptWithdrawnPrefix as withdrawn. Each router also sends a
// control route on the same session.
//
// asSetAcceptKeptSet and asSetAcceptWithdrawnSet are the AS_SET segments as
// FRR prints them in each aggregate's path string, the proof that the route
// each router sent ze holds a set. asSetAcceptKeptMember is an AS only the
// kept aggregate's set carries: ze's RIB flattens AS_PATH segments into one
// list, so the member's presence there is the set ze kept.
const (
	asSetAcceptKeptPrefix           = "10.98.0.0/16"
	asSetAcceptWithdrawnPrefix      = "10.99.0.0/16"
	asSetAcceptKeptControlPrefix    = "10.95.1.0/24"
	asSetAcceptTwinControlPrefix    = "10.95.2.0/24"
	asSetAcceptKeptSet              = "{65101,65102}"
	asSetAcceptWithdrawnSet         = "{65201,65202}"
	asSetAcceptKeptMember           = "65101"
	frrShowASSetAcceptKeptJSON      = "show bgp ipv4 unicast " + asSetAcceptKeptPrefix + " json"
	frrShowASSetAcceptWithdrawnJSON = "show bgp ipv4 unicast " + asSetAcceptWithdrawnPrefix + " json"
)

// frrSessionEstablished is the line `show bgp neighbor` prints for a session in
// Established.
const frrSessionEstablished = "BGP state = Established"

// The bgp-prefix-sid-duplicate-tlv-frr scenario, where a raw injector announces
// prefixSIDDuplicatePrefix as an SRv6 L3VPN route whose Prefix-SID repeats the
// SRv6 L3 Service TLV, and ze relays it to FRR over iBGP.
//
// prefixSIDDuplicateFirstSID is the SID of the first type-5 TLV, the one
// RFC 8669 Section 6 keeps, and prefixSIDDuplicateSecondSID the SID of the
// repeat it discards. Each is spelled the way FRR prints an IPv6 address.
// prefixSIDDuplicateFRRRefusal is the error FRR's attribute parser logs when a
// second type-5 TLV reaches it, and prefixSIDDuplicateFRRSessionUp is the
// adjacency line FRR logs when the session with ze comes up, which proves the
// log was read before its silence is taken as absence.
const (
	prefixSIDDuplicatePrefix       = "10.98.0.0/24"
	prefixSIDDuplicateFirstSID     = "fc00:0:1:1::"
	prefixSIDDuplicateSecondSID    = "fc00:0:2:2::"
	prefixSIDDuplicateFRRRefusal   = "Prefix SID SRv6 L3VPN field repeated"
	prefixSIDDuplicateFRRSessionUp = "ADJCHANGE"

	frrShowPrefixSIDDuplicatePrefix = "show bgp ipv4 vpn " + prefixSIDDuplicatePrefix
)

// The bgp-prefix-sid-malformed-frr scenario, where a raw injector sends the
// frames of test/plugin/prefixsid-malformed-receive.ci and ze relays them to
// FRR over iBGP. prefixSIDMalformedLabelIndexPrefix carries a 6-octet
// Label-Index and prefixSIDMalformedSRGBOnlyPrefix an SRGB-only Prefix-SID,
// both on labeled unicast; prefixSIDMalformedControlPrefix is the valid VPN
// route; prefixSIDMalformedWithdrawnPrefix is the VPN route re-announced with
// an overrunning SRv6 L3 Service TLV; prefixSIDMalformedValidIndexPrefix is a
// labeled-unicast route with a valid Label-Index, the positive control.
// prefixSIDMalformedFRRLabelIndex is the word FRR prints in a route's detail
// when it holds a label index, proved on that positive control: FRR 10.3.1
// prints "Label Index: 100" (observed 2026-10-20). The earlier "label-index"
// never appears in that output, so its absence proved nothing.
const (
	prefixSIDMalformedLabelIndexPrefix = "10.0.1.0/24"
	prefixSIDMalformedWithdrawnPrefix  = "10.0.2.0/24"
	prefixSIDMalformedControlPrefix    = "10.0.3.0/24"
	prefixSIDMalformedSRGBOnlyPrefix   = "10.0.4.0/24"
	prefixSIDMalformedValidIndexPrefix = "10.0.5.0/24"
	prefixSIDMalformedFRRLabelIndex    = "Label Index"

	frrShowPrefixSIDMalformedLabelIndexPrefix = "show bgp ipv4 labeled-unicast " + prefixSIDMalformedLabelIndexPrefix
	frrShowPrefixSIDMalformedValidIndexPrefix = "show bgp ipv4 labeled-unicast " + prefixSIDMalformedValidIndexPrefix
)

// The capture of what ze relays to FRR in bgp-prefix-sid-malformed-frr. FRR
// prints nothing for an Originator SRGB TLV, so the AC-1b proof reads the
// bytes: frr.conf's "dump bgp updates" writes every UPDATE FRR receives to
// prefixSIDMalformedUpdateDump as MRT, and prefixSIDMalformedUpdateDumpHex
// prints that file as one lowercase hex string (busybox od, no separators).
//
// prefixSIDMalformedSRGBOnlyTLV is the Originator SRGB TLV of frame (d) as
// the injector sends it (type 3, length 8, flags 0, SRGB base 16000, range
// 1000); no other frame carries a type 3 TLV, so its presence anywhere in the
// capture means ze relayed the invalid attribute. Two proofs make the
// absence a reading: prefixSIDMalformedSRGBOnlyNLRI is frame (d)'s labeled
// NLRI (length 48, label 1000 with bottom of stack, 10.0.4.0), so the UPDATE
// for 10.0.4.0/24 is in the capture; prefixSIDMalformedValidIndexTLV is frame
// (e)'s Label-Index TLV (type 1, length 7, Reserved 0, Flags 0, index 100),
// so the capture holds Prefix-SID TLVs when ze relays them. On 2026-10-20 a
// 9-octet spelling of that TLV failed the green run with "absence assertion
// was not exercised", which is the proof doing its job.
const (
	prefixSIDMalformedUpdateDump    = "/tmp/prefix-sid-malformed-updates.mrt"
	prefixSIDMalformedUpdateDumpHex = "od -An -v -tx1 " + prefixSIDMalformedUpdateDump + " | tr -d ' \\n'"
	prefixSIDMalformedSRGBOnlyTLV   = "0300080000003e800003e8"
	prefixSIDMalformedSRGBOnlyNLRI  = "30003e810a0004"
	prefixSIDMalformedValidIndexTLV = "01000700000000000064"
)

// The bgp-srv6-invalid-sid-ineligible-frr scenario, where FRR exports one IPv6
// VPN route with a valid SRv6 SID and the raw injector, once ze has relayed that
// route to it, sends the same RD and prefix with an invalid SID Structure. ze
// holds one IPv6 VPN route, so its best table has one row, whose best peer is
// FRR or the injector.
const (
	srv6IneligibleFRRAddress      = "172.30.0.3"
	srv6IneligibleInjectorAddress = "172.30.0.9"

	// srv6IneligiblePrefix is the network frr.conf's default instance leaks
	// into IPv6 VPN (export vpn), which needs no Linux VRF device.
	srv6IneligiblePrefix = "2001:db8:9252:1::/64"

	// srv6ExportedPrefix is the network bgp-srv6-frr's default instance leaks
	// into IPv6 VPN the same way.
	srv6ExportedPrefix = "2001:db8:c057::/48"

	// srv6IneligibleBGPState is the FRR command that shows whether bgpd
	// holds the LOC1 locator and the default instance's IPv6 VPN export SID.
	// srv6IneligibleLocatorHeld is the locator prefix it prints once zebra
	// has sent the locator, and srv6IneligibleSIDHeld the SID line once
	// zebra has allocated a SID from it.
	srv6IneligibleBGPState    = "show bgp segment-routing srv6"
	srv6IneligibleLocatorHeld = "prefix: fc00:0:1::/48"
	srv6IneligibleSIDHeld     = "vpn_policy[AFI_IP6].tovpn_sid: fc00:0:1:"
)

// srv6IneligibleReexport re-runs FRR's VRF-to-VPN export of the default
// instance's IPv6 unicast table. FRR 10.7.1 reruns that export, when the
// locator arrives and when zebra allocates the SID, only for VRF instances:
// vpn_leak_postchange_all (bgpd/bgp_mplsvpn.c) skips every instance whose
// inst_type is not BGP_INSTANCE_TYPE_VRF. At config read the locator has not
// arrived, so ensure_vrf_tovpn_sid_per_af requests no SID, and
// vpn_leak_to_vpn_active then refuses the export ("SID could not be
// allocated"). The first re-export requests the SID; the second, once the
// SID is held, exports the route.
var srv6IneligibleReexport = []string{cmdVtysh, "-c", frrConfigureTerminal, "-c", "router bgp 65001", "-c", "address-family ipv6 unicast", "-c", "no export vpn", "-c", "export vpn"}

// flowspecMatchSCTP and flowspecMatchSCTPJSON are the SCTP match the flowspec
// scenario lowers, as the nft tool prints it in text and in JSON (`nft -j`). The lab
// image's nft binary (Alpine 3.24.3, nftables 1.1.6, musl) prints the protocol as its
// number, 132 (SCTP), in both forms: `meta l4proto 132` and
// `{"meta": {"key": "l4proto"}}, "right": 132}`. The word "sctp" appears in
// neither, so an absence check on it passed whatever the ruleset held.
const (
	flowspecMatchSCTP     = "meta l4proto 132"
	flowspecMatchSCTPJSON = `"key": "l4proto"}}, "right": 132}`
)

// virtualLinkTransitArea is the OSPF transit area of the virtual link, as the
// transit_area label of the virtual-link metrics the scenario reads.
const virtualLinkTransitArea = "0.0.0.1"

// shellErrexitCommand makes sh(1) run the next argument as a script and stop
// at its first failing command.
const shellErrexitCommand = "-ec"

// FRR and Docker spellings several checks share.
const (
	// frrShowVersion is the vtysh query every FRR readiness probe runs.
	frrShowVersion = "show version"
	// frrBGPDPIDFile is where FRR's bgpd writes its process id.
	frrBGPDPIDFile = "/var/run/frr/bgpd.pid"
	// frrSinkConfigFile is the config file of the FRR sink peer.
	frrSinkConfigFile = "frr-sink.conf"
	// frrRouterBGP65002 enters the BGP instance of the FRR peer, AS 65002.
	frrRouterBGP65002 = "router bgp 65002"
	// dockerSysctlFlag sets one kernel tunable in a container.
	dockerSysctlFlag = "--sysctl"
)

// The verdict and the keys of a check's evidence record.
const (
	verdictPassed       = "passed"
	evidenceKeyVerdict  = "verdict"
	evidenceKeyNetwork  = "network"
	evidenceKeyEvidence = "evidence"
	evidenceKeyScenario = "scenario"
)

// transitAreaLabel is the metric label that carries a virtual link's transit
// area on the OSPF virtual-link metrics the scenario reads.
const transitAreaLabel = "transit_area"

// The global router-id bgp-reload-global-router-id starts with, and the one its
// ze-reload.conf carries. Both sit outside the lab subnet, so the address
// rewrite never touches them.
const (
	reloadRouterIDBefore = "10.255.0.1"
	reloadRouterIDAfter  = "10.255.0.2"
)

// RFC 9830 SR Policy text as GoBGP's `gobgp global rib -a <family>` prints it:
// the NLRI through SRPolicyNLRI.String, the Binding SID through BSID.String and
// a Type A segment through SegmentTypeA.String (pkg/packet/bgp/sr_policy.go,
// read at GoBGP v4.4.0). The text is matched, not `-j`: GoBGP's JSON marshals
// the endpoint as its raw octets, so no endpoint is readable there.
const (
	srPolicyOriginatedIPv4  = "Distinguisher: 0, Color 100, Endpoint: 10.0.0.1"
	srPolicyOriginatedIPv6  = "Distinguisher: 0, Color 200, Endpoint: 2001:db8::1"
	srPolicyBindingSIDTop   = "BSID: 1048575}"
	srPolicySegmentLabel16  = "Label: 16 TC: 0"
	srPolicySegmentLabelTop = "Label: 1048575 TC: 0"
	// The type-13 Binding SID sub-TLV carrying an SRv6 BSID (RFC 9830 Section
	// 2.4.2, Length 18), as TunnelEncapSubTLVSRBSID.String prints it (read at
	// GoBGP v4.10.0, pkg/packet/bgp/sr_policy.go, the version
	// test/interop/Dockerfile.gobgp installs). The
	// type-20 sub-TLV prints a B-Flag between I-Flag and BSID, so this text
	// matches only the type-13 form.
	srPolicyOriginatedBSIDSRv6 = "Distinguisher: 0, Color 300, Endpoint: 10.0.0.3"
	srPolicyBindingSIDSRv6     = "I-Flag: false, BSID: 2001:db8::b5}"
	srPolicyReceivedA          = "Color 100, Endpoint: 10.0.0.1 "
	srPolicyReceivedB          = "Color 300, Endpoint: 10.0.0.3 "
	srPolicyReceivedControl    = "Color 400, Endpoint: 10.0.0.5 "
)

// RFC 9552 BGP-LS NLRI tokens as gobgp-paths 16388 71 prints them through
// GoBGP's packet decoder (LsNodeNLRI.String and LsLinkNLRI.String in GoBGP
// pkg/packet/bgp/bgp.go). Control Node and Link NLRIs prove zero false
// positives on valid BGP-LS routes and name the full decoded NLRI fields so
// 10.95.52.1 cannot match 10.95.52.11 by prefix; the survivor arrives in the
// same UPDATE as the skipable malformed NLRI so Ze discards only the malformed
// one and keeps the session up.
const (
	bgplsReceivedNodeControl   = "NODE { AS:65004 BGP-LS ID:0 10.95.52.1 OSPFv2:0"
	bgplsReceivedLinkControl   = "LINK { LOCAL_NODE: 10.95.52.11 REMOTE_NODE: 10.95.52.12 LINK: 10.95.52.11->10.95.52.12 OSPFv2:0"
	bgplsReceivedNodeSurvivor  = "NODE { AS:65004 BGP-LS ID:0 10.95.52.3 OSPFv2:0"
	bgplsReceivedNodeMalformed = "10.95.52.9"
)

// The DHCPv4 scenarios' dnsmasq sidecars: the file that selects each server,
// the last byte of its lab address, and the addresses the servers lease.
// Each pool holds one address (dhcpLeasedAddress), so the lease ze holds is
// known before the run; dhcpReservedAddress is the reservation the renew-NAK
// checker moves ze to.
const (
	dnsmasqConfigFile   = "dnsmasq.conf"
	dnsmasqBConfigFile  = "dnsmasq-b.conf"
	dnsmasqHostNumber   = uint8(20)
	dnsmasqBHostNumber  = uint8(21)
	dhcpLeasedAddress   = "172.30.0.50"
	dhcpReservedAddress = "172.30.0.51"
)

// The DHCPv6 scenario's Kea sidecar: the file that selects it and the last
// byte of its lab addresses. Its pool holds one address, host
// keaLeasedHostNumber of the lab's IPv6 /64, so the lease ze holds is known
// before the run.
const (
	keaConfigFile       = "kea-dhcp6.conf"
	keaHostNumber       = uint8(22)
	keaLeasedHostNumber = uint8(0x50)
)

// descFRRISISAdjacencyUp describes the wait for FRR's IS-IS adjacency to
// reach Up, which every IS-IS scenario performs.
const descFRRISISAdjacencyUp = "FRR IS-IS adjacency Up"

// The L3VPN PE interop scenario names (`l3vpn-pe-frr` for Linux kernel PE and
// `l3vpn-pe-vpp-frr` for VPP v26.06 PE) and the VPP startup configuration file
// name that selects VPP deployment image resolution on demand.
const (
	l3vpnPEFRRScenario    = "l3vpn-pe-frr"
	l3vpnPEVPPFRRScenario = "l3vpn-pe-vpp-frr"
	vppStartupConfigFile  = "vpp-startup.conf"
)
