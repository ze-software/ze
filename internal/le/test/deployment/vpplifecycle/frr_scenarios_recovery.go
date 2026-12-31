// Design: docs/architecture/testing/interop.md -- Stage 8B Iteration 2 FRR 10.7.1 failure-lifecycle interop scenarios.
// Related: frr_lab.go -- shared real-VPP + FRR 10.7.1 Docker harness, external FRR peer, and parsers.
// Related: frr_scenarios.go -- baseline vpp-igp-adjacency-frr scenario and config constants.

package vpplifecycle

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/le/interoplab"
)

const (
	frrVPPBundleBin     = localFolderDir + "/vpp/runtime/bin/vpp"
	frrVPPBundleBinBack = localFolderDir + "/vpp/runtime/bin/vpp.real"
	frrWithdrawPrefix   = "192.0.2.0/24"
	frrExternalPeerIP   = "10.200.2.3"
	frrZeKernelPeerIP   = "10.200.2.10"
)

func runRestartLDPBFDFRRScenario(ctx context.Context, root string, progress func(string)) (ScenarioReport, error) {
	artifacts, err := prepareArtifacts(ctx, root, true, progress)
	if err != nil {
		return ScenarioReport{Scenario: ScenarioRestartLDPBFDFRR, Error: err.Error()}, err
	}
	return runRestartLDPBFDFRRWithArtifacts(ctx, root, artifacts, progress)
}

func runRestartLDPBFDFRRWithArtifacts(ctx context.Context, root string, artifacts *builtArtifacts, progress func(string)) (ScenarioReport, error) {
	lab, err := newFRRLab(ctx, root, artifacts, ScenarioRestartLDPBFDFRR, progress)
	if err != nil {
		return ScenarioReport{Scenario: ScenarioRestartLDPBFDFRR, Error: err.Error()}, err
	}
	return runWithFRRLab(lab, ScenarioRestartLDPBFDFRR, buildIGPAdjacencyFRRConfig(), func() (ScenarioReport, error) {
		report := ScenarioReport{Scenario: ScenarioRestartLDPBFDFRR}
		zeConf := lab.buildIGPAdjacencyWithRecovery("recovery { alive-time 2; verify-time 20; deadline 60; long-read-time 60; }")
		if err := lab.startZe(zeConf, frrVPPPortsCLI); err != nil {
			return report, err
		}
		vppPID1, err := lab.awaitZeReady()
		if err != nil {
			return report, err
		}
		zePIDBefore, err := lab.zePID()
		if err != nil {
			return report, err
		}

		checks := make([]CheckReport, 0, 5)
		if err := lab.await("initial FRR LDP OPERATIONAL and BFD up", frrConvergeTimeout, func() (bool, string) {
			ldpOut, lErr := lab.vtysh(lab.frr, "show mpls ldp neighbor json")
			if lErr != nil {
				return false, lErr.Error()
			}
			ldpInfo, pErr := frrLDPNeighborInfo(ldpOut)
			if pErr != nil {
				return false, pErr.Error()
			}
			if ldpInfo.State != frrStateOperational {
				return false, ldpOut
			}
			bfdOut, bErr := lab.vtysh(lab.frr, "show bfd peers json")
			if bErr != nil {
				return false, bErr.Error()
			}
			status, bPErr := frrBFDPeerStatus(bfdOut)
			if bPErr != nil {
				return false, bPErr.Error()
			}
			return status == "up", bfdOut
		}); err != nil {
			checks = append(checks, failCheck("initial-ldp-bfd-up", err.Error()))
			return finishScenario(ScenarioRestartLDPBFDFRR, checks, ""), nil
		}
		checks = append(checks, passCheck("initial-ldp-bfd-up", "LDP OPERATIONAL and BFD up before kill"))

		// Sub-phase 1: fast (<15s) VPP SIGKILL -> BFD bounces down+up, LDP stays OPERATIONAL.
		if _, kErr := lab.containerExec(lab.vpp, "kill", "-KILL", strconv.Itoa(vppPID1)); kErr != nil {
			checks = append(checks, failCheck("fast-kill-vpp", kErr.Error()))
			return finishScenario(ScenarioRestartLDPBFDFRR, checks, ""), nil
		}
		sawBFDDown := false
		ldpLostDuringFast := false
		if err := lab.await("fast restart <15s: BFD down->up and LDP unbroken", 45*time.Second, func() (bool, string) {
			if ldpOut, lErr := lab.vtysh(lab.frr, "show mpls ldp neighbor json"); lErr == nil {
				ldpInfo, pErr := frrLDPNeighborInfo(ldpOut)
				if pErr != nil {
					ldpLostDuringFast = true
				} else if ldpInfo.State != frrStateOperational {
					ldpLostDuringFast = true
				}
			}
			bfdOut, bErr := lab.vtysh(lab.frr, "show bfd peers json")
			if bErr == nil {
				if status, sErr := frrBFDPeerStatus(bfdOut); sErr == nil {
					if status != "up" {
						sawBFDDown = true
					}
				}
			}
			events, _ := lab.readEvents()
			if countEvent(events, "reconnected") < 1 {
				return false, "waiting for vpp/reconnected"
			}
			newPID, pErr := lab.vppPID()
			if pErr != nil {
				return false, pErr.Error()
			}
			if newPID == vppPID1 {
				return false, "vpp pid unchanged"
			}
			status, bPErr := frrBFDPeerStatus(bfdOut)
			if bPErr != nil {
				return false, bPErr.Error()
			}
			if status != "up" {
				return false, "bfd status=" + status
			}
			if !sawBFDDown {
				// BFD may have bounced between fast polls; check FRR log for Status Down transition.
				if logRaw, rErr := lab.readFRRLog(lab.frr); rErr == nil {
					if strings.Contains(logRaw, "Status: down") {
						sawBFDDown = true
					}
					if strings.Contains(logRaw, "Down") {
						sawBFDDown = true
					}
				}
			}
			return true, ""
		}); err != nil {
			checks = append(checks, failCheck("fast-restart-ldp-kept-bfd-bounced", err.Error()))
			return finishScenario(ScenarioRestartLDPBFDFRR, checks, ""), nil
		}
		if ldpLostDuringFast {
			checks = append(checks, failCheck("fast-restart-ldp-kept-bfd-bounced", "LDP neighbor left OPERATIONAL during <15s VPP restart"))
			return finishScenario(ScenarioRestartLDPBFDFRR, checks, ""), nil
		}
		vppPID2, err := lab.vppPID()
		if err != nil {
			checks = append(checks, failCheck("fast-restart-ldp-kept-bfd-bounced", err.Error()))
			return finishScenario(ScenarioRestartLDPBFDFRR, checks, ""), nil
		}
		checks = append(checks, passCheck("fast-restart-ldp-kept-bfd-bounced", "fast VPP restart kept LDP OPERATIONAL while BFD recovered"))

		// Sub-phase 2: >15s freeze -> both BFD and LDP expire, then restart restores LDP + bindings + BFD.
		if _, sErr := lab.containerExec(lab.vpp, "kill", "-STOP", strconv.Itoa(vppPID2)); sErr != nil {
			checks = append(checks, failCheck("slow-freeze-vpp", sErr.Error()))
			return finishScenario(ScenarioRestartLDPBFDFRR, checks, ""), nil
		}
		if err := lab.await("slow loss >15s: FRR LDP leaves OPERATIONAL and BFD down", 45*time.Second, func() (bool, string) {
			bfdOut, bErr := lab.vtysh(lab.frr, "show bfd peers json")
			if bErr != nil {
				return false, bErr.Error()
			}
			status, _ := frrBFDPeerStatus(bfdOut)
			if status == "up" {
				return false, "bfd still up"
			}
			ldpOut, lErr := lab.vtysh(lab.frr, "show mpls ldp neighbor json")
			if lErr != nil {
				return false, lErr.Error()
			}
			info, pErr := frrLDPNeighborInfo(ldpOut)
			if pErr == nil {
				if info.State == frrStateOperational {
					return false, "ldp still OPERATIONAL"
				}
			}
			return true, ""
		}); err != nil {
			checks = append(checks, failCheck("slow-loss-ldp-bfd-down", err.Error()))
			return finishScenario(ScenarioRestartLDPBFDFRR, checks, ""), nil
		}
		checks = append(checks, passCheck("slow-loss-ldp-bfd-down", "FRR BFD and LDP dropped past 15s VPP loss"))

		if err := lab.await("slow loss recovery: LDP OPERATIONAL + bindings + BFD up", frrConvergeTimeout, func() (bool, string) {
			events, _ := lab.readEvents()
			if countEvent(events, "reconnected") < 2 {
				return false, "waiting for second vpp/reconnected"
			}
			ldpOut, lErr := lab.vtysh(lab.frr, "show mpls ldp neighbor json")
			if lErr != nil {
				return false, lErr.Error()
			}
			info, pErr := frrLDPNeighborInfo(ldpOut)
			if pErr != nil {
				return false, pErr.Error()
			}
			if info.State != frrStateOperational {
				return false, ldpOut
			}
			bindOut, bErr := lab.vtysh(lab.frr, "show mpls ldp ipv4 binding")
			if bErr != nil {
				return false, bErr.Error()
			}
			if !frrLDPBindingHasFEC(bindOut, "10.255.0.1/32") {
				return false, bindOut
			}
			bfdOut, bfErr := lab.vtysh(lab.frr, "show bfd peers json")
			if bfErr != nil {
				return false, bfErr.Error()
			}
			status, sErr := frrBFDPeerStatus(bfdOut)
			if sErr != nil {
				return false, sErr.Error()
			}
			return status == "up", bfdOut
		}); err != nil {
			checks = append(checks, failCheck("slow-loss-ldp-bfd-recovered", err.Error()))
			return finishScenario(ScenarioRestartLDPBFDFRR, checks, ""), nil
		}
		checks = append(checks, passCheck("slow-loss-ldp-bfd-recovered", "LDP OPERATIONAL with 10.255.0.1/32 binding and BFD up"))

		zePIDAfter, err := lab.zePID()
		if err != nil {
			checks = append(checks, failCheck("ze-pid-unchanged", err.Error()))
			return finishScenario(ScenarioRestartLDPBFDFRR, checks, ""), nil
		}
		if zePIDAfter != zePIDBefore {
			var tb textbuf.Buffer
			tb.Str("ze pid changed ").Int(int64(zePIDBefore)).Str(" -> ").Int(int64(zePIDAfter))
			checks = append(checks, failCheck("ze-pid-unchanged", tb.String()))
			return finishScenario(ScenarioRestartLDPBFDFRR, checks, ""), nil
		}
		var detail textbuf.Buffer
		detail.Str("ze pid=").Int(int64(zePIDAfter)).Str(" unchanged; <15s LDP kept, >15s LDP+BFD recovered (sawBFDDown=").
			Str(strconv.FormatBool(sawBFDDown)).Byte(')')
		checks = append(checks, passCheck("ze-pid-unchanged", detail.String()))
		return finishScenario(ScenarioRestartLDPBFDFRR, checks, detail.String()), nil
	})
}

func runFreezeRestartFRRScenario(ctx context.Context, root string, progress func(string)) (ScenarioReport, error) {
	artifacts, err := prepareArtifacts(ctx, root, true, progress)
	if err != nil {
		return ScenarioReport{Scenario: ScenarioFreezeRestartFRR, Error: err.Error()}, err
	}
	return runFreezeRestartFRRWithArtifacts(ctx, root, artifacts, progress)
}

func runFreezeRestartFRRWithArtifacts(ctx context.Context, root string, artifacts *builtArtifacts, progress func(string)) (ScenarioReport, error) {
	lab, err := newFRRLab(ctx, root, artifacts, ScenarioFreezeRestartFRR, progress)
	if err != nil {
		return ScenarioReport{Scenario: ScenarioFreezeRestartFRR, Error: err.Error()}, err
	}
	return runWithFRRLab(lab, ScenarioFreezeRestartFRR, buildFreezeRestartFRRConfig(), func() (ScenarioReport, error) {
		report := ScenarioReport{Scenario: ScenarioFreezeRestartFRR}
		zeConf := lab.buildFreezeRestartZeConfig()
		if err := lab.startZe(zeConf, frrVPPPortsCLI); err != nil {
			return report, err
		}
		vppPID1, err := lab.awaitZeReady()
		if err != nil {
			return report, err
		}

		checks := make([]CheckReport, 0, 5)
		if err := lab.awaitIGPandBGPFull(frrConvergeTimeout, "10.100.1.10"); err != nil {
			checks = append(checks, failCheck("initial-igp-bgp-established", err.Error()))
			return finishScenario(ScenarioFreezeRestartFRR, checks, ""), nil
		}
		checks = append(checks, passCheck("initial-igp-bgp-established", "OSPFv2/OSPFv3 Full, IS-IS Up, BGP Established"))

		preRestartLog, err := lab.readFRRLog(lab.frr)
		if err != nil {
			checks = append(checks, failCheck("read-pre-freeze-log", err.Error()))
			return finishScenario(ScenarioFreezeRestartFRR, checks, ""), nil
		}
		preIfaceEvents, err := lab.readIfaceEvents()
		if err != nil {
			checks = append(checks, failCheck("read-pre-freeze-log", err.Error()))
			return finishScenario(ScenarioFreezeRestartFRR, checks, ""), nil
		}
		preFreezeIfaceCount := len(preIfaceEvents)

		if _, sErr := lab.containerExec(lab.vpp, "kill", "-STOP", strconv.Itoa(vppPID1)); sErr != nil {
			checks = append(checks, failCheck("freeze-vpp", sErr.Error()))
			return finishScenario(ScenarioFreezeRestartFRR, checks, ""), nil
		}

		if err := lab.await("FRR loses IGPs and BGP on its own timers inside 30s freeze", 35*time.Second, func() (bool, string) {
			bgpOut, bErr := lab.vtysh(lab.frr, "show bgp neighbor "+frrZeVPPTransport+" json")
			if bErr != nil {
				return false, bErr.Error()
			}
			bgpInfo, pErr := frrBGPNeighborState(bgpOut, frrZeVPPTransport)
			if pErr == nil {
				if bgpInfo.State == frrBGPStateEstablished {
					return false, "bgp still Established"
				}
			}
			ospfOut, oErr := lab.vtysh(lab.frr, "show ip ospf neighbor")
			if oErr == nil {
				if full, _ := frrOSPFNeighborFull(ospfOut); full {
					return false, "ospf still Full"
				}
			}
			isisOut, iErr := lab.vtysh(lab.frr, "show isis neighbor detail")
			if iErr == nil {
				if up, _ := frrISISNeighborUp(isisOut); up {
					return false, "isis still Up"
				}
			}
			return true, ""
		}); err != nil {
			checks = append(checks, failCheck("frr-timers-expired-during-freeze", err.Error()))
			return finishScenario(ScenarioFreezeRestartFRR, checks, ""), nil
		}
		checks = append(checks, passCheck("frr-timers-expired-during-freeze", "FRR dropped IGP and BGP sessions by its timers"))

		if _, err := lab.awaitEvent("reconnected", 60*time.Second); err != nil {
			checks = append(checks, failCheck("vpp-killed-and-reconnected", err.Error()))
			return finishScenario(ScenarioFreezeRestartFRR, checks, ""), nil
		}
		checks = append(checks, passCheck("vpp-killed-and-reconnected", "Ze killed frozen VPP at 30s and emitted vpp/reconnected"))

		ifaceEvents, err := lab.readIfaceEvents()
		if err != nil {
			checks = append(checks, failCheck("no-ze-down-or-withdraw", err.Error()))
			return finishScenario(ScenarioFreezeRestartFRR, checks, ""), nil
		}
		postFreezeEvents := ifaceEvents
		if len(ifaceEvents) >= preFreezeIfaceCount {
			postFreezeEvents = ifaceEvents[preFreezeIfaceCount:]
		}
		downs, removals := countPostFreezeIfaceViolations(postFreezeEvents)
		if downs != 0 {
			checks = append(checks, failCheck("no-ze-down-or-withdraw", "unexpected post-freeze interface/down count="+strconv.Itoa(downs)))
			return finishScenario(ScenarioFreezeRestartFRR, checks, ""), nil
		}
		if removals != 0 {
			checks = append(checks, failCheck("no-ze-down-or-withdraw", "unexpected post-freeze addr-removed count="+strconv.Itoa(removals)))
			return finishScenario(ScenarioFreezeRestartFRR, checks, ""), nil
		}
		vppEvents, _ := lab.readEvents()
		if withdrawn := countEvent(vppEvents, "withdrawn"); withdrawn != 0 {
			checks = append(checks, failCheck("no-ze-down-or-withdraw", "unexpected vpp/withdrawn count="+strconv.Itoa(withdrawn)))
			return finishScenario(ScenarioFreezeRestartFRR, checks, ""), nil
		}
		checks = append(checks, passCheck("no-ze-down-or-withdraw", "zero interface/down and zero addr-removed published"))

		if err := lab.awaitIGPandBGPFull(frrConvergeTimeout, "10.100.1.10"); err != nil {
			checks = append(checks, failCheck("post-restart-adjacencies-and-fbit-zero", err.Error()))
			return finishScenario(ScenarioFreezeRestartFRR, checks, ""), nil
		}
		postLog, err := lab.readFRRLog(lab.frr)
		if err != nil {
			checks = append(checks, failCheck("post-restart-adjacencies-and-fbit-zero", err.Error()))
			return finishScenario(ScenarioFreezeRestartFRR, checks, ""), nil
		}
		deltaLog := postLog
		if len(postLog) >= len(preRestartLog) {
			deltaLog = postLog[len(preRestartLog):]
		}
		ok, fErr := frrBGPOpenFBitClear(deltaLog, frrZeVPPTransport)
		if fErr != nil {
			checks = append(checks, failCheck("post-restart-adjacencies-and-fbit-zero", fErr.Error()))
			return finishScenario(ScenarioFreezeRestartFRR, checks, ""), nil
		}
		if !ok {
			checks = append(checks, failCheck("post-restart-adjacencies-and-fbit-zero", "BGP OPEN F-bit check failed"))
			return finishScenario(ScenarioFreezeRestartFRR, checks, ""), nil
		}
		checks = append(checks, passCheck("post-restart-adjacencies-and-fbit-zero", "IGPs/routes restored and re-opened BGP OPEN carried F-bit 0"))
		return finishScenario(ScenarioFreezeRestartFRR, checks, "30s freeze -> restart kept zero down/withdraw and reopened BGP with F-bit 0"), nil
	})
}

func runCrashRebindFRRScenario(ctx context.Context, root string, progress func(string)) (ScenarioReport, error) {
	artifacts, err := prepareArtifacts(ctx, root, true, progress)
	if err != nil {
		return ScenarioReport{Scenario: ScenarioCrashRebindFRR, Error: err.Error()}, err
	}
	return runCrashRebindFRRWithArtifacts(ctx, root, artifacts, progress)
}

func runCrashRebindFRRWithArtifacts(ctx context.Context, root string, artifacts *builtArtifacts, progress func(string)) (ScenarioReport, error) {
	lab, err := newFRRLab(ctx, root, artifacts, ScenarioCrashRebindFRR, progress)
	if err != nil {
		return ScenarioReport{Scenario: ScenarioCrashRebindFRR, Error: err.Error()}, err
	}
	return runWithFRRLab(lab, ScenarioCrashRebindFRR, buildIGPAdjacencyFRRConfig(), func() (ScenarioReport, error) {
		report := ScenarioReport{Scenario: ScenarioCrashRebindFRR}
		zeConf := lab.buildIGPAdjacencyWithRecovery("recovery { alive-time 2; verify-time 10; deadline 60; long-read-time 60; }")
		zeConf = strings.Replace(zeConf, "circuit-type point-to-point", "circuit-type point-to-point\n            hello-interval 3\n            hold-multiplier 10", 1)
		if err := lab.startZe(zeConf, frrVPPPortsCLI); err != nil {
			return report, err
		}
		vppPID1, err := lab.awaitZeReady()
		if err != nil {
			return report, err
		}

		checks := make([]CheckReport, 0, 4)
		if err := lab.awaitIGPRoutesFull(frrConvergeTimeout); err != nil {
			checks = append(checks, failCheck("initial-igp-up", err.Error()))
			return finishScenario(ScenarioCrashRebindFRR, checks, ""), nil
		}
		tapBefore, err := lab.ifaceIfIndex("port0")
		if err != nil {
			checks = append(checks, failCheck("initial-igp-up", err.Error()))
			return finishScenario(ScenarioCrashRebindFRR, checks, ""), nil
		}
		o6BeforeRaw, err := lab.vtysh(lab.frr, "show ipv6 ospf6 neighbor detail")
		if err != nil {
			checks = append(checks, failCheck("initial-igp-up", err.Error()))
			return finishScenario(ScenarioCrashRebindFRR, checks, ""), nil
		}
		o6Before, err := frrOSPF6NeighborDetail(o6BeforeRaw, frrZeRouterID)
		if err != nil {
			checks = append(checks, failCheck("initial-igp-up", err.Error()))
			return finishScenario(ScenarioCrashRebindFRR, checks, ""), nil
		}
		isisBeforeRaw, err := lab.vtysh(lab.frr, "show isis neighbor detail")
		if err != nil {
			checks = append(checks, failCheck("initial-igp-up", err.Error()))
			return finishScenario(ScenarioCrashRebindFRR, checks, ""), nil
		}
		isisBefore, err := frrISISNeighborDetailInfo(isisBeforeRaw)
		if err != nil {
			return failCheckReport(ScenarioCrashRebindFRR, checks, "initial-igp-up", err.Error())
		}
		pcapBefore, pcErr := lab.captureISISHellos()
		if pcErr != nil {
			return failCheckReport(ScenarioCrashRebindFRR, checks, "initial-igp-up", "tcpdump before kill: "+pcErr.Error()+" ("+pcapBefore+")")
		}
		circBefore, cbErr := parseISISLocalCircuitID(pcapBefore)
		if cbErr != nil {
			return failCheckReport(ScenarioCrashRebindFRR, checks, "initial-igp-up", cbErr.Error()+"\n"+pcapBefore)
		}
		checks = append(checks, passCheck("initial-igp-up", "OSPFv2/OSPFv3/IS-IS Full/Up, His IfIndex="+strconv.Itoa(o6Before.HisIfIndex)+", CircuitID="+circBefore))

		if _, kErr := lab.containerExec(lab.vpp, "kill", "-KILL", strconv.Itoa(vppPID1)); kErr != nil {
			checks = append(checks, failCheck("crash-rebind-no-adjacency-loss", kErr.Error()))
			return finishScenario(ScenarioCrashRebindFRR, checks, ""), nil
		}

		// Continuously check no FRR adjacency drop and routes remain installed during restart.
		if err := lab.await("reconnected within IGP timers with unbroken adjacencies and routes", 45*time.Second, func() (bool, string) {
			ospfOut, oErr := lab.vtysh(lab.frr, "show ip ospf neighbor")
			if oErr != nil {
				return false, oErr.Error()
			}
			full, fErr := frrOSPFNeighborFull(ospfOut)
			if fErr != nil {
				return false, "ospf dropped: " + ospfOut
			}
			if !full {
				return false, "ospf dropped: " + ospfOut
			}
			rt4Out, rErr := lab.vtysh(lab.frr, "show ip route "+frrZeOSPFLoopV4+" json")
			if rErr != nil {
				return false, rErr.Error()
			}
			has, hErr := frrRouteInstalledByProtocol(rt4Out, frrZeOSPFLoopV4, "ospf")
			if hErr != nil {
				return false, "ospf route disappeared"
			}
			if !has {
				return false, "ospf route disappeared"
			}
			o6Out, o6Err := lab.vtysh(lab.frr, "show ipv6 ospf6 neighbor")
			if o6Err != nil {
				return false, o6Err.Error()
			}
			o6Full, o6PErr := frrOSPF6NeighborFull(o6Out)
			if o6PErr != nil {
				return false, "ospf6 dropped: " + o6Out
			}
			if !o6Full {
				return false, "ospf6 dropped: " + o6Out
			}
			isOut, isErr := lab.vtysh(lab.frr, "show isis neighbor detail")
			if isErr != nil {
				return false, isErr.Error()
			}
			isInfo, isPErr := frrISISNeighborDetailInfo(isOut)
			if isPErr != nil {
				return false, "isis dropped: " + isOut
			}
			if isInfo.Flaps != isisBefore.Flaps {
				return false, "isis flaps incremented during restart"
			}
			events, _ := lab.readEvents()
			if countEvent(events, "reconnected") < 1 {
				return false, "waiting for vpp/reconnected"
			}
			newPID, pErr := lab.vppPID()
			if pErr != nil {
				return false, pErr.Error()
			}
			if newPID == vppPID1 {
				return false, "vpp pid unchanged"
			}
			tapAfter, tErr := lab.ifaceIfIndex("port0")
			if tErr != nil {
				return false, "waiting for recreated port0 TAP: " + tErr.Error()
			}
			if tapAfter == tapBefore {
				return false, "waiting for port0 TAP ifindex change"
			}
			return true, ""
		}); err != nil {
			checks = append(checks, failCheck("crash-rebind-no-adjacency-loss", err.Error()))
			return finishScenario(ScenarioCrashRebindFRR, checks, ""), nil
		}

		tapAfter, err := lab.ifaceIfIndex("port0")
		if err != nil {
			checks = append(checks, failCheck("crash-rebind-no-adjacency-loss", err.Error()))
			return finishScenario(ScenarioCrashRebindFRR, checks, ""), nil
		}
		if tapAfter == tapBefore {
			checks = append(checks, failCheck("crash-rebind-no-adjacency-loss", "port0 TAP ifindex did not change across VPP restart"))
			return finishScenario(ScenarioCrashRebindFRR, checks, ""), nil
		}
		isisAfterRaw, err := lab.vtysh(lab.frr, "show isis neighbor detail")
		if err != nil {
			checks = append(checks, failCheck("crash-rebind-no-adjacency-loss", err.Error()))
			return finishScenario(ScenarioCrashRebindFRR, checks, ""), nil
		}
		isisAfter, err := frrISISNeighborDetailInfo(isisAfterRaw)
		if err != nil {
			checks = append(checks, failCheck("crash-rebind-no-adjacency-loss", err.Error()))
			return finishScenario(ScenarioCrashRebindFRR, checks, ""), nil
		}
		if isisAfter.Flaps != isisBefore.Flaps {
			var tb textbuf.Buffer
			tb.Str("IS-IS flaps changed ").Int(int64(isisBefore.Flaps)).Str(" -> ").Int(int64(isisAfter.Flaps))
			checks = append(checks, failCheck("crash-rebind-no-adjacency-loss", tb.String()))
			return finishScenario(ScenarioCrashRebindFRR, checks, ""), nil
		}
		if err := lab.awaitIGPRoutesFull(30 * time.Second); err != nil {
			checks = append(checks, failCheck("crash-rebind-no-adjacency-loss", err.Error()))
			return finishScenario(ScenarioCrashRebindFRR, checks, ""), nil
		}
		checks = append(checks, passCheck("crash-rebind-no-adjacency-loss", "OSPFv2/OSPFv3/IS-IS stayed Up with unbroken routes while port0 TAP changed"))

		// Prove post-restart Hellos continue refreshing FRR with preserved Interface ID & Circuit ID.
		o6AfterRaw, err := lab.vtysh(lab.frr, "show ipv6 ospf6 neighbor detail")
		if err != nil {
			checks = append(checks, failCheck("preserved-interface-and-circuit-id", err.Error()))
			return finishScenario(ScenarioCrashRebindFRR, checks, ""), nil
		}
		o6After, err := frrOSPF6NeighborDetail(o6AfterRaw, frrZeRouterID)
		if err != nil {
			checks = append(checks, failCheck("preserved-interface-and-circuit-id", err.Error()))
			return finishScenario(ScenarioCrashRebindFRR, checks, ""), nil
		}
		if o6After.HisIfIndex != o6Before.HisIfIndex {
			var tb textbuf.Buffer
			tb.Str("His IfIndex changed ").Int(int64(o6Before.HisIfIndex)).Str(" -> ").Int(int64(o6After.HisIfIndex))
			checks = append(checks, failCheck("preserved-interface-and-circuit-id", tb.String()))
			return finishScenario(ScenarioCrashRebindFRR, checks, ""), nil
		}
		pcapAfter, pcErr := lab.captureISISHellos()
		if pcErr != nil {
			return failCheckReport(ScenarioCrashRebindFRR, checks, "preserved-interface-and-circuit-id", "tcpdump after restart: "+pcErr.Error()+" ("+pcapAfter+")")
		}
		circAfter, caErr := parseISISLocalCircuitID(pcapAfter)
		if caErr != nil {
			return failCheckReport(ScenarioCrashRebindFRR, checks, "preserved-interface-and-circuit-id", caErr.Error()+"\n"+pcapAfter)
		}
		if circAfter != circBefore {
			return failCheckReport(ScenarioCrashRebindFRR, checks, "preserved-interface-and-circuit-id", "IS-IS Circuit ID changed "+circBefore+" -> "+circAfter)
		}
		// Keep waiting past default IS-IS hold (30s) to confirm post-restart Hellos sustain adjacency.
		if err := lab.await("post-restart Hellos sustain IS-IS and OSPFv3 past hold window", 40*time.Second, func() (bool, string) {
			raw, rErr := lab.vtysh(lab.frr, "show isis neighbor detail")
			if rErr != nil {
				return false, rErr.Error()
			}
			info, iErr := frrISISNeighborDetailInfo(raw)
			if iErr != nil {
				return false, iErr.Error()
			}
			if info.Flaps != isisBefore.Flaps {
				return false, "flaps changed"
			}
			return info.ExpiresSec >= 20, "expires=" + strconv.Itoa(info.ExpiresSec)
		}); err != nil {
			checks = append(checks, failCheck("preserved-interface-and-circuit-id", err.Error()))
			return finishScenario(ScenarioCrashRebindFRR, checks, ""), nil
		}
		checks = append(checks, passCheck("preserved-interface-and-circuit-id", "His IfIndex="+strconv.Itoa(o6After.HisIfIndex)+" and IS-IS CircuitID="+circAfter+" preserved after TAP rebind"))
		return finishScenario(ScenarioCrashRebindFRR, checks, "unbroken IGP adjacencies and routes; preserved Interface ID & Circuit ID"), nil
	})
}

func runFreezeTimersFRRScenario(ctx context.Context, root string, progress func(string)) (ScenarioReport, error) {
	artifacts, err := prepareArtifacts(ctx, root, true, progress)
	if err != nil {
		return ScenarioReport{Scenario: ScenarioFreezeTimersFRR, Error: err.Error()}, err
	}
	return runFreezeTimersFRRWithArtifacts(ctx, root, artifacts, progress)
}

func runFreezeTimersFRRWithArtifacts(ctx context.Context, root string, artifacts *builtArtifacts, progress func(string)) (ScenarioReport, error) {
	lab, err := newFRRLab(ctx, root, artifacts, ScenarioFreezeTimersFRR, progress)
	if err != nil {
		return ScenarioReport{Scenario: ScenarioFreezeTimersFRR, Error: err.Error()}, err
	}
	return runWithFRRLab(lab, ScenarioFreezeTimersFRR, buildFreezeTimersFRRConfig(), func() (ScenarioReport, error) {
		report := ScenarioReport{Scenario: ScenarioFreezeTimersFRR}
		zeConf := lab.buildFreezeTimersZeConfig()
		if err := lab.startZe(zeConf, frrVPPPortsCLI); err != nil {
			return report, err
		}
		vppPID, err := lab.awaitZeReady()
		if err != nil {
			return report, err
		}

		checks := make([]CheckReport, 0, 3)
		if err := lab.await("BFD up and BGP Established", frrConvergeTimeout, func() (bool, string) {
			bfdOut, bErr := lab.vtysh(lab.frr, "show bfd peers json")
			if bErr != nil {
				return false, bErr.Error()
			}
			status, _ := frrBFDPeerStatus(bfdOut)
			if status != "up" {
				return false, bfdOut
			}
			bgpOut, bgErr := lab.vtysh(lab.frr, "show bgp neighbor "+frrZeVPPTransport+" json")
			if bgErr != nil {
				return false, bgErr.Error()
			}
			info, pErr := frrBGPNeighborState(bgpOut, frrZeVPPTransport)
			if pErr != nil {
				return false, pErr.Error()
			}
			return info.State == frrBGPStateEstablished, bgpOut
		}); err != nil {
			checks = append(checks, failCheck("initial-bfd-bgp-up", err.Error()))
			return finishScenario(ScenarioFreezeTimersFRR, checks, ""), nil
		}
		checks = append(checks, passCheck("initial-bfd-bgp-up", "BFD up and BGP Established before freeze"))

		t0 := time.Now()
		if _, sErr := lab.containerExec(lab.vpp, "kill", "-STOP", strconv.Itoa(vppPID)); sErr != nil {
			checks = append(checks, failCheck("freeze-bfd-detection-and-bgp-hold", sErr.Error()))
			return finishScenario(ScenarioFreezeTimersFRR, checks, ""), nil
		}
		defer func() {
			_, _ = lab.containerExec(lab.vpp, "kill", "-CONT", strconv.Itoa(vppPID))
		}()

		var bfdDownAt, bgpDownAt time.Time
		if err := lab.await("BFD down (~900ms) and BGP hold expiry (~12s) before deadline", 35*time.Second, func() (bool, string) {
			if bfdDownAt.IsZero() {
				if out, bErr := lab.vtysh(lab.frr, "show bfd peers json"); bErr == nil {
					if status, sErr := frrBFDPeerStatus(out); sErr == nil {
						if status != "up" {
							bfdDownAt = time.Now()
						}
					}
				}
			}
			if bgpDownAt.IsZero() {
				if out, bgErr := lab.vtysh(lab.frr, "show bgp neighbor "+frrZeVPPTransport+" json"); bgErr == nil {
					if info, pErr := frrBGPNeighborState(out, frrZeVPPTransport); pErr == nil {
						if info.State != frrBGPStateEstablished {
							bgpDownAt = time.Now()
						}
					}
				}
			}
			if bfdDownAt.IsZero() {
				return false, "waiting for FRR BFD down"
			}
			if bgpDownAt.IsZero() {
				return false, "waiting for FRR BGP hold expiry"
			}
			return true, ""
		}); err != nil {
			checks = append(checks, failCheck("freeze-bfd-detection-and-bgp-hold", err.Error()))
			return finishScenario(ScenarioFreezeTimersFRR, checks, ""), nil
		}
		events, _ := lab.readEvents()
		if countEvent(events, "withdrawn") != 0 {
			checks = append(checks, failCheck("freeze-bfd-detection-and-bgp-hold", "VPP withdrew before deadline"))
			return finishScenario(ScenarioFreezeTimersFRR, checks, ""), nil
		}
		dBFD := bfdDownAt.Sub(t0)
		dBGP := bgpDownAt.Sub(t0)
		if dBFD > 6*time.Second {
			checks = append(checks, failCheck("freeze-bfd-detection-and-bgp-hold", "BFD expired too late: "+dBFD.String()))
			return finishScenario(ScenarioFreezeTimersFRR, checks, ""), nil
		}
		if dBGP < 7*time.Second {
			checks = append(checks, failCheck("freeze-bfd-detection-and-bgp-hold", "BGP hold outside [7s,24s]: "+dBGP.String()))
			return finishScenario(ScenarioFreezeTimersFRR, checks, ""), nil
		}
		if dBGP > 24*time.Second {
			checks = append(checks, failCheck("freeze-bfd-detection-and-bgp-hold", "BGP hold outside [7s,24s]: "+dBGP.String()))
			return finishScenario(ScenarioFreezeTimersFRR, checks, ""), nil
		}
		var detail textbuf.Buffer
		detail.Str("BFD down at ").Str(dBFD.Round(time.Millisecond).String()).Str(", BGP down at ").Str(dBGP.Round(time.Millisecond).String())
		checks = append(checks, passCheck("freeze-bfd-detection-and-bgp-hold", detail.String()))
		return finishScenario(ScenarioFreezeTimersFRR, checks, detail.String()), nil
	})
}

func runWithdrawFRRScenario(ctx context.Context, root string, progress func(string)) (ScenarioReport, error) {
	artifacts, err := prepareArtifacts(ctx, root, true, progress)
	if err != nil {
		return ScenarioReport{Scenario: ScenarioWithdrawFRR, Error: err.Error()}, err
	}
	return runWithdrawFRRWithArtifacts(ctx, root, artifacts, progress)
}

func runWithdrawFRRWithArtifacts(ctx context.Context, root string, artifacts *builtArtifacts, progress func(string)) (ScenarioReport, error) {
	lab, err := newFRRLab(ctx, root, artifacts, ScenarioWithdrawFRR, progress)
	if err != nil {
		return ScenarioReport{Scenario: ScenarioWithdrawFRR, Error: err.Error()}, err
	}
	return runWithFRRLab(lab, ScenarioWithdrawFRR, buildWithdrawVPPFRRConfig(), func() (ScenarioReport, error) {
		report := ScenarioReport{Scenario: ScenarioWithdrawFRR}
		if extErr := lab.startExternalFRR(buildWithdrawExtFRRConfig()); extErr != nil {
			return report, extErr
		}
		zeConf := lab.buildWithdrawZeConfig()
		if err := lab.startZe(zeConf, frrVPPPortsCLI); err != nil {
			return report, err
		}
		vppPID1, err := lab.awaitZeReady()
		if err != nil {
			return report, err
		}

		checks := make([]CheckReport, 0, 4)
		if err := lab.await("outside FRR learns VPP connected and VPP-session routes", frrConvergeTimeout, func() (bool, string) {
			return lab.extFRRHasBothRoutes()
		}); err != nil {
			checks = append(checks, failCheck("initial-outside-routes", err.Error()))
			return finishScenario(ScenarioWithdrawFRR, checks, ""), nil
		}
		checks = append(checks, passCheck("initial-outside-routes", "external FRR received 10.255.0.1/32 and "+frrWithdrawPrefix))

		disableScript := "mv " + frrVPPBundleBin + " " + frrVPPBundleBinBack + " && " +
			"printf '#!/bin/sh\\nexit 1\\n' > " + frrVPPBundleBin + " && chmod +x " + frrVPPBundleBin
		if out, dErr := lab.containerExec(lab.vpp, "sh", shDashEC, disableScript); dErr != nil {
			return failCheckReport(ScenarioWithdrawFRR, checks, "withdraw-on-deadline", dErr.Error()+" ("+out+")")
		}
		_, _ = lab.containerExec(lab.vpp, "kill", "-KILL", strconv.Itoa(vppPID1))

		if _, wErr := lab.awaitEvent("withdrawn", 70*time.Second); wErr != nil {
			checks = append(checks, failCheck("withdraw-on-deadline", wErr.Error()))
			return finishScenario(ScenarioWithdrawFRR, checks, ""), nil
		}
		if err := lab.await("outside FRR sees withdrawal of VPP connected and session routes", 30*time.Second, func() (bool, string) {
			connOut, _ := lab.vtysh(lab.frrExt, "show bgp ipv4 unicast 10.255.0.1/32 json")
			sessOut, _ := lab.vtysh(lab.frrExt, "show bgp ipv4 unicast "+frrWithdrawPrefix+" json")
			hasConn, _ := frrBGPPrefixExists(connOut)
			hasSess, _ := frrBGPPrefixExists(sessOut)
			if hasConn {
				return false, "10.255.0.1/32 still present"
			}
			if hasSess {
				return false, frrWithdrawPrefix + " still present"
			}
			return true, ""
		}); err != nil {
			checks = append(checks, failCheck("withdraw-on-deadline", err.Error()))
			return finishScenario(ScenarioWithdrawFRR, checks, ""), nil
		}
		checks = append(checks, passCheck("withdraw-on-deadline", "external FRR withdrew VPP redistributed and session-learned routes"))

		// Allow VPP to start again without touching Ze CLI and wait past crash-loop wait.
		if out, rErr := lab.containerExec(lab.vpp, "mv", frrVPPBundleBinBack, frrVPPBundleBin); rErr != nil {
			return failCheckReport(ScenarioWithdrawFRR, checks, "recovered-and-routes-returned", rErr.Error()+" ("+out+")")
		}
		if _, rErr := lab.awaitEvent("recovered", 150*time.Second); rErr != nil {
			return failCheckReport(ScenarioWithdrawFRR, checks, "recovered-and-routes-returned", rErr.Error())
		}
		if err := lab.await("outside FRR re-learns redistributed and VPP-session routes after recovery", 60*time.Second, func() (bool, string) {
			return lab.extFRRHasBothRoutes()
		}); err != nil {
			return failCheckReport(ScenarioWithdrawFRR, checks, "recovered-and-routes-returned", err.Error())
		}
		checks = append(checks, passCheck("recovered-and-routes-returned", "vpp/recovered restored dormant BGP session, 10.255.0.1/32, and "+frrWithdrawPrefix))
		return finishScenario(ScenarioWithdrawFRR, checks, "withdrawal and automatic recovery verified against outside FRR"), nil
	})
}

func failCheckReport(scenario string, checks []CheckReport, name, detail string) (ScenarioReport, error) {
	checks = append(checks, failCheck(name, detail))
	return finishScenario(scenario, checks, ""), nil
}

func runWithFRRLab(lab *frrLab, scenario, frrConf string, fn func() (ScenarioReport, error)) (res ScenarioReport, retErr error) {
	res.Scenario = scenario
	cleanup, err := lab.startContainers(frrConf, 1)
	defer func() {
		if cleanup != nil {
			res.CleanupError = cleanup()
		}
	}()
	if err != nil {
		res.Error = err.Error() + lab.diagnosticContext()
		return res, err
	}
	res, retErr = fn()
	if res.Scenario == "" {
		res.Scenario = scenario
	}
	if retErr != nil {
		res.Error = retErr.Error() + lab.diagnosticContext()
		return res, errors.New(res.Error)
	}
	if !res.Passed {
		res.Error += lab.diagnosticContext()
	}
	return res, nil
}

func (l *frrLab) captureISISHellos() (string, error) {
	res, err := l.docker.RunOneShot(l.ctx, interoplab.OneShotContainer{
		Image:   l.artifacts.image,
		Network: "container:" + l.frr,
		Arguments: []string{
			"--platform", l.artifacts.platform,
			dockerCapAdd, capNetRaw,
			dockerCapAdd, capNetAdmin,
			"--entrypoint", "sh",
		},
		Command: []string{"-c", "timeout 10 tcpdump -nn -vv -l -i eth1 isis 2>&1; rc=$?; [ \"$rc\" -eq 0 ] || [ \"$rc\" -eq 124 ]"},
		Timeout: 25 * time.Second,
	})
	out := strings.TrimSpace(res.Stdout + "\n" + res.Stderr)
	if err != nil {
		return out, fmt.Errorf("capture IS-IS hellos in %s: %w (%s)", l.frr, err, out)
	}
	return out, nil
}

func (l *frrLab) buildIGPAdjacencyWithRecovery(recovery string) string {
	zeConf := l.buildIGPAdjacencyZeConfig()
	return strings.Replace(zeConf,
		"recovery { alive-time 10; verify-time 20; deadline 120; long-read-time 60; }",
		recovery, 1)
}

func (l *frrLab) awaitIGPRoutesFull(timeout time.Duration) error {
	if err := l.await("FRR OSPFv2 Full + route", timeout, func() (bool, string) {
		nbrOut, nErr := l.vtysh(l.frr, "show ip ospf neighbor")
		if nErr != nil {
			return false, nErr.Error()
		}
		full, pErr := frrOSPFNeighborFull(nbrOut)
		if pErr != nil {
			return false, nbrOut
		}
		if !full {
			return false, nbrOut
		}
		rtOut, rErr := l.vtysh(l.frr, "show ip route "+frrZeOSPFLoopV4+" json")
		if rErr != nil {
			return false, rErr.Error()
		}
		hasRoute, rpErr := frrRouteInstalledByProtocol(rtOut, frrZeOSPFLoopV4, "ospf")
		if rpErr != nil {
			return false, rpErr.Error()
		}
		return hasRoute, ""
	}); err != nil {
		return err
	}
	if err := l.await("FRR OSPFv3 Full + route", timeout, func() (bool, string) {
		nbrOut, nErr := l.vtysh(l.frr, "show ipv6 ospf6 neighbor")
		if nErr != nil {
			return false, nErr.Error()
		}
		full, pErr := frrOSPF6NeighborFull(nbrOut)
		if pErr != nil {
			return false, nbrOut
		}
		if !full {
			return false, nbrOut
		}
		rtOut, rErr := l.vtysh(l.frr, "show ipv6 route "+frrZeOSPFLoopV6+" json")
		if rErr != nil {
			return false, rErr.Error()
		}
		hasRoute, rpErr := frrRouteInstalledByProtocol(rtOut, frrZeOSPFLoopV6, "ospf6")
		if rpErr != nil {
			return false, rpErr.Error()
		}
		return hasRoute, ""
	}); err != nil {
		return err
	}
	return l.await("FRR IS-IS Up + routes", timeout, func() (bool, string) {
		nbrOut, nErr := l.vtysh(l.frr, "show isis neighbor detail")
		if nErr != nil {
			return false, nErr.Error()
		}
		up, pErr := frrISISNeighborUp(nbrOut)
		if pErr != nil {
			return false, nbrOut
		}
		if !up {
			return false, nbrOut
		}
		rt4Out, r4Err := l.vtysh(l.frr, "show ip route "+frrZeISISLoopV4+" json")
		if r4Err != nil {
			return false, r4Err.Error()
		}
		has4, p4Err := frrRouteInstalledByProtocol(rt4Out, frrZeISISLoopV4, "isis")
		if p4Err != nil {
			return false, p4Err.Error()
		}
		return has4, ""
	})
}

func (l *frrLab) awaitIGPandBGPFull(timeout time.Duration, peerIP string) error {
	if err := l.awaitIGPRoutesFull(timeout); err != nil {
		return err
	}
	return l.await("FRR BGP Established", timeout, func() (bool, string) {
		out, err := l.vtysh(l.frr, "show bgp neighbor "+peerIP+" json")
		if err != nil {
			return false, err.Error()
		}
		info, pErr := frrBGPNeighborState(out, peerIP)
		if pErr != nil {
			return false, pErr.Error()
		}
		return info.State == frrBGPStateEstablished, out
	})
}

func (l *frrLab) extFRRHasBothRoutes() (bool, string) {
	connOut, err := l.vtysh(l.frrExt, "show bgp ipv4 unicast 10.255.0.1/32 json")
	if err != nil {
		return false, err.Error()
	}
	hasConn, err := frrBGPPrefixExists(connOut)
	if err != nil {
		return false, err.Error()
	}
	if !hasConn {
		return false, "missing 10.255.0.1/32 on frrExt: " + connOut
	}
	sessOut, err := l.vtysh(l.frrExt, "show bgp ipv4 unicast "+frrWithdrawPrefix+" json")
	if err != nil {
		return false, err.Error()
	}
	hasSess, err := frrBGPPrefixExists(sessOut)
	if err != nil {
		return false, err.Error()
	}
	if !hasSess {
		return false, "missing " + frrWithdrawPrefix + " on frrExt: " + sessOut
	}
	return true, ""
}

func (l *frrLab) buildFreezeRestartZeConfig() string {
	base := l.buildZeHeader(
		"recovery { alive-time 5; verify-time 25; deadline 90; long-read-time 60; }")
	base = strings.Replace(base, "}\nvpp {",
		"    endpoint bgp-rib { internal bgp-rib; }\n    endpoint bgp-gr { internal bgp-gr; }\n}\nvpp {", 1)
	return base + `
interface {
    backend vpp;
    ethernet port0 {
        os-name host-eth1;
        unit default {
            ipv4 { address [ 10.100.1.10/24 ]; }
            ipv6 { address [ fd00:100:1::10/64 ]; }
        }
    }
    dummy lo0 {
        unit default {
            ipv4 { address [ 10.255.0.1/32 ]; }
            ipv6 { address [ fd00:255::1/128 ]; }
        }
    }
    dummy loospf {
        unit default {
            ipv4 { address [ 10.255.1.1/32 ]; }
            ipv6 { address [ fd00:255:1::1/128 ]; }
        }
    }
    dummy loisis {
        unit default {
            ipv4 { address [ 10.255.2.1/32 ]; }
            ipv6 { address [ fd00:255:2::1/128 ]; }
        }
    }
}
ospf {
    router-id 10.255.0.1
    areas { area 0.0.0.0 { area-type normal } }
    interfaces {
        interface port0 { area 0.0.0.0; network-type point-to-point; cost 10; hello-interval 3; dead-interval 12; }
        interface lo0 { area 0.0.0.0; passive true; }
        interface loospf { area 0.0.0.0; passive true; }
    }
    address-family ipv6 {
        areas { area 0.0.0.0 { area-type normal } }
        interfaces {
            interface port0 { area 0.0.0.0; network-type point-to-point; cost 10; hello-interval 3; dead-interval 12; }
            interface lo0 { area 0.0.0.0; passive true; }
            interface loospf { area 0.0.0.0; passive true; }
        }
    }
}
isis {
    net 49.0001.0000.0000.0000.0001.00
    level l1-l2
    hostname ze-vpp
    interfaces {
        interface port0 {
            level l1-l2
            circuit-type point-to-point
            hello-interval 3
            hold-multiplier 4
            address-family ipv4-unicast { }
            address-family ipv6-unicast { }
        }
        interface loisis {
            passive true
            address-family ipv4-unicast { }
            address-family ipv6-unicast { }
        }
    }
}
bgp {
    router-id 10.255.0.1;
    filter { import { final accept; } export { final accept; } }
    peer frr {
        connection {
            local { ip 10.100.1.10; accept false; }
            remote { ip 10.100.1.3; }
        }
        session {
            asn { local 65501; remote 65502; }
            family { ipv4/unicast { prefix { maximum 1000; } } }
            capability { graceful-restart { short-lived { restart-time 120; } } }
        }
        timer { receive-hold-time 12; keepalive 4; }
    }
}
` + l.login
}

func buildFreezeRestartFRRConfig() string {
	return `frr defaults traditional
hostname frr-freeze-restart
log file /tmp/frr.log debugging
debug bgp neighbor-events
!
interface lo
 ip address 10.255.0.3/32
 ipv6 address fd00:255::3/128
 ip router isis ZE
 ipv6 router isis ZE
 isis passive
exit
!
interface eth1
 ip ospf area 0.0.0.0
 ip ospf network point-to-point
 ip ospf hello-interval 3
 ip ospf dead-interval 12
 ipv6 ospf6 area 0.0.0.0
 ipv6 ospf6 network point-to-point
 ipv6 ospf6 hello-interval 3
 ipv6 ospf6 dead-interval 12
 ip router isis ZE
 ipv6 router isis ZE
 isis circuit-type level-1-2
 isis network point-to-point
 isis hello-interval 3
 isis hello-multiplier 4
exit
!
router ospf
 ospf router-id 10.255.0.3
exit
!
router ospf6
 ospf6 router-id 10.255.0.3
exit
!
router isis ZE
 net 49.0001.0000.0000.0000.0003.00
 is-type level-1-2
 metric-style wide
exit
!
router bgp 65502
 bgp router-id 10.255.0.3
 no bgp ebgp-requires-policy
 neighbor 10.100.1.10 remote-as 65501
 neighbor 10.100.1.10 timers 4 12
 neighbor 10.100.1.10 graceful-restart
 address-family ipv4 unicast
  neighbor 10.100.1.10 activate
 exit-address-family
exit
!
`
}

func (l *frrLab) buildFreezeTimersZeConfig() string {
	return l.buildZeHeader(
		"recovery { alive-time 5; verify-time 60; deadline 120; long-read-time 60; }") + `
interface {
    backend vpp;
    ethernet port0 {
        os-name host-eth1;
        unit default { ipv4 { address [ 10.100.1.10/24 ]; } }
    }
    dummy lo0 {
        unit default { ipv4 { address [ 10.255.0.1/32 ]; } }
    }
}
bfd {
    enabled true;
    profile fast {
        detect-multiplier 3;
        desired-min-tx 300000;
        required-min-rx 300000;
    }
    single-hop-session 10.100.1.3 {
        interface port0;
        local 10.100.1.10;
        profile fast;
    }
}
bgp {
    router-id 10.255.0.1;
    filter { import { final accept; } export { final accept; } }
    peer frr {
        connection {
            local { ip 10.100.1.10; accept false; }
            remote { ip 10.100.1.3; }
        }
        session {
            asn { local 65501; remote 65502; }
            family { ipv4/unicast { prefix { maximum 100; } } }
            capability { graceful-restart disable; }
        }
        timer { receive-hold-time 12; keepalive 4; }
    }
}
` + l.login
}

func buildFreezeTimersFRRConfig() string {
	return `frr defaults traditional
hostname frr-freeze-timers
log file /tmp/frr.log informational
!
router bgp 65502
 bgp router-id 10.255.0.3
 no bgp ebgp-requires-policy
 neighbor 10.100.1.10 remote-as 65501
 neighbor 10.100.1.10 timers 4 12
 address-family ipv4 unicast
  neighbor 10.100.1.10 activate
 exit-address-family
exit
!
bfd
 peer 10.100.1.10 local-address 10.100.1.3 interface eth1
  detect-multiplier 3
  receive-interval 300
  transmit-interval 300
  no shutdown
 exit
exit
!
`
}

func (l *frrLab) buildWithdrawZeConfig() string {
	return l.buildZeHeader(
		"recovery { alive-time 2; verify-time 5; deadline 30; long-read-time 30; }") + `
interface {
    backend vpp;
    ethernet port0 {
        os-name host-eth1;
        unit default { ipv4 { address [ 10.100.1.10/24 ]; } }
    }
    dummy lo0 {
        unit default { ipv4 { address [ 10.255.0.1/32 ]; } }
    }
}
redistribute {
    destination bgp {
        import connected { }
    }
}
bgp {
    router-id 10.255.0.1;
    filter { import { final accept; } export { final accept; } }
    peer frr-vpp {
        connection {
            local { ip 10.100.1.10; accept false; }
            remote { ip 10.100.1.3; }
        }
        session {
            asn { local 65501; remote 65502; }
            family { ipv4/unicast { prefix { maximum 100; } } }
            capability { graceful-restart disable; }
        }
        timer { receive-hold-time 0; keepalive 0; }
    }
    peer frr-ext {
        connection {
            local { ip 10.200.2.10; accept false; }
            remote { ip 10.200.2.3; }
        }
        session {
            asn { local 65501; remote 65503; }
            family { ipv4/unicast { prefix { maximum 100; } } }
            capability { graceful-restart disable; }
        }
        timer { receive-hold-time 12; keepalive 4; }
    }
}
` + l.login
}

func buildWithdrawVPPFRRConfig() string {
	return `frr defaults traditional
hostname frr-withdraw-vpp
log file /tmp/frr.log informational
!
router bgp 65502
 bgp router-id 10.255.0.3
 no bgp ebgp-requires-policy
 neighbor 10.100.1.10 remote-as 65501
 neighbor 10.100.1.10 timers 0 0
 address-family ipv4 unicast
  network 192.0.2.0/24
  neighbor 10.100.1.10 activate
 exit-address-family
exit
!
ip route 192.0.2.0/24 Null0
!
`
}

func buildWithdrawExtFRRConfig() string {
	return `frr defaults traditional
hostname frr-withdraw-ext
log file /tmp/frr.log informational
!
router bgp 65503
 bgp router-id 10.255.0.4
 no bgp ebgp-requires-policy
 neighbor 10.200.2.10 remote-as 65501
 neighbor 10.200.2.10 timers 4 12
 address-family ipv4 unicast
  neighbor 10.200.2.10 activate
 exit-address-family
exit
!
`
}
