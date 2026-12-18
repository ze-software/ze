// Design: docs/architecture/testing/interop.md -- BFD session sharing over two addresses against FRR.
// Related: register_bfd_shared_addresses.go -- the scenario's checker and ze's second address.
// Related: check_bfd_profile_edit.go -- the FRR BFD JSON of one peer.
// RFC: standards/rfc/short/rfc5882.md Section 4.4
package bgp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/le/interoplab"
)

const (
	bfdSharedAddressesScenario = "bfd-shared-two-addresses-frr"

	// bfdSharedPinnedHost is the host number of ze's second address, the one
	// ze.conf pins the single-hop session to.
	bfdSharedPinnedHost uint8 = 249

	// bfdSharedRestarts is how often both FRR sessions are stopped and started
	// again after the first start, the two then competing for ze's one session.
	bfdSharedRestarts = 5

	// A start has settled once bfdSharedHoldProbes readings one second apart
	// show the same sessions and no transition, while the FRR session that is
	// Down sent at least bfdSharedIgnoredMin packets. FRR sends those about once
	// a second (bs_set_slow_timers, bfdd/bfd.c).
	bfdSharedHoldProbes           = 10
	bfdSharedIgnoredMin    uint64 = 5
	bfdSharedSettleTimeout        = 180 * time.Second
	bfdSharedStopTimeout          = 30 * time.Second

	// zeBFDHistoryMax is how many transitions `show bfd` keeps
	// (api.TransitionHistoryDepth).
	zeBFDHistoryMax = 8

	// The states ze and FRR print for a session.
	bfdSharedUp       = "up"
	bfdSharedDown     = "down"
	bfdSharedShutdown = "shutdown"
)

// zeSharedBFDSession is the part of one `show bfd` entry this checker reads.
type zeSharedBFDSession struct {
	Peer        string            `json:"peer"`
	Local       string            `json:"local"`
	State       string            `json:"state"`
	Refcount    int               `json:"refcount"`
	Transitions []zeBFDTransition `json:"transitions"`
}

// zeBFDTransition is one recorded state change of a ze session.
type zeBFDTransition struct {
	When string `json:"when"`
	From string `json:"from"`
	To   string `json:"to"`
}

// frrSharedBFDSession is one FRR session towards one ze address: its status, and
// the counters that say how often it came Up and went Down and how many Control
// packets it sent.
type frrSharedBFDSession struct {
	address          string
	status           string
	ups, downs, sent uint64
}

// bfdSharedReading is ze's one session and FRR's two, read one after another.
// frr holds the session to the pinned address first.
type bfdSharedReading struct {
	ze  zeSharedBFDSession
	frr [2]frrSharedBFDSession
}

// bfdSharedStart is what one start of the sessions cost: how often each side
// came Up and went Down from the reading before it to the reading it settled
// at, and how many BGP sessions FRR established meanwhile. A start without a
// flap has one Up on each side and, after the first, no new BGP session.
type bfdSharedStart struct {
	Start         int    `json:"start"`
	FRRUpTowards  string `json:"frr-up-towards"`
	ZeUps         int    `json:"ze-ups"`
	ZeDowns       int    `json:"ze-downs"`
	ZeHistoryLost bool   `json:"ze-history-lost"`
	FRRUps        uint64 `json:"frr-ups"`
	FRRDowns      uint64 `json:"frr-downs"`
	BGPSessions   uint64 `json:"bgp-sessions"`
}

// bfdSharedProof is the scenario's proof.json.
type bfdSharedProof struct {
	Scenario string           `json:"scenario"`
	Verdict  string           `json:"verdict"`
	Starts   []bfdSharedStart `json:"starts"`
}

// RFC 5882 Section 4.4
//
// checkBFDSharedAddresses proves that two ze clients of one neighbor, one
// pinned to ze's second address and one naming none, share one BFD session, and
// that the session stays Up while FRR runs a session to each of the two
// addresses. Only one of FRR's two can come Up. The other goes on sending Down
// with Your Discriminator zero, and a ze that took those packets would leave Up
// about once a second.
//
// What it relies on in FRR 10.7.1, bfdd:
//   - ptm_bfd_sess_find (bfd.c) finds a packet with Your Discriminator set by
//     bfd_id_lookup alone, so either FRR session can come Up although ze sends
//     every packet from the pinned address. The checker reads which one did.
//   - bfd_recv_cb (bfd_packet.c) drops a packet with Your Discriminator zero
//     while the session it selects is neither Down nor AdminDown.
//   - bfd_set_shutdown (bfd.c), reached from `shutdown` in a profile through
//     bfd_profile_update and bfd_session_apply, moves both sessions to AdminDown
//     and then both to Down, and keeps the counters.
//   - ptm_bfd_sess_up and ptm_bfd_sess_dn (bfd.c) count session_up and
//     session_down on a change of state only; __display_peer_counters_json
//     (bfdd_vty.c) prints them with control-packet-output.
//
// Judged: every start settles, and a settled session makes no transition on
// either side. Recorded in proof.json and not judged: the transitions of each
// start. Until ze is Up it takes the packets of both FRR sessions, so both can
// learn its discriminator and come Up, and ze answers the last it heard until
// one of them times out (RFC 5880 Section 6.8.6: a nonzero Your Discriminator
// "MUST be used to select the session"). Whether that costs a flap depends on
// the order the packets arrive in, so the count is a measurement.
func checkBFDSharedAddresses(ctx context.Context, check *interoplab.CheckContext) (resultErr error) {
	if !check.Network.IPv4.IsValid() {
		return errors.New(bfdSharedAddressesScenario + " has no selected IPv4 network")
	}
	directory, err := retainedProofDirectory(check)
	if err != nil {
		return err
	}
	proof := bfdSharedProof{Scenario: bfdSharedAddressesScenario}
	defer func() {
		proof.Verdict = verdictPassed
		if resultErr != nil {
			proof.Verdict = resultErr.Error()
		}
		data, writeErr := json.MarshalIndent(proof, "", "  ")
		if writeErr == nil {
			writeErr = os.WriteFile(filepath.Join(directory, "proof.json"), data, 0o600)
		}
		resultErr = errors.Join(resultErr, writeErr)
		if resultErr != nil {
			resultErr = fmt.Errorf("%w (retained proof: %s)", resultErr, directory)
		}
	}()

	var before bfdSharedReading
	var generation uint64
	for start := range bfdSharedRestarts + 1 {
		if start > 0 {
			if err := restartFRRSharedBFD(ctx, check); err != nil {
				return checkerFailure(ctx, check.Lab, bfdSharedAddressesScenario, 1, fmt.Errorf("start %d: %w", start, err))
			}
		}
		settled, err := waitBFDSharedSettled(ctx, check)
		if err != nil {
			return checkerFailure(ctx, check.Lab, bfdSharedAddressesScenario, 2, fmt.Errorf("start %d: %w", start, err))
		}
		counted, err := countBFDSharedStart(before, settled)
		if err != nil {
			return checkerFailure(ctx, check.Lab, bfdSharedAddressesScenario, 3, fmt.Errorf("start %d: %w", start, err))
		}
		established, err := queryFRRSessionGeneration(ctx, check.Lab, networkHostAddress(check.Network, zeHostNumber))
		if err != nil {
			return checkerFailure(ctx, check.Lab, bfdSharedAddressesScenario, 4, fmt.Errorf("start %d: %w", start, err))
		}
		counted.Start = start
		counted.BGPSessions = established - generation
		proof.Starts = append(proof.Starts, counted)
		before, generation = settled, established
	}
	return nil
}

// restartFRRSharedBFD stops both FRR sessions through the profile they share,
// waits until both sides have left Up, and starts them again together.
func restartFRRSharedBFD(ctx context.Context, check *interoplab.CheckContext) error {
	if err := setFRRBFDProfile(ctx, check.Lab, bfdSharedShutdown); err != nil {
		return err
	}
	_, _, err := interoplab.Wait(ctx, interoplab.WaitOptions{
		Timeout: bfdSharedStopTimeout, Interval: time.Second, Description: "both FRR BFD sessions shut down and ze's Down",
	}, func(probe context.Context) (bfdSharedReading, error) {
		return readBFDShared(probe, check)
	}, bfdSharedStopped)
	if err != nil {
		return err
	}
	return setFRRBFDProfile(ctx, check.Lab, "no "+bfdSharedShutdown)
}

// setFRRBFDProfile runs one command in the profile both FRR sessions use.
func setFRRBFDProfile(ctx context.Context, lab interoplab.CheckerLab, command string) error {
	result, err := lab.Exec(ctx, peerFRR, []string{
		cmdVtysh, "-c", frrConfigureTerminal, "-c", "bfd", "-c", "profile fast", "-c", command,
	}, nil)
	if err != nil {
		return fmt.Errorf("FRR bfd profile fast, %s: %w", command, err)
	}
	if result.ExitCode != 0 {
		return fmt.Errorf("FRR bfd profile fast, %s: vtysh exit %d: %s%s", command, result.ExitCode, result.Stdout, result.Stderr)
	}
	return nil
}

// waitBFDSharedSettled waits for a start to settle (bfdSharedHold) and answers
// the last reading of it.
func waitBFDSharedSettled(ctx context.Context, check *interoplab.CheckContext) (bfdSharedReading, error) {
	hold := bfdSharedHold{pinned: networkHostAddress(check.Network, bfdSharedPinnedHost)}
	settled, _, err := interoplab.Wait(ctx, interoplab.WaitOptions{
		Timeout: bfdSharedSettleTimeout, Interval: time.Second, Description: "the shared BFD session Up with one FRR session and steady",
	}, func(probe context.Context) (bfdSharedReading, error) {
		return readBFDShared(probe, check)
	}, hold.observe)
	if err != nil {
		return bfdSharedReading{}, errors.Join(err, hold.refusal)
	}
	return settled, nil
}

// readBFDShared reads ze's session to FRR and FRR's two sessions to ze.
func readBFDShared(ctx context.Context, check *interoplab.CheckContext) (bfdSharedReading, error) {
	sessions := zeCommand(zeShowBFDSessions)
	zeOutput, err := check.Lab.Query(ctx, "ze", sessions, queryEnvironment("ze", sessions))
	if err != nil {
		return bfdSharedReading{}, fmt.Errorf("read ze BFD sessions: %w", err)
	}
	peers, err := check.Lab.Query(ctx, peerFRR, []string{cmdVtysh, "-c", "show bfd peers json"}, nil)
	if err != nil {
		return bfdSharedReading{}, fmt.Errorf("read FRR BFD peers: %w", err)
	}
	counters, err := check.Lab.Query(ctx, peerFRR, []string{cmdVtysh, "-c", "show bfd peers counters json"}, nil)
	if err != nil {
		return bfdSharedReading{}, fmt.Errorf("read FRR BFD counters: %w", err)
	}
	var reading bfdSharedReading
	if reading.ze, err = parseZeSharedBFD(zeOutput, networkHostAddress(check.Network, frrHostNumber)); err != nil {
		return bfdSharedReading{}, err
	}
	for i, host := range []uint8{bfdSharedPinnedHost, zeHostNumber} {
		if reading.frr[i], err = parseFRRSharedBFD(peers, counters, networkHostAddress(check.Network, host)); err != nil {
			return bfdSharedReading{}, err
		}
	}
	return reading, nil
}

// parseZeSharedBFD answers ze's one session to neighbor from a `show bfd`
// answer. None, or a second one, is an error: the clients MUST share one (RFC
// 5882 Section 4.4).
func parseZeSharedBFD(output, neighbor string) (zeSharedBFDSession, error) {
	var sessions []zeSharedBFDSession
	if err := json.Unmarshal([]byte(output), &sessions); err != nil {
		return zeSharedBFDSession{}, fmt.Errorf("decode ze BFD sessions JSON: %w; output: %s", err, strings.TrimSpace(output))
	}
	sessions = slices.DeleteFunc(sessions, func(session zeSharedBFDSession) bool { return session.Peer != neighbor })
	if len(sessions) != 1 {
		return zeSharedBFDSession{}, fmt.Errorf("ze holds %d BFD sessions to %s, want 1: %s", len(sessions), neighbor, strings.TrimSpace(output))
	}
	return sessions[0], nil
}

// parseFRRSharedBFD answers FRR's session to address from its `show bfd peers
// json` and `show bfd peers counters json` answers. A field FRR did not print is
// an error, never a zero.
func parseFRRSharedBFD(peersOutput, countersOutput, address string) (frrSharedBFDSession, error) {
	var peers []struct {
		Peer   string `json:"peer"`
		Status string `json:"status"`
	}
	if err := json.Unmarshal([]byte(peersOutput), &peers); err != nil {
		return frrSharedBFDSession{}, fmt.Errorf("decode FRR BFD peers JSON: %w; output: %s", err, strings.TrimSpace(peersOutput))
	}
	var counters []struct {
		Peer          string  `json:"peer"`
		SessionUp     *uint64 `json:"session-up"`
		SessionDown   *uint64 `json:"session-down"`
		ControlOutput *uint64 `json:"control-packet-output"`
	}
	if err := json.Unmarshal([]byte(countersOutput), &counters); err != nil {
		return frrSharedBFDSession{}, fmt.Errorf("decode FRR BFD counters JSON: %w; output: %s", err, strings.TrimSpace(countersOutput))
	}
	session := frrSharedBFDSession{address: address}
	for _, peer := range peers {
		if peer.Peer == address {
			session.status = peer.Status
		}
	}
	if session.status == "" {
		return frrSharedBFDSession{}, fmt.Errorf("FRR printed no BFD status for peer %s: %s", address, strings.TrimSpace(peersOutput))
	}
	for _, peer := range counters {
		if peer.Peer != address {
			continue
		}
		for _, field := range []struct {
			name  string
			value *uint64
			into  *uint64
		}{
			{"session-up", peer.SessionUp, &session.ups},
			{"session-down", peer.SessionDown, &session.downs},
			{"control-packet-output", peer.ControlOutput, &session.sent},
		} {
			if field.value == nil {
				return frrSharedBFDSession{}, fmt.Errorf("FRR printed no %s for peer %s: %s", field.name, address, strings.TrimSpace(countersOutput))
			}
			*field.into = *field.value
		}
		return session, nil
	}
	return frrSharedBFDSession{}, fmt.Errorf("FRR printed no BFD counters for peer %s: %s", address, strings.TrimSpace(countersOutput))
}

// bfdSharedStopped reports whether both FRR sessions are shut down and ze's has
// left Up.
func bfdSharedStopped(reading bfdSharedReading) bool {
	for _, session := range reading.frr {
		if session.status != bfdSharedShutdown {
			return false
		}
	}
	return reading.ze.State == bfdSharedDown
}

// split answers the FRR session that is Up and the one that is Down, and refuses
// a reading that does not hold one of each.
func (r bfdSharedReading) split() (up, down frrSharedBFDSession, err error) {
	first, second := r.frr[0], r.frr[1]
	if first.status == bfdSharedUp && second.status == bfdSharedDown {
		return first, second, nil
	}
	if first.status == bfdSharedDown && second.status == bfdSharedUp {
		return second, first, nil
	}
	return up, down, fmt.Errorf("FRR's session to %s is %s and the one to %s is %s, want one up and one down",
		first.address, first.status, second.address, second.status)
}

// requireBFDSharedUp refuses a reading in which ze's session is not Up for both
// clients from the pinned address, with exactly one FRR session.
func requireBFDSharedUp(reading bfdSharedReading, pinned string) error {
	if reading.ze.State != bfdSharedUp {
		return fmt.Errorf("ze's session is %s, want up", reading.ze.State)
	}
	if reading.ze.Refcount != 2 {
		return fmt.Errorf("ze's session serves %d clients, want the pinned session and the BGP peer", reading.ze.Refcount)
	}
	if reading.ze.Local != pinned {
		return fmt.Errorf("ze's session sends from %s, want the pinned %s", reading.ze.Local, pinned)
	}
	_, _, err := reading.split()
	return err
}

// requireBFDSharedSteady refuses any transition between two readings, on ze's
// session or on either of FRR's.
func requireBFDSharedSteady(before, after bfdSharedReading) error {
	if !slices.Equal(before.ze.Transitions, after.ze.Transitions) {
		return fmt.Errorf("ze's session changed state while FRR's other session was Down: %v, then %v",
			before.ze.Transitions, after.ze.Transitions)
	}
	for i, was := range before.frr {
		is := after.frr[i]
		if [2]uint64{was.ups, was.downs} != [2]uint64{is.ups, is.downs} {
			return fmt.Errorf("FRR's session to %s changed state: up %d and down %d times, then %d and %d",
				was.address, was.ups, was.downs, is.ups, is.downs)
		}
	}
	return nil
}

// bfdSharedHold judges whether a start has settled, one reading at a time.
// refusal says why the last reading did not settle it.
type bfdSharedHold struct {
	pinned  string
	first   bfdSharedReading
	probes  int
	refusal error
}

// observe takes the next reading and reports whether the sessions have held for
// bfdSharedHoldProbes readings, with ze ignoring at least bfdSharedIgnoredMin
// packets of the FRR session that is Down.
func (h *bfdSharedHold) observe(reading bfdSharedReading) bool {
	if h.refusal = requireBFDSharedUp(reading, h.pinned); h.refusal != nil {
		h.probes = 0
		return false
	}
	if h.probes > 0 {
		if h.refusal = requireBFDSharedSteady(h.first, reading); h.refusal != nil {
			h.probes = 0
		}
	}
	if h.probes == 0 {
		h.first = reading
	}
	h.probes++
	if h.probes < bfdSharedHoldProbes {
		return false
	}
	_, was, err := h.first.split()
	if err != nil {
		h.refusal = err
		return false
	}
	_, is, err := reading.split()
	if err != nil {
		h.refusal = err
		return false
	}
	if is.sent-was.sent < bfdSharedIgnoredMin {
		h.refusal = fmt.Errorf("FRR's Down session to %s sent %d packets, want at least %d for ze to ignore",
			is.address, is.sent-was.sent, bfdSharedIgnoredMin)
		return false
	}
	return true
}

// countBFDSharedStart counts the transitions from before, the reading the last
// start settled at (the zero value for the first start), to after.
func countBFDSharedStart(before, after bfdSharedReading) (bfdSharedStart, error) {
	up, _, err := after.split()
	if err != nil {
		return bfdSharedStart{}, err
	}
	start := bfdSharedStart{FRRUpTowards: up.address}
	for i, was := range before.frr {
		is := after.frr[i]
		if is.ups < was.ups {
			return bfdSharedStart{}, fmt.Errorf("FRR's session-up for %s went from %d back to %d, so bfdd restarted", is.address, was.ups, is.ups)
		}
		if is.downs < was.downs {
			return bfdSharedStart{}, fmt.Errorf("FRR's session-down for %s went from %d back to %d, so bfdd restarted", is.address, was.downs, is.downs)
		}
		start.FRRUps += is.ups - was.ups
		start.FRRDowns += is.downs - was.downs
	}
	var since []zeBFDTransition
	since, start.ZeHistoryLost = zeTransitionsSince(before.ze.Transitions, after.ze.Transitions)
	for _, transition := range since {
		if transition.To == bfdSharedUp {
			start.ZeUps++
		}
		if transition.From == bfdSharedUp {
			start.ZeDowns++
		}
	}
	return start, nil
}

// zeTransitionsSince answers the transitions of after that came later than the
// last of before. ze keeps the last zeBFDHistoryMax, so lost is true when older
// ones may have left the list: the count is then a minimum.
func zeTransitionsSince(before, after []zeBFDTransition) (since []zeBFDTransition, lost bool) {
	if len(before) == 0 {
		return after, len(after) >= zeBFDHistoryMax
	}
	at := slices.Index(after, before[len(before)-1])
	if at < 0 {
		return after, true
	}
	return after[at+1:], false
}
