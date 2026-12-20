// Design: docs/functional-tests.md -- what an MRT dump holds after the daemon that wrote it ended
// Related: register_mrt_peer_filter_dump.go -- the registration of this check

package fixture

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io/fs"
	"net/netip"
	"os"
	"slices"
	"strconv"

	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	mrtPeerFilterDumpUsage = "plugin/mrt-peer-filter-dump needs one argument: covered or none"

	// The two peers of the .ci, and the files its two configs name.
	mrtFilterCoveredPeer   = "127.0.0.2"
	mrtFilterUncoveredPeer = "127.0.0.4"
	mrtFilterUpdatesFile   = "mrt-updates.dump"
	mrtFilterAllFile       = "mrt-all.dump"
	mrtFilterNoneUpdates   = "mrt-none-updates.dump"
	mrtFilterNoneAll       = "mrt-none-all.dump"
)

// The record format, read here with its own constants and its own reader, not
// with internal/mrt: the plugin under test writes with that package, so a
// format error in it must not read back as correct.
const (
	mrtDumpHeaderOctets    = 12 // RFC 6396 Section 2: timestamp, type, subtype, length.
	mrtDumpTypeBGP4MP      = 16 // RFC 6396 Section 4.4.
	mrtDumpTypeBGP4MPET    = 17 // RFC 6396 Section 3: BGP4MP behind a microsecond timestamp.
	mrtDumpMicrosecOctets  = 4
	mrtDumpAddressIPv4     = 1
	mrtDumpAddressIPv6     = 2
	mrtDumpAfterASNsOctets = 4 // Interface Index (2) and Address Family (2).
)

// mrtDumpKind is what one BGP4MP subtype records.
type mrtDumpKind uint8

const (
	mrtDumpKindUnspecified mrtDumpKind = iota
	mrtDumpStateChange
	mrtDumpReceived
	mrtDumpSent
)

// String names the kind for a failure message.
func (k mrtDumpKind) String() string {
	switch k {
	case mrtDumpKindUnspecified:
		return nameUnspecified
	case mrtDumpStateChange:
		return "state-change"
	case mrtDumpReceived:
		return "received"
	case mrtDumpSent:
		return directionSent
	}
	return "kind-" + strconv.Itoa(int(k))
}

// mrtDumpSubtype is one BGP4MP subtype: what it records, and the octets its two
// AS number fields take together.
type mrtDumpSubtype struct {
	kind      mrtDumpKind
	asnOctets int
}

// mrtDumpSubtypes are the BGP4MP subtypes of RFC 6396 Section 4.4 (0 to 7) and
// of RFC 8050 Section 3 (8 to 11, the ADD-PATH forms). A LOCAL subtype is a
// message Ze sent. Subtypes 2 and 3 are deprecated, and Ze writes neither.
var mrtDumpSubtypes = map[uint16]mrtDumpSubtype{
	0:  {kind: mrtDumpStateChange, asnOctets: 4},
	1:  {kind: mrtDumpReceived, asnOctets: 4},
	4:  {kind: mrtDumpReceived, asnOctets: 8},
	5:  {kind: mrtDumpStateChange, asnOctets: 8},
	6:  {kind: mrtDumpSent, asnOctets: 4},
	7:  {kind: mrtDumpSent, asnOctets: 8},
	8:  {kind: mrtDumpReceived, asnOctets: 4},
	9:  {kind: mrtDumpReceived, asnOctets: 8},
	10: {kind: mrtDumpSent, asnOctets: 4},
	11: {kind: mrtDumpSent, asnOctets: 8},
}

// mrtDumpRecord is what one BGP4MP record says about who it concerns.
type mrtDumpRecord struct {
	kind mrtDumpKind
	peer netip.Addr
}

// mrtPeerFilterPhases holds the check of each config the .ci runs.
var mrtPeerFilterPhases = map[string]func() error{
	"covered": mrtPeerFilterCovered,
	"none":    mrtPeerFilterNone,
}

// mrtPeerFilterDump runs `plugin/mrt-peer-filter-dump covered|none`: it reads
// the files the stopped daemon left in the work directory and requires what the
// peer filter of that phase allows. covered: messages in both directions for
// the covered peer, none for any other. none: no peer message at all. Both
// phases require the state changes of the two peers, which the filter does not
// select.
func mrtPeerFilterDump(_ context.Context, args []string) error {
	if len(args) != 1 {
		return errors.New(mrtPeerFilterDumpUsage)
	}
	check, known := mrtPeerFilterPhases[args[0]]
	if !known {
		return fmt.Errorf("phase %q: %s", args[0], mrtPeerFilterDumpUsage)
	}
	return check()
}

func mrtPeerFilterCovered() error {
	updates, err := readMRTDump(mrtFilterUpdatesFile)
	if err != nil {
		return err
	}
	if err := judgeMRTCoveredUpdates(updates); err != nil {
		return fmt.Errorf("%s: %w", mrtFilterUpdatesFile, err)
	}
	all, err := readMRTDump(mrtFilterAllFile)
	if err != nil {
		return err
	}
	if err := judgeMRTCoveredAll(all); err != nil {
		return fmt.Errorf("%s: %w", mrtFilterAllFile, err)
	}
	var tb textbuf.Buffer
	return tb.Str("OK: MRT covered phase recorded " + mrtFilterCoveredPeer + " only and preserved state changes\n").StdOut()
}

func mrtPeerFilterNone() error {
	updates, err := readMRTDump(mrtFilterNoneUpdates)
	// The stream that had nothing to record may have no file.
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if len(updates) != 0 {
		return fmt.Errorf("%s: want no record while the filter selects nobody, got %v", mrtFilterNoneUpdates, updates)
	}
	all, err := readMRTDump(mrtFilterNoneAll)
	if err != nil {
		return err
	}
	if err := judgeMRTNoneAll(all); err != nil {
		return fmt.Errorf("%s: %w", mrtFilterNoneAll, err)
	}
	var tb textbuf.Buffer
	return tb.Str("OK: MRT none phase recorded zero peer messages and preserved state changes\n").StdOut()
}

// judgeMRTCoveredUpdates requires a message in each direction for the covered
// peer, and no message of another peer.
func judgeMRTCoveredUpdates(records []mrtDumpRecord) error {
	if err := refuseMRTUncoveredMessages(records); err != nil {
		return err
	}
	covered := netip.MustParseAddr(mrtFilterCoveredPeer)
	for _, kind := range []mrtDumpKind{mrtDumpReceived, mrtDumpSent} {
		if !slices.Contains(records, mrtDumpRecord{kind: kind, peer: covered}) {
			return fmt.Errorf("no %s message for covered peer %s: %v", kind, covered, records)
		}
	}
	return nil
}

// judgeMRTCoveredAll requires a message for the covered peer, no message of
// another peer, and the state changes of both.
func judgeMRTCoveredAll(records []mrtDumpRecord) error {
	if err := refuseMRTUncoveredMessages(records); err != nil {
		return err
	}
	covered := netip.MustParseAddr(mrtFilterCoveredPeer)
	if !slices.ContainsFunc(records, func(record mrtDumpRecord) bool {
		return record.kind != mrtDumpStateChange && record.peer == covered
	}) {
		return fmt.Errorf("no message for covered peer %s: %v", covered, records)
	}
	return requireMRTStateChanges(records)
}

// judgeMRTNoneAll requires no message at all, and the state changes of both
// peers.
func judgeMRTNoneAll(records []mrtDumpRecord) error {
	for _, record := range records {
		if record.kind != mrtDumpStateChange {
			return fmt.Errorf("a %s message of %s while the filter selects nobody: %v", record.kind, record.peer, records)
		}
	}
	return requireMRTStateChanges(records)
}

func refuseMRTUncoveredMessages(records []mrtDumpRecord) error {
	covered := netip.MustParseAddr(mrtFilterCoveredPeer)
	for _, record := range records {
		if record.kind == mrtDumpStateChange {
			continue
		}
		if record.peer != covered {
			return fmt.Errorf("a %s message of %s, which the filter does not cover: %v", record.kind, record.peer, records)
		}
	}
	return nil
}

func requireMRTStateChanges(records []mrtDumpRecord) error {
	for _, peer := range []string{mrtFilterCoveredPeer, mrtFilterUncoveredPeer} {
		if !slices.Contains(records, mrtDumpRecord{kind: mrtDumpStateChange, peer: netip.MustParseAddr(peer)}) {
			return fmt.Errorf("no state change for %s: %v", peer, records)
		}
	}
	return nil
}

// readMRTDump reads every BGP4MP and BGP4MP_ET record of one file.
func readMRTDump(path string) ([]mrtDumpRecord, error) {
	data, err := os.ReadFile(path) //nolint:gosec // one of the four file names above
	if err != nil {
		return nil, err
	}
	records, err := parseMRTDump(data)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return records, nil
}

// parseMRTDump walks the records of a dump, RFC 6396 Section 2, and skips a
// record of another type:
//
//	| Timestamp (4) | Type (2) | Subtype (2) | Length (4) | Message (Length) |
func parseMRTDump(data []byte) ([]mrtDumpRecord, error) {
	var records []mrtDumpRecord
	for offset := 0; offset < len(data); {
		if len(data)-offset < mrtDumpHeaderOctets {
			return nil, fmt.Errorf("truncated header at octet %d", offset)
		}
		header := data[offset : offset+mrtDumpHeaderOctets]
		recordType := binary.BigEndian.Uint16(header[4:])
		subtype := binary.BigEndian.Uint16(header[6:])
		length := binary.BigEndian.Uint32(header[8:])
		offset += mrtDumpHeaderOctets
		if uint64(length) > uint64(len(data)-offset) {
			return nil, fmt.Errorf("truncated message at octet %d: %d octets declared, %d left", offset, length, len(data)-offset)
		}
		messageOffset := offset
		offset += int(length)
		message := data[messageOffset:offset]

		switch recordType {
		case mrtDumpTypeBGP4MP:
		case mrtDumpTypeBGP4MPET:
			if len(message) < mrtDumpMicrosecOctets {
				return nil, fmt.Errorf("message at octet %d is too short for its microsecond timestamp", messageOffset)
			}
			message = message[mrtDumpMicrosecOctets:]
		default:
			continue
		}
		record, err := parseMRTDumpMessage(subtype, message)
		if err != nil {
			return nil, fmt.Errorf("message at octet %d: %w", messageOffset, err)
		}
		records = append(records, record)
	}
	return records, nil
}

// parseMRTDumpMessage reads the fields every BGP4MP subtype starts with,
// RFC 6396 Section 4.4:
//
//	| Peer AS (2 or 4) | Local AS (2 or 4) | Interface Index (2) |
//	| Address Family (2) | Peer IP Address (4 or 16) | ...
func parseMRTDumpMessage(subtype uint16, message []byte) (mrtDumpRecord, error) {
	format, known := mrtDumpSubtypes[subtype]
	if !known {
		return mrtDumpRecord{}, fmt.Errorf("BGP4MP subtype %d is none this check reads", subtype)
	}
	addressAt := format.asnOctets + mrtDumpAfterASNsOctets
	if len(message) < addressAt {
		return mrtDumpRecord{}, fmt.Errorf("subtype %d holds %d octets, want %d before the peer address", subtype, len(message), addressAt)
	}
	addressFamily := binary.BigEndian.Uint16(message[addressAt-2:])
	var addressOctets int
	switch addressFamily {
	case mrtDumpAddressIPv4:
		addressOctets = 4
	case mrtDumpAddressIPv6:
		addressOctets = 16
	default:
		return mrtDumpRecord{}, fmt.Errorf("address family %d is neither IPv4 nor IPv6", addressFamily)
	}
	if len(message) < addressAt+addressOctets {
		return mrtDumpRecord{}, fmt.Errorf("subtype %d ends inside the peer address", subtype)
	}
	peer, valid := netip.AddrFromSlice(message[addressAt : addressAt+addressOctets])
	if !valid {
		return mrtDumpRecord{}, errors.New("the peer address is not an address")
	}
	return mrtDumpRecord{kind: format.kind, peer: peer}, nil
}
