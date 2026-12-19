package fixture

import (
	"encoding/binary"
	"net/netip"
	"os"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// mrtDumpTestRecord builds one BGP4MP record (type 16, or 17 with its
// microseconds) of the subtype and peer given, with two octets after the
// addresses.
func mrtDumpTestRecord(recordType, subtype uint16, peer string) []byte {
	address := netip.MustParseAddr(peer)
	asnOctets := 4
	if slices.Contains([]uint16{4, 5, 7, 9, 11}, subtype) {
		asnOctets = 8
	}
	var message []byte
	if recordType == mrtDumpTypeBGP4MPET {
		message = append(message, 0, 0, 0, 9)
	}
	message = append(message, make([]byte, asnOctets+2)...)
	family := uint16(1)
	if address.Is6() {
		family = 2
	}
	message = binary.BigEndian.AppendUint16(message, family)
	message = append(message, address.AsSlice()...)
	message = append(message, address.AsSlice()...)
	message = append(message, 0, 6)

	record := binary.BigEndian.AppendUint32(nil, 1)
	record = binary.BigEndian.AppendUint16(record, recordType)
	record = binary.BigEndian.AppendUint16(record, subtype)
	record = binary.BigEndian.AppendUint32(record, uint32(len(message))) //nolint:gosec // a record of a few dozen octets
	return append(record, message...)
}

// VALIDATES: every BGP4MP subtype is read with its own AS width and direction,
// behind both record types and for both address families, and a record of
// another type is stepped over.
// PREVENTS: an ADD-PATH or four-octet AS record read at the wrong offset, which
// names another peer and hides a leak.
func TestParseMRTDumpReadsEverySubtype(t *testing.T) {
	for _, test := range []struct {
		subtype uint16
		want    mrtDumpKind
	}{
		{0, mrtDumpStateChange},
		{1, mrtDumpReceived},
		{4, mrtDumpReceived},
		{5, mrtDumpStateChange},
		{6, mrtDumpSent},
		{7, mrtDumpSent},
		{8, mrtDumpReceived},
		{9, mrtDumpReceived},
		{10, mrtDumpSent},
		{11, mrtDumpSent},
	} {
		for _, recordType := range []uint16{mrtDumpTypeBGP4MP, mrtDumpTypeBGP4MPET} {
			for _, peer := range []string{mrtFilterCoveredPeer, "2001:db8::2"} {
				data := mrtDumpTestRecord(recordType, test.subtype, peer)
				// TABLE_DUMP_V2 (13): not a BGP4MP record.
				data = append(data, 0, 0, 0, 1, 0, 13, 0, 1, 0, 0, 0, 2, 0xff, 0xff)
				data = append(data, mrtDumpTestRecord(mrtDumpTypeBGP4MP, 5, mrtFilterUncoveredPeer)...)
				records, err := parseMRTDump(data)
				require.NoError(t, err)
				assert.Equal(t, []mrtDumpRecord{
					{kind: test.want, peer: netip.MustParseAddr(peer)},
					{kind: mrtDumpStateChange, peer: netip.MustParseAddr(mrtFilterUncoveredPeer)},
				}, records, "type %d subtype %d peer %s", recordType, test.subtype, peer)
			}
		}
	}
}

// VALIDATES: a dump the reader cannot read whole is refused.
// PREVENTS: a half-written file, or a record the check does not know, read as a
// dump that holds no leak.
func TestParseMRTDumpRefusesWhatItCannotRead(t *testing.T) {
	whole := mrtDumpTestRecord(mrtDumpTypeBGP4MP, 4, mrtFilterCoveredPeer)
	for cut := 1; cut < len(whole); cut++ {
		_, err := parseMRTDump(whole[:cut])
		require.Error(t, err, "cut at %d", cut)
	}
	_, err := parseMRTDump(mrtDumpTestRecord(mrtDumpTypeBGP4MP, 2, mrtFilterCoveredPeer))
	require.ErrorContains(t, err, "subtype 2")

	otherFamily := mrtDumpTestRecord(mrtDumpTypeBGP4MP, 1, mrtFilterCoveredPeer)
	otherFamily[mrtDumpHeaderOctets+7] = 3
	_, err = parseMRTDump(otherFamily)
	require.ErrorContains(t, err, "address family 3")

	// Whole records whose message is too short: no microseconds, no AS
	// numbers, a peer address that ends early.
	for _, short := range [][]byte{
		{0, 0, 0, 1, 0, 17, 0, 4, 0, 0, 0, 2, 0, 0},
		{0, 0, 0, 1, 0, 16, 0, 4, 0, 0, 0, 2, 0, 0},
		{0, 0, 0, 1, 0, 16, 0, 1, 0, 0, 0, 10, 0, 1, 0, 2, 0, 0, 0, 1, 127, 0},
	} {
		_, err = parseMRTDump(short)
		require.Error(t, err)
	}
}

// VALIDATES: each phase accepts the dump its filter allows and refuses each way
// the filter can fail: a leak, a missing direction, a missing state change, a
// message recorded while nobody is selected.
// PREVENTS: a check that passes on an empty dump or on a filter that fails open.
func TestMRTPeerFilterDumpPhases(t *testing.T) {
	const (
		phaseCovered = "covered"
		phaseNone    = "none"
	)
	dump := func(records ...[]byte) []byte { return slices.Concat(records...) }
	received := mrtDumpTestRecord(mrtDumpTypeBGP4MP, 4, mrtFilterCoveredPeer)
	sent := mrtDumpTestRecord(mrtDumpTypeBGP4MP, 7, mrtFilterCoveredPeer)
	leak := mrtDumpTestRecord(mrtDumpTypeBGP4MP, 4, mrtFilterUncoveredPeer)
	other := mrtDumpTestRecord(mrtDumpTypeBGP4MP, 7, "127.0.0.9")
	stateCovered := mrtDumpTestRecord(mrtDumpTypeBGP4MP, 5, mrtFilterCoveredPeer)
	stateUncovered := mrtDumpTestRecord(mrtDumpTypeBGP4MP, 5, mrtFilterUncoveredPeer)
	states := dump(stateCovered, stateUncovered)

	for _, test := range []struct {
		name    string
		phase   string
		files   map[string][]byte
		refusal string
	}{
		{name: "covered", phase: phaseCovered, files: map[string][]byte{
			mrtFilterUpdatesFile: dump(received, sent), mrtFilterAllFile: dump(states, received),
		}},
		{name: "covered, nothing sent", phase: phaseCovered, refusal: "no sent message", files: map[string][]byte{
			mrtFilterUpdatesFile: received, mrtFilterAllFile: dump(states, received),
		}},
		{name: "covered, nothing received", phase: phaseCovered, refusal: "no received message", files: map[string][]byte{
			mrtFilterUpdatesFile: sent, mrtFilterAllFile: dump(states, received),
		}},
		{name: "covered, a leak in updates", phase: phaseCovered, refusal: "does not cover", files: map[string][]byte{
			mrtFilterUpdatesFile: dump(received, sent, leak), mrtFilterAllFile: dump(states, received),
		}},
		{name: "covered, a leak in all", phase: phaseCovered, refusal: "does not cover", files: map[string][]byte{
			mrtFilterUpdatesFile: dump(received, sent), mrtFilterAllFile: dump(states, received, leak),
		}},
		{name: "covered, a third peer", phase: phaseCovered, refusal: "127.0.0.9", files: map[string][]byte{
			mrtFilterUpdatesFile: dump(received, sent, other), mrtFilterAllFile: dump(states, received),
		}},
		{name: "covered, no message in all", phase: phaseCovered, refusal: "no message for covered peer", files: map[string][]byte{
			mrtFilterUpdatesFile: dump(received, sent), mrtFilterAllFile: states,
		}},
		{name: "covered, a state change lost", phase: phaseCovered, refusal: "no state change for " + mrtFilterUncoveredPeer, files: map[string][]byte{
			mrtFilterUpdatesFile: dump(received, sent), mrtFilterAllFile: dump(stateCovered, received),
		}},
		{name: "covered, no updates file", phase: phaseCovered, refusal: mrtFilterUpdatesFile, files: map[string][]byte{
			mrtFilterAllFile: dump(states, received),
		}},
		{name: "none, no updates file", phase: phaseNone, files: map[string][]byte{mrtFilterNoneAll: states}},
		{name: "none, an empty updates file", phase: phaseNone, files: map[string][]byte{
			mrtFilterNoneUpdates: {}, mrtFilterNoneAll: states,
		}},
		{name: "none, a record in updates", phase: phaseNone, refusal: "want no record", files: map[string][]byte{
			mrtFilterNoneUpdates: received, mrtFilterNoneAll: states,
		}},
		{name: "none, a message in all", phase: phaseNone, refusal: "selects nobody", files: map[string][]byte{
			mrtFilterNoneAll: dump(states, received),
		}},
		{name: "none, a state change lost", phase: phaseNone, refusal: "no state change for " + mrtFilterCoveredPeer, files: map[string][]byte{
			mrtFilterNoneAll: stateUncovered,
		}},
		{name: "none, no all file", phase: phaseNone, refusal: mrtFilterNoneAll},
		{name: "another phase", phase: "some", refusal: mrtPeerFilterDumpUsage},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Chdir(t.TempDir())
			for name, data := range test.files {
				require.NoError(t, os.WriteFile(name, data, 0o600))
			}
			err := mrtPeerFilterDump(t.Context(), []string{test.phase})
			if test.refusal == "" {
				require.NoError(t, err)
				return
			}
			require.ErrorContains(t, err, test.refusal)
		})
	}
	require.ErrorContains(t, mrtPeerFilterDump(t.Context(), nil), mrtPeerFilterDumpUsage)
}
