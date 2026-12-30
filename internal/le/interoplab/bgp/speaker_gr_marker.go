// Design: docs/architecture/testing/interop.md -- the two speakers around a restarting Ze and its helper.
// Related: speaker_framing.go -- the frame and OPEN validation both speakers use.
// Related: check_gr_marker_order.go -- the checker that orders the source and reads the record of the sink.
// Related: register_gr_marker_order.go -- registers both personalities.
// RFC: standards/rfc/short/rfc4724.md -- Sections 2 and 3, the End-of-RIB marker and the capability.
package bgp

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"os"
	"os/signal"
	"slices"
	"syscall"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	grMarkerSourceOracle = "gr-marker-source"
	grMarkerSinkOracle   = "gr-marker-sink"

	// grMarkerPrefixes is the number of prefixes of the source.
	grMarkerPrefixes = 3000
	// grMarkerCommunities makes each UPDATE about 300 octets long. The table is
	// then nearly one megabyte on the wire, so a marker that waits for nothing has
	// a long time in which to overtake a route.
	grMarkerCommunities = 60
	// grMarkerDroppedIndex names the prefix that the source stops announcing.
	grMarkerDroppedIndex = grMarkerPrefixes / 2

	grMarkerHoldTime  = 90
	grMarkerKeepalive = 10 * time.Second
	// grMarkerRestartTime is the Restart Time of the source, in seconds.
	grMarkerRestartTime = 300

	// The first word of each line in the record of the sink.
	grMarkerSinkUp       = "established"
	grMarkerSinkAnnounce = "announce"
	grMarkerSinkWithdraw = "withdraw"
	grMarkerSinkEOR      = "end-of-rib"
)

// grMarkerFence is the prefix that the source adds when the checker asks for it.
var grMarkerFence = netip.MustParsePrefix("10.80.0.0/24")

// grMarkerPrefix answers prefix index of the source, below grMarkerPrefixes.
func grMarkerPrefix(index int) netip.Prefix {
	return netip.PrefixFrom(netip.AddrFrom4([4]byte{10, byte(64 + index>>8), byte(index), 0}), 24)
}

// grMarkerTable answers every prefix of the source, without the one that it drops
// when dropped is set.
func grMarkerTable(dropped bool) []netip.Prefix {
	table := make([]netip.Prefix, 0, grMarkerPrefixes)
	for index := range grMarkerPrefixes {
		if dropped && index == grMarkerDroppedIndex {
			continue
		}
		table = append(table, grMarkerPrefix(index))
	}
	return table
}

// grMarkerSource is the neighbor that gives Ze its routes. It outlives Ze: it dials
// again whenever its session ends. Two signals of the checker change what it
// announces. SIGUSR2 drops one prefix from the next session on, and SIGUSR1 adds
// grMarkerFence to the running one.
//
// It offers graceful restart with the Restart State bit clear, so a restarted Ze
// waits for its End-of-RIB. NOT safe for concurrent use.
type grMarkerSource struct {
	options speakerOptions
	orders  <-chan os.Signal
	dropped bool
	fence   bool
}

// runGRMarkerSource runs until its lifetime ends, which is an error: the checker is
// done long before. It alone registers the two signals.
func runGRMarkerSource(options speakerOptions, output io.Writer) error {
	ctx, cancel := context.WithTimeout(context.Background(), options.duration)
	defer cancel()
	orders := make(chan os.Signal, 4)
	signal.Notify(orders, syscall.SIGUSR1, syscall.SIGUSR2)
	defer signal.Stop(orders)
	source := &grMarkerSource{options: options, orders: orders}
	for {
		connection, err := dialExtendedRelay(ctx, options.connect)
		if err != nil {
			return err
		}
		var line textbuf.Buffer
		line.Str(grMarkerSourceOracle).Str(": the session ended: ").Err(source.session(ctx, connection)).Byte('\n')
		if _, err := io.WriteString(output, line.String()); err != nil {
			return err
		}
		if err := sleepContext(ctx, speakerDialSpacing); err != nil {
			return err
		}
	}
}

// session announces the table and one End-of-RIB, and keeps the session up. It owns
// connection, and always answers why the session ended.
func (s *grMarkerSource) session(ctx context.Context, connection net.Conn) error {
	local, err := netip.ParseAddrPort(connection.LocalAddr().String())
	if err != nil {
		return errors.Join(err, connection.Close())
	}
	fenced := false
	speaker := grMarkerSpeaker{
		open: grMarkerSourceOpen,
		up: func() error {
			// An order that came while no session was up counts from here.
			s.takeOrders()
			var frames bytes.Buffer
			for _, prefix := range grMarkerTable(s.dropped) {
				frames.Write(grMarkerUpdate(local.Addr(), s.options.asn, prefix))
			}
			frames.Write(speakerEOR())
			_, err := connection.Write(frames.Bytes())
			return err
		},
		turn: func() error {
			s.takeOrders()
			if !s.fence {
				return nil
			}
			if fenced {
				return nil
			}
			fenced = true
			_, err := connection.Write(grMarkerUpdate(local.Addr(), s.options.asn, grMarkerFence))
			return err
		},
		update: func([]byte) error { return nil },
	}
	return speaker.run(ctx, connection, s.options)
}

// takeOrders applies the signals that arrived, without waiting for one.
func (s *grMarkerSource) takeOrders() {
	for {
		select {
		case order := <-s.orders:
			if order == syscall.SIGUSR2 {
				s.dropped = true
			} else {
				s.fence = true
			}
		default:
			return
		}
	}
}

// runGRMarkerSink reads what the helper advertises, on one session, and writes one
// line for each event to options.result in the order of the wire. The end of that
// session is an error: a record of two sessions could hide a withdrawal between them.
func runGRMarkerSink(options speakerOptions, _ io.Writer) error {
	if options.result == "" {
		return errors.New(grMarkerSinkOracle + " requires --result")
	}
	record, err := os.OpenFile(options.result, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer record.Close() //nolint:errcheck // each line is written as it comes, and a failed write ends the sink

	return grMarkerOneSession(options, grMarkerSinkOracle, func(ctx context.Context, connection net.Conn) (bool, error) {
		return grMarkerSinkSession(ctx, options, connection, record)
	})
}

// grMarkerOneSession dials until session answers that it was established, and always
// answers an error: the checker is done long before the lifetime of the speaker ends.
// session owns the connection it is given. name is the oracle that runs.
func grMarkerOneSession(options speakerOptions, name string, session func(context.Context, net.Conn) (bool, error)) error {
	ctx, cancel := context.WithTimeout(context.Background(), options.duration)
	defer cancel()
	for {
		connection, err := dialExtendedRelay(ctx, options.connect)
		if err != nil {
			return err
		}
		established, err := session(ctx, connection)
		if established {
			return fmt.Errorf("the one session of %s ended: %w", name, err)
		}
		// A router drops a connection that comes before it read its configuration.
		if err := sleepContext(ctx, speakerDialSpacing); err != nil {
			return err
		}
	}
}

// grMarkerSinkSession records one session. It owns connection, and always answers why
// the session ended.
func grMarkerSinkSession(ctx context.Context, options speakerOptions, connection net.Conn, record io.Writer) (established bool, ended error) {
	speaker := grMarkerSpeaker{
		open: grMarkerPlainOpen,
		up: func() error {
			established = true
			if _, err := io.WriteString(record, grMarkerSinkUp+"\n"); err != nil {
				return err
			}
			_, err := connection.Write(speakerEOR())
			return err
		},
		turn: func() error { return nil },
		update: func(body []byte) error {
			lines, err := grMarkerSinkLines(body)
			if err != nil {
				return err
			}
			_, err = io.WriteString(record, lines)
			return err
		},
	}
	ended = speaker.run(ctx, connection, options)
	return established, ended
}

// grMarkerPlainOpen offers IPv4 unicast and four-octet AS numbers, and no graceful
// restart.
func grMarkerPlainOpen(options speakerOptions) ([]byte, error) {
	return speakerOpen(uint32(options.asn), grMarkerHoldTime, net.ParseIP(options.routerID), nil, false, false)
}

// grMarkerSinkLines answers the lines of one UPDATE: its withdrawals, then its
// announcements with their AS_PATH.
func grMarkerSinkLines(body []byte) (string, error) {
	if grMarkerIsEOR(body) {
		return grMarkerSinkEOR + "\n", nil
	}
	update, err := parsedEmptyMPUpdate(body)
	if err != nil {
		return "", err
	}
	withdrawn, err := grMarkerSection(update.withdrawn)
	if err != nil {
		return "", err
	}
	announced, err := grMarkerSection(update.nlri)
	if err != nil {
		return "", err
	}
	var lines textbuf.Buffer
	for _, prefix := range withdrawn {
		lines.Str(grMarkerSinkWithdraw).Byte(' ').Prefix(prefix).Byte('\n')
	}
	if len(announced) == 0 {
		return lines.String(), nil
	}
	path, err := grMarkerASPath(update.attributes)
	if err != nil {
		return "", err
	}
	for _, prefix := range announced {
		lines.Str(grMarkerSinkAnnounce).Byte(' ').Prefix(prefix).Byte(' ').Str(path).Byte('\n')
	}
	return lines.String(), nil
}

// grMarkerIsEOR reports the End-of-RIB marker of IPv4 unicast, which RFC 4724 Section 2
// makes an UPDATE with no NLRI and no withdrawn route.
func grMarkerIsEOR(body []byte) bool { return bytes.Equal(body, []byte{0, 0, 0, 0}) }

// grMarkerSection answers the prefixes of an IPv4 section of an UPDATE (RFC 4271
// Section 4.3), on a session without ADD-PATH.
func grMarkerSection(section []byte) ([]netip.Prefix, error) {
	var prefixes []netip.Prefix
	for rest := section; len(rest) > 0; {
		bits := int(rest[0])
		if bits > 32 {
			return nil, fmt.Errorf("an UPDATE holds an IPv4 prefix length of %d", bits)
		}
		size := 1 + (bits+7)/8
		if size > len(rest) {
			return nil, errors.New("an UPDATE holds a truncated prefix")
		}
		var address [4]byte
		copy(address[:], rest[1:size])
		prefixes = append(prefixes, netip.PrefixFrom(netip.AddrFrom4(address), bits))
		rest = rest[size:]
	}
	return prefixes, nil
}

// grMarkerASPath answers the one AS_SEQUENCE of four-octet AS numbers in attributes,
// separated by spaces. Every other form is refused.
func grMarkerASPath(attributes []pathAttribute) (string, error) {
	for _, attribute := range attributes {
		if attribute.code != 2 {
			continue
		}
		value := attribute.value
		if len(value) < 2 {
			return "", errors.New("an announcement holds an empty AS_PATH")
		}
		if value[0] != 2 {
			return "", fmt.Errorf("the AS_PATH holds a segment of type %d, want one AS_SEQUENCE", value[0])
		}
		if len(value) != 2+4*int(value[1]) {
			return "", fmt.Errorf("the AS_PATH %x is not one segment of four-octet AS numbers", value)
		}
		var path textbuf.Buffer
		for offset := 2; offset < len(value); offset += 4 {
			if offset > 2 {
				path.Byte(' ')
			}
			path.Uint32(binary.BigEndian.Uint32(value[offset:]))
		}
		return path.String(), nil
	}
	return "", errors.New("an announcement holds no AS_PATH")
}

// grMarkerSourceOpen offers IPv4 unicast, four-octet AS numbers and graceful restart.
//
// Code 64 (RFC 4724 Section 3): flags and Restart Time in 2 octets, then AFI:2 SAFI:1
// flags:1. Every flag is clear, because the source did not restart.
func grMarkerSourceOpen(options speakerOptions) ([]byte, error) {
	routerID, err := netip.ParseAddr(options.routerID)
	if err != nil {
		return nil, err
	}
	if !routerID.Is4() {
		return nil, errors.New(grMarkerSourceOracle + " requires an IPv4 router ID")
	}
	if options.asn > 0xffff {
		return nil, errors.New(grMarkerSourceOracle + " requires a two-octet AS number")
	}
	capabilities := []byte{1, 4, 0, 1, 0, 1, 65, 4, 0, 0, byte(options.asn >> 8), byte(options.asn), 64, 6}
	capabilities = binary.BigEndian.AppendUint16(capabilities, grMarkerRestartTime)
	capabilities = append(capabilities, 0, 1, 1, 0)
	identifier := routerID.As4()
	body := slices.Concat([]byte{4, byte(options.asn >> 8), byte(options.asn), 0, grMarkerHoldTime}, identifier[:])
	body = append(body, byte(len(capabilities)+2), 2, byte(len(capabilities)))
	body = append(body, capabilities...)
	return speakerMessage(bgpOpen, body), nil
}

// grMarkerUpdate announces one prefix (RFC 4271 Section 4.3) with the AS_PATH asn.
func grMarkerUpdate(nextHop netip.Addr, asn uint, prefix netip.Prefix) []byte {
	attributes := []byte{0x40, 1, 1, 0, 0x40, 2, 6, 2, 1}
	attributes = binary.BigEndian.AppendUint32(attributes, uint32(asn))
	attributes = append(attributes, 0x40, 3, 4)
	attributes = append(attributes, nextHop.AsSlice()...)
	// COMMUNITIES, with a length of two octets.
	attributes = append(attributes, 0xd0, 8)
	attributes = binary.BigEndian.AppendUint16(attributes, 4*grMarkerCommunities)
	for value := range uint32(grMarkerCommunities) {
		attributes = binary.BigEndian.AppendUint32(attributes, uint32(asn)<<16|value)
	}
	body := binary.BigEndian.AppendUint16([]byte{0, 0}, uint16(len(attributes)))
	body = append(body, attributes...)
	body = append(body, byte(prefix.Bits()))
	body = append(body, prefix.Addr().AsSlice()[:(prefix.Bits()+7)/8]...)
	return speakerMessage(bgpUpdate, body)
}

// grMarkerSpeaker is one BGP session of either speaker. open builds its OPEN, up runs
// once when the session is Established, turn at least once each second after that, and
// update for the body of each UPDATE. An error of any of them ends the session.
type grMarkerSpeaker struct {
	open     func(speakerOptions) ([]byte, error)
	up, turn func() error
	update   func(body []byte) error
}

// run speaks until the session ends and answers why, never nil. It closes connection.
// ctx MUST have a deadline, which bounds every read and write.
func (s *grMarkerSpeaker) run(ctx context.Context, connection net.Conn, options speakerOptions) error {
	defer connection.Close() //nolint:errcheck // the reason the session ended is the answer
	deadline, bounded := ctx.Deadline()
	if !bounded {
		return errors.New("the speaker has no lifetime")
	}
	if err := connection.SetDeadline(deadline); err != nil {
		return err
	}
	open, err := s.open(options)
	if err != nil {
		return err
	}
	if _, err := connection.Write(open); err != nil {
		return err
	}
	opened, established := false, false
	nextKeepalive := time.Now().Add(grMarkerKeepalive)
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		if established {
			if err := s.turn(); err != nil {
				return err
			}
			if !time.Now().Before(nextKeepalive) {
				if _, err := connection.Write(speakerKeepalive()); err != nil {
					return err
				}
				nextKeepalive = time.Now().Add(grMarkerKeepalive)
			}
		}
		// An idle read ends after one second, so turn and the KEEPALIVE run.
		kind, body, idle, err := readSpeakerMessage(connection, deadline)
		if err != nil {
			return err
		}
		if idle {
			continue
		}
		switch kind {
		case bgpOpen:
			if opened {
				return errors.New("received a second OPEN")
			}
			if err := validateSpeakerOpen(body); err != nil {
				return err
			}
			opened = true
			if _, err := connection.Write(speakerKeepalive()); err != nil {
				return err
			}
		case bgpKeepalive:
			if !opened {
				return errors.New("received a KEEPALIVE before the OPEN")
			}
			if established {
				continue
			}
			established = true
			if err := s.up(); err != nil {
				return err
			}
		case bgpUpdate:
			if !established {
				return errors.New("received an UPDATE before the first KEEPALIVE")
			}
			if err := s.update(body); err != nil {
				return err
			}
		case bgpNotification:
			return fmt.Errorf("received NOTIFICATION %x", body)
		default: // The set of message types is open: neither speaker asked for another one.
			return fmt.Errorf("received a message of type %d", kind)
		}
	}
}
