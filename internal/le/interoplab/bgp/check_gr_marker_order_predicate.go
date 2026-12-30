// Design: docs/architecture/testing/interop.md -- what Ze sent its helper around a planned restart, and what the helper kept.
// Related: check_gr_marker_order.go -- the checker that collects the observations judged here.
// Related: speaker_gr_marker.go -- the table of the source and the record of the sink.
// RFC: standards/rfc/short/rfc4724.md -- Sections 2, 3 and 4, the marker, the two bits and the stale routes.
package bgp

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/core/pcap"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const grMarkerBGPPort = 179

// grMarkerMessage is one BGP message. end is the offset of its last octet in the stream.
type grMarkerMessage struct {
	kind byte
	body []byte
	end  int
}

// reassembleGRMarker answers the BGP streams of a capture, one for each direction of a
// connection. A capture with a gap, or with a packet it cannot read, is refused: it
// cannot prove what nobody sent.
func reassembleGRMarker(raw []byte) ([]pcap.Stream, error) {
	streams, report, err := pcap.Reassemble(bytes.NewReader(raw), grMarkerBGPPort)
	if err != nil {
		return nil, err
	}
	if len(report.Gaps)+len(report.Truncated)+report.RecordsDropped+report.RecordsSkipped != 0 {
		return nil, fmt.Errorf("incomplete capture: %s", report.String())
	}
	return streams, nil
}

// decodeGRMarkerWire answers the messages that Ze sent to helper, one list for each TCP
// connection, in the order of the TCP sequence numbers.
func decodeGRMarkerWire(raw []byte, ze, helper netip.Addr) ([][]grMarkerMessage, error) {
	streams, err := reassembleGRMarker(raw)
	if err != nil {
		return nil, err
	}
	var connections [][]grMarkerMessage
	for index := range streams {
		stream := &streams[index]
		if stream.Flow.SourceAddr != ze {
			continue
		}
		if stream.Flow.TargetAddr != helper {
			continue
		}
		messages, err := grMarkerMessages(stream.Bytes)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", stream.Flow, err)
		}
		connections = append(connections, messages)
	}
	return connections, nil
}

func grMarkerMessages(stream []byte) ([]grMarkerMessage, error) {
	var messages []grMarkerMessage
	for rest := stream; len(rest) > 0; {
		if len(rest) < bgpHeaderLength {
			return nil, errors.New("the capture ends inside a BGP header")
		}
		length, err := validateSpeakerMessageHeader(rest[:bgpHeaderLength])
		if err != nil {
			return nil, err
		}
		if length > len(rest) {
			return nil, errors.New("the capture ends inside a BGP message")
		}
		messages = append(messages, grMarkerMessage{
			kind: rest[18], body: rest[bgpHeaderLength:length], end: len(stream) - len(rest) + length - 1,
		})
		rest = rest[length:]
	}
	return messages, nil
}

// grMarkerSession answers the messages of the one session in connections. A connection
// that never carried an UPDATE of Ze lost a collision or was refused. Two sessions in
// one capture mean that one ended which the checker did not end.
func grMarkerSession(connections [][]grMarkerMessage) ([]grMarkerMessage, error) {
	var session []grMarkerMessage
	for _, messages := range connections {
		if !slices.ContainsFunc(messages, func(message grMarkerMessage) bool { return message.kind == bgpUpdate }) {
			continue
		}
		if session != nil {
			return nil, errors.New("ze sent UPDATEs to the helper on two connections, want one session")
		}
		session = messages
	}
	if session == nil {
		return nil, fmt.Errorf("ze sent the helper no UPDATE on any of %d connections", len(connections))
	}
	if session[0].kind != bgpOpen {
		return nil, fmt.Errorf("the session of the helper starts with a message of type %d, want the OPEN of ze", session[0].kind)
	}
	return session, nil
}

// grMarkerRestartFlags is what code 64 of one OPEN says of a restart: the Restart State
// bit, and the Forwarding State bit of IPv4 unicast.
type grMarkerRestartFlags struct {
	restarted, forwarding bool
}

// grMarkerOpenFlags reads both bits of an OPEN. An OPEN with no code 64, or one that
// does not list the family, is an error and never a clear bit.
//
// RFC 4724 Section 3: Restart Flags:4 bits (R is the first), Restart Time:12 bits, then
// for each family AFI:2 SAFI:1 flags:1 (F is the first bit).
func grMarkerOpenFlags(body []byte) (grMarkerRestartFlags, error) {
	value, found, err := grMarkerOpenCapability(body, 64)
	if err != nil {
		return grMarkerRestartFlags{}, err
	}
	if !found {
		return grMarkerRestartFlags{}, errors.New("the OPEN has no Graceful Restart capability")
	}
	return grMarkerCapabilityFlags(value)
}

// grMarkerOpenCapability answers the value of the first capability of an OPEN with code.
// found is false when the OPEN has none.
func grMarkerOpenCapability(body []byte, code byte) (value []byte, found bool, err error) {
	if err := validateSpeakerOpen(body); err != nil {
		return nil, false, err
	}
	// validateSpeakerOpen proved the framing of the parameters and the capabilities.
	for parameters := body[10:]; len(parameters) > 0; parameters = parameters[2+int(parameters[1]):] {
		if parameters[0] != 2 {
			continue
		}
		capabilities := parameters[2 : 2+int(parameters[1])]
		for ; len(capabilities) > 0; capabilities = capabilities[2+int(capabilities[1]):] {
			if capabilities[0] == code {
				return capabilities[2 : 2+int(capabilities[1])], true, nil
			}
		}
	}
	return nil, false, nil
}

func grMarkerCapabilityFlags(value []byte) (grMarkerRestartFlags, error) {
	if len(value) < 2 {
		return grMarkerRestartFlags{}, errors.New("the Graceful Restart capability is shorter than its first field")
	}
	for family := value[2:]; len(family) >= 4; family = family[4:] {
		if binary.BigEndian.Uint16(family) != 1 {
			continue
		}
		if family[2] != 1 {
			continue
		}
		return grMarkerRestartFlags{restarted: value[0]&0x80 != 0, forwarding: family[3]&0x80 != 0}, nil
	}
	return grMarkerRestartFlags{}, errors.New("the Graceful Restart capability does not list IPv4 unicast")
}

// requireGRMarkerOpen judges both bits of the OPEN of session. They are clear at the
// first start, and set after a planned restart that kept the routes in the kernel.
func requireGRMarkerOpen(session []grMarkerMessage, want grMarkerRestartFlags) error {
	got, err := grMarkerOpenFlags(session[0].body)
	if err != nil {
		return fmt.Errorf("the OPEN of ze: %w", err)
	}
	if got.restarted != want.restarted {
		return fmt.Errorf("the OPEN of ze has the Restart State bit %t, want %t", got.restarted, want.restarted)
	}
	if got.forwarding != want.forwarding {
		return fmt.Errorf("the OPEN of ze has the Forwarding State bit %t for IPv4 unicast, want %t", got.forwarding, want.forwarding)
	}
	return nil
}

// requireGRMarkerOrder judges what Ze sent on session: every prefix of table, then one
// End-of-RIB. The prefixes of later follow it, and no other one.
//
// Ze withdraws nothing. In the session after the restart it holds no route for the
// prefix that the source dropped, so it has nothing to withdraw. That makes the
// End-of-RIB the only message by which the helper can learn that the prefix is gone.
//
// RFC 4724 Section 4.1: "Once the initial update is complete for an address family (including the case that there is no routing update to send), the End-of-RIB marker MUST be sent."
func requireGRMarkerOrder(session []grMarkerMessage, table, later []netip.Prefix) error {
	before := make(map[netip.Prefix]bool, len(table))
	after := make(map[netip.Prefix]bool, len(later))
	marked := false
	for _, message := range session {
		if message.kind == bgpNotification {
			return fmt.Errorf("ze sent the helper NOTIFICATION %x, which ends every retention", message.body)
		}
		if message.kind != bgpUpdate {
			continue
		}
		if grMarkerIsEOR(message.body) {
			if marked {
				return errors.New("ze sent a second End-of-RIB for IPv4 unicast")
			}
			if err := requireGRMarkerPrefixes("ze announced before its End-of-RIB", before, table); err != nil {
				return err
			}
			marked = true
			continue
		}
		update, err := parsedEmptyMPUpdate(message.body)
		if err != nil {
			return err
		}
		if len(update.withdrawn) != 0 {
			return fmt.Errorf("ze sent the helper a withdrawal: %x", update.withdrawn)
		}
		announced, err := grMarkerSection(update.nlri)
		if err != nil {
			return err
		}
		if len(announced) == 0 {
			return fmt.Errorf("ze sent the helper an UPDATE with no IPv4 prefix that is no End-of-RIB: %x", message.body)
		}
		held := before
		if marked {
			held = after
		}
		for _, prefix := range announced {
			held[prefix] = true
		}
	}
	if !marked {
		return fmt.Errorf("ze sent no End-of-RIB for IPv4 unicast after %d prefixes", len(before))
	}
	return requireGRMarkerPrefixes("ze announced after its End-of-RIB", after, later)
}

// requireGRMarkerPrefixes requires that got holds the prefixes of want and no other one.
func requireGRMarkerPrefixes(what string, got map[netip.Prefix]bool, want []netip.Prefix) error {
	missing := 0
	var first netip.Prefix
	for _, prefix := range want {
		if got[prefix] {
			continue
		}
		if missing == 0 {
			first = prefix
		}
		missing++
	}
	if missing != 0 {
		return fmt.Errorf("%s: %d of %d prefixes are missing, %s the first of them", what, missing, len(want), first)
	}
	if len(got) == len(want) {
		return nil
	}
	for prefix := range got {
		if !slices.Contains(want, prefix) {
			return fmt.Errorf("%s: %d prefixes, want %d, and %s is not one of them", what, len(got), len(want), prefix)
		}
	}
	return fmt.Errorf("%s: %d prefixes, want %d", what, len(got), len(want))
}

// grMarkerSinkEvent is one announcement or withdrawal that the helper sent the sink.
type grMarkerSinkEvent struct {
	withdrawn bool
	prefix    netip.Prefix
	path      string
}

// decodeGRMarkerSink reads the record of runGRMarkerSink. A record of no session, or one
// whose last line is still being written, is refused.
func decodeGRMarkerSink(record string) ([]grMarkerSinkEvent, error) {
	body, up := strings.CutPrefix(record, grMarkerSinkUp+"\n")
	if !up {
		return nil, errors.New("the sink has no session with the helper")
	}
	if body == "" {
		return nil, nil
	}
	body, whole := strings.CutSuffix(body, "\n")
	if !whole {
		return nil, errors.New("the last line of the sink's record is not complete")
	}
	var events []grMarkerSinkEvent
	for line := range strings.SplitSeq(body, "\n") {
		if line == grMarkerSinkEOR {
			continue
		}
		verb, rest, _ := strings.Cut(line, " ")
		text, path, _ := strings.Cut(rest, " ")
		prefix, err := netip.ParsePrefix(text)
		if err != nil {
			return nil, fmt.Errorf("the sink recorded %q: %w", line, err)
		}
		switch verb {
		case grMarkerSinkAnnounce:
			events = append(events, grMarkerSinkEvent{prefix: prefix, path: path})
		case grMarkerSinkWithdraw:
			events = append(events, grMarkerSinkEvent{withdrawn: true, prefix: prefix})
		default: // A line that the sink does not write.
			return nil, fmt.Errorf("the sink recorded %q", line)
		}
	}
	return events, nil
}

// requireGRMarkerSink judges the whole record of the sink. Over the whole run it read one
// withdrawal of each prefix of withdrawn and of no other one, and it is left with table.
// Each route came through Ze: its AS_PATH is grMarkerSinkPath.
func requireGRMarkerSink(record string, table, withdrawn []netip.Prefix) error {
	events, err := decodeGRMarkerSink(record)
	if err != nil {
		return err
	}
	held := make(map[netip.Prefix]bool, len(table))
	gone := make(map[netip.Prefix]bool, len(withdrawn))
	for _, event := range events {
		if !event.withdrawn {
			if event.path != grMarkerSinkPath {
				return fmt.Errorf("the helper announced %s with AS_PATH %q, want %q", event.prefix, event.path, grMarkerSinkPath)
			}
			held[event.prefix] = true
			continue
		}
		if !slices.Contains(withdrawn, event.prefix) {
			return fmt.Errorf("the helper withdrew %s, which the source still announces", event.prefix)
		}
		if gone[event.prefix] {
			return fmt.Errorf("the helper withdrew %s twice", event.prefix)
		}
		if !held[event.prefix] {
			return fmt.Errorf("the helper withdrew %s, which the sink did not hold", event.prefix)
		}
		delete(held, event.prefix)
		gone[event.prefix] = true
	}
	if err := requireGRMarkerPrefixes("the sink read withdrawals", gone, withdrawn); err != nil {
		return err
	}
	return requireGRMarkerPrefixes("the sink holds", held, table)
}

// requireGRMarkerStopped judges the exit status of Ze that the supervisor recorded. Only
// a planned restart ends with it, so a crash or a kill cannot pass as one.
func requireGRMarkerStopped(output string) error {
	return requireZeExitStatus(output, rpc.DaemonRestartExitStatus, "a planned restart")
}

// requireZeExitStatus judges the exit status of Ze that the supervisor recorded. end says
// what ends Ze with the status want.
func requireZeExitStatus(output string, want int, end string) error {
	status, err := strconv.Atoi(strings.TrimSpace(output))
	if err != nil {
		return fmt.Errorf("read the exit status of ze: %w", err)
	}
	if status != want {
		return fmt.Errorf("ze ended with status %d, want %d, the one of %s", status, want, end)
	}
	return nil
}

// requireGRMarkerKernel requires that a listing of `ip route show` holds each prefix of
// table. It can hold other ones, such as a host route, which `ip` prints with no length.
func requireGRMarkerKernel(output string, table []netip.Prefix) error {
	listed := make(map[string]bool, len(table))
	for line := range strings.SplitSeq(output, "\n") {
		destination, _, _ := strings.Cut(strings.TrimSpace(line), " ")
		listed[destination] = true
	}
	held := make(map[netip.Prefix]bool, len(table))
	for _, prefix := range table {
		if listed[prefix.String()] {
			held[prefix] = true
		}
	}
	return requireGRMarkerPrefixes("the kernel holds routes of ze", held, table)
}

// grMarkerFRRRoutes is what the checker reads of `show bgp ipv4 unicast json`. FRR prints
// stale only on a path that it keeps for a neighbor, and never as false. It prints removed
// in its place on a path that it has taken out of use, until that path is gone
// (interop.md, Facts).
type grMarkerFRRRoutes struct {
	Routes map[string][]grMarkerFRRPath `json:"routes"`
}

type grMarkerFRRPath struct {
	PeerID  string `json:"peerId"`
	Stale   bool   `json:"stale"`
	Removed bool   `json:"removed"`
}

// grMarkerFRRPaths answers the prefixes that FRR holds from ze, and those of them whose
// path is marked stale. FRR does not hold a path that it is removing. own are the prefixes
// that FRR originates: it has to hold each of
// them, which proves that the table was read, and they are not in the answers. Any other
// path that is not from ze is refused, also one being removed.
func grMarkerFRRPaths(output, ze string, own []netip.Prefix) (held, stale map[netip.Prefix]bool, err error) {
	var table grMarkerFRRRoutes
	if err := json.Unmarshal([]byte(output), &table); err != nil {
		return nil, nil, fmt.Errorf("decode the table of FRR: %w", err)
	}
	if table.Routes == nil {
		return nil, nil, errors.New("FRR printed no route table")
	}
	held = make(map[netip.Prefix]bool, len(table.Routes))
	stale = make(map[netip.Prefix]bool, len(table.Routes))
	for _, prefix := range own {
		if !slices.ContainsFunc(table.Routes[prefix.String()], func(path grMarkerFRRPath) bool { return !path.Removed }) {
			return nil, nil, fmt.Errorf("FRR does not hold %s, which it originates itself", prefix)
		}
	}
	for text, paths := range table.Routes {
		prefix, err := netip.ParsePrefix(text)
		if err != nil {
			return nil, nil, fmt.Errorf("the table of FRR: %w", err)
		}
		if slices.Contains(own, prefix) {
			continue
		}
		if len(paths) != 1 {
			return nil, nil, fmt.Errorf("FRR holds %d paths of %s, want the one of ze", len(paths), prefix)
		}
		if paths[0].PeerID != ze {
			return nil, nil, fmt.Errorf("FRR holds %s from %q, want %s", prefix, paths[0].PeerID, ze)
		}
		if paths[0].Removed {
			continue
		}
		held[prefix] = true
		if paths[0].Stale {
			stale[prefix] = true
		}
	}
	return held, stale, nil
}

// grMarkerFRRTable answers the prefixes that FRR holds from ze, stale or not.
func grMarkerFRRTable(output, ze string) (map[netip.Prefix]bool, error) {
	held, _, err := grMarkerFRRPaths(output, ze, nil)
	return held, err
}

// requireGRMarkerFRRStale requires that FRR marks each prefix of table stale.
func requireGRMarkerFRRStale(output, ze string, table []netip.Prefix) error {
	_, stale, err := grMarkerFRRPaths(output, ze, nil)
	if err != nil {
		return err
	}
	return requireGRMarkerPrefixes("FRR marks stale", stale, table)
}

// requireGRMarkerBIRDActive requires that BIRD says, in `show protocols all`, that it
// retains the routes of ze. BIRD prints no mark on a route that is stale only through
// graceful restart, so the list of its routes has to be read beside this.
func requireGRMarkerBIRDActive(output, _ string, _ []netip.Prefix) error {
	for line := range strings.SplitSeq(output, "\n") {
		if strings.TrimSpace(line) == "Neighbor graceful restart active" {
			return nil
		}
	}
	return errors.New("BIRD does not say that the graceful restart of ze is active")
}

// grMarkerBIRDTable answers the prefixes that BIRD holds from its protocol for ze, out
// of `birdc show route`. BIRD prints the prefix in front of the first path of a
// network, and the protocol of the path behind an opening bracket.
func grMarkerBIRDTable(output, _ string) (map[netip.Prefix]bool, error) {
	held := make(map[netip.Prefix]bool)
	for line := range strings.SplitSeq(output, "\n") {
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		prefix, err := netip.ParsePrefix(fields[0])
		if err != nil {
			continue // the banner, the name of the table, or the next hop of a route
		}
		if !slices.Contains(fields, "["+birdZeProtocol) {
			return nil, fmt.Errorf("BIRD holds %s from another protocol than %s: %s", prefix, birdZeProtocol, line)
		}
		held[prefix] = true
	}
	return held, nil
}

// requireGRMarkerState judges the state of its session with Ze that the helper prints.
func requireGRMarkerState(state string, established bool) error {
	if (state == stateEstablished) != established {
		return fmt.Errorf("the helper's session with ze is %q, want Established %t", state, established)
	}
	return nil
}
