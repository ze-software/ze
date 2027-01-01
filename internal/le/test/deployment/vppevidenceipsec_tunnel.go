// Design: docs/architecture/testing/interop.md -- end-to-end real VPP IPsec tunnel proof (AC-12)
// Overview: vppevidence.go -- the shared container and opt-in scenario dispatch
// Detail: vppevidenceipsec_policy.go -- the policies VPP holds for the tunnel
// Detail: vppevidenceipsec_teardown.go -- what is left in VPP as the tunnel ends
// Related: vppevidencememory.go -- the other scenario that sets up this tunnel
//
// ipsec-vpp-tunnel proves umbrella AC-12 end to end through two unmodified ze
// daemons running concurrently inside the shared VPP v26.06 evidence container:
// Ze #1 (backend vpp, SPD bound to tap52) in the root namespace, which starts VPP
// itself, and Ze #2 (backend kernel) in netns ipsec-peer. It verifies
// real IKEv2 establishment over UDP 500/4500 IKE bypass, GoVPP SA/SPD install
// with zero default-netns Linux XFRM state, bidirectional ESP encryption and
// decryption across VPP and Linux XFRM on 5/5 ICMP echoes, live operator CLI
// readback (`show vpn ipsec` and `show vpn ipsec dataplane sa/policy/drift`),
// and what VPP holds after the peer is deleted, after `vpn ipsec` is deleted, and
// after Ze #1 stops.
package testdeployment

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/le/interoplab"
)

const (
	ipsecTunnelGWConfigFile   = "ipsec-vpp-tunnel-gw.conf"
	ipsecTunnelPeerConfigFile = "ipsec-vpp-tunnel-peer.conf"
	ipsecTunnelGWSSHAddrFile  = zeRunDir + "/" + ipsecTunnelGWConfigFile + "/ssh.addr"

	// ipsecTunnelPortsFile holds the commands that VPP runs as it starts.
	ipsecTunnelPortsFile = "ipsec-tunnel-ports.cli"
	ipsecTunnelStateWait = 30 * time.Second

	// The bridge between VPP and the peer has a namespace of its own.
	ipsecTunnelNSWire     = "ipsec-wire"
	ipsecTunnelWireIf     = "ipsec-wire0"
	ipsecTunnelWireBridge = "ipsec-br"
	// ipMaster is the word of ip(8) that names the bridge of a link.
	ipMaster = "master"

	ipsecTunnelNSLan      = "ipsec-lan"
	ipsecTunnelNSPeer     = "ipsec-peer"
	ipsecTunnelLanHostIf  = "ipsec-lan0"
	ipsecTunnelWanHostIf  = "ipsec-wan0"
	ipsecTunnelDstHostIf  = "ipsec-dst0"
	ipsecTunnelLanVPPIf   = "tap51"
	ipsecTunnelWanVPPIf   = "tap52"
	ipsecTunnelLanSubnet  = "10.151.1.0/24"
	ipsecTunnelLanVPPAddr = "10.151.1.1"
	ipsecTunnelLanHostIP  = "10.151.1.2"
	ipsecTunnelPeerSubnet = "10.151.2.0/24"
	ipsecTunnelPeerDstIP  = "10.151.2.2"
	ipsecTunnelGWAddr     = "192.0.2.1"
	ipsecTunnelPeerAddr   = "192.0.2.2"

	ipsecTunnelGWPeerName     = "branch-1"
	ipsecTunnelRemotePeerName = "vpp-gw"
	ipsecTunnelPSK            = "vpp-tunnel-evidence-psk" //nolint:gosec // G101: synthetic test fixture PSK for an isolated container tunnel (secret-scan: allow)

	ipsecTunnelPingCount       = 5
	ipsecTunnelPingCountStr    = "5"
	ipsecTunnelPingWaitSeconds = "2"
	ipsecTunnelEstablishWait   = 30 * time.Second
	ipsecTunnelEnvLogIKE       = "ZE_LOG_IKE"

	ipsecTunnelShowCmd                = "show vpn ipsec | json"
	ipsecTunnelShowDataplaneSACmd     = "show vpn ipsec dataplane sa | json"
	ipsecTunnelShowDataplanePolicyCmd = "show vpn ipsec dataplane policy | json"
	ipsecTunnelShowDataplaneDriftCmd  = "show vpn ipsec dataplane drift | json"
	ipsecTunnelShowIPsecAllCmd        = "show ipsec all"

	ipsecTunnelCheckInstall  = "ikev2-vpp-sa-install"
	ipsecTunnelCheckZeroXFRM = "zero-kernel-xfrm"
	ipsecTunnelCheckTraffic  = "vpp-esp-traffic"
	ipsecTunnelCheckReadback = "cli-dataplane-readback"

	ipsecTunnelDirOut        = "out"
	ipsecTunnelDirIn         = "in"
	ipsecTunnelActionProtect = "protect"
	ipsecTunnelActionBypass  = "bypass"
	ipsecTunnelRoleChildSA   = "child-sa"
	ipsecTunnelRoleIKEBypass = "ike-bypass"
	ipsecTunnelRoleEncap     = "tunnel-encap-bypass"
	ipsecTunnelProtoESP      = "esp"
	ipsecTunnelModeTunnel    = "tunnel"
	ipsecTunnelPort500       = "500"
	ipsecTunnelPort4500      = "4500"
	ipsecTunnelPortAny       = "any"
	ipsecTunnelJSONNull      = "null"
	ipsecTunnelXFRMWord      = "xfrm"
	ipsecTunnelStateWord     = "state"
	ipsecTunnelPolicyWord    = "policy"
	ipsecTunnelActionProtStr = "action protect"
	ipsecTunnelActionBypStr  = "action bypass"
)

var (
	ipsecTunnelXFRMSrcDstRe  = regexp.MustCompile(`^src\s+(\S+)\s+dst\s+(\S+)`)
	ipsecTunnelXFRMSPIRe     = regexp.MustCompile(`\bspi\s+0x([0-9a-fA-F]+)\b`)
	ipsecTunnelXFRMBytesRe   = regexp.MustCompile(`(\d+)\(bytes\)`)
	ipsecTunnelXFRMPacketsRe = regexp.MustCompile(`(\d+)\(packets\)`)
	vppSALineRe              = regexp.MustCompile(`^\s*\[(\d+)\] sa \d+ `)
	ipsecTunnelPingRecvRe    = regexp.MustCompile(`(\d+)\s+packets transmitted,\s+(\d+)\s+(?:packets\s+)?received`)
)

// ipsecTunnelShowSA holds the parsed established peer and Child SA summary from
// `show vpn ipsec | json`.
type ipsecTunnelShowSA struct {
	PeerName      string
	State         string
	InboundSPI    uint32
	OutboundSPI   uint32
	CountersKnown bool
	PacketsIn     uint64
	PacketsOut    uint64
	BytesIn       uint64
	BytesOut      uint64
}

// ipsecTunnelDataplaneSA holds one decoded SA row from
// `show vpn ipsec dataplane sa | json`.
type ipsecTunnelDataplaneSA struct {
	SPI         uint32          `json:"spi"`
	Src         string          `json:"src"`
	Dst         string          `json:"dst"`
	IfID        uint32          `json:"if-id"`
	Proto       string          `json:"proto"`
	Mode        string          `json:"mode"`
	Direction   string          `json:"direction"`
	Bytes       *uint64         `json:"bytes"`
	Packets     *uint64         `json:"packets"`
	BytesHard   json.RawMessage `json:"bytes-hard"`
	PacketsHard json.RawMessage `json:"packets-hard"`
}

// ipsecTunnelDataplanePolicy holds one decoded policy row from
// `show vpn ipsec dataplane policy | json`.
type ipsecTunnelDataplanePolicy struct {
	Src        string `json:"src"`
	Dst        string `json:"dst"`
	SrcPort    string `json:"src-port"`
	DstPort    string `json:"dst-port"`
	Direction  string `json:"direction"`
	UpperProto uint8  `json:"upper-proto"`
	IfID       uint32 `json:"if-id"`
	IfIndex    int    `json:"if-index"`
	SPD        string `json:"spd"`
	Role       string `json:"role"`
	Action     string `json:"action"`
	Mode       string `json:"mode"`
	TunnelSrc  string `json:"tunnel-src"`
	TunnelDst  string `json:"tunnel-dst"`
	// Priority is nil when the row has none, because 0 is a priority.
	Priority *int64 `json:"priority"`
}

type peerXFRMSAKey struct {
	src string
	dst string
	spi uint32
}

type peerXFRMCounters struct {
	bytes   uint64
	packets uint64
}

// vppIPsecTunnelGWConfig renders the Ze #1 (VPP gateway initiator)
// configuration for ipsec-vpp-tunnel with zero test override hooks.
func vppIPsecTunnelGWConfig(loginBlock string) string {
	return vppIPsecTunnelGWConfigWith(vppIPsecTunnelGWVPN(), loginBlock)
}

// vppIPsecTunnelGWConfigWith renders that configuration around the vpn block, which
// may be empty. Ze starts VPP, and VPP makes the ports as it starts.
func vppIPsecTunnelGWConfigWith(vpn, loginBlock string) string {
	var tb textbuf.Buffer
	tb.Str(bgpManagedVPPBlockWithPorts(vppMount+"/"+ipsecTunnelPortsFile, "", "vpp { }"))
	tb.Str(bgpInterfaces(
		bgpEntry("ethernet", ipsecTunnelLanVPPIf, bgpUnit("", ipsecTunnelLanVPPAddr+"/24")),
		bgpEntry("ethernet", ipsecTunnelWanVPPIf, bgpUnit("", ipsecTunnelGWAddr+"/24")),
	))
	renderStaticFIBRoutes(&tb, []vppStaticRoute{{prefix: ipsecTunnelPeerSubnet, nextHops: []string{ipsecTunnelPeerAddr}}})
	return tb.Byte('\n').Str(vpn).Str(loginBlock).String()
}

// vppIPsecTunnelGWVPN renders the vpn block of Ze #1, for each scenario that sets up
// this tunnel.
func vppIPsecTunnelGWVPN() string {
	return vppIPsecTunnelGWVPNWith(vppIPsecTunnelGWPeer())
}

// vppIPsecTunnelGWVPNWith renders the vpn block around blocks: the site-to-site block,
// unless the configuration has no peer, and the `vpn ipsec policy` blocks.
func vppIPsecTunnelGWVPNWith(blocks string) string {
	var tb textbuf.Buffer
	tb.Str(`vpn {
    ipsec {
        backend vpp;
        interface `).Str(ipsecTunnelWanVPPIf).Str(`;
        unmatched `).Str(ipsecTunnelUnmatched).Str(`;
        application-override allow;
        ike-group IKE-VPP {
            key-exchange ikev2;
            lifetime 28800;
            proposal 1 {
                encryption aes256gcm;
                hash sha256;
                dh-group 14;
            }
        }
        esp-group ESP-VPP {
            lifetime 3600;
            pfs disable;
            proposal 1 {
                encryption aes256gcm;
            }
        }
`).Str(blocks).Str(`    }
}
`)
	return tb.String()
}

// vppIPsecTunnelGWPeer renders the site-to-site block of Ze #1.
func vppIPsecTunnelGWPeer() string {
	var tb textbuf.Buffer
	tb.Str(`        site-to-site {
            peer `).Str(ipsecTunnelGWPeerName).Str(` {
                ike-group IKE-VPP;
                esp-group ESP-VPP;
                connection-type initiate;
                local-address `).Str(ipsecTunnelGWAddr).Str(`;
                remote-address `).Str(ipsecTunnelPeerAddr).Str(`;
                icmp-error-check false;
                authentication {
                    mode pre-shared-secret;
                    local-id `).Quoted(ipsecTunnelGWAddr).Str(`;
                    remote-id `).Quoted(ipsecTunnelPeerAddr).Str(`;
                    pre-shared-secret `).Quoted(ipsecTunnelPSK).Str(`;
                }
                traffic-selector 1 {
                    local {
                        prefix `).Str(ipsecTunnelLanSubnet).Str(`;
                    }
                    remote {
                        prefix `).Str(ipsecTunnelPeerSubnet).Str(`;
                    }
                }
            }
        }
`)
	return tb.String()
}

// vppIPsecTunnelPeerConfig renders the Ze #2 (kernel XFRM responder in
// ipsec-peer netns) configuration for ipsec-vpp-tunnel with zero test overrides.
func vppIPsecTunnelPeerConfig() string {
	var tb textbuf.Buffer
	tb.Str(`interface {
    backend kernel;
}

vpn {
    ipsec {
        backend kernel;
        unmatched bypass;
        application-override allow;
        ike-group IKE-PEER {
            key-exchange ikev2;
            lifetime 28800;
            proposal 1 {
                encryption aes256gcm;
                hash sha256;
                dh-group 14;
            }
        }
        esp-group ESP-PEER {
            lifetime 3600;
            pfs disable;
            proposal 1 {
                encryption aes256gcm;
            }
        }
        site-to-site {
            peer `).Str(ipsecTunnelRemotePeerName).Str(` {
                ike-group IKE-PEER;
                esp-group ESP-PEER;
                connection-type respond;
                local-address `).Str(ipsecTunnelPeerAddr).Str(`;
                remote-address `).Str(ipsecTunnelGWAddr).Str(`;
                icmp-error-check false;
                authentication {
                    mode pre-shared-secret;
                    local-id `).Quoted(ipsecTunnelPeerAddr).Str(`;
                    remote-id `).Quoted(ipsecTunnelGWAddr).Str(`;
                    pre-shared-secret `).Quoted(ipsecTunnelPSK).Str(`;
                }
                traffic-selector 1 {
                    local {
                        prefix `).Str(ipsecTunnelPeerSubnet).Str(`;
                    }
                    remote {
                        prefix `).Str(ipsecTunnelLanSubnet).Str(`;
                    }
                }
            }
        }
    }
}
`)
	return tb.String()
}

// ipsecTunnelEnds is the two ze daemons of one tunnel and what was learned about
// them. The caller MUST call stopIPsecTunnelEnds. NOT safe for concurrent use.
type ipsecTunnelEnds struct {
	// wanIndex is the sw_if_index of ipsecTunnelWanVPPIf.
	wanIndex int

	peer     *running
	peerSeen *collector
	gw       *running
	gwSeen   *collector
	// host and port answer the command line of the gateway.
	host string
	port string

	established ipsecTunnelShowSA
}

// runIPsecVPPTunnel executes AC-12a through AC-12d against real VPP v26.06 and
// two concurrent real ze daemons inside the shared evidence container.
func (v *VPP) runIPsecVPPTunnel(container, work string) (VPPScenarioReport, error) {
	defer v.removeIPsecTunnelNamespaces(container)
	ends := &ipsecTunnelEnds{}
	defer v.stopIPsecTunnelEnds(ends)
	if err := v.startIPsecTunnelLab(container, work, ends); err != nil {
		return VPPScenarioReport{}, err
	}

	checks, err := v.proveIPsecTunnel(container, ends)
	if err != nil {
		return VPPScenarioReport{}, err
	}
	if !vppChecksPass(checks) {
		return finishVPPScenario(VPPScenarioIPsecVPPTunnel, checks), nil
	}

	// AC-12d: Ze #1 takes every SA and SPD entry of its own out of VPP.
	end, err := v.proveIPsecTunnelEnd(container, ends)
	if err != nil {
		return VPPScenarioReport{}, err
	}
	return finishVPPScenario(VPPScenarioIPsecVPPTunnel, append(checks, end...)), nil
}

// startIPsecTunnelLab makes the peer first, because it needs nothing of VPP. Then it
// starts ze, which starts VPP, and plugs in the cables that VPP made.
func (v *VPP) startIPsecTunnelLab(container, work string, ends *ipsecTunnelEnds) error {
	if err := os.WriteFile(filepath.Join(work, ipsecTunnelPortsFile), []byte(ipsecTunnelPortsCLI()), 0o600); err != nil {
		return err
	}
	if err := v.runLinkCommands(container, ipsecTunnelFarLinks()); err != nil {
		return err
	}
	if err := v.startIPsecTunnelPeer(container, work, ends); err != nil {
		return err
	}
	if err := v.startIPsecTunnelGateway(container, work, ends, vppIPsecTunnelGWConfig); err != nil {
		return errors.Join(err, errors.New(v.managedVPPLogTail(container)))
	}
	return v.plugInIPsecTunnelCables(container, ends, ipsecTunnelCableLinks())
}

// plugInIPsecTunnelCables waits for the ports of VPP, runs links, and learns the index
// of the WAN port.
func (v *VPP) plugInIPsecTunnelCables(container string, ends *ipsecTunnelEnds, links [][]string) error {
	if err := v.awaitContainerCommand(container, "VPP makes its ports", "ip", ipLink, ipShow, ipDev, ipsecTunnelWanHostIf); err != nil {
		return err
	}
	if err := v.runLinkCommands(container, links); err != nil {
		return err
	}
	interfaces, err := v.query(container, "show interface")
	if err != nil {
		return err
	}
	ends.wanIndex, err = parseVPPInterfaceIndex(interfaces, ipsecTunnelWanVPPIf)
	return err
}

// managedVPPLogTail answers the end of the log of the VPP that ze started.
func (v *VPP) managedVPPLogTail(container string) string {
	text, _ := v.containerText(container, "tail", "-n", "60", vppManagedLogDir+"/vpp.log")
	return "the log of VPP:\n" + text
}

// awaitContainerCommand runs argv until it succeeds or ipsecTunnelStateWait ends.
func (v *VPP) awaitContainerCommand(container, what string, argv ...string) error {
	deadline := time.Now().Add(ipsecTunnelStateWait)
	for {
		text, ok := v.containerText(container, argv...)
		if ok {
			return nil
		}
		if err := v.ctx.Err(); err != nil {
			return err
		}
		if !time.Now().Before(deadline) {
			return errors.New(tbDetail(what, ": not after ", ipsecTunnelStateWait.String(), ": ", strings.TrimSpace(text)))
		}
		time.Sleep(vppQueryPoll)
	}
}

// startIPsecTunnelPeer starts Ze #2, the responder on the Linux kernel, in its
// network namespace, which MUST exist.
func (v *VPP) startIPsecTunnelPeer(container, work string, ends *ipsecTunnelEnds) error {
	if err := v.writeConfig(work, ipsecTunnelPeerConfigFile, vppIPsecTunnelPeerConfig()); err != nil {
		return err
	}
	daemon, seen, err := v.startNetnsEvidenceDaemon(container, ipsecTunnelNSPeer, ipsecTunnelPeerConfigFile, nil)
	if err != nil {
		return err
	}
	ends.peer, ends.peerSeen = daemon, seen
	return nil
}

// startIPsecTunnelGateway starts Ze #1 on the configuration that config renders
// around the login block, and learns where its command line answers.
func (v *VPP) startIPsecTunnelGateway(container, work string, ends *ipsecTunnelEnds, config func(login string) string) error {
	login, err := v.vppShowLogin(container)
	if err != nil {
		return err
	}
	if err := v.writeConfig(work, ipsecTunnelGWConfigFile, config(login)); err != nil {
		return err
	}
	_, _ = v.containerText(container, "rm", "-f", ipsecTunnelGWSSHAddrFile)

	daemon, seen, err := v.startEvidenceDaemonWithEnv(container, ipsecTunnelGWConfigFile, 0, []interoplab.EnvironmentVariable{
		{Name: vppSSHEphemeralEnv, Value: ipsecTunnelGWSSHAddrFile},
		{Name: ipsecTunnelEnvLogIKE, Value: zeLogDebug},
		{Name: fwWaitEnvLogIface, Value: zeLogDebug},
	})
	if err != nil {
		return err
	}
	ends.gw, ends.gwSeen = daemon, seen
	ends.host, ends.port, err = v.awaitContainerAddress(container, ipsecTunnelGWSSHAddrFile)
	return err
}

// stopIPsecTunnelEnds stops each daemon that still runs, the gateway first.
func (v *VPP) stopIPsecTunnelEnds(ends *ipsecTunnelEnds) {
	if ends.gw != nil {
		v.stopVPPProcess(ends.gw, ends.gwSeen)
		ends.gw = nil
	}
	if ends.peer != nil {
		v.stopVPPProcess(ends.peer, ends.peerSeen)
		ends.peer = nil
	}
}

// proveIPsecTunnel runs the checks of a tunnel that both ends are to set up. It
// stops at the first one that fails, which is then the last check it answers.
func (v *VPP) proveIPsecTunnel(container string, ends *ipsecTunnelEnds) ([]VPPCheck, error) {
	checks := make([]VPPCheck, 0, 5)

	// AC-12a (part 1): real IKEv2 establishes and programs VPP SAD + tap52 SPD.
	established, installCheck, err := v.verifyIPsecTunnelInstall(container, ends.host, ends.port, ends.gwSeen, ends.peerSeen)
	if err != nil {
		return nil, err
	}
	checks = append(checks, installCheck)
	if installCheck.Verdict != VPPProofPass {
		return checks, nil
	}
	ends.established = established

	// AC-12a (part 2): zero Linux XFRM state or policy in Ze #1's default netns.
	zeroXFRMCheck, err := v.verifyIPsecTunnelZeroDefaultXFRM(container, ends.gwSeen)
	if err != nil {
		return nil, err
	}
	checks = append(checks, zeroXFRMCheck)
	if zeroXFRMCheck.Verdict != VPPProofPass {
		return checks, nil
	}

	// AC-12b: 5/5 encrypted ICMP echoes advance both VPP SAs and both peer XFRM SAs.
	trafficCheck, err := v.verifyIPsecTunnelTraffic(container, established, ends.gwSeen, ends.peerSeen)
	if err != nil {
		return nil, err
	}
	checks = append(checks, trafficCheck)
	if trafficCheck.Verdict != VPPProofPass {
		return checks, nil
	}

	// AC-12c: live Ze #1 CLI readback of show vpn ipsec and dataplane sa/policy/drift.
	return append(checks, v.verifyIPsecTunnelReadback(container, ends.host, ends.port, established, ends.wanIndex, ends.gwSeen)), nil
}

// vppChecksPass reports whether there are checks and every one passed.
func vppChecksPass(checks []VPPCheck) bool {
	return finishVPPScenario("", checks).Verdict == VPPProofPass
}

// ipsecTunnelPortsCLI is what VPP runs as it starts. Its ports are TAP devices.
func ipsecTunnelPortsCLI() string {
	return joined("create tap id 51 host-if-name ", ipsecTunnelLanHostIf, "\n",
		"create tap id 52 host-if-name ", ipsecTunnelWanHostIf, "\n")
}

// ipsecTunnelFarLinks makes the three namespaces, the cable from the bridge to the
// peer, and the addresses of the peer.
func ipsecTunnelFarLinks() [][]string {
	return slices.Concat([][]string{
		{"ip", ipNetns, ipAdd, ipsecTunnelNSLan},
		{"ip", ipNetns, ipAdd, ipsecTunnelNSPeer},
		{"ip", ipNetns, ipAdd, ipsecTunnelNSWire},
		{"ip", ipLink, ipAdd, ipsecTunnelWireIf, ipNetns, ipsecTunnelNSWire, ipType, fwWaitIPVeth,
			ipPeer, ipName, ipsecTunnelWanHostIf, ipNetns, ipsecTunnelNSPeer},
		{"ip", "-n", ipsecTunnelNSWire, ipLink, ipAdd, ipsecTunnelWireBridge, ipType, "bridge"},
		{"ip", "-n", ipsecTunnelNSWire, ipLink, ipSet, ipsecTunnelWireIf, ipMaster, ipsecTunnelWireBridge},
		{"ip", "-n", ipsecTunnelNSWire, ipLink, ipSet, ipsecTunnelWireIf, "up"},
		{"ip", "-n", ipsecTunnelNSWire, ipLink, ipSet, ipsecTunnelWireBridge, "up"},
	}, ipsecTunnelPeerLinks())
}

// ipsecTunnelCableLinks plugs VPP's WAN cable into the bridge and its LAN cable into
// the namespace of the LAN host.
func ipsecTunnelCableLinks() [][]string {
	return slices.Concat([][]string{
		{"ip", ipLink, ipSet, ipsecTunnelWanHostIf, ipNetns, ipsecTunnelNSWire},
		{"ip", "-n", ipsecTunnelNSWire, ipLink, ipSet, ipsecTunnelWanHostIf, ipMaster, ipsecTunnelWireBridge},
		{"ip", "-n", ipsecTunnelNSWire, ipLink, ipSet, ipsecTunnelWanHostIf, "up"},
	}, ipsecTunnelLanLinks())
}

// ipsecTunnelLanLinks moves the LAN end of VPP's tap51 into its namespace, and
// gives it its address and its route.
func ipsecTunnelLanLinks() [][]string {
	return [][]string{
		{"ip", ipLink, ipSet, ipsecTunnelLanHostIf, ipNetns, ipsecTunnelNSLan},
		{"ip", "-n", ipsecTunnelNSLan, ipLink, ipSet, "lo", "up"},
		{"ip", "-n", ipsecTunnelNSLan, ipAddr, fwWaitIPReplace, ipsecTunnelLanHostIP + "/24", ipDev, ipsecTunnelLanHostIf},
		{"ip", "-n", ipsecTunnelNSLan, ipLink, ipSet, ipsecTunnelLanHostIf, "up"},
		{"ip", "-n", ipsecTunnelNSLan, fwWaitIPRoute, fwWaitIPReplace, "0.0.0.0/0", fwWaitIPVia, ipsecTunnelLanVPPAddr, ipDev, ipsecTunnelLanHostIf},
	}
}

// ipsecTunnelPeerLinks configures the peer's namespace, which MUST hold the
// device ipsecTunnelWanHostIf already.
func ipsecTunnelPeerLinks() [][]string {
	return [][]string{
		{"ip", "-n", ipsecTunnelNSPeer, ipLink, ipSet, "lo", "up"},
		{"ip", "-n", ipsecTunnelNSPeer, ipAddr, fwWaitIPReplace, ipsecTunnelPeerAddr + "/24", ipDev, ipsecTunnelWanHostIf},
		{"ip", "-n", ipsecTunnelNSPeer, ipLink, ipSet, ipsecTunnelWanHostIf, "up"},
		{"ip", "-n", ipsecTunnelNSPeer, ipLink, ipAdd, ipsecTunnelDstHostIf, ipType, "dummy"},
		{"ip", "-n", ipsecTunnelNSPeer, ipAddr, fwWaitIPReplace, ipsecTunnelPeerDstIP + "/24", ipDev, ipsecTunnelDstHostIf},
		{"ip", "-n", ipsecTunnelNSPeer, ipLink, ipSet, ipsecTunnelDstHostIf, "up"},
		{"ip", "-n", ipsecTunnelNSPeer, fwWaitIPRoute, fwWaitIPReplace, ipsecTunnelLanSubnet, fwWaitIPVia, ipsecTunnelGWAddr, ipDev, ipsecTunnelWanHostIf},
	}
}

// runLinkCommands runs the commands in order and stops at the first that fails.
func (v *VPP) runLinkCommands(container string, commands [][]string) error {
	for _, command := range commands {
		if out, ok := v.containerText(container, command...); !ok {
			return errors.New(tbDetail("configure IPsec tunnel link (", strings.Join(command, " "), "): ", out))
		}
	}
	return nil
}

// removeIPsecTunnelNamespaces removes the namespaces of ipsecTunnelFarLinks, and with
// them the links inside. The TAP devices end with VPP.
func (v *VPP) removeIPsecTunnelNamespaces(container string) {
	for _, namespace := range []string{ipsecTunnelNSLan, ipsecTunnelNSPeer, ipsecTunnelNSWire} {
		_, _ = v.containerText(container, "ip", ipNetns, fwWaitIPDel, namespace)
	}
}

// startNetnsEvidenceDaemon starts a ze evidence daemon inside netns with its
// own private ZE_CONFIG_DIR and an anchored pkill signal hook so stopping it
// never matches any sibling daemon in another namespace.
func (v *VPP) startNetnsEvidenceDaemon(
	container, netns, configFile string,
	extra []interoplab.EnvironmentVariable,
) (*running, *collector, error) {
	if err := v.checkDaemonsStopped(); err != nil {
		return nil, nil, err
	}
	if err := v.stageConfig(container, configFile); err != nil {
		return nil, nil, err
	}
	seen := newCollector(vppDaemonReadyLine, vppReloadCompleteLine, vppReloadErrorLine)
	config := filepath.Join(zeRunDir, configFile, "ze.conf")
	zeCmd := []string{v.daemonBinary(), zeStartSubcmd, config}
	execCmd := make([]string, 0, 4+len(zeCmd))
	execCmd = append(execCmd, "ip", ipNetns, fwWaitIPExec, netns)
	execCmd = append(execCmd, zeCmd...)

	environ := make([]interoplab.EnvironmentVariable, 0, 3+len(extra))
	environ = append(environ,
		interoplab.EnvironmentVariable{Name: ipsecTunnelEnvLogIKE, Value: zeLogDebug},
		interoplab.EnvironmentVariable{Name: fwWaitEnvLogIface, Value: zeLogDebug},
		interoplab.EnvironmentVariable{Name: zeConfigDirVariable, Value: filepath.Dir(config)},
	)
	environ = append(environ, extra...)

	spec := interoplab.ContainerExec{
		Container:   container,
		Command:     execCmd,
		Environment: environ,
		Interactive: true,
	}
	daemon, err := startWatchedExec(v.ctx, v.Docker, spec, "ze-peer> ", seen, v.Progress)
	if err != nil {
		return nil, nil, err
	}
	// ip netns exec calls execvp directly, so /proc/<pid>/cmdline of the running
	// daemon is zeCmd (distinct from Ze #1 by its private configFile path).
	pattern := "^" + regexp.QuoteMeta(strings.Join(zeCmd, " ")) + "$"
	daemon.signal = func(signal syscall.Signal) error {
		var sigBuf textbuf.Buffer
		_, err := v.Docker.ExecAttached(context.WithoutCancel(v.ctx), interoplab.ContainerExec{
			Container: container,
			Command:   []string{pkillProgram, sigBuf.Byte('-').Int(int64(signal)).String(), "-f", pattern},
			Timeout:   stopGrace,
		})
		return err
	}
	if !await(seen, vppDaemonReadyLine, daemon, v.vppApplyWait()) {
		v.stopVPPProcess(daemon, seen)
		return nil, nil, errors.New("netns VPP evidence daemon did not become ready: " + strings.Join(seen.tailLines(), "\n"))
	}
	return daemon, seen, nil
}

// queryIPsecTunnelCLI executes one `ze cli -c <cmd>` query against Ze #1 over
// its ephemeral SSH listener and returns trimmed stdout.
func (v *VPP) queryIPsecTunnelCLI(container, host, port, cmd string) (string, error) {
	var stdout, stderr textbuf.Buffer
	_, err := v.Docker.ExecAttached(v.ctx, interoplab.ContainerExec{
		Container: container,
		Command:   []string{v.daemonBinary(), telCLISubcmd, "-c", cmd},
		Environment: []interoplab.EnvironmentVariable{
			{Name: fwWaitEnvSSHHost, Value: host},
			{Name: fwWaitEnvSSHPort, Value: port},
			{Name: fwWaitEnvSSHUser, Value: vppShowUser},
			{Name: fwWaitEnvSSHPass, Value: vppShowCredential},
			{Name: zeConfigDirVariable, Value: filepath.Join(zeRunDir, ipsecTunnelGWConfigFile)},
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

func (v *VPP) verifyIPsecTunnelInstall(
	container, host, port string,
	gwSeen, peerSeen *collector,
) (ipsecTunnelShowSA, VPPCheck, error) {
	deadline := time.Now().Add(ipsecTunnelEstablishWait)
	var established ipsecTunnelShowSA
	var lastRaw, lastErr string
	for {
		raw, err := v.queryIPsecTunnelCLI(container, host, port, ipsecTunnelShowCmd)
		if err != nil {
			lastRaw = raw
			lastErr = err.Error()
		} else {
			parsed, parseErr := parseIPsecTunnelShowJSON([]byte(raw), ipsecTunnelGWPeerName, false, 0)
			if parseErr == nil {
				established = parsed
				break
			}
			lastRaw = raw
			lastErr = parseErr.Error()
		}
		if !time.Now().Before(deadline) {
			evidence := tbDetail(lastRaw, "\n--- ze-peer log tail ---\n", strings.Join(peerSeen.tailLines(), "\n"))
			return ipsecTunnelShowSA{}, failVPPCheck(ipsecTunnelCheckInstall,
				tbDetail("peer ", ipsecTunnelGWPeerName, " did not establish Child SA within ",
					ipsecTunnelEstablishWait.String(), ": ", lastErr),
				evidence, gwSeen), nil
		}
		time.Sleep(vppQueryPoll)
	}

	saSummary, err := v.query(container, vppShowIPsecSACmd)
	if err != nil {
		return ipsecTunnelShowSA{}, VPPCheck{}, err
	}
	outIdx, err := findVPPSAIndexBySPI(saSummary, established.OutboundSPI)
	if err != nil {
		return ipsecTunnelShowSA{}, failVPPCheck(ipsecTunnelCheckInstall,
			tbDetail("outbound VPP SA lookup failed: ", err.Error()), saSummary, gwSeen), nil
	}
	inIdx, err := findVPPSAIndexBySPI(saSummary, established.InboundSPI)
	if err != nil {
		return ipsecTunnelShowSA{}, failVPPCheck(ipsecTunnelCheckInstall,
			tbDetail("inbound VPP SA lookup failed: ", err.Error()), saSummary, gwSeen), nil
	}

	allOut, err := v.query(container, ipsecTunnelShowIPsecAllCmd)
	if err != nil {
		return ipsecTunnelShowSA{}, VPPCheck{}, err
	}
	if fault := vppIPsecTunnelSPDFault(allOut, ipsecTunnelWanVPPIf); fault != "" {
		return ipsecTunnelShowSA{}, failVPPCheck(ipsecTunnelCheckInstall, fault, allOut, gwSeen), nil
	}

	var detail textbuf.Buffer
	detail.Str("IKEv2 established ").Str(ipsecTunnelGWPeerName).
		Str(" and installed VPP outbound SA [").Str(outIdx).Str("] spi ").Uint32(established.OutboundSPI).
		Str(" and inbound SA [").Str(inIdx).Str("] spi ").Uint32(established.InboundSPI).
		Str(" with ").Str(ipsecTunnelWanVPPIf).Str(" SPD PROTECT and IKE BYPASS policies")
	return established, passVPPCheck(ipsecTunnelCheckInstall, detail.String(), tailLines(saSummary)...), nil
}

func (v *VPP) verifyIPsecTunnelZeroDefaultXFRM(container string, gwSeen *collector) (VPPCheck, error) {
	stateOut, ok := v.containerText(container, "ip", ipsecTunnelXFRMWord, ipsecTunnelStateWord)
	if !ok {
		return VPPCheck{}, errors.New(tbDetail("query default-netns ip xfrm state failed: ", stateOut))
	}
	policyOut, ok := v.containerText(container, "ip", ipsecTunnelXFRMWord, ipsecTunnelPolicyWord)
	if !ok {
		return VPPCheck{}, errors.New(tbDetail("query default-netns ip xfrm policy failed: ", policyOut))
	}
	if fault := defaultNetnsXFRMFault(stateOut, policyOut); fault != "" {
		return failVPPCheck(ipsecTunnelCheckZeroXFRM, fault, tbDetail("state:\n", stateOut, "\npolicy:\n", policyOut), gwSeen), nil
	}
	return passVPPCheck(ipsecTunnelCheckZeroXFRM,
		"Ze #1 default namespace holds zero Linux XFRM states and zero Linux XFRM policies"), nil
}

func (v *VPP) verifyIPsecTunnelTraffic(
	container string,
	established ipsecTunnelShowSA,
	gwSeen, peerSeen *collector,
) (VPPCheck, error) {
	pingOut, pingOK := v.containerText(container, "ip", ipNetns, fwWaitIPExec, ipsecTunnelNSLan,
		pingProgram, "-c", ipsecTunnelPingCountStr, "-W", ipsecTunnelPingWaitSeconds, ipsecTunnelPeerDstIP)
	// refuse-by-default: guards runIPsecVPPTunnel -- a non-zero ping exit is reported as a failed VPPCheck (VPPProofFail) rather than an operating error
	if !pingOK {
		diag := v.ipsecTunnelTrafficDiagnostics(container)
		evidence := tbDetail(pingOut, "\n--- diagnostics ---\n", diag)
		return failVPPCheck(ipsecTunnelCheckTraffic,
			tbDetail("encrypted ping from ", ipsecTunnelLanHostIP, " to ", ipsecTunnelPeerDstIP, " failed"),
			evidence, gwSeen), nil
	}
	received, err := parsePingReceivedCount(pingOut)
	if err != nil {
		return failVPPCheck(ipsecTunnelCheckTraffic, err.Error(), pingOut, gwSeen), nil
	}
	if received != ipsecTunnelPingCount {
		var tb textbuf.Buffer
		return failVPPCheck(ipsecTunnelCheckTraffic,
			tb.Str("encrypted ping received ").Int(int64(received)).Str(" replies, want ").Int(ipsecTunnelPingCount).String(),
			pingOut, gwSeen), nil
	}

	saSummary, err := v.query(container, vppShowIPsecSACmd)
	if err != nil {
		return VPPCheck{}, err
	}
	outIdx, err := findVPPSAIndexBySPI(saSummary, established.OutboundSPI)
	if err != nil {
		return failVPPCheck(ipsecTunnelCheckTraffic,
			tbDetail("post-traffic outbound VPP SA lookup failed: ", err.Error()), saSummary, gwSeen), nil
	}
	inIdx, err := findVPPSAIndexBySPI(saSummary, established.InboundSPI)
	if err != nil {
		return failVPPCheck(ipsecTunnelCheckTraffic,
			tbDetail("post-traffic inbound VPP SA lookup failed: ", err.Error()), saSummary, gwSeen), nil
	}
	outCounters, outDetail, err := v.readVPPOutboundSACounters(container, outIdx)
	if err != nil {
		if _, isParse := errors.AsType[vppSACounterParseError](err); isParse {
			return failVPPCheck(ipsecTunnelCheckTraffic,
				tbDetail("outbound VPP SA counters unreadable: ", err.Error()), outDetail, gwSeen), nil
		}
		return VPPCheck{}, err
	}
	if outCounters.Packets < ipsecTunnelPingCount {
		var tb textbuf.Buffer
		return failVPPCheck(ipsecTunnelCheckTraffic,
			tb.Str("outbound VPP SA packets=").Uint(outCounters.Packets).Str(", want >= ").Int(ipsecTunnelPingCount).String(),
			outDetail, gwSeen), nil
	}
	if outCounters.Bytes == 0 {
		return failVPPCheck(ipsecTunnelCheckTraffic, "outbound VPP SA bytes counter is 0 after ping", outDetail, gwSeen), nil
	}
	inCounters, inDetail, err := v.readVPPSACounters(container, inIdx)
	if err != nil {
		if _, isParse := errors.AsType[vppSACounterParseError](err); isParse {
			return failVPPCheck(ipsecTunnelCheckTraffic,
				tbDetail("inbound VPP SA counters unreadable: ", err.Error()), inDetail, gwSeen), nil
		}
		return VPPCheck{}, err
	}
	if inCounters.Packets < ipsecTunnelPingCount {
		var tb textbuf.Buffer
		return failVPPCheck(ipsecTunnelCheckTraffic,
			tb.Str("inbound VPP SA packets=").Uint(inCounters.Packets).Str(", want >= ").Int(ipsecTunnelPingCount).String(),
			inDetail, gwSeen), nil
	}
	if inCounters.Bytes == 0 {
		return failVPPCheck(ipsecTunnelCheckTraffic, "inbound VPP SA bytes counter is 0 after ping", inDetail, gwSeen), nil
	}

	peerXFRMOut, ok := v.containerText(container, "ip", ipNetns, fwWaitIPExec, ipsecTunnelNSPeer,
		"ip", "-s", ipsecTunnelXFRMWord, ipsecTunnelStateWord)
	if !ok {
		return VPPCheck{}, errors.New(tbDetail("query ipsec-peer ip -s xfrm state failed: ", peerXFRMOut))
	}
	if err := verifyPeerXFRMCounters(peerXFRMOut, established.OutboundSPI, established.InboundSPI, ipsecTunnelPingCount); err != nil {
		return failVPPCheck(ipsecTunnelCheckTraffic, err.Error(), peerXFRMOut, peerSeen), nil
	}

	var detail textbuf.Buffer
	detail.Str("5/5 encrypted ICMP echoes passed across VPP (out packets=").Uint(outCounters.Packets).
		Str(" bytes=").Uint(outCounters.Bytes).
		Str(", in packets=").Uint(inCounters.Packets).
		Str(" bytes=").Uint(inCounters.Bytes).
		Str(") and ipsec-peer Linux XFRM states")
	return passVPPCheck(ipsecTunnelCheckTraffic, detail.String(), tailLines(peerXFRMOut)...), nil
}

// ipsecTunnelTrafficDiagnostics captures compact VPP SA/error/FIB counters and
// ipsec-peer Linux XFRM state counters when encrypted traffic fails so every
// hop counter fits inside failure evidence without truncation.
func (v *VPP) ipsecTunnelTrafficDiagnostics(container string) string {
	var b textbuf.Buffer
	if out, _ := v.vppctl(container, "show errors"); out != "" {
		b.Str("== show errors ==\n").Str(strings.TrimSpace(out)).Byte('\n')
	}
	summary, _ := v.vppctl(container, vppShowIPsecSACmd)
	for _, saIdx := range vppSAIndexes(summary) {
		out, _ := v.vppctl(container, vppCommand(vppShowIPsecSACmd, saIdx))
		b.Str("== show ipsec sa ").Str(saIdx).Str(" ==\n")
		for line := range strings.SplitSeq(out, "\n") {
			t := strings.TrimSpace(line)
			if keepIPsecSADiagLine(t) {
				b.Str(t).Byte('\n')
			}
		}
	}
	if out, _ := v.vppctl(container, "show ip fib 192.0.2.2"); out != "" {
		b.Str("== show ip fib 192.0.2.2 ==\n").Str(strings.TrimSpace(out)).Byte('\n')
	}
	if out, _ := v.vppctl(container, "show ip neighbors"); out != "" {
		b.Str("== show ip neighbors ==\n").Str(strings.TrimSpace(out)).Byte('\n')
	}
	if out, _ := v.vppctl(container, "show interface"); out != "" {
		b.Str("== show interface ==\n").Str(strings.TrimSpace(out)).Byte('\n')
	}
	if out, _ := v.containerText(container, "ip", ipNetns, fwWaitIPExec, ipsecTunnelNSPeer, catProgram, "/proc/net/snmp"); out != "" {
		b.Str("== peer snmp Ip ==\n")
		for line := range strings.SplitSeq(out, "\n") {
			if strings.HasPrefix(line, "Ip:") {
				b.Str(line).Byte('\n')
			}
		}
	}
	if out, _ := v.containerText(container, "ip", ipNetns, fwWaitIPExec, ipsecTunnelNSPeer, catProgram, "/proc/net/xfrm_stat"); out != "" {
		b.Str("== peer xfrm_stat ==\n")
		for line := range strings.SplitSeq(out, "\n") {
			fields := strings.Fields(line)
			if len(fields) == 2 && fields[1] != "0" {
				b.Str(fields[0]).Byte(' ').Str(fields[1]).Byte('\n')
			}
		}
	}
	return b.String()
}

// vppSAIndexes answers the N of each "[N] sa ..." line of `show ipsec sa`. VPP chooses N,
// and it is not the number that ze gave the SA.
func vppSAIndexes(summary string) []string {
	var indexes []string
	for line := range strings.Lines(summary) {
		if match := vppSALineRe.FindStringSubmatch(line); match != nil {
			indexes = append(indexes, match[1])
		}
	}
	return indexes
}

func keepIPsecSADiagLine(t string) bool {
	if t == "" {
		return false
	}
	if strings.HasPrefix(t, "[") {
		return true
	}
	if strings.Contains(t, "seq ") {
		return true
	}
	if strings.Contains(t, "tx/rx:") {
		return true
	}
	if strings.Contains(t, "table-ID:") {
		return true
	}
	if strings.Contains(t, "tunnel ") {
		return true
	}
	if strings.Contains(t, ":[packets:") && !strings.HasSuffix(t, ":[packets:0]") {
		return true
	}
	return false
}

func (v *VPP) verifyIPsecTunnelReadback(
	container, host, port string,
	established ipsecTunnelShowSA,
	tap52Index int,
	gwSeen *collector,
) VPPCheck {
	rawShow, err := v.queryIPsecTunnelCLI(container, host, port, ipsecTunnelShowCmd)
	if err != nil {
		return failVPPCheck(ipsecTunnelCheckReadback, err.Error(), rawShow, gwSeen)
	}
	showSA, err := parseIPsecTunnelShowJSON([]byte(rawShow), ipsecTunnelGWPeerName, true, ipsecTunnelPingCount)
	if err != nil {
		return failVPPCheck(ipsecTunnelCheckReadback,
			tbDetail("show vpn ipsec readback failed: ", err.Error()), rawShow, gwSeen)
	}
	if showSA.OutboundSPI != established.OutboundSPI {
		return failVPPCheck(ipsecTunnelCheckReadback,
			"show vpn ipsec outbound-spi changed unexpectedly during readback", rawShow, gwSeen)
	}
	if showSA.InboundSPI != established.InboundSPI {
		return failVPPCheck(ipsecTunnelCheckReadback,
			"show vpn ipsec inbound-spi changed unexpectedly during readback", rawShow, gwSeen)
	}

	rawSA, err := v.queryIPsecTunnelCLI(container, host, port, ipsecTunnelShowDataplaneSACmd)
	if err != nil {
		return failVPPCheck(ipsecTunnelCheckReadback, err.Error(), rawSA, gwSeen)
	}
	if _, err := parseIPsecTunnelDataplaneSAJSON([]byte(rawSA), established.OutboundSPI, established.InboundSPI, ipsecTunnelPingCount); err != nil {
		return failVPPCheck(ipsecTunnelCheckReadback,
			tbDetail("show vpn ipsec dataplane sa failed: ", err.Error()), rawSA, gwSeen)
	}

	rawPolicy, err := v.queryIPsecTunnelCLI(container, host, port, ipsecTunnelShowDataplanePolicyCmd)
	if err != nil {
		return failVPPCheck(ipsecTunnelCheckReadback, err.Error(), rawPolicy, gwSeen)
	}
	policies, err := parseIPsecTunnelDataplanePolicyJSON([]byte(rawPolicy), ipsecTunnelWanVPPIf, tap52Index)
	if err != nil {
		return failVPPCheck(ipsecTunnelCheckReadback,
			tbDetail("show vpn ipsec dataplane policy failed: ", err.Error()), rawPolicy, gwSeen)
	}

	rawDrift, err := v.queryIPsecTunnelCLI(container, host, port, ipsecTunnelShowDataplaneDriftCmd)
	if err != nil {
		return failVPPCheck(ipsecTunnelCheckReadback, err.Error(), rawDrift, gwSeen)
	}
	if err := parseIPsecTunnelDataplaneDriftJSON([]byte(rawDrift)); err != nil {
		return failVPPCheck(ipsecTunnelCheckReadback,
			tbDetail("show vpn ipsec dataplane drift failed: ", err.Error()), rawDrift, gwSeen)
	}

	var detail textbuf.Buffer
	detail.Str("live Ze #1 CLI readback verified: show vpn ipsec counters-known=true (in=").
		Uint(showSA.PacketsIn).Str("pkts/").Uint(showSA.BytesIn).
		Str("B, out=").Uint(showSA.PacketsOut).Str("pkts/").Uint(showSA.BytesOut).
		Str("B), dataplane sa reported both VPP SAs with null hard limits, dataplane policy reported ").
		Int(int64(len(policies))).Str(" entries on ").Str(ipsecTunnelWanVPPIf).
		Str(" (if-index ").Int(int64(tap52Index)).Str("), and drift is empty")
	return passVPPCheck(ipsecTunnelCheckReadback, detail.String())
}

// parseIPsecTunnelShowJSON decodes `show vpn ipsec | json` and validates that
// peerName is established with non-zero inbound and outbound Child SA SPIs.
// When requireCounters is true, counters-known must be true, packets-in and
// packets-out must be >= minPackets, and bytes-in and bytes-out must be > 0.
func parseIPsecTunnelShowJSON(data []byte, peerName string, requireCounters bool, minPackets uint64) (ipsecTunnelShowSA, error) {
	type childPayload struct {
		InboundSPI    uint32  `json:"inbound-spi"`
		OutboundSPI   uint32  `json:"outbound-spi"`
		CountersKnown bool    `json:"counters-known"`
		PacketsIn     *uint64 `json:"packets-in"`
		PacketsOut    *uint64 `json:"packets-out"`
		BytesIn       *uint64 `json:"bytes-in"`
		BytesOut      *uint64 `json:"bytes-out"`
	}
	type saPayload struct {
		PeerName string        `json:"peer-name"`
		State    string        `json:"state"`
		ChildSA  *childPayload `json:"child-sa"`
	}
	var rows []saPayload
	if err := json.Unmarshal(data, &rows); err != nil {
		return ipsecTunnelShowSA{}, fmt.Errorf("decode show vpn ipsec JSON: %w", err)
	}
	if rows == nil {
		return ipsecTunnelShowSA{}, errors.New("show vpn ipsec JSON must be an array, not null")
	}

	var matched *saPayload
	for i := range rows {
		if rows[i].PeerName != peerName {
			continue
		}
		if matched != nil {
			return ipsecTunnelShowSA{}, errors.New(tbDetail("show vpn ipsec JSON lists multiple entries for peer ", peerName))
		}
		matched = &rows[i]
	}
	if matched == nil {
		return ipsecTunnelShowSA{}, errors.New(tbDetail("show vpn ipsec JSON has no entry for peer ", peerName))
	}
	if matched.State != "established" {
		return ipsecTunnelShowSA{}, errors.New(tbDetail("peer ", peerName, " state is ", matched.State, ", want established"))
	}
	if matched.ChildSA == nil {
		return ipsecTunnelShowSA{}, errors.New(tbDetail("peer ", peerName, " has no child-sa object"))
	}
	if matched.ChildSA.InboundSPI == 0 {
		return ipsecTunnelShowSA{}, errors.New(tbDetail("peer ", peerName, " child-sa has zero inbound-spi"))
	}
	if matched.ChildSA.OutboundSPI == 0 {
		return ipsecTunnelShowSA{}, errors.New(tbDetail("peer ", peerName, " child-sa has zero outbound-spi"))
	}

	out := ipsecTunnelShowSA{
		PeerName:      matched.PeerName,
		State:         matched.State,
		InboundSPI:    matched.ChildSA.InboundSPI,
		OutboundSPI:   matched.ChildSA.OutboundSPI,
		CountersKnown: matched.ChildSA.CountersKnown,
	}
	if matched.ChildSA.PacketsIn != nil {
		out.PacketsIn = *matched.ChildSA.PacketsIn
	}
	if matched.ChildSA.PacketsOut != nil {
		out.PacketsOut = *matched.ChildSA.PacketsOut
	}
	if matched.ChildSA.BytesIn != nil {
		out.BytesIn = *matched.ChildSA.BytesIn
	}
	if matched.ChildSA.BytesOut != nil {
		out.BytesOut = *matched.ChildSA.BytesOut
	}

	if !requireCounters {
		return out, nil
	}
	if !matched.ChildSA.CountersKnown {
		return ipsecTunnelShowSA{}, errors.New(tbDetail("peer ", peerName, " reports counters-known=false"))
	}
	if matched.ChildSA.PacketsIn == nil {
		return ipsecTunnelShowSA{}, errors.New(tbDetail("peer ", peerName, " reports null packets-in"))
	}
	if matched.ChildSA.PacketsOut == nil {
		return ipsecTunnelShowSA{}, errors.New(tbDetail("peer ", peerName, " reports null packets-out"))
	}
	if matched.ChildSA.BytesIn == nil {
		return ipsecTunnelShowSA{}, errors.New(tbDetail("peer ", peerName, " reports null bytes-in"))
	}
	if matched.ChildSA.BytesOut == nil {
		return ipsecTunnelShowSA{}, errors.New(tbDetail("peer ", peerName, " reports null bytes-out"))
	}
	if out.PacketsIn < minPackets {
		var tb textbuf.Buffer
		return ipsecTunnelShowSA{}, errors.New(tb.Str("peer ").Str(peerName).
			Str(" packets-in=").Uint(out.PacketsIn).Str(", want >= ").Uint(minPackets).String())
	}
	if out.PacketsOut < minPackets {
		var tb textbuf.Buffer
		return ipsecTunnelShowSA{}, errors.New(tb.Str("peer ").Str(peerName).
			Str(" packets-out=").Uint(out.PacketsOut).Str(", want >= ").Uint(minPackets).String())
	}
	if out.BytesIn == 0 {
		return ipsecTunnelShowSA{}, errors.New(tbDetail("peer ", peerName, " bytes-in is 0"))
	}
	if out.BytesOut == 0 {
		return ipsecTunnelShowSA{}, errors.New(tbDetail("peer ", peerName, " bytes-out is 0"))
	}
	return out, nil
}

// parseIPsecTunnelDataplaneSAJSON decodes `show vpn ipsec dataplane sa | json`
// and verifies exact isolation (exactly the two negotiated VPP SAs), VPP null
// hard limits, zero XFRM if-id, tunnel ESP mode, endpoints, and live counters.
func parseIPsecTunnelDataplaneSAJSON(data []byte, outboundSPI, inboundSPI uint32, minPackets uint64) ([]ipsecTunnelDataplaneSA, error) {
	if outboundSPI == 0 {
		return nil, errors.New("outbound SPI must be non-zero")
	}
	if inboundSPI == 0 {
		return nil, errors.New("inbound SPI must be non-zero")
	}
	var rows []ipsecTunnelDataplaneSA
	if err := json.Unmarshal(data, &rows); err != nil {
		return nil, fmt.Errorf("decode show vpn ipsec dataplane sa JSON: %w", err)
	}
	if rows == nil {
		return nil, errors.New("show vpn ipsec dataplane sa JSON must be an array, not null")
	}
	if len(rows) != 2 {
		var tb textbuf.Buffer
		return nil, errors.New(tb.Str("show vpn ipsec dataplane sa returned ").Int(int64(len(rows))).
			Str(" SAs, want exactly 2 (outbound and inbound)").String())
	}

	var sawOut, sawIn bool
	for i := range rows {
		row := &rows[i]
		if err := validateIPsecTunnelDataplaneSARow(row, minPackets); err != nil {
			return nil, err
		}
		if row.SPI == outboundSPI && row.Direction == ipsecTunnelDirOut {
			if row.Src != ipsecTunnelGWAddr {
				return nil, errors.New(tbDetail("outbound dataplane SA src=", row.Src, ", want ", ipsecTunnelGWAddr))
			}
			if row.Dst != ipsecTunnelPeerAddr {
				return nil, errors.New(tbDetail("outbound dataplane SA dst=", row.Dst, ", want ", ipsecTunnelPeerAddr))
			}
			if sawOut {
				return nil, errors.New("duplicate outbound dataplane SA row")
			}
			sawOut = true
			continue
		}
		if row.SPI == inboundSPI && row.Direction == ipsecTunnelDirIn {
			if row.Src != ipsecTunnelPeerAddr {
				return nil, errors.New(tbDetail("inbound dataplane SA src=", row.Src, ", want ", ipsecTunnelPeerAddr))
			}
			if row.Dst != ipsecTunnelGWAddr {
				return nil, errors.New(tbDetail("inbound dataplane SA dst=", row.Dst, ", want ", ipsecTunnelGWAddr))
			}
			if sawIn {
				return nil, errors.New("duplicate inbound dataplane SA row")
			}
			sawIn = true
			continue
		}
		var tb textbuf.Buffer
		return nil, errors.New(tb.Str("unexpected dataplane SA row spi=").Uint32(row.SPI).
			Str(" direction=").Str(row.Direction).String())
	}
	if !sawOut {
		return nil, errors.New("show vpn ipsec dataplane sa missing outbound negotiated SPI")
	}
	if !sawIn {
		return nil, errors.New("show vpn ipsec dataplane sa missing inbound negotiated SPI")
	}
	return rows, nil
}

func validateIPsecTunnelDataplaneSARow(row *ipsecTunnelDataplaneSA, minPackets uint64) error {
	if row.IfID != 0 {
		var tb textbuf.Buffer
		return errors.New(tb.Str("VPP dataplane SA spi=").Uint32(row.SPI).
			Str(" has if-id=").Uint32(row.IfID).Str(", want 0").String())
	}
	if row.Proto != ipsecTunnelProtoESP {
		return errors.New(tbDetail("VPP dataplane SA proto=", row.Proto, ", want ", ipsecTunnelProtoESP))
	}
	if row.Mode != ipsecTunnelModeTunnel {
		return errors.New(tbDetail("VPP dataplane SA mode=", row.Mode, ", want ", ipsecTunnelModeTunnel))
	}
	if !isJSONNull(row.BytesHard) {
		return errors.New(tbDetail("VPP dataplane SA bytes-hard=", strings.TrimSpace(string(row.BytesHard)), ", want null"))
	}
	if !isJSONNull(row.PacketsHard) {
		return errors.New(tbDetail("VPP dataplane SA packets-hard=", strings.TrimSpace(string(row.PacketsHard)), ", want null"))
	}
	if row.Packets == nil {
		return errors.New("VPP dataplane SA reports null packets")
	}
	if *row.Packets < minPackets {
		var tb textbuf.Buffer
		return errors.New(tb.Str("VPP dataplane SA packets=").Uint(*row.Packets).
			Str(", want >= ").Uint(minPackets).String())
	}
	if row.Bytes == nil {
		return errors.New("VPP dataplane SA reports null bytes")
	}
	if *row.Bytes == 0 {
		return errors.New("VPP dataplane SA reports bytes=0")
	}
	return nil
}

func isJSONNull(raw json.RawMessage) bool {
	return strings.TrimSpace(string(raw)) == ipsecTunnelJSONNull
}

// parseIPsecTunnelDataplanePolicyJSON decodes
// `show vpn ipsec dataplane policy | json` and verifies that every row sits on
// wantSPD with if-id 0 and if-index wantIfIndex, holds no foreign roles, and
// contains both tunnel PROTECT policies, all four UDP 500/4500 IKE BYPASS
// policies, the outbound ESP bypass, and the four final entries behind them.
func parseIPsecTunnelDataplanePolicyJSON(data []byte, wantSPD string, wantIfIndex int) ([]ipsecTunnelDataplanePolicy, error) {
	rows, err := decodeIPsecTunnelPolicies(data, wantSPD, wantIfIndex)
	if err != nil {
		return nil, err
	}

	var sawOutProtect, sawInProtect, sawEncapOut bool
	var ike ipsecTunnelIKEBypasses

	for i := range rows {
		row := &rows[i]
		switch row.Role {
		case ipsecTunnelRoleCatchAll:
			// The final entries are judged together below.
		case ipsecTunnelRoleChildSA:
			if row.Action != ipsecTunnelActionProtect {
				return nil, errors.New(tbDetail("child-sa policy row has action=", row.Action, ", want ", ipsecTunnelActionProtect))
			}
			if row.Mode != ipsecTunnelModeTunnel {
				return nil, errors.New(tbDetail("child-sa policy row has mode=", row.Mode, ", want ", ipsecTunnelModeTunnel))
			}
			switch {
			case isTunnelProtectRow(row, ipsecTunnelDirOut, ipsecTunnelLanSubnet, ipsecTunnelPeerSubnet, ipsecTunnelGWAddr, ipsecTunnelPeerAddr):
				sawOutProtect = true
			case isTunnelProtectRow(row, ipsecTunnelDirIn, ipsecTunnelPeerSubnet, ipsecTunnelLanSubnet, ipsecTunnelPeerAddr, ipsecTunnelGWAddr):
				sawInProtect = true
			default:
				return nil, unexpectedIPsecTunnelRow(row)
			}
		case ipsecTunnelRoleIKEBypass:
			if err := ike.add(row); err != nil {
				return nil, err
			}
		case ipsecTunnelRoleEncap:
			if row.Action != ipsecTunnelActionBypass {
				return nil, errors.New(tbDetail("tunnel-encap-bypass policy row has action=", row.Action, ", want ", ipsecTunnelActionBypass))
			}
			if row.Direction != ipsecTunnelDirOut {
				return nil, errors.New(tbDetail("tunnel-encap-bypass policy row has direction=", row.Direction, ", want ", ipsecTunnelDirOut))
			}
			if row.UpperProto != 50 {
				var tb textbuf.Buffer
				return nil, errors.New(tb.Str("tunnel-encap-bypass policy row has upper-proto=").Uint8(row.UpperProto).Str(", want 50").String())
			}
			if row.Src != ipsecTunnelGWAddr+"/32" {
				return nil, unexpectedIPsecTunnelRow(row)
			}
			if row.Dst != ipsecTunnelPeerAddr+"/32" {
				return nil, unexpectedIPsecTunnelRow(row)
			}
			sawEncapOut = true
		default:
			return nil, errors.New(tbDetail("unexpected policy role ", row.Role, " in clean VPP SPD"))
		}
	}

	if !sawOutProtect {
		return nil, errors.New("show vpn ipsec dataplane policy missing outbound child-sa PROTECT for 10.151.1.0/24 -> 10.151.2.0/24")
	}
	if !sawInProtect {
		return nil, errors.New("show vpn ipsec dataplane policy missing inbound child-sa PROTECT for 10.151.2.0/24 -> 10.151.1.0/24")
	}
	if err := ike.missing(); err != nil {
		return nil, err
	}
	if !sawEncapOut {
		return nil, errors.New("show vpn ipsec dataplane policy missing outbound ESP tunnel-encap-bypass for 192.0.2.1/32 -> 192.0.2.2/32")
	}
	if err := ipsecTunnelFinalEntriesFault(rows); err != nil {
		return nil, err
	}
	return rows, nil
}

func isTunnelProtectRow(row *ipsecTunnelDataplanePolicy, dir, src, dst, tunSrc, tunDst string) bool {
	if row.Direction != dir {
		return false
	}
	if row.Src != src {
		return false
	}
	if row.Dst != dst {
		return false
	}
	if row.TunnelSrc != tunSrc {
		return false
	}
	return row.TunnelDst == tunDst
}

func isTunnelIKEBypassRow(row *ipsecTunnelDataplanePolicy, dir, srcPort, dstPort string) bool {
	if row.Direction != dir {
		return false
	}
	// The address of the gateway is on its own side, and the other side is open.
	src, dst := ipsecTunnelGWAddr+"/32", ipsecTunnelAllIPv4
	if dir == ipsecTunnelDirIn {
		src, dst = dst, src
	}
	if row.Src != src {
		return false
	}
	if row.Dst != dst {
		return false
	}
	return row.SrcPort == srcPort && row.DstPort == dstPort
}

// parseIPsecTunnelDataplaneDriftJSON decodes
// `show vpn ipsec dataplane drift | json` and requires an explicit empty
// JSON array `[]`.
func parseIPsecTunnelDataplaneDriftJSON(data []byte) error {
	var rows []json.RawMessage
	if err := json.Unmarshal(data, &rows); err != nil {
		return fmt.Errorf("decode show vpn ipsec dataplane drift JSON: %w", err)
	}
	if rows == nil {
		return errors.New("show vpn ipsec dataplane drift JSON must be an array, not null")
	}
	if len(rows) != 0 {
		var tb textbuf.Buffer
		return errors.New(tb.Str("show vpn ipsec dataplane drift reported ").Int(int64(len(rows))).Str(" drifting SA(s)").String())
	}
	return nil
}

// vppIPsecTunnelSPDFault validates that `vppctl show ipsec all` binds an SPD
// to iface and holds pre-PROTECT IKE bypass plus outbound and inbound PROTECT
// entries.
func vppIPsecTunnelSPDFault(allOutput, iface string) string {
	if !strings.Contains(allOutput, tbDetail(" -> ", iface)) {
		return tbDetail("vppctl show ipsec all has no SPD binding for ", iface)
	}
	if !strings.Contains(allOutput, vppIKEBypassHead) {
		return "vppctl show ipsec all is missing pre-PROTECT IKE bypass entries"
	}
	var hasOutProtect, hasInProtect bool
	for line := range strings.SplitSeq(allOutput, "\n") {
		if !strings.Contains(line, ipsecTunnelActionProtStr) {
			continue
		}
		if strings.Contains(line, "type ip4-outbound") {
			hasOutProtect = true
		}
		if strings.Contains(line, "type ip4-inbound-protect") {
			hasInProtect = true
		}
	}
	if !hasOutProtect {
		return "vppctl show ipsec all is missing outbound PROTECT policy"
	}
	if !hasInProtect {
		return "vppctl show ipsec all is missing inbound PROTECT policy"
	}
	return ""
}

// defaultNetnsXFRMFault returns "" when Ze #1's default namespace holds zero
// Linux XFRM states and zero Linux XFRM SPD policies (`dir in/out/fwd`,
// templates, or non-wildcard selectors). Per-socket wildcard `socket in` /
// `socket out` bypasses attached to Ze #1's own IKE UDP 500/4500 sockets by
// BypassIKESocket (`setsockopt(IP_XFRM_POLICY)`) are expected and permitted;
// every other policy block fails closed.
func defaultNetnsXFRMFault(stateOutput, policyOutput string) string {
	if strings.TrimSpace(stateOutput) != "" {
		return "Ze #1 default namespace unexpectedly holds Linux XFRM state"
	}
	if strings.TrimSpace(policyOutput) == "" {
		return ""
	}
	awaitingSocket := false
	for line := range strings.SplitSeq(policyOutput, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		if isUnindentedLine(line) {
			if awaitingSocket {
				return "Ze #1 default namespace holds incomplete Linux XFRM policy entry"
			}
			if !isWildcardXFRMPolicyHeader(trimmed) {
				return "Ze #1 default namespace unexpectedly holds non-wildcard Linux XFRM policy"
			}
			awaitingSocket = true
			continue
		}
		if !awaitingSocket {
			return "Ze #1 default namespace unexpectedly holds extra Linux XFRM policy detail line"
		}
		if !isSocketBypassXFRMPolicyLine(trimmed) {
			return "Ze #1 default namespace unexpectedly holds Linux XFRM SPD policy"
		}
		awaitingSocket = false
	}
	if awaitingSocket {
		return "Ze #1 default namespace holds incomplete Linux XFRM policy entry"
	}
	return ""
}

func isWildcardXFRMPolicyHeader(trimmed string) bool {
	if trimmed == "src 0.0.0.0/0 dst 0.0.0.0/0" {
		return true
	}
	return trimmed == "src ::/0 dst ::/0"
}

func isSocketBypassXFRMPolicyLine(trimmed string) bool {
	if strings.HasPrefix(trimmed, "socket in ") {
		return true
	}
	return strings.HasPrefix(trimmed, "socket out ")
}

func isUnindentedLine(line string) bool {
	if line == "" {
		return false
	}
	if line[0] == ' ' {
		return false
	}
	return line[0] != '\t'
}

// parsePeerXFRMStateCounters parses `ip -s xfrm state` output into per-SA
// byte and packet counters keyed by (src, dst, spi).
func parsePeerXFRMStateCounters(output string) (map[peerXFRMSAKey]peerXFRMCounters, error) {
	counters := make(map[peerXFRMSAKey]peerXFRMCounters)
	var key peerXFRMSAKey
	var inCurrent bool
	for line := range strings.SplitSeq(output, "\n") {
		if isUnindentedLine(line) {
			key = peerXFRMSAKey{}
			inCurrent = false
			if match := ipsecTunnelXFRMSrcDstRe.FindStringSubmatch(line); match != nil {
				key.src = match[1]
				key.dst = match[2]
			}
			continue
		}
		if match := ipsecTunnelXFRMSPIRe.FindStringSubmatch(line); match != nil {
			if key.src == "" {
				return nil, errors.New(tbDetail("ip -s xfrm state printed spi 0x", match[1], " without src/dst header"))
			}
			if key.dst == "" {
				return nil, errors.New(tbDetail("ip -s xfrm state printed spi 0x", match[1], " without src/dst header"))
			}
			parsed, err := strconv.ParseUint(match[1], 16, 32)
			if err != nil {
				return nil, fmt.Errorf("parse ip -s xfrm state spi 0x%s: %w", match[1], err)
			}
			if parsed == 0 {
				return nil, errors.New("ip -s xfrm state printed zero SPI")
			}
			key.spi = uint32(parsed)
			inCurrent = false
			continue
		}
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "lifetime current:") {
			inCurrent = true
			if err := applyPeerXFRMCurrentLine(trimmed, key, counters); err != nil {
				return nil, err
			}
			continue
		}
		if strings.HasPrefix(trimmed, "lifetime config:") {
			inCurrent = false
			continue
		}
		if strings.HasPrefix(trimmed, "stats:") {
			inCurrent = false
			continue
		}
		if !inCurrent {
			continue
		}
		if key.spi == 0 {
			continue
		}
		if err := applyPeerXFRMCurrentLine(trimmed, key, counters); err != nil {
			return nil, err
		}
	}
	return counters, nil
}

func applyPeerXFRMCurrentLine(trimmed string, key peerXFRMSAKey, counters map[peerXFRMSAKey]peerXFRMCounters) error {
	if key.spi == 0 {
		return nil
	}
	bMatch := ipsecTunnelXFRMBytesRe.FindStringSubmatch(trimmed)
	pMatch := ipsecTunnelXFRMPacketsRe.FindStringSubmatch(trimmed)
	if bMatch == nil {
		if pMatch == nil {
			return nil
		}
	}
	entry := counters[key]
	if bMatch != nil {
		v, err := strconv.ParseUint(bMatch[1], 10, 64)
		if err != nil {
			return fmt.Errorf("parse ip -s xfrm state bytes %q: %w", bMatch[1], err)
		}
		entry.bytes = v
	}
	if pMatch != nil {
		v, err := strconv.ParseUint(pMatch[1], 10, 64)
		if err != nil {
			return fmt.Errorf("parse ip -s xfrm state packets %q: %w", pMatch[1], err)
		}
		entry.packets = v
	}
	counters[key] = entry
	return nil
}

// verifyPeerXFRMCounters verifies that Ze #2's Linux XFRM state table in
// ipsec-peer holds both negotiated SPIs in their matching directions with at
// least minPackets packets and > 0 bytes each.
func verifyPeerXFRMCounters(output string, gwOutboundSPI, gwInboundSPI uint32, minPackets uint64) error {
	if gwOutboundSPI == 0 {
		return errors.New("gateway outbound SPI must be non-zero")
	}
	if gwInboundSPI == 0 {
		return errors.New("gateway inbound SPI must be non-zero")
	}
	counters, err := parsePeerXFRMStateCounters(output)
	if err != nil {
		return err
	}
	peerInKey := peerXFRMSAKey{src: ipsecTunnelGWAddr, dst: ipsecTunnelPeerAddr, spi: gwOutboundSPI}
	peerIn, ok := counters[peerInKey]
	if !ok {
		var tb textbuf.Buffer
		return errors.New(tb.Str("ipsec-peer ip -s xfrm state missing inbound SA spi ").Uint32(gwOutboundSPI).
			Str(" (").Str(ipsecTunnelGWAddr).Str(" -> ").Str(ipsecTunnelPeerAddr).Byte(')').String())
	}
	if peerIn.packets < minPackets {
		var tb textbuf.Buffer
		return errors.New(tb.Str("ipsec-peer inbound XFRM SA packets=").Uint(peerIn.packets).
			Str(", want >= ").Uint(minPackets).String())
	}
	if peerIn.bytes == 0 {
		return errors.New("ipsec-peer inbound XFRM SA bytes=0")
	}

	peerOutKey := peerXFRMSAKey{src: ipsecTunnelPeerAddr, dst: ipsecTunnelGWAddr, spi: gwInboundSPI}
	peerOut, ok := counters[peerOutKey]
	if !ok {
		var tb textbuf.Buffer
		return errors.New(tb.Str("ipsec-peer ip -s xfrm state missing outbound SA spi ").Uint32(gwInboundSPI).
			Str(" (").Str(ipsecTunnelPeerAddr).Str(" -> ").Str(ipsecTunnelGWAddr).Byte(')').String())
	}
	if peerOut.packets < minPackets {
		var tb textbuf.Buffer
		return errors.New(tb.Str("ipsec-peer outbound XFRM SA packets=").Uint(peerOut.packets).
			Str(", want >= ").Uint(minPackets).String())
	}
	if peerOut.bytes == 0 {
		return errors.New("ipsec-peer outbound XFRM SA bytes=0")
	}
	return nil
}

// parsePingReceivedCount extracts the received echo reply count from Linux ping
// summary output and fails closed when missing or unparseable.
func parsePingReceivedCount(output string) (int, error) {
	_, received, err := parsePingCounts(output)
	return received, err
}

// parsePingCounts extracts both counts of the summary line of Linux ping.
func parsePingCounts(output string) (sent, received int, err error) {
	match := ipsecTunnelPingRecvRe.FindStringSubmatch(output)
	if match == nil {
		return 0, 0, errors.New("ping output missing packets transmitted/received summary line")
	}
	if sent, err = strconv.Atoi(match[1]); err != nil {
		return 0, 0, fmt.Errorf("parse ping transmitted count %q: %w", match[1], err)
	}
	if received, err = strconv.Atoi(match[2]); err != nil {
		return 0, 0, fmt.Errorf("parse ping received count %q: %w", match[2], err)
	}
	return sent, received, nil
}

// vppIPsecCleanFault returns "" when `show ipsec sa` holds zero SAs and
// `show ipsec all` holds zero SAs, zero SPD entries, and zero bindings on
// iface after Ze #1 stops.
func vppIPsecCleanFault(saOutput, allOutput, iface string) string {
	if strings.TrimSpace(saOutput) != "" {
		return "vppctl show ipsec sa still holds residual SA entries after Ze #1 stopped"
	}
	if strings.Contains(allOutput, tbDetail(" -> ", iface)) {
		return tbDetail("vppctl show ipsec all still binds an SPD to ", iface, " after Ze #1 stopped")
	}
	for line := range strings.SplitSeq(allOutput, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		if strings.HasPrefix(trimmed, "[") {
			if strings.Contains(trimmed, " spi ") {
				return "vppctl show ipsec all still lists a residual SA after Ze #1 stopped"
			}
		}
		if strings.HasPrefix(trimmed, "spd ") {
			return "vppctl show ipsec all still lists a residual SPD after Ze #1 stopped"
		}
		if strings.Contains(trimmed, ipsecTunnelActionProtStr) {
			return "vppctl show ipsec all still holds a residual PROTECT policy after Ze #1 stopped"
		}
		if strings.Contains(trimmed, ipsecTunnelActionBypStr) {
			return "vppctl show ipsec all still holds a residual BYPASS policy after Ze #1 stopped"
		}
		if strings.Contains(trimmed, "action discard") {
			return "vppctl show ipsec all still holds a residual DISCARD policy after Ze #1 stopped"
		}
	}
	return ""
}
