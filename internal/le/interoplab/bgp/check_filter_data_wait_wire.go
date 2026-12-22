// Design: docs/architecture/testing/interop.md -- what the wire shows while Ze waits for a peer's IRR list.
// Related: check_filter_data_wait.go -- the checker that captures the traffic judged here.
// Related: check_delayopen_wire.go -- delayOpenHistory, the BGP connections of a capture.
package bgp

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net/netip"
	"slices"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/pcap"
)

const (
	filterWaitIRRPort = 4343

	// filterWaitHoldTime is the hold time both daemons propose in their OPEN
	// (frr.conf, frr-sink.conf and bird.conf). Ze waits half of it.
	filterWaitHoldTime = 4 * time.Second
	filterWaitHalfHold = filterWaitHoldTime / 2

	// filterWaitTolerance covers the time between the packet's capture and the
	// moment Ze reads it, never a fraction of the wait.
	filterWaitTolerance = 20 * time.Millisecond
)

// filterWaitWire is one capture: the BGP connections and the IRR queries of the
// same clock.
type filterWaitWire struct {
	bgp []*delayOpenConnection
	irr []irrExchange
	// packets counts the records of the capture, both protocols together.
	packets int
}

// irrExchange is one query to the IRR server. answered is zero while no whole
// answer was captured, and list says the answer carries prefixes.
type irrExchange struct {
	query           string
	asked, answered time.Time
	list            bool
}

// decodeFilterWaitWire reads one capture of BGP and IRR traffic. A record of
// anything else, a truncated record and a gap are errors: what Ze did not send
// is proved only by a complete capture.
func decodeFilterWaitWire(raw []byte, ze netip.Addr) (filterWaitWire, error) {
	var wire filterWaitWire
	reader, err := pcap.NewReader(bytes.NewReader(raw))
	if err != nil {
		return wire, err
	}
	if reader.LinkType() != pcap.LinkTypeEthernet {
		return wire, errors.New("the capture is not Ethernet")
	}
	var bgpRecords, irrRecords bytes.Buffer
	for _, half := range []*bytes.Buffer{&bgpRecords, &irrRecords} {
		if err := pcap.WriteFileHeader(half, 65535, pcap.LinkTypeEthernet); err != nil {
			return wire, err
		}
	}
	var record pcap.Record
	for {
		err := reader.Next(&record)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return wire, err
		}
		source, target, err := filterWaitPorts(record.Data)
		if err != nil {
			return wire, err
		}
		half := &bgpRecords
		if slices.Contains([]uint16{source, target}, filterWaitIRRPort) {
			half = &irrRecords
		}
		if err := pcap.WriteRecord(half, record.Timestamp, record.Data, record.OriginalLen); err != nil {
			return wire, err
		}
		wire.packets++
	}
	// delayOpenHistory refuses a capture without one BGP packet, which is what
	// a daemon that never connected gives.
	if wire.bgp, err = delayOpenHistory(bgpRecords.Bytes(), ze); err != nil {
		return wire, err
	}
	wire.irr, err = irrExchanges(irrRecords.Bytes())
	return wire, err
}

// filterWaitPorts reads the TCP ports of an Ethernet IPv4 frame.
func filterWaitPorts(frame []byte) (source, target uint16, err error) {
	const ethernet, ipv4 = 14, 20
	if len(frame) < ethernet+ipv4 {
		return 0, 0, errors.New("truncated frame in the capture")
	}
	header := int(frame[ethernet]&15) * 4
	if header < ipv4 {
		return 0, 0, errors.New("invalid IPv4 header in the capture")
	}
	if len(frame) < ethernet+header+4 {
		return 0, 0, errors.New("truncated TCP header in the capture")
	}
	tcp := frame[ethernet+header:]
	return binary.BigEndian.Uint16(tcp), binary.BigEndian.Uint16(tcp[2:]), nil
}

// irrExchanges pairs each IRR query with its answer, in the order they were
// asked. The mock serves one query on each connection.
func irrExchanges(raw []byte) ([]irrExchange, error) {
	streams, report, err := pcap.Reassemble(bytes.NewReader(raw), filterWaitIRRPort)
	if err != nil {
		return nil, err
	}
	if len(report.Gaps)+len(report.Truncated)+report.RecordsDropped+report.RecordsSkipped != 0 {
		return nil, fmt.Errorf("incomplete IRR capture: %s", report.String())
	}
	answers := make(map[pcap.Flow]*pcap.Stream)
	for index := range streams {
		if streams[index].Flow.SourcePort == filterWaitIRRPort {
			answers[streams[index].Flow.Reverse()] = &streams[index]
		}
	}
	var exchanges []irrExchange
	for index := range streams {
		stream := &streams[index]
		if stream.Flow.TargetPort != filterWaitIRRPort {
			continue
		}
		exchange := irrExchange{query: strings.TrimSpace(string(stream.Bytes)), asked: stream.TimestampAt(0)}
		if answer := answers[stream.Flow]; answer != nil {
			exchange.answered = answer.TimestampAt(len(answer.Bytes) - 1)
			exchange.list = bytes.HasPrefix(answer.Bytes, []byte("A"))
		}
		exchanges = append(exchanges, exchange)
	}
	slices.SortFunc(exchanges, func(a, b irrExchange) int { return a.asked.Compare(b.asked) })
	return exchanges, nil
}

// filterWaitList finds the first answer that carried the IPv4 list of set. Ze
// can store the list only after it.
func filterWaitList(exchanges []irrExchange, set string) (irrExchange, bool) {
	for _, exchange := range exchanges {
		if exchange.list && exchange.query == "!a4"+set {
			return exchange, true
		}
	}
	return irrExchange{}, false
}

// filterWaitHeld judges what Ze did toward peer before listed, the moment its
// list could be stored, and answers the connections it held and closed. A zero
// listed judges the whole capture.
//
// Before that moment Ze dials nothing and sends no BGP message, so neither an
// OPEN nor a NOTIFICATION. A connection on which the daemon sent its OPEN is
// closed by Ze, and only once half the daemon's hold time went by.
func filterWaitHeld(history []*delayOpenConnection, peer netip.Addr, listed time.Time) ([]*delayOpenConnection, error) {
	early := func(at time.Time) bool {
		if at.IsZero() {
			return false
		}
		return listed.IsZero() || at.Before(listed)
	}
	var held []*delayOpenConnection
	for _, connection := range history {
		if connection.Flow.TargetAddr != peer {
			continue
		}
		if connection.Initiator == connection.Flow.SourceAddr && early(connection.syn[0]) {
			return nil, fmt.Errorf("ze dialed %s at %s, before its list was stored", peer, connection.syn[0])
		}
		for _, message := range connection.Ze {
			if early(message.First) {
				return nil, fmt.Errorf("ze sent %s a BGP message of type %d at %s, before its list was stored", peer, message.Type, message.First)
			}
		}
		closed := connection.finSeen[0]
		if !early(closed) {
			continue
		}
		if daemon := connection.finSeen[1]; !daemon.IsZero() && daemon.Before(closed) {
			continue
		}
		if len(connection.FRR) == 0 {
			continue
		}
		waited := closed.Sub(connection.FRR[0].Complete)
		if waited < filterWaitHalfHold-filterWaitTolerance {
			return nil, fmt.Errorf("ze closed the connection of %s %s after its OPEN, want half its hold time (%s)", peer, waited, filterWaitHalfHold)
		}
		if waited >= filterWaitHoldTime {
			return nil, fmt.Errorf("ze held the connection of %s for %s, its whole hold time or more", peer, waited)
		}
		held = append(held, connection)
	}
	return held, nil
}

// filterWaitRedialed reports whether peer itself connected again after closed,
// and before listed unless listed is zero.
func filterWaitRedialed(history []*delayOpenConnection, peer netip.Addr, closed, listed time.Time) bool {
	return slices.ContainsFunc(history, func(connection *delayOpenConnection) bool {
		if connection.Initiator != peer {
			return false
		}
		if !connection.syn[1].After(closed) {
			return false
		}
		return listed.IsZero() || connection.syn[1].Before(listed)
	})
}

// requireFilterWaitCycle requires one whole turn after since: Ze held a
// connection of peer and closed it, and peer connected again by itself.
func requireFilterWaitCycle(history []*delayOpenConnection, peer netip.Addr, since, listed time.Time) error {
	held, err := filterWaitHeld(history, peer, listed)
	if err != nil {
		return err
	}
	for _, connection := range held {
		closed := connection.finSeen[0]
		if closed.After(since) && filterWaitRedialed(history, peer, closed, listed) {
			return nil
		}
	}
	return fmt.Errorf("%s has no connection that Ze held and closed after %s and %s then replaced (%d held)", peer, since, peer, len(held))
}

// requireFilterWaitOpened requires that Ze sent peer an OPEN after listed.
func requireFilterWaitOpened(history []*delayOpenConnection, peer netip.Addr, listed time.Time) error {
	for _, connection := range history {
		if connection.Flow.TargetAddr != peer {
			continue
		}
		for _, message := range connection.Ze {
			if message.Type == bgpOpen && message.First.After(listed) {
				return nil
			}
		}
	}
	return fmt.Errorf("ze sent %s no OPEN after its list was answered at %s", peer, listed)
}

// requireFilterWaitFast judges a fast IRR server: the list of set came within
// the time Ze waits, and Ze opened the session of peer only after it.
func requireFilterWaitFast(wire filterWaitWire, peer netip.Addr, set string) error {
	list, found := filterWaitList(wire.irr, set)
	if !found {
		return fmt.Errorf("the IRR server answered no list for %s", set)
	}
	if took := list.answered.Sub(list.asked); took >= filterWaitHalfHold {
		return fmt.Errorf("the IRR server took %s for %s, so it was not fast", took, set)
	}
	if _, err := filterWaitHeld(wire.bgp, peer, list.answered); err != nil {
		return err
	}
	return requireFilterWaitOpened(wire.bgp, peer, list.answered)
}

// requireFilterWaitSlow judges a slow IRR server: one that answered Ze's first
// question late. While it was silent, Ze held and closed a connection of peer
// and peer came back by itself; Ze opened the session only after the list.
func requireFilterWaitSlow(wire filterWaitWire, peer netip.Addr, set string) error {
	if len(wire.irr) == 0 {
		return errors.New("ze asked the slow IRR server nothing")
	}
	first := wire.irr[0]
	if first.answered.IsZero() {
		return fmt.Errorf("ze gave up on %s before the slow IRR server answered it", first.query)
	}
	if took := first.answered.Sub(first.asked); took <= filterWaitHalfHold {
		return fmt.Errorf("the IRR server took %s for %s, so it was not slow", took, first.query)
	}
	list, found := filterWaitList(wire.irr, set)
	if !found {
		return fmt.Errorf("the slow IRR server answered no list for %s", set)
	}
	if err := requireFilterWaitCycle(wire.bgp, peer, first.asked, list.answered); err != nil {
		return err
	}
	return requireFilterWaitOpened(wire.bgp, peer, list.answered)
}

// requireFilterWaitUnreachable judges an IRR server that is gone: no list was
// answered, Ze stayed silent toward peer for the whole capture, and peer kept
// coming back.
func requireFilterWaitUnreachable(wire filterWaitWire, peer netip.Addr, set string) error {
	if _, found := filterWaitList(wire.irr, set); found {
		return fmt.Errorf("the stopped IRR server answered the list of %s", set)
	}
	held, err := filterWaitHeld(wire.bgp, peer, time.Time{})
	if err != nil {
		return err
	}
	if len(held) < 2 {
		return fmt.Errorf("ze held and closed %d connections of %s, want at least 2", len(held), peer)
	}
	return requireFilterWaitCycle(wire.bgp, peer, time.Time{}, time.Time{})
}

// filterWaitAnnounced decides from the daemon's own UPDATEs that peer announced
// inside and outside to Ze. needsEndOfRIB is true when outside came after
// inside, so that inside in Ze's table does not yet prove Ze judged outside.
func filterWaitAnnounced(history []*delayOpenConnection, peer netip.Addr, inside, outside netip.Prefix) (needsEndOfRIB bool, err error) {
	for _, connection := range history {
		if connection.Flow.TargetAddr != peer {
			continue
		}
		insideAt, outsideAt := -1, -1
		for index, message := range connection.FRR {
			if message.Type != bgpUpdate {
				continue
			}
			prefixes, err := updateIPv4Prefixes(message.Body)
			if err != nil {
				return false, err
			}
			if insideAt < 0 && slices.Contains(prefixes, inside) {
				insideAt = index
			}
			if outsideAt < 0 && slices.Contains(prefixes, outside) {
				outsideAt = index
			}
		}
		if min(insideAt, outsideAt) >= 0 {
			return outsideAt > insideAt, nil
		}
	}
	return false, fmt.Errorf("%s did not announce both %s and %s", peer, inside, outside)
}

// updateIPv4Prefixes reads the NLRI field of an UPDATE body (RFC 4271 Section
// 4.3), where a session without ADD-PATH carries its IPv4 unicast routes.
func updateIPv4Prefixes(body []byte) ([]netip.Prefix, error) {
	errShort := errors.New("truncated captured UPDATE")
	rest := body
	// The withdrawn routes, then the path attributes.
	for range 2 {
		if len(rest) < 2 {
			return nil, errShort
		}
		length := int(binary.BigEndian.Uint16(rest))
		if len(rest) < 2+length {
			return nil, errShort
		}
		rest = rest[2+length:]
	}
	var prefixes []netip.Prefix
	for len(rest) > 0 {
		bits := int(rest[0])
		if bits > 32 {
			return nil, fmt.Errorf("captured UPDATE holds an IPv4 prefix length of %d", bits)
		}
		octets := (bits + 7) / 8
		if len(rest) < 1+octets {
			return nil, errShort
		}
		var address [4]byte
		copy(address[:], rest[1:1+octets])
		prefixes = append(prefixes, netip.PrefixFrom(netip.AddrFrom4(address), bits))
		rest = rest[1+octets:]
	}
	return prefixes, nil
}
