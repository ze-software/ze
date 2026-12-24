// Design: docs/architecture/testing/interop.md -- BGP over the ports of a real VPP
// Overview: vppifacebgp.go -- the table that names this proof
// Related: vppifacebgpcheck.go -- the states these steps wait for
// Related: vpp_srv6_integration_test.go -- the packets of SRv6 steering, octet by octet

package testdeployment

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/le/interoplab"
)

const (
	// bgpSenderDirectory is the configuration directory of the second Ze, in the
	// container of the host.
	bgpSenderDirectory = "sender.conf"
	bgpSenderAS        = "65003"

	// bgpIPv6NextHop lets a session carry an IPv4 prefix with an IPv6 next hop,
	// which an SRv6 service route has.
	bgpIPv6NextHop = "            capability { nexthop ipv4/unicast { nhafi ipv6; } }\n"

	// FRR takes the SRv6 header off the packets for this Service SID.
	bgpServiceSID    = "2001:db8:5::1"
	bgpServiceSIDNet = "2001:db8:5::/48"

	// The two routes of the second Ze for the one prefix. Both lead to FRR.
	bgpRouteIP   = "origin igp next-hop " + bgpNeighbor4 + " nlri add prefix " + bgpLearnedPort
	bgpRouteSRv6 = "origin igp bgp-prefix-sid-srv6 ( l3-service " + bgpServiceSID + " 0x13 ) next-hop " + bgpNeighbor6 +
		" mp ipv4/unicast add " + bgpLearnedPort

	// Traffic that measures loss sends a packet every 2 ms: 30 seconds of it for
	// the changes, and 10 for each run beside a large table.
	bgpPacketsChange = 15000
	bgpPacketsTable  = 5000
	// bgpTableRoutes is the size of that table.
	bgpTableRoutes = "300000"
)

// bgpSenderPeer is the session of Ze with the second Ze.
var bgpSenderPeer = bgpPeer{name: "sender", local: bgpSide4, remote: bgpHost4, sender: true}

// bgpSenderConfig is the second Ze. It has no interface and no forwarding: it
// only sends the routes the proof asks for.
const bgpSenderConfig = `fib { dummy { } }
bgp {
    filter {
        import { final accept; }
        export { final accept; }
    }
    peer router {
        connection {
            remote { ip ` + bgpSide4 + `; }
            local { ip ` + bgpHost4 + `; }
        }
        session {
            asn { local ` + bgpSenderAS + `; remote 65001; }
            router-id ` + bgpHost4 + `;
            propagate-srv6-prefix-sid true;
` + bgpIPv6NextHop + `            family { ipv4/unicast { prefix { maximum 10000; } } }
        }
    }
}
`

// startSender starts the second Ze. It is a tool of the lab, so a start that
// fails gives no verdict. startZe MUST have run before: the two share a login.
func (l *bgpLab) startSender() error {
	if err := l.writeConfig(l.work, bgpSenderDirectory, bgpSenderConfig+l.login); err != nil {
		return err
	}
	daemon, seen, err := l.startEvidenceDaemonWithEnv(l.host, bgpSenderDirectory, 0,
		[]interoplab.EnvironmentVariable{{Name: vppSSHEphemeralEnv, Value: bgpAddressFile(bgpSenderDirectory)}})
	if err != nil {
		return fmt.Errorf("the second Ze: %w", err)
	}
	l.sender, l.senderSeen = daemon, seen
	return nil
}

// stopSender ends the second Ze when one runs.
func (l *bgpLab) stopSender() {
	if l.sender == nil {
		return
	}
	l.stopVPPProcess(l.sender, l.senderSeen)
	l.sender = nil
}

// rerouted wants VPP to forward the prefix by a route of this source, and has
// the second Ze send the update until it does. An update sent while the session
// was down is lost, and the same one twice changes nothing.
func (l *bgpLab) rerouted(update, source string) bgpState {
	wins := l.routeWins(bgpLearnedPort, source)
	return func() string {
		pending := wins()
		if pending == "" {
			return ""
		}
		if _, err := l.ask(l.host, bgpSenderDirectory, joined("send bgp router update text ", update)); err != nil {
			return joined(pending, "; the second Ze did not send its route: ", err.Error())
		}
		return pending
	}
}

// proveSRv6Change has Ze change one prefix between IP and SRv6 while packets
// for it cross VPP. FRR holds the prefix and answers either way, so a packet
// without an answer was lost during a change.
func (l *bgpLab) proveSRv6Change() error {
	config := joined(bgpVPPBlock(""), "connected { }\n",
		bgpInterfaces(bgpEthernet(bgpPort, bgpPortVPP, bgpPortUnit), bgpSideEntry),
		bgpStaticRoute(bgpServiceSIDNet, bgpNeighbor6), bgpBlock(bgpSenderPeer))
	if err := l.startLab(); err != nil {
		return err
	}
	if _, err := l.query(l.vpp, "set sr encaps source addr "+bgpPort6); err != nil {
		return err
	}
	if err := l.inNeighbor("give FRR the end of the SRv6 path",
		"ip addr add "+bgpServiceSID+"/128 dev lo nodad",
		"ip link add sid0 type ip6tnl mode ipip6 local "+bgpServiceSID+" remote "+bgpPort6,
		"ip link set sid0 up"); err != nil {
		return err
	}
	if err := l.startZe(config); err != nil {
		return err
	}
	if err := l.startSender(); err != nil {
		return err
	}
	byIP := []bgpState{
		l.rerouted(bgpRouteIP, VPPFIBSourceName), l.forwards(bgpLearnedPortIP),
		l.counts(l.encapsulated(), false, l.host, bgpLearnedPortIP),
	}
	bySRv6 := []bgpState{
		l.rerouted(bgpRouteSRv6, fibSourceSteering), l.forwards(bgpLearnedPortIP),
		l.counts(l.encapsulated(), true, l.host, bgpLearnedPortIP),
	}
	if err := l.prove(
		bgpStep{name: "VPP forwards by the IP route Ze learned", states: byIP},
		bgpStep{name: "VPP adds the SRv6 header after Ze learned a Service SID", states: bySRv6},
		bgpStep{name: "VPP forwards by IP again", states: byIP},
	); err != nil {
		return err
	}
	if err := l.changeUnderTraffic(); err != nil {
		return err
	}
	return l.prove(
		bgpStep{name: "VPP forwards by IP before Ze ends", states: byIP},
		// A Ze that ends in order takes its routes away, so this one is killed.
		bgpStep{name: "the IP route stays in VPP after Ze was killed", act: func() error {
			l.killVPPProcess(l.daemon, l.seen)
			l.daemon = nil
			return nil
		}, states: []bgpState{l.routeWins(bgpLearnedPort, VPPFIBSourceName)}},
		bgpStep{name: "after the restart VPP adds the SRv6 header, whatever the old IP route says",
			act: func() error { return l.startZe(config) }, states: bySRv6},
		bgpStep{name: "without the Service SID VPP uses the IP route of Ze", states: byIP},
	)
}

// changeUnderTraffic changes the prefix from IP to SRv6, back, and again, while
// packets for it cross VPP, and wants an answer to each packet.
func (l *bgpLab) changeUnderTraffic() error {
	const step = "no packet is lost while the prefix changes between IP and SRv6"
	traffic, err := l.startTraffic(bgpLearnedPortIP, bgpPacketsChange)
	if err != nil {
		return err
	}
	defer traffic.end()
	if err := l.await("the packets flow", l.flows(received(l.neighbor, bgpPortCable))); err != nil {
		return labFault(err)
	}
	for _, change := range []struct{ name, update, source string }{
		{"IP to SRv6 under traffic", bgpRouteSRv6, fibSourceSteering},
		{"SRv6 to IP under traffic", bgpRouteIP, VPPFIBSourceName},
		{"IP to SRv6 under traffic, again", bgpRouteSRv6, fibSourceSteering},
	} {
		if err := l.await(change.name, l.rerouted(change.update, change.source)); err != nil {
			return err
		}
	}
	if traffic.proc.exited() {
		return errors.New("the lab: the packets ended before the last change, so they prove nothing about it")
	}
	answer, err := traffic.result()
	if err != nil {
		return err
	}
	if answer.received != answer.sent {
		return &bgpUnmet{step: step, pending: answer.String()}
	}
	l.pass(joined(step, ": ", answer.String()))
	return nil
}

// flows wants the counter to rise by far more than BGP sends between two looks.
func (l *bgpLab) flows(counter bgpCounter) bgpState {
	const enough = 20000
	var first uint64
	return func() string {
		now, err := l.read(counter)
		if err != nil {
			return err.Error()
		}
		if first == 0 {
			first = now
		}
		if now >= first+enough {
			return ""
		}
		return joined(counter.file, " does not rise yet")
	}
}

// bgpTraffic is a ping that runs beside the steps of a proof. The caller MUST
// call end.
type bgpTraffic struct {
	proc *running
	seen *collector
}

// startTraffic has the host send packets to the address, one every 2 ms.
func (l *bgpLab) startTraffic(address string, packets int) (*bgpTraffic, error) {
	seen := newCollector()
	proc, err := startWatchedExec(l.ctx, l.Docker, interoplab.ContainerExec{
		Container: l.host,
		Command:   []string{pingProgram, "-q", "-i", "0.002", "-c", strconv.Itoa(packets), "-W", "2", address},
	}, "ping> ", seen, l.Progress)
	if err != nil {
		return nil, err
	}
	return &bgpTraffic{proc: proc, seen: seen}, nil
}

// end stops the ping when it still runs. A second call does nothing.
func (t *bgpTraffic) end() {
	t.proc.stop()
	t.seen.wait()
}

// result waits for the ping to end and answers what it counted. The reader ends
// before the pipe closes, so the last lines are not lost.
func (t *bgpTraffic) result() (bgpAnswer, error) {
	if !t.proc.awaitExit(bgpWait) {
		return bgpAnswer{}, errors.New("the lab: ping did not end")
	}
	t.seen.wait()
	return decodePing(strings.Join(t.seen.tailLines(), "\n"))
}

// bgpAnswer is what ping counted, with its slowest answer in milliseconds as
// ping printed it.
type bgpAnswer struct {
	sent     uint64
	received uint64
	slowest  string
}

func (a bgpAnswer) String() string {
	var tb textbuf.Buffer
	return tb.Uint(a.received).Str(" answers to ").Uint(a.sent).Str(" packets, the slowest after ").Str(a.slowest).Str(" ms").String()
}

// decodePing reads the last lines of ping. Text without both counts is an error,
// and never a run that lost nothing.
func decodePing(output string) (bgpAnswer, error) {
	answer := bgpAnswer{slowest: "unknown"}
	counted := false
	for line := range strings.SplitSeq(output, "\n") {
		if times, found := strings.CutPrefix(line, "rtt min/avg/max/mdev = "); found {
			if fields := strings.Split(times, "/"); len(fields) > 2 {
				answer.slowest = fields[2]
			}
			continue
		}
		sent, rest, found := strings.Cut(line, " packets transmitted, ")
		if !found {
			continue
		}
		received, _, found := strings.Cut(rest, " received")
		if !found {
			continue
		}
		var err error
		if answer.sent, err = strconv.ParseUint(sent, 10, 64); err != nil {
			return bgpAnswer{}, fmt.Errorf("read the packets ping sent: %w", err)
		}
		if answer.received, err = strconv.ParseUint(received, 10, 64); err != nil {
			return bgpAnswer{}, fmt.Errorf("read the answers ping got: %w", err)
		}
		counted = true
	}
	if !counted {
		return bgpAnswer{}, errors.New("ping printed no count: " + strings.TrimSpace(output))
	}
	if answer.sent == 0 {
		return bgpAnswer{}, errors.New("ping sent no packet")
	}
	return answer, nil
}

// measureTable gives VPP a large table, and measures traffic while ze doctor
// has VPP walk it. VPP forwards nothing during one walk. The figures go in the
// report, and no figure fails the scenario.
func (l *bgpLab) measureTable() error {
	if _, err := l.query(l.vpp, joined("ip route add 10.64.0.0/32 count ", bgpTableRoutes, " via ", bgpNeighbor4, " ", bgpPortVPP)); err != nil {
		return err
	}
	quiet, err := l.measureTraffic(nil)
	if err != nil {
		return err
	}
	// The last failure is part of the figures: show doctor can take longer than
	// the lab waits, and that decides nothing either.
	asked, failure := 0, ""
	busy, err := l.measureTraffic(func() {
		asked++
		if _, err := l.findings(codeLinuxRoute); err != nil {
			failure = joined(". One show doctor failed: ", err.Error())
		}
	})
	if err != nil {
		return err
	}
	var tb textbuf.Buffer
	l.measured(tb.Str("traffic through a VPP with ").Str(bgpTableRoutes).Str(" more routes. Alone: ").Str(quiet.String()).
		Str(". While show doctor ran ").Int(int64(asked)).Str(" times: ").Str(busy.String()).Str(failure).String())
	return nil
}

// measureTraffic sends packets and repeats beside until they end.
func (l *bgpLab) measureTraffic(beside func()) (bgpAnswer, error) {
	traffic, err := l.startTraffic(bgpLearnedPortIP, bgpPacketsTable)
	if err != nil {
		return bgpAnswer{}, err
	}
	defer traffic.end()
	// Bounded by the number of packets the ping sends.
	for beside != nil && !traffic.proc.exited() {
		beside()
	}
	return traffic.result()
}

// measured records a figure that decides nothing.
func (l *bgpLab) measured(text string) {
	l.done = append(l.done, joined("measured: ", text))
	l.note(joined(l.one.feature, ": measured: ", text))
}
