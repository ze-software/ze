// Design: docs/architecture/testing/interop.md -- a restart of the plugin `ike` beside a VPP that runs on
// Overview: vppevidencememory.go -- the lab, and the checks before this one
// Related: vppevidencememoryreturn.go -- awaitTunnelBack, returnedStateFault and addReturnWire, which this reuses

package testdeployment

import (
	"errors"
	"strings"
	"time"
)

const (
	memoryCheckPluginRestart = "ipsec-plugin-restart"

	ipsecTunnelRestartIKECmd = "request plugin restart ike"
)

// pluginRestarts restarts the plugin `ike` of the gateway while a ping runs through each
// tunnel. VPP forwards on, and with `unmatched bypass` a packet that no rule stops leaves in
// the clear. So the IPsec rules have to stay in VPP until the next engine has its own in.
func (m *memoryTunnels) pluginRestarts() (VPPCheck, error) {
	if err := m.startCapture("plugin-restart"); err != nil {
		return VPPCheck{}, err
	}
	before, err := m.tunnelCounters()
	if err != nil {
		return m.fail(memoryCheckPluginRestart, err.Error(), m.ipsecTunnelTrafficDiagnostics(m.container)), nil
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
	if fault := m.awaitTraffic(before); fault != "" {
		return m.fail(memoryCheckPluginRestart, tbDetail("no traffic before the restart: ", fault), m.ipsecTunnelTrafficDiagnostics(m.container)), nil
	}

	result, err := m.judgePluginRestart()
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

// judgePluginRestart restarts the plugin and judges everything but the cable.
func (m *memoryTunnels) judgePluginRestart() (VPPCheck, error) {
	old := m.ends.established
	began := time.Now()
	if answer, err := m.queryIPsecTunnelCLI(m.container, m.ends.host, m.ends.port, ipsecTunnelRestartIKECmd); err != nil {
		if stopped := m.ctx.Err(); stopped != nil {
			return VPPCheck{}, stopped
		}
		return m.fail(memoryCheckPluginRestart, tbDetail("ze does not restart the plugin: ", err.Error()), answer), nil
	}
	fault, evidence := m.awaitTunnelBack(old)
	if err := m.ctx.Err(); err != nil {
		return VPPCheck{}, err
	}
	if fault != "" {
		return m.fail(memoryCheckPluginRestart, fault, evidence), nil
	}
	back := time.Since(began).Round(time.Second)
	result, err := m.burst(memoryCheckPluginRestart, tbDetail("the plugin `ike` was restarted under traffic. VPP is the same process, ",
		"the IPsec tunnel was up ", back.String(), " after the command with SAs of its own, and no packet of a protected network was in the clear"))
	if err != nil {
		return VPPCheck{}, err
	}
	if result.Verdict != VPPProofPass {
		return result, nil
	}
	if fault, evidence = m.returnedStateFault(); fault != "" {
		return m.fail(memoryCheckPluginRestart, fault, evidence), nil
	}
	return result, nil
}
