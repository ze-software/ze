// Design: docs/architecture/testing/interop.md -- BGP over the ports of a real VPP
// Overview: vppifacebgp.go -- the table that names this proof
// Related: vppifacebgpcheck.go -- the states these steps wait for
// Related: vpp_srv6_integration_test.go -- the packets of SRv6 steering, octet by octet

package testdeployment

import (
	"errors"
	"fmt"
	"net/netip"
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

	// bgpSRv6LocatorNet is the local SRv6 locator prefix from which Ze allocates
	// VPP policy binding SIDs in bgp-srv6-change. It is disjoint from all
	// underlay, learned, and Service SID prefixes in the BGP lab.
	bgpSRv6LocatorNet = "2001:db8:96::/64"

	bgpSRv6LocatorBlock = `segment-routing {
    srv6 {
        locator local {
            prefix ` + bgpSRv6LocatorNet + `;
        }
    }
}
`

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
	config := joined(bgpVPPBlock(""), bgpSRv6LocatorBlock, "connected { }\n",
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
		l.rerouted(bgpRouteSRv6, fibSourceSteering),
		l.srv6PoliciesMatch(bgpLearnedPort, bgpServiceSID, bgpSRv6LocatorNet),
		l.forwards(bgpLearnedPortIP),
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
	if err := l.await("VPP holds a locator-scoped SRv6 policy after traffic transitions",
		l.srv6PoliciesMatch(bgpLearnedPort, bgpServiceSID, bgpSRv6LocatorNet)); err != nil {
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

type vppCLIPolicy struct {
	bsid  netip.Addr
	encap bool
	sids  []netip.Addr
}

type vppCLISteering struct {
	prefix netip.Prefix
	bsid   netip.Addr
}

// srv6PoliciesMatch wants VPP's live SR policies and SR steering policies to
// steer wantPrefix to wantSID via an encapsulating policy whose local BSID
// lies inside locatorPrefix, excludes host offset 0, and differs from wantSID.
func (l *bgpLab) srv6PoliciesMatch(wantPrefix, wantSID, locatorPrefix string) bgpState {
	prefix := netip.MustParsePrefix(wantPrefix)
	sid := netip.MustParseAddr(wantSID)
	locator := netip.MustParsePrefix(locatorPrefix)
	return func() string {
		policies, ok := l.vppctl(l.vpp, "show sr policies")
		if !ok {
			return joined("VPP did not list SR policies: ", strings.TrimSpace(policies))
		}
		steering, ok := l.vppctl(l.vpp, "show sr steering-policies")
		if !ok {
			return joined("VPP did not list SR steering policies: ", strings.TrimSpace(steering))
		}
		if err := checkVPPSRv6CLIState(policies, steering, prefix, locator, sid); err != nil {
			return err.Error()
		}
		return ""
	}
}

// checkVPPSRv6CLIState verifies VPP's live `show sr policies` and
// `show sr steering-policies` CLI output. Every installed SR policy and
// steering entry must carry a local BSID inside locatorPrefix, never host
// offset 0 (locatorPrefix.Addr()), and never equal to wantSID.
func checkVPPSRv6CLIState(policiesOutput, steeringOutput string, wantPrefix, locatorPrefix netip.Prefix, wantSID netip.Addr) error {
	policies, err := parseVPPSRv6PoliciesCLI(policiesOutput)
	if err != nil {
		return err
	}
	if len(policies) == 0 {
		return errors.New("VPP lists no SR policy: " + strings.TrimSpace(policiesOutput))
	}
	policyByBSID := make(map[netip.Addr]vppCLIPolicy, len(policies))
	for _, policy := range policies {
		if !policy.encap {
			return fmt.Errorf("policy BSID %s is not encapsulation mode", policy.bsid)
		}
		if !locatorPrefix.Contains(policy.bsid) {
			return fmt.Errorf("policy BSID %s is outside configured locator %s", policy.bsid, locatorPrefix)
		}
		if policy.bsid == locatorPrefix.Addr() {
			return fmt.Errorf("policy BSID %s uses reserved locator network address %s", policy.bsid, locatorPrefix.Addr())
		}
		if policy.bsid == wantSID {
			return fmt.Errorf("policy BSID %s reuses received Service SID %s", policy.bsid, wantSID)
		}
		if len(policy.sids) != 1 {
			return fmt.Errorf("policy BSID %s has %d segments, want 1", policy.bsid, len(policy.sids))
		}
		if policy.sids[0] != wantSID {
			return fmt.Errorf("policy BSID %s segment = %s, want %s", policy.bsid, policy.sids[0], wantSID)
		}
		policyByBSID[policy.bsid] = policy
	}
	if len(policies) != 1 {
		return fmt.Errorf("VPP lists %d SR policies, want 1", len(policies))
	}

	entries, err := parseVPPSRv6SteeringCLI(steeringOutput)
	if err != nil {
		return err
	}
	if len(entries) == 0 {
		return errors.New("VPP lists no SR steering policy: " + strings.TrimSpace(steeringOutput))
	}
	for _, entry := range entries {
		if entry.prefix != wantPrefix {
			return fmt.Errorf("steering prefix = %s, want %s", entry.prefix, wantPrefix)
		}
		if !locatorPrefix.Contains(entry.bsid) {
			return fmt.Errorf("steering BSID %s is outside configured locator %s", entry.bsid, locatorPrefix)
		}
		if entry.bsid == locatorPrefix.Addr() {
			return fmt.Errorf("steering BSID %s uses reserved locator network address %s", entry.bsid, locatorPrefix.Addr())
		}
		if entry.bsid == wantSID {
			return fmt.Errorf("steering BSID %s reuses received Service SID %s", entry.bsid, wantSID)
		}
		if _, ok := policyByBSID[entry.bsid]; !ok {
			return fmt.Errorf("steering prefix %s references unknown policy BSID %s", entry.prefix, entry.bsid)
		}
	}
	if len(entries) != 1 {
		return fmt.Errorf("VPP lists %d SR steering policies, want 1", len(entries))
	}
	return nil
}

func parseVPPSRv6PoliciesCLI(output string) ([]vppCLIPolicy, error) {
	var policies []vppCLIPolicy
	for line := range strings.SplitSeq(output, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		if _, after, found := strings.Cut(trimmed, "BSID:"); found {
			fields := strings.Fields(after)
			if len(fields) == 0 {
				return nil, fmt.Errorf("missing BSID address in %q", trimmed)
			}
			bsid, err := netip.ParseAddr(strings.TrimRight(fields[0], ",;"))
			if err != nil {
				return nil, fmt.Errorf("parse policy BSID %q: %w", fields[0], err)
			}
			policies = append(policies, vppCLIPolicy{bsid: bsid})
			continue
		}
		if len(policies) == 0 {
			continue
		}
		current := &policies[len(policies)-1]
		if _, after, found := strings.Cut(trimmed, "Behavior:"); found {
			behavior := strings.ToLower(strings.TrimSpace(after))
			if strings.HasPrefix(behavior, "encap") {
				current.encap = true
			}
			continue
		}
		if _, after, found := strings.Cut(trimmed, "<"); found {
			inside, _, closed := strings.Cut(after, ">")
			if !closed {
				return nil, fmt.Errorf("unterminated segment list in %q", trimmed)
			}
			for token := range strings.FieldsSeq(inside) {
				// VPP v26.06 formats segment lists with trailing ", \b\b "
				// (two backspaces to erase the last comma on a terminal).
				cleaned := strings.Trim(token, ",\b")
				if cleaned == "" {
					continue
				}
				sid, err := netip.ParseAddr(cleaned)
				if err != nil {
					return nil, fmt.Errorf("parse policy segment %q: %w", cleaned, err)
				}
				current.sids = append(current.sids, sid)
			}
		}
	}
	return policies, nil
}

func parseVPPSRv6SteeringCLI(output string) ([]vppCLISteering, error) {
	var entries []vppCLISteering
	for line := range strings.SplitSeq(output, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		fields := strings.Fields(trimmed)
		if len(fields) == 0 {
			continue
		}
		if strings.EqualFold(fields[0], "L2") {
			return nil, fmt.Errorf("unexpected L2 steering entry %q", trimmed)
		}
		if !strings.EqualFold(fields[0], "L3") {
			continue
		}
		if len(fields) < 2 {
			return nil, fmt.Errorf("malformed L3 steering entry %q", trimmed)
		}
		prefix, err := netip.ParsePrefix(fields[1])
		if err != nil {
			return nil, fmt.Errorf("parse steering prefix %q: %w", fields[1], err)
		}
		var bsid netip.Addr
		for i := 2; i < len(fields)-1; i++ {
			if !strings.EqualFold(fields[i], "BSID") {
				continue
			}
			parsed, err := netip.ParseAddr(strings.TrimRight(fields[i+1], ",;"))
			if err != nil {
				return nil, fmt.Errorf("parse steering BSID %q: %w", fields[i+1], err)
			}
			bsid = parsed
			break
		}
		if !bsid.IsValid() && len(fields) >= 3 {
			// Real VPP v26.06 formats `show sr steering-policies` as
			// `L3 <prefix>\t<bsid>` (two columns, no "via sr policy BSID" words).
			if parsed, err := netip.ParseAddr(strings.TrimRight(fields[len(fields)-1], ",;")); err == nil && parsed.Is6() {
				bsid = parsed
			}
		}
		if !bsid.IsValid() {
			return nil, fmt.Errorf("steering entry %q carries no policy BSID", trimmed)
		}
		entries = append(entries, vppCLISteering{prefix: prefix, bsid: bsid})
	}
	return entries, nil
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
		received = strings.TrimSuffix(received, " packets")
		received = strings.TrimSuffix(received, " packet")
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
