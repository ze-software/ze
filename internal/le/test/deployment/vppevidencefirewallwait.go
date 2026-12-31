// Design: docs/architecture/testing/interop.md -- real VPP firewall link-hold end-to-end proof
// Overview: vppevidence.go -- the shared container and ordered scenario dispatch
// Detail: vppevidencefirewallwait_advanced.go -- tunnels, external VPP, BGP, OSPF, and PPPoE checks
// Related: vppevidencefirewallwait_probe_integration_linux_test.go -- Linux continuous sender/receiver/BGP/WG probe
// Related: vppevidencefirewallwait_pppoe_rate_probe_integration_linux_test.go -- Linux PPPoE and rate-limit probe
//
// firewall-links-wait proves the non-PPPoE rows of "Proof on a real VPP" from
// spec-firewall-vpp-apply-before-connect against a real VPP v26.06 daemon:
// control, boot (+ SNAT), AC-2 enable/add firewall, AC-3 third link (+ SNAT),
// AC-4 concurrent FlowSpec churn, AC-5 VPP SIGKILL, AC-18 tunnels (IPIP, GRE,
// WireGuard), AC-9 managed VPP commits (same PID on remove limit-rate, clean
// restart on remove firewall), A-5 IPv4+IPv6 BGP on a newly added link, and
// AC-20 OSPF refusal.
// Row 10 (AC-15/R-7 PPPoE, 1 and 100 concurrent subscribers) runs in the
// opt-in firewall-links-wait-pppoe scenario.
package testdeployment

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/le/interoplab"
)

// Shared probe constants and JSON payloads used by both the host-side runner
// and the Linux integration probe binary.
const (
	vppFirewallWaitMemlockBytes uint64 = 512 << 20
	vppFirewallWaitProbeTest           = "^TestVPPFirewallWaitProbe$"

	fwWaitProbeModeSender       = "sender"
	fwWaitProbeModeReceiver     = "receiver"
	fwWaitProbeModeWGSetup      = "wg-setup"
	fwWaitProbeModeBGPFlowSpec  = "bgp-flowspec"
	fwWaitProbeModeBGPDualStack = "bgp-dualstack"
	fwWaitProbeModePPPoEClient  = "pppoe-client"
	fwWaitProbeModeRateSender   = "rate-sender"
	fwWaitProbeModeRateReceiver = "rate-receiver"

	fwWaitSenderReady    = "FWWAIT-SENDER-READY"
	fwWaitReceiverReady  = "FWWAIT-RECV-READY"
	fwWaitBGPReady       = "FWWAIT-BGP-READY"
	fwWaitWGReady        = "FWWAIT-WG-READY"
	fwWaitRateRecvReady  = "FWWAIT-RATE-RECV-READY"
	fwWaitRateStatsPref  = "FWWAIT-RATE-STATS:"
	fwWaitPPPoEResultPre = "FWWAIT-PPPOE-RESULT:"
	fwWaitBGPChurnGap    = 10 * time.Millisecond

	rateKindFlood      = "flood-denied-and-permit"
	rateKindFragments  = "fragments"
	rateKindVLAN0      = "vlan0"
	rateKindClassifyMs = "classify-miss"
)

const (
	fwWaitConfigFile   = "firewall-links-wait.conf"
	fwWaitPortsCLIPath = "/run/vpp/fwwait-ports.cli"
	fwWaitStepDir      = "/run/ze/firewall-links-wait-steps"
	fwWaitStatsFile    = fwWaitStepDir + "/recv-stats.json"
	fwWaitSSHAddrFile  = zeRunDir + "/" + fwWaitConfigFile + "/ssh.addr"

	fwWaitNSIn       = "fw-in"
	fwWaitNSIn3      = "fw-in3"
	fwWaitNSOut      = "fw-out"
	fwWaitNSPPPoE    = "fw-pppoe"
	fwWaitIPVia      = "via"
	fwWaitIPNeigh    = "neigh"
	fwWaitIPDel      = "del"
	fwWaitIPVeth     = "veth"
	fwWaitIPNud      = "nud"
	fwWaitIPPerm     = "permanent"
	fwWaitIPLocal    = "local"
	fwWaitIPRemote   = "remote"
	fwWaitIPTTL      = "ttl"
	fwWaitIPIPFarDev = "ipip-far"
	fwWaitGREFarDev  = "gre-far"
	fwWaitEncapWG    = "wireguard"

	fwWaitVethIn    = "veth-fwin"
	fwWaitPeerIn    = "peer-fwin"
	fwWaitVethOut   = "veth-fwout"
	fwWaitPeerOut   = "peer-fwout"
	fwWaitVethIn3   = "veth-fwin3"
	fwWaitPeerIn3   = "peer-fwin3"
	fwWaitVethPPPoE = "veth-fwppp"
	fwWaitPeerPPPoE = "peer-fwppp"

	fwWaitVPPIn    = "host-" + fwWaitVethIn
	fwWaitVPPOut   = "host-" + fwWaitVethOut
	fwWaitVPPIn3   = "host-" + fwWaitVethIn3
	fwWaitVPPPPPoE = "host-" + fwWaitVethPPPoE

	fwWaitMACIn    = "02:fe:00:00:61:01"
	fwWaitMACOut   = "02:fe:00:00:61:02"
	fwWaitMACIn3   = "02:fe:00:00:61:03"
	fwWaitMACPPPoE = "02:fe:00:00:61:04"

	fwWaitInRtrIP    = "10.61.1.1"
	fwWaitInHostIP   = "10.61.1.2"
	fwWaitOutRtrIP   = "10.61.2.1"
	fwWaitOutHostIP  = "10.61.2.2"
	fwWaitOutIn3IP   = "10.61.2.3"
	fwWaitOutIPIPIP  = "10.61.2.21"
	fwWaitOutGREIP   = "10.61.2.22"
	fwWaitOutWGIP    = "10.61.2.23"
	fwWaitOutVLANIP  = "10.61.2.24"
	fwWaitIn3RtrIP   = "10.61.3.1"
	fwWaitIn3HostIP  = "10.61.3.2"
	fwWaitIn3RtrIP6  = "2001:db8:61:3::1"
	fwWaitIn3HostIP6 = "2001:db8:61:3::2"
	fwWaitVLANRtrIP  = "10.61.100.1"
	fwWaitVLANHostIP = "10.61.100.2"
	fwWaitIPIPRtrIP  = "10.61.81.1"
	fwWaitIPIPHostIP = "10.61.81.2"
	fwWaitGRERtrIP   = "10.61.82.1"
	fwWaitGREHostIP  = "10.61.82.2"
	fwWaitWGRtrIP    = "10.61.83.1"
	fwWaitWGHostIP   = "10.61.83.2"
	fwWaitSNATRange  = "10.61.2.10-10.61.2.11"

	fwWaitIPExec         = "exec"
	fwWaitIPRoute        = "route"
	fwWaitIPReplace      = "replace"
	fwWaitIPLladdr       = "lladdr"
	fwWaitEncapIPIP      = "ipip"
	fwWaitWGFarDev       = "wg-far"
	fwWaitBGPEstablished = "Established"
	fwWaitClearTraceCmd  = "clear trace"
	fwWaitEnvLogIface    = "ZE_LOG_INTERFACE"
	fwWaitEnvSSHHost     = "ZE_SSH_HOST"
	fwWaitEnvSSHPort     = "ZE_SSH_PORT"
	fwWaitEnvSSHUser     = "ZE_SSH_USERNAME"
	fwWaitEnvSSHPass     = "ZE_SSH_PASSWORD"
	fwWaitIn0Name        = "in0"

	fwWaitDeniedPort     = 40001
	fwWaitPermitPort     = 40002
	fwWaitNewDeniedPort  = 40003
	fwWaitFlowSpecPort   = 1179
	fwWaitDualBGPPort    = 179
	fwWaitDenyACLTag     = "ze-hold/deny"
	fwWaitIfaceReloadLog = "interface config reloaded via transaction"
	fwWaitFWReloadLog    = "firewall config reloaded"
	fwWaitPassLog        = "firewall: apply pass completed"
	fwWaitFlowSpecOwner  = "owners=flowspec"
	fwWaitProbeReadyWait = 15 * time.Second
	fwWaitTrafficWait    = 25 * time.Second
	fwWaitFlowSpecTries  = 8

	fwWaitCheckControl     = "control-unprotected"
	fwWaitCheckBoot        = "boot"
	fwWaitCheckBootSNAT    = "boot-and-third-link-snat"
	fwWaitCheckEnableFW    = "commit-enable-and-add-firewall"
	fwWaitCheckThirdLink   = "commit-third-link"
	fwWaitCheckFlowSpec    = "commit-flowspec-churn"
	fwWaitCheckVPPKilled   = "vpp-killed"
	fwWaitCheckTunnels     = "commit-tunnels"
	fwWaitCheckExternalVPP = "external-vpp-commits"
	fwWaitCheckBGP         = "commit-bgp-dualstack"
	fwWaitCheckOSPF        = "ospf-refusal-down"
	fwWaitCheckPPPoE       = "pppoe-subscribers"
)

type fwWaitRecvBucket struct {
	Denied          uint64 `json:"received_denied"`
	Permitted       uint64 `json:"received_permitted"`
	DeniedBytes     uint64 `json:"denied_bytes"`
	PermittedBytes  uint64 `json:"permitted_bytes"`
	FirstPermitNs   int64  `json:"first_permit_unix_ns"`
	FirstDeniedSeq  uint64 `json:"first_denied_seq"`
	LastPermittedSq uint64 `json:"last_permitted_seq"`
}

type fwWaitRecvSnapshot struct {
	ReceivedDenied    uint64                      `json:"received_denied"`
	ReceivedPermitted uint64                      `json:"received_permitted"`
	DeniedBytes       uint64                      `json:"denied_bytes"`
	PermittedBytes    uint64                      `json:"permitted_bytes"`
	BySource          map[string]fwWaitRecvBucket `json:"by_source,omitempty"`
}

type fwWaitPPPoESessionReport struct {
	Index         int    `json:"index"`
	MAC           string `json:"mac"`
	SID           uint16 `json:"sid"`
	IP            string `json:"ip"`
	PPPUpUnixNs   int64  `json:"ppp_up_unix_ns"`
	SentDenied    uint64 `json:"sent_denied"`
	SentPermitted uint64 `json:"sent_permitted"`
}

type fwWaitPPPoEReport struct {
	Requested int                        `json:"requested"`
	Opened    int                        `json:"opened"`
	Sessions  []fwWaitPPPoESessionReport `json:"sessions"`
}

type fwWaitRateStats struct {
	MeasureMs       int64   `json:"measure_ms"`
	DeniedPackets   uint64  `json:"denied_packets"`
	DeniedBytes     uint64  `json:"denied_bytes"`
	LimitedPackets  uint64  `json:"limited_packets"`
	LimitedBytes    uint64  `json:"limited_bytes"`
	LimitedBPS      float64 `json:"limited_bps"`
	FragmentPackets uint64  `json:"fragment_packets"`
	FragmentBytes   uint64  `json:"fragment_bytes"`
	FragmentBPS     float64 `json:"fragment_bps"`
	MissPackets     uint64  `json:"miss_packets"`
	MissBytes       uint64  `json:"miss_bytes"`
	MissBPS         float64 `json:"miss_bps"`
}

type fwWaitProc struct {
	proc *running
	seen *collector
}

type fwWaitTopology struct {
	receiver *fwWaitProc
	senderIn *fwWaitProc
	login    string
	wgRouter bgpKeys
	wgFar    bgpKeys
}

// fwWaitConfigSpec describes one Ze configuration rendered during
// firewall-links-wait.
type fwWaitConfigSpec struct {
	omitVPP        bool
	externalVPP    bool
	startupCLI     string
	withWireguard  bool
	withLCP        bool
	withInOut      bool
	withVLAN100    bool
	withIn3        bool
	useHostNameIn3 bool
	withIn3IPv6    bool
	withTunnels    bool
	withIPIPOnly   bool
	allowIPIP      bool
	wgRouterPriv   string
	wgFarPub       string
	withFirewall   bool
	useOutputHook  bool
	withSNAT       bool
	withLimitRate  bool
	dnatIn3Port    int
	denyNewPort    bool
	permitNewPort  bool
	permitBGP      bool
	withFlowSpec   bool
	flowSpecPort   int
	withDualBGP    bool
	withBGPEmpty   bool
	withOSPFOnIn0  bool
	withPPPoE      bool
	loginBlock     string
}

func u64Text(n uint64) string {
	var tb textbuf.Buffer
	return tb.Uint(n).String()
}

func vppFirewallWaitProbeRel(goarch string) string {
	var tb textbuf.Buffer
	return filepath.Join("tmp", "evidence", "bin", tb.Str("fw-wait-probe-linux-").Str(goarch).String())
}

func (v *VPP) fwWaitProbeBinary() string {
	var tb textbuf.Buffer
	return tb.Str("/src/").Str(filepath.ToSlash(vppFirewallWaitProbeRel(v.Goarch))).String()
}

func (v *VPP) fwWaitProbeArgv(ns string, probeArgs ...string) []string {
	base := make([]string, 0, 4+len(probeArgs))
	base = append(base, v.fwWaitProbeBinary(), "-test.run", vppFirewallWaitProbeTest, "-test.v")
	base = append(base, probeArgs...)
	if ns == "" {
		return base
	}
	return append([]string{"ip", ipNetns, fwWaitIPExec, ns}, base...)
}

func vppFWWaitPortsCLI() string {
	return joined(
		"create host-interface name ", fwWaitVethIn, " hw-addr ", fwWaitMACIn, "\n",
		"create host-interface name ", fwWaitVethOut, " hw-addr ", fwWaitMACOut, "\n",
		"create host-interface name ", fwWaitVethIn3, " hw-addr ", fwWaitMACIn3, "\n",
		"create host-interface name ", fwWaitVethPPPoE, " hw-addr ", fwWaitMACPPPoE, "\n",
	)
}

func vppFWWaitConfig(spec fwWaitConfigSpec) string {
	var tb textbuf.Buffer
	if !spec.omitVPP {
		tb.Str("vpp {\n    enabled true;\n")
		apiSock := vppManagedAPISock
		statsSock := vppManagedStatsSock
		if spec.externalVPP {
			apiSock = "/run/vpp/api.sock"
			statsSock = "/run/vpp/stats.sock"
		} else {
			if spec.startupCLI != "" {
				tb.Str("    startup-cli-file ").Str(spec.startupCLI).Str(";\n")
			}
			memLine := "    memory { main-heap 128M; buffers 8192; hugepage-size default; }\n"
			if spec.dnatIn3Port > 0 {
				memLine = "    memory { main-heap 384M; buffers 4096; hugepage-size default; }\n"
			}
			tb.Str("    cpu { poll-sleep 1ms; }\n").Str(memLine).Str("    recovery { alive-time 60; deadline 120; long-read-time 60; }\n")
		}
		tb.Str("    api-socket ").Str(apiSock).Str(";\n    stats { segment-size 16M; socket-path ").Str(statsSock).Str("; }\n")
		if spec.withLCP {
			tb.Str("    lcp { enabled true; }\n")
		} else {
			tb.Str("    lcp { enabled false; }\n")
		}
		if spec.externalVPP {
			if spec.withWireguard {
				tb.Str("    plugins { wireguard true; }\n")
			}
		} else {
			tb.Str("    plugins { dpdk false; af-packet true;")
			if spec.withWireguard {
				tb.Str(" wireguard true;")
			}
			tb.Str(" }\n")
		}
		tb.Str("}\n\n")
	}

	if spec.withInOut || spec.withIn3 || spec.withTunnels || spec.withIPIPOnly || spec.withPPPoE || spec.withFirewall {
		tb.Str("interface {\n    backend vpp;\n")
		if spec.withInOut {
			tb.Str("    ethernet in0 {\n        os-name ").Str(fwWaitVPPIn).Str(";\n        unit default { ipv4 { address [ ").
				Str(fwWaitInRtrIP).Str("/24 ]; } }\n")
			if spec.withVLAN100 {
				tb.Str("        unit v100 { vlan-id 100; ipv4 { address [ ").Str(fwWaitVLANRtrIP).Str("/24 ]; } }\n")
			}
			tb.Str("    }\n    ethernet out0 {\n        os-name ").Str(fwWaitVPPOut).Str(";\n        unit default { ipv4 { address [ ").
				Str(fwWaitOutRtrIP).Str("/24 ]; } }\n    }\n")
		} else if spec.withPPPoE {
			tb.Str("    ethernet out0 {\n        os-name ").Str(fwWaitVPPOut).Str(";\n        unit default { ipv4 { address [ ").
				Str(fwWaitOutRtrIP).Str("/24 ]; } }\n    }\n")
		}
		if spec.withIn3 {
			in3Name := "in3"
			if spec.useHostNameIn3 {
				in3Name = fwWaitVPPIn3
			}
			tb.Str("    ethernet ").Str(in3Name).Str(" {\n        os-name ").Str(fwWaitVPPIn3).Str(";\n        unit default {\n            ipv4 { address [ ").
				Str(fwWaitIn3RtrIP).Str("/24 ]; }\n")
			if spec.withIn3IPv6 {
				tb.Str("            ipv6 { address [ ").Str(fwWaitIn3RtrIP6).Str("/64 ]; }\n")
			}
			tb.Str("        }\n    }\n")
		}
		if spec.withIPIPOnly || spec.withTunnels {
			tb.Str("    tunnel ipiptun0 {\n        encapsulation { ipip { local { ip ").Str(fwWaitInRtrIP).
				Str("; } remote { ip ").Str(fwWaitInHostIP).Str("; } } }\n        unit default { ipv4 { address [ ").
				Str(fwWaitIPIPRtrIP).Str("/24 ]; } }\n    }\n")
		}
		if spec.withTunnels {
			tb.Str("    tunnel gretun0 {\n        encapsulation { gre { local { ip ").Str(fwWaitInRtrIP).
				Str("; } remote { ip ").Str(fwWaitInHostIP).Str("; } } }\n        unit default { ipv4 { address [ ").
				Str(fwWaitGRERtrIP).Str("/24 ]; } }\n    }\n")
			tb.Str("    wireguard wgtun0 {\n        listen-port 51820;\n        source-address ").Str(fwWaitInRtrIP).
				Str(";\n        private-key ").Quoted(spec.wgRouterPriv).Str(";\n        peer far {\n            public-key ").
				Quoted(spec.wgFarPub).Str(";\n            endpoint { ip ").Str(fwWaitInHostIP).
				Str("; port 51820; }\n            allowed-ips [ 0.0.0.0/0 ];\n        }\n        unit default { ipv4 { address [ ").
				Str(fwWaitWGRtrIP).Str("/24 ]; } }\n    }\n")
		}
		if spec.withPPPoE {
			tb.Str("    ethernet ").Str(fwWaitVPPPPPoE).Str(" { }\n")
		}
		tb.Str("}\n\n")
	}

	if spec.withFirewall {
		tb.Str("firewall {\n    backend vpp;\n    table edge {\n")
		if spec.withSNAT || spec.withLimitRate || spec.dnatIn3Port > 0 {
			tb.Str("        family ip;\n")
		} else {
			tb.Str("        family inet;\n")
		}
		hook := "input"
		prio := "0"
		if spec.useOutputHook {
			hook = "output"
		} else if spec.withSNAT || spec.dnatIn3Port > 0 {
			hook = "prerouting"
			prio = "-101"
		}
		tb.Str("        chain filter-main {\n            type filter;\n            hook ").Str(hook).
			Str(";\n            priority ").Str(prio).Str(";\n            policy drop;\n")
		tb.Str("            term allow-permit {\n                when { ")
		if spec.withLimitRate {
			tb.Str("destination-address 10.61.2.0/24; ")
		}
		tb.Str("protocol udp; destination-port ").
			Int(fwWaitPermitPort).Str("; }\n                then { ")
		if spec.withLimitRate {
			tb.Str("limit-rate { rate 125kbytes/second; } ")
		}
		tb.Str("accept; }\n            }\n")
		if spec.permitNewPort {
			tb.Str("            term allow-new {\n                when { protocol udp; destination-port ").
				Int(fwWaitNewDeniedPort).Str("; }\n                then { accept; }\n            }\n")
		}
		if spec.denyNewPort {
			tb.Str("            term deny-new {\n                when { protocol udp; destination-port ").
				Int(fwWaitNewDeniedPort).Str("; }\n                then { drop; }\n            }\n")
		}
		if spec.permitBGP {
			tb.Str("            term allow-bgp-dst { when { protocol tcp; destination-port 179; } then { accept; } }\n")
			tb.Str("            term allow-bgp-src { when { protocol tcp; source-port 179; } then { accept; } }\n")
			tb.Str("            term allow-icmpv6 { when { protocol icmpv6; } then { accept; } }\n")
		}
		if spec.withTunnels || spec.withIPIPOnly || spec.allowIPIP {
			tb.Str("            term allow-ipip { when { source-address ").Str(fwWaitInHostIP).
				Str("/32; destination-address ").Str(fwWaitInRtrIP).Str("/32; } then { accept; } }\n")
		}
		if spec.withTunnels {
			tb.Str("            term allow-gre { when { protocol gre; } then { accept; } }\n")
			tb.Str("            term allow-wg { when { protocol udp; destination-port 51820; } then { accept; } }\n")
		}
		if spec.withOSPFOnIn0 {
			tb.Str("            term allow-ospf { when { protocol ospf; } then { accept; } }\n")
		}
		tb.Str("            term deny-bad {\n                when { protocol udp; destination-port ").
			Int(fwWaitDeniedPort).Str("; }\n                then { drop; }\n            }\n")
		tb.Str("        }\n")
		if spec.withSNAT {
			tb.Str("        chain srcnat {\n            type nat;\n            hook postrouting;\n            priority 100;\n            policy accept;\n            term out {\n                when { output-interface out0; }\n                then { snat { to ").
				Quoted(fwWaitSNATRange).Str("; } }\n            }\n        }\n")
		}
		if spec.dnatIn3Port > 0 {
			portStr := strconv.Itoa(spec.dnatIn3Port)
			in3Name := "in3"
			if spec.useHostNameIn3 {
				in3Name = fwWaitVPPIn3
			}
			tb.Str("        chain srcnat {\n            type nat;\n            hook postrouting;\n            priority 100;\n            policy accept;\n            term out {\n                when { output-interface ").
				Str(in3Name).Str("; }\n                then { snat { to ").
				Quoted("10.61.3.10-10.61.3.11").Str("; } }\n            }\n        }\n")
			tb.Str("        chain dstnat {\n            type nat;\n            hook prerouting;\n            priority -100;\n            policy accept;\n            term conflict {\n                when {\n                    input-interface ").
				Str(in3Name).Str(";\n                    destination-address ").
				Str(fwWaitIn3RtrIP).Str("/32;\n                    protocol udp;\n                    destination-port ").
				Str(portStr).Str(";\n                }\n                then { dnat { to ").
				Quoted(fwWaitInHostIP + ":" + portStr).Str("; } }\n            }\n        }\n")
		}
		tb.Str("    }\n}\n\n")
	}

	if spec.withFlowSpec {
		port := spec.flowSpecPort
		if port == 0 {
			port = fwWaitFlowSpecPort
		}
		tb.Str(`bus {
    endpoint flowspec-firewall {
        internal flowspec-firewall;
    }
}
bgp {
    filter {
        import { final accept; }
        export { final accept; }
    }
    peer flowspec-peer {
        connection {
            remote { ip 127.0.0.1; port `).Int(int64(port)).Str(`; }
            local { ip 127.0.0.1; accept false; }
        }
        session {
            asn { local 65001; remote 65002; }
            router-id 10.61.1.1;
            family {
                ipv4/unicast { prefix { maximum 1000; } }
                ipv4/flow { prefix { maximum 1000; } }
            }
            capability { graceful-restart disable; }
        }
    }
}

`)
	}

	if spec.withBGPEmpty && !spec.withDualBGP && !spec.withFlowSpec {
		tb.Str(`bgp {
    filter {
        import { final accept; }
        export { final accept; }
    }
}

`)
	}

	if spec.withDualBGP {
		tb.Str(`bgp {
    filter {
        import { final accept; }
        export { final accept; }
    }
    peer bgp4 {
        connection {
            remote { ip `).Str(fwWaitIn3HostIP).Str(`; }
            local { ip `).Str(fwWaitIn3RtrIP).Str(`; }
        }
        session {
            asn { local 65001; remote 65002; }
            router-id 10.61.3.1;
            family { ipv4/unicast { prefix { maximum 10000; } } }
            capability { graceful-restart disable; }
        }
    }
    peer bgp6 {
        connection {
            remote { ip `).Str(fwWaitIn3HostIP6).Str(`; }
            local { ip `).Str(fwWaitIn3RtrIP6).Str(`; }
        }
        session {
            asn { local 65001; remote 65002; }
            router-id 10.61.3.1;
            family { ipv6/unicast { prefix { maximum 10000; } } }
            capability { graceful-restart disable; }
        }
    }
}

`)
	}

	if spec.withOSPFOnIn0 {
		tb.Str(`ospf {
    router-id 10.61.1.1;
    areas {
        area 0.0.0.0 { }
    }
    interfaces {
        interface in0 {
            area 0.0.0.0;
            network-type point-to-point;
        }
    }
}

`)
	}

	if spec.withPPPoE {
		tb.Str(`pppoe {
    enabled true;
    ac-name ze-vpp-fw;
    service-name internet;
    auth-method chap-md5;
    max-sessions 128;
    padi-rate-limit 5000;
    interface `).Str(fwWaitVPPPPPoE).Str(` { }
}
l2tp {
    auth { local { user alice { password s3cr3t; } } }
    pool {
        ipv4 {
            gateway 10.61.200.1;
            start 10.61.200.2;
            end 10.61.200.200;
            dns-primary 192.0.2.53;
        }
    }
}

`)
	}

	if spec.loginBlock != "" {
		tb.Str(spec.loginBlock)
	}
	return tb.String()
}

// --- Pure parsers (unit-tested in vppevidencefirewallwait_test.go) ---

func parseFWWaitRecvSnapshot(data []byte) (fwWaitRecvSnapshot, error) {
	var snap fwWaitRecvSnapshot
	if err := json.Unmarshal(data, &snap); err != nil {
		return fwWaitRecvSnapshot{}, fmt.Errorf("decode receiver stats JSON: %w", err)
	}
	return snap, nil
}

// hasFlowSpecPassBetweenCommitParts checks whether lines contains at least one
// FlowSpec firewall pass strictly between the interface reload completion and
// the firewall reload completion of a commit.
func hasFlowSpecPassBetweenCommitParts(lines []string) bool {
	inWindow := false
	for _, line := range lines {
		if strings.Contains(line, fwWaitIfaceReloadLog) {
			inWindow = true
			continue
		}
		if !inWindow {
			continue
		}
		if strings.Contains(line, fwWaitFWReloadLog) {
			inWindow = false
			continue
		}
		if strings.Contains(line, fwWaitPassLog) && strings.Contains(line, fwWaitFlowSpecOwner) {
			return true
		}
	}
	return false
}

// denyACLTagPresent reports whether `show acl-plugin acl` output mentions the
// waiting-tunnel deny ACL tag.
func denyACLTagPresent(aclDump string) bool {
	return strings.Contains(aclDump, fwWaitDenyACLTag)
}

// parseOSPFInterfaceState decodes `show ospf interface | json` (either the
// `{"interfaces":[...]}` envelope or a bare array) and returns the reported
// state for in0.
func parseOSPFInterfaceState(raw string) (string, bool, error) {
	type ospfRow struct {
		Name  string `json:"name"`
		State string `json:"state"`
	}
	var rows []ospfRow
	trimmed := strings.TrimSpace(raw)
	if strings.HasPrefix(trimmed, "{") {
		var env struct {
			Interfaces []ospfRow `json:"interfaces"`
		}
		if err := json.Unmarshal([]byte(trimmed), &env); err != nil {
			return "", false, fmt.Errorf("decode show ospf interface JSON: %w", err)
		}
		rows = env.Interfaces
	} else {
		if err := json.Unmarshal([]byte(trimmed), &rows); err != nil {
			return "", false, fmt.Errorf("decode show ospf interface JSON: %w", err)
		}
	}
	for _, row := range rows {
		if row.Name == fwWaitIn0Name {
			return row.State, true, nil
		}
	}
	return "", false, nil
}

// parseBGPNeighborStates decodes `show bgp peer | json` and maps each peer
// name to its reported FSM state.
func parseBGPNeighborStates(raw string) (map[string]string, error) {
	var rows []struct {
		Name  string `json:"name"`
		State string `json:"state"`
	}
	if err := json.Unmarshal([]byte(raw), &rows); err != nil {
		return nil, fmt.Errorf("decode show bgp peer JSON: %w", err)
	}
	out := make(map[string]string, len(rows))
	for _, row := range rows {
		if row.Name != "" {
			out[row.Name] = row.State
		}
	}
	return out, nil
}

// computePPPoEMaxWaitMs joins each subscriber's PPP-up timestamp with the
// receiver's first permitted packet timestamp for that subscriber IP, returning
// the longest wait in milliseconds (R-7).
func computePPPoEMaxWaitMs(report fwWaitPPPoEReport, recv fwWaitRecvSnapshot) (maxMs float64, missing []string) {
	for _, sess := range report.Sessions {
		if sess.PPPUpUnixNs == 0 {
			missing = append(missing, sess.MAC)
			continue
		}
		if sess.IP == "" {
			missing = append(missing, sess.MAC)
			continue
		}
		bucket, ok := recv.BySource[sess.IP]
		if !ok {
			missing = append(missing, sess.IP)
			continue
		}
		if bucket.Permitted == 0 {
			missing = append(missing, sess.IP)
			continue
		}
		if bucket.FirstPermitNs == 0 {
			missing = append(missing, sess.IP)
			continue
		}
		deltaMs := float64(bucket.FirstPermitNs-sess.PPPUpUnixNs) / float64(time.Millisecond)
		if deltaMs < 0 {
			deltaMs = 0
		}
		if deltaMs > maxMs {
			maxMs = deltaMs
		}
	}
	return maxMs, missing
}

// --- Main scenario entrypoint ---

func (v *VPP) runFirewallLinksWait(container, work string) (VPPScenarioReport, error) {
	topo, err := v.setupFWWaitTopology(container, work)
	if err != nil {
		return VPPScenarioReport{}, err
	}
	defer v.teardownFWWaitTopology(container, topo)

	checks := make([]VPPCheck, 0, 12)
	runStep := func(fn func() (VPPCheck, error)) (stop bool, opErr error) {
		chk, stepErr := fn()
		if stepErr != nil {
			return true, stepErr
		}
		checks = append(checks, chk)
		return chk.Verdict != VPPProofPass, nil
	}

	// Row 11 (Control): unprotected links MUST deliver > 0 denied packets.
	if stop, err := runStep(func() (VPPCheck, error) {
		return v.checkFWWaitControl(container, work, topo)
	}); err != nil {
		return VPPScenarioReport{}, err
	} else if stop {
		return finishVPPScenario(VPPScenarioFirewallLinksWait, checks), nil
	}

	// Row 1 (Boot, no NAT).
	if stop, err := runStep(func() (VPPCheck, error) {
		return v.checkFWWaitBoot(container, work, topo)
	}); err != nil {
		return VPPScenarioReport{}, err
	} else if stop {
		return finishVPPScenario(VPPScenarioFirewallLinksWait, checks), nil
	}

	// Row 1 + Row 3 SNAT variant (Boot + third link with snat).
	if stop, err := runStep(func() (VPPCheck, error) {
		return v.checkFWWaitBootAndThirdLinkSNAT(container, work, topo)
	}); err != nil {
		return VPPScenarioReport{}, err
	} else if stop {
		return finishVPPScenario(VPPScenarioFirewallLinksWait, checks), nil
	}

	// Row 2 (AC-2): commit enabling vpp+iface+firewall, and commit adding firewall to running VPP.
	if stop, err := runStep(func() (VPPCheck, error) {
		return v.checkFWWaitEnableAndAddFirewall(container, work, topo)
	}); err != nil {
		return VPPScenarioReport{}, err
	} else if stop {
		return finishVPPScenario(VPPScenarioFirewallLinksWait, checks), nil
	}

	// Row 3 (AC-3): commit adding third link without and with a new firewall rule.
	if stop, err := runStep(func() (VPPCheck, error) {
		return v.checkFWWaitThirdLink(container, work, topo)
	}); err != nil {
		return VPPScenarioReport{}, err
	} else if stop {
		return finishVPPScenario(VPPScenarioFirewallLinksWait, checks), nil
	}

	// Row 4 (AC-4): commit adding third link + denying rule while FlowSpec churns.
	if stop, err := runStep(func() (VPPCheck, error) {
		return v.checkFWWaitFlowSpecChurn(container, work, topo)
	}); err != nil {
		return VPPScenarioReport{}, err
	} else if stop {
		return finishVPPScenario(VPPScenarioFirewallLinksWait, checks), nil
	}

	// Row 5 (AC-5): VPP killed with SIGKILL while continuous sender runs.
	if stop, err := runStep(func() (VPPCheck, error) {
		return v.checkFWWaitVPPKilled(container, work, topo)
	}); err != nil {
		return VPPScenarioReport{}, err
	} else if stop {
		return finishVPPScenario(VPPScenarioFirewallLinksWait, checks), nil
	}

	// Row 6 (AC-18): IPIP, GRE, and WireGuard tunnels whose far ends already send.
	if stop, err := runStep(func() (VPPCheck, error) {
		return v.checkFWWaitTunnels(container, work, topo)
	}); err != nil {
		return VPPScenarioReport{}, err
	} else if stop {
		return finishVPPScenario(VPPScenarioFirewallLinksWait, checks), nil
	}

	// Row 7 (AC-9): External VPP same PID (a) remove limit-rate, (b) remove firewall.
	if stop, err := runStep(func() (VPPCheck, error) {
		return v.checkFWWaitExternalVPP(container, work, topo)
	}); err != nil {
		return VPPScenarioReport{}, err
	} else if stop {
		return finishVPPScenario(VPPScenarioFirewallLinksWait, checks), nil
	}

	// Row 8 (A-5): Commit adding link + IPv4 & IPv6 BGP sessions while link is down.
	if stop, err := runStep(func() (VPPCheck, error) {
		return v.checkFWWaitBGPDualStack(container, work, topo)
	}); err != nil {
		return VPPScenarioReport{}, err
	} else if stop {
		return finishVPPScenario(VPPScenarioFirewallLinksWait, checks), nil
	}

	// Row 9 (AC-20): OSPF interface down after firewall refusal, not before.
	if stop, err := runStep(func() (VPPCheck, error) {
		return v.checkFWWaitOSPFRefusal(container, work, topo)
	}); err != nil {
		return VPPScenarioReport{}, err
	} else if stop {
		return finishVPPScenario(VPPScenarioFirewallLinksWait, checks), nil
	}

	return finishVPPScenario(VPPScenarioFirewallLinksWait, checks), nil
}

// runFirewallLinksWaitPPPoE runs Row 10 (AC-15 & R-7: 1 and 100 concurrent
// PPPoE subscribers on real VPP). It is selectable opt-in as
// `firewall-links-wait-pppoe` until spec-vpp-embedded-runtime Phase 1 ports
// Ze's PPPoE patches from VPP v25.10 to VPP v26.06 (homed in
// plan/release/features/spec-pppoe-vpp-dataplane.md).
func (v *VPP) runFirewallLinksWaitPPPoE(container, work string) (VPPScenarioReport, error) {
	topo, err := v.setupFWWaitTopology(container, work)
	if err != nil {
		return VPPScenarioReport{}, err
	}
	defer v.teardownFWWaitTopology(container, topo)

	chk, err := v.checkFWWaitPPPoE(container, work, topo)
	if err != nil {
		return VPPScenarioReport{}, err
	}
	return finishVPPScenario(VPPScenarioFirewallLinksWaitPPPoE, []VPPCheck{chk}), nil
}

// --- Topology & helper lifecycle ---

func (v *VPP) setupFWWaitTopology(container, work string) (*fwWaitTopology, error) {
	v.stopAnyVPP(container, work)

	if err := os.WriteFile(filepath.Join(work, "fwwait-ports.cli"), []byte(vppFWWaitPortsCLI()), 0o644); err != nil { //nolint:gosec // scratch VPP startup CLI
		return nil, err
	}
	if out, ok := v.containerText(container, "mkdir", "-p", fwWaitStepDir, vppManagedRunDir, vppManagedLogDir, "/etc/vpp", "/var/log/vpp"); !ok {
		return nil, errors.New(tbDetail("prepare firewall-links-wait dirs: ", out))
	}
	for _, ns := range []string{fwWaitNSIn, fwWaitNSIn3, fwWaitNSOut, fwWaitNSPPPoE} {
		_, _ = v.containerText(container, "ip", ipNetns, fwWaitIPDel, ns)
	}
	for _, dev := range []string{fwWaitVethIn, fwWaitVethOut, fwWaitVethIn3, fwWaitVethPPPoE} {
		_, _ = v.containerText(container, "ip", ipLink, fwWaitIPDel, dev)
	}
	for _, cmd := range [][]string{
		{"ip", ipNetns, ipAdd, fwWaitNSIn},
		{"ip", ipNetns, ipAdd, fwWaitNSIn3},
		{"ip", ipNetns, ipAdd, fwWaitNSOut},
		{"ip", ipNetns, ipAdd, fwWaitNSPPPoE},
		{"ip", ipLink, ipAdd, fwWaitVethIn, ipType, fwWaitIPVeth, ipPeer, ipName, fwWaitPeerIn, ipNetns, fwWaitNSIn},
		{"ip", ipLink, ipAdd, fwWaitVethOut, ipType, fwWaitIPVeth, ipPeer, ipName, fwWaitPeerOut, ipNetns, fwWaitNSOut},
		{"ip", ipLink, ipAdd, fwWaitVethIn3, ipType, fwWaitIPVeth, ipPeer, ipName, fwWaitPeerIn3, ipNetns, fwWaitNSIn3},
		{"ip", ipLink, ipAdd, fwWaitVethPPPoE, ipType, fwWaitIPVeth, ipPeer, ipName, fwWaitPeerPPPoE, ipNetns, fwWaitNSPPPoE},
		{"ip", ipLink, ipSet, fwWaitVethIn, "up"},
		{"ip", ipLink, ipSet, fwWaitVethOut, "up"},
		{"ip", ipLink, ipSet, fwWaitVethIn3, "up"},
		{"ip", ipLink, ipSet, fwWaitVethPPPoE, "up"},

		// fw-in (primary sender + VLAN 100 + tunnel far ends)
		{"ip", "-n", fwWaitNSIn, ipLink, ipSet, "lo", "up"},
		{"ip", "-n", fwWaitNSIn, ipAddr, fwWaitIPReplace, fwWaitInHostIP + "/24", ipDev, fwWaitPeerIn},
		{"ip", "-n", fwWaitNSIn, ipLink, ipSet, fwWaitPeerIn, "up"},
		{"ip", "-n", fwWaitNSIn, fwWaitIPRoute, fwWaitIPReplace, VPPTrafficPolicerClass, fwWaitIPVia, fwWaitInRtrIP, ipDev, fwWaitPeerIn},
		{"ip", "-n", fwWaitNSIn, fwWaitIPNeigh, fwWaitIPReplace, fwWaitInRtrIP, fwWaitIPLladdr, fwWaitMACIn, ipDev, fwWaitPeerIn, fwWaitIPNud, fwWaitIPPerm},
		{"ip", "-n", fwWaitNSIn, ipLink, ipAdd, ipLink, fwWaitPeerIn, ipName, fwWaitPeerIn + ".100", ipType, "vlan", "id", "100"},
		{"ip", "-n", fwWaitNSIn, ipAddr, fwWaitIPReplace, fwWaitVLANHostIP + "/24", ipDev, fwWaitPeerIn + ".100"},
		{"ip", "-n", fwWaitNSIn, ipLink, ipSet, fwWaitPeerIn + ".100", "up"},
		{"ip", "-n", fwWaitNSIn, fwWaitIPRoute, fwWaitIPReplace, fwWaitOutVLANIP + "/32", fwWaitIPVia, fwWaitVLANRtrIP, ipDev, fwWaitPeerIn + ".100"},
		{"ip", "-n", fwWaitNSIn, fwWaitIPNeigh, fwWaitIPReplace, fwWaitVLANRtrIP, fwWaitIPLladdr, fwWaitMACIn, ipDev, fwWaitPeerIn + ".100", fwWaitIPNud, fwWaitIPPerm},

		// fw-in3 (third link + dual-stack BGP peer)
		{"ip", "-n", fwWaitNSIn3, ipLink, ipSet, "lo", "up"},
		{"ip", "-n", fwWaitNSIn3, ipAddr, fwWaitIPReplace, fwWaitIn3HostIP + "/24", ipDev, fwWaitPeerIn3},
		{"ip", "-n", fwWaitNSIn3, ipAddr, fwWaitIPReplace, fwWaitIn3HostIP6 + "/64", ipDev, fwWaitPeerIn3, "nodad"},
		{"ip", "-n", fwWaitNSIn3, ipLink, ipSet, fwWaitPeerIn3, "up"},
		{"ip", "-n", fwWaitNSIn3, fwWaitIPRoute, fwWaitIPReplace, "10.61.2.0/24", fwWaitIPVia, fwWaitIn3RtrIP, ipDev, fwWaitPeerIn3},
		{"ip", "-n", fwWaitNSIn3, fwWaitIPNeigh, fwWaitIPReplace, fwWaitIn3RtrIP, fwWaitIPLladdr, fwWaitMACIn3, ipDev, fwWaitPeerIn3, fwWaitIPNud, fwWaitIPPerm},

		// fw-out (receiver)
		{"ip", "-n", fwWaitNSOut, ipLink, ipSet, "lo", "up"},
		{"ip", "-n", fwWaitNSOut, ipAddr, fwWaitIPReplace, fwWaitOutHostIP + "/24", ipDev, fwWaitPeerOut},
		{"ip", "-n", fwWaitNSOut, ipAddr, fwWaitIPReplace, fwWaitOutIn3IP + "/32", ipDev, "lo"},
		{"ip", "-n", fwWaitNSOut, ipAddr, fwWaitIPReplace, fwWaitOutIPIPIP + "/32", ipDev, "lo"},
		{"ip", "-n", fwWaitNSOut, ipAddr, fwWaitIPReplace, fwWaitOutGREIP + "/32", ipDev, "lo"},
		{"ip", "-n", fwWaitNSOut, ipAddr, fwWaitIPReplace, fwWaitOutWGIP + "/32", ipDev, "lo"},
		{"ip", "-n", fwWaitNSOut, ipAddr, fwWaitIPReplace, fwWaitOutVLANIP + "/32", ipDev, "lo"},
		{"ip", "-n", fwWaitNSOut, ipLink, ipSet, fwWaitPeerOut, "up"},
		{"ip", "-n", fwWaitNSOut, fwWaitIPRoute, fwWaitIPReplace, "10.61.0.0/16", fwWaitIPVia, fwWaitOutRtrIP, ipDev, fwWaitPeerOut},
		{"ip", "-n", fwWaitNSOut, fwWaitIPNeigh, fwWaitIPReplace, fwWaitOutRtrIP, fwWaitIPLladdr, fwWaitMACOut, ipDev, fwWaitPeerOut, fwWaitIPNud, fwWaitIPPerm},

		// fw-pppoe (PPPoE subscribers)
		{"ip", "-n", fwWaitNSPPPoE, ipLink, ipSet, "lo", "up"},
		{"ip", "-n", fwWaitNSPPPoE, ipLink, ipSet, fwWaitPeerPPPoE, "up"},
	} {
		if out, ok := v.containerText(container, cmd...); !ok {
			return nil, errors.New(tbDetail("setup firewall-links-wait netns (", strings.Join(cmd, " "), "): ", out))
		}
	}

	wgRouter, err := newBGPKeys()
	if err != nil {
		return nil, err
	}
	wgFar, err := newBGPKeys()
	if err != nil {
		return nil, err
	}

	login, err := v.vppShowLogin(container)
	if err != nil {
		return nil, err
	}

	recv, err := v.startFWWaitReceiver(container, fwWaitDeniedPort, fwWaitPermitPort, fwWaitStatsFile)
	if err != nil {
		return nil, err
	}
	senderIn, err := v.startFWWaitSender(container, fwWaitNSIn, "primary", fwWaitInHostIP, fwWaitOutHostIP, fwWaitDeniedPort)
	if err != nil {
		v.stopVPPProcess(recv.proc, recv.seen)
		return nil, err
	}

	return &fwWaitTopology{
		receiver: recv,
		senderIn: senderIn,
		login:    login,
		wgRouter: wgRouter,
		wgFar:    wgFar,
	}, nil
}

func (v *VPP) teardownFWWaitTopology(container string, topo *fwWaitTopology) {
	if topo == nil {
		return
	}
	if topo.senderIn != nil {
		v.stopVPPProcess(topo.senderIn.proc, topo.senderIn.seen)
	}
	if topo.receiver != nil {
		v.stopVPPProcess(topo.receiver.proc, topo.receiver.seen)
	}
	for _, ns := range []string{fwWaitNSIn, fwWaitNSIn3, fwWaitNSOut, fwWaitNSPPPoE} {
		_, _ = v.containerText(container, "ip", ipNetns, fwWaitIPDel, ns)
	}
}

func (v *VPP) stopAnyVPP(container, work string) {
	v.cliSock = ""
	_, _ = v.containerText(container, pkillProgram, "-TERM", "-f", "vpp -c")
	deadline := time.Now().Add(nat44VPPStopWait)
	for {
		if _, alive := v.containerText(container, "pgrep", "-f", "vpp -c"); !alive {
			break
		}
		if !time.Now().Before(deadline) {
			_, _ = v.containerText(container, pkillProgram, "-KILL", "-f", "vpp -c")
			break
		}
		time.Sleep(socketPoll)
	}
	v.cleanManagedVPPSockets(container)
	for _, sock := range []string{"api.sock", "api.early", "cli.sock", "stats.sock"} {
		_ = os.Remove(filepath.Join(work, sock))
	}
}

func (v *VPP) vppPID(container string) (string, bool) {
	out, ok := v.containerText(container, "pgrep", "-o", "-f", "vpp -c")
	if !ok {
		return "", false
	}
	pid := strings.TrimSpace(out)
	if pid == "" {
		return "", false
	}
	return pid, true
}

func (v *VPP) startFWWaitSender(container, ns, tag, localIP, dstIP string, deniedPort int) (*fwWaitProc, error) {
	args := []string{
		"-vpp-fwwait-mode", fwWaitProbeModeSender,
		"-vpp-fwwait-dst", dstIP,
		"-vpp-fwwait-denied-port", strconv.Itoa(deniedPort),
		"-vpp-fwwait-permit-port", strconv.Itoa(fwWaitPermitPort),
		"-vpp-fwwait-interval", "1ms",
	}
	if localIP != "" {
		args = append(args, "-vpp-fwwait-local", localIP)
	}
	argv := v.fwWaitProbeArgv(ns, args...)
	seen := newCollector(fwWaitSenderReady)
	proc, err := startWatchedExec(v.ctx, v.Docker, interoplab.ContainerExec{
		Container: container,
		Command:   argv,
	}, tbDetail("fwwait-tx-", tag, "> "), seen, v.Progress)
	if err != nil {
		return nil, err
	}
	pattern := tbDetail(regexp.QuoteMeta(v.fwWaitProbeBinary()), ".*-vpp-fwwait-mode ", fwWaitProbeModeSender, ".*-vpp-fwwait-dst ", regexp.QuoteMeta(dstIP))
	proc.signal = func(sig syscall.Signal) error {
		_, err := v.Docker.ExecAttached(context.WithoutCancel(v.ctx), interoplab.ContainerExec{
			Container: container,
			Command:   []string{pkillProgram, "-" + strconv.Itoa(int(sig)), "-f", pattern},
			Timeout:   stopGrace,
		})
		return err
	}
	if !await(seen, fwWaitSenderReady, proc, fwWaitProbeReadyWait) {
		v.stopVPPProcess(proc, seen)
		return nil, errors.New(tbDetail("sender ", tag, " did not become ready: ", strings.Join(seen.tailLines(), "\n")))
	}
	return &fwWaitProc{proc: proc, seen: seen}, nil
}

func (v *VPP) startFWWaitReceiver(container string, deniedPort, permitPort int, statsFile string) (*fwWaitProc, error) {
	_, _ = v.containerText(container, "rm", "-f", statsFile)
	argv := v.fwWaitProbeArgv(fwWaitNSOut,
		"-vpp-fwwait-mode", fwWaitProbeModeReceiver,
		"-vpp-fwwait-bind", "0.0.0.0",
		"-vpp-fwwait-denied-port", strconv.Itoa(deniedPort),
		"-vpp-fwwait-permit-port", strconv.Itoa(permitPort),
		"-vpp-fwwait-stats-file", statsFile,
	)
	seen := newCollector(fwWaitReceiverReady)
	proc, err := startWatchedExec(v.ctx, v.Docker, interoplab.ContainerExec{
		Container: container,
		Command:   argv,
	}, "fwwait-rx> ", seen, v.Progress)
	if err != nil {
		return nil, err
	}
	pattern := tbDetail(regexp.QuoteMeta(v.fwWaitProbeBinary()), ".*-vpp-fwwait-mode ", fwWaitProbeModeReceiver, ".*-vpp-fwwait-stats-file ", regexp.QuoteMeta(statsFile))
	proc.signal = func(sig syscall.Signal) error {
		_, err := v.Docker.ExecAttached(context.WithoutCancel(v.ctx), interoplab.ContainerExec{
			Container: container,
			Command:   []string{pkillProgram, "-" + strconv.Itoa(int(sig)), "-f", pattern},
			Timeout:   stopGrace,
		})
		return err
	}
	if !await(seen, fwWaitReceiverReady, proc, fwWaitProbeReadyWait) {
		v.stopVPPProcess(proc, seen)
		return nil, errors.New(tbDetail("receiver did not become ready: ", strings.Join(seen.tailLines(), "\n")))
	}
	return &fwWaitProc{proc: proc, seen: seen}, nil
}

func (v *VPP) resetFWWaitReceiver(recv *fwWaitProc) error {
	if err := recv.proc.signal(syscall.SIGUSR2); err != nil {
		return fmt.Errorf("reset receiver counters: %w", err)
	}
	time.Sleep(50 * time.Millisecond)
	return nil
}

func (v *VPP) snapshotFWWaitReceiver(container string, recv *fwWaitProc, statsFile string) (fwWaitRecvSnapshot, error) {
	if err := recv.proc.signal(syscall.SIGUSR1); err != nil {
		return fwWaitRecvSnapshot{}, fmt.Errorf("signal receiver snapshot: %w", err)
	}
	time.Sleep(30 * time.Millisecond)
	text, ok := v.containerText(container, "cat", statsFile)
	if !ok {
		return fwWaitRecvSnapshot{}, errors.New(tbDetail("read receiver stats ", statsFile, ": ", text))
	}
	return parseFWWaitRecvSnapshot([]byte(strings.TrimSpace(text)))
}

func (v *VPP) awaitFWWaitTraffic(
	container string,
	recv *fwWaitProc,
	timeout time.Duration,
	ready func(fwWaitRecvSnapshot) bool,
) (fwWaitRecvSnapshot, bool, error) {
	deadline := time.Now().Add(timeout)
	var last fwWaitRecvSnapshot
	for {
		snap, err := v.snapshotFWWaitReceiver(container, recv, fwWaitStatsFile)
		if err != nil {
			return last, false, err
		}
		last = snap
		if ready(snap) {
			return snap, true, nil
		}
		if !time.Now().Before(deadline) {
			return last, false, nil
		}
		time.Sleep(250 * time.Millisecond)
	}
}

func (v *VPP) startFWWaitZe(container, work, config string) (*running, *collector, error) {
	if err := v.writeConfig(work, fwWaitConfigFile, config); err != nil {
		return nil, nil, err
	}
	_, _ = v.containerText(container, "rm", "-f", fwWaitSSHAddrFile)
	extra := []interoplab.EnvironmentVariable{
		{Name: fwWaitEnvLogIface, Value: zeLogDebug},
		{Name: "ZE_LOG_OSPF", Value: zeLogDebug},
		{Name: "ZE_LOG_PPPOE", Value: zeLogInfo},
		{Name: vppSSHEphemeralEnv, Value: fwWaitSSHAddrFile},
	}
	daemon, seen, err := v.startEvidenceDaemonWithEnv(container, fwWaitConfigFile, 0, extra)
	if err != nil {
		vppLog, _ := v.containerText(container, "tail", "-n", "40", "/var/log/ze-vpp/vpp.log")
		portsLS, _ := v.containerText(container, "ls", "-la", fwWaitPortsCLIPath)
		return nil, nil, errors.New(tbDetail(err.Error(), "\n", fwWaitPortsCLIPath, ": ", portsLS, "\nvpp.log:\n", vppLog))
	}
	return daemon, seen, nil
}

func (v *VPP) reloadFWWaitZe(container, config string, daemon *running, seen *collector) error {
	beforeDone := len(seen.carrying(vppReloadCompleteLine))
	beforeErr := len(seen.carrying(vppReloadErrorLine))
	if err := v.reloadEvidenceConfig(container, fwWaitConfigFile, config, daemon); err != nil {
		return err
	}
	deadline := time.Now().Add(90 * time.Second)
	for {
		if len(seen.carrying(vppReloadCompleteLine)) > beforeDone {
			return nil
		}
		errHits := seen.carrying(vppReloadErrorLine)
		if len(errHits) > beforeErr {
			return errors.New(tbDetail("firewall-links-wait reload refused: ", errHits[len(errHits)-1]))
		}
		if daemon.exited() {
			return errors.New("ze daemon exited while applying firewall-links-wait reload")
		}
		if !time.Now().Before(deadline) {
			return errors.New("reload completion log did not advance after firewall-links-wait reload")
		}
		time.Sleep(vppQueryPoll)
	}
}

func (v *VPP) fwWaitQueryCLI(container, cmd string) (string, error) {
	host, port, err := v.awaitContainerAddress(container, fwWaitSSHAddrFile)
	if err != nil {
		return "", err
	}
	var stdout, stderr textbuf.Buffer
	_, err = v.Docker.ExecAttached(v.ctx, interoplab.ContainerExec{
		Container: container,
		Command:   []string{v.daemonBinary(), "cli", "-c", cmd},
		Environment: []interoplab.EnvironmentVariable{
			{Name: fwWaitEnvSSHHost, Value: host},
			{Name: fwWaitEnvSSHPort, Value: port},
			{Name: fwWaitEnvSSHUser, Value: vppShowUser},
			{Name: fwWaitEnvSSHPass, Value: vppShowCredential},
			{Name: zeConfigDirVariable, Value: filepath.Join(zeRunDir, fwWaitConfigFile)},
		},
		Stdout:  &stdout,
		Stderr:  &stderr,
		Timeout: vppctlTimeout,
	})
	raw := strings.TrimSpace(stdout.String())
	if err != nil {
		return raw, fmt.Errorf("ze cli %q: %w: %s %s", cmd, err, raw, strings.TrimSpace(stderr.String()))
	}
	return raw, nil
}

// --- Row 11 (Control) and Rows 1..5 ---

// checkFWWaitControl proves the exact continuous sender+receiver path delivers
// denied packets (> 0) when links are brought up without a firewall ACL.
func (v *VPP) checkFWWaitControl(container, work string, topo *fwWaitTopology) (VPPCheck, error) {
	v.stopAnyVPP(container, work)
	if err := v.resetFWWaitReceiver(topo.receiver); err != nil {
		return VPPCheck{}, err
	}
	cfg := vppFWWaitConfig(fwWaitConfigSpec{
		startupCLI:   fwWaitPortsCLIPath,
		withLCP:      true,
		withInOut:    true,
		withFirewall: false,
		loginBlock:   topo.login,
	})
	daemon, seen, err := v.startFWWaitZe(container, work, cfg)
	if err != nil {
		return VPPCheck{}, err
	}
	defer func() {
		if daemon != nil {
			v.stopVPPProcess(daemon, seen)
		}
		v.stopAnyVPP(container, work)
	}()

	snap, ok, err := v.awaitFWWaitTraffic(container, topo.receiver, fwWaitTrafficWait,
		func(s fwWaitRecvSnapshot) bool { return s.ReceivedDenied > 0 && s.ReceivedPermitted > 0 })
	if err != nil {
		return VPPCheck{}, err
	}
	// refuse-by-default: guards appendVPPScenario -- the failed check is the answer, and it stops the run
	if !ok {
		return failVPPCheck(fwWaitCheckControl,
			tbDetail("unprotected control did not receive denied packets (denied=",
				u64Text(snap.ReceivedDenied), ", permitted=", u64Text(snap.ReceivedPermitted), ")"), "", seen), nil
	}
	return passVPPCheck(fwWaitCheckControl,
		tbDetail("control verified: unprotected links delivered denied=",
			u64Text(snap.ReceivedDenied), " permitted=", u64Text(snap.ReceivedPermitted))), nil
}

// checkFWWaitBoot proves Row 1 (AC-1): Ze starts managed VPP with firewall
// enabled while the continuous 1ms sender runs before Ze starts -> 0 denied,
// > 0 permitted.
func (v *VPP) checkFWWaitBoot(container, work string, topo *fwWaitTopology) (VPPCheck, error) {
	v.stopAnyVPP(container, work)
	if err := v.resetFWWaitReceiver(topo.receiver); err != nil {
		return VPPCheck{}, err
	}
	cfg := vppFWWaitConfig(fwWaitConfigSpec{
		startupCLI:   fwWaitPortsCLIPath,
		withLCP:      true,
		withInOut:    true,
		withFirewall: true,
		loginBlock:   topo.login,
	})
	daemon, seen, err := v.startFWWaitZe(container, work, cfg)
	if err != nil {
		return VPPCheck{}, err
	}
	defer func() {
		if daemon != nil {
			v.stopVPPProcess(daemon, seen)
		}
		v.stopAnyVPP(container, work)
	}()

	snap, ok, err := v.awaitFWWaitTraffic(container, topo.receiver, fwWaitTrafficWait,
		func(s fwWaitRecvSnapshot) bool { return s.ReceivedPermitted >= 20 })
	if err != nil {
		return VPPCheck{}, err
	}
	// refuse-by-default: guards appendVPPScenario -- the failed check is the answer, and it stops the run
	if !ok {
		return failVPPCheck(fwWaitCheckBoot, "permitted packets did not arrive after VPP boot", "", seen), nil
	}
	if snap.ReceivedDenied != 0 {
		return failVPPCheck(fwWaitCheckBoot,
			tbDetail("boot leaked ", u64Text(snap.ReceivedDenied), " denied packets before ACLs"), "", seen), nil
	}
	return passVPPCheck(fwWaitCheckBoot,
		tbDetail("boot held links until ACLs bound: denied=0 permitted=", u64Text(snap.ReceivedPermitted))), nil
}

// checkFWWaitBootAndThirdLinkSNAT proves the SNAT variant of Row 1 and Row 3
// (AC-3 with snat active).
func (v *VPP) checkFWWaitBootAndThirdLinkSNAT(container, work string, topo *fwWaitTopology) (VPPCheck, error) {
	v.stopAnyVPP(container, work)
	if err := v.resetFWWaitReceiver(topo.receiver); err != nil {
		return VPPCheck{}, err
	}
	bootCfg := vppFWWaitConfig(fwWaitConfigSpec{
		startupCLI:   fwWaitPortsCLIPath,
		withLCP:      true,
		withInOut:    true,
		withFirewall: true,
		withSNAT:     true,
		loginBlock:   topo.login,
	})
	daemon, seen, err := v.startFWWaitZe(container, work, bootCfg)
	if err != nil {
		return VPPCheck{}, err
	}
	defer func() {
		if daemon != nil {
			v.stopVPPProcess(daemon, seen)
		}
		v.stopAnyVPP(container, work)
	}()

	snap, ok, err := v.awaitFWWaitTraffic(container, topo.receiver, fwWaitTrafficWait,
		func(s fwWaitRecvSnapshot) bool { return s.ReceivedPermitted >= 20 })
	if err != nil {
		return VPPCheck{}, err
	}
	// refuse-by-default: guards appendVPPScenario -- the failed check is the answer, and it stops the run
	if !ok {
		return failVPPCheck(fwWaitCheckBootSNAT,
			tbDetail("boot with snat timed out: denied=", u64Text(snap.ReceivedDenied),
				" permitted=", u64Text(snap.ReceivedPermitted)), "", seen), nil
	}
	if snap.ReceivedDenied != 0 {
		return failVPPCheck(fwWaitCheckBootSNAT,
			tbDetail("boot with snat failed: denied=", u64Text(snap.ReceivedDenied),
				" permitted=", u64Text(snap.ReceivedPermitted)), "", seen), nil
	}

	sender3, err := v.startFWWaitSender(container, fwWaitNSIn3, "snat-in3", fwWaitIn3HostIP, fwWaitOutIn3IP, fwWaitDeniedPort)
	if err != nil {
		return VPPCheck{}, err
	}
	defer v.stopVPPProcess(sender3.proc, sender3.seen)
	if err := v.resetFWWaitReceiver(topo.receiver); err != nil {
		return VPPCheck{}, err
	}

	thirdCfg := vppFWWaitConfig(fwWaitConfigSpec{
		startupCLI:   fwWaitPortsCLIPath,
		withLCP:      true,
		withInOut:    true,
		withIn3:      true,
		withFirewall: true,
		withSNAT:     true,
		loginBlock:   topo.login,
	})
	if err := v.reloadFWWaitZe(container, thirdCfg, daemon, seen); err != nil {
		return failVPPCheck(fwWaitCheckBootSNAT, tbDetail("third-link snat reload failed: ", err.Error()), "", seen), nil
	}
	snap3, ok, err := v.awaitFWWaitTraffic(container, topo.receiver, fwWaitTrafficWait,
		func(s fwWaitRecvSnapshot) bool { return s.ReceivedPermitted >= 50 })
	if err != nil {
		return VPPCheck{}, err
	}
	// refuse-by-default: guards appendVPPScenario -- the failed check is the answer, and it stops the run
	if !ok {
		return failVPPCheck(fwWaitCheckBootSNAT,
			tbDetail("third link with snat timed out: denied=", u64Text(snap3.ReceivedDenied),
				" permitted=", u64Text(snap3.ReceivedPermitted)), "", seen), nil
	}
	if snap3.ReceivedDenied != 0 {
		return failVPPCheck(fwWaitCheckBootSNAT,
			tbDetail("third link with snat failed: denied=", u64Text(snap3.ReceivedDenied),
				" permitted=", u64Text(snap3.ReceivedPermitted)), "", seen), nil
	}
	return passVPPCheck(fwWaitCheckBootSNAT,
		tbDetail("boot and third link with snat active: denied=0 permitted=", u64Text(snap3.ReceivedPermitted))), nil
}

// checkFWWaitEnableAndAddFirewall proves Row 2 (AC-2):
// (a) commit turning on vpp, interfaces, and firewall in a running Ze;
// (b) commit adding firewall backend vpp to a running VPP that Ze started,
// counted from the start of the new VPP process.
func (v *VPP) checkFWWaitEnableAndAddFirewall(container, work string, topo *fwWaitTopology) (VPPCheck, error) {
	v.stopAnyVPP(container, work)
	if err := v.resetFWWaitReceiver(topo.receiver); err != nil {
		return VPPCheck{}, err
	}

	emptyCfg := vppFWWaitConfig(fwWaitConfigSpec{omitVPP: true, loginBlock: topo.login})
	daemon, seen, err := v.startFWWaitZe(container, work, emptyCfg)
	if err != nil {
		return VPPCheck{}, err
	}
	defer func() {
		if daemon != nil {
			v.stopVPPProcess(daemon, seen)
		}
		v.stopAnyVPP(container, work)
	}()

	fullCfg := vppFWWaitConfig(fwWaitConfigSpec{
		startupCLI:   fwWaitPortsCLIPath,
		withLCP:      true,
		withInOut:    true,
		withFirewall: true,
		loginBlock:   topo.login,
	})
	if err := v.reloadFWWaitZe(container, fullCfg, daemon, seen); err != nil {
		return failVPPCheck(fwWaitCheckEnableFW, tbDetail("(a) commit enabling vpp+iface+firewall failed: ", err.Error()), "", seen), nil
	}
	snapA, ok, err := v.awaitFWWaitTraffic(container, topo.receiver, fwWaitTrafficWait,
		func(s fwWaitRecvSnapshot) bool { return s.ReceivedPermitted >= 20 })
	if err != nil {
		return VPPCheck{}, err
	}
	// refuse-by-default: guards appendVPPScenario -- the failed check is the answer, and it stops the run
	if !ok {
		return failVPPCheck(fwWaitCheckEnableFW,
			tbDetail("(a) enable vpp+iface+firewall timed out: denied=", u64Text(snapA.ReceivedDenied),
				" permitted=", u64Text(snapA.ReceivedPermitted)), "", seen), nil
	}
	if snapA.ReceivedDenied != 0 {
		return failVPPCheck(fwWaitCheckEnableFW,
			tbDetail("(a) enable vpp+iface+firewall failed: denied=", u64Text(snapA.ReceivedDenied),
				" permitted=", u64Text(snapA.ReceivedPermitted)), "", seen), nil
	}
	v.stopVPPProcess(daemon, seen)
	daemon = nil
	v.stopAnyVPP(container, work)

	noFWCfg := vppFWWaitConfig(fwWaitConfigSpec{
		startupCLI:   fwWaitPortsCLIPath,
		withLCP:      true,
		withInOut:    true,
		withFirewall: false,
		loginBlock:   topo.login,
	})
	daemon, seen, err = v.startFWWaitZe(container, work, noFWCfg)
	if err != nil {
		return VPPCheck{}, err
	}
	_, baselineOK, err := v.awaitFWWaitTraffic(container, topo.receiver, fwWaitTrafficWait,
		func(s fwWaitRecvSnapshot) bool { return s.ReceivedDenied > 0 })
	if err != nil {
		return VPPCheck{}, err
	}
	// refuse-by-default: guards appendVPPScenario -- the failed check is the answer, and it stops the run
	if !baselineOK {
		return failVPPCheck(fwWaitCheckEnableFW, "(b) baseline VPP without firewall did not forward packets", "", seen), nil
	}
	oldPID, ok := v.vppPID(container)
	// refuse-by-default: guards appendVPPScenario -- the failed check is the answer, and it stops the run
	if !ok {
		return failVPPCheck(fwWaitCheckEnableFW, "(b) could not read initial VPP PID", "", seen), nil
	}

	if err := v.reloadEvidenceConfig(container, fwWaitConfigFile, fullCfg, daemon); err != nil {
		return failVPPCheck(fwWaitCheckEnableFW, tbDetail("(b) reload adding firewall failed: ", err.Error()), "", seen), nil
	}
	pidDeadline := time.Now().Add(45 * time.Second)
	for {
		curPID, alive := v.vppPID(container)
		if !alive {
			if err := v.resetFWWaitReceiver(topo.receiver); err != nil {
				return VPPCheck{}, err
			}
			break
		}
		if curPID != oldPID {
			if err := v.resetFWWaitReceiver(topo.receiver); err != nil {
				return VPPCheck{}, err
			}
			break
		}
		if !time.Now().Before(pidDeadline) {
			return failVPPCheck(fwWaitCheckEnableFW, "(b) VPP process did not restart when firewall backend vpp was added", "", seen), nil
		}
		time.Sleep(25 * time.Millisecond)
	}
	snapB, ok, err := v.awaitFWWaitTraffic(container, topo.receiver, 45*time.Second,
		func(s fwWaitRecvSnapshot) bool { return s.ReceivedPermitted >= 20 })
	if err != nil {
		return VPPCheck{}, err
	}
	newPID, _ := v.vppPID(container)
	// refuse-by-default: guards appendVPPScenario -- the failed check is the answer, and it stops the run
	if !ok {
		return failVPPCheck(fwWaitCheckEnableFW,
			tbDetail("(b) add firewall timed out waiting for permitted traffic: oldPID=", oldPID, " newPID=", newPID), "", seen), nil
	}
	if snapB.ReceivedDenied != 0 {
		return failVPPCheck(fwWaitCheckEnableFW,
			tbDetail("(b) add firewall leaked denied=", u64Text(snapB.ReceivedDenied), " on new VPP ", newPID), "", seen), nil
	}
	if newPID == "" {
		return failVPPCheck(fwWaitCheckEnableFW, "(b) replacement VPP PID was empty", "", seen), nil
	}
	if newPID == oldPID {
		return failVPPCheck(fwWaitCheckEnableFW,
			tbDetail("(b) VPP PID did not change across firewall enable (", oldPID, ")"), "", seen), nil
	}
	return passVPPCheck(fwWaitCheckEnableFW,
		tbDetail("AC-2 passed: (a) enable all denied=0 permitted=", u64Text(snapA.ReceivedPermitted),
			"; (b) add firewall restarted VPP (", oldPID, "->", newPID, ") denied=0 permitted=",
			u64Text(snapB.ReceivedPermitted))), nil
}

// checkFWWaitThirdLink proves Row 3 (AC-3): commit adding a third link both
// without and with a new firewall rule.
func (v *VPP) checkFWWaitThirdLink(container, work string, topo *fwWaitTopology) (VPPCheck, error) {
	v.stopAnyVPP(container, work)
	baseCfg := vppFWWaitConfig(fwWaitConfigSpec{
		startupCLI:    fwWaitPortsCLIPath,
		withLCP:       true,
		withInOut:     true,
		withFirewall:  true,
		permitNewPort: true,
		loginBlock:    topo.login,
	})
	daemon, seen, err := v.startFWWaitZe(container, work, baseCfg)
	if err != nil {
		return VPPCheck{}, err
	}
	defer func() {
		if daemon != nil {
			v.stopVPPProcess(daemon, seen)
		}
		v.stopAnyVPP(container, work)
	}()

	sender3, err := v.startFWWaitSender(container, fwWaitNSIn3, "third-norule", fwWaitIn3HostIP, fwWaitOutIn3IP, fwWaitDeniedPort)
	if err != nil {
		return VPPCheck{}, err
	}
	defer func() {
		if sender3 != nil {
			v.stopVPPProcess(sender3.proc, sender3.seen)
		}
	}()
	if err := v.resetFWWaitReceiver(topo.receiver); err != nil {
		return VPPCheck{}, err
	}

	addIn3NoRule := vppFWWaitConfig(fwWaitConfigSpec{
		startupCLI:    fwWaitPortsCLIPath,
		withLCP:       true,
		withInOut:     true,
		withIn3:       true,
		withFirewall:  true,
		permitNewPort: true,
		loginBlock:    topo.login,
	})
	if err := v.reloadFWWaitZe(container, addIn3NoRule, daemon, seen); err != nil {
		return failVPPCheck(fwWaitCheckThirdLink, tbDetail("(a) add third link failed: ", err.Error()), "", seen), nil
	}
	snapA, ok, err := v.awaitFWWaitTraffic(container, topo.receiver, fwWaitTrafficWait,
		func(s fwWaitRecvSnapshot) bool { return s.BySource[fwWaitIn3HostIP].Permitted >= 20 })
	if err != nil {
		return VPPCheck{}, err
	}
	bA := snapA.BySource[fwWaitIn3HostIP]
	// refuse-by-default: guards appendVPPScenario -- the failed check is the answer, and it stops the run
	if !ok {
		return failVPPCheck(fwWaitCheckThirdLink,
			tbDetail("(a) third link without rule change timed out: permitted=", u64Text(bA.Permitted)), "", seen), nil
	}
	if bA.Denied != 0 {
		return failVPPCheck(fwWaitCheckThirdLink,
			tbDetail("(a) third link without rule change leaked denied=", u64Text(bA.Denied)), "", seen), nil
	}

	v.stopVPPProcess(sender3.proc, sender3.seen)
	sender3 = nil
	v.stopVPPProcess(daemon, seen)
	v.stopAnyVPP(container, work)
	daemon = nil

	// Start a fresh Ze + VPP on baseCfg for subtest (b) so host-veth-fwin3
	// genuinely begins admin-down rather than inheriting admin-up state left
	// over from subtest (a).
	daemon, seen, err = v.startFWWaitZe(container, work, baseCfg)
	if err != nil {
		return VPPCheck{}, err
	}

	recvNew, err := v.startFWWaitReceiver(container, fwWaitNewDeniedPort, 0, fwWaitStepDir+"/recv-new.json")
	if err != nil {
		return VPPCheck{}, err
	}
	defer v.stopVPPProcess(recvNew.proc, recvNew.seen)
	if err := v.resetFWWaitReceiver(topo.receiver); err != nil {
		return VPPCheck{}, err
	}
	sender3New, err := v.startFWWaitSender(container, fwWaitNSIn3, "third-newrule", fwWaitIn3HostIP, fwWaitOutIn3IP, fwWaitNewDeniedPort)
	if err != nil {
		return VPPCheck{}, err
	}
	defer v.stopVPPProcess(sender3New.proc, sender3New.seen)

	addIn3WithRule := vppFWWaitConfig(fwWaitConfigSpec{
		startupCLI:   fwWaitPortsCLIPath,
		withLCP:      true,
		withInOut:    true,
		withIn3:      true,
		withFirewall: true,
		denyNewPort:  true,
		loginBlock:   topo.login,
	})
	if err := v.reloadFWWaitZe(container, addIn3WithRule, daemon, seen); err != nil {
		return failVPPCheck(fwWaitCheckThirdLink, tbDetail("(b) add third link with new rule failed: ", err.Error()), "", seen), nil
	}
	snapB, ok, err := v.awaitFWWaitTraffic(container, topo.receiver, fwWaitTrafficWait,
		func(s fwWaitRecvSnapshot) bool { return s.BySource[fwWaitIn3HostIP].Permitted >= 20 })
	if err != nil {
		return VPPCheck{}, err
	}
	snapBDenied, err := v.snapshotFWWaitReceiver(container, recvNew, fwWaitStepDir+"/recv-new.json")
	if err != nil {
		return VPPCheck{}, err
	}
	bB := snapB.BySource[fwWaitIn3HostIP]
	bBDenied := snapBDenied.BySource[fwWaitIn3HostIP]
	// refuse-by-default: guards appendVPPScenario -- the failed check is the answer, and it stops the run
	if !ok {
		return failVPPCheck(fwWaitCheckThirdLink,
			tbDetail("(b) third link with new rule timed out: permitted=", u64Text(bB.Permitted)), "", seen), nil
	}
	if bBDenied.Denied != 0 {
		return failVPPCheck(fwWaitCheckThirdLink,
			tbDetail("(b) third link with new rule leaked denied=", u64Text(bBDenied.Denied)), "", seen), nil
	}
	return passVPPCheck(fwWaitCheckThirdLink,
		tbDetail("AC-3 passed: without rule change denied=0 permitted=", u64Text(bA.Permitted),
			"; with new rule denied=0 permitted=", u64Text(bB.Permitted))), nil
}

// checkFWWaitFlowSpecChurn proves Row 4 (AC-4): commit adding a third link + a
// new rule denying its traffic while previous rules permit it, while a BGP peer
// continuously announces and withdraws a FlowSpec rule. Repeats until Ze's log
// proves at least one FlowSpec pass ran between the interface part and the
// firewall part of the commit.
func (v *VPP) checkFWWaitFlowSpecChurn(container, work string, topo *fwWaitTopology) (VPPCheck, error) {
	v.stopAnyVPP(container, work)
	fsPeer, err := v.startFWWaitBGPFlowSpecPeer(container, fwWaitFlowSpecPort)
	if err != nil {
		return VPPCheck{}, err
	}
	defer v.stopVPPProcess(fsPeer.proc, fsPeer.seen)

	baseCfg := vppFWWaitConfig(fwWaitConfigSpec{
		startupCLI:    fwWaitPortsCLIPath,
		withLCP:       true,
		withInOut:     true,
		withFirewall:  true,
		useOutputHook: true,
		permitNewPort: true,
		withFlowSpec:  true,
		flowSpecPort:  fwWaitFlowSpecPort,
		loginBlock:    topo.login,
	})
	daemon, seen, err := v.startFWWaitZe(container, work, baseCfg)
	if err != nil {
		return VPPCheck{}, err
	}
	defer func() {
		if daemon != nil {
			v.stopVPPProcess(daemon, seen)
		}
		v.stopAnyVPP(container, work)
	}()

	fsDeadline := time.Now().Add(20 * time.Second)
	for strings.Count(strings.Join(seen.tailLines(), "\n"), fwWaitFlowSpecOwner) < 3 {
		if !time.Now().Before(fsDeadline) {
			return failVPPCheck(fwWaitCheckFlowSpec, "FlowSpec churn pass was not observed before commit", "", seen), nil
		}
		time.Sleep(100 * time.Millisecond)
	}

	recvFS, err := v.startFWWaitReceiver(container, fwWaitNewDeniedPort, 0, fwWaitStepDir+"/recv-fs.json")
	if err != nil {
		return VPPCheck{}, err
	}
	defer v.stopVPPProcess(recvFS.proc, recvFS.seen)
	sender3, err := v.startFWWaitSender(container, fwWaitNSIn3, "fs-in3", fwWaitIn3HostIP, fwWaitOutIn3IP, fwWaitNewDeniedPort)
	if err != nil {
		return VPPCheck{}, err
	}
	defer v.stopVPPProcess(sender3.proc, sender3.seen)

	addCfg := vppFWWaitConfig(fwWaitConfigSpec{
		startupCLI:    fwWaitPortsCLIPath,
		withLCP:       true,
		withInOut:     true,
		withIn3:       true,
		withFirewall:  true,
		useOutputHook: true,
		denyNewPort:   true,
		withFlowSpec:  true,
		flowSpecPort:  fwWaitFlowSpecPort,
		loginBlock:    topo.login,
	})

	observedFlowSpecBetween := false
	var lastPermitted uint64
	for attempt := 1; attempt <= fwWaitFlowSpecTries; attempt++ {
		if attempt > 1 {
			v.stopVPPProcess(daemon, seen)
			v.stopAnyVPP(container, work)
			daemon = nil
			daemon, seen, err = v.startFWWaitZe(container, work, baseCfg)
			if err != nil {
				return VPPCheck{}, err
			}
			waitFS := time.Now().Add(20 * time.Second)
			for strings.Count(strings.Join(seen.tailLines(), "\n"), fwWaitFlowSpecOwner) < 3 {
				if !time.Now().Before(waitFS) {
					return failVPPCheck(fwWaitCheckFlowSpec, "FlowSpec churn pass was not observed before retry attempt", "", seen), nil
				}
				time.Sleep(100 * time.Millisecond)
			}
		}
		if err := v.resetFWWaitReceiver(topo.receiver); err != nil {
			return VPPCheck{}, err
		}
		if err := v.resetFWWaitReceiver(recvFS); err != nil {
			return VPPCheck{}, err
		}
		beforeLines := seen.tailLines()
		if err := v.reloadFWWaitZe(container, addCfg, daemon, seen); err != nil {
			return failVPPCheck(fwWaitCheckFlowSpec, tbDetail("FlowSpec commit failed: ", err.Error()), "", seen), nil
		}
		snap, ok, err := v.awaitFWWaitTraffic(container, topo.receiver, fwWaitTrafficWait,
			func(s fwWaitRecvSnapshot) bool { return s.BySource[fwWaitIn3HostIP].Permitted >= 20 })
		if err != nil {
			return VPPCheck{}, err
		}
		snapDenied, err := v.snapshotFWWaitReceiver(container, recvFS, fwWaitStepDir+"/recv-fs.json")
		if err != nil {
			return VPPCheck{}, err
		}
		b := snap.BySource[fwWaitIn3HostIP]
		bDenied := snapDenied.BySource[fwWaitIn3HostIP]
		// refuse-by-default: guards appendVPPScenario -- the failed check is the answer, and it stops the run
		if !ok {
			return failVPPCheck(fwWaitCheckFlowSpec,
				tbDetail("AC-4 FlowSpec commit timed out: permitted=", u64Text(b.Permitted)), "", seen), nil
		}
		if bDenied.Denied != 0 {
			return failVPPCheck(fwWaitCheckFlowSpec,
				tbDetail("AC-4 FlowSpec commit leaked denied=", u64Text(bDenied.Denied),
					" permitted=", u64Text(b.Permitted)), "", seen), nil
		}
		lastPermitted = b.Permitted
		afterLines := seen.tailLines()
		delta := afterLines
		if len(beforeLines) > 0 && len(afterLines) > len(beforeLines) {
			delta = afterLines[len(beforeLines)-1:]
		}
		if hasFlowSpecPassBetweenCommitParts(delta) {
			observedFlowSpecBetween = true
			break
		}
	}
	if !observedFlowSpecBetween {
		return failVPPCheck(fwWaitCheckFlowSpec,
			tbDetail("no FlowSpec pass ran between interface and firewall parts in ", strconv.Itoa(fwWaitFlowSpecTries), " attempts"), "", seen), nil
	}
	return passVPPCheck(fwWaitCheckFlowSpec,
		tbDetail("AC-4 passed: FlowSpec pass observed between interface and firewall commit parts; denied=0 permitted=",
			u64Text(lastPermitted))), nil
}

// checkFWWaitVPPKilled proves Row 5 (AC-5): killing VPP with SIGKILL while the
// continuous sender runs keeps VPP link and TAP down during wait and delivers
// 0 denied and > 0 permitted after VPP restarts.
func (v *VPP) checkFWWaitVPPKilled(container, work string, topo *fwWaitTopology) (VPPCheck, error) {
	v.stopAnyVPP(container, work)
	cfg := vppFWWaitConfig(fwWaitConfigSpec{
		startupCLI:   fwWaitPortsCLIPath,
		withLCP:      true,
		withInOut:    true,
		withFirewall: true,
		loginBlock:   topo.login,
	})
	daemon, seen, err := v.startFWWaitZe(container, work, cfg)
	if err != nil {
		return VPPCheck{}, err
	}
	defer func() {
		if daemon != nil {
			v.stopVPPProcess(daemon, seen)
		}
		v.stopAnyVPP(container, work)
	}()

	_, baseOK, err := v.awaitFWWaitTraffic(container, topo.receiver, fwWaitTrafficWait,
		func(s fwWaitRecvSnapshot) bool { return s.ReceivedPermitted >= 10 })
	if err != nil {
		return VPPCheck{}, err
	}
	// refuse-by-default: guards appendVPPScenario -- the failed check is the answer, and it stops the run
	if !baseOK {
		return failVPPCheck(fwWaitCheckVPPKilled, "baseline permitted traffic did not arrive before VPP kill", "", seen), nil
	}
	oldPID, ok := v.vppPID(container)
	// refuse-by-default: guards appendVPPScenario -- the failed check is the answer, and it stops the run
	if !ok {
		return failVPPCheck(fwWaitCheckVPPKilled, "could not read VPP PID before kill", "", seen), nil
	}

	if err := v.resetFWWaitReceiver(topo.receiver); err != nil {
		return VPPCheck{}, err
	}
	if out, ok := v.containerText(container, "kill", "-9", oldPID); !ok {
		return VPPCheck{}, errors.New(tbDetail("SIGKILL VPP ", oldPID, ": ", out))
	}

	tapMismatch := ""
	deadline := time.Now().Add(45 * time.Second)
	newPID := ""
	for time.Now().Before(deadline) {
		pid, alive := v.vppPID(container)
		if alive && pid != oldPID {
			newPID = pid
			vppIfOut, vppOK := v.vppctl(container, "show interface "+fwWaitVPPIn)
			tapOut, tapOK := v.containerText(container, "ip", "-j", "link", "show", "dev", "in0")
			if vppOK && tapOK {
				vppDown := strings.Contains(vppIfOut, "down")
				tapUp := strings.Contains(tapOut, `"UP"`)
				if vppDown && tapUp {
					tapMismatch = tbDetail("Linux TAP in0 was UP while VPP interface was down: ", tapOut)
					break
				}
			}
			snap, snapErr := v.snapshotFWWaitReceiver(container, topo.receiver, fwWaitStatsFile)
			if snapErr == nil && snap.ReceivedPermitted >= 20 {
				if snap.ReceivedDenied != 0 {
					return failVPPCheck(fwWaitCheckVPPKilled,
						tbDetail("VPP kill restart leaked ", u64Text(snap.ReceivedDenied), " denied packets"), "", seen), nil
				}
				return passVPPCheck(fwWaitCheckVPPKilled,
					tbDetail("AC-5 passed: VPP restarted (", oldPID, "->", newPID,
						") with TAP down while VPP link waited; denied=0 permitted=",
						u64Text(snap.ReceivedPermitted))), nil
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	if tapMismatch != "" {
		return failVPPCheck(fwWaitCheckVPPKilled, tapMismatch, "", seen), nil
	}
	return failVPPCheck(fwWaitCheckVPPKilled,
		tbDetail("VPP did not recover traffic after SIGKILL (oldPID=", oldPID, " newPID=", newPID, ")"), "", seen), nil
}

func (v *VPP) startFWWaitBGPFlowSpecPeer(container string, port int) (*fwWaitProc, error) {
	argv := v.fwWaitProbeArgv("",
		"-vpp-fwwait-mode", fwWaitProbeModeBGPFlowSpec,
		"-vpp-fwwait-bind", "127.0.0.1",
		"-vpp-fwwait-bgp-port", strconv.Itoa(port),
		"-vpp-fwwait-bgp-asn", "65002",
		"-vpp-fwwait-bgp-rid", "10.61.1.250",
	)
	seen := newCollector(fwWaitBGPReady)
	proc, err := startWatchedExec(v.ctx, v.Docker, interoplab.ContainerExec{
		Container: container,
		Command:   argv,
	}, "fwwait-bgp-fs> ", seen, v.Progress)
	if err != nil {
		return nil, err
	}
	pattern := tbDetail(regexp.QuoteMeta(v.fwWaitProbeBinary()), ".*-vpp-fwwait-mode ", fwWaitProbeModeBGPFlowSpec)
	proc.signal = func(sig syscall.Signal) error {
		_, err := v.Docker.ExecAttached(context.WithoutCancel(v.ctx), interoplab.ContainerExec{
			Container: container,
			Command:   []string{pkillProgram, "-" + strconv.Itoa(int(sig)), "-f", pattern},
			Timeout:   stopGrace,
		})
		return err
	}
	if !await(seen, fwWaitBGPReady, proc, fwWaitProbeReadyWait) {
		v.stopVPPProcess(proc, seen)
		return nil, errors.New("FlowSpec BGP peer did not become ready")
	}
	return &fwWaitProc{proc: proc, seen: seen}, nil
}
