// Design: docs/architecture/testing/interop.md -- real VPP NAT44-ED interface-event and moved-address checks
// Overview: vppevidencenat44.go -- firewall-nat44 topology, config renderer, and core traffic checks
// Related: internal/plugins/firewall/vpp/nat_events_linux.go -- interface/created, interface/up, and 30s retry

package testdeployment

import (
	"errors"
	"strings"

	"github.com/ze-software/ze/internal/le/interoplab"
)

const (
	nat44CheckLateIface     = "late-interface"
	nat44CheckIfaceRemade   = "interface-remade"
	nat44CheckAddressFollow = "address-follow"

	nat44TunnelName        = "gretun0"
	nat44TunnelHostIf      = "gre-nat0"
	nat44TunnelLocalIP     = nat44OutRtrIP
	nat44TunnelRemote1IP   = nat44OutHostIP
	nat44TunnelRemote2IP   = "203.0.113.30"
	nat44TunnelOverlayRtr  = "198.51.100.1"
	nat44TunnelOverlayHost = "198.51.100.2"
	nat44TunnelListenAddr  = ":9004"
	nat44TunnelTargetAddr  = "198.51.100.2:9004"
	nat44LabelTunnel       = "tunnel-outside"

	nat44FollowLiveIP    = "203.0.113.3"
	nat44FollowOfflineIP = "203.0.113.4"

	nat44ShowGRECmd         = "show gre tunnel"
	nat44ShowInterfacesCmd  = "show nat44 interfaces"
	nat44GREPrefix          = "gre"
	nat44OutputFeatureToken = "output-feature"
)

// runNAT44EventChecks runs the Phase 4 real-VPP checks: late-interface (AC-17),
// interface-remade (AC-25), and address-follow (AC-20 & AC-21). It returns the
// active daemon and collector because address-follow restarts Ze cleanly while
// VPP keeps running under flush-on-shutdown false.
func (v *VPP) runNAT44EventChecks(
	container, work string,
	daemon *running,
	seen *collector,
) ([]VPPCheck, *running, *collector, error) {
	checks := make([]VPPCheck, 0, 3)

	// Start a wildcard-bound probe server in nat-out on port 9004 so recreating
	// gre-nat0 during interface-remade keeps the listener alive.
	tunSrv, err := v.startNAT44ProbeServer(container, nat44NSOut, nat44LabelTunnel, nat44TunnelListenAddr, "")
	if err != nil {
		return checks, daemon, seen, err
	}
	defer v.stopVPPProcess(tunSrv.proc, tunSrv.seen)
	defer func() {
		_, _ = v.containerText(container, "ip", "-n", nat44NSOut, ipLink, "del", nat44TunnelHostIf)
		_, _ = v.containerText(container, "ip", "-n", nat44NSOut, ipAddr, "del", nat44TunnelRemote2IP+"/24", ipDev, nat44OutHostIf)
	}()

	// 1. late-interface (AC-17): commit masquerade on absent gretun0, then create
	// gretun0 with no firewall change -> NAT activates automatically.
	lateCheck, err := v.checkNAT44LateInterface(container, daemon, seen)
	if err != nil {
		return checks, daemon, seen, err
	}
	checks = append(checks, lateCheck)
	if lateCheck.Verdict != VPPProofPass {
		return checks, daemon, seen, nil
	}

	// 2. interface-remade (AC-25): change gretun0 remote endpoint with no
	// firewall change -> Ze deletes/recreates the tunnel and reapplies NAT.
	remadeCheck, err := v.checkNAT44InterfaceRemade(container, daemon, seen)
	if err != nil {
		return checks, daemon, seen, err
	}
	checks = append(checks, remadeCheck)
	if remadeCheck.Verdict != VPPProofPass {
		return checks, daemon, seen, nil
	}

	// 3. address-follow (AC-20 & AC-21): move tap42's IPv4 address twice, first
	// by live commit and second in config while Ze is stopped under
	// flush-on-shutdown false while VPP keeps running.
	followCheck, nextDaemon, nextSeen, err := v.checkNAT44AddressFollow(container, work, daemon, seen)
	if err != nil {
		return checks, nextDaemon, nextSeen, err
	}
	checks = append(checks, followCheck)
	return checks, nextDaemon, nextSeen, nil
}

func (v *VPP) checkNAT44LateInterface(container string, daemon *running, seen *collector) (VPPCheck, error) {
	// Step 1: commit masquerade on gretun0 before gretun0 exists in VPP.
	pendingCfg := vppNAT44Config(vppNAT44ConfigSpec{
		source:   nat44SourceMasquerade,
		outIface: nat44TunnelName,
	})
	if err := v.reloadNAT44AndAwait(container, pendingCfg, daemon, seen); err != nil {
		return failVPPCheck(nat44CheckLateIface, err.Error(), "", seen), nil
	}
	ifacesBefore, err := v.query(container, nat44ShowInterfacesCmd)
	if err != nil {
		return VPPCheck{}, err
	}
	if strings.Contains(ifacesBefore, nat44GREPrefix) {
		return failVPPCheck(nat44CheckLateIface,
			"VPP already listed a GRE NAT44 interface before gretun0 was created", ifacesBefore, seen), nil
	}

	// Set up the far GRE endpoint inside nat-out.
	if err := v.setupNAT44FarGRE(container, nat44TunnelRemote1IP); err != nil {
		return failVPPCheck(nat44CheckLateIface, err.Error(), "", seen), nil
	}

	// Step 2: add tunnel gretun0 in interface {} with NO change to firewall {}.
	withTunnelCfg := vppNAT44Config(vppNAT44ConfigSpec{
		source:          nat44SourceMasquerade,
		outIface:        nat44TunnelName,
		greTunnelLocal:  nat44TunnelLocalIP,
		greTunnelRemote: nat44TunnelRemote1IP,
		greTunnelAddr:   nat44TunnelOverlayRtr + "/24",
	})
	if err := v.reloadEvidenceConfig(container, vppNAT44ConfigFile, withTunnelCfg, daemon); err != nil {
		return failVPPCheck(nat44CheckLateIface, err.Error(), "", seen), nil
	}

	chk, err := v.awaitNAT44State(container, nat44CheckLateIface, nat44ShowGRECmd,
		"VPP did not create gretun0 after interface reload", seen, func(text string) bool {
			return strings.Contains(text, nat44TunnelRemote1IP)
		})
	if err != nil {
		return VPPCheck{}, err
	}
	if chk.Verdict != VPPProofPass {
		return chk, nil
	}

	chk, err = v.awaitNAT44State(container, nat44CheckLateIface, nat44ShowInterfacesCmd,
		"NAT44 output feature did not activate on late gretun0", seen, hasGREOutputFeature)
	if err != nil {
		return VPPCheck{}, err
	}
	if chk.Verdict != VPPProofPass {
		return chk, nil
	}

	chk, err = v.awaitNAT44State(container, nat44CheckLateIface, nat44ShowAddressesCmd,
		"NAT44 pool did not gain gretun0 address after late creation", seen, func(text string) bool {
			return strings.Contains(text, nat44TunnelOverlayRtr)
		})
	if err != nil {
		return VPPCheck{}, err
	}
	if chk.Verdict != VPPProofPass {
		return chk, nil
	}

	if fail := v.verifyNAT44TCPPeer(container, nat44CheckLateIface, nat44TunnelTargetAddr,
		nat44TunnelOverlayRtr, "late-iface", seen); fail != nil {
		return *fail, nil
	}
	return passVPPCheck(nat44CheckLateIface,
		tbDetail("NAT activated on late gretun0 without a second firewall commit; TCP translated to ", nat44TunnelOverlayRtr)), nil
}

func (v *VPP) checkNAT44InterfaceRemade(container string, daemon *running, seen *collector) (VPPCheck, error) {
	if out, ok := v.containerText(container, "ip", "-n", nat44NSOut, ipAddr, "replace", nat44TunnelRemote2IP+"/24", ipDev, nat44OutHostIf); !ok {
		return VPPCheck{}, errors.New(tbDetail("add secondary tunnel endpoint in nat-out: ", out))
	}
	if err := v.setupNAT44FarGRE(container, nat44TunnelRemote2IP); err != nil {
		return failVPPCheck(nat44CheckIfaceRemade, err.Error(), "", seen), nil
	}

	// Change ONLY gretun0's remote endpoint with ZERO firewall changes (AC-25).
	remadeCfg := vppNAT44Config(vppNAT44ConfigSpec{
		source:          nat44SourceMasquerade,
		outIface:        nat44TunnelName,
		greTunnelLocal:  nat44TunnelLocalIP,
		greTunnelRemote: nat44TunnelRemote2IP,
		greTunnelAddr:   nat44TunnelOverlayRtr + "/24",
	})
	if err := v.reloadEvidenceConfig(container, vppNAT44ConfigFile, remadeCfg, daemon); err != nil {
		return failVPPCheck(nat44CheckIfaceRemade, err.Error(), "", seen), nil
	}

	chk, err := v.awaitNAT44State(container, nat44CheckIfaceRemade, nat44ShowGRECmd,
		"VPP did not replace gretun0 with new remote endpoint", seen, func(text string) bool {
			return strings.Contains(text, "dst "+nat44TunnelRemote2IP+" ") && !strings.Contains(text, "dst "+nat44TunnelRemote1IP+" ")
		})
	if err != nil {
		return VPPCheck{}, err
	}
	if chk.Verdict != VPPProofPass {
		return chk, nil
	}

	chk, err = v.awaitNAT44State(container, nat44CheckIfaceRemade, nat44ShowInterfacesCmd,
		"NAT44 output feature was not reapplied to remade gretun0", seen, hasGREOutputFeature)
	if err != nil {
		return VPPCheck{}, err
	}
	if chk.Verdict != VPPProofPass {
		return chk, nil
	}

	chk, err = v.awaitNAT44State(container, nat44CheckIfaceRemade, nat44ShowAddressesCmd,
		"NAT44 pool lost gretun0 address after tunnel remake", seen, func(text string) bool {
			return strings.Contains(text, nat44TunnelOverlayRtr)
		})
	if err != nil {
		return VPPCheck{}, err
	}
	if chk.Verdict != VPPProofPass {
		return chk, nil
	}

	if fail := v.verifyNAT44TCPPeer(container, nat44CheckIfaceRemade, nat44TunnelTargetAddr,
		nat44TunnelOverlayRtr, "remade-iface", seen); fail != nil {
		return *fail, nil
	}
	return passVPPCheck(nat44CheckIfaceRemade,
		tbDetail("after tunnel endpoint change without firewall edit, NAT reapplied and translated TCP to ", nat44TunnelOverlayRtr)), nil
}

func (v *VPP) checkNAT44AddressFollow(
	container, work string,
	daemon *running,
	seen *collector,
) (VPPCheck, *running, *collector, error) {
	flushFalse := false

	// Switch NAT back from gretun0 to tap42 while gretun0 still exists so VPP
	// can remove gretun0's interface-bound entry and ze-nat/outside record
	// cleanly before baseCfg deletes gretun0.
	switchBackCfg := vppNAT44Config(vppNAT44ConfigSpec{
		source:          nat44SourceMasquerade,
		outIfaceAddr:    nat44OutRtrIP + "/24",
		greTunnelLocal:  nat44TunnelLocalIP,
		greTunnelRemote: nat44TunnelRemote2IP,
		greTunnelAddr:   nat44TunnelOverlayRtr + "/24",
		flushOnShutdown: &flushFalse,
	})
	if err := v.reloadNAT44AndAwait(container, switchBackCfg, daemon, seen); err != nil {
		return failVPPCheck(nat44CheckAddressFollow, err.Error(), "", seen), daemon, seen, nil
	}

	// Establish masquerade on tap42 managed by Ze with initial address 203.0.113.1/24
	// and flush-on-shutdown false so the second move can happen while Ze is stopped.
	baseCfg := vppNAT44Config(vppNAT44ConfigSpec{
		source:          nat44SourceMasquerade,
		outIfaceAddr:    nat44OutRtrIP + "/24",
		flushOnShutdown: &flushFalse,
	})
	if err := v.reloadNAT44AndAwait(container, baseCfg, daemon, seen); err != nil {
		return failVPPCheck(nat44CheckAddressFollow, err.Error(), "", seen), daemon, seen, nil
	}
	chk, err := v.awaitNAT44State(container, nat44CheckAddressFollow, nat44ShowAddressesCmd,
		"initial tap42 address absent from NAT44 pool", seen, func(text string) bool {
			return nat44ShowAddressesMatches(text, []string{nat44OutRtrIP}, nil)
		})
	if err != nil {
		return VPPCheck{}, daemon, seen, err
	}
	if chk.Verdict != VPPProofPass {
		return chk, daemon, seen, nil
	}

	// Change 1 (live commit): tap42 moves from 203.0.113.1 -> 203.0.113.3.
	liveMoveCfg := vppNAT44Config(vppNAT44ConfigSpec{
		source:          nat44SourceMasquerade,
		outIfaceAddr:    nat44FollowLiveIP + "/24",
		flushOnShutdown: &flushFalse,
	})
	if err := v.reloadEvidenceConfig(container, vppNAT44ConfigFile, liveMoveCfg, daemon); err != nil {
		return failVPPCheck(nat44CheckAddressFollow, err.Error(), "", seen), daemon, seen, nil
	}
	chk, err = v.awaitNAT44State(container, nat44CheckAddressFollow, nat44ShowAddressesCmd,
		"NAT44 pool did not follow live commit address move to 203.0.113.3", seen, func(text string) bool {
			return nat44ShowAddressesMatches(text, []string{nat44FollowLiveIP}, []string{nat44OutRtrIP})
		})
	if err != nil {
		return VPPCheck{}, daemon, seen, err
	}
	if chk.Verdict != VPPProofPass {
		return chk, daemon, seen, nil
	}
	if fail := v.verifyNAT44TCPPeer(container, nat44CheckAddressFollow, nat44OutTCPAddr,
		nat44FollowLiveIP, "follow-live", seen); fail != nil {
		return *fail, daemon, seen, nil
	}

	// Change 2 (offline): stop Ze cleanly with flush-on-shutdown false so VPP
	// keeps NAT running, edit config to 203.0.113.4/24, and start a fresh Ze.
	v.stopVPPProcess(daemon, seen)

	heldWhileDown, err := v.query(container, nat44ShowAddressesCmd)
	if err != nil {
		return VPPCheck{}, nil, nil, err
	}
	if !nat44ShowAddressesMatches(heldWhileDown, []string{nat44FollowLiveIP}, nil) {
		return failVPPCheck(nat44CheckAddressFollow,
			"VPP did not keep NAT44 pool address while Ze stopped with flush-on-shutdown false", heldWhileDown, seen), nil, nil, nil
	}

	offlineMoveCfg := vppNAT44Config(vppNAT44ConfigSpec{
		source:          nat44SourceMasquerade,
		outIfaceAddr:    nat44FollowOfflineIP + "/24",
		flushOnShutdown: &flushFalse,
	})
	if err := v.writeConfig(work, vppNAT44ConfigFile, offlineMoveCfg); err != nil {
		return VPPCheck{}, nil, nil, err
	}
	nextDaemon, nextSeen, err := v.startEvidenceDaemonWithEnv(container, vppNAT44ConfigFile, 0, []interoplab.EnvironmentVariable{
		{Name: "ZE_LOG_INTERFACE", Value: zeLogDebug},
		{Name: "ZE_LOG_IFACE_VPP", Value: zeLogDebug},
	})
	if err != nil {
		return VPPCheck{}, nil, nil, err
	}
	if !v.waitDaemonLine(nextSeen, nextDaemon, vppFirewallLine) {
		return failVPPCheck(nat44CheckAddressFollow,
			"new Ze daemon did not apply firewall config after offline address move", "", nextSeen), nextDaemon, nextSeen, nil
	}

	chk, err = v.awaitNAT44State(container, nat44CheckAddressFollow, nat44ShowAddressesCmd,
		"NAT44 pool did not recover 203.0.113.4 after offline address move (AC-20/AC-21)", nextSeen, func(text string) bool {
			return nat44ShowAddressesMatches(text, []string{nat44FollowOfflineIP}, []string{nat44FollowLiveIP, nat44OutRtrIP})
		})
	if err != nil {
		return VPPCheck{}, nextDaemon, nextSeen, err
	}
	if chk.Verdict != VPPProofPass {
		if addrs, qErr := v.query(container, "show interface address"); qErr == nil {
			chk.Detail = tbDetail(chk.Detail, "\nshow interface address:\n", addrs)
		}
		if ifaces, qErr := v.query(container, nat44ShowInterfacesCmd); qErr == nil {
			chk.Detail = tbDetail(chk.Detail, "\nshow nat44 interfaces:\n", ifaces)
		}
		if maps, qErr := v.query(container, nat44ShowStaticMappingsCmd); qErr == nil {
			chk.Detail = tbDetail(chk.Detail, "\nshow nat44 static mappings:\n", maps)
		}
		return chk, nextDaemon, nextSeen, nil
	}

	// Confirm no apply failure was logged for the -6 entry-delete repair (AC-21).
	for _, line := range nextSeen.tailLines() {
		if strings.Contains(line, "repair NAT44 interface pool binding") {
			return failVPPCheck(nat44CheckAddressFollow,
				"offline address move logged an apply failure on VPP's -6 answer", line, nextSeen), nextDaemon, nextSeen, nil
		}
		if strings.Contains(line, "NO_SUCH_ENTRY") {
			return failVPPCheck(nat44CheckAddressFollow,
				"offline address move logged NO_SUCH_ENTRY on VPP's -6 answer", line, nextSeen), nextDaemon, nextSeen, nil
		}
	}

	if fail := v.verifyNAT44TCPPeer(container, nat44CheckAddressFollow, nat44OutTCPAddr,
		nat44FollowOfflineIP, "follow-offline", nextSeen); fail != nil {
		return *fail, nextDaemon, nextSeen, nil
	}

	return passVPPCheck(nat44CheckAddressFollow,
		tbDetail("masquerade followed live address move to ", nat44FollowLiveIP,
			" and offline move to ", nat44FollowOfflineIP, " with no -6 apply failure")), nextDaemon, nextSeen, nil
}

func (v *VPP) awaitNAT44State(
	container, check, cmd, failMsg string,
	seen *collector,
	pred func(string) bool,
) (VPPCheck, error) {
	ok, out, err := v.awaitQuery(container, cmd, true, v.vppApplyWait(), pred)
	if err != nil {
		return VPPCheck{}, err
	}
	// refuse-by-default: guards appendVPPScenario -- the failed check is the answer, and it stops the run
	if !ok {
		return failVPPCheck(check, failMsg, out, seen), nil
	}
	return passVPPCheck(check, ""), nil
}

func (v *VPP) verifyNAT44TCPPeer(container, check, target, wantPeer, msg string, seen *collector) *VPPCheck {
	tcpOut, ok := v.nat44TCPClient(container, nat44NSIn, target, "", 0, msg)
	if !ok {
		c := failVPPCheck(check, tbDetail("inside TCP to ", target, " failed"), tcpOut, seen)
		return &c
	}
	peer, parsed := nat44ParsePeer(tcpOut)
	if !parsed {
		c := failVPPCheck(check, tbDetail("outside host saw unparsed TCP reply, want ", wantPeer), tcpOut, seen)
		return &c
	}
	if peer != wantPeer {
		c := failVPPCheck(check, tbDetail("outside host saw TCP source ", peer, ", want ", wantPeer), tcpOut, seen)
		return &c
	}
	return nil
}

func hasGREOutputFeature(text string) bool {
	return strings.Contains(text, nat44GREPrefix) && strings.Contains(text, nat44OutputFeatureToken)
}

func (v *VPP) setupNAT44FarGRE(container, localIP string) error {
	_, _ = v.containerText(container, "ip", "-n", nat44NSOut, ipLink, "del", nat44TunnelHostIf)
	for _, cmd := range [][]string{
		{"ip", "-n", nat44NSOut, ipLink, ipAdd, nat44TunnelHostIf, "type", nat44GREPrefix, "local", localIP, "remote", nat44TunnelLocalIP, "ttl", "64"},
		{"ip", "-n", nat44NSOut, ipAddr, ipAdd, nat44TunnelOverlayHost + "/24", ipDev, nat44TunnelHostIf},
		{"ip", "-n", nat44NSOut, ipLink, ipSet, nat44TunnelHostIf, "up"},
	} {
		if out, ok := v.containerText(container, cmd...); !ok {
			return errors.New(tbDetail("configure far GRE tunnel (", strings.Join(cmd, " "), "): ", out))
		}
	}
	return nil
}
