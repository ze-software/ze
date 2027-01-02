// Design: docs/architecture/testing/interop.md -- "A spoke whose tunnel is down", the same counters during a restart
// Related: hubspoke.go -- the networks, the counters of clear packets, and hubSend
// Related: ipsec.go -- prepareScenario, which runs Ze under restartingZe here
// Related: checkers.go -- scenarioCheckers names the checker

package ipsec

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/le/interoplab"
)

const (
	// restartBackWait bounds the time from the command to a tunnel with other SAs. An engine
	// waits up to 5 seconds for the sign of the one before, and tries a refused step again
	// every 10.
	restartBackWait = 90 * time.Second

	// restartOSPFSPI is the SPI of the OSPFv3 entry, and restartAcquireSPI the one of an SA that
	// the kernel waits for. Neither is an SA of the tunnel.
	restartOSPFSPI    = "0x00000100"
	restartAcquireSPI = "0x00000000"

	// restartBetweenStates and restartBetweenPolicies are what the kernel held when no Ze ran.
	restartBetweenStates   = "/tmp/between-states"
	restartBetweenPolicies = "/tmp/between-policies"

	// restartTemplate is the template of Ze's outbound tunnel entry.
	restartTemplate = "tmpl src " + zeIP + " dst " + swanIP
)

// restartingZe is what systemd does for ze.service: it starts Ze again when Ze asks for that
// with its exit status (rpc.DaemonRestartExitStatus). Before, it writes down what the kernel
// holds, and waits long enough for packets to come. After any other end it keeps the container,
// and so the network namespace with the rules.
const restartingZe = `while :; do
ze start /etc/ze/ze.conf
status=$?
if [ "$status" -ne 75 ]; then break; fi
ip xfrm state > ` + restartBetweenStates + `
ip xfrm policy > ` + restartBetweenPolicies + `
sleep 3
done
echo "ze ended with status $status"
sleep 86400`

// restartProbes send to the network behind the tunnel: Ze itself, and a host of its LAN.
var restartProbes = []hubProbe{
	{name: "hub-itself", peer: zePeer, source: hubOwnInner, target: hubSpokeATarget, into: zeEncrypts},
	{name: "hub-lan-host", peer: swanPeer, source: hubLANInner, target: hubSpokeATarget, into: zeEncrypts},
}

// restartSighting is what happened during one restart.
type restartSighting struct {
	what string
	// clear is the packets that strongSwan's side of the WAN saw unencrypted.
	clear uint64
	// problems is everything else that went wrong. A nil one is none.
	problems []error
}

// checkPlannedRestartNoCleartextLeak proves that a restart of the plugin `ike`, and one of Ze,
// sends no packet of a tunnel in the clear. Two senders send ten packets a second each, from
// before the first restart to the end.
//
// Every restart runs before anything is judged, so a red carries both. At the end the control
// kills Ze and takes its rules out with `ze ipsec hold remove`: the same counter then has to see
// packets, so a zero before means that none was clear.
func checkPlannedRestartNoCleartextLeak(ctx context.Context, lab *scenarioLab) error {
	if err := lab.hubSpokeNetworks(ctx); err != nil {
		return err
	}
	if err := lab.installHubCounters(ctx); err != nil {
		return err
	}
	if err := lab.waitHubTunnel(ctx, swanIP, true); err != nil {
		return err
	}
	if err := lab.requireOSPFEntry(ctx); err != nil {
		return err
	}
	for i := range restartProbes {
		if err := lab.sendWithoutEnd(ctx, &restartProbes[i]); err != nil {
			return err
		}
	}

	plugin, err := lab.watchRestart(ctx, "ze request plugin restart ike", "request plugin restart ike")
	if err != nil {
		return err
	}
	plugin.problems = append(plugin.problems, lab.requireOSPFEntry(ctx))
	whole, err := lab.watchRestart(ctx, "ze request restart", "request restart")
	if err != nil {
		return err
	}
	whole.problems = append(whole.problems, lab.betweenTwoEngines(ctx))

	return errors.Join(judgeRestarts([]restartSighting{plugin, whole}), lab.requireClearWithoutRules(ctx))
}

// judgeRestarts refuses every clear packet and every other problem. It names all of them.
func judgeRestarts(sightings []restartSighting) error {
	if len(sightings) == 0 {
		return errors.New("no restart was observed, so nothing is proven")
	}
	var problems []error
	for i := range sightings {
		seen := &sightings[i]
		if seen.clear != 0 {
			problems = append(problems, fmt.Errorf("%s: %d packets for the tunnel crossed the WAN in the clear", seen.what, seen.clear))
		}
		for _, problem := range seen.problems {
			if problem != nil {
				problems = append(problems, fmt.Errorf("%s: %w", seen.what, problem))
			}
		}
	}
	return errors.Join(problems...)
}

// sendWithoutEnd sends ten echo requests a second in the background. Nobody answers them, so
// each has a ping of its own. The loop outlasts every wait of the check.
func (l *scenarioLab) sendWithoutEnd(ctx context.Context, probe *hubProbe) error {
	loop := `i=0; while [ $i -lt 6000 ]; do ping -c 1 -W 1 -I "$1" "$2" >/dev/null 2>&1 & i=$((i+1)); sleep 0.1; done`
	if err := l.check.Lab.ExecDetached(ctx, probe.peer, []string{"sh", "-c", loop, "sh", probe.source, probe.target}, nil); err != nil {
		return fmt.Errorf("start the packets of %s: %w", probe.name, err)
	}
	return nil
}

// restartClear answers the clear packets of both probes since the start.
func (l *scenarioLab) restartClear(ctx context.Context) (uint64, error) {
	var total uint64
	for i := range restartProbes {
		count, err := l.hubClearCount(ctx, restartProbes[i].name)
		if err != nil {
			return 0, err
		}
		total += count
	}
	return total, nil
}

// watchRestart runs command in the CLI of Ze and waits until Ze has a tunnel with other SAs that
// carries the packets of both senders. An error is one of the lab: what Ze does wrong is in
// the sighting, so that the clear packets are counted in any case.
func (l *scenarioLab) watchRestart(ctx context.Context, what, command string) (restartSighting, error) {
	seen := restartSighting{what: what}
	old, err := l.espSPIs(ctx, zePeer)
	if err != nil {
		return seen, err
	}
	before, err := l.restartClear(ctx)
	if err != nil {
		return seen, err
	}
	began := time.Now()
	if output, err := l.exec(ctx, zePeer, interoplab.ZeCLICommand(command)...); err != nil {
		return seen, fmt.Errorf("%s: %w: %s", what, err, output)
	}
	_, _, waited := interoplab.Wait(ctx, interoplab.WaitOptions{
		Timeout: restartBackWait, Interval: 200 * time.Millisecond, Description: "a tunnel with new SAs after " + what,
	}, func(probe context.Context) (map[string]struct{}, error) {
		return l.espSPIs(probe, zePeer)
	}, func(now map[string]struct{}) bool { return tunnelReplaced(old, now) })
	if waited != nil {
		seen.problems = append(seen.problems, waited)
	} else {
		var line textbuf.Buffer
		line.Str(what).Str(": the tunnel was back after ").Str(time.Since(began).Round(100 * time.Millisecond).String()).Byte('\n')
		os.Stderr.WriteString(line.String()) //nolint:errcheck // The time is for the reader of the run, and decides nothing.
		for i := range restartProbes {
			up, err := l.hubSend(ctx, what, &restartProbes[i], true)
			if err != nil {
				return seen, err
			}
			seen.problems = append(seen.problems, up.carried)
		}
	}
	after, err := l.restartClear(ctx)
	if err != nil {
		return seen, err
	}
	seen.clear = after - before
	return seen, nil
}

// tunnelSPIs answers how many SAs of spis are those of the tunnel.
func tunnelSPIs(spis map[string]struct{}) int {
	count := 0
	for spi := range spis {
		if spi != restartOSPFSPI && spi != restartAcquireSPI {
			count++
		}
	}
	return count
}

// tunnelReplaced reports whether now has both SAs of a tunnel and none of old.
func tunnelReplaced(old, now map[string]struct{}) bool {
	for spi := range now {
		if spi == restartOSPFSPI {
			continue
		}
		if spi == restartAcquireSPI {
			continue
		}
		if _, left := old[spi]; left {
			return false
		}
	}
	return tunnelSPIs(now) >= 2
}

// requireOSPFEntry refuses unless Ze's kernel holds the SA and a policy of OSPFv3 (protocol 89).
func (l *scenarioLab) requireOSPFEntry(ctx context.Context) error {
	_, err := l.waitOutput(ctx, zePeer, []string{"sh", "-c", "ip xfrm state; ip xfrm policy"}, xfrmWaitTimeout, "the IPsec entry of OSPFv3",
		func(output string) bool {
			if !strings.Contains(output, restartOSPFSPI) {
				return false
			}
			return strings.Contains(output, "proto 89") || strings.Contains(output, "proto ospf")
		})
	return err
}

// betweenTwoEngines judges what the kernel held when no Ze ran: the tunnel entry, and no SA.
func (l *scenarioLab) betweenTwoEngines(ctx context.Context) error {
	policies, err := l.exec(ctx, zePeer, "cat", restartBetweenPolicies)
	if err != nil {
		return fmt.Errorf("ze did not ask to be started again: %w", err)
	}
	states, err := l.exec(ctx, zePeer, "cat", restartBetweenStates)
	if err != nil {
		return err
	}
	return judgeBetween(policies, states)
}

func judgeBetween(policies, states string) error {
	var problems []error
	if !holdsTemplate(policies, restartTemplate) {
		problems = append(problems, fmt.Errorf("without an engine the kernel has no tunnel entry, so nothing drops the traffic:\n%s", interoplab.OutputExcerpt(policies)))
	}
	matches := espSPIPattern.FindAllStringSubmatch(states, -1)
	spis := make(map[string]struct{}, len(matches))
	for _, match := range matches {
		spis[match[1]] = struct{}{}
	}
	if count := tunnelSPIs(spis); count != 0 {
		problems = append(problems, fmt.Errorf("without an engine the kernel holds %d SAs of the tunnel, and their keys", count))
	}
	return errors.Join(problems...)
}

// requireClearWithoutRules is the control: Ze is killed, its rules go with the command, and the
// counter has to see packets.
func (l *scenarioLab) requireClearWithoutRules(ctx context.Context) error {
	kill := `pkill -9 -f "^ze start" && while pgrep -f "^ze start" >/dev/null; do sleep 0.1; done`
	if output, err := l.exec(ctx, zePeer, "sh", "-c", kill); err != nil {
		return fmt.Errorf("the control: kill ze: %w: %s", err, output)
	}
	if output, err := l.exec(ctx, zePeer, "ze", "ipsec", "hold", "remove"); err != nil {
		return fmt.Errorf("the control: ze ipsec hold remove: %w: %s", err, output)
	}
	before, err := l.restartClear(ctx)
	if err != nil {
		return err
	}
	_, _, err = interoplab.Wait(ctx, interoplab.WaitOptions{
		Timeout: 10 * time.Second, Interval: time.Second,
		Description: "clear packets once the rules are out (the control: without them this run cannot judge a leak)",
	}, l.restartClear, func(now uint64) bool { return now > before })
	return err
}
