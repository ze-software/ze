// Design: docs/architecture/testing/interop.md -- the bits of each address family in the OPEN of a restarted Ze, and a refresh it postpones.
// Related: check_gr_restart_bits.go -- the checker that collects the observations judged here.
// Related: check_gr_restart_state_predicate.go -- the session of a capture and the judges of the neighbor.
// Related: check_gr_marker_order_predicate.go -- the messages and the order of routes and End-of-RIB.
// RFC: standards/rfc/short/rfc4724.md -- Section 3, code 64.
// RFC: standards/rfc/short/rfc9494.md -- Section 3.1, code 71.
// RFC: standards/rfc/short/rfc7313.md -- Section 4, BoRR and EoRR after the End-of-RIB.
package bgp

import (
	"encoding/binary"
	"errors"
	"fmt"
	"maps"
	"net/netip"
	"slices"
	"strings"
)

const (
	// The sizes of one address family in code 64 and in code 71 (RFC 4724 Section 3, RFC
	// 9494 Section 3.1): AFI:2 SAFI:1 flags:1, and in code 71 a stale time of 3 octets.
	grBitsShortTuple = 4
	grBitsLongTuple  = 7

	// The subtypes of a ROUTE-REFRESH (RFC 7313 Section 3.2).
	grBitsRefreshRequest = 0
	grBitsRefreshBegin   = 1
	grBitsRefreshEnd     = 2
)

// grBitsFamily is an address family as an OPEN has it.
type grBitsFamily struct {
	afi  uint16
	safi uint8
}

var (
	grBitsIPv4     = grBitsFamily{1, 1}
	grBitsIPv6     = grBitsFamily{2, 1}
	grBitsFlowSpec = grBitsFamily{1, 133}
	grBitsEVPN     = grBitsFamily{25, 70}
)

// grBitsOpen is what one OPEN of Ze says of graceful restart. short and long have the
// families of code 64 and of code 71, each with its Forwarding State bit.
type grBitsOpen struct {
	restarted   bool
	seconds     uint16
	short, long map[grBitsFamily]bool
}

// grBitsBoth answers an OPEN that lists the same families in both capabilities, with the
// same bits.
func grBitsBoth(restarted bool, seconds uint16, families map[grBitsFamily]bool) grBitsOpen {
	return grBitsOpen{restarted: restarted, seconds: seconds, short: families, long: families}
}

// grBitsOpenOf reads both capabilities of an OPEN. One that is missing is an error.
func grBitsOpenOf(body []byte) (grBitsOpen, error) {
	short, found, err := grMarkerOpenCapability(body, 64)
	if err != nil {
		return grBitsOpen{}, err
	}
	if !found {
		return grBitsOpen{}, errors.New("no code 64")
	}
	if len(short) < 2 {
		return grBitsOpen{}, errors.New("code 64 is shorter than its first field")
	}
	long, found, err := grMarkerOpenCapability(body, 71)
	if err != nil {
		return grBitsOpen{}, err
	}
	if !found {
		return grBitsOpen{}, errors.New("no code 71")
	}
	open := grBitsOpen{restarted: short[0]&0x80 != 0, seconds: binary.BigEndian.Uint16(short) & 0x0fff}
	if open.short, err = grBitsTuples(short[2:], grBitsShortTuple); err != nil {
		return grBitsOpen{}, fmt.Errorf("code 64: %w", err)
	}
	if open.long, err = grBitsTuples(long, grBitsLongTuple); err != nil {
		return grBitsOpen{}, fmt.Errorf("code 71: %w", err)
	}
	return open, nil
}

// grBitsTuples reads the families of value, size octets each, with their Forwarding State
// bit.
func grBitsTuples(value []byte, size int) (map[grBitsFamily]bool, error) {
	if len(value)%size != 0 {
		return nil, fmt.Errorf("%d octets are no whole number of address families", len(value))
	}
	families := make(map[grBitsFamily]bool, len(value)/size)
	for ; len(value) > 0; value = value[size:] {
		family := grBitsFamily{binary.BigEndian.Uint16(value), value[2]}
		if _, twice := families[family]; twice {
			return nil, fmt.Errorf("AFI %d SAFI %d is listed twice", family.afi, family.safi)
		}
		families[family] = value[3]&0x80 != 0
	}
	return families, nil
}

// requireGRBitsOpen compares the OPEN of Ze with want: the Restart State bit, the Restart
// Time, and in each capability the families and their Forwarding State bits.
//
// RFC 9494 Section 5: "If the LLGR F bit is set, the corresponding GR F bit should also be set, since to do otherwise would cause the state to be cleared on the Receiving Router per the normal rules of GR"
func requireGRBitsOpen(session *grStateSession, want grBitsOpen) error {
	got, err := grBitsOpenOf(session.ze[0].body)
	if err != nil {
		return fmt.Errorf("the OPEN of ze: %w", err)
	}
	if got.restarted != want.restarted {
		return fmt.Errorf("the OPEN of ze has the Restart State bit %t, want %t", got.restarted, want.restarted)
	}
	if got.seconds != want.seconds {
		return fmt.Errorf("the OPEN of ze has a Restart Time of %d seconds, want %d", got.seconds, want.seconds)
	}
	if !maps.Equal(got.short, want.short) {
		return fmt.Errorf("code 64 of ze has the families and Forwarding State bits %v, want %v", got.short, want.short)
	}
	if !maps.Equal(got.long, want.long) {
		return fmt.Errorf("code 71 of ze has the families and Forwarding State bits %v, want %v", got.long, want.long)
	}
	return nil
}

// requireGRBitsNoKernelRoute requires that `ip route show` listed no route of Ze.
func requireGRBitsNoKernelRoute(output string) error {
	first, _, _ := strings.Cut(strings.TrimSpace(output), "\n")
	if first != "" {
		return fmt.Errorf("ze runs with no FIB writer, and its kernel holds %q", first)
	}
	return nil
}

// grBitsMessages answers messages without their times.
func grBitsMessages(messages []grStateMessage) []grMarkerMessage {
	plain := make([]grMarkerMessage, 0, len(messages))
	for _, message := range messages {
		plain = append(plain, message.grMarkerMessage)
	}
	return plain
}

// requireGRBitsRoutes requires that Ze sent every prefix of table, then one End-of-RIB,
// and withdrew nothing.
func requireGRBitsRoutes(session *grStateSession, table []netip.Prefix) error {
	return requireGRMarkerOrder(grBitsMessages(session.ze), table, nil)
}

// grBitsSubtype answers the subtype of a ROUTE-REFRESH for IPv4 unicast (RFC 7313 Section
// 3.2: AFI:2 subtype:1 SAFI:1). One for another family is refused.
func grBitsSubtype(body []byte) (byte, error) {
	if len(body) != 4 {
		return 0, fmt.Errorf("a ROUTE-REFRESH of %d octets", len(body))
	}
	family := grBitsFamily{binary.BigEndian.Uint16(body), body[3]}
	if family != grBitsIPv4 {
		return 0, fmt.Errorf("a ROUTE-REFRESH for AFI %d SAFI %d, want IPv4 unicast", family.afi, family.safi)
	}
	return body[2], nil
}

// grBitsAsked answers the first request for a refresh that the neighbor sent. Without one,
// nothing that Ze sent is an answer.
func grBitsAsked(session *grStateSession) (grStateMessage, error) {
	for _, message := range session.neighbor {
		if message.kind != bgpRouteRefresh {
			continue
		}
		subtype, err := grBitsSubtype(message.body)
		if err != nil {
			return grStateMessage{}, err
		}
		if subtype == grBitsRefreshRequest {
			return message, nil
		}
	}
	return grStateMessage{}, errors.New("the neighbor asked ze for no refresh, so nothing is proven")
}

func requireGRBitsAsked(session *grStateSession) error {
	_, err := grBitsAsked(session)
	return err
}

// requireGRBitsRefresh judges a session in which the neighbor asked for a refresh before
// the End-of-RIB of Ze. Ze sends table and its End-of-RIB as if nobody had asked. Then it
// sends one answer: BoRR, table, EoRR.
//
// RFC 7313 Section 4: "For a BGP speaker that supports the BGP Graceful Restart, it MUST NOT send a BoRR for an <AFI, SAFI> to a neighbor before it sends the EoR for the <AFI, SAFI> to the neighbor."
func requireGRBitsRefresh(session *grStateSession, table []netip.Prefix) error {
	asked, err := grBitsAsked(session)
	if err != nil {
		return err
	}
	marker := slices.IndexFunc(session.ze, func(message grStateMessage) bool {
		return message.kind == bgpUpdate && grMarkerIsEOR(message.body)
	})
	if marker < 0 {
		return errors.New("ze sent no End-of-RIB for IPv4 unicast")
	}
	if !asked.at.Before(session.ze[marker].at) {
		return errors.New("the neighbor asked for a refresh after the End-of-RIB of ze, so nothing is proven")
	}
	initial, answer := session.ze[:marker+1], session.ze[marker+1:]
	for _, message := range initial {
		if message.kind == bgpRouteRefresh {
			return fmt.Errorf("ze sent ROUTE-REFRESH %x before its End-of-RIB", message.body)
		}
	}
	if err := requireGRMarkerOrder(grBitsMessages(initial), table, nil); err != nil {
		return err
	}
	return requireGRBitsAnswer(answer, table)
}

// requireGRBitsAnswer judges what Ze sent after its End-of-RIB.
//
// More than one BoRR can come before the first route. While Ze postpones the answer, it
// can learn that the End-of-RIB left by sending a BoRR, and it starts the answer with a new
// one (attemptPostponedRefresh in bgp-rib).
func requireGRBitsAnswer(answer []grStateMessage, table []netip.Prefix) error {
	begun, ended := false, false
	answered := make(map[netip.Prefix]bool, len(table))
	for _, message := range answer {
		switch message.kind {
		case bgpNotification:
			return fmt.Errorf("ze sent NOTIFICATION %x", message.body)
		case bgpRouteRefresh:
			subtype, err := grBitsSubtype(message.body)
			if err != nil {
				return fmt.Errorf("ze sent %w", err)
			}
			switch subtype {
			case grBitsRefreshBegin:
				if ended {
					return errors.New("ze sent a BoRR after the EoRR of its answer")
				}
				if len(answered) != 0 {
					return errors.New("ze sent a BoRR after a route of its answer")
				}
				begun = true
			case grBitsRefreshEnd:
				if !begun {
					return errors.New("ze sent an EoRR with no BoRR before it")
				}
				if ended {
					return errors.New("ze sent a second EoRR")
				}
				if err := requireGRMarkerPrefixes("ze announced between BoRR and EoRR", answered, table); err != nil {
					return err
				}
				ended = true
			default: // The set is open. Ze has no reason to send a request or a new subtype.
				return fmt.Errorf("ze sent a ROUTE-REFRESH of subtype %d", subtype)
			}
		case bgpUpdate:
			if !begun {
				return errors.New("ze sent an UPDATE between its End-of-RIB and its BoRR")
			}
			if ended {
				return errors.New("ze sent an UPDATE after its EoRR")
			}
			update, err := parsedEmptyMPUpdate(message.body)
			if err != nil {
				return err
			}
			if len(update.withdrawn) != 0 {
				return fmt.Errorf("ze withdrew %x in its answer", update.withdrawn)
			}
			prefixes, err := grMarkerSection(update.nlri)
			if err != nil {
				return err
			}
			if len(prefixes) == 0 {
				return errors.New("ze sent a second End-of-RIB, or an UPDATE with no IPv4 prefix, in its answer")
			}
			for _, prefix := range prefixes {
				answered[prefix] = true
			}
		default: // A KEEPALIVE says nothing of the routes.
			continue
		}
	}
	if !begun {
		return errors.New("ze sent no BoRR after its End-of-RIB")
	}
	if !ended {
		return fmt.Errorf("ze sent no EoRR after %d prefixes", len(answered))
	}
	return nil
}
