// Design: docs/architecture/testing/interop.md -- real VPP NAT44-ED end-to-end traffic and lifecycle proof
// Overview: vppevidence.go -- the shared container and ordered scenario dispatch
// Related: vppevidencenat44_probe_integration_linux_test.go -- Linux netns TCP/UDP/ICMP socket probe
// Related: vppevidencescenarios.go -- VPPScenarioFirewallNAT44 and vppExternalConfig
//
// firewall-nat44 runs Ze against a real VPP v26.06 with two TAP interfaces
// placed in separate Linux network namespaces (nat-in and nat-out) plus an LCP
// host mirror for the outside interface so the router itself answers and opens
// Linux sockets. Every traffic check first runs without the NAT term as a
// control so a pass proves translation rather than plain reachability.
package testdeployment

import (
	"context"
	"errors"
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
	nat44ProbeModeServer    = "server"
	nat44ProbeModeTCPClient = "tcp-client"
	nat44ProbeModeTCPHold   = "tcp-hold"
	nat44ProbeModeUDPClient = "udp-client"
	nat44ProbeModeICMPSniff = "icmp-sniffer"

	vppNAT44ProbeReady       = "NAT44-PROBE-READY"
	vppNAT44SnifferReady     = "NAT44-SNIFFER-READY"
	vppNAT44ReplyPrefix      = "NAT44-REPLY:"
	vppNAT44HoldBeforePrefix = "NAT44-HOLD-BEFORE:"
	vppNAT44HoldAfterPrefix  = "NAT44-HOLD-AFTER:"
	vppNAT44ICMPSrcPrefix    = "NAT44-ICMP-SRC:"

	vppNAT44ConfigFile = "firewall-nat44.conf"
	vppNAT44StepDir    = "/run/ze/firewall-nat44-steps"

	nat44NSIn       = "nat-in"
	nat44NSOut      = "nat-out"
	nat44InHostIf   = "nat-in0"
	nat44OutHostIf  = "nat-out0"
	nat44RtrHostIf  = "rtr-out0"
	nat44InVPPIf    = "tap41"
	nat44OutVPPIf   = "tap42"
	nat44InSubnet   = "10.44.1.0/24"
	nat44InRouterIP = "10.44.1.1"
	nat44InHostIP   = "10.44.1.2"
	nat44OutRtrIP   = "203.0.113.1"
	nat44OutHostIP  = "203.0.113.2"

	nat44SNATAddr0       = "203.0.113.10"
	nat44SNATAddr1       = "203.0.113.11"
	nat44SNATAddr2       = "203.0.113.12"
	nat44SNATPoolInitial = nat44SNATAddr0 + "-" + nat44SNATAddr2
	nat44SNATPoolShrunk  = nat44SNATAddr0 + "-" + nat44SNATAddr1
	nat44SwapExtraIP     = "203.0.113.5"
	nat44SwapRange       = nat44FollowOfflineIP + "-" + nat44SwapExtraIP
	nat44SwapDNATAddr    = nat44FollowOfflineIP + ":8443"

	nat44CheckMasquerade  = "masquerade-reply"
	nat44CheckRouter      = "router-reachable"
	nat44CheckDNAT        = "dnat-reply"
	nat44CheckRecommit    = "recommit-keeps-session"
	nat44CheckSNAT        = "snat-reply"
	nat44CheckRangeShrunk = "range-shrunk"
	nat44CheckRemoved     = "removed"

	nat44ShowAddressesCmd      = "show nat44 addresses"
	nat44ShowStaticMappingsCmd = "show nat44 static mappings"
	nat44OutsideRecordLocal    = "127.0.0.1:65535"

	nat44OutTCPAddr  = "203.0.113.2:9000"
	nat44OutUDPAddr  = "203.0.113.2:9001"
	nat44InSrvAddr   = "10.44.1.2:8080"
	nat44DNATPubAddr = "203.0.113.1:8443"
	nat44RtrTCPAddr  = "203.0.113.1:9002"
	nat44RtrUDPAddr  = "203.0.113.1:9003"

	nat44LabelOutside = "outside"
	nat44LabelInside  = "inside-server"
	nat44LabelRouter  = "router"

	nat44ProbeTestName = "^TestVPPNAT44SocketProbe$"
	nat44ProbeWait     = 10 * time.Second
	nat44VPPStopWait   = 15 * time.Second
	pkillProgram       = "pkill"
)

// nat44SourceKind selects the source NAT action rendered into a firewall-nat44
// Ze configuration.
type nat44SourceKind uint8

const (
	nat44SourceNone nat44SourceKind = iota
	nat44SourceMasquerade
	nat44SourceSNAT
)

// vppNAT44ConfigSpec describes one configuration step of the firewall-nat44
// scenario.
type vppNAT44ConfigSpec struct {
	source          nat44SourceKind
	outIface        string
	outIfaceAddr    string
	greTunnelLocal  string
	greTunnelRemote string
	greTunnelAddr   string
	snatRange       string
	dnatDestIP      string
	withDNAT        bool
	withExtraFilter bool
	flushOnShutdown *bool
}

type nat44ServerHandle struct {
	proc *running
	seen *collector
}

type nat44Topology struct {
	servers []nat44ServerHandle
}

func vppNAT44ProbeRel(goarch string) string {
	var tb textbuf.Buffer
	return filepath.Join("tmp", "evidence", "bin", tb.Str("nat44-probe-linux-").Str(goarch).String())
}

func (v *VPP) nat44ProbeBinary() string {
	var tb textbuf.Buffer
	return tb.Str("/src/").Str(filepath.ToSlash(vppNAT44ProbeRel(v.Goarch))).String()
}

func vppNAT44Config(spec vppNAT44ConfigSpec) string {
	var tb textbuf.Buffer
	tb.Str(`vpp {
    enabled true;
    api-socket /run/vpp/api.sock;
    stats { socket-path /run/vpp/stats.sock; }
    lcp { enabled false; }
}

interface {
    backend vpp;
`)
	if spec.outIfaceAddr != "" {
		tb.Str("    ethernet ").Str(nat44OutVPPIf).Str(" {\n        unit default {\n            ipv4 { address [ ").
			Str(spec.outIfaceAddr).Str(" ]; }\n        }\n    }\n")
	}
	if spec.greTunnelLocal != "" && spec.greTunnelRemote != "" {
		tb.Str("    tunnel ").Str(nat44TunnelName).Str(" {\n        encapsulation {\n            gre {\n                local { ip ").
			Str(spec.greTunnelLocal).Str("; }\n                remote { ip ").Str(spec.greTunnelRemote).
			Str("; }\n            }\n        }\n")
		if spec.greTunnelAddr != "" {
			tb.Str("        unit default {\n            ipv4 { address [ ").Str(spec.greTunnelAddr).Str(" ]; }\n        }\n")
		}
		tb.Str("    }\n")
	}
	tb.Str(`}

firewall {
    backend vpp;
`)
	writeTable := false
	if spec.flushOnShutdown != nil {
		if *spec.flushOnShutdown {
			tb.Str("    flush-on-shutdown true;\n")
		} else {
			tb.Str("    flush-on-shutdown false;\n")
		}
	}
	if spec.source != nat44SourceNone {
		writeTable = true
	}
	if spec.withDNAT {
		writeTable = true
	}
	if spec.withExtraFilter {
		writeTable = true
	}
	if writeTable {
		tb.Str("    table wan-nat {\n        family ip;\n")
		if spec.source != nat44SourceNone {
			outIf := spec.outIface
			if outIf == "" {
				outIf = nat44OutVPPIf
			}
			tb.Str("        chain srcnat {\n            type nat;\n            hook postrouting;\n            priority 100;\n            policy accept;\n            term out {\n                when { output-interface ").
				Str(outIf).Str("; }\n                then { ")
			switch spec.source {
			case nat44SourceMasquerade:
				tb.Str("masquerade;")
			case nat44SourceSNAT:
				tb.Str("snat { to ").Quoted(spec.snatRange).Str("; }")
			case nat44SourceNone:
			}
			tb.Str(" }\n            }\n        }\n")
		}
		if spec.withDNAT {
			outIf := spec.outIface
			if outIf == "" {
				outIf = nat44OutVPPIf
			}
			dnatIP := spec.dnatDestIP
			if dnatIP == "" {
				dnatIP = nat44OutRtrIP
			}
			tb.Str("        chain dstnat {\n            type nat;\n            hook prerouting;\n            priority -100;\n            policy accept;\n            term web {\n                when {\n                    input-interface ").
				Str(outIf).Str(";\n                    destination-address ").Str(dnatIP).
				Str("/32;\n                    protocol tcp;\n                    destination-port 8443;\n                }\n                then { dnat { to ").
				Quoted(nat44InSrvAddr).Str("; } }\n            }\n        }\n")
		}
		if spec.withExtraFilter {
			tb.Str(`        chain pre-allow {
            type filter;
            hook prerouting;
            priority -101;
            policy accept;
            term allow-web {
                when {
                    destination-address 203.0.113.1/32;
                    protocol tcp;
                    destination-port 8443;
                }
                then { accept; }
            }
        }
`)
		}
		tb.Str("    }\n")
	}
	tb.Str("}\n")
	return tb.String()
}

func (v *VPP) runFirewallNAT44(container, work string) (report VPPScenarioReport, failure error) {
	topo, err := v.setupNAT44Topology(container, work)
	if err != nil {
		return VPPScenarioReport{}, err
	}
	defer v.teardownNAT44Topology(topo)

	noNAT := vppNAT44Config(vppNAT44ConfigSpec{source: nat44SourceNone})
	if err := v.writeConfig(work, vppNAT44ConfigFile, noNAT); err != nil {
		return VPPScenarioReport{}, err
	}
	daemon, seen, err := v.startEvidenceDaemon(container, vppNAT44ConfigFile, 0)
	if err != nil {
		return VPPScenarioReport{}, err
	}
	defer func() {
		if daemon != nil {
			v.stopVPPProcess(daemon, seen)
		}
	}()

	checks := make([]VPPCheck, 0, 14)
	if !v.waitDaemonLine(seen, daemon, vppFirewallLine) {
		checks = append(checks, failVPPCheck(nat44CheckMasquerade,
			"firewall apply log not observed for initial no-NAT baseline", "", seen))
		return finishVPPScenario(VPPScenarioFirewallNAT44, checks), nil
	}

	// Control checks without NAT: translation MUST NOT happen and TTL 1 to the
	// router MUST succeed before NAT is enabled.
	if ctrlFail := v.verifyNAT44NoNATControls(container, seen); ctrlFail != nil {
		checks = append(checks, *ctrlFail)
		return finishVPPScenario(VPPScenarioFirewallNAT44, checks), nil
	}

	// 1. masquerade-reply (AC-1).
	masqCfg := vppNAT44Config(vppNAT44ConfigSpec{source: nat44SourceMasquerade})
	if err := v.reloadNAT44AndAwait(container, masqCfg, daemon, seen); err != nil {
		checks = append(checks, failVPPCheck(nat44CheckMasquerade, err.Error(), "", seen))
		return finishVPPScenario(VPPScenarioFirewallNAT44, checks), nil
	}
	masqCheck := v.checkNAT44SourceTraffic(container, nat44CheckMasquerade, []string{nat44OutRtrIP}, seen)
	checks = append(checks, masqCheck)
	if masqCheck.Verdict != VPPProofPass {
		return finishVPPScenario(VPPScenarioFirewallNAT44, checks), nil
	}

	// 2. router-reachable (AC-4, A-23).
	rtrCheck := v.checkNAT44RouterReachable(container, seen)
	checks = append(checks, rtrCheck)
	if rtrCheck.Verdict != VPPProofPass {
		return finishVPPScenario(VPPScenarioFirewallNAT44, checks), nil
	}

	// 3. dnat-reply (AC-3). Control already proved 203.0.113.1:8443 fails without DNAT.
	dnatCfg := vppNAT44Config(vppNAT44ConfigSpec{source: nat44SourceMasquerade, withDNAT: true})
	if err := v.reloadNAT44AndAwait(container, dnatCfg, daemon, seen); err != nil {
		checks = append(checks, failVPPCheck(nat44CheckDNAT, err.Error(), "", seen))
		return finishVPPScenario(VPPScenarioFirewallNAT44, checks), nil
	}
	dnatCheck := v.checkNAT44DNATReply(container, seen)
	checks = append(checks, dnatCheck)
	if dnatCheck.Verdict != VPPProofPass {
		return finishVPPScenario(VPPScenarioFirewallNAT44, checks), nil
	}

	// 4. recommit-keeps-session (AC-5).
	recommitCheck, err := v.checkNAT44RecommitKeepsSession(container, daemon, seen)
	if err != nil {
		return VPPScenarioReport{}, err
	}
	checks = append(checks, recommitCheck)
	if recommitCheck.Verdict != VPPProofPass {
		return finishVPPScenario(VPPScenarioFirewallNAT44, checks), nil
	}

	// 5. snat-reply (AC-2, AC-4, A-24).
	snatCfg := vppNAT44Config(vppNAT44ConfigSpec{
		source:    nat44SourceSNAT,
		snatRange: nat44SNATPoolInitial,
		withDNAT:  true,
	})
	if err := v.reloadNAT44AndAwait(container, snatCfg, daemon, seen); err != nil {
		checks = append(checks, failVPPCheck(nat44CheckSNAT, err.Error(), "", seen))
		return finishVPPScenario(VPPScenarioFirewallNAT44, checks), nil
	}
	snatPool := []string{nat44SNATAddr0, nat44SNATAddr1, nat44SNATAddr2}
	snatCheck := v.checkNAT44SNATReply(container, snatPool, seen)
	checks = append(checks, snatCheck)
	if snatCheck.Verdict != VPPProofPass {
		return finishVPPScenario(VPPScenarioFirewallNAT44, checks), nil
	}

	// 6. range-shrunk (AC-6).
	shrunkCfg := vppNAT44Config(vppNAT44ConfigSpec{
		source:    nat44SourceSNAT,
		snatRange: nat44SNATPoolShrunk,
		withDNAT:  true,
	})
	if err := v.reloadNAT44AndAwait(container, shrunkCfg, daemon, seen); err != nil {
		checks = append(checks, failVPPCheck(nat44CheckRangeShrunk, err.Error(), "", seen))
		return finishVPPScenario(VPPScenarioFirewallNAT44, checks), nil
	}
	shrunkCheck, err := v.checkNAT44RangeShrunk(container, seen)
	if err != nil {
		return VPPScenarioReport{}, err
	}
	checks = append(checks, shrunkCheck)
	if shrunkCheck.Verdict != VPPProofPass {
		return finishVPPScenario(VPPScenarioFirewallNAT44, checks), nil
	}

	// 7. failed-apply (AC-9 / AC-13): foreign pool address inside the next range.
	failedApplyCheck, err := v.checkNAT44FailedApply(container, daemon, seen)
	if err != nil {
		return VPPScenarioReport{}, err
	}
	checks = append(checks, failedApplyCheck)
	if failedApplyCheck.Verdict != VPPProofPass {
		return finishVPPScenario(VPPScenarioFirewallNAT44, checks), nil
	}

	// 8-10. Phase 4 checks: late-interface (AC-17), interface-remade (AC-25),
	// and address-follow (AC-20 & AC-21).
	eventChecks, nextDaemon, nextSeen, err := v.runNAT44EventChecks(container, work, daemon, seen)
	daemon, seen = nextDaemon, nextSeen
	checks = append(checks, eventChecks...)
	if err != nil {
		return VPPScenarioReport{}, err
	}
	for i := range eventChecks {
		if eventChecks[i].Verdict != VPPProofPass {
			return finishVPPScenario(VPPScenarioFirewallNAT44, checks), nil
		}
	}

	// 11-13. Phase 5 lifecycle checks: snat-masquerade-swap (AC-22),
	// ze-restart (AC-10), and vpp-restart (AC-12).
	lifecycleChecks, nextDaemon, nextSeen, err := v.runNAT44LifecycleChecks(container, work, topo, daemon, seen)
	daemon, seen = nextDaemon, nextSeen
	checks = append(checks, lifecycleChecks...)
	if err != nil {
		return VPPScenarioReport{}, err
	}
	for i := range lifecycleChecks {
		if lifecycleChecks[i].Verdict != VPPProofPass {
			return finishVPPScenario(VPPScenarioFirewallNAT44, checks), nil
		}
	}

	// 14. removed (AC-8): restore tap42 to 203.0.113.1/24 and remove all NAT.
	flushTrue := true
	removedCfg := vppNAT44Config(vppNAT44ConfigSpec{
		source:          nat44SourceNone,
		outIfaceAddr:    nat44OutRtrIP + "/24",
		flushOnShutdown: &flushTrue,
	})
	if err := v.reloadNAT44AndAwait(container, removedCfg, daemon, seen); err != nil {
		checks = append(checks, failVPPCheck(nat44CheckRemoved, err.Error(), "", seen))
		return finishVPPScenario(VPPScenarioFirewallNAT44, checks), nil
	}
	removedCheck, err := v.checkNAT44Removed(container, seen)
	if err != nil {
		return VPPScenarioReport{}, err
	}
	checks = append(checks, removedCheck)
	return finishVPPScenario(VPPScenarioFirewallNAT44, checks), nil
}

// setupNAT44Topology restarts VPP with linux-cp enabled, builds the inside and
// outside Linux network namespaces and TAPs, pairs tap42 with rtr-out0 in the
// container root netns, and launches the three socket probe servers.
func (v *VPP) setupNAT44Topology(container, work string) (*nat44Topology, error) {
	if err := v.restartVPPWithConfig(container, work, vppIfaceStartupConfig); err != nil {
		return nil, err
	}
	if out, ok := v.containerText(container, "mkdir", "-p", vppNAT44StepDir); !ok {
		return nil, errors.New(tbDetail("create ", vppNAT44StepDir, ": ", out))
	}
	// Reset namespaces cleanly in case an earlier run left them behind.
	_, _ = v.containerText(container, "ip", ipNetns, "del", nat44NSIn)
	_, _ = v.containerText(container, "ip", ipNetns, "del", nat44NSOut)

	for _, cmd := range [][]string{
		{"ip", ipNetns, ipAdd, nat44NSIn},
		{"ip", ipNetns, ipAdd, nat44NSOut},
	} {
		if out, ok := v.containerText(container, cmd...); !ok {
			return nil, errors.New(tbDetail("create netns failed: ", out))
		}
	}

	if err := v.bringUpNAT44Links(container); err != nil {
		return nil, err
	}

	servers, err := v.startNAT44ProbeServers(container)
	if err != nil {
		return nil, err
	}
	return &nat44Topology{servers: servers}, nil
}

// bringUpNAT44Links creates VPP's tap41/tap42 and LCP mirror rtr-out0, moves
// the host ends into nat-in and nat-out, and configures addresses and routes.
// Safe to call both on initial topology setup and after a VPP restart once the
// new VPP process is answering vppctl.
func (v *VPP) bringUpNAT44Links(container string) error {
	// Remove any persistent host TAPs left behind by a stopped VPP process
	// before creating fresh TAPs and moving them into nat-in/nat-out.
	_, _ = v.containerText(container, "ip", "-n", nat44NSIn, ipLink, "del", nat44InHostIf)
	_, _ = v.containerText(container, "ip", "-n", nat44NSOut, ipLink, "del", nat44OutHostIf)
	_, _ = v.containerText(container, "ip", ipLink, "del", nat44RtrHostIf)

	for _, query := range []string{
		vppCommand("create tap id 41 host-if-name", nat44InHostIf),
		vppCommand("set interface state", nat44InVPPIf, "up"),
		vppCommand("set interface ip address", nat44InVPPIf, nat44InRouterIP+"/24"),
		vppCommand("create tap id 42 host-if-name", nat44OutHostIf),
		vppCommand("set interface state", nat44OutVPPIf, "up"),
		vppCommand("lcp create", nat44OutVPPIf, "host-if", nat44RtrHostIf),
		vppCommand("set interface ip address", nat44OutVPPIf, nat44OutRtrIP+"/24"),
	} {
		if _, err := v.query(container, query); err != nil {
			return err
		}
	}

	const (
		ipRoute   = "route"
		ipReplace = "replace"
		ipVia     = "via"
	)
	for _, cmd := range [][]string{
		{"ip", ipLink, ipSet, nat44InHostIf, ipNetns, nat44NSIn},
		{"ip", "-n", nat44NSIn, ipLink, ipSet, "lo", "up"},
		{"ip", "-n", nat44NSIn, ipAddr, ipReplace, nat44InHostIP + "/24", ipDev, nat44InHostIf},
		{"ip", "-n", nat44NSIn, ipLink, ipSet, nat44InHostIf, "up"},
		{"ip", "-n", nat44NSIn, ipRoute, ipReplace, "default", ipVia, nat44InRouterIP, ipDev, nat44InHostIf},

		{"ip", ipLink, ipSet, nat44OutHostIf, ipNetns, nat44NSOut},
		{"ip", "-n", nat44NSOut, ipLink, ipSet, "lo", "up"},
		{"ip", "-n", nat44NSOut, ipAddr, ipReplace, nat44OutHostIP + "/24", ipDev, nat44OutHostIf},
		{"ip", "-n", nat44NSOut, ipLink, ipSet, nat44OutHostIf, "up"},
		{"ip", "-n", nat44NSOut, ipRoute, ipReplace, nat44InSubnet, ipVia, nat44OutRtrIP, ipDev, nat44OutHostIf},

		{"ip", ipAddr, ipReplace, nat44OutRtrIP + "/24", ipDev, nat44RtrHostIf},
		{"ip", ipLink, ipSet, nat44RtrHostIf, "up"},
		// lcp-sync mirrors tap42's addresses onto rtr-out0, and startup
		// make-before-break renumbering adds the new address before removing
		// the old primary. Keep promote_secondaries=1 so Linux promotes the
		// new same-subnet address instead of flushing it and feeding
		// RTM_DELADDR back to VPP's linux_nl plugin.
		{"sh", "-c", "printf 1 > /proc/sys/net/ipv4/conf/" + nat44RtrHostIf + "/promote_secondaries"},
	} {
		if out, ok := v.containerText(container, cmd...); !ok {
			return errors.New(tbDetail("configure NAT44 netns link (", strings.Join(cmd, " "), "): ", out))
		}
	}
	return nil
}

func (v *VPP) startNAT44ProbeServers(container string) ([]nat44ServerHandle, error) {
	servers := make([]nat44ServerHandle, 0, 3)
	for _, srv := range []struct {
		ns, label, tcp, udp string
	}{
		{nat44NSOut, nat44LabelOutside, nat44OutTCPAddr, nat44OutUDPAddr},
		{nat44NSIn, nat44LabelInside, nat44InSrvAddr, ""},
		{"", nat44LabelRouter, nat44RtrTCPAddr, nat44RtrUDPAddr},
	} {
		handle, err := v.startNAT44ProbeServer(container, srv.ns, srv.label, srv.tcp, srv.udp)
		if err != nil {
			for i := range servers {
				v.stopVPPProcess(servers[i].proc, servers[i].seen)
			}
			return nil, err
		}
		servers = append(servers, handle)
	}
	return servers, nil
}

func (v *VPP) restartNAT44ProbeServers(container string, topo *nat44Topology) error {
	v.teardownNAT44Topology(topo)
	topo.servers = nil
	servers, err := v.startNAT44ProbeServers(container)
	if err != nil {
		return err
	}
	topo.servers = servers
	return nil
}

func (v *VPP) teardownNAT44Topology(topo *nat44Topology) {
	if topo == nil {
		return
	}
	for i := range topo.servers {
		v.stopVPPProcess(topo.servers[i].proc, topo.servers[i].seen)
	}
}

func (v *VPP) stopVPPDaemon(container, work string) {
	// VPP renames its main thread comm to "vpp_main", so match the full
	// command line with -f rather than -x vpp.
	pattern := strings.Join(vppDaemonCommand, " ")
	_, _ = v.containerText(container, pkillProgram, "-TERM", "-f", pattern)
	deadline := time.Now().Add(nat44VPPStopWait)
	for {
		if _, alive := v.containerText(container, "pgrep", "-f", pattern); !alive {
			break
		}
		if !time.Now().Before(deadline) {
			_, _ = v.containerText(container, pkillProgram, "-KILL", "-f", pattern)
			break
		}
		time.Sleep(socketPoll)
	}
	for _, sock := range []string{"api.sock", nat44EarlyAPIName, "cli.sock", "stats.sock"} {
		_ = os.Remove(filepath.Join(work, sock))
	}
}

func (v *VPP) writeVPPStartupConf(work, startupConf string) error {
	return os.WriteFile(filepath.Join(work, "startup.conf"), []byte(startupConf), 0o644) //nolint:gosec // scratch startup.conf VPP reads
}

func (v *VPP) restartVPPWithConfig(container, work, startupConf string) error {
	v.stopVPPDaemon(container, work)
	if err := v.writeVPPStartupConf(work, startupConf); err != nil {
		return err
	}
	return v.startVPP(container, work)
}

func (v *VPP) startNAT44ProbeServer(container, ns, label, tcpAddr, udpAddr string) (nat44ServerHandle, error) {
	argv := v.nat44ProbeArgv(ns,
		"-vpp-nat44-mode", nat44ProbeModeServer,
		"-vpp-nat44-label", label,
		"-vpp-nat44-tcp", tcpAddr,
		"-vpp-nat44-udp", udpAddr,
	)
	seen := newCollector(vppNAT44ProbeReady)
	proc, err := startWatchedExec(v.ctx, v.Docker, interoplab.ContainerExec{
		Container: container,
		Command:   argv,
	}, tbDetail("nat44-", label, "> "), seen, v.Progress)
	if err != nil {
		return nat44ServerHandle{}, err
	}
	// docker exec does not forward signals to the inner probe process; deliver
	// signals directly inside the container so restarting probe servers releases
	// their bound TCP/UDP ports cleanly.
	pattern := tbDetail(regexp.QuoteMeta(v.nat44ProbeBinary()), ".*-vpp-nat44-label ", regexp.QuoteMeta(label), "( |$)")
	proc.signal = func(signal syscall.Signal) error {
		_, err := v.Docker.ExecAttached(context.WithoutCancel(v.ctx), interoplab.ContainerExec{
			Container: container,
			Command:   []string{pkillProgram, "-" + strconv.Itoa(int(signal)), "-f", pattern},
			Timeout:   stopGrace,
		})
		return err
	}
	if !await(seen, vppNAT44ProbeReady, proc, nat44ProbeWait) {
		v.stopVPPProcess(proc, seen)
		return nat44ServerHandle{}, errors.New(tbDetail("NAT44 probe server ", label, " did not become ready: ", strings.Join(seen.tailLines(), "\n")))
	}
	return nat44ServerHandle{proc: proc, seen: seen}, nil
}

func (v *VPP) nat44ProbeArgv(ns string, probeArgs ...string) []string {
	base := make([]string, 0, 4+len(probeArgs))
	base = append(base, v.nat44ProbeBinary(), "-test.run", nat44ProbeTestName, "-test.v")
	base = append(base, probeArgs...)
	if ns == "" {
		return base
	}
	return append([]string{"ip", ipNetns, fwWaitIPExec, ns}, base...)
}

func (v *VPP) reloadNAT44AndAwait(container, content string, daemon *running, seen *collector) error {
	return v.reloadAndAwait(container, vppNAT44ConfigFile, content, daemon, seen)
}

// reloadAndAwait replaces the configuration of a running daemon and waits until the
// daemon says that the reload is complete. A refused reload is an error.
func (v *VPP) reloadAndAwait(container, configFile, content string, daemon *running, seen *collector) error {
	beforeDone := len(seen.carrying(vppReloadCompleteLine))
	beforeErr := len(seen.carrying(vppReloadErrorLine))
	if err := v.reloadEvidenceConfig(container, configFile, content, daemon); err != nil {
		return err
	}
	deadline := time.Now().Add(v.vppApplyWait())
	for {
		if len(seen.carrying(vppReloadCompleteLine)) > beforeDone {
			return nil
		}
		errHits := seen.carrying(vppReloadErrorLine)
		if len(errHits) > beforeErr {
			return errors.New(tbDetail("reload of ", configFile, " refused: ", errHits[len(errHits)-1]))
		}
		if daemon.exited() {
			return errors.New("ze daemon exited while applying the reload of " + configFile)
		}
		if !time.Now().Before(deadline) {
			return errors.New("reload completion log did not advance after the reload of " + configFile)
		}
		time.Sleep(vppQueryPoll)
	}
}

// verifyNAT44NoNATControls confirms that without any NAT term:
// (1) inside-to-outside TCP, UDP, and ping arrive untranslated as 10.44.1.2,
// (2) outside TCP to the DNAT port 203.0.113.1:8443 fails, and
// (3) outside TCP to router 203.0.113.1:9002 with TTL 1 succeeds.
func (v *VPP) verifyNAT44NoNATControls(container string, seen *collector) *VPPCheck {
	tcpOut, ok := v.nat44TCPClient(container, nat44NSIn, nat44OutTCPAddr, "", 0, "ctrl-tcp")
	if !ok {
		c := failVPPCheck(nat44CheckMasquerade, "no-NAT control failed: inside TCP could not reach outside host", tcpOut, seen)
		return &c
	}
	peer, parsed := nat44ParsePeer(tcpOut)
	if !parsed {
		c := failVPPCheck(nat44CheckMasquerade,
			tbDetail("no-NAT control failed: expected untranslated source ", nat44InHostIP, ", got unparsed reply"), tcpOut, seen)
		return &c
	}
	if peer != nat44InHostIP {
		c := failVPPCheck(nat44CheckMasquerade,
			tbDetail("no-NAT control failed: expected untranslated source ", nat44InHostIP, ", got ", peer), tcpOut, seen)
		return &c
	}

	udpOut, ok := v.nat44UDPClient(container, nat44NSIn, nat44OutUDPAddr, "", 0, "ctrl-udp")
	if !ok {
		c := failVPPCheck(nat44CheckMasquerade, "no-NAT control failed: inside UDP could not reach outside host", udpOut, seen)
		return &c
	}
	udpPeer, udpParsed := nat44ParsePeer(udpOut)
	if !udpParsed {
		c := failVPPCheck(nat44CheckMasquerade,
			tbDetail("no-NAT control failed: expected untranslated UDP source ", nat44InHostIP, ", got unparsed reply"), udpOut, seen)
		return &c
	}
	if udpPeer != nat44InHostIP {
		c := failVPPCheck(nat44CheckMasquerade,
			tbDetail("no-NAT control failed: expected untranslated UDP source ", nat44InHostIP, ", got ", udpPeer), udpOut, seen)
		return &c
	}

	icmpSrc, icmpOut, ok := v.nat44PingWithSource(container, nat44NSIn, nat44OutHostIP, 0)
	if !ok {
		c := failVPPCheck(nat44CheckMasquerade, "no-NAT control failed: inside ping did not complete", icmpOut, seen)
		return &c
	}
	if icmpSrc != nat44InHostIP {
		c := failVPPCheck(nat44CheckMasquerade,
			tbDetail("no-NAT control failed: expected untranslated ICMP source ", nat44InHostIP, ", got ", icmpSrc), icmpOut, seen)
		return &c
	}

	if dnatOut, dnatOK := v.nat44TCPClient(container, nat44NSOut, nat44DNATPubAddr, "", 0, "ctrl-dnat"); dnatOK {
		if strings.Contains(dnatOut, nat44LabelInside) {
			c := failVPPCheck(nat44CheckDNAT, "no-NAT control failed: DNAT port reached inside server without a dnat term", dnatOut, seen)
			return &c
		}
	}

	ttl1Out, ttl1OK := v.nat44TCPClient(container, nat44NSOut, nat44RtrTCPAddr, "", 1, "ctrl-ttl1")
	if !ttl1OK {
		c := failVPPCheck(nat44CheckRouter, "no-NAT control failed: TCP to router with TTL 1 did not succeed without NAT", ttl1Out, seen)
		return &c
	}
	if !strings.Contains(ttl1Out, nat44LabelRouter) {
		c := failVPPCheck(nat44CheckRouter, "no-NAT control failed: TTL 1 reply did not come from router", ttl1Out, seen)
		return &c
	}
	return nil
}

func (v *VPP) checkNAT44SourceTraffic(container, checkName string, allowed []string, seen *collector) VPPCheck {
	tcpOut, ok := v.nat44TCPClient(container, nat44NSIn, nat44OutTCPAddr, "", 0, "tcp-check")
	if !ok {
		return failVPPCheck(checkName, "inside TCP to outside host failed", tcpOut, seen)
	}
	tcpPeer, parsed := nat44ParsePeer(tcpOut)
	if !parsed {
		return failVPPCheck(checkName,
			tbDetail("outside host TCP reply had no peer address, want one of ", strings.Join(allowed, ",")), tcpOut, seen)
	}
	if !slices.Contains(allowed, tcpPeer) {
		return failVPPCheck(checkName,
			tbDetail("outside host saw TCP source ", tcpPeer, ", want one of ", strings.Join(allowed, ",")), tcpOut, seen)
	}

	udpOut, ok := v.nat44UDPClient(container, nat44NSIn, nat44OutUDPAddr, "", 0, "udp-check")
	if !ok {
		return failVPPCheck(checkName, "inside UDP to outside host failed", udpOut, seen)
	}
	udpPeer, parsed := nat44ParsePeer(udpOut)
	if !parsed {
		return failVPPCheck(checkName,
			tbDetail("outside host UDP reply had no peer address, want one of ", strings.Join(allowed, ",")), udpOut, seen)
	}
	if !slices.Contains(allowed, udpPeer) {
		return failVPPCheck(checkName,
			tbDetail("outside host saw UDP source ", udpPeer, ", want one of ", strings.Join(allowed, ",")), udpOut, seen)
	}

	icmpSrc, icmpOut, ok := v.nat44PingWithSource(container, nat44NSIn, nat44OutHostIP, 0)
	if !ok {
		return failVPPCheck(checkName, "inside ping to outside host failed", icmpOut, seen)
	}
	if !slices.Contains(allowed, icmpSrc) {
		return failVPPCheck(checkName,
			tbDetail("outside host saw ICMP source ", icmpSrc, ", want one of ", strings.Join(allowed, ",")), icmpOut, seen)
	}

	return passVPPCheck(checkName,
		tbDetail("inside TCP (", tcpPeer, "), UDP (", udpPeer, "), and ping (", icmpSrc, ") translated and answered"))
}

func (v *VPP) checkNAT44RouterReachable(container string, seen *collector) VPPCheck {
	for _, ttl := range []int{0, 2} {
		label := "default"
		if ttl > 0 {
			label = strconv.Itoa(ttl)
		}
		pingArgs := []string{"ip", "netns", fwWaitIPExec, nat44NSOut, pingProgram, "-c", "1", "-W", "3"}
		if ttl > 0 {
			pingArgs = append(pingArgs, "-t", strconv.Itoa(ttl))
		}
		pingArgs = append(pingArgs, nat44OutRtrIP)
		if out, ok := v.containerText(container, pingArgs...); !ok {
			return failVPPCheck(nat44CheckRouter, tbDetail("outside ping to router failed with TTL ", label), out, seen)
		}

		tcpOut, ok := v.nat44TCPClient(container, nat44NSOut, nat44RtrTCPAddr, "", ttl, "rtr-tcp")
		if !ok {
			return failVPPCheck(nat44CheckRouter, tbDetail("outside TCP to router failed with TTL ", label), tcpOut, seen)
		}
		tcpPeer, tcpParsed := nat44ParsePeer(tcpOut)
		if !tcpParsed {
			return failVPPCheck(nat44CheckRouter, tbDetail("unexpected router TCP reply with TTL ", label), tcpOut, seen)
		}
		if tcpPeer != nat44OutHostIP {
			return failVPPCheck(nat44CheckRouter, tbDetail("unexpected router TCP reply peer with TTL ", label), tcpOut, seen)
		}
		if !strings.Contains(tcpOut, nat44LabelRouter) {
			return failVPPCheck(nat44CheckRouter, tbDetail("unexpected router TCP reply label with TTL ", label), tcpOut, seen)
		}

		udpOut, ok := v.nat44UDPClient(container, nat44NSOut, nat44RtrUDPAddr, "", ttl, "rtr-udp")
		if !ok {
			return failVPPCheck(nat44CheckRouter, tbDetail("outside UDP to router failed with TTL ", label), udpOut, seen)
		}
		udpPeer, udpParsed := nat44ParsePeer(udpOut)
		if !udpParsed {
			return failVPPCheck(nat44CheckRouter, tbDetail("unexpected router UDP reply with TTL ", label), udpOut, seen)
		}
		if udpPeer != nat44OutHostIP {
			return failVPPCheck(nat44CheckRouter, tbDetail("unexpected router UDP reply peer with TTL ", label), udpOut, seen)
		}
		if !strings.Contains(udpOut, nat44LabelRouter) {
			return failVPPCheck(nat44CheckRouter, tbDetail("unexpected router UDP reply label with TTL ", label), udpOut, seen)
		}
	}

	rtrOut, ok := v.nat44TCPClient(container, "", nat44OutTCPAddr, nat44OutRtrIP, 0, "rtr-outbound")
	if !ok {
		return failVPPCheck(nat44CheckRouter, "router-initiated TCP to outside host failed", rtrOut, seen)
	}
	rtrPeer, rtrParsed := nat44ParsePeer(rtrOut)
	if !rtrParsed {
		return failVPPCheck(nat44CheckRouter, tbDetail("outside host saw unparsed router TCP reply, want ", nat44OutRtrIP), rtrOut, seen)
	}
	if rtrPeer != nat44OutRtrIP {
		return failVPPCheck(nat44CheckRouter,
			tbDetail("outside host saw router TCP source ", rtrPeer, ", want ", nat44OutRtrIP), rtrOut, seen)
	}

	// A-23: TTL 1 to the router MUST NOT pass while NAT is active on tap42.
	if ttl1Out, ttl1OK := v.nat44TCPClient(container, nat44NSOut, nat44RtrTCPAddr, "", 1, "rtr-ttl1"); ttl1OK {
		return failVPPCheck(nat44CheckRouter, "TCP to router with TTL 1 unexpectedly succeeded with NAT active (A-23)", ttl1Out, seen)
	}

	return passVPPCheck(nat44CheckRouter,
		"outside ping/TCP/UDP (default TTL and TTL 2) and router outbound TCP passed; TTL 1 dropped under NAT as documented")
}

func (v *VPP) checkNAT44DNATReply(container string, seen *collector) VPPCheck {
	out, ok := v.nat44TCPClient(container, nat44NSOut, nat44DNATPubAddr, "", 0, "dnat-web")
	if !ok {
		return failVPPCheck(nat44CheckDNAT, tbDetail("outside TCP to DNAT endpoint ", nat44DNATPubAddr, " failed"), out, seen)
	}
	if !strings.Contains(out, nat44LabelInside) {
		return failVPPCheck(nat44CheckDNAT, "DNAT reply did not come from inside server", out, seen)
	}
	peer, parsed := nat44ParsePeer(out)
	if !parsed {
		return failVPPCheck(nat44CheckDNAT, tbDetail("inside server saw unparsed DNAT reply, want ", nat44OutHostIP), out, seen)
	}
	if peer != nat44OutHostIP {
		return failVPPCheck(nat44CheckDNAT,
			tbDetail("inside server saw DNAT client source ", peer, ", want ", nat44OutHostIP), out, seen)
	}
	return passVPPCheck(nat44CheckDNAT,
		tbDetail("outside TCP to ", nat44DNATPubAddr, " reached inside server ", nat44InSrvAddr, " and received reply"))
}

func (v *VPP) checkNAT44RecommitKeepsSession(container string, daemon *running, seen *collector) (VPPCheck, error) {
	expect := tbDetail(nat44LabelOutside, " peer=", nat44OutRtrIP)
	hold, failTail, err := v.startNAT44TCPHold(container, nat44NSIn, nat44OutTCPAddr, expect, "recommit")
	if err != nil {
		return VPPCheck{}, err
	}
	if hold == nil {
		return failVPPCheck(nat44CheckRecommit,
			"long-lived TCP session did not complete initial exchange before reload", failTail, seen), nil
	}
	defer v.stopNAT44TCPHold(hold)

	// Reload with unchanged NAT plus a new filter chain (AC-5).
	nextCfg := vppNAT44Config(vppNAT44ConfigSpec{
		source:          nat44SourceMasquerade,
		withDNAT:        true,
		withExtraFilter: true,
	})
	if err := v.reloadNAT44AndAwait(container, nextCfg, daemon, seen); err != nil {
		return failVPPCheck(nat44CheckRecommit, err.Error(), "", seen), nil
	}

	ok, afterTail, err := v.finishNAT44TCPHold(container, hold)
	if err != nil {
		return VPPCheck{}, err
	}
	// refuse-by-default: guards appendVPPScenario -- the failed check is the answer, and it stops the run
	if !ok {
		return failVPPCheck(nat44CheckRecommit,
			"open translated TCP session failed to carry data after ACL-only recommit", afterTail, seen), nil
	}
	return passVPPCheck(nat44CheckRecommit,
		"open translated TCP session carried data across unchanged-NAT ACL recommit"), nil
}

func (v *VPP) checkNAT44SNATReply(container string, pool []string, seen *collector) VPPCheck {
	inside := v.checkNAT44SourceTraffic(container, nat44CheckSNAT, pool, seen)
	if inside.Verdict != VPPProofPass {
		return inside
	}
	rtrOut, ok := v.nat44TCPClient(container, "", nat44OutTCPAddr, nat44OutRtrIP, 0, "snat-rtr")
	if !ok {
		return failVPPCheck(nat44CheckSNAT, "router-initiated TCP to outside host failed under snat", rtrOut, seen)
	}
	peer, parsed := nat44ParsePeer(rtrOut)
	if !parsed {
		return failVPPCheck(nat44CheckSNAT,
			tbDetail("outside host saw unparsed router TCP reply, want one of ", strings.Join(pool, ",")), rtrOut, seen)
	}
	if !slices.Contains(pool, peer) {
		return failVPPCheck(nat44CheckSNAT,
			tbDetail("outside host saw router TCP source ", peer, ", want one of ", strings.Join(pool, ",")), rtrOut, seen)
	}
	return passVPPCheck(nat44CheckSNAT,
		tbDetail(inside.Detail, "; router outbound TCP translated to ", peer))
}

func (v *VPP) checkNAT44RangeShrunk(container string, seen *collector) (VPPCheck, error) {
	addrs, err := v.query(container, nat44ShowAddressesCmd)
	if err != nil {
		return VPPCheck{}, err
	}
	wantPresent := []string{nat44SNATAddr0, nat44SNATAddr1}
	wantAbsent := []string{nat44SNATAddr2}
	if !nat44ShowAddressesMatches(addrs, wantPresent, wantAbsent) {
		return failVPPCheck(nat44CheckRangeShrunk,
			"show nat44 addresses does not hold exactly the shrunk range 203.0.113.10-203.0.113.11", addrs, seen), nil
	}
	tcpOut, ok := v.nat44TCPClient(container, nat44NSIn, nat44OutTCPAddr, "", 0, "shrunk-tcp")
	// refuse-by-default: guards appendVPPScenario -- the failed check is the answer, and it stops the run
	if !ok {
		return failVPPCheck(nat44CheckRangeShrunk, "inside TCP failed after shrinking snat range", tcpOut, seen), nil
	}
	peer, parsed := nat44ParsePeer(tcpOut)
	// refuse-by-default: guards appendVPPScenario -- the failed check is the answer, and it stops the run
	if !parsed {
		return failVPPCheck(nat44CheckRangeShrunk,
			"outside host saw unparsed TCP reply, want one of 203.0.113.10,203.0.113.11", tcpOut, seen), nil
	}
	if !slices.Contains(wantPresent, peer) {
		return failVPPCheck(nat44CheckRangeShrunk,
			tbDetail("outside host saw TCP source ", peer, ", want one of 203.0.113.10,203.0.113.11"), tcpOut, seen), nil
	}
	return passVPPCheck(nat44CheckRangeShrunk,
		tbDetail("show nat44 addresses holds exactly 203.0.113.10-203.0.113.11; new TCP used ", peer),
		tailLines(addrs)...), nil
}

func (v *VPP) checkNAT44Removed(container string, seen *collector) (VPPCheck, error) {
	tcpOut, ok := v.nat44TCPClient(container, nat44NSIn, nat44OutTCPAddr, "", 0, "removed-tcp")
	// refuse-by-default: guards appendVPPScenario -- the failed check is the answer, and it stops the run
	if !ok {
		return failVPPCheck(nat44CheckRemoved, "inside TCP failed after removing NAT chains", tcpOut, seen), nil
	}
	peer, parsed := nat44ParsePeer(tcpOut)
	// refuse-by-default: guards appendVPPScenario -- the failed check is the answer, and it stops the run
	if !parsed {
		return failVPPCheck(nat44CheckRemoved,
			tbDetail("outside host saw unparsed TCP reply after NAT removal, want untranslated ", nat44InHostIP), tcpOut, seen), nil
	}
	if peer != nat44InHostIP {
		return failVPPCheck(nat44CheckRemoved,
			tbDetail("outside host saw TCP source ", peer, " after NAT removal, want untranslated ", nat44InHostIP), tcpOut, seen), nil
	}

	addrs, err := v.query(container, nat44ShowAddressesCmd)
	if err != nil {
		return VPPCheck{}, err
	}
	mappings, err := v.query(container, nat44ShowStaticMappingsCmd)
	if err != nil {
		return VPPCheck{}, err
	}
	ifaces, err := v.query(container, nat44ShowInterfacesCmd)
	if err != nil {
		return VPPCheck{}, err
	}
	if fault := nat44CleanStateFault(addrs, mappings, ifaces); fault != "" {
		return failVPPCheck(nat44CheckRemoved, fault, nat44StateEvidence(addrs, mappings, ifaces), seen), nil
	}
	return passVPPCheck(nat44CheckRemoved,
		tbDetail("after removing NAT chains, inside traffic arrived untranslated (", peer, ") and VPP holds no Ze NAT state")), nil
}

func (v *VPP) nat44TCPClient(container, ns, target, localIP string, ttl int, msg string) (string, bool) {
	args := []string{
		"-vpp-nat44-mode", nat44ProbeModeTCPClient,
		"-vpp-nat44-tcp", target,
		"-vpp-nat44-msg", msg,
	}
	if localIP != "" {
		args = append(args, "-vpp-nat44-local", localIP)
	}
	if ttl > 0 {
		args = append(args, "-vpp-nat44-ttl", strconv.Itoa(ttl))
	}
	return v.containerText(container, v.nat44ProbeArgv(ns, args...)...)
}

func (v *VPP) nat44UDPClient(container, ns, target, localIP string, ttl int, msg string) (string, bool) {
	args := []string{
		"-vpp-nat44-mode", nat44ProbeModeUDPClient,
		"-vpp-nat44-udp", target,
		"-vpp-nat44-msg", msg,
	}
	if localIP != "" {
		args = append(args, "-vpp-nat44-local", localIP)
	}
	if ttl > 0 {
		args = append(args, "-vpp-nat44-ttl", strconv.Itoa(ttl))
	}
	return v.containerText(container, v.nat44ProbeArgv(ns, args...)...)
}

func (v *VPP) nat44PingWithSource(container, srcNS, dstIP string, ttl int) (string, string, bool) {
	sniffSeen := newCollector(vppNAT44SnifferReady, vppNAT44ICMPSrcPrefix)
	sniffProc, err := startWatchedExec(v.ctx, v.Docker, interoplab.ContainerExec{
		Container: container,
		Command: v.nat44ProbeArgv(nat44NSOut,
			"-vpp-nat44-mode", nat44ProbeModeICMPSniff,
			"-vpp-nat44-local", dstIP,
		),
	}, "nat44-icmp> ", sniffSeen, v.Progress)
	if err != nil {
		return "", err.Error(), false
	}
	defer v.stopVPPProcess(sniffProc, sniffSeen)
	if !await(sniffSeen, vppNAT44SnifferReady, sniffProc, nat44ProbeWait) {
		return "", strings.Join(sniffSeen.tailLines(), "\n"), false
	}

	pingArgs := []string{"ip", "netns", fwWaitIPExec, srcNS, pingProgram, "-c", "1", "-W", "3"}
	if ttl > 0 {
		pingArgs = append(pingArgs, "-t", strconv.Itoa(ttl))
	}
	pingArgs = append(pingArgs, dstIP)
	pingOut, pingOK := v.containerText(container, pingArgs...)
	if !pingOK {
		return "", pingOut, false
	}
	if !await(sniffSeen, vppNAT44ICMPSrcPrefix, sniffProc, nat44ProbeWait) {
		return "", tbDetail(pingOut, "\nsniffer:\n", strings.Join(sniffSeen.tailLines(), "\n")), false
	}
	hits := sniffSeen.carrying(vppNAT44ICMPSrcPrefix)
	if len(hits) == 0 {
		return "", pingOut, false
	}
	src, parsed := nat44ParseICMPSource(hits[0])
	if !parsed {
		return "", hits[0], false
	}
	return src, pingOut, true
}

func nat44ParsePeer(output string) (string, bool) {
	for line := range strings.Lines(output) {
		_, after, found := strings.Cut(line, vppNAT44ReplyPrefix)
		if !found {
			continue
		}
		_, peerRest, hasPeer := strings.Cut(after, "peer=")
		if !hasPeer {
			continue
		}
		fields := strings.Fields(peerRest)
		if len(fields) == 0 {
			continue
		}
		return fields[0], true
	}
	return "", false
}

func nat44ParseICMPSource(line string) (string, bool) {
	_, rest, found := strings.Cut(line, vppNAT44ICMPSrcPrefix)
	if !found {
		return "", false
	}
	src := strings.TrimSpace(rest)
	if src == "" {
		return "", false
	}
	return src, true
}

func nat44ShowAddressesMatches(output string, present, absent []string) bool {
	for _, addr := range present {
		if !strings.Contains(output, addr) {
			return false
		}
	}
	for _, addr := range absent {
		if strings.Contains(output, addr) {
			return false
		}
	}
	return true
}

func nat44CleanStateFault(addrs, mappings, ifaces string) string {
	for _, leftover := range []string{
		nat44SNATAddr0, nat44SNATAddr1, nat44SNATAddr2,
		nat44OutRtrIP, nat44FollowLiveIP, nat44FollowOfflineIP, nat44SwapExtraIP, nat44TunnelOverlayRtr,
	} {
		if strings.Contains(addrs, leftover) {
			return tbDetail("VPP NAT44 pool still holds ", leftover, " after NAT removal")
		}
	}
	for line := range strings.Lines(mappings) {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		if strings.HasSuffix(trimmed, ":") {
			continue
		}
		return tbDetail("VPP NAT44 static mappings still hold entry ", trimmed, " after NAT removal")
	}
	for line := range strings.Lines(ifaces) {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		if strings.HasSuffix(trimmed, ":") {
			continue
		}
		return tbDetail("VPP NAT44 interfaces still list ", trimmed, " after NAT removal")
	}
	return ""
}
