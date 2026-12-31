// Design: docs/architecture/testing/interop.md -- BGP over the ports of a real VPP
// Overview: vppifacebgp.go -- the table that names these proofs
// Related: vppifacebgpcheck.go -- the states these steps wait for

package testdeployment

import (
	"slices"
	"strconv"
	"strings"
)

// The FIB sources of VPP the proofs compare, beside VPPFIBSourceName.
const (
	fibSourceTyped     = "lcp-rt"
	fibSourceLearned   = "lcp-rt-dynamic"
	fibSourceSteering  = "SR"
	fibSourceInterface = "interface"
)

const (
	codeLinuxRoute   = "doctor-fib-vpp-linux-route"
	codePair         = "doctor-vpp-lcp-pair"
	codeNetns        = "doctor-vpp-lcp-netns"
	codeListenerDown = "doctor-bgp-listener-down"
	codeLCPPlugin    = "doctor-vpp-lcp-plugin"
	codeHostRoutes   = "doctor-vpp-host-routes"

	severityWarning = "warning"
	severityError   = "error"
)

// pairFinding is a port, VLAN or tunnel without a Linux side, where no one
// command clears the cause.
var pairFinding = zeDiagnostic{Code: codePair, Severity: severityWarning, Fix: "ze show diagnostic doctor-vpp-lcp-pair"}

// bgpFullPort is the port toward FRR with its VLAN.
var bgpFullPort = bgpEthernet(bgpPort, bgpPortVPP, bgpPortUnit, bgpVLANUnit)

// The other interfaces of a scenario. bond0 has the spare port as its member.
var (
	bgpDummyEntry = bgpEntry("dummy", bgpDummy, bgpUnit("", bgpDummy4))
	bgpBondEntry  = joined(bgpEthernet("spare0", bgpSpareVPP), bgpBondOf("spare0", bgpUnit("", "198.18.91.1/24")))
)

func bgpBondOf(member, unit string) string {
	return bgpEntry("bond", "bond0", "        member [ ", member, " ];\n        mode active-backup;\n", unit)
}

func (l *bgpLab) portHolds() bgpState {
	return l.linuxHolds(bgpPort, bgpPort4+"/24", bgpPort6+"/64")
}

func (l *bgpLab) vlanHolds() bgpState {
	return l.linuxHolds(bgpVLAN, bgpVLAN4+"/24", bgpVLAN6+"/64")
}

// proveRouteWins gives Linux a route for a prefix Ze also has, in each way
// Linux can get one, and reads which one VPP forwards by. The Linux route goes
// over the VLAN and the one of Ze over the port, so the packets tell them apart.
//
// The steering is given by vppctl. It proves the order of the sources, and not
// that Ze steers a prefix.
func (l *bgpLab) proveRouteWins() error {
	config := joined(bgpManagedVPPBlock(""), bgpInterfaces(bgpFullPort, bgpSideEntry), bgpStaticBlock, bgpBlock(bgpPeers[0]))
	if err := l.startManagedLab(config); err != nil {
		return err
	}
	other := joined(" via ", bgpNeighV4, " dev ", bgpVLAN)
	linux := func(command string) func() error {
		return func() error { return l.ip(l.ze, command) }
	}
	steps := []bgpStep{
		{name: "the port and its VLAN have a Linux side", states: []bgpState{l.portHolds(), l.vlanHolds()}},
		{name: "the session over the port is up", states: []bgpState{l.established(bgpPeers[0])}},
		{name: "VPP forwards by the routes of Ze", states: []bgpState{
			l.routeWins(bgpLearnedPort, VPPFIBSourceName), l.routeWins(bgpStatic, VPPFIBSourceName),
			l.forwards(bgpLearnedPortIP), l.forwards(bgpStaticIP), l.leavesByVLAN(bgpLearnedPortIP, false),
		}},
		{name: "a connected prefix keeps the route of its interface", states: []bgpState{
			l.routeWins(bgpPortNet, fibSourceInterface),
		}},
		{name: "an OSPF packet to 224.0.0.5 on the port reaches its Linux side", states: []bgpState{
			l.countsOSPF(received(l.ze, bgpPort), bgpPortCable, "224.0.0.5"),
		}},
		{name: "a route Linux learned is behind the one of Ze",
			act: linux(joined("route add ", bgpLearnedPort, other, " proto 186")), states: []bgpState{
				l.routeHeld(bgpLearnedPort, fibSourceLearned, true), l.routeWins(bgpLearnedPort, VPPFIBSourceName),
				l.forwards(bgpLearnedPortIP), l.leavesByVLAN(bgpLearnedPortIP, false), l.silent(codeLinuxRoute),
			}},
		{name: "the route Linux learned is used after Ze withdraws",
			act: func() error { return l.announce(false) }, states: []bgpState{
				l.routeWins(bgpLearnedPort, fibSourceLearned), l.leavesByVLAN(bgpLearnedPortIP, true),
			}},
		{name: "the route of Ze is used again",
			act: func() error { return l.announce(true) }, states: []bgpState{
				l.routeWins(bgpLearnedPort, VPPFIBSourceName), l.leavesByVLAN(bgpLearnedPortIP, false),
			}},
		{name: "the route Linux learned leaves VPP", act: linux("route del " + bgpLearnedPort), states: []bgpState{
			l.routeHeld(bgpLearnedPort, fibSourceLearned, false), l.routeWins(bgpLearnedPort, VPPFIBSourceName),
		}},
	}
	for _, route := range []struct{ prefix, address string }{{bgpLearnedPort, bgpLearnedPortIP}, {bgpStatic, bgpStaticIP}} {
		steps = append(steps, l.typedRoute(route.prefix, route.address, "", other)...)
		for _, kind := range []string{"blackhole ", "unreachable ", "prohibit "} {
			steps = append(steps, l.typedRoute(route.prefix, route.address, kind, "")...)
		}
	}
	steps = append(steps, l.linuxOnlyRoutes(other)...)
	encapsulated := l.encapsulated()
	const steering = "l3 " + bgpLearnedPort + " via bsid fd00::99"
	steps = append(steps,
		bgpStep{name: "steering is before the route of Ze", act: func() error {
			if _, err := l.query(l.vpp, "set sr encaps source addr "+bgpPort6); err != nil {
				return err
			}
			return l.configure("sr policy add bsid fd00::99 next "+bgpNeighbor6+" encap", "sr steer "+steering)
		}, states: []bgpState{
			l.routeWins(bgpLearnedPort, fibSourceSteering), l.routeHeld(bgpLearnedPort, VPPFIBSourceName, true),
			l.counts(encapsulated, true, l.host, bgpLearnedPortIP),
		}},
		bgpStep{name: "steering is before a route typed in Linux",
			act: linux(joined("route add ", bgpLearnedPort, other)), states: []bgpState{
				l.routeHeld(bgpLearnedPort, fibSourceTyped, true), l.routeWins(bgpLearnedPort, fibSourceSteering),
				l.counts(encapsulated, true, l.host, bgpLearnedPortIP),
			}},
		bgpStep{name: "the route of Ze is used when the typed route and the steering are gone", act: func() error {
			if err := l.ip(l.ze, "route del "+bgpLearnedPort); err != nil {
				return err
			}
			_, err := l.query(l.vpp, "sr steer del "+steering)
			return err
		}, states: []bgpState{
			l.routeWins(bgpLearnedPort, VPPFIBSourceName), l.forwards(bgpLearnedPortIP),
			l.counts(encapsulated, false, l.host, bgpLearnedPortIP),
		}},
	)
	if err := l.prove(steps...); err != nil {
		return err
	}
	return l.measureTable()
}

// linuxOnlyRoutes is the steps of Linux routes that take nothing from Ze: one
// for the prefix of an interface, ones for a prefix Ze does not have, and one in
// another Linux table. Ze reports none of them.
func (l *bgpLab) linuxOnlyRoutes(other string) []bgpStep {
	const absent = "198.19.5.0/24"
	connected := joined("route add ", bgpPortNet, other, " metric 50")
	steps := []bgpStep{
		{name: "a Linux route for a connected prefix is behind the interface, and Ze is silent",
			act: func() error { return l.ip(l.ze, connected) }, states: []bgpState{
				l.routeHeld(bgpPortNet, fibSourceTyped, true), l.routeWins(bgpPortNet, fibSourceInterface),
				l.forwards(bgpNeighbor4), l.silent(codeLinuxRoute),
			}},
		{name: "that route leaves VPP",
			act:    func() error { return l.ip(l.ze, joined("route del ", bgpPortNet, other, " metric 50")) },
			states: []bgpState{l.routeHeld(bgpPortNet, fibSourceTyped, false), l.forwards(bgpNeighbor4)}},
	}
	for _, route := range []string{absent + other, "blackhole " + absent, "unreachable " + absent, "prohibit " + absent} {
		steps = append(steps,
			bgpStep{name: joined("VPP uses the Linux route ", route, ", which hides none of Ze, and Ze is silent"),
				act: func() error { return l.ip(l.ze, joined("route add ", route)) }, states: []bgpState{
					l.routeWins(absent, fibSourceTyped), l.silent(codeLinuxRoute),
				}},
			bgpStep{name: joined("the Linux route ", route, " leaves VPP"),
				act:    func() error { return l.ip(l.ze, joined("route del ", route)) },
				states: []bgpState{l.routeHeld(absent, fibSourceTyped, false)}})
	}
	const table = "100"
	inTable := joined(absent, " via ", bgpNeighbor4, " dev ", bgpPort, " table ", table)
	return append(steps, bgpStep{name: "a route in another Linux table is in the VPP table of that number",
		act: func() error { return l.ip(l.ze, joined("route add ", inTable)) }, states: []bgpState{
			func() string {
				output, err := l.query(l.vpp, joined("show ip fib table ", table, " ", absent))
				if err != nil {
					return err.Error()
				}
				if winner := vppFIBWinner(output, absent); winner != fibSourceTyped {
					return joined("VPP table ", table, " has ", absent, " from ", strconv.Quote(winner), ", want ", fibSourceTyped)
				}
				return ""
			},
			l.routeHeld(absent, fibSourceTyped, false), l.silent(codeLinuxRoute),
		}},
		bgpStep{name: "the main table is as it was when that route is gone",
			act:    func() error { return l.ip(l.ze, joined("route del ", inTable)) },
			states: []bgpState{l.forwards(bgpLearnedPortIP), l.silent(codeLinuxRoute)}})
}

// typedRoute is the two steps of a route typed by hand: VPP uses it and Ze says
// so, then the fix Ze names brings its own route back. kind is a discard route.
// When it is empty, over leads the route through a TAP.
func (l *bgpLab) typedRoute(prefix, address, kind, over string) []bgpStep {
	used := l.drops(address)
	if kind == "" {
		used = l.leavesByVLAN(address, true)
	}
	fix := joined("route del ", prefix)
	finding := zeDiagnostic{Code: codeLinuxRoute, Severity: severityWarning, Fix: joined("ip ", fix)}
	return []bgpStep{
		{name: joined("VPP uses the typed route ", kind, prefix, over, " and Ze reports it"),
			act: func() error { return l.ip(l.ze, joined("route add ", kind, prefix, over)) },
			states: []bgpState{
				l.routeWins(prefix, fibSourceTyped), used, l.reports(finding, prefix, "systemd-networkd", "netplan"),
			}},
		{name: joined("the fix brings back the route of Ze for ", prefix),
			act: func() error { return l.ip(l.ze, fix) },
			states: []bgpState{
				l.routeWins(prefix, VPPFIBSourceName), l.forwards(address), l.silent(codeLinuxRoute),
			}},
	}
}

// proveSession runs BGP with FRR over a port, then over a VLAN one commit adds
// with its peers, then through a restart of Ze and of VPP.
func (l *bgpLab) proveSession() error {
	port := joined(bgpVPPBlock(""), bgpInterfaces(bgpEthernet(bgpPort, bgpPortVPP, bgpPortUnit), bgpSideEntry), bgpBlock(bgpPeers[:2]...))
	full := joined(bgpVPPBlock(""), bgpInterfaces(bgpFullPort, bgpSideEntry), bgpBlock(bgpPeers...))
	if err := l.startLab(); err != nil {
		return err
	}
	// No device holds the addresses yet, so the start proves that BGP waits.
	if err := l.startZe(port); err != nil {
		return err
	}
	if err := l.prove(
		bgpStep{name: "the port has a Linux side with its addresses", states: []bgpState{l.portHolds()}},
		bgpStep{name: "BGP is up over the port in both families", states: []bgpState{
			l.established(bgpPeers[:2]...), l.silent(codeListenerDown),
		}},
	); err != nil {
		return err
	}
	portKept, err := l.linuxKeeps(bgpPort)
	if err != nil {
		return err
	}
	works := []bgpState{
		l.portHolds(), l.vlanHolds(), l.established(bgpPeers...), l.silent(codeListenerDown, codePair),
		l.routeWins(bgpLearnedPort, VPPFIBSourceName), l.routeWins(bgpLearnedVLAN, VPPFIBSourceName),
		l.routeWins(bgpLearnedPort6, VPPFIBSourceName), l.routeWins(bgpLearnedVLAN6, VPPFIBSourceName),
		l.forwards(bgpLearnedPortIP), l.leavesByVLAN(bgpLearnedPortIP, false),
		l.forwards(bgpLearnedVLANIP), l.leavesByVLAN(bgpLearnedVLANIP, true),
	}
	if err := l.prove(
		bgpStep{name: "one commit adds a VLAN and its peers, and the port keeps its Linux side",
			act: func() error { return l.commit(full) }, states: append(slices.Clone(works), portKept)},
		bgpStep{name: "the Linux side learns nothing from a router advertisement", states: []bgpState{
			l.advertised(), l.learnsNothing(bgpPort), l.learnsNothing(bgpVLAN), l.linuxHoldsOnly(bgpPort, bgpPort4+"/24", bgpPort6+"/64"), l.noDefaultRoute(),
		}},
	); err != nil {
		return err
	}
	kept, err := l.linuxKeeps(bgpPort, bgpVLAN)
	if err != nil {
		return err
	}
	return l.prove(
		bgpStep{name: "everything works after a restart of Ze, on the same Linux devices",
			act: func() error { return l.restartZe(full) }, states: append(slices.Clone(works), kept)},
		bgpStep{name: "a commit of the same configuration keeps the Linux devices",
			act: func() error { return l.commit(full) }, states: append(slices.Clone(works), kept)},
		bgpStep{name: "everything works after a restart of VPP",
			act: func() error { return l.restartVPP(true) }, states: works},
	)
}

// bgpAdvertsSeen is how VPP counts the router advertisements it receives.
const bgpAdvertsSeen = "router advertisements received"

// advertised wants a router advertisement of FRR to have reached VPP. Without
// one, a device that learned nothing would prove nothing. VPP takes them for
// itself and passes none on, so the count of Linux stays at zero.
func (l *bgpLab) advertised() bgpState {
	return func() string {
		counts, err := l.query(l.vpp, "show errors")
		if err != nil {
			return err.Error()
		}
		if !strings.Contains(counts, bgpAdvertsSeen) {
			return "no router advertisement of FRR reached VPP"
		}
		return ""
	}
}

// learnsNothing wants the settings of the Linux device by which it would take
// an address or a route from a router advertisement to be off. VPP passes none
// on today, so an empty address list alone would not show what Ze wrote.
func (l *bgpLab) learnsNothing(device string) bgpState {
	return func() string {
		settings := joined("/proc/sys/net/ipv6/conf/", device, "/")
		output, err := l.linux("cat", joined(settings, "accept_ra"), joined(settings, "autoconf"))
		if err != nil {
			return err.Error()
		}
		if got := strings.Fields(output); !slices.Equal(got, []string{"0", "0"}) {
			return joined("accept_ra and autoconf of ", device, " are ", strings.Join(got, " "), " and not 0 0")
		}
		return ""
	}
}

// noDefaultRoute wants no IPv6 default route over the port in Linux.
func (l *bgpLab) noDefaultRoute() bgpState {
	return func() string {
		output, err := l.linux("ip", "-6", "route", ipShow, "default", "dev", bgpPort)
		if err != nil {
			return err.Error()
		}
		if output != "" {
			return joined("Linux learned a default route: ", output)
		}
		return ""
	}
}

// provePortWithoutPair takes each cause that leaves a port with no Linux side.
// Traffic crosses the port while the cause is there, and the Linux side comes
// when it is gone.
func (l *bgpLab) provePortWithoutPair() error {
	const (
		// The VLAN 100 of the first has a name of 16 characters in Linux, that of
		// the second one of 15. The configuration refuses a port with such a name.
		longPort, limitPort = "port-twelve1", "port-eleven"
		long, limit         = longPort + ".100", limitPort + ".100"
		refusedPort         = "refused0"
		tunDevice           = "/dev/net/tun"
	)
	config := func(name string, entries ...string) string {
		return joined(bgpVPPBlock(""), bgpInterfaces(bgpEthernet(name, bgpPortVPP, bgpPortUnit), bgpSideEntry, joined(entries...)))
	}
	withVLAN := func(name string) string {
		return joined(bgpVPPBlock(""), bgpInterfaces(bgpEthernet(name, bgpPortVPP, bgpPortUnit, bgpVLANUnit), bgpSideEntry))
	}
	good := config(bgpPort)
	unpaired := []bgpState{l.forwards(bgpNeighbor4), l.paired(bgpPortVPP, false)}
	unpairedVLAN := []bgpState{l.forwards(bgpNeighbor4), l.forwards(bgpNeighV4),
		l.linuxHolds(longPort, bgpPort4+"/24"), l.paired(bgpPortVPP+".100", false)}
	paired := []bgpState{l.forwards(bgpNeighbor4), l.portHolds(), l.silent(codePair)}

	if err := l.startLab(); err != nil {
		return err
	}
	// Linux has a device of each name before Ze starts.
	for _, name := range []string{"taken0", bgpDummy, "bond0"} {
		if err := l.ip(l.ze, joined("link add ", name, " type dummy"), joined("addr add 192.168.90.1/32 dev ", name)); err != nil {
			return err
		}
	}
	kept, err := l.linuxKeeps("taken0", bgpDummy, "bond0")
	if err != nil {
		return err
	}
	if err := l.startZe(config("taken0", bgpDummyEntry, bgpBondEntry)); err != nil {
		return err
	}
	if err := l.prove(
		bgpStep{name: "interfaces whose names Linux has get no pair, and each is reported",
			states: append(slices.Clone(unpaired), kept,
				l.reports(pairFinding, "taken0"), l.reports(pairFinding, bgpDummy), l.reports(pairFinding, "bond0"))},
		bgpStep{name: "the port under another name gets its Linux side",
			act: func() error { return l.commit(good) }, states: append(slices.Clone(paired), kept)},
	); err != nil {
		return err
	}
	own, err := l.linuxKeeps(bgpPort)
	if err != nil {
		return err
	}
	if err := l.prove(
		bgpStep{name: "a commit does not take the TAP of the port for a name in use",
			act: func() error { return l.commit(good) }, states: append(slices.Clone(paired), own)},
		bgpStep{name: "a restart of Ze does not either",
			act: func() error { return l.restartZe(good) }, states: append(slices.Clone(paired), own)},
		bgpStep{name: "a name of 16 characters gets no pair",
			act: func() error { return l.commit(withVLAN(longPort)) }, states: append(slices.Clone(unpairedVLAN), l.reports(pairFinding, long, "15"))},
		bgpStep{name: "a name of 15 characters gets one",
			act: func() error { return l.commit(withVLAN(limitPort)) }, states: []bgpState{
				l.forwards(bgpNeighV4), l.linuxHolds(limitPort, bgpPort4+"/24"), l.linuxHolds(limit, bgpVLAN4+"/24"), l.silent(codePair),
			}},
		// VPP opens this file for each TAP, so without it VPP refuses the pair.
		bgpStep{name: "a pair VPP refuses leaves the port forwarding, and is reported", act: func() error {
			if err := l.run(l.vpp, "mv", tunDevice, tunDevice+".off"); err != nil {
				return err
			}
			return l.commit(config(refusedPort))
		}, states: append(slices.Clone(unpaired), l.linuxLacks(refusedPort), l.reports(pairFinding, refusedPort))},
		// The dummy makes this a change, so that Ze applies the interfaces again.
		bgpStep{name: "the next commit makes the pair when VPP can", act: func() error {
			if err := l.run(l.vpp, "mv", tunDevice+".off", tunDevice); err != nil {
				return err
			}
			return l.commit(config(refusedPort, bgpExtraEntry))
		}, states: []bgpState{
			l.forwards(bgpNeighbor4), l.linuxHolds(refusedPort, bgpPort4+"/24"), l.linuxHolds(bgpExtra, bgpExtra4),
			l.silent(codePair),
		}},
	); err != nil {
		return err
	}

	asError := pairFinding
	asError.Severity = severityError
	down := zeDiagnostic{Code: codeListenerDown, Severity: severityError}
	peer := bgpBlock(bgpPeers[0])
	absent := joined(bgpVPPBlock("    lcp { netns core; }\n"),
		bgpInterfaces(bgpEthernet(bgpPort, bgpPortVPP, bgpPortUnit), bgpSideEntry))
	freshStart := func(config string) func() error {
		return func() error {
			l.stopZe()
			if err := l.restartVPP(true); err != nil {
				return err
			}
			return l.startZe(config)
		}
	}
	return l.prove(
		bgpStep{name: "with a BGP neighbor there, the name is an error and BGP runs on",
			act:    freshStart(joined(withVLAN(longPort), bgpBlock(bgpPeers[0], bgpPeers[2]))),
			states: append(slices.Clone(unpairedVLAN), l.reports(asError, long, "15"), l.reports(down, bgpVLAN4), l.established(bgpPeers[0]))},
		bgpStep{name: "a namespace that does not exist leaves the port without a pair",
			act:    freshStart(absent),
			states: append(slices.Clone(unpaired), l.reports(pairFinding, bgpPort, "core"))},
		bgpStep{name: "a commit that adds a BGP neighbor on that port is refused",
			act: func() error { return l.commit(joined(absent, peer)) },
			// An accepted peer would wait for its address, with this finding.
			states: append(slices.Clone(unpaired), l.refused(bgpPort4), l.silent(codeListenerDown))},
		bgpStep{name: "without that namespace in the configuration the port gets its Linux side",
			act: func() error { return l.restartZe(good) }, states: paired},
		bgpStep{name: "a commit that adds a VLAN whose name Linux has is refused before VPP makes it",
			act: func() error {
				if err := l.ip(l.ze, joined("link add ", bgpVLAN, " type dummy")); err != nil {
					return err
				}
				return l.commit(joined(bgpVPPBlock(""), bgpInterfaces(bgpFullPort, bgpSideEntry)))
			},
			states: append(slices.Clone(paired), l.refused(bgpVLAN), l.vppLacks(bgpPortVPP+".100"))},
		bgpStep{name: "a VPP without the plugin leaves the port without a pair, and BGP runs on",
			act: func() error {
				l.stopZe()
				if err := l.restartVPP(false); err != nil {
					return err
				}
				return l.startZe(joined(good, peer))
			},
			// VPP has no `show lcp` without the plugin, so Linux is asked.
			states: []bgpState{
				l.forwards(bgpNeighbor4), l.linuxLacks(bgpPort), l.reports(zeDiagnostic{Code: codeLCPPlugin, Severity: severityError}, "linux_cp_plugin.so"), l.reports(down, bgpPort4),
			}},
		bgpStep{name: "the next connection to a VPP with the plugin makes the pair, and the session comes",
			act:    func() error { return l.restartVPP(true) },
			states: append(slices.Clone(paired), l.established(bgpPeers[0]), l.silent(codeListenerDown))},
	)
}

// provePairLate gives VPP an address before the pair exists, in both orders in
// which that happens: by startup CLI before LCP creation, and inside one commit.
func (l *bgpLab) provePairLate() error {
	const pairLatePorts = "ports-pair-late.cli"
	address := joined("set interface ip address ", bgpPortVPP, " ")
	if err := l.writeInput(pairLatePorts, joined(
		bgpPortsCLI,
		address, bgpPort4, "/24\n",
		address, bgpPort6, "/64\n",
	)); err != nil {
		return err
	}
	config := func(entries ...string) string {
		return joined(bgpManagedVPPBlockWithPorts(vppMount+"/"+pairLatePorts, "", "vpp { }"),
			bgpInterfaces(bgpEthernet(bgpPort, bgpPortVPP, bgpPortUnit), bgpSideEntry, joined(entries...)))
	}
	if err := l.startManagedLab(config()); err != nil {
		return err
	}
	late := bgpEntry("dummy", "late0", bgpUnit("", "198.18.90.1/24", "2001:db8:90::1/64"))
	return l.prove(
		bgpStep{name: "the Linux side of the port holds the addresses VPP had",
			states: []bgpState{l.portHolds(), l.forwards(bgpNeighbor4)}},
		bgpStep{name: "a dummy that one commit adds with its addresses has them in Linux",
			act:    func() error { return l.commit(config(late)) },
			states: []bgpState{l.linuxHolds("late0", "198.18.90.1/24", "2001:db8:90::1/64"), l.portHolds()}},
	)
}

// proveBondMove moves a port into a bond and out of it, disables it and drops
// it. Ze restarts first, so the pairs it removes are pairs it read from VPP.
func (l *bgpLab) proveBondMove() error {
	config := func(entries ...string) string {
		return joined(bgpVPPBlock(""), bgpInterfaces(bgpSideEntry, joined(entries...)))
	}
	alone := config(bgpFullPort)
	bonded := config(bgpEthernet(bgpPort, bgpPortVPP), bgpBondOf(bgpPort, bgpPortUnit))
	disabled := config(bgpEthernet(bgpPort, bgpPortVPP, "        disable;\n", bgpPortUnit, bgpVLANUnit))
	if err := l.startLab(); err != nil {
		return err
	}
	if err := l.startZe(alone); err != nil {
		return err
	}
	gone := []bgpState{l.linuxLacks(bgpPort, bgpVLAN), l.paired(bgpPortVPP, false)}
	back := []bgpState{
		l.portHolds(), l.vlanHolds(), l.paired(bgpPortVPP, true), l.forwards(bgpNeighbor4), l.forwards(bgpNeighV4),
	}
	return l.prove(
		bgpStep{name: "the port and its VLAN have a Linux side", states: back},
		bgpStep{name: "a restart of Ze keeps them", act: func() error { return l.restartZe(alone) }, states: back},
		bgpStep{name: "the port gives its Linux side up when it joins a bond",
			act: func() error { return l.commit(bonded) },
			states: append(slices.Clone(gone),
				l.linuxHolds("bond0", bgpPort4+"/24", bgpPort6+"/64"), l.forwards(bgpNeighbor4))},
		bgpStep{name: "the port has it again when it leaves the bond",
			act: func() error { return l.commit(alone) }, states: append(slices.Clone(back), l.linuxLacks("bond0"))},
		bgpStep{name: "a disabled port has no Linux side and stays in VPP",
			act: func() error { return l.commit(disabled) }, states: gone},
		bgpStep{name: "an enabled port has it again", act: func() error { return l.commit(alone) }, states: back},
		bgpStep{name: "a port that left the configuration has no Linux side and stays in VPP",
			act: func() error { return l.commit(config()) }, states: gone},
	)
}

// proveVPPElsewhere runs Ze in another network namespace than VPP, then in the
// same one.
func (l *bgpLab) proveVPPElsewhere() error {
	config := joined(bgpVPPBlock(""), bgpInterfaces(bgpEthernet(bgpPort, bgpPortVPP, bgpPortUnit), bgpSideEntry,
		bgpDummyEntry, bgpBondEntry), bgpBlock(bgpPeers[0]))
	if err := l.startLab(); err != nil {
		return err
	}
	untouched, err := l.linuxKeeps("lo", "eth0")
	if err != nil {
		return err
	}
	if err := l.startZe(config); err != nil {
		return err
	}
	besideVPP := func(device string) bgpState {
		return func() string {
			if err := l.ip(l.vpp, "link show dev "+device); err != nil {
				return err.Error()
			}
			return ""
		}
	}
	if err := l.prove(bgpStep{
		name: "the port forwards with no pair, the dummy and the bond have theirs beside VPP, and Ze says where VPP runs",
		states: []bgpState{
			l.forwards(bgpNeighbor4), l.paired(bgpPortVPP, false), besideVPP(bgpDummy), besideVPP("bond0"),
			untouched, l.linuxLacks(bgpPort, bgpSide, bgpDummy, "bond0"),
			l.reports(zeDiagnostic{Code: codeNetns, Severity: severityWarning}, "network namespace", "VPP"),
			l.reports(zeDiagnostic{Code: codeListenerDown, Severity: severityError}, bgpPort4),
		},
	}); err != nil {
		return err
	}
	l.stopZe()
	l.ze = l.vpp
	if err := l.startZe(config); err != nil {
		return err
	}
	return l.prove(bgpStep{
		name: "with Ze beside VPP every interface has its Linux side and the session is up",
		states: []bgpState{
			l.portHolds(), l.linuxHolds(bgpDummy, bgpDummy4), l.linuxHolds("bond0", "198.18.91.1/24"),
			l.established(bgpPeers[0]), l.silent(codeNetns, codePair, codeListenerDown),
			l.routeWins(bgpLearnedPort, VPPFIBSourceName), l.forwards(bgpLearnedPortIP),
		},
	})
}
