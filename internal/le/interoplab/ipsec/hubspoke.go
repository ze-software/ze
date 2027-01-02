// Design: docs/architecture/testing/interop.md -- "A spoke whose tunnel is down", the traffic of one peer beside the tunnel of another
// Related: dftreatment.go -- the nftables counter words and parseOuterDFCounter this reuses
// Related: helpers.go -- ping, the ESP counters and the XFRM policy read
// Related: virtualip.go -- vipSecondClient, strongSwan's second address, and waitSwanIKE
// Related: checkers.go -- scenarioCheckers names the checker

package ipsec

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/le/interoplab"
)

// Ze is a hub that keeps 10.0.0.0/8 on its own side of both tunnels. Spoke A is
// 10.1.0.0/16 behind vipSecondClient and spoke B is 10.2.0.0/16 behind swanIP, both in
// one charon.
const (
	hubSpokeAConnection = "ze-a"
	hubSpokeAChild      = "spoke-a"
	hubSpokeBConnection = "ze-b"
	hubSpokeBChild      = "spoke-b"

	// hubSpokeATarget is a host of spoke A. No peer holds it, so no echo is answered and
	// every judgement is a count of packets and never a reply.
	hubSpokeATarget  = "10.1.0.5"
	hubSpokeANetwork = "10.1.0.0/16"
	// hubPlainTarget is inside the hub's own side of spoke B's tunnel and inside no
	// spoke, so the hub delivers to it in the clear, as to a host of its LAN.
	hubPlainTarget  = "10.3.0.5"
	hubPlainNetwork = "10.3.0.0/16"

	hubSpokeBInner = "10.2.0.5"
	// hubSpokeAInner is the host of spoke A that sends to hubSpokeBTarget, a host of spoke B.
	// strongSwan holds the first and not the second, so the echoes cross the hub.
	hubSpokeAInner   = "10.1.0.9"
	hubSpokeBTarget  = "10.2.0.6"
	hubSpokeBNetwork = "10.2.0.0/16"
	hubOwnInner      = "10.0.0.1"
	// hubLANInner stands for a host of the hub's LAN. strongSwan holds it and sends from
	// it in the clear, because no Child SA of its own names it.
	hubLANInner = "10.0.0.5"

	// hubEchoes is the echo requests each probe sends.
	hubEchoes = 3

	hubCounterTable = "zeclear"
	hubCounterChain = "arrived"
	// hubDeliveryCounter counts the packets from spoke B to hubPlainTarget.
	hubDeliveryCounter = "delivery"
)

// hubProbe is one origin of traffic for a spoke: who sends it, from which address and to
// which host. name is also the comment of the counter that counts it in the clear.
type hubProbe struct {
	name   string
	peer   string
	source string
	target string
	// into is Ze's SA that has to carry the packets on.
	into espDirection
	// outOf is Ze's SA that brings them, and nil for a source that is behind no tunnel.
	outOf *espDirection
}

// hubProbes send to spoke A in every phase.
var hubProbes = []hubProbe{
	{name: "spoke-b-host", peer: swanPeer, source: hubSpokeBInner, target: hubSpokeATarget, into: zeEncryptsToSpokeA, outOf: &zeDecrypts},
	{name: "hub-itself", peer: zePeer, source: hubOwnInner, target: hubSpokeATarget, into: zeEncryptsToSpokeA},
	{name: "hub-lan-host", peer: swanPeer, source: hubLANInner, target: hubSpokeATarget, into: zeEncryptsToSpokeA},
}

// hubSpokeAProbe sends from spoke A to spoke B while both are up.
var hubSpokeAProbe = hubProbe{name: "spoke-a-host", peer: swanPeer, source: hubSpokeAInner, target: hubSpokeBTarget,
	into: zeEncrypts, outOf: &zeDecryptsFromSpokeA}

var (
	// zeEncryptsToSpokeA is the SA that has to carry every packet for spoke A.
	zeEncryptsToSpokeA = espDirection{peer: zePeer, source: zeIP, target: vipSecondClient,
		summary: "Ze encrypted nothing toward spoke A"}
	zeDecryptsFromSpokeA = espDirection{peer: zePeer, source: vipSecondClient, target: zeIP,
		summary: "Ze decrypted no ESP from spoke A"}
)

// hubSighting is what happened to the echoes of one probe in one phase.
type hubSighting struct {
	phase  string
	probe  string
	target string
	// tunnelUp says whether spoke A had its tunnel in this phase.
	tunnelUp bool
	// clear is the echoes that strongSwan's side of the WAN saw unencrypted.
	clear uint64
	// carried is nil when Ze's SA toward the spoke of target moved bytes. It is set only in a
	// phase with the tunnel up.
	carried error
}

// checkHubSpokeNoCleartextLeak proves that traffic for spoke A goes through spoke A's
// tunnel or nowhere, with spoke B up throughout.
//
// The design rule is docs/architecture/core-design.md, "Design decisions": "Traffic that
// the configuration sends through a tunnel goes through the tunnel, or Ze drops it."
//
//  1. Spoke B is up, and its echoes to a network of the hub that is behind no tunnel
//     reach strongSwan's counter in the clear. So the counter sees a clear packet from
//     Ze, and Ze still delivers what spoke B sends to the hub's own side.
//  2. Spoke A has never been up, then is up, then is down again. In each phase a host of
//     spoke B, the hub itself and a host of its LAN send to a host of spoke A.
//  3. With the tunnel up, Ze's SA toward spoke A moves bytes for each of the three and no
//     packet is clear: the same packets are carried encrypted.
//  4. While both are up a host of spoke A sends to a host of spoke B, and Ze's SA toward
//     spoke B moves bytes. Together with the echoes of spoke B in step 3, that is each
//     direction between the spokes, so whichever of them has the lower policy-priority.
//  5. With the tunnel down, no packet is clear.
//
// Every phase runs before anything is judged, so a red carries the whole picture. The WAN
// observer is an nftables chain on strongSwan's PREROUTING that counts only packets with
// no IPsec behind them, so a packet that strongSwan decrypted itself is not counted.
func checkHubSpokeNoCleartextLeak(ctx context.Context, lab *scenarioLab) error {
	if err := lab.hubSpokeNetworks(ctx); err != nil {
		return err
	}
	if err := lab.installHubCounters(ctx); err != nil {
		return err
	}
	if err := lab.hubSpokeUp(ctx, hubSpokeBConnection, hubSpokeBChild, swanIP); err != nil {
		return err
	}
	if err := lab.requireHubDelivery(ctx); err != nil {
		return err
	}

	sightings, err := lab.hubPhase(ctx, "spoke A never up", false)
	if err != nil {
		return err
	}
	policies, err := lab.xfrmPolicy(ctx, zePeer)
	if err != nil {
		return err
	}
	if err := lab.hubSpokeUp(ctx, hubSpokeAConnection, hubSpokeAChild, vipSecondClient); err != nil {
		return err
	}
	up, err := lab.hubPhase(ctx, "spoke A up", true)
	if err != nil {
		return err
	}
	sightings = append(sightings, up...)
	back, err := lab.hubSend(ctx, "both spokes up", &hubSpokeAProbe, true)
	if err != nil {
		return err
	}
	sightings = append(sightings, back)
	if err := lab.hubSpokeADown(ctx); err != nil {
		return err
	}
	down, err := lab.hubPhase(ctx, "spoke A down again", false)
	if err != nil {
		return err
	}
	sightings = append(sightings, down...)

	if err := judgeHubSightings(sightings); err != nil {
		return fmt.Errorf("%w\nze's policies while spoke A had never been up:\n%s", err, interoplab.OutputExcerpt(policies))
	}
	return nil
}

// judgeHubSightings refuses every clear packet and, with the tunnel up, every probe that
// Ze did not encrypt. It names all of them, not the first.
func judgeHubSightings(sightings []hubSighting) error {
	if len(sightings) == 0 {
		return errors.New("no traffic for a spoke was observed, so nothing is proven")
	}
	var problems []error
	for _, seen := range sightings {
		if seen.clear != 0 {
			problems = append(problems, fmt.Errorf("%s: %d of %d echoes from %s to %s crossed the WAN in the clear",
				seen.phase, seen.clear, hubEchoes, seen.probe, seen.target))
		}
		if !seen.tunnelUp {
			continue
		}
		if seen.carried != nil {
			problems = append(problems, fmt.Errorf("%s: echoes from %s to %s were not carried in the tunnel: %w",
				seen.phase, seen.probe, seen.target, seen.carried))
		}
	}
	return errors.Join(problems...)
}

// hubSpokeNetworks gives strongSwan spoke A's outer address and the inner sources, gives Ze
// its own, turns forwarding on in Ze, and routes the networks of the targets
// from Ze to strongSwan, the next hop on the WAN. That route stands for the hub's default
// route, and keeps a leaked packet inside the lab.
//
// charon puts a route for the whole of the hub's side into its own table (rule 220), with
// spoke B's address as its source. The rule at 100 keeps the LAN host's packets on the
// route to Ze.
func (l *scenarioLab) hubSpokeNetworks(ctx context.Context) error {
	steps := []struct {
		peer    string
		command []string
	}{
		{swanPeer, []string{"ip", ipObjectAddress, wordAdd, vipSecondClient + "/32", ipArgDev, containerInterface}},
		{swanPeer, []string{"ip", ipObjectAddress, wordAdd, hubSpokeBInner + "/32", ipArgDev, "lo"}},
		{swanPeer, []string{"ip", ipObjectAddress, wordAdd, hubLANInner + "/32", ipArgDev, "lo"}},
		{swanPeer, []string{"ip", ipObjectAddress, wordAdd, hubSpokeAInner + "/32", ipArgDev, "lo"}},
		{swanPeer, []string{"ip", ipWordRoute, ipWordReplace, hubSpokeANetwork, ipWordVia, zeIP, ipArgDev, containerInterface}},
		{swanPeer, []string{"ip", ipWordRoute, ipWordReplace, hubPlainNetwork, ipWordVia, zeIP, ipArgDev, containerInterface}},
		{swanPeer, []string{"ip", ipWordRoute, ipWordReplace, hubSpokeBNetwork, ipWordVia, zeIP, ipArgDev, containerInterface}},
		{swanPeer, []string{"ip", wordRule, wordAdd, "from", hubLANInner, "lookup", "main", "pref", "100"}},
		{zePeer, []string{"ip", ipObjectAddress, wordAdd, hubOwnInner + "/32", ipArgDev, "lo"}},
		{zePeer, []string{"ip", ipWordRoute, ipWordReplace, hubSpokeANetwork, ipWordVia, swanIP, ipArgDev, containerInterface}},
		{zePeer, []string{"ip", ipWordRoute, ipWordReplace, hubPlainNetwork, ipWordVia, swanIP, ipArgDev, containerInterface}},
		{zePeer, []string{"ip", ipWordRoute, ipWordReplace, hubSpokeBNetwork, ipWordVia, swanIP, ipArgDev, containerInterface}},
		{zePeer, []string{"sysctl", "-w", "net.ipv4.ip_forward=1"}},
	}
	for _, step := range steps {
		if output, err := l.exec(ctx, step.peer, step.command...); err != nil {
			return fmt.Errorf("%s: %s: %w: %s", step.peer, strings.Join(step.command, " "), err, output)
		}
	}
	return nil
}

// installHubCounters puts one counter for each probe and one for the delivery into
// strongSwan's PREROUTING. The chain runs before routing, because strongSwan holds the
// source addresses and its routing step drops such a packet as martian.
func (l *scenarioLab) installHubCounters(ctx context.Context) error {
	rule := func(source, target, comment string) []string {
		return []string{dfCounterCommand, wordAdd, wordRule, dfCounterFamily, hubCounterTable, hubCounterChain,
			"ip", "saddr", source, "ip", wordDaddr, target, "meta", "ipsec", "missing",
			"counter", wordComment, `"` + comment + `"`}
	}
	steps := make([][]string, 0, 4+len(hubProbes))
	steps = append(steps,
		[]string{dfCounterCommand, wordAdd, ipWordTable, dfCounterFamily, hubCounterTable},
		nftFilterChain(dfCounterFamily, hubCounterTable, hubCounterChain, "prerouting", "raw"),
		rule(hubSpokeBInner, hubPlainTarget, hubDeliveryCounter),
		rule(hubSpokeAProbe.source, hubSpokeAProbe.target, hubSpokeAProbe.name),
	)
	for i := range hubProbes {
		steps = append(steps, rule(hubProbes[i].source, hubProbes[i].target, hubProbes[i].name))
	}
	for _, step := range steps {
		if output, err := l.exec(ctx, swanPeer, step...); err != nil {
			return fmt.Errorf("install strongSwan's clear-packet counters (%s): %w: %s", strings.Join(step, " "), err, output)
		}
	}
	return nil
}

// hubClearCount answers the clear packets that the counter with comment has seen.
func (l *scenarioLab) hubClearCount(ctx context.Context, comment string) (uint64, error) {
	output, err := l.exec(ctx, swanPeer, dfCounterCommand, "list", wordChain, dfCounterFamily, hubCounterTable, hubCounterChain)
	if err != nil {
		return 0, fmt.Errorf("read strongSwan's clear-packet counters: %w: %s", err, output)
	}
	return parseOuterDFCounter(output, comment)
}

// hubSpokeUp makes strongSwan initiate one spoke and waits until Ze's kernel holds the
// policies of its tunnel, whose far end is outer.
func (l *scenarioLab) hubSpokeUp(ctx context.Context, connection, child, outer string) error {
	if output, err := l.exec(ctx, swanPeer, cmdSwanctl, "--initiate", "--child", child); err != nil {
		return fmt.Errorf("strongSwan could not bring up %s: %w: %s", child, err, output)
	}
	if _, err := l.waitSwanIKE(ctx, connection); err != nil {
		return fmt.Errorf("%s: %w", connection, err)
	}
	return l.waitHubTunnel(ctx, outer, true)
}

// hubSpokeADown makes strongSwan end spoke A, which sends the Delete, and waits until
// Ze's kernel holds no policy of that tunnel.
func (l *scenarioLab) hubSpokeADown(ctx context.Context) error {
	if output, err := l.exec(ctx, swanPeer, cmdSwanctl, "--terminate", "--ike", hubSpokeAConnection); err != nil {
		return fmt.Errorf("strongSwan could not end %s: %w: %s", hubSpokeAConnection, err, output)
	}
	return l.waitHubTunnel(ctx, vipSecondClient, false)
}

// waitHubTunnel waits until Ze's kernel holds, or no longer holds, an outbound template
// toward outer.
func (l *scenarioLab) waitHubTunnel(ctx context.Context, outer string, held bool) error {
	var tb textbuf.Buffer
	template := tb.Str("tmpl src ").Str(zeIP).Str(" dst ").Str(outer).String()
	description := "Ze's tunnel policies toward " + outer
	if !held {
		description = "the removal of Ze's tunnel policies toward " + outer
	}
	_, err := l.waitOutput(ctx, zePeer, []string{"ip", xfrmCommand, ipWordPolicy}, xfrmWaitTimeout, description,
		func(output string) bool { return holdsTemplate(output, template) == held })
	return err
}

// holdsTemplate reports whether a line of an `ip xfrm policy` dump is template. The whole
// line is compared, so 172.28.0.8 is never read out of 172.28.0.80.
func holdsTemplate(output, template string) bool {
	for line := range strings.SplitSeq(output, "\n") {
		if strings.TrimSpace(line) == template {
			return true
		}
	}
	return false
}

// requireHubDelivery sends from spoke B to a network of the hub that no spoke has, and
// requires every echo on the WAN in the clear. Without it a zero in a later phase could
// come from a counter that sees nothing, from a Ze that does not forward, or from a Ze
// that drops whatever spoke B sends.
func (l *scenarioLab) requireHubDelivery(ctx context.Context) error {
	l.execQuiet(ctx, swanPeer, pingCommand(pingProbe{peer: swanPeer, target: hubPlainTarget, source: hubSpokeBInner}, hubEchoes)...)
	count, err := l.hubClearCount(ctx, hubDeliveryCounter)
	if err != nil {
		return err
	}
	if count != hubEchoes {
		return fmt.Errorf("the hub delivered %d of %d echoes from spoke B to %s, a network of its own side, so this run cannot judge a leak",
			count, hubEchoes, hubPlainTarget)
	}
	return nil
}

// hubPhase sends every probe to spoke A and records what became of each.
func (l *scenarioLab) hubPhase(ctx context.Context, phase string, tunnelUp bool) ([]hubSighting, error) {
	sightings := make([]hubSighting, 0, len(hubProbes))
	for i := range hubProbes {
		seen, err := l.hubSend(ctx, phase, &hubProbes[i], tunnelUp)
		if err != nil {
			return nil, err
		}
		sightings = append(sightings, seen)
	}
	return sightings, nil
}

// hubSend sends one probe and records what left in the clear and, with the tunnel up, whether
// Ze's SA toward the spoke of its target moved.
//
// An echo out of a tunnel must also move Ze's inbound SA of that tunnel. Otherwise it never
// reached Ze, and its absence on the WAN proves nothing.
func (l *scenarioLab) hubSend(ctx context.Context, phase string, probe *hubProbe, tunnelUp bool) (hubSighting, error) {
	clearBefore, err := l.hubClearCount(ctx, probe.name)
	if err != nil {
		return hubSighting{}, err
	}
	before, err := l.xfrmCounters(ctx, zePeer)
	if err != nil {
		return hubSighting{}, err
	}
	l.execQuiet(ctx, probe.peer, pingCommand(pingProbe{peer: probe.peer, target: probe.target, source: probe.source}, hubEchoes)...)
	clearAfter, err := l.hubClearCount(ctx, probe.name)
	if err != nil {
		return hubSighting{}, err
	}
	after, err := l.xfrmCounters(ctx, zePeer)
	if err != nil {
		return hubSighting{}, err
	}
	if probe.outOf != nil {
		if err := assertESPAdvanced(before, after, *probe.outOf); err != nil {
			return hubSighting{}, fmt.Errorf("%s: the echoes of %s never reached Ze: %w", phase, probe.name, err)
		}
	}
	seen := hubSighting{phase: phase, probe: probe.name, target: probe.target, tunnelUp: tunnelUp, clear: clearAfter - clearBefore}
	if tunnelUp {
		seen.carried = assertESPAdvanced(before, after, probe.into)
	}
	return seen, nil
}
