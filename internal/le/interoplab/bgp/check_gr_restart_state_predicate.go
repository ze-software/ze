// Design: docs/architecture/testing/interop.md -- what a neighbor reads in the OPEN of a restarted Ze, and what it then sends.
// Related: check_gr_restart_state.go -- the checker that collects the observations judged here.
// Related: check_gr_default_deferral_predicate.go -- the other judge of both directions of a capture.
// Related: check_gr_marker_order_predicate.go -- the messages, the bits and the tables this file builds on.
// RFC: standards/rfc/short/rfc4724.md -- Sections 3, 4.1 and 4.2, the Restart State bit and what the neighbor does with it.
package bgp

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/pcap"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	// grStatePromptly bounds the time between the OPEN of a neighbor and its
	// End-of-RIB when it waits for nobody. A neighbor that waits for Ze goes on for the
	// rest of its own wait, 240 seconds or more from its start (bird.conf, frr.conf), or
	// until Ze ends its wait. The 120 seconds of Ze run from the start of Ze and not from
	// this OPEN, so less than 120 can be left of them here. An End-of-RIB that comes only
	// then is refused by its order too: Ze has sent its own UPDATEs before it.
	grStatePromptly = 60 * time.Second

	// grStateDefaultBound is the default of `bgp update-delay max-delay` after a
	// restart, in seconds (docs/guide/graceful-restart.md).
	grStateDefaultBound = 120

	// grStateConverged is the word of `show bgp update-delay` for a wait that ended
	// because every awaited neighbor was done (updateDelayConverged, bgp reactor).
	grStateConverged = "converged"
)

// grStateOwn are the prefixes that the neighbor originates (frr.conf and bird.conf).
var grStateOwn = []netip.Prefix{netip.MustParsePrefix("10.90.1.0/24"), netip.MustParsePrefix("10.90.2.0/24")}

// grStateMessage is one BGP message with the time at which its last octet was captured.
type grStateMessage struct {
	grMarkerMessage
	at time.Time
}

// grStateSession is one TCP connection between Ze and a neighbor, both directions on the
// clock of the capture.
type grStateSession struct {
	ze, neighbor []grStateMessage
}

// decodeGRStateCapture reads the base64 text of a capture into its streams.
func decodeGRStateCapture(encoded string) ([]pcap.Stream, error) {
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(encoded))
	if err != nil {
		return nil, err
	}
	return reassembleGRMarker(raw)
}

// grStateSessionOf answers the one session of Ze with neighbor in streams: the one
// connection on which the neighbor sent an UPDATE. An End-of-RIB is one too, so a session
// that is up has it. A connection that lost a collision has none. Two sessions mean that
// one ended which the checker did not end.
func grStateSessionOf(streams []pcap.Stream, ze, neighbor netip.Addr) (grStateSession, error) {
	var session grStateSession
	found, connections := false, 0
	for index := range streams {
		stream := &streams[index]
		if stream.Flow.SourceAddr != neighbor {
			continue
		}
		if stream.Flow.TargetAddr != ze {
			continue
		}
		connections++
		received, err := grStateMessages(stream)
		if err != nil {
			return grStateSession{}, err
		}
		if !slices.ContainsFunc(received, isGRStateUpdate) {
			continue
		}
		if found {
			return grStateSession{}, fmt.Errorf("%s sent UPDATEs to ze on two connections, want one session", neighbor)
		}
		found = true
		session.neighbor = received
		reverse := stream.Flow.Reverse()
		at := slices.IndexFunc(streams, func(other pcap.Stream) bool { return other.Flow == reverse })
		if at < 0 {
			return grStateSession{}, fmt.Errorf("ze sent %s nothing on its session", neighbor)
		}
		if session.ze, err = grStateMessages(&streams[at]); err != nil {
			return grStateSession{}, err
		}
	}
	if !found {
		return grStateSession{}, fmt.Errorf("%s sent ze no UPDATE on any of %d connections", neighbor, connections)
	}
	for sender, messages := range map[string][]grStateMessage{"ze": session.ze, neighbor.String(): session.neighbor} {
		if len(messages) == 0 {
			return grStateSession{}, fmt.Errorf("%s sent no message on the session", sender)
		}
		if messages[0].kind != bgpOpen {
			return grStateSession{}, fmt.Errorf("the session starts with a message of type %d from %s, want its OPEN", messages[0].kind, sender)
		}
	}
	return session, nil
}

func grStateMessages(stream *pcap.Stream) ([]grStateMessage, error) {
	messages, err := grMarkerMessages(stream.Bytes)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", stream.Flow, err)
	}
	timed := make([]grStateMessage, 0, len(messages))
	for _, message := range messages {
		timed = append(timed, grStateMessage{grMarkerMessage: message, at: stream.TimestampAt(message.end)})
	}
	return timed, nil
}

func isGRStateUpdate(message grStateMessage) bool { return message.kind == bgpUpdate }

// firstGRStateUpdate answers when Ze sent its first UPDATE on the session, which can be
// its End-of-RIB. ok is false when it sent none.
func (s *grStateSession) firstGRStateUpdate() (at time.Time, ok bool) {
	index := slices.IndexFunc(s.ze, isGRStateUpdate)
	if index < 0 {
		return time.Time{}, false
	}
	return s.ze[index].at, true
}

// neighborEOR answers when the first End-of-RIB of the neighbor came, and the prefixes
// that it announced before it.
func (s *grStateSession) neighborEOR() (time.Time, map[netip.Prefix]bool, error) {
	announced := make(map[netip.Prefix]bool)
	for _, message := range s.neighbor {
		if message.kind != bgpUpdate {
			continue
		}
		if grMarkerIsEOR(message.body) {
			return message.at, announced, nil
		}
		update, err := parsedEmptyMPUpdate(message.body)
		if err != nil {
			return time.Time{}, nil, err
		}
		prefixes, err := grMarkerSection(update.nlri)
		if err != nil {
			return time.Time{}, nil, err
		}
		for _, prefix := range prefixes {
			announced[prefix] = true
		}
	}
	return time.Time{}, nil, fmt.Errorf("the neighbor sent no End-of-RIB after %d prefixes", len(announced))
}

// requireGRStateOpen judges both bits in the OPEN of Ze.
func requireGRStateOpen(session *grStateSession, want grMarkerRestartFlags) error {
	return requireGRMarkerOpen([]grMarkerMessage{session.ze[0].grMarkerMessage}, want)
}

// requireGRStateNeighborRestarted requires the Restart State bit and the Forwarding State
// bit of IPv4 unicast in the OPEN of the neighbor. A neighbor that was not started as a
// restarting router need not wait for Ze, so what it sends says nothing of the bit of Ze.
//
// The Restart State bit alone does not tell. FRR sets it for 120 seconds after any start.
// It sets the Forwarding State bit only when bgpd runs with -K, because no frr.conf here
// has `preserve-fw-state`. BIRD sets both only while it recovers from a start with -R
// (interop.md, Facts).
func requireGRStateNeighborRestarted(session *grStateSession) error {
	flags, err := grMarkerOpenFlags(session.neighbor[0].body)
	if err != nil {
		return fmt.Errorf("the OPEN of the neighbor: %w", err)
	}
	if !flags.restarted {
		return errors.New("the OPEN of the neighbor has the Restart State bit clear, so it did not start as a restarting router")
	}
	if !flags.forwarding {
		return errors.New("the OPEN of the neighbor has the Forwarding State bit clear for IPv4 unicast, so its -K or -R had no effect")
	}
	return nil
}

// requireGRStateNeighborFirst requires that the neighbor sent own and its End-of-RIB
// promptly, and before Ze sent any UPDATE. Ze has to hold its own back meanwhile, or this
// says nothing.
//
// RFC 4724 Section 3, on the Restart State bit: "When set (value 1), this bit indicates that the BGP speaker has restarted, and its peer MUST NOT wait for the End-of-RIB marker from the speaker before advertising routing information to the speaker."
func requireGRStateNeighborFirst(session *grStateSession, own []netip.Prefix) error {
	ended, announced, err := session.neighborEOR()
	if err != nil {
		return err
	}
	if err := requireGRMarkerPrefixes("the neighbor announced before its End-of-RIB", announced, own); err != nil {
		return err
	}
	if at, sent := session.firstGRStateUpdate(); sent {
		if at.Before(ended) {
			return fmt.Errorf("ze sent its first UPDATE %s before the End-of-RIB of the neighbor, which can have waited for it", ended.Sub(at))
		}
	}
	if took := ended.Sub(session.neighbor[0].at); took >= grStatePromptly {
		return fmt.Errorf("the End-of-RIB of the neighbor came %s after its OPEN, want less than %s: it waited", took, grStatePromptly)
	}
	return nil
}

// requireGRStateSilentEnd requires that neither side sent a NOTIFICATION. RFC 4724
// Section 4 keeps no route after one.
func requireGRStateSilentEnd(session *grStateSession) error {
	for sender, messages := range map[string][]grStateMessage{"ze": session.ze, "the neighbor": session.neighbor} {
		for _, message := range messages {
			if message.kind == bgpNotification {
				return fmt.Errorf("%s sent NOTIFICATION %x, which ends every retention", sender, message.body)
			}
		}
	}
	return nil
}

// grStateHold is what the checkers read of `show bgp update-delay`.
type grStateHold struct {
	Holding  *bool `json:"holding"`
	Default  *bool `json:"max-delay-default"`
	Seconds  *int  `json:"max-delay-seconds"`
	Expected *int  `json:"expected-peers"`
}

// requireGRStateHold requires that Ze still holds its advertisements back, for the
// default time, and waits for the number of neighbors in expected.
func requireGRStateHold(output string, expected int) error {
	var hold grStateHold
	if err := json.Unmarshal([]byte(output), &hold); err != nil {
		return fmt.Errorf("decode the answer of show bgp update-delay: %w", err)
	}
	if hold.Holding == nil {
		return fmt.Errorf("ze does not say whether it holds: %s", output)
	}
	if hold.Default == nil {
		return fmt.Errorf("ze does not say whether the bound is the default: %s", output)
	}
	if hold.Seconds == nil {
		return fmt.Errorf("ze does not say its bound: %s", output)
	}
	if hold.Expected == nil {
		return fmt.Errorf("ze does not say how many neighbors it waits for: %s", output)
	}
	if !*hold.Holding {
		return fmt.Errorf("ze holds nothing back after its restart: %s", output)
	}
	if !*hold.Default {
		return fmt.Errorf("the bound of ze is not the default one: %s", output)
	}
	if *hold.Seconds != grStateDefaultBound {
		return fmt.Errorf("the default bound of ze is %d seconds, want %d", *hold.Seconds, grStateDefaultBound)
	}
	if *hold.Expected != expected {
		return fmt.Errorf("ze waits for %d neighbors, want %d", *hold.Expected, expected)
	}
	return nil
}

// grStateRelease is what the checkers read of `show bgp update-delay` after the wait.
type grStateRelease struct {
	Holding  *bool   `json:"holding"`
	Released *bool   `json:"released"`
	Reason   *string `json:"reason"`
}

// requireGRStateReleased requires that Ze ended its wait because every awaited neighbor
// was done. Another reason means that a bound ended it.
func requireGRStateReleased(output string) error {
	var release grStateRelease
	if err := json.Unmarshal([]byte(output), &release); err != nil {
		return fmt.Errorf("decode the answer of show bgp update-delay: %w", err)
	}
	if release.Holding == nil {
		return fmt.Errorf("ze does not say whether it holds: %s", output)
	}
	if release.Released == nil {
		return fmt.Errorf("ze does not say whether its wait ended: %s", output)
	}
	if release.Reason == nil {
		return fmt.Errorf("ze does not say why its wait ended: %s", output)
	}
	if *release.Holding {
		return fmt.Errorf("ze still holds back: %s", output)
	}
	if !*release.Released {
		return fmt.Errorf("ze never ended a wait: %s", output)
	}
	if *release.Reason != grStateConverged {
		return fmt.Errorf("the wait of ze ended by %q, want %q: %s", *release.Reason, grStateConverged, output)
	}
	return nil
}

// requireGRStateRead compares the bits that a neighbor says it read with want.
func requireGRStateRead(got, want grMarkerRestartFlags) error {
	if got.restarted != want.restarted {
		return fmt.Errorf("the neighbor read the Restart State bit of ze as %t, want %t", got.restarted, want.restarted)
	}
	if got.forwarding != want.forwarding {
		return fmt.Errorf("the neighbor read the Forwarding State bit of ze for IPv4 unicast as %t, want %t", got.forwarding, want.forwarding)
	}
	return nil
}

// grStateFRRFlags reads the bits of the last OPEN of ze from FRR's `show bgp neighbor
// <ze> json`. A key that is missing is an error, never a clear bit.
func grStateFRRFlags(output, ze string) (grMarkerRestartFlags, error) {
	var neighbors map[string]struct {
		Restart struct {
			Restarted *bool `json:"rBit"`
			IPv4      struct {
				Forwarding *bool `json:"fBit"`
			} `json:"ipv4Unicast"`
		} `json:"gracefulRestartInfo"`
	}
	if err := json.Unmarshal([]byte(output), &neighbors); err != nil {
		return grMarkerRestartFlags{}, fmt.Errorf("decode FRR neighbor JSON: %w", err)
	}
	neighbor, found := neighbors[ze]
	if !found {
		return grMarkerRestartFlags{}, fmt.Errorf("FRR neighbor JSON holds no neighbor %s", ze)
	}
	if neighbor.Restart.Restarted == nil {
		return grMarkerRestartFlags{}, errors.New("FRR printed no rBit for ze")
	}
	if neighbor.Restart.IPv4.Forwarding == nil {
		return grMarkerRestartFlags{}, errors.New("FRR printed no fBit of IPv4 unicast for ze")
	}
	return grMarkerRestartFlags{restarted: *neighbor.Restart.Restarted, forwarding: *neighbor.Restart.IPv4.Forwarding}, nil
}

// grStateBIRDFlags reads the bits of the OPEN of ze from BIRD's `show protocols all`.
// BIRD prints them only while the session is up: under `Neighbor capabilities`, and there
// under `Graceful restart`, `Restart recovery` for the Restart State bit, and behind `AF
// preserved:` the families with a Forwarding State bit. `Local capabilities` has the same
// lines for BIRD itself.
func grStateBIRDFlags(output, _ string) (grMarkerRestartFlags, error) {
	_, neighbor, found := strings.Cut(output, "\n    Neighbor capabilities\n")
	if !found {
		return grMarkerRestartFlags{}, errors.New("BIRD printed no capabilities of ze")
	}
	_, restart, found := strings.Cut(neighbor, "      Graceful restart\n")
	if !found {
		return grMarkerRestartFlags{}, errors.New("BIRD read no Graceful Restart capability from ze")
	}
	var flags grMarkerRestartFlags
	supported := false
	for line := range strings.SplitSeq(restart, "\n") {
		detail, nested := strings.CutPrefix(line, "        ")
		if !nested {
			break // the next capability
		}
		name, families, _ := strings.Cut(detail, ":")
		switch name {
		case "Restart recovery":
			flags.restarted = true
		case "AF supported":
			supported = slices.Contains(strings.Fields(families), "ipv4")
		case "AF preserved":
			flags.forwarding = slices.Contains(strings.Fields(families), "ipv4")
		default: // Such as the Restart Time.
			continue
		}
	}
	if !supported {
		return grMarkerRestartFlags{}, errors.New("BIRD says that ze did not list IPv4 unicast for graceful restart")
	}
	return flags, nil
}

// grStateFRRTable answers the prefixes that FRR holds from ze beside grStateOwn.
func grStateFRRTable(output, ze string) (map[netip.Prefix]bool, error) {
	held, _, err := grMarkerFRRPaths(output, ze, grStateOwn)
	return held, err
}

// requireGRStateFRRStale requires that FRR marks each prefix of table stale.
func requireGRStateFRRStale(output, ze string, table []netip.Prefix) error {
	_, stale, err := grMarkerFRRPaths(output, ze, grStateOwn)
	if err != nil {
		return err
	}
	return requireGRMarkerPrefixes("FRR marks stale", stale, table)
}

// grStateBIRDTable answers the prefixes that BIRD holds from ze out of `birdc show
// route`. BIRD has to list grStateOwn, from its protocol `own`, in the same answer: that
// proves that the table was read when it holds none from ze.
func grStateBIRDTable(output, ze string) (map[netip.Prefix]bool, error) {
	var others textbuf.Buffer
	own := make(map[netip.Prefix]bool, len(grStateOwn))
	for line := range strings.SplitSeq(output, "\n") {
		fields := strings.Fields(line)
		if slices.Contains(fields, "[own") {
			prefix, err := netip.ParsePrefix(fields[0])
			if err != nil {
				return nil, fmt.Errorf("BIRD holds a second path of its own route: %s", line)
			}
			own[prefix] = true
			continue
		}
		others.Str(line).Byte('\n')
	}
	if err := requireGRMarkerPrefixes("BIRD originates", own, grStateOwn); err != nil {
		return nil, err
	}
	return grMarkerBIRDTable(others.String(), ze)
}
