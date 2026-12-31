// Design: docs/architecture/testing/interop.md -- tunnels, external VPP, BGP, OSPF, and PPPoE checks for firewall-links-wait
// Overview: vppevidencefirewallwait.go -- shared topology, config builders, and Rows 1..5 + Control
// Related: vppevidencefirewallwait_probe_integration_linux_test.go -- Linux probe modes
// Related: vppevidencefirewallwait_pppoe_rate_probe_integration_linux_test.go -- Linux PPPoE subscriber client
package testdeployment

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/le/interoplab"
)

// checkFWWaitTunnels proves Row 6 (AC-18): committing an IPIP, GRE, and
// WireGuard tunnel whose far ends already send denied+permitted packets (with
// FlowSpec passes running concurrently) delivers 0 denied packets and > 0
// permitted packets on all three tunnels.
func (v *VPP) checkFWWaitTunnels(container, work string, topo *fwWaitTopology) (VPPCheck, error) {
	v.stopAnyVPP(container, work)
	if err := v.setupFWWaitFarTunnels(container, topo); err != nil {
		return VPPCheck{}, err
	}
	defer v.teardownFWWaitFarTunnels(container)

	fsPeer, err := v.startFWWaitBGPFlowSpecPeer(container, fwWaitFlowSpecPort)
	if err != nil {
		return VPPCheck{}, err
	}
	defer v.stopVPPProcess(fsPeer.proc, fsPeer.seen)

	// Start Ze with in0, out0, WireGuard plugin enabled, and hook-output
	// firewall + FlowSpec churn BEFORE adding any tunnel.
	baseCfg := vppFWWaitConfig(fwWaitConfigSpec{
		startupCLI:    fwWaitPortsCLIPath,
		withWireguard: true,
		withLCP:       true,
		withInOut:     true,
		withFirewall:  true,
		useOutputHook: true,
		withFlowSpec:  true,
		flowSpecPort:  fwWaitFlowSpecPort,
		loginBlock:    topo.login,
	})
	daemon, seen, err := v.startFWWaitZe(container, work, baseCfg)
	if err != nil {
		return VPPCheck{}, err
	}
	defer func() {
		v.stopVPPProcess(daemon, seen)
		v.stopAnyVPP(container, work)
	}()

	// Start all three far-end continuous senders BEFORE the commit adds the tunnels.
	txIPIP, err := v.startFWWaitSender(container, fwWaitNSIn, fwWaitEncapIPIP, fwWaitIPIPHostIP, fwWaitOutIPIPIP, fwWaitDeniedPort)
	if err != nil {
		return VPPCheck{}, err
	}
	defer v.stopVPPProcess(txIPIP.proc, txIPIP.seen)

	txGRE, err := v.startFWWaitSender(container, fwWaitNSIn, nat44GREPrefix, fwWaitGREHostIP, fwWaitOutGREIP, fwWaitDeniedPort)
	if err != nil {
		return VPPCheck{}, err
	}
	defer v.stopVPPProcess(txGRE.proc, txGRE.seen)

	txWG, err := v.startFWWaitSender(container, fwWaitNSIn, "wg", fwWaitWGHostIP, fwWaitOutWGIP, fwWaitDeniedPort)
	if err != nil {
		return VPPCheck{}, err
	}
	defer v.stopVPPProcess(txWG.proc, txWG.seen)

	if err := v.resetFWWaitReceiver(topo.receiver); err != nil {
		return VPPCheck{}, err
	}

	// Commit adding IPIP, GRE, and WireGuard tunnels together.
	withTunnelsCfg := vppFWWaitConfig(fwWaitConfigSpec{
		startupCLI:    fwWaitPortsCLIPath,
		withWireguard: true,
		withLCP:       true,
		withInOut:     true,
		withTunnels:   true,
		wgRouterPriv:  topo.wgRouter.private,
		wgFarPub:      topo.wgFar.public,
		withFirewall:  true,
		useOutputHook: true,
		withFlowSpec:  true,
		flowSpecPort:  fwWaitFlowSpecPort,
		loginBlock:    topo.login,
	})
	if err := v.reloadFWWaitZe(container, withTunnelsCfg, daemon, seen); err != nil {
		return failVPPCheck(fwWaitCheckTunnels, tbDetail("commit adding tunnels failed: ", err.Error()), "", seen), nil
	}

	tunnelSrcs := []string{fwWaitIPIPHostIP, fwWaitGREHostIP, fwWaitWGHostIP}
	snap, ok, err := v.awaitFWWaitTraffic(container, topo.receiver, 45*time.Second,
		func(s fwWaitRecvSnapshot) bool {
			for _, src := range tunnelSrcs {
				if s.BySource[src].Permitted < 10 {
					return false
				}
			}
			return true
		})
	if err != nil {
		return VPPCheck{}, err
	}
	// refuse-by-default: guards appendVPPScenario -- the failed check is the answer, and it stops the run
	if !ok {
		diag := v.fwWaitVPPDiag(container, "show interface", "show interface address", "show acl-plugin interface", "show acl-plugin acl", "show errors", "show ipip tunnel", "show gre tunnel", "show wireguard interface")
		return failVPPCheck(fwWaitCheckTunnels,
			tbDetail("not all tunnels delivered permitted traffic (ipip=", u64Text(snap.BySource[fwWaitIPIPHostIP].Permitted),
				", gre=", u64Text(snap.BySource[fwWaitGREHostIP].Permitted),
				", wg=", u64Text(snap.BySource[fwWaitWGHostIP].Permitted), ")"), diag, seen), nil
	}
	for _, src := range tunnelSrcs {
		if snap.BySource[src].Denied != 0 {
			return failVPPCheck(fwWaitCheckTunnels,
				tbDetail("tunnel source ", src, " leaked denied=", u64Text(snap.BySource[src].Denied)), "", seen), nil
		}
	}
	return passVPPCheck(fwWaitCheckTunnels,
		tbDetail("AC-18 passed: IPIP (perm=", u64Text(snap.BySource[fwWaitIPIPHostIP].Permitted),
			"), GRE (perm=", u64Text(snap.BySource[fwWaitGREHostIP].Permitted),
			"), WG (perm=", u64Text(snap.BySource[fwWaitWGHostIP].Permitted), ") all had denied=0")), nil
}

func (v *VPP) setupFWWaitFarTunnels(container string, topo *fwWaitTopology) error {
	v.teardownFWWaitFarTunnels(container)
	for _, cmd := range [][]string{
		{"ip", "-n", fwWaitNSIn, ipLink, ipAdd, fwWaitIPIPFarDev, ipType, fwWaitEncapIPIP, fwWaitIPLocal, fwWaitInHostIP, fwWaitIPRemote, fwWaitInRtrIP, fwWaitIPTTL, "64"},
		{"ip", "-n", fwWaitNSIn, ipAddr, fwWaitIPReplace, fwWaitIPIPHostIP + "/24", ipDev, fwWaitIPIPFarDev},
		{"ip", "-n", fwWaitNSIn, ipLink, ipSet, fwWaitIPIPFarDev, "up"},
		{"ip", "-n", fwWaitNSIn, fwWaitIPRoute, fwWaitIPReplace, fwWaitOutIPIPIP + "/32", ipDev, fwWaitIPIPFarDev},

		{"ip", "-n", fwWaitNSIn, ipLink, ipAdd, fwWaitGREFarDev, ipType, nat44GREPrefix, fwWaitIPLocal, fwWaitInHostIP, fwWaitIPRemote, fwWaitInRtrIP, fwWaitIPTTL, "64"},
		{"ip", "-n", fwWaitNSIn, ipAddr, fwWaitIPReplace, fwWaitGREHostIP + "/24", ipDev, fwWaitGREFarDev},
		{"ip", "-n", fwWaitNSIn, ipLink, ipSet, fwWaitGREFarDev, "up"},
		{"ip", "-n", fwWaitNSIn, fwWaitIPRoute, fwWaitIPReplace, fwWaitOutGREIP + "/32", ipDev, fwWaitGREFarDev},

		{"ip", "-n", fwWaitNSIn, ipLink, ipAdd, fwWaitWGFarDev, ipType, fwWaitEncapWG},
		{"ip", "-n", fwWaitNSIn, ipAddr, fwWaitIPReplace, fwWaitWGHostIP + "/24", ipDev, fwWaitWGFarDev},
	} {
		if out, ok := v.containerText(container, cmd...); !ok {
			return errors.New(tbDetail("setup far tunnel (", strings.Join(cmd, " "), "): ", out))
		}
	}
	wgArgv := v.fwWaitProbeArgv(fwWaitNSIn,
		"-vpp-fwwait-mode", fwWaitProbeModeWGSetup,
		"-vpp-fwwait-wg-if", fwWaitWGFarDev,
		"-vpp-fwwait-wg-priv", topo.wgFar.private,
		"-vpp-fwwait-wg-peer-pub", topo.wgRouter.public,
		"-vpp-fwwait-wg-port", "51820",
		"-vpp-fwwait-wg-endpoint", fwWaitInRtrIP+":51820",
	)
	out, ok := v.containerText(container, wgArgv...)
	if !ok {
		return errors.New(tbDetail("configure far WireGuard peer via wgctrl: ", out))
	}
	if !strings.Contains(out, fwWaitWGReady) {
		return errors.New(tbDetail("configure far WireGuard peer missing ready marker: ", out))
	}
	for _, cmd := range [][]string{
		{"ip", "-n", fwWaitNSIn, ipLink, ipSet, fwWaitWGFarDev, "up"},
		{"ip", "-n", fwWaitNSIn, fwWaitIPRoute, fwWaitIPReplace, fwWaitOutWGIP + "/32", ipDev, fwWaitWGFarDev},
	} {
		if out, ok := v.containerText(container, cmd...); !ok {
			return errors.New(tbDetail("bring up far WireGuard (", strings.Join(cmd, " "), "): ", out))
		}
	}
	return nil
}

func (v *VPP) fwWaitVPPDiag(container string, cmds ...string) string {
	var tb textbuf.Buffer
	for _, cmd := range cmds {
		out, ok := v.vppctl(container, cmd)
		tb.Str("=== ").Str(cmd)
		if !ok {
			tb.Str(" (failed)")
		}
		tb.Str(" ===\n").Str(out).Str("\n")
	}
	return tb.String()
}

func (v *VPP) teardownFWWaitFarTunnels(container string) {
	for _, dev := range []string{fwWaitIPIPFarDev, fwWaitGREFarDev, fwWaitWGFarDev} {
		_, _ = v.containerText(container, "ip", "-n", fwWaitNSIn, ipLink, fwWaitIPDel, dev)
	}
}

// checkFWWaitExternalVPP proves Row 7 (AC-9): an externally started VPP keeps
// the exact same PID across both commits while Ethernet, VLAN 100, and IPIP
// tunnel wait behind a limit-rate apply failure:
// (a) commit removing limit-rate raises all 3 links with remaining rules active;
// (b) second run removing firewall raises all 3 links, passes both denied and
// permitted packets, and leaves zero ze-hold/deny ACLs in VPP.
func (v *VPP) checkFWWaitExternalVPP(container, work string, topo *fwWaitTopology) (VPPCheck, error) {
	if err := v.setupFWWaitIPIPFarOnly(container); err != nil {
		return VPPCheck{}, err
	}
	defer func() {
		_, _ = v.containerText(container, "ip", "-n", fwWaitNSIn, ipLink, fwWaitIPDel, fwWaitIPIPFarDev)
	}()

	txVLAN, err := v.startFWWaitSender(container, fwWaitNSIn, "ext-vlan", fwWaitVLANHostIP, fwWaitOutVLANIP, fwWaitDeniedPort)
	if err != nil {
		return VPPCheck{}, err
	}
	defer v.stopVPPProcess(txVLAN.proc, txVLAN.seen)

	txIPIP, err := v.startFWWaitSender(container, fwWaitNSIn, "ext-ipip", fwWaitIPIPHostIP, fwWaitOutIPIPIP, fwWaitDeniedPort)
	if err != nil {
		return VPPCheck{}, err
	}
	defer v.stopVPPProcess(txIPIP.proc, txIPIP.seen)

	// Run (a): external VPP + limit-rate failure -> commit removing limit-rate.
	failA, pidA, err := v.runFWWaitExternalSubcase(container, work, topo, false)
	if err != nil {
		return VPPCheck{}, err
	}
	if failA != nil {
		return *failA, nil
	}

	// Run (b): fresh external VPP + limit-rate failure -> commit removing firewall.
	failB, pidB, err := v.runFWWaitExternalSubcase(container, work, topo, true)
	if err != nil {
		return VPPCheck{}, err
	}
	if failB != nil {
		return *failB, nil
	}

	return passVPPCheck(fwWaitCheckExternalVPP,
		tbDetail("AC-9 external VPP passed: (a) remove limit-rate kept PID ", pidA,
			" with all 3 links up and denied=0; (b) remove firewall kept PID ", pidB,
			" with all 3 links up, both packet kinds arriving, and no ", fwWaitDenyACLTag, " ACL left")), nil
}

func (v *VPP) setupFWWaitIPIPFarOnly(container string) error {
	_, _ = v.containerText(container, "ip", "-n", fwWaitNSIn, ipLink, fwWaitIPDel, fwWaitIPIPFarDev)
	for _, cmd := range [][]string{
		{"ip", "-n", fwWaitNSIn, ipLink, ipAdd, fwWaitIPIPFarDev, ipType, fwWaitEncapIPIP, fwWaitIPLocal, fwWaitInHostIP, fwWaitIPRemote, fwWaitInRtrIP, fwWaitIPTTL, "64"},
		{"ip", "-n", fwWaitNSIn, ipAddr, fwWaitIPReplace, fwWaitIPIPHostIP + "/24", ipDev, fwWaitIPIPFarDev},
		{"ip", "-n", fwWaitNSIn, ipLink, ipSet, fwWaitIPIPFarDev, "up"},
		{"ip", "-n", fwWaitNSIn, fwWaitIPRoute, fwWaitIPReplace, fwWaitOutIPIPIP + "/32", ipDev, fwWaitIPIPFarDev},
	} {
		if out, ok := v.containerText(container, cmd...); !ok {
			return errors.New(tbDetail("setup external-VPP ipip-far: ", out))
		}
	}
	return nil
}

func (v *VPP) startExternalVPP(container, work string) (string, error) {
	return v.startExternalVPPMode(container, work, false)
}

func (v *VPP) startExternalVPPWithLoopback(container, work string) (string, error) {
	return v.startExternalVPPMode(container, work, true)
}

func (v *VPP) startExternalVPPMode(container, work string, withLoopback bool) (string, error) {
	v.stopAnyVPP(container, work)
	startup := vppFWWaitExtStartupConf("")
	if withLoopback {
		// Hold /run/vpp/api.sock back behind api.early until both host-veth
		// interfaces and loop0 exist, so Ze cannot reconnect and reapply
		// before loop0 is visible to VPP's limit-rate check.
		startup = strings.Replace(startup, "socket-name "+bgpSocket+"\n", "socket-name "+bgpSocketEarly+"\n", 1)
	}
	if err := v.writeVPPStartupConf(work, startup); err != nil {
		return "", err
	}
	if withLoopback {
		v.cliSock = vppLegacyCLISock
		if err := v.Docker.ExecDetached(v.ctx, container, vppDaemonCommand, nil); err != nil {
			return "", errors.New("failed to start external VPP: " + err.Error())
		}
		if !waitForPath(filepath.Join(work, "api.early"), v.SocketWait) {
			return "", errors.New("external VPP early API socket did not appear")
		}
		if !waitForPath(filepath.Join(work, "cli.sock"), v.SocketWait) {
			return "", errors.New("external VPP CLI socket did not appear")
		}
	} else {
		if err := v.startVPP(container, work); err != nil {
			return "", err
		}
	}
	if err := v.createVPPHostInterfaces(container, [][2]string{
		{fwWaitVethIn, fwWaitMACIn},
		{fwWaitVethOut, fwWaitMACOut},
		{fwWaitVethIn3, fwWaitMACIn3},
		{fwWaitVethPPPoE, fwWaitMACPPPoE},
	}); err != nil {
		return "", err
	}
	if withLoopback {
		if out, ok := v.vppctl(container, "create loopback interface"); !ok {
			return "", errors.New(tbDetail("create loopback for OSPF refusal check: ", out))
		}
		if out, ok := v.containerText(container, "ln", "-sf", "api.early", bgpSocket); !ok {
			return "", errors.New(tbDetail("expose external VPP API socket: ", out))
		}
	}
	pid, ok := v.vppPID(container)
	if !ok {
		return "", errors.New("could not read externally started VPP PID")
	}
	return pid, nil
}

func (v *VPP) runFWWaitExternalSubcase(container, work string, topo *fwWaitTopology, removeFirewall bool) (*VPPCheck, string, error) {
	label := "(a) remove limit-rate"
	if removeFirewall {
		label = "(b) remove firewall"
	}
	pidBefore, err := v.startExternalVPP(container, work)
	if err != nil {
		return nil, "", err
	}
	defer v.stopAnyVPP(container, work)

	if err := v.resetFWWaitReceiver(topo.receiver); err != nil {
		return nil, "", err
	}

	// Start Ze with external VPP, Ethernet + VLAN 100 + IPIP tunnel, and a
	// limit-rate beside the tunnel. At boot, limit-rate fails apply on the
	// tunnel, so we start first without the tunnel (so boot succeeds), then
	// commit adding the IPIP tunnel + VLAN + Ethernet (or commit limit-rate +
	// tunnel on the running external VPP so links wait deterministically).
	// Actually: starting with no firewall, then committing limit-rate + tunnel
	// or starting with external VPP where links are down and firewall has
	// limit-rate fails boot (firewall HoldsBoot). So boot with Ethernet +
	// firewall (no limit-rate, no tunnel) OR start without the tunnel, then
	// commit adding VLAN 100 + IPIP + limit-rate together? Wait: the Ethernet
	// link must wait too! How can Ethernet, VLAN, AND IPIP all wait on an
	// external VPP?
	// Answer: Start Ze with `vpp { enabled true; ... }` (connecting to the
	// already-running VPP), `interface { backend vpp; }` (no links yet), and
	// (no links yet) and `firewall { backend vpp; ... limit-rate ... }` (0
	// tunnels so boot succeeds!), then commit adding `in0` (Ethernet + VLAN
	// 100), `out0`, and `ipiptun0` in ONE commit: the interface part creates
	// all 3 waiting down (binding ze-hold/deny to ipip0), and the reapply fails
	// because of `limit-rate` beside `ipip0` -> ALL THREE LINKS WAIT DOWN!
	initCfg := vppFWWaitConfig(fwWaitConfigSpec{
		externalVPP:   true,
		withLCP:       true,
		allowIPIP:     true,
		withFirewall:  true,
		withLimitRate: true,
		loginBlock:    topo.login,
	})
	daemon, seen, err := v.startFWWaitZe(container, work, initCfg)
	if err != nil {
		return nil, "", err
	}
	defer v.stopVPPProcess(daemon, seen)

	waitingCfg := vppFWWaitConfig(fwWaitConfigSpec{
		externalVPP:   true,
		withLCP:       true,
		withInOut:     true,
		withVLAN100:   true,
		withIPIPOnly:  true,
		withFirewall:  true,
		withLimitRate: true,
		loginBlock:    topo.login,
	})
	// refuse-by-default: guards checkFWWaitExternalVPP -- the returned check fails the scenario
	if err := v.reloadFWWaitZe(container, waitingCfg, daemon, seen); err != nil {
		c := failVPPCheck(fwWaitCheckExternalVPP, tbDetail(label, ": setup commit adding 3 links failed: ", err.Error()), "", seen)
		return &c, pidBefore, nil
	}

	// Confirm the waiting state: ze-hold/deny ACL is bound in VPP, host-veth-fwin
	// and its Linux TAP in0 are both down, and 0 packets crossed.
	aclWait, err := v.query(container, "show acl-plugin acl")
	if err != nil {
		return nil, "", err
	}
	if !denyACLTagPresent(aclWait) {
		c := failVPPCheck(fwWaitCheckExternalVPP, tbDetail(label, ": expected ", fwWaitDenyACLTag, " ACL while tunnel waits"), aclWait, seen)
		return &c, pidBefore, nil
	}
	ifWait, err := v.query(container, "show interface "+fwWaitVPPIn)
	if err != nil {
		return nil, "", err
	}
	tapWait, _ := v.containerText(container, "ip", "-j", "link", "show", "dev", "in0")
	if !strings.Contains(ifWait, "down") {
		c := failVPPCheck(fwWaitCheckExternalVPP,
			tbDetail(label, ": Ethernet link was not down while waiting"), ifWait+"\n"+tapWait, seen)
		return &c, pidBefore, nil
	}
	if strings.Contains(tapWait, `"UP"`) {
		c := failVPPCheck(fwWaitCheckExternalVPP,
			tbDetail(label, ": Linux TAP in0 was UP while waiting"), ifWait+"\n"+tapWait, seen)
		return &c, pidBefore, nil
	}
	waitSnap, err := v.snapshotFWWaitReceiver(container, topo.receiver, fwWaitStatsFile)
	if err != nil {
		return nil, "", err
	}
	if waitSnap.ReceivedDenied != 0 {
		c := failVPPCheck(fwWaitCheckExternalVPP,
			tbDetail(label, ": denied traffic crossed while links waited (denied=", u64Text(waitSnap.ReceivedDenied), ")"), "", seen)
		return &c, pidBefore, nil
	}
	if waitSnap.ReceivedPermitted != 0 {
		c := failVPPCheck(fwWaitCheckExternalVPP,
			tbDetail(label, ": permitted traffic crossed while links waited (permitted=", u64Text(waitSnap.ReceivedPermitted), ")"), "", seen)
		return &c, pidBefore, nil
	}

	// Now apply commit (a) or commit (b).
	nextCfg := vppFWWaitConfig(fwWaitConfigSpec{
		externalVPP:   true,
		withLCP:       true,
		withInOut:     true,
		withVLAN100:   true,
		withIPIPOnly:  true,
		withFirewall:  !removeFirewall,
		withLimitRate: false,
		loginBlock:    topo.login,
	})
	// refuse-by-default: guards checkFWWaitExternalVPP -- the returned check fails the scenario
	if err := v.reloadFWWaitZe(container, nextCfg, daemon, seen); err != nil {
		c := failVPPCheck(fwWaitCheckExternalVPP, tbDetail(label, ": recovery commit failed: ", err.Error()), "", seen)
		return &c, pidBefore, nil
	}

	pidAfter, ok := v.vppPID(container)
	// refuse-by-default: guards checkFWWaitExternalVPP -- the returned check fails the scenario
	if !ok {
		c := failVPPCheck(fwWaitCheckExternalVPP, tbDetail(label, ": external VPP exited across commit"), "", seen)
		return &c, pidBefore, nil
	}
	if pidAfter != pidBefore {
		c := failVPPCheck(fwWaitCheckExternalVPP,
			tbDetail(label, ": external VPP PID changed (", pidBefore, " -> ", pidAfter, ")"), "", seen)
		return &c, pidBefore, nil
	}

	srcs := []string{fwWaitInHostIP, fwWaitVLANHostIP, fwWaitIPIPHostIP}
	snap, ok, err := v.awaitFWWaitTraffic(container, topo.receiver, 30*time.Second,
		func(s fwWaitRecvSnapshot) bool {
			for _, src := range srcs {
				if s.BySource[src].Permitted < 10 {
					return false
				}
				if removeFirewall && s.BySource[src].Denied < 10 {
					return false
				}
			}
			return true
		})
	if err != nil {
		return nil, "", err
	}
	// refuse-by-default: guards checkFWWaitExternalVPP -- the returned check fails the scenario
	if !ok {
		c := failVPPCheck(fwWaitCheckExternalVPP,
			tbDetail(label, ": not all 3 links passed expected traffic after commit (eth=",
				u64Text(snap.BySource[fwWaitInHostIP].Permitted), ", vlan=",
				u64Text(snap.BySource[fwWaitVLANHostIP].Permitted), ", ipip=",
				u64Text(snap.BySource[fwWaitIPIPHostIP].Permitted), ")"), "", seen)
		return &c, pidAfter, nil
	}

	if !removeFirewall {
		if snap.ReceivedDenied != 0 {
			c := failVPPCheck(fwWaitCheckExternalVPP,
				tbDetail(label, ": remaining rules leaked denied=", u64Text(snap.ReceivedDenied)), "", seen)
			return &c, pidAfter, nil
		}
		return nil, pidAfter, nil
	}

	// (b) Remove firewall: assert NO ze-hold/deny ACL remains in VPP.
	aclAfter, err := v.query(container, "show acl-plugin acl")
	if err != nil {
		return nil, "", err
	}
	if denyACLTagPresent(aclAfter) {
		c := failVPPCheck(fwWaitCheckExternalVPP,
			tbDetail(label, ": ", fwWaitDenyACLTag, " ACL remained in VPP after firewall removal"), aclAfter, seen)
		return &c, pidAfter, nil
	}
	return nil, pidAfter, nil
}

// checkFWWaitBGPDualStack proves Row 8 (A-5): committing a new link alongside
// IPv4 and IPv6 BGP sessions on it succeeds while the link is down, and both
// IPv4 and IPv6 BGP sessions reach Established once the link goes up.
func (v *VPP) checkFWWaitBGPDualStack(container, work string, topo *fwWaitTopology) (VPPCheck, error) {
	v.stopAnyVPP(container, work)
	bgpPeer, err := v.startFWWaitBGPDualStackPeer(container)
	if err != nil {
		return VPPCheck{}, err
	}
	defer v.stopVPPProcess(bgpPeer.proc, bgpPeer.seen)

	baseCfg := vppFWWaitConfig(fwWaitConfigSpec{
		startupCLI:   fwWaitPortsCLIPath,
		withLCP:      true,
		withInOut:    true,
		withFirewall: true,
		permitBGP:    true,
		withBGPEmpty: true,
		loginBlock:   topo.login,
	})
	daemon, seen, err := v.startFWWaitZe(container, work, baseCfg)
	if err != nil {
		return VPPCheck{}, err
	}
	defer func() {
		v.stopVPPProcess(daemon, seen)
		v.stopAnyVPP(container, work)
	}()

	dualCfg := vppFWWaitConfig(fwWaitConfigSpec{
		startupCLI:   fwWaitPortsCLIPath,
		withLCP:      true,
		withInOut:    true,
		withIn3:      true,
		withIn3IPv6:  true,
		withFirewall: true,
		permitBGP:    true,
		withDualBGP:  true,
		loginBlock:   topo.login,
	})
	if err := v.reloadFWWaitZe(container, dualCfg, daemon, seen); err != nil {
		return failVPPCheck(fwWaitCheckBGP, tbDetail("A-5 commit adding link + IPv4/IPv6 BGP failed: ", err.Error()), "", seen), nil
	}

	deadline := time.Now().Add(45 * time.Second)
	var lastRaw string
	for time.Now().Before(deadline) {
		raw, qErr := v.fwWaitQueryCLI(container, "show bgp peer | json")
		if qErr == nil {
			lastRaw = raw
			states, pErr := parseBGPNeighborStates(raw)
			if pErr == nil && strings.EqualFold(states["bgp4"], fwWaitBGPEstablished) && strings.EqualFold(states["bgp6"], fwWaitBGPEstablished) {
				return passVPPCheck(fwWaitCheckBGP,
					"A-5 passed: commit succeeded while in3 was down, and both bgp4 (IPv4) and bgp6 (IPv6) reached Established"), nil
			}
		}
		time.Sleep(500 * time.Millisecond)
	}
	return failVPPCheck(fwWaitCheckBGP, "A-5 failed: IPv4 and IPv6 BGP sessions did not both reach Established", lastRaw, seen), nil
}

func (v *VPP) startFWWaitBGPDualStackPeer(container string) (*fwWaitProc, error) {
	argv := v.fwWaitProbeArgv(fwWaitNSIn3,
		"-vpp-fwwait-mode", fwWaitProbeModeBGPDualStack,
		"-vpp-fwwait-bind", fwWaitIn3HostIP,
		"-vpp-fwwait-bind-v6", fwWaitIn3HostIP6,
		"-vpp-fwwait-bgp-port", strconv.Itoa(fwWaitDualBGPPort),
		"-vpp-fwwait-bgp-asn", "65002",
		"-vpp-fwwait-bgp-rid", fwWaitIn3HostIP,
	)
	seen := newCollector(fwWaitBGPReady)
	proc, err := startWatchedExec(v.ctx, v.Docker, interoplab.ContainerExec{
		Container: container,
		Command:   argv,
	}, "fwwait-bgp-dual> ", seen, v.Progress)
	if err != nil {
		return nil, err
	}
	pattern := tbDetail(regexp.QuoteMeta(v.fwWaitProbeBinary()), ".*-vpp-fwwait-mode ", fwWaitProbeModeBGPDualStack)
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
		return nil, errors.New("dual-stack BGP peer did not become ready")
	}
	return &fwWaitProc{proc: proc, seen: seen}, nil
}

// checkFWWaitOSPFRefusal proves Row 9 (AC-20): OSPF on a link does NOT report
// its interface down before a firewall refusal (including while VPP is lost),
// and reports the interface Down after VPP refuses both new and previous tables.
func (v *VPP) checkFWWaitOSPFRefusal(container, work string, topo *fwWaitTopology) (VPPCheck, error) {
	if _, err := v.startExternalVPP(container, work); err != nil {
		return VPPCheck{}, err
	}
	defer v.stopAnyVPP(container, work)

	cfg := vppFWWaitConfig(fwWaitConfigSpec{
		externalVPP:   true,
		withLCP:       true,
		withInOut:     true,
		withFirewall:  true,
		withLimitRate: true,
		withOSPFOnIn0: true,
		loginBlock:    topo.login,
	})
	daemon, seen, err := v.startFWWaitZe(container, work, cfg)
	if err != nil {
		return VPPCheck{}, err
	}
	defer v.stopVPPProcess(daemon, seen)

	// Wait until OSPF reports in0 UP (not Down).
	upDeadline := time.Now().Add(30 * time.Second)
	var beforeState string
	for time.Now().Before(upDeadline) {
		raw, qErr := v.fwWaitQueryCLI(container, "show ospf interface | json")
		if qErr == nil {
			state, found, pErr := parseOSPFInterfaceState(raw)
			if pErr == nil && found && !strings.EqualFold(state, "Down") {
				beforeState = state
				break
			}
		}
		time.Sleep(500 * time.Millisecond)
	}
	if beforeState == "" {
		return failVPPCheck(fwWaitCheckOSPF, "OSPF did not bring in0 up before refusal check", "", seen), nil
	}

	// Stop external VPP and confirm OSPF does NOT report in0 Down before any refusal.
	v.stopAnyVPP(container, work)
	time.Sleep(time.Second)
	rawDuringLoss, err := v.fwWaitQueryCLI(container, "show ospf interface | json")
	if err != nil {
		return failVPPCheck(fwWaitCheckOSPF, tbDetail("query OSPF during VPP loss failed: ", err.Error()), rawDuringLoss, seen), nil
	}
	lossState, found, err := parseOSPFInterfaceState(rawDuringLoss)
	// refuse-by-default: guards appendVPPScenario -- the failed check is the answer, and it stops the run
	if err != nil {
		return failVPPCheck(fwWaitCheckOSPF, tbDetail("decode OSPF state during VPP loss failed: ", err.Error()), rawDuringLoss, seen), nil
	}
	// refuse-by-default: guards appendVPPScenario -- the failed check is the answer, and it stops the run
	if !found {
		return failVPPCheck(fwWaitCheckOSPF, "OSPF interface in0 disappeared during VPP loss before refusal", rawDuringLoss, seen), nil
	}
	if strings.EqualFold(lossState, "Down") {
		return failVPPCheck(fwWaitCheckOSPF,
			tbDetail("AC-20 violation: OSPF reported in0 state=", lossState, " BEFORE firewall refusal"), rawDuringLoss, seen), nil
	}

	// Restart external VPP WITH a loopback interface created before
	// /run/vpp/api.sock is exposed to Ze, so VPP refuses limit-rate on the
	// very first reapply (both new and previous tables carry limit-rate ->
	// terminal refusal).
	if _, err := v.startExternalVPPWithLoopback(container, work); err != nil {
		return VPPCheck{}, err
	}

	downDeadline := time.Now().Add(45 * time.Second)
	var lastRaw string
	for time.Now().Before(downDeadline) {
		raw, qErr := v.fwWaitQueryCLI(container, "show ospf interface | json")
		if qErr == nil {
			lastRaw = raw
			state, okFound, pErr := parseOSPFInterfaceState(raw)
			if pErr == nil && okFound && strings.EqualFold(state, "Down") {
				return passVPPCheck(fwWaitCheckOSPF,
					tbDetail("AC-20 passed: OSPF kept in0 ", beforeState, " across VPP loss (", lossState,
						") and transitioned to Down after firewall refusal")), nil
			}
		}
		time.Sleep(500 * time.Millisecond)
	}
	return failVPPCheck(fwWaitCheckOSPF, "AC-20 failed: OSPF did not report in0 Down after firewall refusal", lastRaw, seen), nil
}

// checkFWWaitPPPoE proves Row 10 (AC-15 & R-7): a single PPPoE subscriber
// sending from PPP-up gets 0 denied and > 0 permitted packets, then 100
// concurrent PPPoE sessions connecting together get 0 denied packets and record
// the longest PPP-up to first-permitted latency.
func (v *VPP) checkFWWaitPPPoE(container, work string, topo *fwWaitTopology) (VPPCheck, error) {
	v.stopAnyVPP(container, work)
	cfg := vppFWWaitConfig(fwWaitConfigSpec{
		startupCLI:   fwWaitPortsCLIPath,
		withLCP:      true,
		withPPPoE:    true,
		withFirewall: true,
		loginBlock:   topo.login,
	})
	daemon, seen, err := v.startFWWaitZe(container, work, cfg)
	if err != nil {
		return VPPCheck{}, err
	}
	defer func() {
		v.stopVPPProcess(daemon, seen)
		v.stopAnyVPP(container, work)
	}()

	// (a) Single PPPoE subscriber (AC-15).
	rep1, snap1, err := v.runFWWaitPPPoEBatch(container, topo, 1, 8*time.Second)
	if err != nil {
		return failVPPCheck(fwWaitCheckPPPoE, tbDetail("AC-15 single PPPoE failed: ", err.Error()), "", seen), nil
	}
	maxMs1, missing1 := computePPPoEMaxWaitMs(rep1, snap1)
	if rep1.Opened != 1 {
		return failVPPCheck(fwWaitCheckPPPoE, tbDetail("AC-15 single PPPoE opened=", strconv.Itoa(rep1.Opened)), "", seen), nil
	}
	if len(missing1) > 0 {
		return failVPPCheck(fwWaitCheckPPPoE, tbDetail("AC-15 single PPPoE missing permitted traffic: ", strings.Join(missing1, ",")), "", seen), nil
	}
	if snap1.ReceivedDenied != 0 {
		return failVPPCheck(fwWaitCheckPPPoE, tbDetail("AC-15 single PPPoE leaked denied=", u64Text(snap1.ReceivedDenied)), "", seen), nil
	}

	// (b) 100 concurrent PPPoE sessions (R-7).
	rep100, snap100, err := v.runFWWaitPPPoEBatch(container, topo, 100, 25*time.Second)
	if err != nil {
		return failVPPCheck(fwWaitCheckPPPoE, tbDetail("R-7 100-session PPPoE failed: ", err.Error()), "", seen), nil
	}
	maxMs100, missing100 := computePPPoEMaxWaitMs(rep100, snap100)
	if rep100.Opened != 100 {
		return failVPPCheck(fwWaitCheckPPPoE, tbDetail("R-7 100-session PPPoE opened=", strconv.Itoa(rep100.Opened)), "", seen), nil
	}
	if len(missing100) > 0 {
		return failVPPCheck(fwWaitCheckPPPoE, tbDetail("R-7 100-session PPPoE missing_permit=", strconv.Itoa(len(missing100))), "", seen), nil
	}
	if snap100.ReceivedDenied != 0 {
		return failVPPCheck(fwWaitCheckPPPoE, tbDetail("R-7 100-session PPPoE leaked denied=", u64Text(snap100.ReceivedDenied)), "", seen), nil
	}

	var tb textbuf.Buffer
	detail := tb.Str("AC-15 & R-7 passed: 1-session denied=0 max_wait_ms=").
		Str(strconv.FormatFloat(maxMs1, 'f', 1, 64)).
		Str("; 100-sessions opened=100 denied=0 max_ppp_up_to_first_permit_ms=").
		Str(strconv.FormatFloat(maxMs100, 'f', 1, 64)).String()
	return passVPPCheck(fwWaitCheckPPPoE, detail, detail), nil
}

func (v *VPP) runFWWaitPPPoEBatch(container string, topo *fwWaitTopology, sessions int, dur time.Duration) (fwWaitPPPoEReport, fwWaitRecvSnapshot, error) {
	if err := v.resetFWWaitReceiver(topo.receiver); err != nil {
		return fwWaitPPPoEReport{}, fwWaitRecvSnapshot{}, err
	}
	argv := v.fwWaitProbeArgv(fwWaitNSPPPoE,
		"-vpp-fwwait-mode", fwWaitProbeModePPPoEClient,
		"-vpp-fwwait-if", fwWaitPeerPPPoE,
		"-vpp-fwwait-dst", fwWaitOutHostIP,
		"-vpp-fwwait-denied-port", strconv.Itoa(fwWaitDeniedPort),
		"-vpp-fwwait-permit-port", strconv.Itoa(fwWaitPermitPort),
		"-vpp-fwwait-sessions", strconv.Itoa(sessions),
		"-vpp-fwwait-duration", dur.String(),
	)
	var stdout, stderr textbuf.Buffer
	_, err := v.Docker.ExecAttached(v.ctx, interoplab.ContainerExec{
		Container: container,
		Command:   argv,
		Stdout:    &stdout,
		Stderr:    &stderr,
		Timeout:   dur + 30*time.Second,
	})
	rawOut := stdout.String()
	if err != nil {
		return fwWaitPPPoEReport{}, fwWaitRecvSnapshot{}, errors.New(tbDetail("pppoe-client failed: ", err.Error(), " ", stderr.String(), " ", rawOut))
	}
	var rep fwWaitPPPoEReport
	found := false
	for line := range strings.Lines(rawOut) {
		trimmed := strings.TrimSpace(line)
		if !strings.HasPrefix(trimmed, fwWaitPPPoEResultPre) {
			continue
		}
		payload := strings.TrimPrefix(trimmed, fwWaitPPPoEResultPre)
		if err := json.Unmarshal([]byte(payload), &rep); err != nil {
			return fwWaitPPPoEReport{}, fwWaitRecvSnapshot{}, err
		}
		found = true
		break
	}
	if !found {
		return fwWaitPPPoEReport{}, fwWaitRecvSnapshot{}, errors.New("pppoe-client output missing FWWAIT-PPPOE-RESULT marker")
	}
	snap, err := v.snapshotFWWaitReceiver(container, topo.receiver, fwWaitStatsFile)
	return rep, snap, err
}
