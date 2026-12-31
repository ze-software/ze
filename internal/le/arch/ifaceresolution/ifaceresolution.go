// Design: docs/architecture/iface/logical-name-resolution.md -- AC-U1 no-direct-resolution guard
//
// Package archifaceresolution enforces the interface-resolution invariant from the
// iface-resolve umbrella (sub-spec 7): no Ze code may resolve a configured
// interface name straight against the kernel. Operator-facing logical names
// must go through the shared iface resolver (iface.Resolve / iface.Addresses /
// iface.Subscribe) or the iface dispatch ops, so the os-name / mac-match
// selectors are honored everywhere instead of forcing name == kernel device.
//
// It scans cmd/, internal/ and pkg/ for direct kernel name->device resolution
// CALLS -- netlink.LinkByName(...), net.InterfaceByName(...), and the
// SIOCGIFINDEX ioctl -- in non-test .go files, and fails for any site outside
// the allowlist below. Each allowlist entry states why that path legitimately
// resolves directly: the resolver/kernel owner itself, a post-resolution
// os-name lookup, a one-shot command with no iface backend loaded, or a
// kernel-sourced device name.

package archifaceresolution

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/ze-software/ze/internal/core/textbuf"
	lepath "github.com/ze-software/ze/internal/le/le/path"
	"github.com/ze-software/ze/internal/le/population"
)

// name is the word this command is typed as, and the prefix its own messages
// carry. The retired Make target used the equivalent
// ze-iface-resolution-check spelling.
const name = "arch iface-resolution"

// roots are the trees a consumer of the resolver can live in: the daemon, the
// process entry points, and the public SDK.
var roots = []string{"cmd", "internal", "pkg"}

// scanFloor is the smallest number of files the three roots can hold and still
// be this repository. A walk that reads fewer has not read Ze, and a gate that
// reports nothing over a tree it never read is the failure this gate exists to
// prevent, applied to itself.
//
// It is a floor rather than a count: 4,800 files on 2026-08-26.
const scanFloor = 500

// allowlist maps a path prefix (a file, or a directory ending in "/", relative
// to the repo root with forward slashes) to the reason direct kernel resolution
// is legitimate there. A scanned file whose path has any of these prefixes is
// exempt; every other direct-resolution site fails the gate. This is a fixture,
// not a comment: a new direct-resolution site not covered here fails, which is
// the point -- it forces the author to either migrate to the resolver or
// justify a new exemption here.
//
// An entry is owed only where it SUPPRESSES a site. internal/component/iface/
// and internal/component/doctor/ were listed until 2026-09-02 and neither holds
// a direct call any more: the resolver delegates to the kernel backend, which
// carries its own entry, and doctor stopped resolving. Both are gone. The gate
// asks for the entry back, with a fresh reason, the day the call returns, as it
// did for the one doctor file below.
var allowlist = map[string]string{
	"internal/component/doctor/checks_listener_image.go":                   "post-resolution: namedInterfaceListeners, for the image server and the TFTP server, takes the kernel device from iface.SelectedNetDevice, which honors os-name and mac match from the config tree, and deviceIPv4 looks up that device and reads its address. ze doctor also runs in the CLI process, where no iface backend is loaded and iface.Addresses cannot answer.",
	"internal/test/fixture/fib_link_flap_linux.go":                         "compiled FIB link-flap fixture toggling the literal zefibflap dummy link its .ci declares with netns-link inside the test's own namespace; the name is fixture topology, and the fixture process has no Ze interface backend or logical selector.",
	"internal/test/fixture/fib_ipv6_default_metric_linux.go":               "compiled FIB IPv6 default-metric fixture looking up the literal zefibv6def link inside the test's own namespace to add addresses and install a foreign default route beside Ze's eBGP ::/0; the name is fixture topology, and the fixture process has no Ze interface backend or logical selector.",
	"internal/test/fixture/iface_bond_dhcp_linux.go":                       "compiled bond composition fixture reading back, inside its test namespaces, the literal zbcb0 bond and zbcb0.100 VLAN the daemon creates from the config the fixture wrote, and addressing the zbc2p veth end it created for its DHCPv4 responder; the names are fixture topology, and the fixture process has no Ze interface backend or logical selector.",
	"internal/test/fixture/iface_bond_fixture_linux.go":                    "compiled bond and LACP fixtures reading back, inside their test namespaces, the bonds the daemon creates from the configs the fixtures wrote and the literal veth members and peer bond the fixtures created, to compare mode, MTU, MAC and membership with the kernel; the names are fixture topology, and the fixture process has no Ze interface backend or logical selector.",
	"internal/test/fixture/iface_bond_helpers_linux.go":                    "shared helpers of the compiled bond fixtures, taking only the device names those fixtures create or write into their own configs, to set up the veth pairs and the peer bond and to read bond attributes, carrier, master and addresses from the kernel inside the test namespaces; the names are fixture topology, and the fixture process has no Ze interface backend or logical selector.",
	"internal/test/fixture/iface_dhcp_vlan_unit_linux.go":                  "compiled DHCP-on-a-VLAN fixture reading back, inside the test's own namespace, the routes of the literal zedvl0.100 VLAN the daemon creates from its .ci and the addresses of its zedvl0 parent; the kernel read is the independent proof that the lease is on the VLAN alone, the names are fixture topology, and the fixture process has no Ze interface backend or logical selector.",
	"internal/test/fixture/iface_mirror_fixture_linux.go":                  "compiled mirror fixtures querying literal veth and dummy devices they create, plus the expected VLAN the daemon creates on the selected capture device, to inspect traffic-control target ifindexes and clean up; these are independent kernel-topology observations, never operator logical selectors.",
	"internal/le/interoplab/ipsec/peerform/probe_linux.go":                 "standalone ipsec-peerform helper in the strongSwan lab peer; probe receives the harness's kernel eth0 name, reads its ifindex for AF_PACKET and binds the echo socket to the same device. No Ze interface backend or logical-interface configuration is loaded.",
	"internal/component/ike/dataplane/espform_tun_linux.go":                "configure reads back the literal ze-espform TUN device it just created with TUNSETIFF, to address it and set its MTU; this is an owned kernel device, not an operator's logical interface selector.",
	"internal/component/kernelcap/probe_srv6_linux.go":                     "reads back the literal zesrv6p0 TUN device it just created via TUNSETIFF inside a throwaway network and mount namespace to bring it up and address it for the SRv6 behavioral probe; this is an ephemeral probe device, never an operator logical interface selector.",
	"internal/test/fixture/ldp_neighbor_linux.go":                          "openLDPNeighborSockets reads the ifindex of the literal ldpn0 veth end wireLDPNeighborLink created in the neighbor's private namespace, to bind its link-local Hello socket; the fixture has no Ze interface backend or logical selector.",
	"internal/plugins/iface/netlink/":                                      "the kernel interface backend -- the single kernel owner the resolver and dispatch delegate to; LinkByName here IS the resolved kernel call.",
	"internal/plugins/traffic/netlink/":                                    "the traffic-control kernel adapter; the traffic backend resolves logical->os in its Apply/RestoreOriginal/ListQdiscs methods (iface.ResolveDevice) before this adapter runs, so it only ever sees os device names.",
	"internal/plugins/fib/kernel/mplsentry_linux.go":                       "resolves the literal \"lo\" loopback device, not a config-sourced name.",
	"internal/component/bfd/transport/udp.go":                              "post-resolution: both production engine.EnsureSession callers (bfd.runtimeState.applyPinned and bfd.pluginService.EnsureSession) bind the single-hop interface through canonicalRequest/iface.ResolveDevice before constructing its key; inferred interfaces come from connectedLinks' kernel interface table. Control and Echo copy that key's kernel name into Outbound, and egressLinkOf reads its kernel flags, addresses and ifindex.",
	"internal/plugins/provision/":                                          "one-shot bootstrap CLI (ze provision) run at PXE/DHCP provisioning time; no iface backend is loaded and no logical-name config mapping exists yet, so --interface is a raw kernel device.",
	"internal/plugins/imageserver/register.go":                             "post-resolution: resolveInterfaceIPv4 takes the kernel device from iface.ListenDevice, which refuses a selector that names no single device. interfaceIPv4Direct reads the address of that device only, and only when iface.Addresses cannot answer, as on the ze provision path, where no iface backend is loaded.",
	"internal/install/disk/":                                               "the disk installer engine (ze-installer initrd PID 1 and `ze install disk`); a self-contained bootstrap context with no iface backend loaded and no logical-name config -- it pins the boot NIC by ze.mac via sysfs (ifaceForMAC) and brings links up via netlink directly, like the provision bootstrap above (docs/architecture/appliance/installer-initrd.md).",
	"internal/plugins/diag/cmd/capture_interface_linux.go":                 "post-resolution: the code uses the resolved OS name to obtain the *net.Interface that the AF_PACKET capture socket needs.",
	"internal/plugins/ldp/register.go":                                     "post-resolution: the code uses the resolved OS name to obtain the *net.Interface that the multicast socket needs.",
	"internal/plugins/iface/dhcp/dhcp_v4_exchange_linux.go":                "post-resolution: sendV4Extend passes the device iface.ResolveDevice returned, and newV4UnicastClient reads that kernel device's hardware address, which nclient4.NewWithConn needs for the raw socket that receives a broadcast DHCPNAK.",
	"internal/plugins/iface/dhcp/dhcp_v6_exchange_linux.go":                "post-resolution: dialV6Link is called only from v6Worker.openOnce with the OsName iface.Resolve returned for the unit, and reads that kernel device's hardware address, which the DHCPv6 DUID-LL and IAID are built from.",
	"internal/le/test/deployment/l2tpdiag_linux_ops.go":                    "the diagnostic reads the pppN device that PPPIOCNEWUNIT just asked the kernel to allocate; the name is kernel-assigned and no logical selector exists.",
	"internal/le/test/deployment/vpppppoe/control_linux.go":                "standalone VPP mechanism helper reading the cp0 or cp0.100 kernel TAP that prepareControlPair creates with LCP, inside the selected lab namespace, to bind its AF_PACKET discovery socket; it loads no Ze interface backend or logical-interface configuration.",
	"internal/le/test/deployment/vpppppoe/inject_linux.go":                 "standalone wire injector in the independent pppd lab peer reading the eth0 or eth0.100 kernel device that checkMechanism selects, to send malformed PPPoE and IPv6 control frames with AF_PACKET; the names are isolated lab topology, not Ze logical interface selectors.",
	"internal/le/test/deployment/vpppppoe/product_ipv6_peer.go":            "standalone CPE lab helper running inside the independent pppd client container; binds its ICMPv6 RS and DHCPv6 sockets to the kernel pppN device and reads the container's Ethernet MAC from its access device, with no Ze interface backend or logical-interface configuration loaded.",
	"internal/le/test/deployment/vpppppoe/product_ipv6_raw_linux.go":       "standalone CPE wire probe running inside the independent pppd client container; reads the ifindex and MAC of the container's access Ethernet device for raw AF_PACKET PPPoE probes, with no Ze interface backend or logical-interface configuration loaded.",
	"internal/plugins/vrrp/register.go":                                    "waitDevicePresent polls for the macvlan vrrp just asked iface to create, and needs kernel presence rather than a logical-name lookup: resolver.resolve returns a cached Binding without touching the kernel (component/iface/resolve.go), so a hit would not prove the device exists yet.",
	"internal/plugins/vrrp/solicitednode_linux.go":                         "post-resolution: joinSolicitedNode names the macvlan vrrp itself created (instance.dev, from iface.ComposeOwnedDeviceName in engine.go), a kernel device rather than a config-sourced logical name, to get the ifindex its AF_PACKET membership socket binds to.",
	"internal/plugins/vrrp/transport/backend_linux.go":                     "post-resolution: the parent goes through iface.Resolve, and this call names the macvlan vrrp itself created (engine.go passes the generated device), a kernel device rather than a config-sourced logical name, to get the *net.Interface its sockets need.",
	"internal/chaos/peer/simulator_actions_iface_linux.go":                 "chaos fault injector manipulating a raw veth it created inside its own private netns (integration harness); the iface param is an explicit operator/test input, never a ze logical-interface name, and the chaos simulator process has no iface backend loaded.",
	"internal/test/runner/netns_linux.go":                                  "functional-test runner bringing the literal \"lo\" loopback up inside a fresh per-test network namespace it just created (Fix B netns launch mode); \"lo\" is a fixed kernel device name, not a config-sourced logical selector, and the test-runner process has no iface backend loaded.",
	"internal/test/userns/userns_linux.go":                                 "loopbackUp resolves the literal \"lo\" created by the kernel in the new CLONE_NEWNET namespace Enter just made; it is test namespace topology, never an operator's logical interface selector.",
	"internal/test/dhcpprobe/probe_linux.go":                               "DHCPv4 probe client for .ci tests, querying the literal veth pair it created and the server-side end it addresses; it runs outside Ze with no interface backend or logical selector.",
	"internal/test/msslab/msslab_linux.go":                                 "MSS clamp lab for tests, querying the literal veth pairs it created to send and capture TCP SYNs; it runs outside Ze with no interface backend or logical selector.",
	"internal/test/pppoeac/script_linux.go":                                "scripted PPPoE access concentrator for tests, binding the literal veth end its caller created; it runs outside Ze with no interface backend or logical selector.",
	"internal/test/fixture/plugin_fixture_06_ddos_linux.go":                "compiled netlink socket fixture querying the literal veth pair it created inside its test namespace; the fixture process has no Ze interface backend or logical selector.",
	"internal/test/fixture/plugin_fixture_08_tunnel_ttl_linux.go":          "compiled tunnel fixture reading back the outer-header TTL the kernel stores on the tunnel netdev the test just created; the value is a device attribute no `show interface` reports, the name is fixture state, and the fixture process has no Ze interface backend or logical selector.",
	"internal/test/fixture/routing_fixture_linux.go":                       "compiled routing fixture querying literal veth and decoy devices it created inside its test namespace; these names are fixture state, not operator config.",
	"internal/test/fixture/pppoe_client_renegotiation_linux.go":            "compiled PPPoE client fixture binding the scripted access concentrator to the literal veth end its .ci declares with netns-link, and reading back the PPP device the .ci's pppoe-client names, inside the test's own namespace; the fixture process has no Ze interface backend or logical selector.",
	"internal/test/fixture/pppoe_radius_cos_linux.go":                      "compiled PPPoE RADIUS CoS fixture reading the VLAN QoS maps the kernel holds for the literal access device its .ci configures, beside the maps show interface reports for it; the kernel read is the independent half of that comparison, the name is fixture topology, and the fixture process has no Ze interface backend or logical selector.",
	"internal/test/fixture/plugin_fixture_08_flap.go":                      "compiled link-flap fixture waiting for the literal zeflapv0/zeflapv1 veth pair the daemon creates from its .ci, inside the test's own namespace, before it changes their link state with ip; the names are fixture topology, and the fixture process has no Ze interface backend or logical selector.",
	"internal/test/fixture/plugin_fixture_08_iface.go":                     "compiled tunnel-restart fixture reading the kernel ifindex of the literal trs0 tunnel Ze created from its .ci, inside the test namespace, to prove a daemon restart keeps the same device; only the kernel index answers that, and the fixture process has no Ze interface backend or logical selector.",
	"internal/test/fixture/pppoe_radius_lifecycle_linux.go":                "compiled PPPoE RADIUS lifecycle fixture querying the kernel-assigned pppN interface reported by show pppoe session inside its test namespace to read the point-to-point gateway address and root TBF qdisc rate; pppN is kernel-assigned per session and the fixture process has no Ze interface backend or logical selector.",
	"internal/test/fixture/bgp_best_route_redistribution.go":               "compiled BGP redistribution fixture verifying the literal zeac17 runner-owned test link is up inside its test namespace; the name is fixture topology, and the fixture process has no Ze interface backend or logical selector.",
	"internal/test/fixture/iface_peer_end_linux.go":                        "compiled interface peer-end inspection fixture querying the literal veth peer link inside a container's network namespace through a netlink handle bound to that namespace; the name is fixture topology, not an operator logical selector.",
	"internal/test/fixture/tunnel_fixture_l2tp_ncp_lifetime.go":            "compiled L2TP NCP lifetime fixture reading IPv4 addresses off the kernel-assigned pppN device in the test namespace; pppN names are kernel-assigned per session and the fixture process has no Ze interface backend or logical selector.",
	"internal/test/fixture/tunnel_fixture_pppoe_linux.go":                  "compiled PPPoE fixture querying the literal interface passed by its test driver; the fixture process has no Ze interface backend or logical selector.",
	"internal/test/fixture/dhcp_fixture_probe_learned_linux.go":            "compiled dhcp/probe-learned fixture polling the literal WAN and LAN veth ends its .ci step names, inside the test's own namespace, for the lease address and the prefix route; the names are fixture topology, and the fixture process has no Ze interface backend or logical selector.",
	"internal/test/fixture/dns_resolver_forward_dhcpv4_lease_linux.go":     "compiled DNS resolver fixture polling the literal zerd40/zerd41 veth pair it created for the DHCPv4 lease exchange inside its test namespace; the names are fixture topology, and the fixture process has no Ze interface backend or logical selector.",
	"internal/test/fixture/dns_source_received_interface_linux.go":         "compiled DNS received-interface fixture reading the ifindex and prefix routes of the literal veth ends it created to send router advertisements inside its test namespace; the names are fixture topology, and the fixture process has no Ze interface backend or logical selector.",
	"internal/test/fixture/dns_source_router_follows_ra_rdnss_linux.go":    "compiled RA RDNSS fixture reading the ifindex of the literal zerdnss1 advertiser veth it created, to send router advertisements from it inside its test namespace; the name is fixture topology, and the fixture process has no Ze interface backend or logical selector.",
	"internal/test/fixture/vrrp_accept_mode_linux.go":                      "compiled VRRP accept-mode fixture querying the literal veth pair vrrpAcceptModeSetup just created inside its test namespace; the fixture process has no Ze interface backend or logical selector.",
	"internal/core/probe/socket_linux.go":                                  "datagramBindAddr turns the zone of a probe's source address (fe80::1%eth0 from the `source` leaf of ping and traceroute) into the sockaddr's ZoneId for the unprivileged datagram ICMP bind. The raw socket path hands the same string to net.ListenConfig, which resolves the zone inside the standard library by the same kernel name lookup, so the datagram bind resolves the zone exactly as the raw bind does; the leaf has always taken a kernel zone, never a Ze logical name, and internal/core/probe is a core leaf that cannot reach internal/component/iface.",
	"internal/test/fixture/vrrp_track_linux.go":                            "compiled VRRP priority-decrement fixture querying the veth pair and tracked link it created inside its test namespace, to take the tracked link down and to bind the AF_PACKET capture that reads the advertised priority byte; the fixture process has no Ze interface backend or logical selector.",
	"internal/test/fixture/plugin_fixture_clamped_path_linux.go":           "compiled netns fixture programming the literal veth pairs and loopback it created inside the three namespaces it just made, through a netlink handle bound to each namespace; the names are fixture topology, and the fixture process has no Ze interface backend or logical selector.",
	"internal/test/fixture/plugin_fixture_scoped_peer_prefix_linux.go":     "compiled scoped-peer prefix-refresh fixture querying the literal sp/p0 and sn/n0 veth pairs it created and the loopback of its own test namespaces, through netlink handles bound to those namespaces, to control address generation, change covering prefixes and read back listener sentinels and the TCP-preserving host route; the names are fixture topology, not operator logical interface selectors.",
	"internal/test/fixture/plugin_fixture_rfc2545_condition_flip_linux.go": "compiled RFC 2545 condition-flip fixture querying the literal sp/p0 and sn/n0 veth pairs it created and the loopback of its own three test namespaces, through netlink handles bound to those namespaces, to configure addresses, manage loopback sentinels, toggle the covering /64 prefix and verify the retained peer host route; the names are fixture topology, not operator logical interface selectors.",
	"internal/test/fixture/plugin_fixture_rfc2545_joint_subnet_linux.go":   "compiled RFC 2545 joint-subnet fixture reading back the literal veth pairs and the br0 bridge it created inside its own test namespaces, through a netlink handle bound to each namespace, to prove the peer and master indexes of the topology it built; the names are fixture topology, and the fixture process has no Ze interface backend or logical selector.",
	"internal/test/fixture/plugin_fixture_rfc2545_third_party_linux.go":    "compiled RFC 2545 third-party fixture reading the ifindex of the literal sender veth it created inside its own test namespace, through a netlink handle bound to that namespace; the name is fixture topology, and the fixture process has no Ze interface backend or logical selector.",
	"internal/test/fixture/bfd_fixture_link_local_linux.go":                "compiled BFD link-local fixture finding the literal veth pairs it created itself, to set their MACs, address and permanent neighbor entry, to bind the AF_PACKET writer and capture on each far end, and to delete them at teardown; the names are fixture topology, and the fixture process has no Ze interface backend or logical selector.",
	"internal/test/fixture/register_sflow_agent_address_linux.go":          "compiled sFlow agent-address fixture finding the literal sfproof0/sfproof1 veth pair it created itself, to address it and to read the addresses and ifindex back; the names are fixture topology, and the fixture process has no Ze interface backend or logical selector.",
	"internal/test/fixture/storage_consumer_tc.go":                         "compiled storage traffic-control consumer fixture finding the literal zs<pid> dummy link it created itself, to install the custom root fq_codel through netlink and to read the root qdisc back across the daemon restart; the name is fixture topology, and the fixture process has no Ze interface backend or logical selector.",
	"internal/plugins/dhcpserver/neighbor_linux.go":                        "post-resolution: listenInterface resolves the configured listen-interface through iface.ResolveDevice, and replyDestination passes that kernel device here to read and write the neighbor entry a reply to a client with no address needs.",
	"internal/le/setup/system.go":                                          "le setup on the developer's host reads the addresses of the literal loopback device (\"lo\" on Linux, \"lo0\" on Darwin) to decide which test loopback aliases it still owes; the name is a fixed kernel device chosen by GOOS, never an operator's logical interface, and the le process has no Ze interface backend loaded.",
	"internal/component/kernelcap/probe_next_table_linux.go":               "resolves literal \"lo\" inside a throwaway network namespace for the rtnetlink next-table kernel capability probe.",
	"internal/core/network/address_detection_linux.go":                     "zoneLink resolves an IPv6 address zone name (already a kernel device name from netip.Addr.Zone()) to its kernel link index to check IPv6 DAD state; internal/core/network is a core leaf that cannot import internal/component/iface.",
	"internal/core/vrfnet/udp.go":                                          "DeviceIndex resolves an already-resolved kernel VRF device name to its OS ifindex for VRF-bound UDP sockets; internal/core/vrfnet is a core leaf that cannot import internal/component/iface.",
	"internal/plugins/fib/kernel/nexthop_linux.go":                         "resolveLoopbackIndex resolves the literal \"lo\" loopback device as a fallback after iface.ResolveLinuxIndex(\"lo\"), never a config-sourced logical selector.",
	"internal/plugins/iface/vpp/host_netns_linux.go":                       "hostDevice and hostDeviceDown inspect and down Linux netdev names in the host network namespace for VPP LCP host-side setup; owned by the VPP interface backend itself.",
	"internal/test/fixture/fib_kernel_vpp_parity_linux.go":                 "compiled FIB kernel/VPP parity fixture cleaning up the literal parityDummyLink dummy device it creates in its own test run; fixture topology, no Ze interface backend in the fixture process.",
	"internal/test/fixture/gr_restart_vrf_linux.go":                        "compiled GR-VRF restart fixture resolving the literal \"lo\" loopback, the yellow VRF link, and the blue/yellow VRF devices it creates and deletes inside its own test namespace to verify redirect routes across daemon restart; the names are fixture topology, and the fixture process has no Ze interface backend or logical selector.",
}

// patterns match a direct kernel name->device resolution CALL. The trailing '('
// keeps comments (LinkByName mentioned in prose) and function-value references
// (var x = net.InterfaceByName) from matching -- only actual calls count.
var patterns = []*regexp.Regexp{
	regexp.MustCompile(`\bnet\.InterfaceByName\(`),
	regexp.MustCompile(`\.LinkByName\(`),
	regexp.MustCompile(`\bSIOCGIFINDEX\b`),
}

// stripComment returns the code portion of a Go source line, dropping a leading
// or trailing "//" comment so a pattern mentioned only in prose (a comment that
// names net.InterfaceByName) does not register as a call. It cuts at the first
// "//" preceded by whitespace -- gofmt always separates a trailing comment from
// code by a space or tab -- so a "://" inside a string literal (preceded by ':',
// not whitespace) is left intact. Returns "" for a full-line comment or blank
// line.
func stripComment(line string) string {
	if strings.HasPrefix(strings.TrimSpace(line), "//") {
		return ""
	}
	for i := 1; i+1 < len(line); i++ {
		if line[i] == '/' && line[i+1] == '/' && (line[i-1] == ' ' || line[i-1] == '\t') {
			return line[:i]
		}
	}
	return line
}

// allowedBy answers the allowlist entry that exempts rel, and whether one does.
// A directory entry (trailing "/") matches any file beneath it; a file entry
// matches only that exact path, so a file prefix cannot accidentally exempt a
// sibling like "register.go2.go".
//
// It answers WHICH entry rather than a bare yes, because the entries are a
// population of their own. An entry that suppresses no site is an exemption
// nobody rechecked, and the walk is the only thing that can tell.
func allowedBy(rel string) (string, bool) {
	for prefix := range allowlist {
		if strings.HasSuffix(prefix, "/") {
			if strings.HasPrefix(rel, prefix) {
				return prefix, true
			}
		} else if rel == prefix {
			return prefix, true
		}
	}
	return "", false
}

// Check scans tree and answers every direct kernel resolution site outside the
// allowlist, sorted by file and line.
//
// floor is the smallest population that counts as having read the tree, and it
// is a parameter because a fixture is not a checkout: le passes scanFloor and a
// test naming a two-file tree passes 0. tracked_build.go already takes its own
// floor this way, for the same reason.
//
// The error is about the SCAN rather than about the tree: a file the walk
// listed and could not read, or a population too small to be the tree the
// caller meant. Either one means the gate did not judge what it was asked to
// judge, and saying so is the whole difference between a clean tree and an
// unread one.
func Check(tree string, floor int) (Findings, error) {
	findings, _, err := check(tree, floor)
	return findings, err
}

// CheckCheckout is Check plus the accounting over the allowlist itself, for a
// caller that is judging the real repository.
//
// The two are separate because the allowlist is written for THIS tree. A unit
// test scanning a fixture legitimately matches almost none of it, so a dead
// entry means "wrong tree" there and "unjustified exemption" here, and only the
// caller knows which tree it handed over.
func CheckCheckout(tree string, floor int) (Findings, error) {
	findings, matched, err := check(tree, floor)
	if err != nil {
		return nil, err
	}
	if err := verifyAllowlistIsLive(matched); err != nil {
		return nil, err
	}
	return findings, nil
}

func check(tree string, floor int) (Findings, map[string]bool, error) {
	var findings Findings
	scanned := 0
	matched := make(map[string]bool, len(allowlist))

	for _, root := range roots {
		dir := filepath.Join(tree, root)
		// A root this tree does not hold contributes no code, which is a
		// different fact from a file that cannot be read. The floor below is
		// what keeps that from becoming a gate over nothing.
		if info, statErr := os.Stat(dir); statErr != nil || !info.IsDir() {
			continue
		}

		walkErr := filepath.WalkDir(dir, func(path string, entry os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if entry.IsDir() {
				return nil
			}
			if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			rel, relErr := filepath.Rel(tree, path)
			if relErr != nil {
				return relErr
			}
			rel = filepath.ToSlash(rel)
			scanned++
			// An exempt file is scanned rather than skipped, and its sites are
			// then dropped. Skipping would make "this entry did work" mean only
			// "a file exists under it", which stays true for an entry whose file
			// no longer performs the call it was excused for.
			sites, scanErr := scanFile(path, rel)
			if scanErr != nil {
				return scanErr
			}
			if prefix, exempt := allowedBy(rel); exempt {
				if len(sites) != 0 {
					matched[prefix] = true
				}
				return nil
			}
			findings = append(findings, sites...)
			return nil
		})
		if walkErr != nil {
			return nil, nil, fmt.Errorf("scan error in %s: %w", root, walkErr)
		}
	}

	if scanned < floor {
		var tb textbuf.Buffer
		return nil, nil, errScannedTooLittle(tb.Str("only ").Int(int64(scanned)).
			Str(" Go files scanned under cmd, internal and pkg (floor ").Int(int64(floor)).
			Str("): this is not the tree the gate was asked to judge, so it judged almost nothing").String())
	}

	sort.Slice(findings, func(i, j int) bool {
		if findings[i].File != findings[j].File {
			return findings[i].File < findings[j].File
		}
		return findings[i].Line < findings[j].Line
	})
	return findings, matched, nil
}

// errScannedTooLittle is the floor's error, spelled as a type so a caller can
// tell an unread tree from an unreadable file.
type errScannedTooLittle string

func (e errScannedTooLittle) Error() string { return string(e) }

// ErrDeadAllowlistEntry names an allowlist entry that suppressed no resolution
// site in the tree the walk just read.
var ErrDeadAllowlistEntry = errors.New("an iface-resolution allowlist entry suppresses nothing")

// verifyAllowlistIsLive accounts for the allowlist itself.
//
// The entries are a population, and the walk is the only producer that can say
// which of them still do anything. A file-level accounting cannot: every file
// the walk read was either scanned or exempted, so it balances by construction
// and proves nothing.
//
// An entry counts as doing work only where it SUPPRESSED a site. The weaker
// reading, that a file exists under it, stays true for an entry whose file no
// longer resolves directly, which is the second way an exemption rots.
//
// A dead entry is not a tidiness matter. It states that direct kernel
// resolution is legitimate at a path. It keeps stating that for whatever code
// arrives at that path next, with nobody having judged it.
func verifyAllowlistIsLive(matched map[string]bool) error {
	coverage, err := population.Exemptions("iface-resolution allowlist", allowlist, matched)
	if err != nil {
		return err
	}
	if len(coverage.Unexcused) == 0 {
		return nil
	}
	var tb textbuf.Buffer
	return fmt.Errorf("%w: %s -- delete the entry, or correct the path it was meant to name",
		ErrDeadAllowlistEntry, tb.Join(coverage.Unexcused, ", ").String())
}

// scanFile answers every direct resolution site in one file.
func scanFile(path, rel string) (Findings, error) {
	file, err := os.Open(path) //nolint:gosec // the path comes from this tool's own walk
	if err != nil {
		return nil, err
	}
	defer file.Close() //nolint:errcheck // read-only

	var findings Findings
	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 1024*1024), 1024*1024)
	number := 0
	for scanner.Scan() {
		number++
		line := scanner.Text()
		code := stripComment(line)
		if code == "" {
			continue
		}
		for _, pattern := range patterns {
			if pattern.MatchString(code) {
				findings = append(findings, Finding{File: rel, Line: number, Code: strings.TrimSpace(line)})
				break
			}
		}
	}
	return findings, scanner.Err()
}

// Answer is the `le arch iface-resolution` command. A bare line runs the gate,
// as the `check` action does: hooks and verify stages call it bare, and a bare
// listing would answer them 0 with nothing judged. Every other line is the
// table's, which refuses a word naming no action with 2.
func Answer(args []string) (any, int) {
	if len(args) == 0 {
		return table.Answer([]string{checkVerb})
	}
	return table.Answer(args)
}

// answerCheck runs the gate over what it judges. The table has already refused
// any word after the verb.
func answerCheck() (any, int) {
	tree, err := lepath.Root()
	if err != nil {
		fmt.Fprintf(os.Stderr, "iface-resolution: %v\n", err) //nolint:errcheck // CLI output
		return nil, 2
	}

	// CheckCheckout rather than Check: this caller resolved the real repository
	// root, so an allowlist entry matching nothing here is an exemption that has
	// stopped naming anything, not a fixture that never held the file.
	findings, err := CheckCheckout(tree, scanFloor)
	if err != nil {
		// 2 rather than 1: the script answered 2 for a scan that did not
		// complete, which is a different fact from a tree holding a violation.
		fmt.Fprintf(os.Stderr, "iface-resolution: %v\n", err) //nolint:errcheck // CLI output
		return nil, 2
	}

	if len(findings) > 0 {
		return findings, 1
	}
	return findings, 0
}
