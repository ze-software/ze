// Design: docs/architecture/testing/interop.md -- real VPP NAT44-ED failure, swap, and restart proofs
// Overview: vppevidencenat44.go -- firewall-nat44 topology, config renderer, and core traffic checks
// Related: vppevidencenat44_events.go -- late-interface, interface-remade, and address-follow checks
// Related: internal/plugins/firewall/vpp/nat_read_linux.go -- foreign pool refusals and ownership records
// Related: internal/plugins/firewall/vpp/restored_linux.go -- reapply after VPP restart

package testdeployment

import (
	"errors"
	"net/netip"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/le/interoplab"
)

const (
	nat44CheckFailedApply = "failed-apply"
	nat44CheckSwap        = "snat-masquerade-swap"
	nat44CheckZeRestart   = "ze-restart"
	nat44CheckVPPRestart  = "vpp-restart"

	nat44APISocket         = "/run/vpp/api.sock"
	nat44EarlyAPISocket    = "/run/vpp/api.early"
	nat44EarlyAPIName      = "api.early"
	nat44AddAddressCmd     = "nat44 add address"
	nat44DelToken          = "del"
	nat44OutRtrCIDR        = nat44OutRtrIP + "/24"
	nat44FollowOfflineCIDR = nat44FollowOfflineIP + "/24"

	nat44PeerSep = " peer="
)

type nat44HoldHandle struct {
	proc   *running
	seen   *collector
	goFile string
}

// startNAT44TCPHold starts a long-lived TCP session that exchanges an initial
// line before waiting on a trigger file. On an initial-exchange failure it
// stops the probe and returns a nil handle with the probe's tail output.
func (v *VPP) startNAT44TCPHold(
	container, ns, target, expect, stepName string,
) (*nat44HoldHandle, string, error) {
	readyFile := tbDetail(vppNAT44StepDir, "/", stepName, "-ready")
	goFile := tbDetail(vppNAT44StepDir, "/", stepName, "-go")
	_, _ = v.containerText(container, "rm", "-f", readyFile, goFile)

	holdSeen := newCollector(vppNAT44HoldBeforePrefix, vppNAT44HoldAfterPrefix)
	holdProc, err := startWatchedExec(v.ctx, v.Docker, interoplab.ContainerExec{
		Container: container,
		Command: v.nat44ProbeArgv(ns,
			"-vpp-nat44-mode", nat44ProbeModeTCPHold,
			"-vpp-nat44-tcp", target,
			"-vpp-nat44-expect", expect,
			"-vpp-nat44-ready-file", readyFile,
			"-vpp-nat44-go-file", goFile,
		),
	}, tbDetail("nat44-hold-", stepName, "> "), holdSeen, v.Progress)
	if err != nil {
		return nil, "", err
	}
	if !await(holdSeen, vppNAT44HoldBeforePrefix, holdProc, nat44ProbeWait) {
		v.stopVPPProcess(holdProc, holdSeen)
		return nil, strings.Join(holdSeen.tailLines(), "\n"), nil
	}
	return &nat44HoldHandle{proc: holdProc, seen: holdSeen, goFile: goFile}, "", nil
}

// finishNAT44TCPHold triggers the held TCP session to send its second line and
// waits for the matching reply.
func (v *VPP) finishNAT44TCPHold(container string, hold *nat44HoldHandle) (bool, string, error) {
	if out, ok := v.containerText(container, "touch", hold.goFile); !ok {
		return false, "", errors.New(tbDetail("touch ", hold.goFile, ": ", out))
	}
	if !await(hold.seen, vppNAT44HoldAfterPrefix, hold.proc, nat44ProbeWait) {
		return false, strings.Join(hold.seen.tailLines(), "\n"), nil
	}
	return true, "", nil
}

func (v *VPP) stopNAT44TCPHold(hold *nat44HoldHandle) {
	if hold == nil {
		return
	}
	if hold.proc == nil {
		return
	}
	v.stopVPPProcess(hold.proc, hold.seen)
	hold.proc = nil
}

// checkNAT44FailedApply proves AC-9 and AC-13 against a real VPP: injecting a
// foreign pool address inside the next snat range causes the reload to fail
// cleanly, keeps the previous translated session carrying data, and leaves both
// the previous range and the foreign address in VPP.
func (v *VPP) checkNAT44FailedApply(container string, daemon *running, seen *collector) (VPPCheck, error) {
	// Substring match covers both active shrunk-pool addresses (.10 and .11).
	expect := tbDetail(nat44LabelOutside, nat44PeerSep, "203.0.113.1")
	hold, failTail, err := v.startNAT44TCPHold(container, nat44NSIn, nat44OutTCPAddr, expect, "failed-apply")
	if err != nil {
		return VPPCheck{}, err
	}
	if hold == nil {
		return failVPPCheck(nat44CheckFailedApply,
			"long-lived snat TCP session did not complete initial exchange before foreign-pool reload", failTail, seen), nil
	}
	defer v.stopNAT44TCPHold(hold)

	// Inject a foreign pool address inside the candidate range 203.0.113.10-203.0.113.12.
	addOut, err := v.query(container, vppCommand(nat44AddAddressCmd, nat44SNATAddr2))
	if err != nil {
		return VPPCheck{}, err
	}
	if refusal := strings.TrimSpace(addOut); refusal != "" {
		return VPPCheck{}, errors.New(tbDetail("VPP refused foreign pool injection ", nat44SNATAddr2, ": ", refusal))
	}
	foreignInjected := true
	defer func() {
		if foreignInjected {
			_, _ = v.vppctl(container, vppCommand(nat44AddAddressCmd, nat44SNATAddr2, nat44DelToken))
		}
	}()

	beforeDone := len(seen.carrying(vppReloadCompleteLine))
	beforeErr := len(seen.carrying(vppReloadErrorLine))

	candidateCfg := vppNAT44Config(vppNAT44ConfigSpec{
		source:    nat44SourceSNAT,
		snatRange: nat44SNATPoolInitial,
		withDNAT:  true,
	})
	if err := v.reloadEvidenceConfig(container, vppNAT44ConfigFile, candidateCfg, daemon); err != nil {
		return failVPPCheck(nat44CheckFailedApply, err.Error(), "", seen), nil
	}

	errLine, completed, exited, timedOut := v.awaitNAT44ReloadRefusal(daemon, seen, beforeDone, beforeErr)
	if exited {
		return failVPPCheck(nat44CheckFailedApply,
			"ze daemon exited during refused foreign-pool reload", "", seen), nil
	}
	if completed {
		return failVPPCheck(nat44CheckFailedApply,
			tbDetail("reload unexpectedly succeeded despite foreign pool address ", nat44SNATAddr2), "", seen), nil
	}
	if timedOut {
		return failVPPCheck(nat44CheckFailedApply,
			tbDetail("reload refusal naming ", nat44SNATAddr2, " was not observed"), "", seen), nil
	}

	tailText := strings.Join(seen.tailLines(), "\n")
	if fault := nat44ReloadRefusalFault(errLine, tailText); fault != "" {
		return failVPPCheck(nat44CheckFailedApply, fault, errLine, seen), nil
	}

	ok, afterTail, err := v.finishNAT44TCPHold(container, hold)
	if err != nil {
		return VPPCheck{}, err
	}
	// refuse-by-default: guards appendVPPScenario -- the failed check is the answer, and it stops the run
	if !ok {
		return failVPPCheck(nat44CheckFailedApply,
			"open translated TCP session from previous config failed after refused reload", afterTail, seen), nil
	}

	addrs, err := v.query(container, nat44ShowAddressesCmd)
	if err != nil {
		return VPPCheck{}, err
	}
	wantAddrs := []string{nat44SNATAddr0, nat44SNATAddr1, nat44SNATAddr2}
	if !nat44ShowAddressesMatches(addrs, wantAddrs, nil) {
		return failVPPCheck(nat44CheckFailedApply,
			"show nat44 addresses did not preserve previous range 203.0.113.10-203.0.113.11 and foreign 203.0.113.12",
			addrs, seen), nil
	}

	// Clean up the foreign pool address and reload back to clean shrunk config.
	delOut, err := v.query(container, vppCommand(nat44AddAddressCmd, nat44SNATAddr2, nat44DelToken))
	if err != nil {
		return VPPCheck{}, err
	}
	if refusal := strings.TrimSpace(delOut); refusal != "" {
		return VPPCheck{}, errors.New(tbDetail("VPP refused foreign pool cleanup ", nat44SNATAddr2, ": ", refusal))
	}
	foreignInjected = false

	cleanCfg := vppNAT44Config(vppNAT44ConfigSpec{
		source:    nat44SourceSNAT,
		snatRange: nat44SNATPoolShrunk,
		withDNAT:  true,
	})
	if err := v.reloadNAT44AndAwait(container, cleanCfg, daemon, seen); err != nil {
		return failVPPCheck(nat44CheckFailedApply,
			tbDetail("clean reload after removing foreign address failed: ", err.Error()), "", seen), nil
	}

	return passVPPCheck(nat44CheckFailedApply,
		tbDetail("foreign pool address ", nat44SNATAddr2,
			" refused reload while keeping previous snat session and VPP pool intact"),
		tailLines(addrs)...), nil
}

func (v *VPP) awaitNAT44ReloadRefusal(
	daemon *running,
	seen *collector,
	beforeDone, beforeErr int,
) (errLine string, completed, exited, timedOut bool) {
	deadline := time.Now().Add(v.vppApplyWait())
	for {
		if daemon.exited() {
			return "", false, true, false
		}
		if len(seen.carrying(vppReloadCompleteLine)) > beforeDone {
			return "", true, false, false
		}
		errHits := seen.carrying(vppReloadErrorLine)
		if len(errHits) > beforeErr {
			return errHits[len(errHits)-1], false, false, false
		}
		if !time.Now().Before(deadline) {
			return "", false, false, true
		}
		time.Sleep(vppQueryPoll)
	}
}

// nat44ReloadRefusalFault validates that a refused foreign-pool reload log
// names the injected foreign IP (203.0.113.12) and explains the foreign pool
// conflict or removal fix.
func nat44ReloadRefusalFault(errLine, tailText string) string {
	combined := tbDetail(errLine, "\n", tailText)
	if !strings.Contains(combined, nat44SNATAddr2) {
		return tbDetail("refusal log did not name foreign pool address ", nat44SNATAddr2)
	}
	lower := strings.ToLower(combined)
	hasForeign := strings.Contains(lower, "foreign")
	hasFix := strings.Contains(lower, nat44AddAddressCmd)
	if !hasForeign {
		if !hasFix {
			return tbDetail("refusal log named ", nat44SNATAddr2, " without citing foreign pool or nat44 add address")
		}
	}
	return ""
}

// runNAT44LifecycleChecks runs the remaining Phase 5 checks:
// snat-masquerade-swap (AC-22), ze-restart (AC-10), and vpp-restart (AC-12).
// It returns the active daemon and collector for the final removed check.
func (v *VPP) runNAT44LifecycleChecks(
	container, work string,
	topo *nat44Topology,
	daemon *running,
	seen *collector,
) ([]VPPCheck, *running, *collector, error) {
	checks := make([]VPPCheck, 0, 3)

	// 1. snat-masquerade-swap (AC-22).
	swapCheck, err := v.checkNAT44Swap(container, daemon, seen)
	if err != nil {
		return checks, daemon, seen, err
	}
	checks = append(checks, swapCheck)
	if swapCheck.Verdict != VPPProofPass {
		return checks, daemon, seen, nil
	}

	// 2. ze-restart (AC-10): (a) SIGTERM default, (b) SIGTERM flush-on-shutdown false, (c) SIGKILL.
	restartCheck, nextDaemon, nextSeen, err := v.checkNAT44ZeRestart(container, work, daemon, seen)
	daemon, seen = nextDaemon, nextSeen
	if err != nil {
		return checks, daemon, seen, err
	}
	checks = append(checks, restartCheck)
	if restartCheck.Verdict != VPPProofPass {
		return checks, daemon, seen, nil
	}

	// 3. vpp-restart (AC-12): restart VPP while Ze keeps running with no commit.
	vppRestartCheck, err := v.checkNAT44VPPRestart(container, work, topo, daemon, seen)
	if err != nil {
		return checks, daemon, seen, err
	}
	checks = append(checks, vppRestartCheck)
	return checks, daemon, seen, nil
}

// checkNAT44Swap proves AC-22: swapping snat (whose range includes tap42's own
// address 203.0.113.4) to masquerade and back succeeds, keeps VPP's pool exact,
// translates new connections, and preserves an open DNAT session across both
// swaps.
func (v *VPP) checkNAT44Swap(container string, daemon *running, seen *collector) (VPPCheck, error) {
	snatCfg := vppNAT44Config(vppNAT44ConfigSpec{
		source:       nat44SourceSNAT,
		outIfaceAddr: nat44FollowOfflineCIDR,
		snatRange:    nat44SwapRange,
		withDNAT:     true,
		dnatDestIP:   nat44FollowOfflineIP,
	})
	if err := v.reloadNAT44AndAwait(container, snatCfg, daemon, seen); err != nil {
		return failVPPCheck(nat44CheckSwap, err.Error(), "", seen), nil
	}
	addrs, err := v.query(container, nat44ShowAddressesCmd)
	if err != nil {
		return VPPCheck{}, err
	}
	if !nat44ShowAddressesMatches(addrs, []string{nat44FollowOfflineIP, nat44SwapExtraIP}, nil) {
		return failVPPCheck(nat44CheckSwap,
			tbDetail("initial snat range ", nat44SwapRange, " not reflected in show nat44 addresses"), addrs, seen), nil
	}

	// Open a DNAT session to tap42's address before swapping source NAT kinds.
	dnatExpect := tbDetail(nat44LabelInside, nat44PeerSep, nat44OutHostIP)
	dnatHold, failTail, err := v.startNAT44TCPHold(container, nat44NSOut, nat44SwapDNATAddr, dnatExpect, "swap-dnat")
	if err != nil {
		return VPPCheck{}, err
	}
	if dnatHold == nil {
		return failVPPCheck(nat44CheckSwap,
			tbDetail("DNAT tcp-hold to ", nat44SwapDNATAddr, " did not establish before swap"), failTail, seen), nil
	}
	defer v.stopNAT44TCPHold(dnatHold)

	// Swap 1: snat 203.0.113.4-203.0.113.5 -> masquerade (keeping DNAT).
	masqCfg := vppNAT44Config(vppNAT44ConfigSpec{
		source:       nat44SourceMasquerade,
		outIfaceAddr: nat44FollowOfflineCIDR,
		withDNAT:     true,
		dnatDestIP:   nat44FollowOfflineIP,
	})
	if err := v.reloadNAT44AndAwait(container, masqCfg, daemon, seen); err != nil {
		return failVPPCheck(nat44CheckSwap, tbDetail("swap snat->masquerade failed: ", err.Error()), "", seen), nil
	}
	addrs, err = v.query(container, nat44ShowAddressesCmd)
	if err != nil {
		return VPPCheck{}, err
	}
	if !nat44ShowAddressesMatches(addrs, []string{nat44FollowOfflineIP}, []string{nat44SwapExtraIP}) {
		return failVPPCheck(nat44CheckSwap,
			tbDetail("after snat->masquerade, show nat44 addresses did not hold ", nat44FollowOfflineIP,
				" without ", nat44SwapExtraIP), addrs, seen), nil
	}
	if fail := v.verifyNAT44TCPPeer(container, nat44CheckSwap, nat44OutTCPAddr,
		nat44FollowOfflineIP, "swap-to-masq", seen); fail != nil {
		return *fail, nil
	}

	// Swap 2: masquerade -> snat 203.0.113.4-203.0.113.5 (keeping DNAT).
	if err := v.reloadNAT44AndAwait(container, snatCfg, daemon, seen); err != nil {
		return failVPPCheck(nat44CheckSwap, tbDetail("swap masquerade->snat failed: ", err.Error()), "", seen), nil
	}
	addrs, err = v.query(container, nat44ShowAddressesCmd)
	if err != nil {
		return VPPCheck{}, err
	}
	if !nat44ShowAddressesMatches(addrs, []string{nat44FollowOfflineIP, nat44SwapExtraIP}, nil) {
		return failVPPCheck(nat44CheckSwap,
			tbDetail("after masquerade->snat, show nat44 addresses did not hold ", nat44SwapRange), addrs, seen), nil
	}
	tcpOut, ok := v.nat44TCPClient(container, nat44NSIn, nat44OutTCPAddr, "", 0, "swap-to-snat")
	// refuse-by-default: guards appendVPPScenario -- the failed check is the answer, and it stops the run
	if !ok {
		return failVPPCheck(nat44CheckSwap, "inside TCP failed after swapping masquerade->snat", tcpOut, seen), nil
	}
	peer, parsed := nat44ParsePeer(tcpOut)
	// refuse-by-default: guards appendVPPScenario -- the failed check is the answer, and it stops the run
	if !parsed {
		return failVPPCheck(nat44CheckSwap,
			tbDetail("unparsed TCP reply after masquerade->snat, want one of ", nat44SwapRange), tcpOut, seen), nil
	}
	swapPool := []string{nat44FollowOfflineIP, nat44SwapExtraIP}
	if !slices.Contains(swapPool, peer) {
		return failVPPCheck(nat44CheckSwap,
			tbDetail("outside host saw TCP source ", peer, " after masquerade->snat, want ", nat44SwapRange), tcpOut, seen), nil
	}

	// Verify the open DNAT session carried data across both swaps.
	dnatOK, afterTail, err := v.finishNAT44TCPHold(container, dnatHold)
	if err != nil {
		return VPPCheck{}, err
	}
	// refuse-by-default: guards appendVPPScenario -- the failed check is the answer, and it stops the run
	if !dnatOK {
		return failVPPCheck(nat44CheckSwap,
			"open DNAT TCP session failed to carry data across snat<->masquerade swaps", afterTail, seen), nil
	}

	return passVPPCheck(nat44CheckSwap,
		tbDetail("swapped ", nat44SwapRange, " <-> masquerade on ", nat44FollowOfflineIP,
			" while preserving open DNAT session (post-swap snat TCP used ", peer, ")")), nil
}

// checkNAT44ZeRestart proves AC-10 across all three restart modes while VPP
// keeps running: (a) SIGTERM with default flush-on-shutdown, (b) SIGTERM with
// flush-on-shutdown false, and (c) SIGKILL crash recovery.
func (v *VPP) checkNAT44ZeRestart(
	container, work string,
	daemon *running,
	seen *collector,
) (VPPCheck, *running, *collector, error) {
	defaultCfg := vppNAT44Config(vppNAT44ConfigSpec{
		source:       nat44SourceMasquerade,
		outIfaceAddr: nat44OutRtrCIDR,
		withDNAT:     true,
	})
	flushFalse := false
	noFlushCfg := vppNAT44Config(vppNAT44ConfigSpec{
		source:          nat44SourceMasquerade,
		outIfaceAddr:    nat44OutRtrCIDR,
		withDNAT:        true,
		flushOnShutdown: &flushFalse,
	})

	// (a) SIGTERM with default flush-on-shutdown (true).
	if err := v.writeConfig(work, vppNAT44ConfigFile, defaultCfg); err != nil {
		return VPPCheck{}, daemon, seen, err
	}
	if err := v.reloadNAT44AndAwait(container, defaultCfg, daemon, seen); err != nil {
		return failVPPCheck(nat44CheckZeRestart, tbDetail("(a) setup reload failed: ", err.Error()), "", seen), daemon, seen, nil
	}
	if fail := v.verifyNAT44TCPPeer(container, nat44CheckZeRestart, nat44OutTCPAddr,
		nat44OutRtrIP, "restart-a-before", seen); fail != nil {
		return *fail, daemon, seen, nil
	}

	v.stopVPPProcess(daemon, seen)
	if err := v.checkDaemonsStopped(); err != nil {
		return VPPCheck{}, nil, nil, err
	}

	addrs, err := v.query(container, nat44ShowAddressesCmd)
	if err != nil {
		return VPPCheck{}, nil, nil, err
	}
	mappings, err := v.query(container, nat44ShowStaticMappingsCmd)
	if err != nil {
		return VPPCheck{}, nil, nil, err
	}
	ifaces, err := v.query(container, nat44ShowInterfacesCmd)
	if err != nil {
		return VPPCheck{}, nil, nil, err
	}
	if fault := nat44CleanStateFault(addrs, mappings, ifaces); fault != "" {
		return failVPPCheck(nat44CheckZeRestart, tbDetail("(a) SIGTERM default left NAT state: ", fault),
			nat44StateEvidence(addrs, mappings, ifaces), nil), nil, nil, nil
	}
	if fail := v.verifyNAT44TCPPeer(container, nat44CheckZeRestart, nat44OutTCPAddr,
		nat44InHostIP, "restart-a-down", nil); fail != nil {
		return *fail, nil, nil, nil
	}

	daemon, seen, err = v.startEvidenceDaemon(container, vppNAT44ConfigFile, 0)
	if err != nil {
		return VPPCheck{}, nil, nil, err
	}
	if !v.waitDaemonLine(seen, daemon, vppFirewallLine) {
		return failVPPCheck(nat44CheckZeRestart,
			"(a) restarted Ze daemon did not log firewall apply", "", seen), daemon, seen, nil
	}
	if fail := v.verifyNAT44TCPPeer(container, nat44CheckZeRestart, nat44OutTCPAddr,
		nat44OutRtrIP, "restart-a-after", seen); fail != nil {
		return *fail, daemon, seen, nil
	}

	// (b) SIGTERM with flush-on-shutdown false.
	if err := v.writeConfig(work, vppNAT44ConfigFile, noFlushCfg); err != nil {
		return VPPCheck{}, daemon, seen, err
	}
	if err := v.reloadNAT44AndAwait(container, noFlushCfg, daemon, seen); err != nil {
		return failVPPCheck(nat44CheckZeRestart, tbDetail("(b) setup reload failed: ", err.Error()), "", seen), daemon, seen, nil
	}
	failMsg, failEv, daemon, seen, err := v.checkNAT44ZeRestartPreserved(container, "term-noflush", false, daemon, seen)
	if err != nil {
		return VPPCheck{}, daemon, seen, err
	}
	if failMsg != "" {
		return failVPPCheck(nat44CheckZeRestart, tbDetail("(b) SIGTERM flush-on-shutdown false: ", failMsg), failEv, seen), daemon, seen, nil
	}

	// (c) SIGKILL with default flush-on-shutdown (crash before shutdown flush).
	if err := v.writeConfig(work, vppNAT44ConfigFile, defaultCfg); err != nil {
		return VPPCheck{}, daemon, seen, err
	}
	if err := v.reloadNAT44AndAwait(container, defaultCfg, daemon, seen); err != nil {
		return failVPPCheck(nat44CheckZeRestart, tbDetail("(c) setup reload failed: ", err.Error()), "", seen), daemon, seen, nil
	}
	failMsg, failEv, daemon, seen, err = v.checkNAT44ZeRestartPreserved(container, "sigkill", true, daemon, seen)
	if err != nil {
		return VPPCheck{}, daemon, seen, err
	}
	if failMsg != "" {
		return failVPPCheck(nat44CheckZeRestart, tbDetail("(c) SIGKILL: ", failMsg), failEv, seen), daemon, seen, nil
	}

	return passVPPCheck(nat44CheckZeRestart,
		"SIGTERM default flushed and restored; SIGTERM flush-on-shutdown false and SIGKILL kept open sessions translating with single-listed VPP state"), daemon, seen, nil
}

// checkNAT44ZeRestartPreserved runs one preserved-NAT Ze restart check
// (SIGTERM with flush-on-shutdown false or SIGKILL): two open translated TCP
// sessions prove continuity while Ze is down and after Ze restarts, followed by
// a single-listing check on VPP's NAT44 state.
func (v *VPP) checkNAT44ZeRestartPreserved(
	container, tag string,
	kill bool,
	daemon *running,
	seen *collector,
) (failMsg, failEv string, nextDaemon *running, nextSeen *collector, err error) {
	expect := tbDetail(nat44LabelOutside, nat44PeerSep, nat44OutRtrIP)

	holdDown, tailDown, err := v.startNAT44TCPHold(container, nat44NSIn, nat44OutTCPAddr, expect, tag+"-down")
	if err != nil {
		return "", "", daemon, seen, err
	}
	if holdDown == nil {
		return "hold-while-down session failed initial exchange", tailDown, daemon, seen, nil
	}
	defer v.stopNAT44TCPHold(holdDown)

	holdAcross, tailAcross, err := v.startNAT44TCPHold(container, nat44NSIn, nat44OutTCPAddr, expect, tag+"-across")
	if err != nil {
		return "", "", daemon, seen, err
	}
	if holdAcross == nil {
		return "hold-across-restart session failed initial exchange", tailAcross, daemon, seen, nil
	}
	defer v.stopNAT44TCPHold(holdAcross)

	if kill {
		v.killVPPProcess(daemon, seen)
	} else {
		v.stopVPPProcess(daemon, seen)
	}
	if err := v.checkDaemonsStopped(); err != nil {
		return "", "", nil, nil, err
	}

	// Verify open translated session still carries data while Ze is stopped.
	downOK, downAfter, err := v.finishNAT44TCPHold(container, holdDown)
	if err != nil {
		return "", "", nil, nil, err
	}
	v.stopNAT44TCPHold(holdDown)
	if !downOK {
		return "open translated TCP session failed while Ze was stopped", downAfter, nil, nil, nil
	}

	daemon, seen, err = v.startEvidenceDaemon(container, vppNAT44ConfigFile, 0)
	if err != nil {
		return "", "", nil, nil, err
	}
	if !v.waitDaemonLine(seen, daemon, vppFirewallLine) {
		return "restarted Ze daemon did not log firewall apply", "", daemon, seen, nil
	}

	// Verify second open session still carries data across the restart.
	acrossOK, acrossAfter, err := v.finishNAT44TCPHold(container, holdAcross)
	if err != nil {
		return "", "", daemon, seen, err
	}
	v.stopNAT44TCPHold(holdAcross)
	if !acrossOK {
		return "open translated TCP session failed after Ze restarted", acrossAfter, daemon, seen, nil
	}

	addrs, err := v.query(container, nat44ShowAddressesCmd)
	if err != nil {
		return "", "", daemon, seen, err
	}
	mappings, err := v.query(container, nat44ShowStaticMappingsCmd)
	if err != nil {
		return "", "", daemon, seen, err
	}
	ifaces, err := v.query(container, nat44ShowInterfacesCmd)
	if err != nil {
		return "", "", daemon, seen, err
	}
	if fault := nat44SingleListingFault(addrs, mappings, ifaces); fault != "" {
		return fault, nat44StateEvidence(addrs, mappings, ifaces), daemon, seen, nil
	}
	return "", "", daemon, seen, nil
}

func nat44StateEvidence(addrs, mappings, ifaces string) string {
	return tbDetail("addresses:\n", addrs, "\nmappings:\n", mappings, "\ninterfaces:\n", ifaces)
}

// nat44SingleListingFault verifies that VPP lists each Ze NAT44 object once
// after a restart that kept NAT running: exactly one pool address
// (203.0.113.1), one DNAT static mapping (ze/ze_wan-nat/dstnat/web, with no
// leftover pool record and no duplicate outside record), and one output-feature
// interface line for tap42.
func nat44SingleListingFault(addrs, mappings, ifaces string) string {
	poolAddrs := nat44ParsePoolAddresses(addrs)
	if len(poolAddrs) != 1 {
		return tbDetail("expected exactly 1 NAT44 pool address (", nat44OutRtrIP, "), found ", strings.Join(poolAddrs, ","))
	}
	if poolAddrs[0] != nat44OutRtrIP {
		return tbDetail("expected NAT44 pool address ", nat44OutRtrIP, ", found ", poolAddrs[0])
	}

	// VPP v26.06 `show nat44 static mappings` omits mapping tags and prints
	// each mapping as `<proto> local <ip>:<port> external <ip|if>:<port> vrf 0 ...`
	// (with protocol 255 formatted as `RESERVED`).
	dnatCount := 0
	outsideLines := make([]string, 0, 2)
	for line := range strings.Lines(mappings) {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		if strings.HasSuffix(trimmed, ":") {
			continue
		}
		if strings.Contains(trimmed, nat44InSrvAddr) && strings.Contains(trimmed, nat44DNATPubAddr) {
			dnatCount++
			continue
		}
		if strings.Contains(trimmed, nat44OutsideRecordLocal) {
			if slices.Contains(outsideLines, trimmed) {
				return tbDetail("duplicate outside ownership mapping line: ", trimmed)
			}
			outsideLines = append(outsideLines, trimmed)
			continue
		}
		return tbDetail("unexpected NAT44 static mapping line after restart: ", trimmed)
	}
	if dnatCount != 1 {
		return tbDetail("expected exactly 1 DNAT mapping (", nat44InSrvAddr, " -> ", nat44DNATPubAddr, "), found ", strconv.Itoa(dnatCount))
	}
	if len(outsideLines) == 0 {
		return "missing outside ownership mapping (local 127.0.0.1:65535) after restart"
	}
	// VPP lists an interface-bound mapping at most twice (A-7: once resolved
	// with the interface IP and once with the interface binding). More than two
	// distinct lines means a second outside record was left behind.
	if len(outsideLines) > 2 {
		return tbDetail("expected at most 2 resolved/bound outside ownership lines (A-7), found ", strconv.Itoa(len(outsideLines)))
	}

	ifaceLines := make([]string, 0, 2)
	for line := range strings.Lines(ifaces) {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		if strings.HasSuffix(trimmed, ":") {
			continue
		}
		ifaceLines = append(ifaceLines, trimmed)
	}
	if len(ifaceLines) != 1 {
		return tbDetail("expected exactly 1 NAT44 interface line for ", nat44OutVPPIf, ", found ", strconv.Itoa(len(ifaceLines)))
	}
	if !strings.Contains(ifaceLines[0], nat44OutVPPIf) {
		return tbDetail("NAT44 interface line ", ifaceLines[0], " does not name ", nat44OutVPPIf)
	}
	if !strings.Contains(ifaceLines[0], nat44OutputFeatureToken) {
		return tbDetail("NAT44 interface line ", ifaceLines[0], " missing ", nat44OutputFeatureToken)
	}
	return ""
}

func nat44ParsePoolAddresses(output string) []string {
	var found []string
	for line := range strings.Lines(output) {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		addr, err := netip.ParseAddr(trimmed)
		if err != nil {
			continue
		}
		if !addr.Is4() {
			continue
		}
		found = append(found, addr.String())
	}
	return found
}

// checkNAT44VPPRestart proves AC-12: restarting VPP while Ze keeps running
// causes Ze to detect the new VPP process and reapply NAT44 with zero commits,
// restoring translation in both inside->outside and outside->inside DNAT
// directions.
func (v *VPP) checkNAT44VPPRestart(
	container, work string,
	topo *nat44Topology,
	daemon *running,
	seen *collector,
) (VPPCheck, error) {
	if err := v.restartVPPDelayedSocket(container, work); err != nil {
		return VPPCheck{}, err
	}
	if err := v.bringUpNAT44Links(container); err != nil {
		return VPPCheck{}, err
	}
	if err := v.restartNAT44ProbeServers(container, topo); err != nil {
		return VPPCheck{}, err
	}
	// Expose api.sock only after tap41, tap42, and rtr-out0 exist in the new
	// VPP so Ze's reconnect pass sees tap42 immediately without racing TAP
	// creation. Commit nothing to Ze.
	if out, ok := v.containerText(container, "ln", "-sf", nat44EarlyAPIName, nat44APISocket); !ok {
		return VPPCheck{}, errors.New(tbDetail("expose VPP api.sock symlink: ", out))
	}
	if daemon.exited() {
		return failVPPCheck(nat44CheckVPPRestart, "ze daemon exited across VPP restart", "", seen), nil
	}

	chk, err := v.awaitNAT44State(container, nat44CheckVPPRestart, nat44ShowInterfacesCmd,
		"NAT44 output feature did not reapply on tap42 after VPP restart", seen, hasTap42OutputFeature)
	if err != nil {
		return VPPCheck{}, err
	}
	if chk.Verdict != VPPProofPass {
		return chk, nil
	}

	chk, err = v.awaitNAT44State(container, nat44CheckVPPRestart, nat44ShowAddressesCmd,
		"NAT44 pool did not regain 203.0.113.1 after VPP restart", seen, func(text string) bool {
			return nat44ShowAddressesMatches(text, []string{nat44OutRtrIP}, nil)
		})
	if err != nil {
		return VPPCheck{}, err
	}
	if chk.Verdict != VPPProofPass {
		return chk, nil
	}

	chk, err = v.awaitNAT44State(container, nat44CheckVPPRestart, nat44ShowStaticMappingsCmd,
		tbDetail("NAT44 DNAT mapping ", nat44InSrvAddr, " -> ", nat44DNATPubAddr, " did not reapply after VPP restart"), seen, func(text string) bool {
			return strings.Contains(text, nat44InSrvAddr) && strings.Contains(text, nat44DNATPubAddr)
		})
	if err != nil {
		return VPPCheck{}, err
	}
	if chk.Verdict != VPPProofPass {
		return chk, nil
	}

	// Verify inside->outside masquerade translation after VPP restart.
	if fail := v.verifyNAT44TCPPeer(container, nat44CheckVPPRestart, nat44OutTCPAddr,
		nat44OutRtrIP, "vpp-restart-in2out", seen); fail != nil {
		return *fail, nil
	}

	// Verify outside->inside DNAT translation after VPP restart.
	dnatOut, ok := v.nat44TCPClient(container, nat44NSOut, nat44DNATPubAddr, "", 0, "vpp-restart-dnat")
	// refuse-by-default: guards appendVPPScenario -- the failed check is the answer, and it stops the run
	if !ok {
		return failVPPCheck(nat44CheckVPPRestart,
			tbDetail("outside DNAT TCP to ", nat44DNATPubAddr, " failed after VPP restart"), dnatOut, seen), nil
	}
	if !strings.Contains(dnatOut, nat44LabelInside) {
		return failVPPCheck(nat44CheckVPPRestart,
			"post-VPP-restart DNAT reply did not come from inside server", dnatOut, seen), nil
	}
	dnatPeer, parsed := nat44ParsePeer(dnatOut)
	// refuse-by-default: guards appendVPPScenario -- the failed check is the answer, and it stops the run
	if !parsed {
		return failVPPCheck(nat44CheckVPPRestart,
			tbDetail("post-VPP-restart DNAT reply had no peer address, want ", nat44OutHostIP), dnatOut, seen), nil
	}
	if dnatPeer != nat44OutHostIP {
		return failVPPCheck(nat44CheckVPPRestart,
			tbDetail("post-VPP-restart inside server saw DNAT peer ", dnatPeer, ", want ", nat44OutHostIP), dnatOut, seen), nil
	}

	return passVPPCheck(nat44CheckVPPRestart,
		tbDetail("after VPP restart with no Ze commit, NAT44 reapplied and translated both in2out (",
			nat44OutRtrIP, ") and DNAT (", nat44DNATPubAddr, " -> ", nat44InSrvAddr, ")")), nil
}

// nat44DelayedSocketStartupConfig returns vppIfaceStartupConfig with VPP's API
// socket bound to /run/vpp/api.early so the caller can create tap41/tap42
// before exposing /run/vpp/api.sock to a running Ze daemon.
func nat44DelayedSocketStartupConfig() string {
	return strings.Replace(vppIfaceStartupConfig, "socket-name "+nat44APISocket+"\n", "socket-name "+nat44EarlyAPISocket+"\n", 1)
}

func (v *VPP) restartVPPDelayedSocket(container, work string) error {
	v.stopVPPDaemon(container, work)
	if err := v.writeVPPStartupConf(work, nat44DelayedSocketStartupConfig()); err != nil {
		return err
	}
	if err := v.Docker.ExecDetached(v.ctx, container, vppDaemonCommand, nil); err != nil {
		return errors.New("failed to restart VPP inside the evidence container: " + err.Error())
	}
	if !waitForPath(filepath.Join(work, nat44EarlyAPIName), v.SocketWait) {
		return errors.New(tbDetail("the restarted VPP early API socket did not appear: ",
			strings.TrimSpace(v.containerLog(container))))
	}
	if !waitForPath(filepath.Join(work, "cli.sock"), v.SocketWait) {
		return errors.New("the restarted VPP CLI socket did not appear")
	}
	return nil
}

func hasTap42OutputFeature(text string) bool {
	if !strings.Contains(text, nat44OutVPPIf) {
		return false
	}
	return strings.Contains(text, nat44OutputFeatureToken)
}
