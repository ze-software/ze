// Design: docs/architecture/fib/fib-vpp-route-ownership.md -- the fix of a table-id that is not active yet
// Related: doctor_table.go -- tableIDDoctorFindings

package fibvpp

import (
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/privilege"
)

// TestTableIDFindingWithRetainedMPLSFallback checks the fix of the finding for a
// committed table-id that is not active yet, against the fallbacks the writer
// retains.
//
// VALIDATES: AC-24 -- the restart is the fix whatever table a retained fallback
// is in, because the next writer restores it there and it blocks no route.
// PREVENTS: a finding that tells the operator not to restart.
func TestTableIDFindingWithRetainedMPLSFallback(t *testing.T) {
	const committed = uint32(9)
	prefix := netip.MustParsePrefix("198.51.100.0/24")
	cases := map[string]struct {
		writerTable   uint32
		fallbackTable uint32
		mpls          bool
	}{
		"MPLS fallback in the default table":  {writerTable: 0, fallbackTable: 0, mpls: true},
		"MPLS fallback in the writer's table": {writerTable: 7, fallbackTable: 7, mpls: true},
		"MPLS fallback in a third table":      {writerTable: 7, fallbackTable: 1001, mpls: true},
		"MPLS fallback in the new table":      {writerTable: 7, fallbackTable: committed, mpls: true},
		"IP fallback in the writer's table":   {writerTable: 7, fallbackTable: 7, mpls: false},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			f := newFibVPP(&mockBackend{})
			f.ipTableID = tc.writerTable
			f.srv6Backend = &govppSRv6Backend{fallbacks: map[srv6RouteKey]*srv6Fallback{
				{prefix: prefix, table: tc.fallbackTable}: {Prefix: prefix, Table: tc.fallbackTable, MPLS: tc.mpls, Confirmed: true},
			}}

			findings := tableIDDoctorFindings(f, committed)
			require.Len(t, findings, 1)
			assert.Equal(t, codeTableIDPending, findings[0].Code)
			assert.Equal(t, privilege.RestartRemedy(), findings[0].Fix)
			assert.NotContains(t, findings[0].Message, "Do not restart Ze")
		})
	}
}
