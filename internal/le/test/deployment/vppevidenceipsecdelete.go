// Design: docs/architecture/testing/interop.md -- a commit that deletes `vpn ipsec` beside a VPP that runs on
// Overview: vppevidencememory.go -- the lab, and the checks before this one
// Related: vppevidencememoryreturn.go -- commitVPN, which commits the configuration without the block
// Related: vppevidenceipsec_teardown.go -- judgeIPsecTunnelEnd, which asks VPP what is left
// Related: vppevidenceguestjudge.go -- controlPacket, which knows the ping outside the tunnel

package testdeployment

import (
	"errors"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	memoryCheckIPsecDeleted = "ipsec-deleted-under-traffic"

	// memoryDeleteLostMax bounds the control packets without an answer. One leaves every 0.1 s,
	// so a VPP that forwards nothing for more than a second loses more than these.
	memoryDeleteLostMax = 10
)

// deletedTunnelWire is what the cable carried, with the control ping apart from the packets of
// the protected networks.
type deletedTunnelWire struct {
	traffic               wireTraffic
	controlOut, controlIn int
}

// parseDeletedTunnelWire reads the output of wireCapture.packets.
func parseDeletedTunnelWire(packets string) deletedTunnelWire {
	var wire deletedTunnelWire
	for line := range strings.Lines(packets) {
		line = strings.TrimSpace(line)
		out, in := controlPacket(line)
		if out {
			wire.controlOut++
			continue
		}
		if in {
			wire.controlIn++
			continue
		}
		wire.traffic.add(line)
	}
	return wire
}

func (w *deletedTunnelWire) evidence() string {
	return tbDetail("control: ", strconv.Itoa(w.controlOut), " from VPP, ", strconv.Itoa(w.controlIn), " to VPP\n", w.traffic.evidence())
}

// deletedTunnelFault judges the cable once VPP holds no IPsec rule any more. VPP then judges no
// packet, so what the tunnel carried before leaves in the clear, and everything else goes on.
func deletedTunnelFault(wire *deletedTunnelWire) string {
	var tb textbuf.Buffer
	if min(wire.controlOut, wire.controlIn) < memoryBurst {
		return tb.Str("after `vpn ipsec` was deleted the cable carried ").Int(int64(wire.controlOut)).
			Str(" packets outside the tunnel from VPP and ").Int(int64(wire.controlIn)).Str(" to VPP, want at least ").
			Int(memoryBurst).Str(" each way").String()
	}
	if wire.traffic.ESPOut > 0 {
		return tb.Str("VPP sent ").Int(int64(wire.traffic.ESPOut)).Str(" ESP packets after `vpn ipsec` was deleted").String()
	}
	if wire.traffic.ClearOut < memoryBurst {
		return tb.Str("VPP sent ").Int(int64(wire.traffic.ClearOut)).
			Str(" packets of the deleted tunnel, want at least ").Int(memoryBurst).
			Str(" in the clear: without IPsec nothing may drop them").String()
	}
	if min(wire.traffic.WireGuardOut, wire.traffic.WireGuardIn) < memoryBurst {
		return tb.Str("the cable carried ").Int(int64(wire.traffic.WireGuardOut)).Str(" WireGuard packets from VPP and ").
			Int(int64(wire.traffic.WireGuardIn)).Str(" to VPP, want at least ").Int(memoryBurst).Str(" each way").String()
	}
	return ""
}

// controlPingFault judges the ping outside the tunnel that ran across the commit. It counts both
// directions, which the cable cannot: a packet from the peer shows there also when VPP drops it.
func controlPingFault(output string) string {
	sent, received, err := parsePingCounts(output)
	if err != nil {
		return tbDetail("the ping outside the tunnel: ", err.Error())
	}
	var tb textbuf.Buffer
	if sent != memoryLongPing {
		return tb.Str("the ping outside the tunnel sent ").Int(int64(sent)).Str(" packets, want ").Int(memoryLongPing).String()
	}
	if lost := sent - received; lost > memoryDeleteLostMax {
		return tb.Str("a commit that deletes `vpn ipsec` stops traffic outside the tunnel: ").Int(int64(lost)).Str(" of ").
			Int(int64(sent)).Str(" packets got no answer, one every ").Str(memoryLongPingGap).Str(" s, want at most ").
			Int(memoryDeleteLostMax).String()
	}
	return ""
}

// deletesIPsec commits a configuration without `vpn ipsec` while ze runs on, with a ping through
// each tunnel and one outside them. VPP has to forward what is outside the tunnel all the time.
func (m *memoryTunnels) deletesIPsec() (VPPCheck, error) {
	if err := m.startCapture("ipsec-delete"); err != nil {
		return VPPCheck{}, err
	}
	before, err := m.tunnelCounters()
	if err != nil {
		return m.fail(memoryCheckIPsecDeleted, err.Error(), m.ipsecTunnelTrafficDiagnostics(m.container)), nil
	}
	for _, one := range []memoryPing{memoryPings[0], memoryPings[2]} {
		ping, err := m.watch("ping> ", pingLateLine, one.argv(memoryReturnPing, memoryLongPingGap, "-O"))
		if err != nil {
			return VPPCheck{}, err
		}
		defer ping.stop() //nolint:gocritic // deferInLoop: two pings, which end with the check
	}
	control, err := m.watch("control> ", pingLateLine, memoryControlPing.argv(memoryLongPing, memoryLongPingGap, "-O"))
	if err != nil {
		return VPPCheck{}, err
	}
	defer control.stop()
	if fault := m.awaitTraffic(before); fault != "" {
		return m.fail(memoryCheckIPsecDeleted, tbDetail("no traffic before the commit: ", fault), m.ipsecTunnelTrafficDiagnostics(m.container)), nil
	}

	result, during, err := m.judgeIPsecDeleted()
	if err != nil {
		return VPPCheck{}, err
	}
	// It has to run across the whole commit, or it says nothing about a part of it.
	if control.proc.exited() {
		return VPPCheck{}, errors.New(tbDetail("the lab is too slow for this check: the ping outside the tunnel ended before the rules were judged:\n",
			strings.Join(control.seen.tailLines(), "\n")))
	}
	if !control.proc.awaitExit(memoryLongPingWait) {
		return VPPCheck{}, errors.New(tbDetail("the lab: the ping outside the tunnel did not end within ", memoryLongPingWait.String(), ":\n",
			strings.Join(control.seen.tailLines(), "\n")))
	}
	control.seen.wait()
	fault := controlPingFault(strings.Join(control.seen.tailLines(), "\n"))
	if fault == "" {
		return result, nil
	}
	// Traffic that stops is named first, because it reaches everybody behind the router.
	if result.Verdict != VPPProofPass {
		fault = tbDetail(fault, ". Also: ", result.Detail)
	}
	return m.fail(memoryCheckIPsecDeleted, fault, tbDetail(strings.Join(result.Evidence, "\n"),
		"\nthe first packets with a late answer or none:\n", strings.Join(control.seen.carrying(pingLateLine), "\n"),
		"\nthe cable during the commit:\n", during)), nil
}

// judgeIPsecDeleted commits and judges what VPP holds and what it then sends. during is what the
// cable carried from before the commit until VPP held no rule.
func (m *memoryTunnels) judgeIPsecDeleted() (result VPPCheck, during string, err error) {
	if err := m.commitVPN(""); err != nil {
		return VPPCheck{}, "", err
	}
	result = m.judgeIPsecTunnelEnd(m.container, vppProcess{pid: m.record.PID, startTime: m.startTime}, m.ends, memoryCheckIPsecDeleted,
		tbDetail("a commit deleted `vpn ipsec` under traffic. VPP is the same process and holds no SPD and no SA, the ping outside the tunnel lost at most ",
			strconv.Itoa(memoryDeleteLostMax), " of ", strconv.Itoa(memoryLongPing), " packets, and what the tunnel carried leaves in the clear"),
		func(saOutput, allOutput string) (fault, evidence string) {
			return vppIPsecCleanFault(saOutput, allOutput, ipsecTunnelWanVPPIf),
				tbDetail("show ipsec sa:\n", saOutput, "\nshow ipsec all:\n", allOutput)
		})
	packets, err := m.capture.packets()
	if err != nil {
		return VPPCheck{}, "", err
	}
	commit := parseDeletedTunnelWire(packets)
	during = commit.evidence()
	if result.Verdict != VPPProofPass {
		return result, during, nil
	}

	if err := m.startCapture("ipsec-deleted"); err != nil {
		return VPPCheck{}, "", err
	}
	// The long pings go on beside this one, which gives them the time for their packets.
	text, _ := m.containerText(m.container, memoryControlPing.argv(memoryBurst, "0.5")...)
	if packets, err = m.capture.packets(); err != nil {
		return VPPCheck{}, "", err
	}
	wire := parseDeletedTunnelWire(packets)
	if fault := deletedTunnelFault(&wire); fault != "" {
		return m.fail(memoryCheckIPsecDeleted, fault, tbDetail(text, "\n", wire.evidence())), during, nil
	}
	result.Evidence = append(result.Evidence, tailLines(wire.evidence())...)
	return result, during, nil
}
