// Design: docs/architecture/meta/filter-community.md -- the RFC 7999 Section 3.1 agreement.
// Related: doctor.go -- blackholeWithheldFindings

package filter_community

import (
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/core/policygroup"
)

// TestDoctorBlackholeWithheldAsksForConsent reads the row of a peer with no
// agreement.
//
// RFC 7999 Section 3.1: "In a bilateral peering relationship, use of the
// BLACKHOLE community MUST be agreed upon by the two networks before
// advertising it."
//
// VALIDATES: the message says that the agreement is added only when the other
// network agreed to it.
// PREVENTS: an operator pasting the fix and advertising BLACKHOLE to a network
// that never agreed.
func TestDoctorBlackholeWithheldAsksForConsent(t *testing.T) {
	config := map[string]any{
		"session": map[string]any{"asn": map[string]any{"local": "65000"}},
		"peer": map[string]any{
			"customer": map[string]any{
				"connection": map[string]any{"remote": map[string]any{"ip": "10.0.0.1"}},
				"session":    map[string]any{"asn": map[string]any{"remote": "65001"}},
				"blackhole":  map[string]any{"prefixes": []any{"192.0.2.0/24"}},
			},
			"transit": map[string]any{
				"connection": map[string]any{"remote": map[string]any{"ip": "10.0.0.2"}},
				"session":    map[string]any{"asn": map[string]any{"remote": "65002"}},
			},
		},
	}
	rows := blackholeWithheldFindings(config, policygroup.Lookup{})
	if len(rows) != 1 {
		t.Fatalf("diagnostics = %+v, want one for transit", rows)
	}
	if !strings.Contains(rows[0].Message, "Add the agreement only when that network agreed to it.") {
		t.Fatalf("message %q does not ask for the agreement of the other network", rows[0].Message)
	}
}
