// Design: docs/architecture/testing/interop.md -- a peer waits for its IRR list against FRR and BIRD.
// Related: check_filter_data_wait_wire.go -- the predicates that judge the captures.
// Related: check_filter_data_wait_predicate.go -- the predicates that judge what Ze and the daemons print.
// Related: prepare_filter_data_wait.go -- starts the first capture before Ze.
// Related: prepare_registry_servers.go -- the IRR server this checker pauses and stops.
// Related: register_filter_data_wait.go -- registers both scenarios.
package bgp

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/le/interoplab"
)

const (
	scenarioFilterDataWaitFRR  = "bgp-filter-data-wait-frr"
	scenarioFilterDataWaitBIRD = "bgp-filter-data-wait-bird"

	// The sets, AS numbers and prefixes are those `le mock irr` serves and the
	// daemon configurations announce. filterWaitOutside is in neither list.
	filterWaitConfiguredSet    = "AS-V4ONLY"
	filterWaitConfiguredInside = "192.0.2.0/24"
	filterWaitMemberSet        = "AS65004"
	filterWaitMemberInside     = "203.0.113.0/24"
	filterWaitOutside          = "198.51.100.0/24"

	// filterWaitBIRDMemberHost is the second address of the BIRD container,
	// from which its member session connects.
	filterWaitBIRDMemberHost = uint8(24)

	filterWaitTimeout = 60 * time.Second
	// filterWaitSlowTimeout ends the pause of the IRR server before Ze gives
	// up on its query, which it does after 10 seconds.
	filterWaitSlowTimeout = 9 * time.Second
)

// One capture for each phase, so each verdict reads only its own traffic.
var (
	filterWaitFastCapture        = filterWaitCapture("fast")
	filterWaitSlowCapture        = filterWaitCapture("slow")
	filterWaitUnreachableCapture = filterWaitCapture("unreachable")
)

func filterWaitCapture(phase string) packetCapture {
	return packetCapture{base: "/tmp/filter-data-wait-" + phase, filter: "ip and (tcp port 179 or tcp port 4343)", seconds: 240, packets: delayOpenPacketLimit}
}

// filterWaitPeer is one session of the scenario, and the commands its daemon
// takes for it.
type filterWaitPeer struct {
	container   string
	host        uint8
	set, inside string
	// irr names the set to `update irr` and `clear irr`.
	irr string
	// hold shuts the session down administratively, and release lifts that.
	hold, release, show []string
}

// filterWaitDaemon is what differs between FRR and BIRD. The first peer is the
// one Ze configures, the second is the listen-range member.
type filterWaitDaemon struct {
	peers func(ze string) [2]filterWaitPeer
	// state reads the session state from the answer of a peer's show command.
	state func(output, ze string) (string, error)
}

var filterWaitFRR = filterWaitDaemon{
	peers: func(ze string) [2]filterWaitPeer {
		session := func(peer filterWaitPeer, router string) filterWaitPeer {
			configure := func(line string) []string {
				return []string{cmdVtysh, "-c", frrConfigureTerminal, "-c", router, "-c", line}
			}
			shutdown := "neighbor " + ze + " shutdown"
			peer.hold, peer.release = configure(shutdown), configure("no "+shutdown)
			peer.show = []string{cmdVtysh, "-c", "show bgp neighbor " + ze + " json"}
			return peer
		}
		return [2]filterWaitPeer{
			session(filterWaitPeer{container: peerFRR, host: frrHostNumber, set: filterWaitConfiguredSet, inside: filterWaitConfiguredInside, irr: "as-set " + filterWaitConfiguredSet}, "router bgp 65001"),
			session(filterWaitPeer{container: peerFRRSink, host: extendedSinkHost, set: filterWaitMemberSet, inside: filterWaitMemberInside, irr: "asn 65004"}, "router bgp 65004"),
		}
	},
	state: filterWaitFRRState,
}

var filterWaitBIRD = filterWaitDaemon{
	peers: func(string) [2]filterWaitPeer {
		session := func(peer filterWaitPeer, protocol string) filterWaitPeer {
			peer.hold, peer.release = []string{cmdBirdc, "disable " + protocol}, []string{cmdBirdc, "enable " + protocol}
			peer.show = []string{cmdBirdc, "show protocols all " + protocol}
			return peer
		}
		return [2]filterWaitPeer{
			session(filterWaitPeer{container: peerBIRD, host: 4, set: filterWaitConfiguredSet, inside: filterWaitConfiguredInside, irr: "as-set " + filterWaitConfiguredSet}, "ze_configured"),
			session(filterWaitPeer{container: peerBIRD, host: filterWaitBIRDMemberHost, set: filterWaitMemberSet, inside: filterWaitMemberInside, irr: "asn 65004"}, "ze_member"),
		}
	},
	state: filterWaitBIRDState,
}

// filterWaitRun is one run of the scenario against one daemon.
type filterWaitRun struct {
	check     *interoplab.CheckContext
	daemon    filterWaitDaemon
	peers     [2]filterWaitPeer
	ze        string
	directory string
	// eorBefore holds, by peer address, the End-of-RIB count Ze showed while
	// the session was down, because the count runs on across sessions.
	eorBefore map[string]uint32
	// evidence is written to proof.json with the verdict.
	evidence map[string]any
}

func checkFilterDataWaitFRR(ctx context.Context, check *interoplab.CheckContext) error {
	return checkFilterDataWait(ctx, check, filterWaitFRR)
}

func checkFilterDataWaitBIRD(ctx context.Context, check *interoplab.CheckContext) error {
	return checkFilterDataWait(ctx, check, filterWaitBIRD)
}

// checkFilterDataWait takes a configured peer and a listen-range member through
// a fast, a slow and an unreachable IRR server. Each phase keeps its capture.
func checkFilterDataWait(ctx context.Context, check *interoplab.CheckContext, daemon filterWaitDaemon) (resultErr error) {
	if !check.Network.IPv4.IsValid() {
		return errors.New("the filter-data wait scenario has no selected IPv4 network")
	}
	directory, err := retainedProofDirectory(check)
	if err != nil {
		return err
	}
	ze := networkHostAddress(check.Network, 2)
	run := &filterWaitRun{check: check, daemon: daemon, peers: daemon.peers(ze), ze: ze, directory: directory, eorBefore: make(map[string]uint32), evidence: make(map[string]any)}
	defer func() { resultErr = run.retain(resultErr) }()

	if err := run.phase(ctx, filterWaitFastCapture, run.fast, requireFilterWaitFast); err != nil {
		return err
	}
	if err := run.phase(ctx, filterWaitSlowCapture, run.slow, requireFilterWaitSlow); err != nil {
		return err
	}
	return run.phase(ctx, filterWaitUnreachableCapture, run.unreachable, requireFilterWaitUnreachable)
}

// retain writes the verdict beside the captures.
func (run *filterWaitRun) retain(result error) error {
	verdict := verdictPassed
	if result != nil {
		verdict = result.Error()
	}
	data, err := json.MarshalIndent(map[string]any{
		evidenceKeyScenario: run.check.Source.Name, evidenceKeyNetwork: run.check.Network,
		evidenceKeyVerdict: verdict, evidenceKeyEvidence: run.evidence,
	}, "", "  ")
	if err == nil {
		err = os.WriteFile(filepath.Join(run.directory, "proof.json"), data, 0o600)
	}
	if result = errors.Join(result, err); result != nil {
		return fmt.Errorf("%w (retained proof: %s)", result, run.directory)
	}
	return nil
}

// phase runs act, then ends and retains the capture whether act passed or not,
// and judges the whole capture for each peer.
func (run *filterWaitRun) phase(ctx context.Context, capture packetCapture, act func(context.Context) error, judge func(filterWaitWire, netip.Addr, string) error) error {
	actErr := act(ctx)
	finishing, cancel := context.WithTimeout(context.WithoutCancel(ctx), 20*time.Second)
	defer cancel()
	wire, err := run.finish(finishing, capture)
	err = errors.Join(actErr, err)
	if err == nil {
		err = run.eachPeer(func(address netip.Addr, set string) error { return judge(wire, address, set) })
	}
	if err != nil {
		return fmt.Errorf("%s: %w", filepath.Base(capture.base), err)
	}
	return nil
}

func (run *filterWaitRun) eachPeer(judge func(address netip.Addr, set string) error) error {
	for _, peer := range run.peers {
		address, err := netip.ParseAddr(run.address(peer))
		if err != nil {
			return err
		}
		if err := judge(address, peer.set); err != nil {
			return err
		}
	}
	return nil
}

func (run *filterWaitRun) start(ctx context.Context, capture packetCapture) error {
	script, err := capture.command()
	if err != nil {
		return err
	}
	if err := run.check.Lab.ExecDetached(ctx, "ze", []string{"sh", "-c", script}, nil); err != nil {
		return err
	}
	return capture.waitActivated(ctx, run.check.Lab)
}

// finish stops the capture, retains it, and answers it only when tcpdump lost
// no packet.
func (run *filterWaitRun) finish(ctx context.Context, capture packetCapture) (filterWaitWire, error) {
	lab := run.check.Lab
	if err := run.exec(ctx, "ze", stopPacketCaptureCommand()); err != nil {
		return filterWaitWire{}, err
	}
	if err := capture.waitCompleted(ctx, lab, "ze", "0", 5*time.Second); err != nil {
		return filterWaitWire{}, err
	}
	encoded, err := lab.Query(ctx, "ze", []string{cmdBase64, capture.file()}, nil)
	if err != nil {
		return filterWaitWire{}, err
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(encoded))
	if err != nil {
		return filterWaitWire{}, err
	}
	if err := os.WriteFile(filepath.Join(run.directory, filepath.Base(capture.file())), raw, 0o600); err != nil {
		return filterWaitWire{}, err
	}
	log, err := lab.Query(ctx, "ze", []string{cmdCat, capture.log()}, nil)
	if err != nil {
		return filterWaitWire{}, err
	}
	captured, err := packetCaptureComplete(log, capture.packets)
	if err != nil {
		return filterWaitWire{}, err
	}
	wire, err := run.decode(encoded)
	if err != nil {
		return filterWaitWire{}, err
	}
	if wire.packets != captured {
		return filterWaitWire{}, fmt.Errorf("the capture file holds %d packets and tcpdump captured %d", wire.packets, captured)
	}
	return wire, nil
}

func (run *filterWaitRun) decode(encoded string) (filterWaitWire, error) {
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(encoded))
	if err != nil {
		return filterWaitWire{}, err
	}
	ze, err := netip.ParseAddr(run.ze)
	if err != nil {
		return filterWaitWire{}, err
	}
	return decodeFilterWaitWire(raw, ze)
}

func (run *filterWaitRun) address(peer filterWaitPeer) string {
	return networkHostAddress(run.check.Network, peer.host)
}

// exec runs command in a container and refuses a failure of it.
func (run *filterWaitRun) exec(ctx context.Context, container string, command []string) error {
	result, err := run.check.Lab.Exec(ctx, container, command, queryEnvironment(container, command))
	if err != nil {
		return err
	}
	if result.ExitCode != 0 {
		return fmt.Errorf("%s in %s failed: exit=%d stdout=%q stderr=%q", strings.Join(command, " "), container, result.ExitCode, result.Stdout, result.Stderr)
	}
	return nil
}

// wait asks container for command until judge accepts the answer. A timeout
// carries judge's last verdict.
func (run *filterWaitRun) wait(ctx context.Context, container string, command []string, timeout time.Duration, description string, judge func(string) error) error {
	var verdict error
	_, _, err := interoplab.Wait(ctx, interoplab.WaitOptions{Timeout: timeout, Interval: time.Second, Description: description}, func(probe context.Context) (string, error) {
		return run.check.Lab.Query(probe, container, command, queryEnvironment(container, command))
	}, func(output string) bool {
		verdict = judge(output)
		return verdict == nil
	})
	if err == nil {
		return nil
	}
	if verdict != nil {
		return fmt.Errorf("%w (last verdict: %w)", err, verdict)
	}
	return err
}

// waitWire polls the running capture until judge accepts it.
func (run *filterWaitRun) waitWire(ctx context.Context, capture packetCapture, timeout time.Duration, description string, judge func(filterWaitWire) error) error {
	return run.wait(ctx, "ze", []string{cmdBase64, capture.file()}, timeout, description, func(encoded string) error {
		wire, err := run.decode(encoded)
		if err != nil {
			return err
		}
		return judge(wire)
	})
}

// waitSession waits until the daemon's own answer says the session of peer is
// Established, or is not.
func (run *filterWaitRun) waitSession(ctx context.Context, peer filterWaitPeer, established bool) error {
	address := run.address(peer)
	return run.wait(ctx, peer.container, peer.show, filterWaitTimeout, "the daemon's session state of "+address, func(output string) error {
		state, err := run.daemon.state(output, run.ze)
		if err != nil {
			return err
		}
		if (state == stateEstablished) != established {
			return fmt.Errorf("the daemon's session of %s is %q, want established %t", address, state, established)
		}
		return nil
	})
}

// waitUp waits until both sessions are Established on both sides, then requires
// that Ze accepted the route inside each list and refused the one outside.
func (run *filterWaitRun) waitUp(ctx context.Context, capture packetCapture) error {
	for _, peer := range run.peers {
		if err := run.waitSession(ctx, peer, true); err != nil {
			return err
		}
		if err := waitZePeerState(ctx, run.check.Lab, run.address(peer), filterWaitTimeout); err != nil {
			return err
		}
		if err := run.requireFiltered(ctx, capture, peer); err != nil {
			return err
		}
	}
	return nil
}

func (run *filterWaitRun) requireFiltered(ctx context.Context, capture packetCapture, peer filterWaitPeer) error {
	address, err := netip.ParseAddr(run.address(peer))
	if err != nil {
		return err
	}
	inside, err := netip.ParsePrefix(peer.inside)
	if err != nil {
		return err
	}
	outside, err := netip.ParsePrefix(filterWaitOutside)
	if err != nil {
		return err
	}
	var needsEndOfRIB bool
	err = run.waitWire(ctx, capture, filterWaitTimeout, "both routes of "+address.String()+" on the wire", func(wire filterWaitWire) error {
		var announceErr error
		needsEndOfRIB, announceErr = filterWaitAnnounced(wire.bgp, address, inside, outside)
		return announceErr
	})
	if err != nil {
		return err
	}
	if needsEndOfRIB {
		err := run.wait(ctx, "ze", zeCommand("show bgp peer"), filterWaitTimeout, "ze received End-of-RIB from "+address.String(), func(output string) error {
			count, err := filterWaitEORCount(output, address.String())
			if err != nil {
				return err
			}
			if before := run.eorBefore[address.String()]; count <= before {
				return fmt.Errorf("ze counts %d End-of-RIB from %s, and counted %d before this session", count, address, before)
			}
			return nil
		})
		if err != nil {
			return err
		}
	}
	var refused error
	err = run.wait(ctx, "ze", zeCommand("show rib bgp | received"), filterWaitTimeout, "ze holds "+peer.inside+" from "+address.String(), func(output string) error {
		var tableErr error
		refused, tableErr = judgeFilterWaitTable(output, address.String(), peer.inside, filterWaitOutside)
		return tableErr
	})
	return errors.Join(err, refused)
}

// waitReason waits until the configured peer shows why it waits.
func (run *filterWaitRun) waitReason(ctx context.Context, details ...string) error {
	address := run.address(run.peers[0])
	return run.wait(ctx, "ze", zeCommand("show bgp peer"), filterWaitTimeout, "ze shows why "+address+" waits", func(output string) error {
		run.evidence["last waiting peer rows"] = output
		return requireFilterWaitReason(output, address, details...)
	})
}

// withdrawLists shuts both sessions on the daemon's side, then removes both
// stored lists, so that the next connection finds none.
func (run *filterWaitRun) withdrawLists(ctx context.Context) error {
	for _, peer := range run.peers {
		if err := run.exec(ctx, peer.container, peer.hold); err != nil {
			return err
		}
		if err := run.waitSession(ctx, peer, false); err != nil {
			return err
		}
	}
	command := zeCommand("show bgp peer")
	rows, err := run.check.Lab.Query(ctx, "ze", command, queryEnvironment("ze", command))
	if err != nil {
		return err
	}
	for _, peer := range run.peers {
		if run.eorBefore[run.address(peer)], err = filterWaitEORCount(rows, run.address(peer)); err != nil {
			return err
		}
		if err := run.exec(ctx, "ze", zeCommand("clear irr "+peer.irr)); err != nil {
			return err
		}
	}
	return run.waitReason(ctx, filterWaitConfiguredSet)
}

func (run *filterWaitRun) release(ctx context.Context) error {
	for _, peer := range run.peers {
		if err := run.exec(ctx, peer.container, peer.release); err != nil {
			return err
		}
	}
	return nil
}

// fast finds the IRR server answering at once: both sessions come up and work.
func (run *filterWaitRun) fast(ctx context.Context) error {
	return run.waitUp(ctx, filterWaitFastCapture)
}

// slow pauses the IRR server: its kernel still takes the connection and the
// query, and nothing answers. The pause ends on what the wire shows, once Ze
// closed a connection of each peer and the peer came back.
func (run *filterWaitRun) slow(ctx context.Context) error {
	if err := run.withdrawLists(ctx); err != nil {
		return err
	}
	if err := run.start(ctx, filterWaitSlowCapture); err != nil {
		return err
	}
	if err := run.check.Lab.Pause(ctx, peerIRR); err != nil {
		return err
	}
	held := run.holdWhilePaused(ctx)
	if err := errors.Join(held, run.check.Lab.Unpause(context.WithoutCancel(ctx), peerIRR)); err != nil {
		return err
	}
	return run.waitUp(ctx, filterWaitSlowCapture)
}

func (run *filterWaitRun) holdWhilePaused(ctx context.Context) error {
	if err := run.release(ctx); err != nil {
		return err
	}
	for _, peer := range run.peers {
		command := zeCommand("update irr " + peer.irr)
		if err := run.check.Lab.ExecDetached(ctx, "ze", command, queryEnvironment("ze", command)); err != nil {
			return err
		}
	}
	return run.waitWire(ctx, filterWaitSlowCapture, filterWaitSlowTimeout, "ze closed a held connection of each peer, and each came back", func(wire filterWaitWire) error {
		if len(wire.irr) == 0 {
			return errors.New("ze asked the paused IRR server nothing yet")
		}
		return run.eachPeer(func(address netip.Addr, _ string) error {
			return requireFilterWaitCycle(wire.bgp, address, wire.irr[0].asked, time.Time{})
		})
	})
}

// unreachable stops the IRR server. The daemons keep connecting, no session
// comes up, and Ze says why.
func (run *filterWaitRun) unreachable(ctx context.Context) error {
	lab := run.check.Lab
	if err := run.withdrawLists(ctx); err != nil {
		return err
	}
	if err := lab.Stop(ctx, peerIRR, 1); err != nil {
		return err
	}
	if err := run.start(ctx, filterWaitUnreachableCapture); err != nil {
		return err
	}
	if err := run.release(ctx); err != nil {
		return err
	}
	for _, peer := range run.peers {
		command := zeCommand("update irr " + peer.irr)
		// With the server stopped Ze refuses the update, and Exec answers that
		// refusal as an error. Any other end of the command fails the phase.
		result, err := lab.Exec(ctx, "ze", command, queryEnvironment("ze", command))
		run.evidence["update irr "+peer.irr+" with the server stopped"] = result
		if err == nil {
			return fmt.Errorf("ze reports that update irr %s worked with the IRR server stopped", peer.irr)
		}
		if _, refused := interoplab.ExecExitCode(err); !refused {
			return err
		}
	}
	if err := run.waitReason(ctx, filterWaitConfiguredSet, "did not answer", "update irr as-set "+filterWaitConfiguredSet); err != nil {
		return err
	}
	err := run.waitWire(ctx, filterWaitUnreachableCapture, filterWaitTimeout, "each peer was held and closed twice, and came back", func(wire filterWaitWire) error {
		return run.eachPeer(func(address netip.Addr, set string) error {
			return requireFilterWaitUnreachable(wire, address, set)
		})
	})
	if err != nil {
		return err
	}
	for _, peer := range run.peers {
		if err := run.waitSession(ctx, peer, false); err != nil {
			return err
		}
	}
	return nil
}
