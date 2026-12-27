// Design: docs/architecture/testing/interop.md -- live VPP v26.06 VRF isolation, rebind, pipe cross-connect, underlay separation, and LCP VRF mirroring proof
// Overview: vppifacebgp.go -- the table that names this proof
// Related: vppifacebgpcheck.go -- the states these steps wait for
// Related: docs/research/vpp-deployment-reference.md -- VPP ip_table_add_del, sw_interface_set_table, pipe, and underlay separation

package testdeployment

import (
	"errors"
	"net"
	"strings"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/le/interoplab"
)

const (
	vrfRedName        = "red"
	vrfBlueName       = "blue"
	vrfRedTable       = uint32(1001)
	vrfBlueTable      = uint32(1002)
	vrfUnderlayTable  = uint32(7)
	vrfPriorityNet    = "198.18.91.0/24"
	vrfPipeName       = "xc0"
	vrfPipePortA      = "xc-a"
	vrfPipePortB      = "xc-b"
	vrfPipeIPv4A      = "10.254.0.1/30"
	vrfPipeIPv4B      = "10.254.0.2/30"
	vrfPipeNextHopA   = "10.254.0.1"
	vrfPipeNextHopB   = "10.254.0.2"
	vrfSSHMainPort    = "2224"
	vrfSSHOOBBluePort = "2223"
	fibSourceVPP      = "ze-fib-vpp"
	vrfRebindErrCode  = "-114"
	vrfRebindErrName  = "ADDRESS_FOUND_FOR_INTERFACE"
)

func vrfSSHConfig(oobIP, oobPort, oobInstance string) string {
	var tb textbuf.Buffer
	tb.Str("environment {\n    ssh {\n        enabled true;\n        server main {\n            ip 127.0.0.1;\n            port ").
		Str(vrfSSHMainPort).Str(";\n        }\n")
	if oobInstance != "" {
		tb.Str("        server oob {\n            ip ").Str(oobIP).Str(";\n            port ").Str(oobPort).
			Str(";\n            network-instance ").Str(oobInstance).Str(";\n        }\n")
	}
	tb.Str("    }\n}\n")
	return tb.String()
}

func vrfNetworkInstanceBlock(name string, table uint32, interfaces []string, staticRoutes string) string {
	var tb textbuf.Buffer
	tb.Str("    instance ").Str(name).Str(" {\n        table ").Uint(uint64(table)).Str(";\n        interface [ ").
		Str(strings.Join(interfaces, " ")).Str(" ];\n")
	if staticRoutes != "" {
		tb.Str("        static {\n").Str(staticRoutes).Str("        }\n")
	}
	tb.Str("    }\n")
	return tb.String()
}

func vrfStaticRouteLine(prefix, nextHop string) string {
	var tb textbuf.Buffer
	return tb.Str("            route ").Str(prefix).Str(" { next { hop ").Str(nextHop).Str(" { } } }\n").String()
}

func vrfSplitPortsConfig(oob bool) string {
	sshBlock := vrfSSHConfig("", "", "")
	if oob {
		sshBlock = vrfSSHConfig(bgpSide4, vrfSSHOOBBluePort, vrfBlueName)
	}
	ifaces := bgpInterfaces(
		bgpEthernet(bgpPort, bgpPortVPP, bgpPortUnit),
		bgpEthernet(bgpSide, bgpSideVPP, bgpUnit("", bgpSide4+"/24", bgpSide6+"/64")),
	)
	redStatic := vrfStaticRouteLine(vrfPriorityNet, bgpNeighbor4)
	nets := joined(
		"network {\n",
		vrfNetworkInstanceBlock(vrfRedName, vrfRedTable, []string{bgpPort}, redStatic),
		vrfNetworkInstanceBlock(vrfBlueName, vrfBlueTable, []string{bgpSide}, ""),
		"}\n",
	)
	return joined(bgpVPPBlockWith("", "kernel { }\n    vpp { }"), sshBlock, ifaces, nets)
}

func vrfRebindBothRedConfig() string {
	ifaces := bgpInterfaces(
		bgpEthernet(bgpPort, bgpPortVPP, bgpPortUnit),
		bgpEthernet(bgpSide, bgpSideVPP, bgpUnit("", bgpSide4+"/24", bgpSide6+"/64")),
	)
	nets := joined(
		"network {\n",
		vrfNetworkInstanceBlock(vrfRedName, vrfRedTable, []string{bgpPort, bgpSide}, ""),
		vrfNetworkInstanceBlock(vrfBlueName, vrfBlueTable, nil, ""),
		"}\n",
	)
	return joined(bgpVPPBlockWith("", "kernel { }\n    vpp { }"), vrfSSHConfig("", "", ""), ifaces, nets)
}

func vrfPipeAcrossVRFsConfig() string {
	pipeEntry := joined(
		"    cross-connect ", vrfPipeName, " {\n",
		"        port ", vrfPipePortA, " {\n", bgpUnit("", vrfPipeIPv4A), "        }\n",
		"        port ", vrfPipePortB, " {\n", bgpUnit("", vrfPipeIPv4B), "        }\n",
		"    }\n",
	)
	ifaces := bgpInterfaces(
		bgpEthernet(bgpPort, bgpPortVPP, bgpPortUnit),
		bgpEthernet(bgpSide, bgpSideVPP, bgpUnit("", bgpSide4+"/24", bgpSide6+"/64")),
		pipeEntry,
	)
	redStatic := vrfStaticRouteLine(bgpSideNet, vrfPipeNextHopB)
	blueStatic := vrfStaticRouteLine(bgpPortNet, vrfPipeNextHopA)
	nets := joined(
		"network {\n",
		vrfNetworkInstanceBlock(vrfRedName, vrfRedTable, []string{bgpPort, vrfPipePortA}, redStatic),
		vrfNetworkInstanceBlock(vrfBlueName, vrfBlueTable, []string{bgpSide, vrfPipePortB}, blueStatic),
		"}\n",
	)
	return joined(bgpVPPBlockWith("", "kernel { }\n    vpp { }"), vrfSSHConfig("", "", ""), ifaces, nets)
}

func vrfUnderlaySeparationConfig(routerWG, neighborWG bgpKeys) string {
	var fibBlock textbuf.Buffer
	fibBlock.Str("kernel { }\n    vpp { table-id ").Uint(uint64(vrfUnderlayTable)).Str("; }")
	greEntry := bgpEntry("tunnel", "gretun0",
		joined("        encapsulation {\n            gre { local { ip ", bgpPort4, "; } remote { ip ", bgpNeighbor4, "; } }\n        }\n"),
		bgpUnit("", "198.18.81.1/24"),
	)
	wgPeer := joined("        peer neighbor {\n            public-key ", vrfQuoted(neighborWG.public),
		";\n            endpoint { ip ", bgpNeighbor4, "; port 51820; }\n            allowed-ips [ 198.18.83.0/24 ];\n        }\n")
	wgEntry := bgpEntry("wireguard", bgpOverWireguard,
		joined("        listen-port 51820;\n        source-address ", bgpPort4, ";\n        private-key ", vrfQuoted(routerWG.private), ";\n", wgPeer),
		bgpUnit("", "198.18.83.1/24"),
	)
	ifaces := bgpInterfaces(
		bgpEthernet(bgpPort, bgpPortVPP, bgpPortUnit),
		greEntry,
		wgEntry,
	)
	nets := joined(
		"network {\n",
		vrfNetworkInstanceBlock(vrfRedName, vrfRedTable, []string{"gretun0", bgpOverWireguard}, ""),
		"}\n",
	)
	return joined(bgpVPPBlockWith("", fibBlock.String()), ifaces, nets)
}

// vrfQuoted wraps s in double quotes for generated Ze config blocks.
func vrfQuoted(s string) string {
	var tb textbuf.Buffer
	return tb.Quoted(s).String()
}

func (l *bgpLab) vppFIBTable(tableID uint32, prefix string) (string, error) {
	command := vppShowIPFIBCommand
	if strings.Contains(prefix, ":") {
		command = "show ip6 fib"
	}
	var cmd textbuf.Buffer
	cmd.Str(command).Str(" table ").Uint(uint64(tableID)).Str(" ").Str(prefix)
	output, ok := l.vppctl(l.vpp, cmd.String())
	if !ok {
		return "", errors.New(joined("VPP does not answer ", cmd.String(), ": ", strings.TrimSpace(output)))
	}
	return output, nil
}

func vppFIBLineHasPrefix(output, prefix string) bool {
	return vppFIBWinner(output, prefix) != ""
}

func linuxMasterHasDevice(output, device string) bool {
	for line := range strings.SplitSeq(output, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		if strings.TrimSuffix(fields[1], ":") == device {
			return true
		}
	}
	return false
}

func (l *bgpLab) vppTableHoldsPrefix(tableID uint32, prefix string) bgpState {
	return func() string {
		output, err := l.vppFIBTable(tableID, prefix)
		if err != nil {
			return err.Error()
		}
		if !vppFIBLineHasPrefix(output, prefix) {
			var tb textbuf.Buffer
			return tb.Str("VPP table ").Uint(uint64(tableID)).Str(" lacks ").Str(prefix).String()
		}
		return ""
	}
}

func (l *bgpLab) vppTableLacksPrefix(tableID uint32, prefix string) bgpState {
	return func() string {
		output, err := l.vppFIBTable(tableID, prefix)
		if err != nil {
			return err.Error()
		}
		if vppFIBLineHasPrefix(output, prefix) {
			var tb textbuf.Buffer
			return tb.Str("VPP table ").Uint(uint64(tableID)).Str(" still holds ").Str(prefix).String()
		}
		return ""
	}
}

func (l *bgpLab) vppTableRouteWins(tableID uint32, prefix, source string) bgpState {
	return func() string {
		output, err := l.vppFIBTable(tableID, prefix)
		if err != nil {
			return err.Error()
		}
		if winner := vppFIBWinner(output, prefix); winner != source {
			var tb textbuf.Buffer
			return tb.Str("VPP table ").Uint(uint64(tableID)).Str(" forwards ").Str(prefix).
				Str(" by ").Quoted(winner).Str(", want ").Str(source).String()
		}
		return ""
	}
}

func (l *bgpLab) linuxMasterHolds(master, device string, want bool) bgpState {
	return func() string {
		output, err := l.output(l.vpp, nil, "ip", "-o", "link", "show", "master", master)
		if err != nil {
			return err.Error()
		}
		has := linuxMasterHasDevice(output, device)
		if has == want {
			return ""
		}
		if want {
			return joined("Linux VRF ", master, " does not enslave ", device, ": ", strings.TrimSpace(output))
		}
		return joined("Linux VRF ", master, " still enslaves ", device, ": ", strings.TrimSpace(output))
	}
}

func (l *bgpLab) vppPipeUp(names ...string) bgpState {
	return func() string {
		output, ok := l.vppctl(l.vpp, "show interface")
		if !ok {
			return joined("VPP show interface failed: ", strings.TrimSpace(output))
		}
		for _, name := range names {
			if !strings.Contains(output, name) {
				return joined("VPP show interface lacks ", name)
			}
		}
		return ""
	}
}

func (l *bgpLab) vrfSSHFromHostOK(hostIP, port, wantSub string) bgpState {
	return func() string {
		privPEM, err := l.output(l.ze, nil, "cat", "/run/ze/bgp.conf/ssh_host_ecdsa_key")
		if err != nil {
			return err.Error()
		}
		signer, err := ssh.ParsePrivateKey([]byte(privPEM))
		if err != nil {
			return err.Error()
		}
		line := knownhosts.Line([]string{net.JoinHostPort(hostIP, port)}, signer.PublicKey()) + "\n"
		if err := l.writeInput("vrf-known-hosts", line); err != nil {
			return err.Error()
		}
		env := []interoplab.EnvironmentVariable{
			{Name: fwWaitEnvSSHHost, Value: hostIP},
			{Name: fwWaitEnvSSHPort, Value: port},
			{Name: fwWaitEnvSSHUser, Value: vppShowUser},
			{Name: fwWaitEnvSSHPass, Value: vppShowCredential},
			{Name: "ZE_SSH_KNOWN_HOSTS", Value: "/lab/vrf-known-hosts"},
			{Name: zeConfigDirVariable, Value: "/tmp/ze-vrf-cli"},
			{Name: "XDG_DATA_HOME", Value: "/tmp/ze-vrf-cli"},
		}
		output, err := l.output(l.host, env, l.daemonBinary(), "cli", "-c", "show network instance | json compact")
		if err != nil {
			return err.Error()
		}
		if !strings.Contains(output, wantSub) {
			return joined("VRF SSH response did not contain ", wantSub, ": ", strings.TrimSpace(output))
		}
		return ""
	}
}

func (l *bgpLab) neighborPings(targets ...string) bgpState {
	return func() string {
		for _, target := range targets {
			output, ok := l.containerText(l.neighbor, "ping", "-c", "2", "-W", "1", target)
			if !ok {
				return joined("FRR container ping to ", target, " failed: ", strings.TrimSpace(output))
			}
			answer, err := decodePing(output)
			if err != nil {
				return err.Error()
			}
			if answer.received == 0 {
				return joined("FRR container received 0 ping replies from ", target)
			}
		}
		return ""
	}
}

func (l *bgpLab) setupUnderlayNeighbor(routerWG, neighborWG bgpKeys) error {
	if err := l.writeInput("wg-vrf.key", neighborWG.private); err != nil {
		return err
	}
	if err := l.inNeighbor("add GRE peer tunnel on FRR",
		joined("ip link add gre-vrf type gre ttl 64 local ", bgpNeighbor4, " remote ", bgpPort4),
		"ip addr add 198.18.81.9/24 dev gre-vrf",
		"ip link set gre-vrf up",
		"ip link add wg-vrf type wireguard",
	); err != nil {
		return err
	}
	if _, err := l.wireguardTool("configure WireGuard peer on FRR",
		joined("wg set wg-vrf listen-port 51820 private-key /lab/wg-vrf.key peer ", routerWG.public,
			" allowed-ips 0.0.0.0/0 endpoint ", bgpPort4, ":51820"),
	); err != nil {
		return err
	}
	return l.inNeighbor("bring up WireGuard peer on FRR",
		"ip addr add 198.18.83.9/24 dev wg-vrf",
		"ip link set wg-vrf up",
	)
}

func (l *bgpLab) vrfCheckNoRebindError() bgpState {
	return func() string {
		if l.seen == nil {
			return ""
		}
		if hit := l.seen.firstSeen([]string{vrfRebindErrName, vrfRebindErrCode}); hit != "" {
			return joined("Ze hit VPP rebind address error: ", hit)
		}
		return ""
	}
}

func (l *bgpLab) proveVPPVRF() error {
	routerWG, err := newBGPKeys()
	if err != nil {
		return err
	}
	neighborWG, err := newBGPKeys()
	if err != nil {
		return err
	}
	if err := l.startLab(); err != nil {
		return err
	}
	if err := l.startZe(vrfSplitPortsConfig(true)); err != nil {
		return err
	}

	return l.prove(
		bgpStep{
			name: "Phase 1: VPP VRF isolation, conditional LCP TAP enslavement, VRF SSH listener, and OSPF multicast",
			states: []bgpState{
				l.vppTableHoldsPrefix(vrfRedTable, bgpPortNet),
				l.vppTableLacksPrefix(vrfRedTable, bgpSideNet),
				l.vppTableHoldsPrefix(vrfBlueTable, bgpSideNet),
				l.vppTableLacksPrefix(vrfBlueTable, bgpPortNet),
				l.vppTableLacksPrefix(0, bgpPortNet),
				l.vppTableLacksPrefix(0, bgpSideNet),
				l.linuxMasterHolds(vrfRedName, bgpPort, true),
				l.linuxMasterHolds(vrfBlueName, bgpSide, true),
				l.drops(bgpNeighbor4),
				l.vrfSSHFromHostOK(bgpSide4, vrfSSHOOBBluePort, `"name":"blue"`),
				l.countsOSPF(received(l.ze, bgpPort), bgpPortCable, "224.0.0.5"),
			},
		},
		bgpStep{
			name: "Phase 1b: ze-fib-vpp (0x10) overrides lcp-rt-dynamic (0x11) inside VPP table 1001",
			act: func() error {
				return l.ip(l.ze, joined("route replace ", vrfPriorityNet, " via ", bgpNeighbor4, " dev ", bgpPort, " table ", "1001", " metric 50"))
			},
			states: []bgpState{
				l.vppTableRouteWins(vrfRedTable, vrfPriorityNet, fibSourceVPP),
			},
		},
		bgpStep{
			name: "Phase 2a: live address-preserving rebind moves port1 into red (1001) without -114",
			act: func() error {
				return l.commit(vrfRebindBothRedConfig())
			},
			states: []bgpState{
				l.vrfCheckNoRebindError(),
				l.vppTableHoldsPrefix(vrfRedTable, bgpPortNet),
				l.vppTableHoldsPrefix(vrfRedTable, bgpSideNet),
				l.vppTableLacksPrefix(vrfBlueTable, bgpSideNet),
				l.linuxMasterHolds(vrfRedName, bgpSide, true),
				l.linuxMasterHolds(vrfBlueName, bgpSide, false),
				l.forwards(bgpNeighbor4),
			},
		},
		bgpStep{
			name: "Phase 2b: rebind back to isolated red (1001) and blue (1002)",
			act: func() error {
				return l.commit(vrfSplitPortsConfig(false))
			},
			states: []bgpState{
				l.vrfCheckNoRebindError(),
				l.vppTableHoldsPrefix(vrfBlueTable, bgpSideNet),
				l.vppTableLacksPrefix(vrfRedTable, bgpSideNet),
				l.linuxMasterHolds(vrfBlueName, bgpSide, true),
				l.drops(bgpNeighbor4),
			},
		},
		bgpStep{
			name: "Phase 3: pipe cross-connect forwards ICMP end-to-end across red (1001) and blue (1002)",
			act: func() error {
				return l.commit(vrfPipeAcrossVRFsConfig())
			},
			states: []bgpState{
				l.vppPipeUp("pipe0", "pipe0.0", "pipe0.1"),
				l.vppTableHoldsPrefix(vrfRedTable, "10.254.0.0/30"),
				l.vppTableHoldsPrefix(vrfBlueTable, "10.254.0.0/30"),
				l.vppTableHoldsPrefix(vrfRedTable, bgpSideNet),
				l.vppTableHoldsPrefix(vrfBlueTable, bgpPortNet),
				l.forwards(bgpNeighbor4),
			},
		},
		bgpStep{
			name: "Phase 4: GRE and WireGuard overlay in red (1001) reach FRR across underlay MainTableID (7)",
			act: func() error {
				l.stopZe()
				if _, ok := l.vppctl(l.vpp, "ip table add 7"); !ok {
					return errors.New("vppctl ip table add 7 failed")
				}
				if _, ok := l.vppctl(l.vpp, "ip6 table add 7"); !ok {
					return errors.New("vppctl ip6 table add 7 failed")
				}
				if err := l.setupUnderlayNeighbor(routerWG, neighborWG); err != nil {
					return err
				}
				return l.startZe(vrfUnderlaySeparationConfig(routerWG, neighborWG))
			},
			states: []bgpState{
				l.vppTableHoldsPrefix(vrfUnderlayTable, bgpPortNet),
				l.vppTableLacksPrefix(vrfUnderlayTable, "198.18.81.0/24"),
				l.vppTableLacksPrefix(vrfUnderlayTable, "198.18.83.0/24"),
				l.vppTableHoldsPrefix(vrfRedTable, "198.18.81.0/24"),
				l.vppTableHoldsPrefix(vrfRedTable, "198.18.83.0/24"),
				l.vppTableLacksPrefix(vrfRedTable, bgpPortNet),
				l.neighborPings("198.18.81.1", "198.18.83.1"),
			},
		},
	)
}
