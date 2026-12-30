// Design: docs/architecture/testing/interop.md -- rendered, isolated Docker labs.
// Related: run.go -- suite construction and immutable image references.
package bgp

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/le/interoplab"
	"github.com/ze-software/ze/internal/test/labconfig"
)

const (
	baseIPv4Prefix = "172.30.0."
	baseIPv6Prefix = "fd00:1e:0::"
	// stayRTRExportPort serves StayRTR's HTTP VRP export, /rpki.json.
	stayRTRExportPort = 9847
	// stayRTRServePort is StayRTR's RTR listener, the port each scenario's
	// ze.conf names for its cache-server.
	stayRTRServePort = 8282
)

// stayRTRReadyCommand is the readiness probe of a StayRTR cache: its VRP
// export holds a prefix, and its RTR listener accepts.
//
// The export alone proves neither. StayRTR v0.6.4 starts the HTTP export
// before it reads the VRP file, answers it with status 200 and `"roas":null`
// until then, and binds the RTR listener only after the read. Ze started on
// that answer queries a cache that refuses the connection or answers No Data
// Available, and RFC 8210 Section 6 then has Ze wait the default Retry
// Interval, 600 seconds, before it asks that cache again: "If the router has
// never issued a successful query against a particular cache, it SHOULD retry
// periodically using the default Retry Interval, above."
func stayRTRReadyCommand() []string {
	var script textbuf.Buffer
	script.Str("wget -q -O - http://127.0.0.1:").Int(stayRTRExportPort).
		Str(`/rpki.json | grep -q '"prefix"' && nc -z 127.0.0.1 `).Int(stayRTRServePort)
	return []string{"sh", "-c", script.String()}
}

const zeCLIConfig = `
system {
	authentication {
		user interop {
			password "$2a$04$UlwuiuH82Unfsq.XEMPGJeDkXwbm3KW.nvVaVXOd/JeFK8VjMjrQO"
		}
	}
}

environment {
	ssh {
		enabled true
		server main {
			ip 127.0.0.1;
			port 2222;
		}
	}
}
`

var containerRoles = []string{
	"ze", peerFRR, peerBIRD, peerGoBGP, peerBMP, peerRPKI, peerInject, peerSpeaker,
	peerSpeaker2, peerSpeaker3, peerKeepalived, peerStayRTR, peerStayRTRStandby, peerPMACCT, peerFRRTransit, peerFRRSink,
	peerDnsmasq, peerDnsmasqB, peerKea, peerNginx, peerZePeer, peerFreeRtr, peerTeraplane,
	peerIRR, peerPeeringDB,
}

// kernelCapIfaceVRF names the Ze kernel capability required by scenarios that
// attach interfaces to Linux VRFs (`CONFIG_NET_VRF`).
const kernelCapIfaceVRF = "iface-vrf"

// scenarioKernelCapabilities declares the kernel capabilities needed by
// individual scenarios in the general interop suite that configure kernel
// dataplane features. Pure control-plane BGP/OSPF/IS-IS/BFD/RPKI/BMP scenarios
// omit entries and require no special Ze kernel capabilities.
var scenarioKernelCapabilities = map[string][]string{
	"ospf-ipsec-frr":             {"ipsec", "ipsec-esp-ipv6", "ipsec-transform-hmac-sha256"},
	"ospf-ipsec-ah-frr":          {"ipsec", "ipsec-transform-hmac-sha256"},
	scenarioAddressGroupURLNginx: {"firewall-nftables"},
}

// zeWritesNetSysctls reports whether the ze of the scenario in directory scenario,
// which starts from zeConfig, writes sysctls of its network namespace while it runs.
func zeWritesNetSysctls(scenario string, zeConfig *config.Tree) bool {
	if networkBlock := zeConfig.GetContainer("network"); networkBlock != nil {
		if len(networkBlock.GetList("instance")) > 0 {
			return true
		}
	}
	return regularFile(filepath.Join(scenario, "keepalived.conf"))
}

func scenarioPlans(root, producer, suffix string, sources []interoplab.ScenarioSource) ([]interoplab.ScenarioPlan, error) {
	candidates, err := subnetCandidates()
	if err != nil {
		return nil, err
	}
	var name textbuf.Buffer
	networkName := name.Str("ze-iop-").Str(suffix).String()
	plans := make([]interoplab.ScenarioPlan, 0, len(sources))
	for _, source := range sources {
		dualStack, detectErr := needsIPv6(source.Directory)
		if detectErr != nil {
			return nil, detectErr
		}
		subnets := make([]interoplab.Subnet, len(candidates))
		for index, ipv4 := range candidates {
			subnets[index].IPv4 = ipv4
			if dualStack {
				subnets[index].IPv6 = ipv6For(ipv4)
			}
		}
		containers := make([]string, 0, len(containerRoles))
		for _, role := range containerRoles {
			containers = append(containers, containerName(role, suffix))
		}
		sourceCopy := source
		plans = append(plans, interoplab.ScenarioPlan{
			Source:             sourceCopy,
			Network:            interoplab.NetworkSpec{Name: networkName, Candidates: subnets},
			Containers:         containers,
			Links:              linkDeclarations[source.Name],
			KernelCapabilities: scenarioKernelCapabilities[source.Name],
			Prepare: func(_ context.Context, prepare interoplab.PrepareContext) (interoplab.PreparedScenario, error) {
				return prepareScenario(root, producer, suffix, prepare)
			},
		})
	}
	return plans, nil
}

func subnetCandidates() ([]netip.Prefix, error) {
	if value := os.Getenv("ZE_INTEROP_SUBNET_PREFIX"); value != "" {
		prefix, err := parsePrefixToken(value)
		if err != nil {
			return nil, fmt.Errorf("invalid ZE_INTEROP_SUBNET_PREFIX %q: %w", value, err)
		}
		return []netip.Prefix{prefix}, nil
	}
	if value := os.Getenv("ZE_INTEROP_SUBNET_INDEX"); value != "" {
		index, err := strconv.Atoi(value)
		if err != nil {
			return nil, fmt.Errorf("invalid ZE_INTEROP_SUBNET_INDEX %q", value)
		}
		if index < 0 || index > 767 {
			return nil, errors.New("ZE_INTEROP_SUBNET_INDEX must be between 0 and 767")
		}
		pools := [][2]byte{{172, 30}, {172, 31}, {10, 254}}
		pool := pools[index/256]
		return []netip.Prefix{netip.PrefixFrom(netip.AddrFrom4([4]byte{pool[0], pool[1], byte(index % 256), 0}), 24)}, nil
	}
	candidates := make([]netip.Prefix, 0, 768)
	for _, pool := range [][2]byte{{172, 30}, {172, 31}, {10, 254}} {
		for third := range 256 {
			addr := netip.AddrFrom4([4]byte{pool[0], pool[1], byte(third), 0})
			candidates = append(candidates, netip.PrefixFrom(addr, 24))
		}
	}
	return candidates, nil
}

func parsePrefixToken(value string) (netip.Prefix, error) {
	value = strings.TrimSuffix(value, ".")
	var prefix textbuf.Buffer
	return netip.ParsePrefix(prefix.Str(value).Str(".0/24").Slice())
}

func ipv6For(ipv4 netip.Prefix) netip.Prefix {
	octets := ipv4.Addr().As4()
	addr := netip.AddrFrom16([16]byte{
		0xfd, 0x00,
		0x00, octets[1],
		0x00, octets[2],
	})
	return netip.PrefixFrom(addr, 64)
}

func needsIPv6(root string) (bool, error) {
	scenarioRoot, err := os.OpenRoot(root)
	if err != nil {
		return false, err
	}
	returnValue := false
	walkErr := fs.WalkDir(scenarioRoot.FS(), ".", func(relative string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			return nil
		}
		data, readErr := scenarioRoot.ReadFile(relative)
		if readErr != nil {
			return readErr
		}
		if !utf8.Valid(data) {
			return nil
		}
		text := string(data)
		if strings.Contains(text, baseIPv6Prefix) {
			returnValue = true
			return nil
		}
		// A link-local placeholder renders from the lab's IPv6 prefix
		// (linkLocalAt), so a scenario carrying one needs that prefix even
		// when no file names a global IPv6 address.
		for owner := range linkLocalOwners {
			if strings.Contains(text, linkLocalOwners[owner].placeholder) {
				returnValue = true
				return nil
			}
		}
		if relative == zeConfigFile || relative == zePeerConfigFile {
			if zeRunsOSPFv3(text) {
				returnValue = true
			}
			if zeRunsISISIPv6(text) {
				returnValue = true
			}
		}
		if frrConfigFileName(relative) && frrNeedsIPv6(text) {
			returnValue = true
		}
		return nil
	})
	return returnValue, errors.Join(walkErr, scenarioRoot.Close())
}

// frrConfigFileName reports whether a scenario file is the config of an FRR
// container: frr.conf, and the frr-<role>.conf of a second FRR peer
// (frr-sink.conf, frr-backup.conf).
func frrConfigFileName(relative string) bool {
	name := filepath.Base(relative)
	return strings.HasPrefix(name, peerFRR) && strings.HasSuffix(name, ".conf")
}

// frrNeedsIPv6 reports whether an FRR config needs an IPv6 address on the
// shared bridge: it opens an IPv6 BGP address family, or runs IS-IS for IPv6
// on an interface.
//
// FRR 10.7.1 bgp_zebra_nexthop_set (bgpd/bgp_zebra.c) ends an IPv4 session
// over a directly connected interface with no IPv6 link-local ("nexthop_set
// failed ... resetting connection", NOTIFICATION FSM Error 5/0) once the peer
// has any IPv6 address family configured (peer->afc[AFI_IP6][safi]); 10.3.1
// let every IPv4 session without a link-local through. Docker removes the
// link-local from eth0 on a network without IPv6, so such a scenario never
// establishes on an IPv4-only lab network. FRR isisd advertises IPv6
// reachability from the interface's IPv6 addresses, and RFC 5308 Section 2
// fills a Hello's Interface Address TLV with link-local addresses only.
//
// The scan reads statements, one per line: FRR writes a comment as a line
// starting with `!`, which matches neither form.
func frrNeedsIPv6(text string) bool {
	for line := range strings.Lines(text) {
		statement := strings.TrimSpace(line)
		if strings.HasPrefix(statement, "address-family ipv6") {
			return true
		}
		if strings.HasPrefix(statement, "ipv6 router isis") {
			return true
		}
	}
	return false
}

// zeRunsOSPFv3 reports whether a Ze config opens an `address-family` block
// inside an `ospf` block. Every family that container holds (ipv6,
// ipv6-unicast, ipv6-multicast, ipv4-unicast, ipv4-multicast in
// ze-ospf-conf.yang) is an OSPFv3 instance, RFC 5838 carrying IPv4 too, and
// OSPFv3 sends from an IPv6 link-local, which Docker removes from eth0 on a
// network without IPv6. The scan follows block paths (zeOpensBlock), because
// the parser accepts both `address-family ipv6 { ... }` and
// `address-family { ipv6 { ... } }`.
func zeRunsOSPFv3(text string) bool {
	return zeOpensBlock(text, func(path []string) bool {
		ospf := slices.Index(path, "ospf")
		return ospf >= 0 && slices.Contains(path[ospf+1:], "address-family")
	})
}

// zeRunsISISIPv6 reports whether a Ze config opens an `ipv6-unicast` entry of
// an `address-family` list inside an `isis` block (ze-isis-conf.yang). That
// entry turns IPv6 on for the interface, and RFC 5308 Section 2: "For Hello
// PDUs, the "Interface Address" TLV MUST contain only the link-local IPv6
// addresses assigned to the interface that is sending the Hello." Docker
// removes the link-local from eth0 on a network without IPv6.
func zeRunsISISIPv6(text string) bool {
	return zeOpensBlock(text, func(path []string) bool {
		isis := slices.Index(path, "isis")
		if isis < 0 {
			return false
		}
		family := slices.Index(path[isis+1:], "address-family")
		if family < 0 {
			return false
		}
		return slices.Contains(path[isis+1+family+1:], "ipv6-unicast")
	})
}

// zeOpensBlock reports whether a Ze config opens a block whose path, the
// words of every open block outermost first, satisfies match. It follows
// block paths rather than matching text, so a block opens in either the flat
// (`a b { ... }`) or the nested (`a { b { ... } }`) spelling, and a comment
// naming one configures nothing. The input is a scenario file from the
// repository, so the open block count is bounded by that file. An
// unterminated quote, which the parser refuses, reads as one word running to
// the end of the file.
func zeOpensBlock(text string, match func(path []string) bool) bool {
	var path []string      // The words of every open block, outermost first.
	var depths []int       // The length of path before each open block.
	var statement []string // The words since the last statement end.
	for index := 0; index < len(text); index++ {
		switch character := text[index]; character {
		case '#':
			for index < len(text) && text[index] != '\n' {
				index++
			}
			statement = statement[:0]
		case '\n', ';':
			statement = statement[:0]
		case ' ', '\t', '\r':
		case '{':
			depths = append(depths, len(path))
			path = append(path, statement...)
			statement = statement[:0]
			if match(path) {
				return true
			}
		case '}':
			statement = statement[:0]
			if len(depths) > 0 {
				path = path[:depths[len(depths)-1]]
				depths = depths[:len(depths)-1]
			}
		case '"', '\'':
			end := strings.IndexByte(text[index+1:], character)
			if end < 0 {
				end = len(text) - index - 1
			}
			statement = append(statement, text[index+1:index+1+end])
			index += end + 1
		default:
			end := index
			for end < len(text) && !strings.ContainsRune(" \t\r\n;{}#\"'", rune(text[end])) {
				end++
			}
			statement = append(statement, text[index:end])
			index = end - 1
		}
	}
	return false
}

func prepareScenario(root, producer, suffix string, prepare interoplab.PrepareContext) (interoplab.PreparedScenario, error) {
	var name textbuf.Buffer
	renderedName := name.Str(prepare.Source.Name).Byte('-').Str(suffix).String()
	rendered := filepath.Join(root, "tmp", interoplab.RenderedConfigDirectory, renderedName)
	if err := os.RemoveAll(rendered); err != nil {
		return interoplab.PreparedScenario{}, err
	}
	rendering, renderErr := renderScenario(prepare.Source.Directory, rendered, prepare.Network)
	if renderErr != nil {
		return interoplab.PreparedScenario{Cleanup: func() error { return os.RemoveAll(rendered) }}, renderErr
	}
	linkLocals := rendering.linkLocals
	peers, err := scenarioPeers(producer, rendered, suffix, prepare.Network, rendering)
	cleanup := func() error { return os.RemoveAll(rendered) }
	prestarts, prestartErr := renderPrestarts(prepare.Source.Name, scenarioPrestarts[prepare.Source.Name], linkLocals, prepare.Network)
	if prestartErr != nil {
		return interoplab.PreparedScenario{Cleanup: cleanup}, prestartErr
	}
	if err != nil {
		return interoplab.PreparedScenario{Peers: peers, Cleanup: cleanup}, err
	}
	peers, err = prepareRegisteredPeersWithRoot(peers, root, rendered, prepare.Source.Name)
	if err != nil {
		return interoplab.PreparedScenario{Peers: peers, Cleanup: cleanup}, err
	}
	peers, err = addHostAddresses(peers, prepare.Source.Name, scenarioHostAddresses[prepare.Source.Name], prepare.Network)
	if err != nil {
		return interoplab.PreparedScenario{Peers: peers, Cleanup: cleanup}, err
	}
	// A container owns the link-local its placeholder names because some file
	// of the scenario uses that address, never because of the scenario's name.
	// It is assigned in the container's Prestart, which the core's start
	// wrapper runs after the scenario's links (linkDeclarations) and before
	// the daemon, so the daemon's first interface snapshot already holds it.
	// The owner's scenario prestart follows it, and a prestart a registered
	// preparer set (a capture) runs last.
	for owner := range linkLocalOwners {
		if !linkLocals[owner] {
			continue
		}
		address := labconfig.LinkLocalAt(prepare.Network.IPv6, linkLocalOwners[owner].host)
		for i := range peers {
			if peers[i].Name == linkLocalOwners[owner].peer {
				peers[i].Prestart = linkLocalPrestart(address, prestarts[owner]) + peers[i].Prestart
			}
		}
	}
	return interoplab.PreparedScenario{Peers: peers, Cleanup: cleanup}, nil
}

// scenarioRendering is what renderScenario substituted into a scenario's
// files, so a question about a rendered file's addresses is answered from the
// render that wrote them rather than by reading the file back.
type scenarioRendering struct {
	// linkLocals records which link-local placeholders any file carried.
	linkLocals renderedLinkLocals
	// ipv6Files holds, by slash-separated path relative to the scenario, each
	// file into which the render wrote a lab IPv6 address: the base IPv6
	// prefix replaced by the lab network's, or a link-local placeholder
	// rendered from it. A file absent from it carries no lab IPv6 address.
	ipv6Files map[string]bool
}

// rendersIPv6 reports whether the render wrote a lab IPv6 address into the
// file at relative, a slash-separated path inside the scenario.
func (rendering scenarioRendering) rendersIPv6(relative string) bool {
	return rendering.ipv6Files[relative]
}

// renderScenario copies a scenario's files to target with the lab's addresses
// filled in, and reports what it substituted: which link-local placeholders
// any file carried, and which files received a lab IPv6 address.
func renderScenario(source, target string, network interoplab.Network) (scenarioRendering, error) {
	rendering := scenarioRendering{ipv6Files: map[string]bool{}}
	ipv4 := network.IPv4.Addr().As4()
	ipv4Addr := netip.AddrFrom4([4]byte{ipv4[0], ipv4[1], ipv4[2], 0})
	var rendered textbuf.Buffer
	ipv4Token := strings.TrimSuffix(rendered.Addr(ipv4Addr).String(), "0")
	ipv6Token := ""
	if network.IPv6.IsValid() {
		ipv6Token = rendered.Reset().Str(
			strings.TrimSuffix(network.IPv6.Addr().String(), "::"),
		).Str("::").String()
	}
	sourceRoot, err := os.OpenRoot(source)
	if err != nil {
		return rendering, err
	}
	walkErr := fs.WalkDir(sourceRoot.FS(), ".", func(relative string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			targetRelative := filepath.FromSlash(relative)
			return os.MkdirAll(filepath.Join(target, targetRelative), 0o750)
		}
		data, readErr := sourceRoot.ReadFile(relative)
		if readErr != nil {
			return readErr
		}
		content := data
		if utf8.Valid(data) {
			text := strings.ReplaceAll(string(data), baseIPv4Prefix, ipv4Token)
			if ipv6Token != "" && strings.Contains(text, baseIPv6Prefix) {
				text = strings.ReplaceAll(text, baseIPv6Prefix, ipv6Token)
				rendering.ipv6Files[relative] = true
			}
			var carried renderedLinkLocals
			var renderErr error
			text, carried, renderErr = labconfig.RenderLinkLocals(text, network.IPv6)
			if renderErr != nil {
				return fmt.Errorf("%s: %w", relative, renderErr)
			}
			for owner := range carried {
				rendering.linkLocals[owner] = rendering.linkLocals[owner] || carried[owner]
				rendering.ipv6Files[relative] = rendering.ipv6Files[relative] || carried[owner]
			}
			if relative == "inject.msg" {
				text = renderInjectedNextHops(text, ipv4)
			}
			// Every ze config gets the CLI block: each reload one replaces the
			// running config, and a scenario that lost the `interop` user at
			// SIGHUP would fail every assertion after it for a reason that has
			// nothing to do with what it tests. A config that a restarted ze
			// starts with (grBitsKernelFile) needs it for the same reason.
			if relative == zeConfigFile || relative == zeReloadConfigFile || relative == zePeerConfigFile || relative == grBitsKernelFile || isZeStepReloadConfig(relative) {
				text = rendered.Reset().Str(strings.TrimRight(text, "\n")).
					Byte('\n').Str(zeCLIConfig).String()
			}
			content = []byte(text)
		}
		targetPath := filepath.Join(target, filepath.FromSlash(relative))
		if writeErr := os.WriteFile(targetPath, content, 0o600); writeErr != nil {
			return writeErr
		}
		info, infoErr := entry.Info()
		if infoErr != nil {
			return infoErr
		}
		return os.Chmod(targetPath, info.Mode())
	})
	return rendering, errors.Join(walkErr, sourceRoot.Close())
}

// scenarioPeers builds the peer containers a rendered scenario's files call
// for. rendering is what renderScenario substituted into those files; a
// caller that prepares an unrendered fixture passes the zero value, which
// says no file received a lab IPv6 address.
func scenarioPeers(producer, scenario, suffix string, network interoplab.Network, rendering scenarioRendering) ([]interoplab.PeerConfig, error) {
	if !regularFile(filepath.Join(scenario, zeConfigFile)) {
		return nil, fmt.Errorf("missing ze.conf in %s", filepath.Base(scenario))
	}
	zeConfig, err := readZeConfig(filepath.Join(scenario, zeConfigFile))
	if err != nil {
		return nil, err
	}
	timeout := interoplab.ReadEnvironment(interoplab.EnvironmentOptions{}).SessionTimeout
	peers := make([]interoplab.PeerConfig, 0, len(containerRoles))
	var rendered textbuf.Buffer
	ready := func(command ...string) *interoplab.ReadyProbe {
		return &interoplab.ReadyProbe{Command: command, Timeout: 30 * time.Second, Interval: time.Second}
	}
	mount := func(source, target string) interoplab.Mount {
		return interoplab.Mount{Source: source, Target: target, ReadOnly: true}
	}

	// A scenario carrying pmbmpd.conf reads ze's BMP stream with pmacct, so ze's
	// own collector is not started for it: two collectors would be two readings
	// of one stream, and only the third-party one is interop evidence. Any
	// other scenario whose ze.conf runs the BMP sender gets ze's collector.
	// That collector is ready once it listens, so Ze, started after it, is
	// accepted at its first dial rather than refused into its 30 s redial.
	pmacctConfig := filepath.Join(scenario, "pmbmpd.conf")
	if regularFile(pmacctConfig) {
		peers = append(peers, interoplab.PeerConfig{Name: peerPMACCT, Container: containerName(peerPMACCT, suffix), Image: peerPMACCT, Host: 13,
			Mounts: []interoplab.Mount{mount(pmacctConfig, "/etc/pmacct/pmbmpd.conf")}, Command: []string{"-f", "/etc/pmacct/pmbmpd.conf"}})
	} else if zeSendsBMP(zeConfig) {
		peers = append(peers, interoplab.PeerConfig{Name: peerBMP, Container: containerName(peerBMP, suffix), Image: "ze", Host: 6,
			Arguments: []string{dockerEntrypointFlag, leBinary}, Command: []string{leTestWord, "interop-bgp", "bmp-collector"},
			Ready: listenerReadyProbe([]string{bmpCollectorPort})})
	}
	if path := filepath.Join(scenario, "inject.msg"); regularFile(path) {
		arguments, err := readArguments(scenario, "inject-args")
		if err != nil {
			return nil, err
		}
		command := make([]string, 0, 5+len(arguments)+1)
		command = append(command, leTestWord, "peer", "--port", "179", "--decode")
		command = append(command, arguments...)
		command = append(command, "/inject.msg")
		peers = append(peers, interoplab.PeerConfig{Name: peerInject, Container: containerName(peerInject, suffix), Image: "ze", Host: 9,
			Mounts: []interoplab.Mount{mount(path, "/inject.msg")}, Arguments: []string{dockerEntrypointFlag, leBinary}, Command: command})
	}
	if path := filepath.Join(scenario, "vrps.json"); regularFile(path) {
		peers = append(peers, interoplab.PeerConfig{Name: peerStayRTR, Container: containerName(peerStayRTR, suffix), Image: peerStayRTR, Host: 12,
			Mounts: []interoplab.Mount{mount(path, "/vrps.json")}, Ready: ready(stayRTRReadyCommand()...)})
	}
	// A second cache serving its own VRP set, for the failover and fail-back
	// between caches of different preference (rtr-stayrtr-preference).
	if path := filepath.Join(scenario, "vrps-standby.json"); regularFile(path) {
		peers = append(peers, interoplab.PeerConfig{Name: peerStayRTRStandby, Container: containerName(peerStayRTRStandby, suffix), Image: peerStayRTR, Host: 14,
			Mounts: []interoplab.Mount{mount(path, "/vrps.json")}, Ready: ready(stayRTRReadyCommand()...)})
	}
	if path := filepath.Join(scenario, "rpki-server"); regularFile(path) {
		arguments, err := readArguments(scenario, "rpki-server")
		if err != nil {
			return nil, err
		}
		command := append([]string{leMockWord, peerRPKI, "--bind", mockBindEveryAddress}, arguments...)
		peers = append(peers, interoplab.PeerConfig{Name: peerRPKI, Container: containerName(peerRPKI, suffix), Image: "ze", Host: 7,
			Arguments: []string{dockerEntrypointFlag, leBinary}, Command: command})
	}

	peers, err = addRegistryServers(peers, scenario, suffix)
	if err != nil {
		return nil, err
	}

	// A scenario carrying nginx.conf runs an HTTPS file server peer ahead of Ze
	// so nginx is listening on :443 before Ze's initial address-group fetch.
	// Ephemeral CA + IP-SAN leaf TLS material is generated for the run's subnet,
	// mounted into nginx and trusted in Ze via SSL_CERT_FILE.
	var nginxTLS nginxLabTLS
	hasNginx := regularFile(filepath.Join(scenario, nginxConfigFile))
	if hasNginx {
		nginxPeer, tlsPaths, nginxErr := prepareNginxPeer(scenario, suffix, network)
		if nginxErr != nil {
			return nil, nginxErr
		}
		nginxTLS = tlsPaths
		peers = append(peers, nginxPeer)
	}

	zeMounts := []interoplab.Mount{mount(filepath.Join(scenario, zeConfigFile), zeMountedConfig)}
	if hasNginx {
		zeMounts = append(zeMounts, mount(nginxTLS.caCert, nginxZeCAMountPath))
	}
	zeArguments := ipv6Sysctls()
	sysctls, sysctlErr := zeSysctlArguments(scenario)
	if sysctlErr != nil {
		return nil, sysctlErr
	}
	zeArguments = append(zeArguments, sysctls...)
	zeCommand := []string{"start", zeMountedConfig}
	// A scenario holding zeLeDaemonFile runs the daemon built with ze_le
	// (LabBinaries), which carries the test seams no shipped build has, such
	// as the read-path panic injection. tini stays PID 1, as the image's own
	// entrypoint has it, so `docker stop` still reaches ze.
	if regularFile(filepath.Join(scenario, zeLeDaemonFile)) {
		if regularFile(filepath.Join(scenario, zeReloadConfigFile)) {
			return nil, errors.New(rendered.Reset().Str("scenario ").Str(filepath.Base(scenario)).
				Str(" holds both ").Str(zeLeDaemonFile).Str(" and ").Str(zeReloadConfigFile).
				Str(": the reload start runs the shipped ze through a shell, so it cannot run the ze_le build. ").
				Str("Fix: remove one of the two files from the scenario directory").String())
		}
		zeArguments = append(zeArguments, dockerEntrypointFlag, "tini")
		zeCommand = append([]string{"--", zeLeDaemonPath}, zeCommand...)
	}
	// A scenario with a network instance needs the same grant: Ze holds the three
	// l3mdev_accept settings at 0 and refuses to start when it cannot
	// (docs/architecture/iface/management.md).
	//
	// A scenario carrying keepalived.conf runs ze as a VRRP router, and VRRP
	// writes sysctls once it knows its interface (applyDataplaneSysctls,
	// internal/plugins/vrrp/dataplane_linux.go): per-device knobs on the
	// virtual-MAC macvlan it creates at run time and on its parent, and the
	// namespace-wide all.rp_filter and icmp_errors_use_inbound_ifaddr. No
	// `--sysctl` at container start can name a device that does not exist
	// yet. Docker blocks the write twice in an unprivileged container: it
	// mounts /proc/sys read-only, and docker-default denies writes under
	// /proc/sys except kernel/ (measured 2026-09-27, the first alone answers
	// "Permission denied"). AppArmor is never lifted (owner decision D-7): ze
	// takes the generic lab grant, which keeps every /proc/sys write outside
	// net/ and every mount denied. The net.* knobs stay confined to the
	// container's own network namespace.
	appArmorProfile := ""
	if zeWritesNetSysctls(scenario, zeConfig) {
		zeArguments = append(zeArguments, interoplab.NetSysctlWriteArguments()...)
		appArmorProfile = interoplab.NetSysctlAppArmorProfileName
	}
	// A scenario carrying ze-reload.conf reloads ze mid-run, so ze must read a
	// config file the checker can REPLACE. The mounted one is not it: every
	// lab mount is read-only, and the file behind it is the checkout's own
	// scenario file. So ze starts from a copy under /run, which lives in the
	// container alone. `exec` leaves ze as PID 1, so `docker kill --signal HUP`
	// still reaches it without tini.
	if path := filepath.Join(scenario, zeReloadConfigFile); regularFile(path) {
		zeMounts = append(zeMounts, mount(path, zeMountedReloadConfig))
		zeArguments = append(zeArguments, dockerEntrypointFlag, "/bin/sh")
		zeCommand = []string{"-c", rendered.Reset().Str("cp ").Str(zeMountedConfig).Byte(' ').Str(zeRunningConfig).
			Str(" && exec ze start ").Str(zeRunningConfig).String()}
		// A scenario that reloads more than once names each further config
		// ze-reload-<step>.conf; each is mounted beside the first under its
		// own name (zeMountedStepReloadConfig), and ze.conf itself stays
		// reachable at zeMountedConfig for a reload back to the start.
		steps, globErr := filepath.Glob(filepath.Join(scenario, zeStepReloadConfigPattern))
		if globErr != nil {
			return nil, globErr
		}
		for _, step := range steps {
			if regularFile(step) {
				zeMounts = append(zeMounts, mount(step, zeMountedStepReloadConfig(filepath.Base(step))))
			}
		}
	}
	zeDaemon, zeDaemonErr := zeDaemonPeer("ze", suffix, zeHostNumber, zeConfig, zeConfigFile, zeMounts, zeArguments, zeCommand, timeout)
	if zeDaemonErr != nil {
		return nil, zeDaemonErr
	}
	if hasNginx {
		zeDaemon.Environment = append(zeDaemon.Environment, interoplab.EnvironmentVariable{Name: "SSL_CERT_FILE", Value: nginxZeCAMountPath})
	}
	// A caller that prepares an unrendered fixture selects no network.
	if network.IPv4.IsValid() {
		zeDaemon.Environment = append(zeDaemon.Environment, interoplab.EnvironmentVariable{Name: labNetworkVariable, Value: network.IPv4.String()})
	}
	zeDaemon.AppArmorProfile = appArmorProfile
	peers = append(peers, zeDaemon)
	// A scenario carrying ze-peer.conf runs a second Ze daemon where no
	// third-party daemon can serve (ospf-multiaf-v4-frr: FRR ospf6d has no
	// IPv4-unicast address family). It starts the way the Ze under test does
	// and takes FRR's host number, which the scenarios' peer router-id names,
	// so a scenario cannot also carry frr.conf.
	if path := filepath.Join(scenario, zePeerConfigFile); regularFile(path) {
		if regularFile(filepath.Join(scenario, frrConfigFile)) {
			return nil, errors.New(rendered.Reset().Str("scenario ").Str(filepath.Base(scenario)).
				Str(" holds both ").Str(zePeerConfigFile).Str(" and ").Str(frrConfigFile).
				Str(": both peers take host 3. Fix: remove one of the two files from the scenario directory").String())
		}
		zePeerConfig, zePeerConfigErr := readZeConfig(path)
		if zePeerConfigErr != nil {
			return nil, zePeerConfigErr
		}
		zePeer, zePeerErr := zeDaemonPeer(peerZePeer, suffix, frrHostNumber, zePeerConfig, zePeerConfigFile,
			[]interoplab.Mount{mount(path, zeMountedConfig)}, ipv6Sysctls(), []string{"start", zeMountedConfig}, timeout)
		if zePeerErr != nil {
			return nil, zePeerErr
		}
		peers = append(peers, zePeer)
	}

	// A relay to a native daemon (FRR, the FRR sink, GoBGP) waits for both
	// native configurations: each daemon drops a connection that arrives
	// before it has configured the relay as its neighbor, and the relay never
	// reconnects. prepareExtendedRelayPeers installs the barriers. A relay to
	// any other daemon keeps its existing startup position.
	var relays [2]extendedRelayPeer
	relayCount := 0
	for _, speaker := range []struct {
		file string
		name string
		host uint8
	}{{speakerArgsFile, peerSpeaker, 10}, {speaker2ArgsFile, peerSpeaker2, 11}} {
		path := filepath.Join(scenario, speaker.file)
		if !regularFile(path) {
			continue
		}
		arguments, readErr := readArguments(scenario, speaker.file)
		if readErr != nil {
			return nil, readErr
		}
		command := []string{
			leTestWord,
			"interop-bgp",
			zeTestCommandSpeaker,
			"--connect",
			rendered.Reset().Str(networkHostAddress(network, 2)).Str(":179").String(),
		}
		command = append(command, arguments...)
		peer := interoplab.PeerConfig{Name: speaker.name, Container: containerName(speaker.name, suffix), Image: "ze", Host: speaker.host,
			Arguments: []string{dockerEntrypointFlag, leBinary}, Command: command}
		isRelay := slices.ContainsFunc(arguments, func(argument string) bool {
			name, _, _ := strings.Cut(argument, "=")
			return name == "--relay-peer"
		})
		nativeRelay := ""
		if isRelay {
			options, parseErr := parseSpeakerOptions(command[3:])
			if parseErr != nil {
				return nil, parseErr
			}
			switch options.relayPeer {
			case networkHostAddress(network, frrHostNumber) + ":179":
				nativeRelay = peerFRR
			case networkHostAddress(network, extendedSinkHost) + ":179":
				nativeRelay = peerFRRSink
			case networkHostAddress(network, gobgpHostNumber) + ":179":
				nativeRelay = peerGoBGP
			}
		}
		if nativeRelay == "" {
			peers = append(peers, peer)
		} else {
			relays[relayCount] = extendedRelayPeer{peer: peer, destination: nativeRelay}
			relayCount++
		}
	}
	for _, frr := range []struct {
		name   string
		config string
		host   uint8
	}{{peerFRR, frrConfigFile, frrHostNumber}, {peerFRRTransit, virtualLinkTransitConfig, 14}, {peerFRRSink, frrSinkConfigFile, extendedSinkHost}} {
		path := filepath.Join(scenario, frr.config)
		if !regularFile(path) {
			continue
		}
		// The shared daemons file names which FRR daemons run and what each one
		// is started with. A scenario needing a bgpd MODULE, `-M bmp` for one
		// that drives ze's BMP receiver, carries its own copy rather than adding
		// the module to every scenario in the suite.
		daemons := filepath.Join(producer, "daemons")
		if scenarioDaemons := filepath.Join(scenario, "daemons"); regularFile(scenarioDaemons) {
			daemons = scenarioDaemons
		}
		image, err := scenarioFRRImage(scenario)
		if err != nil {
			return nil, err
		}
		// FRR's zebra and bgpd put CAP_SYS_ADMIN in their permitted set at start,
		// at frr-10.7.1, the tag of interoplab.FRRImage (the suite's FRR), and at
		// frr-10.3.1, frr-10.4.1 and frr-10.5.3 before it. zebra/main.c
		// and bgpd/bgp_main.c _caps_p name "ZCAP_NET_ADMIN, ZCAP_SYS_ADMIN" at
		// each of those tags, and lib/privs.c zprivs_caps_init exits when
		// cap_set_proc cannot raise it ("privs_init: initial cap_set_proc
		// failed"), which it cannot outside Docker's bounding set. NET_RAW and
		// NET_BIND_SERVICE, which they also ask for, are in Docker's default set.
		peers = append(peers, interoplab.PeerConfig{Name: frr.name, Container: containerName(frr.name, suffix), Image: image, Host: frr.host,
			Mounts:       []interoplab.Mount{mount(path, frrConfigPath), mount(daemons, "/etc/frr/daemons"), mount(filepath.Join(producer, "vtysh.conf"), "/etc/frr/vtysh.conf")},
			Capabilities: []string{capabilityNetAdmin, "SYS_ADMIN"}, Arguments: ipv6Sysctls(), Ready: ready(cmdVtysh, "-c", frrShowVersion)})
	}
	if path := filepath.Join(scenario, "bird.conf"); regularFile(path) {
		// A bird.conf the render wrote a lab IPv6 address into runs a session
		// over IPv6, so the container gets the same IPv6 sysctls FRR runs
		// with. The answer is the render's own record, so it holds on every
		// lab subnet: the rendered file names the lab's prefix, never the
		// base one. One that received none keeps the arguments every
		// IPv4-only BIRD scenario ran with.
		var arguments []string
		if rendering.rendersIPv6("bird.conf") {
			arguments = ipv6Sysctls()
		}
		peers = append(peers, interoplab.PeerConfig{Name: peerBIRD, Container: containerName(peerBIRD, suffix), Image: peerBIRD, Host: 4,
			Mounts: []interoplab.Mount{mount(path, "/etc/bird/bird.conf")}, Capabilities: []string{capabilityNetAdmin}, Arguments: arguments, Ready: ready(cmdBirdc, "show status")})
	}
	if path := filepath.Join(scenario, "keepalived.conf"); regularFile(path) {
		peers = append(peers, interoplab.PeerConfig{Name: peerKeepalived, Container: containerName(peerKeepalived, suffix), Image: peerKeepalived, Host: 8,
			Mounts: []interoplab.Mount{mount(path, "/etc/keepalived/keepalived.conf")}, Capabilities: []string{capabilityNetAdmin, capabilityNetRaw, "NET_BROADCAST"}, Arguments: ipv6Sysctls(), Ready: ready("ip", ipObjectLink)})
	}
	// A scenario carrying dnsmasq.conf runs ze as a DHCPv4 client of dnsmasq;
	// dnsmasq-b.conf adds a second server. The image's entrypoint reads
	// /etc/dnsmasq.conf (test/interop/Dockerfile.dnsmasq). dnsmasq 2.90
	// refuses to serve DHCP without NET_ADMIN ("process is missing required
	// capability NET_ADMIN", exit 5, measured 2026-10-18). NET_RAW and
	// NET_BIND_SERVICE, which port 67 also needs, are in Docker's default set.
	for _, server := range []struct {
		name, file string
		host       uint8
	}{{peerDnsmasq, dnsmasqConfigFile, dnsmasqHostNumber}, {peerDnsmasqB, dnsmasqBConfigFile, dnsmasqBHostNumber}} {
		if path := filepath.Join(scenario, server.file); regularFile(path) {
			peers = append(peers, interoplab.PeerConfig{Name: server.name, Container: containerName(server.name, suffix), Image: peerDnsmasq, Host: server.host,
				Mounts: []interoplab.Mount{mount(path, "/etc/dnsmasq.conf")}, Capabilities: []string{capabilityNetAdmin}, Ready: ready("ip", ipObjectLink)})
		}
	}
	// A scenario carrying kea-dhcp6.conf runs ze as a DHCPv6 client of Kea.
	// The image's entrypoint reads /etc/kea/kea-dhcp6.conf
	// (test/interop/Dockerfile.kea). Port 547 needs only NET_BIND_SERVICE,
	// which is in Docker's default set; the sysctls keep IPv6 on eth0. A
	// scenario that also carries kea-dhcp6-moved.conf mounts it beside, for
	// a checker that reconfigures Kea under a running lease.
	if path := filepath.Join(scenario, keaConfigFile); regularFile(path) {
		keaMounts := []interoplab.Mount{mount(path, "/etc/kea/kea-dhcp6.conf")}
		if moved := filepath.Join(scenario, keaMovedConfigFile); regularFile(moved) {
			keaMounts = append(keaMounts, mount(moved, keaMovedConfigTarget))
		}
		peers = append(peers, interoplab.PeerConfig{Name: peerKea, Container: containerName(peerKea, suffix), Image: peerKea, Host: keaHostNumber,
			Mounts: keaMounts, Arguments: ipv6Sysctls(), Ready: ready("ip", ipObjectLink)})
	}
	// A scenario carrying knot.conf tests ze's LAN DNS resolver: Knot DNS
	// serves the lab zone (knotZoneFile) and dnsclient, the same image
	// running only sleep, is the LAN host whose kdig and dhcpcd the checker
	// drives (test/interop/Dockerfile.knot). dhcpcd needs NET_ADMIN to
	// install its lease; NET_RAW, for its raw DHCP socket, is in Docker's
	// default set. dhcpcd's Linux if_init writes
	// net.ipv4.conf.<if>.promote_secondaries unless it already reads 1, and
	// /proc/sys is read-only in the container ("if_init_os: Read-only file
	// system"), so the default the new eth0 inherits is set to 1 at start.
	// One that also carries unbound.conf puts Unbound between
	// ze and Knot (test/interop/Dockerfile.unbound). Readiness is the
	// container's link; each checker waits for its first answer.
	if path := filepath.Join(scenario, knotConfigFile); regularFile(path) {
		peers = append(peers,
			interoplab.PeerConfig{Name: peerKnot, Container: containerName(peerKnot, suffix), Image: peerKnot, Host: knotHostNumber,
				Mounts: []interoplab.Mount{mount(path, "/etc/knot/knot.conf"), mount(filepath.Join(scenario, knotZoneFile), "/etc/knot/"+knotZoneFile)}, Ready: ready("ip", ipObjectLink)},
			interoplab.PeerConfig{Name: peerDNSClient, Container: containerName(peerDNSClient, suffix), Image: peerKnot, Host: dnsClientHostNumber,
				Capabilities: []string{capabilityNetAdmin}, Arguments: []string{dockerSysctlFlag, "net.ipv4.conf.default.promote_secondaries=1"},
				Command: []string{cmdSleep, "infinity"}, Ready: ready("ip", ipObjectLink)})
	}
	if path := filepath.Join(scenario, unboundConfigFile); regularFile(path) {
		peers = append(peers, interoplab.PeerConfig{Name: peerUnbound, Container: containerName(peerUnbound, suffix), Image: peerUnbound, Host: unboundHostNumber,
			Mounts: []interoplab.Mount{mount(path, "/etc/unbound/unbound.conf")}, Ready: ready("ip", ipObjectLink)})
	}
	if path := filepath.Join(scenario, "gobgp.toml"); regularFile(path) {
		peers = append(peers, interoplab.PeerConfig{Name: peerGoBGP, Container: containerName(peerGoBGP, suffix), Image: peerGoBGP, Host: gobgpHostNumber,
			Mounts: []interoplab.Mount{mount(path, "/etc/gobgp/gobgp.toml")}, Capabilities: []string{capabilityNetAdmin}})
	}
	freeRtr, freeRtrErr := freeRtrPeers(scenario, suffix)
	if freeRtrErr != nil {
		return nil, freeRtrErr
	}
	peers = append(peers, freeRtr...)
	peers = append(peers, teraplanePeers(scenario, suffix)...)
	if relayCount > 0 {
		// MUST install native configuration barriers before appending the relays.
		var err error
		peers, err = prepareExtendedRelayPeers(peers, relays[:relayCount], network)
		if err != nil {
			return nil, err
		}
	}
	return prepareVirtualLinkPeers(peers, scenario)
}

func ipv6Sysctls() []string {
	return []string{dockerSysctlFlag, "net.ipv6.conf.all.disable_ipv6=0", dockerSysctlFlag, "net.ipv6.conf.default.disable_ipv6=0"}
}

func regularFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

func readArguments(directory, name string) ([]string, error) {
	root, err := os.OpenRoot(directory)
	if err != nil {
		return nil, err
	}
	data, readErr := root.ReadFile(name)
	closeErr := root.Close()
	if errors.Is(readErr, os.ErrNotExist) {
		return nil, closeErr
	}
	if readErr != nil {
		return nil, errors.Join(readErr, closeErr)
	}
	return strings.Fields(string(data)), closeErr
}

// frrImageFile names the FRR release a scenario needs when the suite's image
// cannot answer it, such as a capability the suite's FRR does not speak. It
// holds one image reference.
const frrImageFile = "frr-image"

// scenarioFRRImage returns the logical image name the FRR containers of
// scenario start from: the suite's FRR, or the release the scenario's
// frrImageFile pins, which suiteFor pulls under frrImageName.
func scenarioFRRImage(scenario string) (string, error) {
	reference, err := scenarioFRRReference(scenario)
	if err != nil {
		return "", err
	}
	if reference == "" {
		return peerFRR, nil
	}
	return frrImageName(reference), nil
}

// scenarioFRRReference reads the image reference a scenario's frrImageFile
// pins. A scenario without the file answers "", which is the suite's image; a
// file holding anything but one reference is an error, never the suite image.
func scenarioFRRReference(scenario string) (string, error) {
	fields, err := readArguments(scenario, frrImageFile)
	if err != nil {
		return "", err
	}
	if len(fields) == 0 {
		if regularFile(filepath.Join(scenario, frrImageFile)) {
			return "", fmt.Errorf("%s in %s names no image", frrImageFile, filepath.Base(scenario))
		}
		return "", nil
	}
	if len(fields) != 1 {
		return "", fmt.Errorf("%s in %s names %d images, expected one", frrImageFile, filepath.Base(scenario), len(fields))
	}
	return fields[0], nil
}

// frrImageName is the logical image name of a pinned FRR reference, distinct
// from peerFRR so the suite's FRR_IMAGE override never replaces a pin.
func frrImageName(reference string) string {
	var name textbuf.Buffer
	return name.Str(peerFRR).Byte('@').Str(reference).String()
}

// zeDaemonPeer is a Ze daemon container: the ze image, NET_ADMIN for the
// routes and sockets it programs, the session timeout the scenario allows,
// and the readiness zeReadyProbe derives from zeConfig, the parsed config the
// daemon starts from (configName, the file it was read from, names it in an
// error): a listener on each port Ze answers a peer it never dials. The Ze under test and a scenario's second Ze (peerZePeer) both
// start through it.
func zeDaemonPeer(name, suffix string, host uint8, zeConfig *config.Tree, configName string, mounts []interoplab.Mount, arguments, command []string, timeout time.Duration) (interoplab.PeerConfig, error) {
	listenPorts, err := zePassiveListenPorts(zeConfig, configName)
	if err != nil {
		return interoplab.PeerConfig{}, err
	}
	return interoplab.PeerConfig{Name: name, Container: containerName(name, suffix), Image: "ze", Host: host,
		Mounts: mounts, Capabilities: []string{capabilityNetAdmin}, Arguments: arguments,
		Environment: []interoplab.EnvironmentVariable{{Name: "SESSION_TIMEOUT", Value: strconv.Itoa(int(timeout / time.Second))}},
		Command:     command, Ready: zeReadyProbe(listenPorts)}, nil
}

func containerName(role, suffix string) string {
	var name textbuf.Buffer
	return name.Str("ze-iop-").Str(role).Byte('-').Str(suffix).String()
}

func networkHostAddress(network interoplab.Network, host uint8) string {
	octets := network.IPv4.Addr().As4()
	octets[3] = host
	return netip.AddrFrom4(octets).String()
}

// networkHostAddress6 is the IPv6 sibling: host N on the selected /64, which
// is the address Docker gives the container at Host N (addressAtHost).
func networkHostAddress6(network interoplab.Network, host uint8) string {
	octets := network.IPv6.Masked().Addr().As16()
	octets[15] = host
	return netip.AddrFrom16(octets).String()
}

// zeHostNumber and frrHostNumber are the last byte of the Ze and FRR
// containers' lab addresses, and of the link-local each one owns.
// gobgpHostNumber is the last byte of the GoBGP container's lab address.
const (
	zeHostNumber    = labconfig.ZeHost
	frrHostNumber   = labconfig.FRRHost
	gobgpHostNumber = uint8(5)
)

// linkLocalOwner is the container a link-local placeholder names: its peer
// and its host number. The start its image runs is read from the image by
// the core's start wrapper (interoplab.ImageStart), never kept here.
type linkLocalOwner struct {
	placeholder string
	peer        string
	host        uint8
}

// zeLinkLocalOwner, frrLinkLocalOwner and frrSinkLinkLocalOwner name each
// owner's index, so a table indexed by owner (ownerPrestarts) is written by
// name, never by position. They are the indexes the
// placeholder grammar declares (labconfig.LinkLocals).
const (
	zeLinkLocalOwner      = labconfig.ZeLinkLocal
	frrLinkLocalOwner     = labconfig.FRRLinkLocal
	frrSinkLinkLocalOwner = labconfig.FRRSinkLinkLocal
)

// linkLocalOwners is every link-local placeholder and its owner.
var linkLocalOwners = [len(labconfig.LinkLocals)]linkLocalOwner{
	zeLinkLocalOwner: {placeholder: labconfig.LinkLocals[zeLinkLocalOwner].Placeholder, peer: "ze",
		host: labconfig.LinkLocals[zeLinkLocalOwner].Host},
	frrLinkLocalOwner: {placeholder: labconfig.LinkLocals[frrLinkLocalOwner].Placeholder, peer: peerFRR,
		host: labconfig.LinkLocals[frrLinkLocalOwner].Host},
	frrSinkLinkLocalOwner: {placeholder: labconfig.LinkLocals[frrSinkLinkLocalOwner].Placeholder, peer: peerFRRSink,
		host: labconfig.LinkLocals[frrSinkLinkLocalOwner].Host},
}

// renderedLinkLocals records, by index into linkLocalOwners, which
// placeholders a scenario's files carried.
type renderedLinkLocals = labconfig.RenderedLinkLocals

// ownerPrestarts holds, by index into linkLocalOwners, the shell one scenario
// runs in each owner's container before its daemon starts, empty for an owner
// that runs none. It joins the owner's PeerConfig.Prestart after the eth0
// link-local assignment, so the core's start wrapper runs it after the links
// and before the exec of the daemon, with errexit on. It is what a scenario needs in place before
// the first packet goes there (a second link, an nft table). It is Go, not a
// scenario file, because the interop tree carries no interpreted helper
// (TestInteropTreeUsesOnlyCompiledHelpers), and it may carry the link-local
// placeholders, which render as they do in the scenario's files.
type ownerPrestarts [len(linkLocalOwners)]string

// scenarioPrestarts holds the prestarts of each scenario that has some, by
// scenario name. A scenario's register file adds its entry, so prepare.go
// names no scenario.
var scenarioPrestarts = map[string]ownerPrestarts{}

// linkDeclarations holds the links of each scenario that has some, by
// scenario name, in the core's declaration (interoplab.Link). A scenario's
// register file adds its entry, so prepare.go names no scenario, and the plan
// hands it to the core, which builds the links in each member's start
// wrapper. A scenario with no entry runs every daemon on eth0 alone.
var linkDeclarations = map[string][]interoplab.Link{}

// hostAddress is one extra IPv4 address a peer's eth0 carries before its
// daemon starts: host number host on the run's selected lab subnet.
type hostAddress struct {
	peer string
	host uint8
}

// scenarioHostAddresses holds, by scenario name, the extra lab addresses each
// scenario puts on its peers' eth0 before their daemons start, such as an LDP
// transport address the daemon dials from as soon as it hears a Hello. An
// address a checker adds once the containers run races the daemon's first
// use of it. A scenario's register file adds its entry, so prepare.go names
// no scenario.
var scenarioHostAddresses = map[string][]hostAddress{}

// addHostAddresses puts each declared address at the head of its peer's
// Prestart, rendered on network's IPv4 subnet the way networkHostAddress
// renders the address a checker reads, so the daemon's first interface
// snapshot holds it. It refuses a declaration that names a peer the scenario
// does not start, or a run with no IPv4 network to render it on.
func addHostAddresses(peers []interoplab.PeerConfig, scenario string, addresses []hostAddress, network interoplab.Network) ([]interoplab.PeerConfig, error) {
	if len(addresses) == 0 {
		return peers, nil
	}
	if !network.IPv4.IsValid() {
		return peers, errors.New(scenario + " declares lab host addresses, and the run selected no IPv4 network to put them on")
	}
	for _, address := range addresses {
		index := slices.IndexFunc(peers, func(peer interoplab.PeerConfig) bool { return peer.Name == address.peer })
		if index < 0 {
			return peers, errors.New(scenario + " declares a lab host address for peer " + address.peer + ", which the scenario does not start")
		}
		var command textbuf.Buffer
		command.Str("ip ").Str(ipObjectAddress).Byte(' ').Str(ipActionAdd).Byte(' ').
			Str(networkHostAddress(network, address.host)).Str("/32 ").Str(ipOptionDevice).Byte(' ').
			Str(containerInterface).Byte('\n')
		peers[index].Prestart = command.String() + peers[index].Prestart
	}
	return peers, nil
}

// renderPrestarts renders a scenario's prestarts for network. A prestart runs
// inside the wrapper that assigns its container's link-local, so one for an
// owner whose placeholder no scenario file carries would never run: it is
// refused rather than ignored.
func renderPrestarts(scenario string, prestarts ownerPrestarts, linkLocals renderedLinkLocals, network interoplab.Network) (ownerPrestarts, error) {
	var rendered ownerPrestarts
	for owner := range linkLocalOwners {
		if prestarts[owner] == "" {
			continue
		}
		if !linkLocals[owner] {
			return rendered, errors.New(scenario + "'s prestart for " + linkLocalOwners[owner].peer +
				" runs only once its link-local is assigned, and no file of the scenario carries " +
				linkLocalOwners[owner].placeholder + "; use the placeholder where the scenario needs that address, or remove the prestart")
		}
		text, _, err := labconfig.RenderLinkLocals(prestarts[owner], network.IPv6)
		if err != nil {
			return rendered, fmt.Errorf("%s's prestart for %s: %w", scenario, linkLocalOwners[owner].peer, err)
		}
		rendered[owner] = text
	}
	return rendered, nil
}

// linkLocalPrestart is the Prestart that assigns a link-local owner's address
// to eth0 before its daemon starts, then runs the owner's scenario prestart.
func linkLocalPrestart(address netip.Addr, prestart string) string {
	var script textbuf.Buffer
	script.Str("ip -6 address add ").Addr(address).Str("/64 dev eth0 nodad\n")
	if prestart != "" {
		script.Str(strings.TrimRight(prestart, "\n")).Byte('\n')
	}
	return script.String()
}
