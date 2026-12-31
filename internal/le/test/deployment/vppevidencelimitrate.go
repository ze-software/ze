// Design: docs/architecture/firewall/fw-6-firewall-vpp.md -- AC-14 real-VPP limit-rate verification
// Overview: vppevidence.go -- the shared container and ordered scenario dispatch
// Related: vppevidencefirewallwait_pppoe_rate_probe_integration_linux_test.go -- Linux rate-sender and rate-receiver probes
//
// firewall-limit-rate proves every AC-14 requirement of
// spec-firewall-vpp-apply-before-connect on a real VPP v26.06 daemon:
//  1. Packet trace proves ACL runs before policer.
//  2. Packet trace proves NAT runs after ACL and records the observed NAT vs
//     policer node order for docs/architecture/firewall/fw-6-firewall-vpp.md.
//  3. Denied packets consume no rate from permitted flows.
//  4. Later IPv4 fragments of a limited flow are held to the configured rate
//     within 10% when offered twice the rate.
//  5. 802.1Q VLAN ID 0 frames on a main interface are held to the configured
//     rate within 10% when offered twice the rate.
//  6. Packets that miss every classify table pass cleanly unthrottled.
package testdeployment

import (
	"encoding/json"
	"errors"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/le/interoplab"
)

const (
	lrConfigFile         = "firewall-limit-rate.conf"
	lrNATTraceConfigFile = "firewall-limit-rate-nat-trace.conf"
	lrPortsCLIPath       = vppMount + "/lr-ports.cli"
	lrNSIn               = "fw-lr-in"
	lrNSOut              = "fw-lr-out"
	lrVethIn             = "veth-lrin"
	lrPeerIn             = "peer-lrin"
	lrVethOut            = "veth-lrout"
	lrPeerOut            = "peer-lrout"
	lrVPPIn              = "host-" + lrVethIn
	lrVPPOut             = "host-" + lrVethOut
	lrMACIn              = "02:fe:00:00:62:01"
	lrMACOut             = "02:fe:00:00:62:02"
	lrInRtrIP            = "10.62.1.1"
	lrInHostIP           = "10.62.1.2"
	lrInDenySrcIP        = "10.62.1.99"
	lrOutRtrIP           = "10.62.2.1"
	lrOutHostIP          = "10.62.2.2"
	lrDeniedPort         = 41001
	lrPermitPort         = 41002
	lrMissPort           = 41003
	lrRateConfigStr      = "500kbytes/second"
	lrBurstConfig        = 80000
	lrTargetBPS          = 512000.0 // 500 * 1024 bytes/sec = 4096 kbit/s exact
	lrDoubleBPS          = 1024000
	lrPermitTestBPS      = 400000
	lrTolerance          = 0.10

	lrNodeACL     = "acl-plugin-in-ip4-fa"
	lrNodePolicer = "ip4-policer-classify"

	lrCheckTraceACLPolicer = "trace-acl-before-policer"
	lrCheckTraceACLNAT     = "trace-acl-before-nat-and-policer-order"
	lrCheckDeniedNoRate    = "denied-takes-no-rate"
	lrCheckLaterFragments  = "later-fragments-rate-limited"
	lrCheckVLAN0           = "vlan0-rate-limited"
	lrCheckClassifyMiss    = "classify-miss-passes"
)

func vppLimitRateConfig() string {
	var tb textbuf.Buffer
	return tb.Str(`vpp {
    enabled true;
    api-socket /run/ze-vpp/api.sock;
    stats { segment-size 16M; socket-path /run/ze-vpp/stats.sock; }
    lcp { enabled false; }
    cpu { poll-sleep 1ms; }
    memory { main-heap 128M; buffers 8192; hugepage-size default; }
    recovery { alive-time 20; deadline 45; long-read-time 30; }
    plugins { dpdk false; af-packet true; }
    startup-cli-file `).Str(lrPortsCLIPath).Str(`;
}

interface {
    backend vpp;
    ethernet lrin {
        os-name `).Str(lrVPPIn).Str(`;
        unit default { ipv4 { address [ `).Str(lrInRtrIP).Str(`/24 ]; } }
    }
    ethernet `).Str(lrVPPOut).Str(` {
        os-name `).Str(lrVPPOut).Str(`;
        unit default { ipv4 { address [ `).Str(lrOutRtrIP).Str(`/24 ]; } }
    }
}

firewall {
    backend vpp;
    table lr {
        family ip;
        chain input {
            type filter;
            hook input;
            priority 0;
            policy drop;
            term deny-bad {
                when {
                    source-address `).Str(lrInDenySrcIP).Str(`/32;
                    protocol udp;
                    destination-port `).Int(lrDeniedPort).Str(`;
                }
                then { drop; }
            }
            term limited {
                when {
                    source-address `).Str(lrInHostIP).Str(`/32;
                    protocol udp;
                    destination-port `).Int(lrPermitPort).Str(`;
                }
                then {
                    limit-rate {
                        rate `).Str(lrRateConfigStr).Str(`;
                        burst `).Int(lrBurstConfig).Str(`;
                    }
                    accept;
                }
            }
            term allow-miss {
                when {
                    source-address `).Str(lrInHostIP).Str(`/32;
                    protocol udp;
                    destination-port `).Int(lrMissPort).Str(`;
                }
                then { accept; }
            }
        }
    }
}
`).String()
}

// vppLimitRateNATTraceConfig configures ACL filtering + NAT44 masquerade +
// traffic protocol policer together so managed VPP natively loads
// acl_plugin.so, nat_plugin.so, and policer_plugin.so without combining
// firewall limit-rate with a nat chain on the same firewall verifier pass.
func vppLimitRateNATTraceConfig() string {
	var tb textbuf.Buffer
	return tb.Str(`vpp {
    enabled true;
    api-socket /run/ze-vpp/api.sock;
    stats { segment-size 16M; socket-path /run/ze-vpp/stats.sock; }
    lcp { enabled false; }
    cpu { poll-sleep 1ms; }
    memory { main-heap 384M; buffers 4096; hugepage-size default; }
    recovery { alive-time 20; deadline 45; long-read-time 30; }
    plugins { dpdk false; af-packet true; }
    startup-cli-file `).Str(lrPortsCLIPath).Str(`;
}

interface {
    backend vpp;
    ethernet lrin {
        os-name `).Str(lrVPPIn).Str(`;
        unit default { ipv4 { address [ `).Str(lrInRtrIP).Str(`/24 ]; } }
    }
    ethernet `).Str(lrVPPOut).Str(` {
        os-name `).Str(lrVPPOut).Str(`;
        unit default { ipv4 { address [ `).Str(lrOutRtrIP).Str(`/24 ]; } }
    }
}

firewall {
    backend vpp;
    table lr {
        family ip;
        chain input {
            type filter;
            hook prerouting;
            priority -101;
            policy drop;
            term allow-miss {
                when {
                    source-address `).Str(lrInHostIP).Str(`/32;
                    protocol udp;
                    destination-port `).Int(lrMissPort).Str(`;
                }
                then { accept; }
            }
        }
        chain srcnat {
            type nat;
            hook postrouting;
            priority 100;
            policy accept;
            term out {
                when { output-interface `).Str(lrVPPOut).Str(`; }
                then { masquerade; }
            }
        }
    }
}

traffic {
    control {
        backend vpp;
        interface `).Str(lrVPPIn).Str(` {
            qdisc {
                type htb;
                default-class trace;
                class trace {
                    rate 10mbit;
                    ceil 10mbit;
                    match protocol { value 17; }
                }
            }
        }
    }
}
`).String()
}

// --- Pure trace and rate parsers (unit-tested in vppevidencefirewallwait_test.go) ---

// parseVPPTraceNodes extracts the ordered VPP graph node sequence for each
// traced packet from `vppctl show trace` output.
func parseVPPTraceNodes(traceOutput string) [][]string {
	var packets [][]string
	var cur []string
	inPacket := false
	for line := range strings.Lines(traceOutput) {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "Packet ") {
			if inPacket && len(cur) > 0 {
				packets = append(packets, cur)
			}
			cur = nil
			inPacket = true
			continue
		}
		if !inPacket {
			continue
		}
		if trimmed == "" {
			continue
		}
		// VPP trace node header lines start with timestamp HH:MM:SS:uuuuuu: <node-name>
		if idx := strings.Index(trimmed, ": "); idx > 0 {
			ts := trimmed[:idx]
			if strings.Count(ts, ":") == 3 {
				rest := strings.TrimSpace(trimmed[idx+2:])
				node := rest
				if sp := strings.IndexAny(rest, " \t"); sp > 0 {
					node = rest[:sp]
				}
				if node != "" {
					cur = append(cur, node)
				}
			}
		}
	}
	if inPacket && len(cur) > 0 {
		packets = append(packets, cur)
	}
	return packets
}

// traceOrderFault finds a packet whose node sequence contains both firstNeedle
// and secondNeedle (matching by substring) and verifies firstNeedle appears
// strictly before secondNeedle. Returns the matched node sequence and "" on
// pass, or a descriptive fault string.
func traceOrderFault(packets [][]string, firstNeedle, secondNeedle string) (matched []string, fault string) {
	for _, nodes := range packets {
		firstIdx, secondIdx := -1, -1
		for i, n := range nodes {
			if firstIdx < 0 && strings.Contains(n, firstNeedle) {
				firstIdx = i
			}
			if secondIdx < 0 && strings.Contains(n, secondNeedle) {
				secondIdx = i
			}
		}
		if firstIdx >= 0 && secondIdx >= 0 {
			if firstIdx < secondIdx {
				return nodes, ""
			}
			return nodes, tbDetail("observed ", secondNeedle, " (pos ", strconv.Itoa(secondIdx),
				") before ", firstNeedle, " (pos ", strconv.Itoa(firstIdx), ") in [", strings.Join(nodes, " -> "), "]")
		}
	}
	return nil, tbDetail("no traced packet contained both ", firstNeedle, " and ", secondNeedle)
}

// parseFeatureArcOrder extracts the ordered feature names under arcName (e.g.
// "ip4-unicast") from `vppctl show feature verbose` output.
func parseFeatureArcOrder(output, arcName string) []string {
	var features []string
	inArc := false
	for line := range strings.Lines(output) {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "[") && strings.Contains(trimmed, "] ") {
			if strings.HasSuffix(trimmed, "] "+arcName) {
				inArc = true
				continue
			}
			if strings.Contains(trimmed, "] "+arcName+":") {
				inArc = true
				continue
			}
			if inArc {
				break
			}
			continue
		}
		if !inArc {
			continue
		}
		if trimmed == "" {
			continue
		}
		// Feature lines look like: `[ 0]: acl-plugin-in-ip4-fa` or `0: acl-plugin-in-ip4-fa`
		if _, after, ok := strings.Cut(trimmed, ":"); ok {
			feat := strings.TrimSpace(after)
			if sp := strings.IndexAny(feat, " \t"); sp > 0 {
				feat = feat[:sp]
			}
			if feat != "" {
				features = append(features, feat)
			}
		}
	}
	return features
}

// withinRateTolerance reports whether observedBPS is within +/- lrTolerance
// (10%) of lrTargetBPS.
func withinRateTolerance(observedBPS float64) bool {
	return math.Abs(observedBPS-lrTargetBPS)/lrTargetBPS <= lrTolerance
}

// --- Scenario runner ---

func (v *VPP) runFirewallLimitRate(container, work string) (VPPScenarioReport, error) {
	if err := v.setupLimitRateTopology(container, work); err != nil {
		return VPPScenarioReport{}, err
	}
	defer v.teardownLimitRateTopology(container, work)

	if err := v.writeConfig(work, lrConfigFile, vppLimitRateConfig()); err != nil {
		return VPPScenarioReport{}, err
	}
	daemon, seen, err := v.startEvidenceDaemon(container, lrConfigFile, 0)
	if err != nil {
		return VPPScenarioReport{}, err
	}
	defer func() {
		if daemon != nil {
			v.stopVPPProcess(daemon, seen)
		}
	}()

	checks := make([]VPPCheck, 0, 6)
	if !v.waitDaemonLine(seen, daemon, vppFirewallLine) {
		checks = append(checks, failVPPCheck(lrCheckTraceACLPolicer,
			"firewall config apply log not observed for firewall-limit-rate", "", seen))
		return finishVPPScenario(VPPScenarioFirewallLimitRate, checks), nil
	}

	// 1. Packet trace: ACL node before policer node.
	chk1, err := v.checkLRTraceACLBeforePolicer(container, seen)
	if err != nil {
		return VPPScenarioReport{}, err
	}
	checks = append(checks, chk1)
	if chk1.Verdict != VPPProofPass {
		return finishVPPScenario(VPPScenarioFirewallLimitRate, checks), nil
	}

	// 3. Denied packets consume nothing from the permitted rate.
	chk3, err := v.checkLRDeniedTakesNoRate(container, seen)
	if err != nil {
		return VPPScenarioReport{}, err
	}
	checks = append(checks, chk3)
	if chk3.Verdict != VPPProofPass {
		return finishVPPScenario(VPPScenarioFirewallLimitRate, checks), nil
	}

	// 4. Later IPv4 fragments held to configured rate within 10%.
	chk4, err := v.checkLRLaterFragments(container, seen)
	if err != nil {
		return VPPScenarioReport{}, err
	}
	checks = append(checks, chk4)
	if chk4.Verdict != VPPProofPass {
		return finishVPPScenario(VPPScenarioFirewallLimitRate, checks), nil
	}

	// 5. 802.1Q VLAN ID 0 frames on main interface held to configured rate within 10%.
	chk5, err := v.checkLRVLAN0(container, seen)
	if err != nil {
		return VPPScenarioReport{}, err
	}
	checks = append(checks, chk5)
	if chk5.Verdict != VPPProofPass {
		return finishVPPScenario(VPPScenarioFirewallLimitRate, checks), nil
	}

	// 6. Packet missing every classify table passes cleanly unthrottled.
	chk6, err := v.checkLRClassifyMissPasses(container, seen)
	if err != nil {
		return VPPScenarioReport{}, err
	}
	checks = append(checks, chk6)
	if chk6.Verdict != VPPProofPass {
		return finishVPPScenario(VPPScenarioFirewallLimitRate, checks), nil
	}

	// Stop the primary limit-rate daemon before starting the dedicated
	// managed NAT+ACL+policer trace daemon (managed VPP loads nat_plugin.so
	// only when a nat chain is active, and limit-rate cannot share a firewall
	// verify pass with a nat chain).
	v.stopVPPProcess(daemon, seen)
	daemon = nil
	v.stopAnyVPP(container, work)

	// 2. Packet trace: ACL before NAT, and record NAT vs policer node order.
	chk2, err := v.checkLRTraceACLBeforeNATAndOrder(container, work)
	if err != nil {
		return VPPScenarioReport{}, err
	}
	checks = append(checks, chk2)
	return finishVPPScenario(VPPScenarioFirewallLimitRate, checks), nil
}

func (v *VPP) setupLimitRateTopology(container, work string) error {
	v.stopAnyVPP(container, work)
	for _, ns := range []string{lrNSIn, lrNSOut} {
		_, _ = v.containerText(container, "ip", ipNetns, fwWaitIPDel, ns)
	}
	for _, dev := range []string{lrVethIn, lrVethOut} {
		_, _ = v.containerText(container, "ip", ipLink, fwWaitIPDel, dev)
	}
	for _, cmd := range [][]string{
		{"ip", ipNetns, ipAdd, lrNSIn},
		{"ip", ipNetns, ipAdd, lrNSOut},
		{"ip", ipLink, ipAdd, lrVethIn, ipType, fwWaitIPVeth, ipPeer, ipName, lrPeerIn, ipNetns, lrNSIn},
		{"ip", ipLink, ipAdd, lrVethOut, ipType, fwWaitIPVeth, ipPeer, ipName, lrPeerOut, ipNetns, lrNSOut},
		{"ip", ipLink, ipSet, lrVethIn, "up"},
		{"ip", ipLink, ipSet, lrVethOut, "up"},

		{"ip", "-n", lrNSIn, ipLink, ipSet, "lo", "up"},
		{"ip", "-n", lrNSIn, ipAddr, fwWaitIPReplace, lrInHostIP + "/24", ipDev, lrPeerIn},
		{"ip", "-n", lrNSIn, ipAddr, ipAdd, lrInDenySrcIP + "/24", ipDev, lrPeerIn},
		{"ip", "-n", lrNSIn, ipLink, ipSet, lrPeerIn, "up"},
		{"ip", "-n", lrNSIn, fwWaitIPRoute, fwWaitIPReplace, VPPTrafficPolicerClass, fwWaitIPVia, lrInRtrIP, ipDev, lrPeerIn},
		{"ip", "-n", lrNSIn, fwWaitIPNeigh, fwWaitIPReplace, lrInRtrIP, fwWaitIPLladdr, lrMACIn, ipDev, lrPeerIn, fwWaitIPNud, fwWaitIPPerm},

		{"ip", "-n", lrNSOut, ipLink, ipSet, "lo", "up"},
		{"ip", "-n", lrNSOut, ipAddr, fwWaitIPReplace, lrOutHostIP + "/24", ipDev, lrPeerOut},
		{"ip", "-n", lrNSOut, ipLink, ipSet, lrPeerOut, "up"},
		{"ip", "-n", lrNSOut, fwWaitIPRoute, fwWaitIPReplace, "10.62.0.0/16", fwWaitIPVia, lrOutRtrIP, ipDev, lrPeerOut},
		{"ip", "-n", lrNSOut, fwWaitIPNeigh, fwWaitIPReplace, lrOutRtrIP, fwWaitIPLladdr, lrMACOut, ipDev, lrPeerOut, fwWaitIPNud, fwWaitIPPerm},
	} {
		if out, ok := v.containerText(container, cmd...); !ok {
			return errors.New(tbDetail("setup limit-rate netns (", strings.Join(cmd, " "), "): ", out))
		}
	}

	// Write startup CLI commands to create ONLY the two AF_PACKET interfaces and
	// seed the static ARP entry synchronously inside Ze's managed VPP before
	// Ze plugins reconcile (zero loopbacks, zero tunnels so limit-rate applies cleanly).
	var ports strings.Builder
	ports.WriteString("create host-interface name " + lrVethIn + " hw-addr " + lrMACIn + "\n")
	ports.WriteString("set interface state " + lrVPPIn + " up\n")
	ports.WriteString("create host-interface name " + lrVethOut + " hw-addr " + lrMACOut + "\n")
	ports.WriteString("set interface state " + lrVPPOut + " up\n")
	peerOutMAC, ok := v.containerText(container, "ip", "-n", lrNSOut, "-o", "link", "show", lrPeerOut)
	if ok {
		if mac := extractLinkEtherMAC(peerOutMAC); mac != "" {
			ports.WriteString("set ip neighbor " + lrVPPOut + " " + lrOutHostIP + " " + mac + " static\n")
		}
	}
	return os.WriteFile(filepath.Join(work, "lr-ports.cli"), []byte(ports.String()), 0o644) //nolint:gosec // scratch startup CLI VPP reads inside the container
}

func extractLinkEtherMAC(ipLinkLine string) string {
	fields := strings.Fields(ipLinkLine)
	for i := 0; i+1 < len(fields); i++ {
		if fields[i] == "link/ether" {
			return fields[i+1]
		}
	}
	return ""
}

func (v *VPP) teardownLimitRateTopology(container, work string) {
	v.stopAnyVPP(container, work)
	for _, ns := range []string{lrNSIn, lrNSOut} {
		_, _ = v.containerText(container, "ip", ipNetns, fwWaitIPDel, ns)
	}
}

func (v *VPP) checkLRTraceACLBeforePolicer(container string, seen *collector) (VPPCheck, error) {
	if _, err := v.query(container, fwWaitClearTraceCmd); err != nil {
		return VPPCheck{}, err
	}
	if _, err := v.query(container, "trace add af-packet-input 16"); err != nil {
		return VPPCheck{}, err
	}
	if err := v.runLRRateSendBurst(container, rateKindVLAN0, 100000, 0, 500*time.Millisecond); err != nil {
		return VPPCheck{}, err
	}
	traceOut, err := v.query(container, "show trace")
	if err != nil {
		return VPPCheck{}, err
	}
	packets := parseVPPTraceNodes(traceOut)
	nodes, fault := traceOrderFault(packets, lrNodeACL, lrNodePolicer)
	if fault != "" {
		return failVPPCheck(lrCheckTraceACLPolicer, fault, traceOut, seen), nil
	}
	return passVPPCheck(lrCheckTraceACLPolicer,
		tbDetail("traced ", lrNodeACL, " before ", lrNodePolicer, ": ", strings.Join(nodes, " -> ")),
		strings.Join(nodes, " -> ")), nil
}

func (v *VPP) checkLRTraceACLBeforeNATAndOrder(container, work string) (VPPCheck, error) {
	if err := v.writeConfig(work, lrNATTraceConfigFile, vppLimitRateNATTraceConfig()); err != nil {
		return VPPCheck{}, err
	}
	daemon, seen, err := v.startEvidenceDaemon(container, lrNATTraceConfigFile, 0)
	if err != nil {
		return VPPCheck{}, err
	}
	defer func() {
		v.stopVPPProcess(daemon, seen)
		v.stopAnyVPP(container, work)
	}()

	if !v.waitDaemonLine(seen, daemon, vppFirewallLine) {
		return failVPPCheck(lrCheckTraceACLNAT,
			"firewall config apply log not observed for ACL+NAT+policer trace", "", seen), nil
	}
	if !v.waitDaemonLine(seen, daemon, vppTrafficLogLine) {
		return failVPPCheck(lrCheckTraceACLNAT,
			"traffic-control config apply log not observed for ACL+NAT+policer trace", "", seen), nil
	}

	// Wait for iface/vpp to tag host-veth-lrout (ze:lrout) and for
	// natEventFollower's reapply pass to activate NAT44 before tracing.
	natOK, natOut, err := v.awaitQuery(container, "show nat44 interfaces", true, vppQueryWait,
		func(s string) bool { return strings.Contains(s, lrVPPOut) })
	if err != nil {
		return VPPCheck{}, err
	}
	if !natOK {
		return failVPPCheck(lrCheckTraceACLNAT,
			tbDetail("NAT44 outside interface ", lrVPPOut, " did not activate before trace"), natOut, seen), nil
	}

	featOut, err := v.query(container, "show feature verbose")
	if err != nil {
		return VPPCheck{}, err
	}
	arcOrder := parseFeatureArcOrder(featOut, "ip4-unicast")

	for _, q := range []string{
		fwWaitClearTraceCmd,
		"trace add af-packet-input 16",
	} {
		if _, qErr := v.query(container, q); qErr != nil {
			return VPPCheck{}, qErr
		}
	}

	if err := v.runLRRateSendBurst(container, rateKindClassifyMs, 100000, 0, 500*time.Millisecond); err != nil {
		return VPPCheck{}, err
	}
	traceOut, err := v.query(container, "show trace")
	if err != nil {
		return VPPCheck{}, err
	}
	packets := parseVPPTraceNodes(traceOut)
	nodes, fault := traceOrderFault(packets, lrNodeACL, "nat44")
	if fault != "" {
		return failVPPCheck(lrCheckTraceACLNAT, fault, traceOut, seen), nil
	}

	// Record observed NAT vs policer order (neither order is required; AC-14
	// requires recording the observed order for docs/architecture/firewall/fw-6-firewall-vpp.md).
	natVsPolicer := "undetermined"
	policerPos, natPos := -1, -1
	for i, n := range nodes {
		if policerPos < 0 && strings.Contains(n, lrNodePolicer) {
			policerPos = i
		}
		if natPos < 0 && strings.Contains(n, "nat44") {
			natPos = i
		}
	}
	if policerPos >= 0 && natPos >= 0 {
		if policerPos < natPos {
			natVsPolicer = "policer-before-nat (" + nodes[policerPos] + " -> " + nodes[natPos] + ")"
		} else {
			natVsPolicer = "nat-before-policer (" + nodes[natPos] + " -> " + nodes[policerPos] + ")"
		}
	}
	detail := tbDetail("AC-14 trace: ", lrNodeACL, " runs before NAT; observed NAT vs policer order: ",
		natVsPolicer, "; trace=[", strings.Join(nodes, " -> "), "]")
	ev := []string{
		detail,
		"ip4-unicast feature arc: " + strings.Join(arcOrder, " -> "),
	}
	return passVPPCheck(lrCheckTraceACLNAT, detail, ev...), nil
}

func (v *VPP) runLRRateSendBurst(container, kind string, rateBPS, permitBPS uint64, dur time.Duration) error {
	args := []string{
		"-vpp-fwwait-mode", fwWaitProbeModeRateSender,
		"-vpp-fwwait-if", lrPeerIn,
		"-vpp-fwwait-dst-mac", lrMACIn,
		"-vpp-fwwait-local", lrInHostIP,
		"-vpp-fwwait-extra-src", lrInDenySrcIP,
		"-vpp-fwwait-dst", lrOutHostIP,
		"-vpp-fwwait-denied-port", strconv.Itoa(lrDeniedPort),
		"-vpp-fwwait-permit-port", strconv.Itoa(lrPermitPort),
		"-vpp-fwwait-miss-port", strconv.Itoa(lrMissPort),
		"-vpp-fwwait-rate-kind", kind,
		"-vpp-fwwait-rate-bps", u64Text(rateBPS),
		"-vpp-fwwait-permit-bps", u64Text(permitBPS),
		"-vpp-fwwait-duration", dur.String(),
	}
	argv := v.fwWaitProbeArgv(lrNSIn, args...)
	if out, ok := v.containerText(container, argv...); !ok {
		return errors.New(tbDetail("rate-sender (", kind, ") failed: ", out))
	}
	return nil
}

func (v *VPP) measureLRRate(
	container, kind string,
	permitBPS uint64,
	warmup, measure time.Duration,
) (fwWaitRateStats, error) {
	rxArgv := v.fwWaitProbeArgv(lrNSOut,
		"-vpp-fwwait-mode", fwWaitProbeModeRateReceiver,
		"-vpp-fwwait-if", lrPeerOut,
		"-vpp-fwwait-denied-port", strconv.Itoa(lrDeniedPort),
		"-vpp-fwwait-permit-port", strconv.Itoa(lrPermitPort),
		"-vpp-fwwait-miss-port", strconv.Itoa(lrMissPort),
		"-vpp-fwwait-warmup", warmup.String(),
		"-vpp-fwwait-measure", measure.String(),
	)
	seen := newCollector(fwWaitRateRecvReady, fwWaitRateStatsPref)
	rxProc, err := startWatchedExec(v.ctx, v.Docker, interoplab.ContainerExec{
		Container: container,
		Command:   rxArgv,
	}, tbDetail("lr-rx-", kind, "> "), seen, v.Progress)
	if err != nil {
		return fwWaitRateStats{}, err
	}
	defer v.stopVPPProcess(rxProc, seen)

	if !await(seen, fwWaitRateRecvReady, rxProc, fwWaitProbeReadyWait) {
		return fwWaitRateStats{}, errors.New("rate-receiver did not become ready")
	}

	sendDur := warmup + measure + 500*time.Millisecond
	if err := v.runLRRateSendBurst(container, kind, lrDoubleBPS, permitBPS, sendDur); err != nil {
		return fwWaitRateStats{}, err
	}
	if !await(seen, fwWaitRateStatsPref, rxProc, 15*time.Second) {
		return fwWaitRateStats{}, errors.New(tbDetail("rate-receiver produced no stats: ", strings.Join(seen.tailLines(), "\n")))
	}
	hits := seen.carrying(fwWaitRateStatsPref)
	if len(hits) == 0 {
		return fwWaitRateStats{}, errors.New("rate-receiver stats line missing")
	}
	line := hits[len(hits)-1]
	_, after, ok := strings.Cut(line, fwWaitRateStatsPref)
	if !ok {
		return fwWaitRateStats{}, errors.New("rate-receiver stats prefix missing")
	}
	payload := strings.TrimSpace(after)
	var stats fwWaitRateStats
	if err := json.Unmarshal([]byte(payload), &stats); err != nil {
		return fwWaitRateStats{}, errors.New(tbDetail("decode rate stats: ", err.Error(), " raw=", payload))
	}
	return stats, nil
}

func (v *VPP) checkLRDeniedTakesNoRate(container string, seen *collector) (VPPCheck, error) {
	stats, err := v.measureLRRate(container, rateKindFlood, lrPermitTestBPS, time.Second, 4*time.Second)
	if err != nil {
		return VPPCheck{}, err
	}
	if stats.DeniedPackets != 0 {
		return failVPPCheck(lrCheckDeniedNoRate,
			tbDetail("denied flood leaked ", u64Text(stats.DeniedPackets), " packets"), "", seen), nil
	}
	minExpected := float64(lrPermitTestBPS) * 0.90
	if stats.LimitedBPS < minExpected {
		return failVPPCheck(lrCheckDeniedNoRate,
			tbDetail("denied flood starved permitted rate: got ", strconv.FormatFloat(stats.LimitedBPS, 'f', 0, 64),
				" B/s, want >= ", strconv.FormatFloat(minExpected, 'f', 0, 64), " B/s"), "", seen), nil
	}
	return passVPPCheck(lrCheckDeniedNoRate,
		tbDetail("denied flood (1024 KB/s) dropped 100% (0 leaked) while permitted passed at full rate ",
			strconv.FormatFloat(stats.LimitedBPS, 'f', 0, 64), " B/s (sent 400000 B/s)")), nil
}

func (v *VPP) checkLRLaterFragments(container string, seen *collector) (VPPCheck, error) {
	stats, err := v.measureLRRate(container, rateKindFragments, 0, time.Second, 4*time.Second)
	if err != nil {
		return VPPCheck{}, err
	}
	if !withinRateTolerance(stats.FragmentBPS) {
		return failVPPCheck(lrCheckLaterFragments,
			tbDetail("later fragments received at ", strconv.FormatFloat(stats.FragmentBPS, 'f', 0, 64),
				" B/s, outside +/-10% of configured ", strconv.FormatFloat(lrTargetBPS, 'f', 0, 64), " B/s"), "", seen), nil
	}
	return passVPPCheck(lrCheckLaterFragments,
		tbDetail("later IPv4 fragments at 2x rate held to ",
			strconv.FormatFloat(stats.FragmentBPS, 'f', 0, 64), " B/s (target 512000 B/s +/-10%)")), nil
}

func (v *VPP) checkLRVLAN0(container string, seen *collector) (VPPCheck, error) {
	stats, err := v.measureLRRate(container, rateKindVLAN0, 0, time.Second, 4*time.Second)
	if err != nil {
		return VPPCheck{}, err
	}
	if !withinRateTolerance(stats.LimitedBPS) {
		return failVPPCheck(lrCheckVLAN0,
			tbDetail("VLAN-0 frames received at ", strconv.FormatFloat(stats.LimitedBPS, 'f', 0, 64),
				" B/s, outside +/-10% of configured ", strconv.FormatFloat(lrTargetBPS, 'f', 0, 64), " B/s"), "", seen), nil
	}
	return passVPPCheck(lrCheckVLAN0,
		tbDetail("802.1Q VLAN-0 frames at 2x rate held to ",
			strconv.FormatFloat(stats.LimitedBPS, 'f', 0, 64), " B/s (target 512000 B/s +/-10%)")), nil
}

func (v *VPP) checkLRClassifyMissPasses(container string, seen *collector) (VPPCheck, error) {
	stats, err := v.measureLRRate(container, rateKindClassifyMs, 0, 500*time.Millisecond, 3*time.Second)
	if err != nil {
		return VPPCheck{}, err
	}
	const minUnthrottledBPS = 750000.0
	if stats.MissPackets == 0 {
		return failVPPCheck(lrCheckClassifyMiss, "classify-miss flow received 0 packets", "", seen), nil
	}
	if stats.MissBPS < minUnthrottledBPS {
		return failVPPCheck(lrCheckClassifyMiss,
			tbDetail("classify-miss flow was unexpectedly throttled: packets=", u64Text(stats.MissPackets),
				" bps=", strconv.FormatFloat(stats.MissBPS, 'f', 0, 64), " (want >= 750000 B/s)"), "", seen), nil
	}
	return passVPPCheck(lrCheckClassifyMiss,
		tbDetail("classify-miss flow passed cleanly unthrottled at ",
			strconv.FormatFloat(stats.MissBPS, 'f', 0, 64), " B/s (packets=", u64Text(stats.MissPackets), ")")), nil
}
