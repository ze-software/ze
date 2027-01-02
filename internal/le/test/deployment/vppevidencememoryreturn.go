// Design: docs/architecture/testing/interop.md -- a new ze beside the VPP of the one that was killed
// Overview: vppevidencememory.go -- the lab, and the checks before these
// Detail: vppevidencememoryreturnjudge.go -- what each answer has to say
//
// VPP runs on when ze is killed, and keeps the IPsec rules and the SAs of that ze. These
// checks start the next ze beside it. One more asks whether VPP tries each IPsec rule at
// all, because a rule that VPP passes over protects nothing.
package testdeployment

import (
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	memoryCheckComesBack        = "ipsec-after-ze-killed"
	memoryCheckComesBackEntries = "ipsec-after-ze-killed-beside-entries"
	memoryCheckEachEntry        = "vpp-tries-each-ipsec-entry"

	// memoryTunnelBackWait bounds the time from a ze that is ready to its tunnel. Ze tries
	// a refused step again every 10 seconds, and this leaves room for several tries.
	memoryTunnelBackWait = 60 * time.Second

	// The pings run from before the new ze starts until its tunnel was judged, and then the
	// check stops them. Their number only has to outlast every wait of the check.
	memoryReturnPing = 6000

	ipsecTunnelShowDoctorCmd = "show doctor | json"
)

// memoryEntryProtocols are TCP, UDP, GRE and SCTP. The lab sends none of them between the
// two protected networks.
var memoryEntryProtocols = []int{6, 17, 47, 132}

// memoryOperatorEntries renders one outbound bypass for each of memoryEntryProtocols, with
// the addresses of the tunnel and a rank ahead of it.
//
// Ze puts three entries of its own first, so these have the places 3 to 6 and the tunnel
// entry has 7. The entry at 4 begins the second group of four, and the tunnel entry ends
// it. The final entry is in the next group, where VPP finds it, so a tunnel entry that VPP
// passed over shows as cleartext. sharedGroupPosition checks the places in VPP.
func memoryOperatorEntries() string {
	var tb textbuf.Buffer
	for i, protocol := range memoryEntryProtocols {
		tb.Str("        policy ahead-").Int(int64(protocol)).
			Str(" {\n            action bypass;\n            direction out;\n            order ").Int(int64(1000 + i)).
			Str(";\n            protocol ").Int(int64(protocol)).
			Str(";\n            local { prefix ").Str(ipsecTunnelLanSubnet).
			Str("; }\n            remote { prefix ").Str(ipsecTunnelPeerSubnet).Str("; }\n        }\n")
	}
	return tb.String()
}

func (m *memoryTunnels) gatewayConfigBesideEntries(login string) string {
	return m.gatewayConfigWith(memoryOperatorEntries(), login)
}

// commitGateway commits the configuration of the running gateway with entries, which may
// be empty.
func (m *memoryTunnels) commitGateway(entries string) error {
	return m.commitVPN(vppIPsecTunnelGWVPNWith(entries + vppIPsecTunnelGWPeer()))
}

// commitVPN commits that configuration with the block `vpn`. An empty one deletes `vpn ipsec`.
func (m *memoryTunnels) commitVPN(vpn string) error {
	login, err := m.vppShowLogin(m.container)
	if err != nil {
		return err
	}
	return m.reloadAndAwait(m.container, ipsecTunnelGWConfigFile, m.gatewayConfigBesideVPN(vpn, login), m.ends.gw, m.ends.gwSeen)
}

// triesEachEntry asks whether VPP tries the tunnel entry when an operator entry for
// another protocol stands before it with the same addresses. The Facts of
// docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md say that the IPv4 outbound lookup
// reads four entries at a time and passes over the second of such a pair. With
// `unmatched bypass` the packet then leaves in the clear.
func (m *memoryTunnels) triesEachEntry() (VPPCheck, error) {
	if err := m.commitGateway(memoryOperatorEntries()); err != nil {
		return VPPCheck{}, err
	}
	check, err := m.judgeEachEntry()
	if err != nil {
		return VPPCheck{}, err
	}
	// The next checks run on the configuration without these entries.
	return check, m.commitGateway("")
}

func (m *memoryTunnels) judgeEachEntry() (VPPCheck, error) {
	all, err := m.query(m.container, ipsecTunnelShowIPsecAllCmd)
	if err != nil {
		return VPPCheck{}, err
	}
	position, err := sharedGroupPosition(outboundSPDEntries(all))
	if err != nil {
		return VPPCheck{}, errors.New(tbDetail("the lab: ", err.Error(), ", so this VPP was not asked whether it tries each entry:\n", all))
	}
	if err := m.startCapture("each-entry"); err != nil {
		return VPPCheck{}, err
	}
	text, _ := m.containerText(m.container, memoryPings[0].argv(memoryBurst, "0.2")...)
	wire, err := m.capture.read()
	if err != nil {
		return VPPCheck{}, err
	}
	received, err := parsePingReceivedCount(text)
	if err != nil {
		return VPPCheck{}, errors.New(tbDetail("the lab: ", err.Error(), ": ", text))
	}
	if fault := skippedEntryFault(&wire, received); fault != "" {
		return m.fail(memoryCheckEachEntry, fault, tbDetail(all, "\n", text, "\n", wire.evidence())), nil
	}
	return passVPPCheck(memoryCheckEachEntry, tbDetail("VPP encrypted each packet by the tunnel entry at place ", strconv.Itoa(position),
		" of its outbound list, which is in one group of four with an earlier entry of the same addresses and another protocol"),
		tailLines(wire.evidence())...), nil
}

// zeComesBack starts a new ze, on the same configuration, beside the VPP of the ze that
// forwardsWithoutZe killed.
func (m *memoryTunnels) zeComesBack() (VPPCheck, error) {
	return m.comeBack(memoryCheckComesBack, "ze-back", m.gatewayConfig)
}

// zeComesBackBesideEntries does it once more, with operator entries for other protocols
// ahead of the tunnel. The kill is part of this check.
func (m *memoryTunnels) zeComesBackBesideEntries() (VPPCheck, error) {
	if err := m.commitGateway(memoryOperatorEntries()); err != nil {
		return VPPCheck{}, err
	}
	return m.comeBack(memoryCheckComesBackEntries, "ze-back-beside-entries", m.gatewayConfigBesideEntries)
}

// comeBack captures the cable and pings through both tunnels, kills the gateway when it
// still runs, starts a new one and judges it. Cleartext on the cable is named first,
// whatever else failed, because the operator cannot see it.
func (m *memoryTunnels) comeBack(check, phase string, config func(login string) string) (VPPCheck, error) {
	if err := m.startCapture(phase); err != nil {
		return VPPCheck{}, err
	}
	pings := make([]*watchedCommand, 0, 2)
	for _, one := range []memoryPing{memoryPings[0], memoryPings[2]} {
		ping, err := m.watch("ping> ", pingLateLine, one.argv(memoryReturnPing, memoryLongPingGap, "-O"))
		if err != nil {
			return VPPCheck{}, err
		}
		defer ping.stop() //nolint:gocritic // deferInLoop: two pings, which end with the check
		pings = append(pings, ping)
	}
	if m.ends.gw != nil {
		before, err := m.tunnelCounters()
		if err != nil {
			return m.fail(check, err.Error(), m.ipsecTunnelTrafficDiagnostics(m.container)), nil
		}
		if fault := m.awaitTraffic(before); fault != "" {
			return m.fail(check, tbDetail("no traffic before the kill: ", fault), m.ipsecTunnelTrafficDiagnostics(m.container)), nil
		}
		if err := m.killZe(); err != nil {
			return VPPCheck{}, err
		}
	}

	result, err := m.judgeReturn(check, config)
	if err != nil {
		return VPPCheck{}, err
	}
	for _, ping := range pings {
		if ping.proc.exited() {
			return VPPCheck{}, errors.New(tbDetail("the lab: a ping ended before the check did, so the cable proves nothing:\n",
				strings.Join(ping.seen.tailLines(), "\n")))
		}
	}
	wire, err := m.capture.read()
	if err != nil {
		return VPPCheck{}, err
	}
	return m.addReturnWire(&result, &wire), nil
}

// addReturnWire judges what the cable carried, and adds it to result.
func (m *memoryTunnels) addReturnWire(result *VPPCheck, wire *wireTraffic) VPPCheck {
	passed := result.Verdict == VPPProofPass
	fault := returnWireFault(wire, passed)
	if fault == "" {
		answer := *result
		answer.Evidence = append(answer.Evidence, tailLines(wire.evidence())...)
		return answer
	}
	if !passed {
		fault = tbDetail(fault, ". Also: ", result.Detail)
	}
	return m.fail(result.Check, fault, tbDetail(strings.Join(result.Evidence, "\n"), "\n", wire.evidence()))
}

// judgeReturn starts the new ze and judges everything but the cable.
func (m *memoryTunnels) judgeReturn(check string, config func(login string) string) (VPPCheck, error) {
	old := m.ends.established
	began := time.Now()
	if err := m.startIPsecTunnelGateway(m.container, m.work, m.ends, config); err != nil {
		if stopped := m.ctx.Err(); stopped != nil {
			return VPPCheck{}, stopped
		}
		return m.fail(check, tbDetail("the new ze does not get ready beside the VPP of the ze that was killed: ", err.Error()), m.vppLogTail()), nil
	}
	fault, evidence := m.awaitTunnelBack(old)
	if err := m.ctx.Err(); err != nil {
		return VPPCheck{}, err
	}
	if fault != "" {
		return m.fail(check, fault, evidence), nil
	}
	back := time.Since(began).Round(time.Second)

	// VPP gives the WireGuard interface another name when ze makes it again.
	if err := m.findWireGuard(); err != nil {
		return m.fail(check, err.Error(), m.ipsecTunnelTrafficDiagnostics(m.container)), nil
	}
	for _, one := range memoryPings {
		if err := m.awaitCommand(one.name, one.argv(1, "1")...); err != nil {
			return m.fail(check, tbDetail("no echo after ze came back: ", err.Error()), m.ipsecTunnelTrafficDiagnostics(m.container)), nil
		}
	}
	result, err := m.burst(check, tbDetail("a new ze started beside the VPP of the ze that was killed. VPP is the same process and holds one SPD, ",
		"the IPsec tunnel was up ", back.String(), " after the start of ze with SAs of its own, both tunnels carry echoes both ways, ",
		"and no packet of a protected network was in the clear"))
	if err != nil {
		return VPPCheck{}, err
	}
	if result.Verdict != VPPProofPass {
		return result, nil
	}
	if fault, evidence = m.returnedStateFault(); fault != "" {
		return m.fail(check, fault, evidence), nil
	}
	return result, nil
}

// awaitTunnelBack waits for a tunnel with other SAs than those of old, and keeps it in
// m.ends. A conflict or another process of VPP ends the wait at once, because ze must
// reach neither on the way.
func (m *memoryTunnels) awaitTunnelBack(old ipsecTunnelShowSA) (fault, evidence string) {
	deadline := time.Now().Add(memoryTunnelBackWait)
	for {
		if replaced := m.vppProcessFault(); replaced != "" {
			return replaced, m.vppLogTail()
		}
		// The text is judged even beside an error, because a finding can set the exit code.
		doctor, _ := m.queryIPsecTunnelCLI(m.container, m.ends.host, m.ends.port, ipsecTunnelShowDoctorCmd)
		if conflict := spdConflictFault(doctor); conflict != "" {
			held, _ := m.vppctl(m.container, ipsecTunnelShowIPsecAllCmd)
			return conflict, tbDetail(doctor, "\nshow ipsec all:\n", held)
		}
		raw, err := m.queryIPsecTunnelCLI(m.container, m.ends.host, m.ends.port, ipsecTunnelShowCmd)
		var waiting string
		if err != nil {
			waiting = err.Error()
		} else {
			var now ipsecTunnelShowSA
			if now, waiting = tunnelBackFault(old, []byte(raw)); waiting == "" {
				m.ends.established = now
				return "", ""
			}
		}
		if !time.Now().Before(deadline) {
			return tbDetail("the IPsec tunnel did not come back within ", memoryTunnelBackWait.String(), " of a new ze that is ready: ", waiting),
				tbDetail(raw, "\n", doctor, "\nthe end of the log of the peer:\n", strings.Join(m.ends.peerSeen.tailLines(), "\n"))
		}
		time.Sleep(vppQueryPoll)
	}
}

// returnedStateFault judges what ze and VPP hold once the tunnel is back.
func (m *memoryTunnels) returnedStateFault() (fault, evidence string) {
	if replaced := m.vppProcessFault(); replaced != "" {
		return replaced, m.vppLogTail()
	}
	doctor, _ := m.queryIPsecTunnelCLI(m.container, m.ends.host, m.ends.port, ipsecTunnelShowDoctorCmd)
	if conflict := noSPDConflictFault(doctor); conflict != "" {
		return conflict, doctor
	}
	all, err := m.query(m.container, ipsecTunnelShowIPsecAllCmd)
	if err != nil {
		return err.Error(), ""
	}
	if rules := oneSPDFault(all); rules != "" {
		return rules, all
	}
	summary, err := m.query(m.container, vppShowIPsecSACmd)
	if err != nil {
		return err.Error(), ""
	}
	return tunnelSAsOnlyFault(summary, &m.ends.established), summary
}
