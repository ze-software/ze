// Design: docs/architecture/testing/interop.md -- what one VPP feature proof is
// Overview: vppiface.go -- the run that drives this table
//
// vppifacescenarios.go contains the DATA for the shared-VPP interface features
// and the standalone veth/AF_PACKET interface features. Each shared row defines
// the ze configuration, the vppctl query that checks whether VPP created the
// object and the words that a reader gets back.
//
// This is a table because only the data differs between the initial-state features. Each
// scenario writes a configuration, starts ze on it, polls one VPP query and
// matches a needle. A row that sets prove runs that function instead, which
// reloads one running daemon several times.
//
// LCP must stay off in the first four configurations. When it is enabled, ze
// creates an lcp_itf_pair for every loopback. This fails the whole apply on a
// VPP build without linux_cp_plugin.so. This is an honest exact-or-reject at the
// binapi layer. Only the LCP and deletion scenarios turn it on, and only after
// their plugin probe has passed.

package testdeployment

import (
	"github.com/ze-software/ze/internal/core/textbuf"
)

// VPPStartupConfig is what VPP itself is started with. Every plugin VPP loads
// by default is present, wireguard and urpf among them. dpdk is disabled because
// it claims physical devices, and the container has none. The two Linux control
// plane plugins declare themselves off by default, so they are absent here.
const VPPStartupConfig = vppStartupBase + `plugins {
  plugin dpdk_plugin.so { disable }
}
`

// vppIfaceStartupConfig adds the Linux control plane, with the two settings Ze
// writes for the VPP it starts (internal/component/vpp/startupconf.go). It names
// no default netns, so the TAPs land in VPP's own namespace.
const vppIfaceStartupConfig = vppStartupBase + `plugins {
  plugin dpdk_plugin.so { disable }
  plugin linux_cp_plugin.so { enable }
  plugin linux_nl_plugin.so { enable }
}

linux-cp {
  lcp-sync
  lcp-auto-subint
}
`

const vppStartupBase = `unix {
  nodaemon
  cli-listen /run/vpp/cli.sock
  log /run/vpp/vpp.log
}

api-segment {
  prefix vpp
}

socksvr {
  socket-name /run/vpp/api.sock
}

statseg {
  socket-name /run/vpp/stats.sock
}

`

// The two ends of the GRE tunnel the first scenario asks for. They are stated
// here rather than left inside a configuration blob because the probe looks for
// them in VPP's own answer.
const (
	GRELocal  = "10.10.10.1"
	GRERemote = "10.10.10.2"
)

// The ze VPP block, with LCP off and with it on. The external constants talk to
// an already-running /run/vpp daemon; the managed constants supervise Ze's own
// bundled VPP inside the container using container-safe memory/plugin defaults.
const (
	vppBase = `vpp {
    enabled true;
    api-socket /run/vpp/api.sock;
    stats { socket-path /run/vpp/stats.sock; }
    lcp { enabled false; }
    plugins { wireguard true; }
}
`
	vppBaseLCP = `vpp {
    enabled true;
    api-socket /run/vpp/api.sock;
    stats { socket-path /run/vpp/stats.sock; }
    lcp { enabled true; }
    plugins { wireguard true; }
}
`
	vppManagedBase = `vpp {
    enabled true;
    api-socket /run/ze-vpp/api.sock;
    stats { segment-size 16M; socket-path /run/ze-vpp/stats.sock; }
    lcp { enabled false; }
    cpu { poll-sleep 1ms; }
    memory { main-heap 64M; buffers 1024; hugepage-size default; }
    plugins { dpdk false; wireguard true; }
}
`
	vppManagedBaseLCP = `vpp {
    enabled true;
    api-socket /run/ze-vpp/api.sock;
    stats { segment-size 16M; socket-path /run/ze-vpp/stats.sock; }
    lcp { enabled true; }
    cpu { poll-sleep 1ms; }
    memory { main-heap 64M; buffers 1024; hugepage-size default; }
    plugins { dpdk false; wireguard true; }
}
`
)

// vppManagedBlock renders a managed VPP configuration block for container labs.
func vppManagedBlock(startupCLI string, lcp, afPacket, largeMem bool) string {
	var tb textbuf.Buffer
	tb.Str("vpp {\n    enabled true;\n").
		Str("    api-socket ").Str(vppManagedAPISock).Str(";\n").
		Str("    stats { segment-size 16M; socket-path ").Str(vppManagedStatsSock).Str("; }\n")
	if lcp {
		tb.Str("    lcp { enabled true; }\n")
	} else {
		tb.Str("    lcp { enabled false; }\n")
	}
	tb.Str("    cpu { poll-sleep 1ms; }\n")
	if largeMem {
		tb.Str("    memory { main-heap 128M; buffers 8192; hugepage-size default; }\n")
	} else {
		tb.Str("    memory { main-heap 64M; buffers 1024; hugepage-size default; }\n")
	}
	tb.Str("    plugins { dpdk false;")
	if afPacket {
		tb.Str(" af-packet true;")
	}
	tb.Str(" }\n")
	if startupCLI != "" {
		tb.Str("    startup-cli-file ").Str(startupCLI).Str(";\n")
	}
	return tb.Str("}\n").String()
}

// The interface block each scenario adds under the VPP block above.
const (
	greBlock = `interface {
    backend vpp;
    tunnel gre0 {
        encapsulation {
            gre {
                local { ip 10.10.10.1; }
                remote { ip 10.10.10.2; }
            }
        }
    }
}
`
	mirrorBlock = `interface {
    backend vpp;
    dummy mdst0 { }
    dummy msrc0 {
        unit default { mirror { ingress mdst0; } }
    }
}
`
	// The private key is a valid 32-byte base64 Curve25519 value and protects
	// nothing: the container is torn down at the end of the run.
	wireguardBlock = `interface {
    backend vpp;
    wireguard wg0 {
        listen-port 51820;
        source-address 10.96.1.1;
        private-key "aHZkc2ZqaHZra2hkZnZoamtkc2Zoa2RoaGRma2poZmg=";
    }
}
`
	// The address puts a connected route on the interface, so the check has a
	// FIB to judge against; strict is the mode the probe looks for by name.
	urpfBlock = `interface {
    backend vpp;
    dummy urpf0 {
        unit default {
            ipv4 {
                address [ 10.98.0.1/24 ];
                rpf-check strict;
            }
        }
    }
}
`
	lcpBlock = `interface {
    backend vpp;
    dummy loop0 {
        unit default { ipv4 { address [ 10.99.0.1/32 ]; } }
    }
}
`
)

// joined answers one string built from parts. It uses textbuf instead of `+`.
// ai/rules/performance.md bans string construction by concatenation. Every
// sentence and configuration in this file names a constant that must have one
// spelling.
func joined(parts ...string) string {
	var tb textbuf.Buffer
	for _, part := range parts {
		tb.Str(part)
	}
	return tb.String()
}

// vppScenario is one interface feature, proven end to end.
//
// probe is the query polled until ScenarioWait. If the first query never
// matches, fallback is a second query that the run asks once. This supports a
// feature whose object VPP names differently between releases. A scenario with
// no fallback leaves it empty.
//
// prove, when set, replaces the single query with a proof of several stages.
type vppScenario struct {
	feature         string
	file            string
	config          string
	needsPlugins    []string
	skipDetail      string
	probe           string
	needles         []string
	fallback        string
	fallbackNeedles []string
	provenDetail    string
	missingDetail   string
	legacyExternal  bool
	prove           func(v *vppIface, container string, one *vppScenario) (ScenarioResult, error)
}

// standaloneScenario is an interface feature proof that runs in its own
// isolated VPP + peer-container veth/AF_PACKET lab (vppifacestandalone.go).
type standaloneScenario struct {
	feature  string
	linuxCP  bool
	writable bool
	proven   string
	missing  string
	prove    func(*standaloneLab) error
}

// standaloneScenarios holds the standalone veth/AF_PACKET interface proofs in
// the order they run.
var standaloneScenarios = []standaloneScenario{
	{
		feature: "vlan-qos-reload",
		proven:  "real VPP rewrote 802.1Q PCP 5 -> 3 on the wire after a reload attached QoS maps (matching a directly created control VLAN), and returned PCP 0 with empty VPP QoS tables after map removal",
		missing: "VLAN QoS wire PCP rewrite or removal across reloads was not observed on real VPP",
		prove:   (*standaloneLab).proveVLANQoSReload,
	},
	{
		feature:  "mpls-tap-reuse",
		linuxCP:  true,
		writable: true,
		proven:   "real VPP forwarded Linux-originated 0x8847 frames from keep0's LCP TAP across commits touching gone0, and forwarded incoming 0x8847 frames on a new AF_PACKET interface reusing gone0's freed TAP sw_if_index",
		missing:  "MPLS forwarding across LCP TAP preservation or deleted TAP index reuse was not observed on real VPP",
		prove:    (*standaloneLab).proveMPLSTAPReuse,
	},
	{
		feature:  "rsvpte-transit-swap",
		linuxCP:  true,
		writable: true,
		proven:   "real VPP signaled RFC 3209 transit PATH/RESV/PathTear over LCP TAPs, installed L_in:eos and L_in:neos swap routes (-> 5000 via 10.91.2.2) in VPP MPLS table 0 and ze show mpls forwarding, forwarded EOS=1 (TTL 64->63) and EOS=0 two-label 0x8847 frames, dropped unprogrammed labels, and removed both VPP entries on PathTear",
		missing:  "RSVP-TE transit swap signaling, 0x8847 forwarding, or PathTear withdrawal was not observed on real VPP",
		prove:    (*standaloneLab).proveRSVPTESwap,
	},
}

// vppScenarios is the shared-VPP table in the order that the run performs it.
// After the uRPF row the order is the Python's, and it matters. The scenarios
// share one VPP daemon. A feature that the run was unable to program leaves
// that daemon in a state that the next scenario would use for its verdict.
var vppScenarios = []vppScenario{
	{
		// First, on a VPP that holds no loopback yet, so the dummy ze creates
		// is VPP's loop0 and the probe can name it. The feature arc listing is
		// VPP's own record that the check is on the interface's receive path.
		feature:      "ipv4-urpf",
		file:         "urpf.conf",
		config:       joined(vppManagedBase, urpfBlock),
		needsPlugins: []string{URPFPlugin},
		skipDetail: joined(URPFPlugin, " not loaded in this image; ze refuses an ipv4 rpf-check at apply",
			" naming the plugin (unit-tested). Image limit recorded."),
		probe:         "show interface features loop0",
		needles:       []string{"ip4-rx-urpf-strict"},
		provenDetail:  "real VPP enabled strict IPv4 uRPF on the receive path of the dummy ze created",
		missingDetail: "ip4-rx-urpf-strict not observed on the receive path in real VPP",
	},
	{
		feature: "gre-tunnel",
		file:    "tunnel.conf",
		config:  joined(vppManagedBase, greBlock),
		probe:   "show gre tunnel",
		needles: []string{GRERemote, GRELocal},
		// A VPP release that names the object differently still lists the
		// interface, so the generic listing is asked once before the scenario
		// is called failed.
		fallback:        "show interface",
		fallbackNeedles: []string{"gre"},
		provenDetail:    joined("real VPP created a GRE tunnel ", GRELocal, " -> ", GRERemote),
		missingDetail:   "GRE tunnel not observed on real VPP",
	},
	{
		feature: "span-mirror",
		file:    "mirror.conf",
		config:  joined(vppManagedBase, mirrorBlock),
		probe:   "show interface span",
		// A configured SPAN entry names the source interface and a direction;
		// an empty table has neither.
		needles:       []string{"rx", "both"},
		provenDetail:  "real VPP programmed a SPAN mirror (msrc0 rx -> mdst0)",
		missingDetail: "SPAN mirror not observed on real VPP",
	},
	{
		feature:      "wireguard",
		file:         "wg.conf",
		config:       joined(vppManagedBase, wireguardBlock),
		needsPlugins: []string{WireguardPlugin},
		skipDetail: joined(WireguardPlugin, " not loaded in this image; ze rejects at apply",
			" and doctor-vpp-wireguard flags it (unit-tested). Image limit recorded."),
		probe:         "show wireguard interface",
		needles:       []string{"51820", "wg"},
		provenDetail:  "real VPP created a wireguard interface (listen-port 51820)",
		missingDetail: "wireguard interface not observed on real VPP",
	},
	{
		feature:      "lcp-pair",
		file:         "lcp.conf",
		config:       joined(vppManagedBaseLCP, lcpBlock),
		needsPlugins: []string{LinuxCPPlugin, LinuxNLPlugin},
		skipDetail: joined(LinuxCPPlugin, " / ", LinuxNLPlugin, " not loaded in this image;",
			" LCP pair creation is unit-tested and doctor-vpp-lcp-netns covers the",
			" netns constraint. Image limit recorded."),
		probe:         "show lcp",
		needles:       []string{lcpLoopbackHostName, "tap"},
		provenDetail:  "real VPP created an LCP pair shadowing loop0 with its derived locally-administered unicast MAC on both the VPP loopback and Linux TAP",
		missingDetail: "LCP pair not observed on real VPP",
		prove:         (*vppIface).proveLCPPair,
	},
	{
		feature:      "interface-delete",
		file:         "delete.conf",
		config:       deleteStageInitial(),
		needsPlugins: []string{LinuxCPPlugin, LinuxNLPlugin, URPFPlugin},
		skipDetail: joined(LinuxCPPlugin, " / ", LinuxNLPlugin, " / ", URPFPlugin,
			" not loaded in this image; the deletion order is unit-tested. Image limit recorded."),
		probe:         "show lcp",
		needles:       []string{"gone0"},
		provenDetail:  "real VPP deleted v200 keeping gone0 (with 10.97.1.1/24) and v201 intact, then deleted gone0 with v201 and both LCP pairs, and the next interface on the released index checks sources and accepts labeled frames",
		missingDetail: "real VPP did not reach the state a deleted interface owes",
		prove:         (*vppIface).proveInterfaceDelete,
	},
	{
		feature:        "ze-restart",
		file:           "restart.conf",
		config:         restartConfig(restartKeptBlock, restartGoneBlock),
		needsPlugins:   []string{WireguardPlugin},
		legacyExternal: true,
		skipDetail: joined(WireguardPlugin, " not loaded in this image; what Ze keeps after a restart is",
			" unit-tested. Image limit recorded."),
		probe:         "show interface",
		needles:       []string{"wg"},
		provenDetail:  "a Ze started again beside a running real VPP kept its dummy, VLAN and tunnels under their indexes, and deleted the GRE, IPIP and VXLAN tunnels and the WireGuard interface that its configuration dropped",
		missingDetail: "a Ze started again beside a running real VPP did not recognize the interfaces it had made",
		prove:         (*vppIface).proveZeRestart,
	},
}

// VPPSharedInterfaceFeatures names the shared-VPP interface features in the
// order they run. Callers whose Docker stub simulates only the shared VPP
// container derive their feature list from here.
func VPPSharedInterfaceFeatures() []string {
	features := make([]string, 0, len(vppScenarios))
	for i := range vppScenarios {
		features = append(features, vppScenarios[i].feature)
	}
	return features
}

// VPPInterfaceFeatures names the interface features the proof runs, in the
// order it runs them (shared-VPP scenarios followed by standalone veth/AF_PACKET
// interface scenarios). A reader that judges a proof report derives its
// expected scenario set from here, so a new row in either table needs no second
// edit.
func VPPInterfaceFeatures() []string {
	features := make([]string, 0, len(vppScenarios)+len(standaloneScenarios))
	for i := range vppScenarios {
		features = append(features, vppScenarios[i].feature)
	}
	for i := range standaloneScenarios {
		features = append(features, standaloneScenarios[i].feature)
	}
	return features
}
