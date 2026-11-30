// Design: docs/architecture/l2tp/subscriber-session-model.md -- canonical subscriber identity
// Related: id.go -- shared formatter for every access transport

package subscriber

import "testing"

// TestSessionID preserves the existing names and proves that neither access
// namespace nor the full transport identifier is lost by the shared formatter.
func TestSessionID(t *testing.T) {
	cases := []struct {
		name      string
		access    AccessType
		transport uint64
		session   uint16
		want      string
	}{
		{"l2tp", AccessL2TP, 7, 9, "l2tp-7-9"},
		{"pppoe", AccessPPPoE, 7, 9, "pppoe-7-9"},
		{"pppoe-full-index", AccessPPPoE, 65543, 9, "pppoe-65543-9"},
		{"maximum-identifiers", AccessL2TP, ^uint64(0), ^uint16(0), "l2tp-18446744073709551615-65535"},
		{"open-namespace", AccessType("ipoe"), 7, 9, "ipoe-7-9"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := SessionID(tc.access, tc.transport, tc.session); got != tc.want {
				t.Fatalf("subscriber ID = %q, want %q", got, tc.want)
			}
		})
	}
}

// TestParseIDAdmitsOnlyIssuedIDs proves the boundary parser admits exactly the
// IDs the transports issue and names their access type.
// VALIDATES: an L2TP Birth text and a SessionID-built PPPoE ID are admitted.
// PREVENTS: a numeric L2TP label pair, a zero Birth, a noncanonical PPPoE
// spelling or another namespace being taken for a subscriber's identity.
func TestParseIDAdmitsOnlyIssuedIDs(t *testing.T) {
	admitted := []struct {
		id   string
		want AccessType
	}{
		{"l2tp-0000000000000001000000000029002a", AccessL2TP},
		{SessionID(AccessPPPoE, 7, 9), AccessPPPoE},
		{SessionID(AccessPPPoE, 65543, 9), AccessPPPoE},
		{SessionID(AccessPPPoE, ^uint64(0), ^uint16(0)), AccessPPPoE},
	}
	for _, tc := range admitted {
		got, err := ParseID(tc.id)
		if err != nil {
			t.Fatalf("issued ID %q refused: %v", tc.id, err)
		}
		if got != tc.want {
			t.Fatalf("ID %q names access %q, want %q", tc.id, got, tc.want)
		}
	}
	refused := []string{
		"",
		"l2tp-7-42",
		"l2tp-00000000000000000000000000000000",
		"l2tp-0000000000000001000000000029002A",
		"pppoe-7",
		"pppoe-07-9",
		"pppoe-7-09",
		"pppoe-+7-9",
		"pppoe-7-65536",
		"pppoe-18446744073709551616-9",
		"pppoe-7-9-1",
		"ipoe-7-9",
		"7-9",
	}
	for _, id := range refused {
		if access, err := ParseID(id); err == nil {
			t.Fatalf("ID %q admitted as access %q", id, access)
		}
	}
}
