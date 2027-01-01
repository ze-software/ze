// Design: docs/architecture/testing/interop.md -- what VPP holds as an IPsec tunnel ends
// Overview: vppevidenceipsec_tunnel.go -- the tunnel whose end these checks judge
// Related: vppevidenceipsec_policy.go -- which policies stay when the peer is deleted
// Related: vppevidencememoryjudge.go -- parseStartRecordIdentity and processStartTime
//
// A ze that stops without systemd ends its VPP too, so nothing can be read from VPP
// afterwards. What ze removes is therefore judged at two commits that leave VPP
// running: the first deletes the peer, and the second deletes `vpn ipsec`.
package testdeployment

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

const (
	ipsecTunnelCheckPeerGone = "peer-removed-clean"
	ipsecTunnelCheckTeardown = "teardown-clean"
	ipsecTunnelCheckEnd      = "vpp-ends-with-ze"

	// vppProcessGone is the answer for a process whose /proc folder is gone.
	vppProcessGone = "gone"
)

// vppProcess names one process of VPP. Linux can use a PID again, and the start time
// then differs.
type vppProcess struct {
	pid       int
	startTime string
}

// startedVPP reads which process start-record names. It MUST still run.
func (v *VPP) startedVPP(container string) (vppProcess, error) {
	text, ok := v.containerText(container, catProgram, vppManagedStartRecord)
	if !ok {
		return vppProcess{}, errors.New(tbDetail("read start-record: ", strings.TrimSpace(text)))
	}
	record, err := parseStartRecordIdentity(text)
	if err != nil {
		return vppProcess{}, err
	}
	stat, ok := v.containerText(container, catProgram, "/proc/"+strconv.Itoa(record.PID)+"/stat")
	if !ok {
		return vppProcess{}, errors.New(tbDetail("the VPP of start-record does not run: ", strings.TrimSpace(stat)))
	}
	startTime, err := processStartTime(stat)
	if err != nil {
		return vppProcess{}, err
	}
	return vppProcess{pid: record.PID, startTime: startTime}, nil
}

// sameVPPFault judges that now is the VPP of before. A new VPP holds nothing of IPsec,
// so without this a restart would pass for a clean removal.
func sameVPPFault(before, now vppProcess) string {
	if now != before {
		return tbDetail("the commit replaced VPP: process ", strconv.Itoa(before.pid), " before, and ", strconv.Itoa(now.pid), " after")
	}
	return ""
}

// proveIPsecTunnelEnd runs the checks of a tunnel that ends. It stops at the first one
// that fails. The gateway MUST run with an established tunnel.
func (v *VPP) proveIPsecTunnelEnd(container string, ends *ipsecTunnelEnds) ([]VPPCheck, error) {
	before, err := v.startedVPP(container)
	if err != nil {
		return nil, err
	}

	if err := v.reloadIPsecTunnelGateway(container, ends, vppIPsecTunnelGWVPNWith("")); err != nil {
		return nil, err
	}
	peerGone := v.judgeIPsecTunnelEnd(container, before, ends, ipsecTunnelCheckPeerGone,
		"the commit that deletes the peer removed both SAs, their PROTECT entries and the ESP bypass, and kept the IKE bypass and the final entries",
		func(saOutput, _ string) (fault, evidence string) {
			if strings.TrimSpace(saOutput) != "" {
				return "VPP still holds an SA of the deleted peer", saOutput
			}
			raw, err := v.queryIPsecTunnelCLI(container, ends.host, ends.port, ipsecTunnelShowDataplanePolicyCmd)
			if err != nil {
				return err.Error(), raw
			}
			if err := ipsecTunnelPeerGoneFault([]byte(raw), ipsecTunnelWanVPPIf, ends.wanIndex); err != nil {
				return err.Error(), raw
			}
			return "", ""
		})
	if peerGone.Verdict != VPPProofPass {
		return []VPPCheck{peerGone}, nil
	}

	if err := v.reloadIPsecTunnelGateway(container, ends, ""); err != nil {
		return nil, err
	}
	clean := v.judgeIPsecTunnelEnd(container, before, ends, ipsecTunnelCheckTeardown,
		tbDetail("the commit that deletes `vpn ipsec` removed the SPD with every entry and its binding to ", ipsecTunnelWanVPPIf, ", and VPP is the same process"),
		func(saOutput, allOutput string) (fault, evidence string) {
			return vppIPsecCleanFault(saOutput, allOutput, ipsecTunnelWanVPPIf),
				tbDetail("show ipsec sa:\n", saOutput, "\nshow ipsec all:\n", allOutput)
		})
	if clean.Verdict != VPPProofPass {
		return []VPPCheck{peerGone, clean}, nil
	}

	v.stopVPPProcess(ends.gw, ends.gwSeen)
	ends.gw = nil
	if err := v.checkDaemonsStopped(); err != nil {
		return nil, err
	}
	return []VPPCheck{peerGone, clean, v.verifyVPPEnded(container, before, ends)}, nil
}

// reloadIPsecTunnelGateway commits the configuration of the gateway with another vpn
// block. An empty one deletes `vpn ipsec`.
func (v *VPP) reloadIPsecTunnelGateway(container string, ends *ipsecTunnelEnds, vpn string) error {
	login, err := v.vppShowLogin(container)
	if err != nil {
		return err
	}
	return v.reloadAndAwait(container, ipsecTunnelGWConfigFile, vppIPsecTunnelGWConfigWith(vpn, login), ends.gw, ends.gwSeen)
}

// judgeIPsecTunnelEnd asks VPP until judge finds no fault or ipsecTunnelStateWait ends.
// judge gets the answers to `show ipsec sa` and `show ipsec all`.
func (v *VPP) judgeIPsecTunnelEnd(
	container string, before vppProcess, ends *ipsecTunnelEnds, check, detail string,
	judge func(saOutput, allOutput string) (fault, evidence string),
) VPPCheck {
	deadline := time.Now().Add(ipsecTunnelStateWait)
	for {
		fault, evidence := v.readIPsecTunnelEnd(container, judge)
		now, err := v.startedVPP(container)
		if err != nil {
			return failVPPCheck(check, err.Error(), v.managedVPPLogTail(container), ends.gwSeen)
		}
		if replaced := sameVPPFault(before, now); replaced != "" {
			return failVPPCheck(check, replaced, v.managedVPPLogTail(container), ends.gwSeen)
		}
		if fault == "" {
			return passVPPCheck(check, detail)
		}
		if !time.Now().Before(deadline) {
			return failVPPCheck(check, fault, evidence, ends.gwSeen)
		}
		time.Sleep(vppQueryPoll)
	}
}

func (v *VPP) readIPsecTunnelEnd(container string, judge func(saOutput, allOutput string) (fault, evidence string)) (fault, evidence string) {
	saOutput, err := v.query(container, vppShowIPsecSACmd)
	if err != nil {
		return err.Error(), ""
	}
	allOutput, err := v.query(container, ipsecTunnelShowIPsecAllCmd)
	if err != nil {
		return err.Error(), ""
	}
	return judge(saOutput, allOutput)
}

// verifyVPPEnded judges that the VPP of before is gone once ze stopped.
func (v *VPP) verifyVPPEnded(container string, before vppProcess, ends *ipsecTunnelEnds) VPPCheck {
	stat, _ := v.containerText(container, "sh", "-c",
		`cat "$1" 2>/dev/null || { test ! -e "$1" && echo `+vppProcessGone+`; }`, "sh", "/proc/"+strconv.Itoa(before.pid)+"/stat")
	if fault := vppEndedFault(stat, before); fault != "" {
		return failVPPCheck(ipsecTunnelCheckEnd, fault, stat, ends.gwSeen)
	}
	return passVPPCheck(ipsecTunnelCheckEnd, "the VPP that ze started ended with ze, so no state of IPsec is left")
}

// vppEndedFault judges what /proc says about the process of before. Only an answer that
// shows its end passes: an empty one does not.
func vppEndedFault(stat string, before vppProcess) string {
	if strings.TrimSpace(stat) == vppProcessGone {
		return ""
	}
	startTime, err := processStartTime(stat)
	if errors.Is(err, errProcessEnded) {
		return ""
	}
	if err != nil {
		return fmt.Errorf("cannot tell whether VPP ended: %w", err).Error()
	}
	if startTime != before.startTime {
		return ""
	}
	return tbDetail("VPP still runs as process ", strconv.Itoa(before.pid), " after ze stopped")
}
