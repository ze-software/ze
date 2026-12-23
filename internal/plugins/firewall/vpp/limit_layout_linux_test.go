// Design: docs/architecture/firewall/fw-6-firewall-vpp.md -- the frames and the fragments the tables of a limit tell apart
// Related: limit_layout_linux.go -- layoutTables, inFrame and rootMask
// Related: ops_limit_linux.go -- recognizeLimitTables

//go:build linux

package firewallvpp

import (
	"bytes"
	"encoding/hex"
	"reflect"
	"slices"
	"testing"

	"github.com/ze-software/ze/internal/component/firewall"
)

// octetsAt answers length octets that are zero but for the hex strings of set,
// each at its offset.
func octetsAt(t *testing.T, length int, set map[int]string) []byte {
	t.Helper()
	octets := make([]byte, length)
	for offset, text := range set {
		value, err := hex.DecodeString(text)
		if err != nil {
			t.Fatal(err)
		}
		copy(octets[offset:], value)
	}
	return octets
}

func plannedLimits(t *testing.T, terms ...firewall.Term) []termLimit {
	t.Helper()
	limits, err := planLimits(inputTable(terms...))
	if err != nil {
		t.Fatal(err)
	}
	return limits
}

func assertTables(t *testing.T, step string, got, want []sessionTable) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("%s: %d tables, want %d", step, len(got), len(want))
	}
	for i := range want {
		if !bytes.Equal(got[i].mask, want[i].mask) {
			t.Errorf("%s table %d: mask\n%x, want\n%x", step, i, got[i].mask, want[i].mask)
		}
		if !reflect.DeepEqual(got[i].matches, want[i].matches) {
			t.Errorf("%s table %d: matches\n%x, want\n%x", step, i, got[i].matches, want[i].matches)
		}
		if !slices.Equal(got[i].policers, want[i].policers) {
			t.Errorf("%s table %d: policers %v, want %v", step, i, got[i].policers, want[i].policers)
		}
	}
}

// VALIDATES: the octets VPP compares on a main interface for the config of the
// page, "tcp/22 limited": the EtherType, the fragment offset, the protocol and
// the port in the first step, and no port in the step for later fragments. A
// frame with a tag of VLAN id 0 has a table of its own, four octets further on,
// with one session for each tag type.
// PREVENTS: a session that reads the port of a fragment that has none, and one
// that reads the wrong octets of a tagged frame.
func TestTablesOfOneLimit(t *testing.T) {
	limits := plannedLimits(t, sshTerm(1_000_000))
	layouts := frameLayouts(ethernetHeaderOctets)
	tagTypes := []string{"8100", "88a8", "9100", "9200"}

	firstTagged, laterTagged := make([][]byte, 0, 4), make([][]byte, 0, 4)
	for _, tagType := range tagTypes {
		firstTagged = append(firstTagged, octetsAt(t, 48, map[int]string{12: tagType, 16: "0800", 27: "06", 40: "0016"}))
		laterTagged = append(laterTagged, octetsAt(t, 32, map[int]string{12: tagType, 16: "0800", 27: "06"}))
	}
	assertTables(t, "first", layoutTables(firstFragments(limits), []uint32{3}, layouts), []sessionTable{
		{
			mask:     octetsAt(t, 48, map[int]string{12: "ffff", 20: "1fff", 23: "ff", 36: "ffff"}),
			matches:  [][]byte{octetsAt(t, 48, map[int]string{12: "0800", 23: "06", 36: "0016"})},
			policers: []uint32{3},
		},
		{
			mask:     octetsAt(t, 48, map[int]string{12: "ffff0fffffff", 24: "1fff", 27: "ff", 40: "ffff"}),
			matches:  firstTagged,
			policers: []uint32{3, 3, 3, 3},
		},
	})
	assertTables(t, "later", layoutTables(laterFragments(limits), []uint32{3}, layouts), []sessionTable{
		{
			mask:     octetsAt(t, 32, map[int]string{12: "ffff", 23: "ff"}),
			matches:  [][]byte{octetsAt(t, 32, map[int]string{12: "0800", 23: "06"})},
			policers: []uint32{3},
		},
		{
			mask:     octetsAt(t, 32, map[int]string{12: "ffff0fffffff", 27: "ff"}),
			matches:  laterTagged,
			policers: []uint32{3, 3, 3, 3},
		},
	})
}

// VALIDATES: two limits that compare the same octets, "tcp/22 and udp/53
// limited", share the tables of each step, each session with its own policer.
// PREVENTS: a table for each term where one does, and a session that names the
// policer of the other term.
func TestTablesOfTwoLimits(t *testing.T) {
	limits := plannedLimits(t, sshTerm(1_000_000), dnsTerm(500_000))
	const vlan = ethernetHeaderOctets + vlanTagOctets
	layouts := frameLayouts(vlan)

	assertTables(t, "first", layoutTables(firstFragments(limits), []uint32{3, 4}, layouts), []sessionTable{{
		mask: octetsAt(t, 48, map[int]string{16: "ffff", 24: "1fff", 27: "ff", 40: "ffff"}),
		matches: [][]byte{
			octetsAt(t, 48, map[int]string{16: "0800", 27: "06", 40: "0016"}),
			octetsAt(t, 48, map[int]string{16: "0800", 27: "11", 40: "0035"}),
		},
		policers: []uint32{3, 4},
	}})
	assertTables(t, "later", layoutTables(laterFragments(limits), []uint32{3, 4}, layouts), []sessionTable{{
		mask: octetsAt(t, 32, map[int]string{16: "ffff", 27: "ff"}),
		matches: [][]byte{
			octetsAt(t, 32, map[int]string{16: "0800", 27: "06"}),
			octetsAt(t, 32, map[int]string{16: "0800", 27: "11"}),
		},
		policers: []uint32{3, 4},
	}})
}

// VALIDATES: two terms of one protocol give a later fragment to the first of
// them, as the ACL does.
// PREVENTS: a second session for the same octets, which VPP would let replace the
// first.
func TestLaterFragmentsTakeTheFirstTerm(t *testing.T) {
	limits := plannedLimits(t, sshTerm(1_000_000), limitTerm("web", 500_000, protocolPort("tcp", 80)...))
	tables := layoutTables(laterFragments(limits), []uint32{3, 4}, frameLayouts(ethernetHeaderOctets+vlanTagOctets))
	if len(tables) != 1 {
		t.Fatalf("%d tables, want 1", len(tables))
	}
	if !slices.Equal(tables[0].policers, []uint32{3}) {
		t.Errorf("policers = %v, want the one of the first term alone", tables[0].policers)
	}
}

// VALIDATES: inFrame puts a header mask behind the octets of its frame, answers
// whole vectors, leaves out those the mask does not read, and stays within the
// five a VPP table holds at the furthest IP header.
// PREVENTS: a mask VPP refuses for its length, and one laid out from the start of
// the IP header, while VPP reads from the start of the frame.
func TestInFrame(t *testing.T) {
	for _, tc := range []struct {
		name     string
		ipOffset int
		octet    int // The last octet the mask reads, from the IP header.
		want     int // Octets of the result.
	}{
		{name: "nothing read", ipOffset: 14, octet: -1, want: 16},
		{name: "protocol", ipOffset: 14, octet: ipv4ProtocolOctet, want: 32},
		{name: "last octet of a vector", ipOffset: 14, octet: 17, want: 32},
		{name: "first octet of the next", ipOffset: 14, octet: 18, want: 48},
		{name: "protocol behind one tag", ipOffset: 18, octet: ipv4ProtocolOctet, want: 32},
		{name: "end of the window behind two tags", ipOffset: 22, octet: ipv4WindowOctets - 1, want: 80},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mask := make([]byte, ipv4WindowOctets)
			if tc.octet >= 0 {
				mask[tc.octet] = 0xff
			}
			before := bytes.Repeat([]byte{0xaa}, tc.ipOffset)
			got := frameLayout{ipOffset: tc.ipOffset}.inFrame(before, mask, mask)
			if len(got) != tc.want {
				t.Fatalf("%d octets, want %d", len(got), tc.want)
			}
			if len(got) > 5*classifyVectorOctets {
				t.Errorf("%d octets, and a table holds 80", len(got))
			}
			if !bytes.Equal(got[:tc.ipOffset], before) {
				t.Errorf("octets before the IP header = %x, want %x", got[:tc.ipOffset], before)
			}
			want := make([]byte, tc.want-tc.ipOffset)
			copy(want, mask)
			if !bytes.Equal(got[tc.ipOffset:], want) {
				t.Errorf("octets from the IP header = %x, want %x", got[tc.ipOffset:], want)
			}
		})
	}
}

// VALIDATES: Ze knows its own tables among all of VPP's: the ones with a session
// of its tag, the roots, and an empty one in front of either.
// PREVENTS: a table whose create VPP did not answer staying in VPP for good, and
// a table of another owner deleted.
func TestRecognizeLimitTables(t *testing.T) {
	plain := make([]byte, classifyVectorOctets)
	got := recognizeLimitTables([]classifyTable{
		{index: 0, next: noTable, mask: plain},
		{index: 1, next: noTable, mask: plain, sessions: 1},
		{index: 2, next: 6, mask: rootMask(ethernetHeaderOctets)},
		{index: 3, next: 2, mask: plain},
		{index: 4, next: 6, mask: plain},
		{index: 5, next: 1, mask: plain},
		{index: 6, next: noTable, mask: plain, sessions: 2, policers: []uint32{7, 8}},
		{index: 7, next: noTable, mask: rootMask(0)},
	})
	want := []heldLimitTable{
		{index: 2, next: 6, root: true, ipOffset: ethernetHeaderOctets},
		{index: 6, next: noTable, policers: []uint32{7, 8}},
		{index: 3, next: 2},
		{index: 4, next: 6},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("tables = %+v, want %+v", got, want)
	}
}
