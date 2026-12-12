// Detail: rib.go -- registerPipeFilters marks | totals, | histogram, | graph and | reason as views

package rib

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	// The BGP value kinds the `| limit` keys of show bgp rib name.
	_ "github.com/ze-software/ze/internal/component/bgp/plugin"
	"github.com/ze-software/ze/internal/component/command"
)

// TestRIBViewEndsTheCommandData asks whether a view of `show bgp rib`, a
// catalog view (`| status`, `| summary`, `| count`) or one of the RIB's own
// marked as replacing the answer (`| totals`, `| histogram`, `| graph`,
// `| reason`), ends
// the operations the dispatcher hands the RIB.
//
// Method: the dispatcher reads each line; its refusal and fix, or the
// operations it hands the command, are checked.
//
// VALIDATES: spec-cli-command-rationalization-families, "Operations after a
// view", and the row on `| limit` as pre-processing
// (docs/architecture/api/commands.md, Design decisions): a `| limit` or a
// scope typed after a view is refused with the reordered line as the fix, a
// second view of the RIB's own name is refused with the later view alone, and
// a catalog operation after a view is not handed to the RIB.
// PREVENTS: the RIB folding a `| limit` typed after `| status` into the
// narrowing before the count, or handed a scope it applies after its counts
// exist.
func TestRIBViewEndsTheCommandData(t *testing.T) {
	for _, tc := range []struct{ input, wantFix string }{
		{"show bgp rib | status | limit peer edge1", "show bgp rib | limit peer edge1 | status"},
		{"show bgp rib | summary | limit family ipv4/unicast", "show bgp rib | limit family ipv4/unicast | summary"},
		{"show bgp rib | status | received", "show bgp rib | received | status"},
		{"show bgp rib | totals | received", "show bgp rib | received | totals"},
		{"show bgp rib | histogram | best", "show bgp rib | best | histogram"},
		{"show bgp rib | count | limit peer edge1", "show bgp rib | limit peer edge1 | count"},
		{"show bgp rib | status | totals", "show bgp rib | totals"},
		{"show bgp rib | histogram | graph", "show bgp rib | graph"},
		{"show bgp rib | best | reason | limit peer edge1", "show bgp rib | best | limit peer edge1 | reason"},
		{"show bgp rib | best | reason | cidr-only", "show bgp rib | best | cidr-only | reason"},
		{"show bgp rib | best | count | reason", "show bgp rib | best | reason"},
	} {
		line, err := command.ReadDispatchLine(tc.input)
		require.NoError(t, err, tc.input)
		refusal := line.ResidualRefusal()
		require.Error(t, refusal, "%s must be refused before the RIB is asked", tc.input)
		require.True(t, strings.HasSuffix(refusal.Error(), "\nfix: "+tc.wantFix),
			"%s: the fix must be %q, got %q", tc.input, tc.wantFix, refusal.Error())
	}

	for _, tc := range []struct {
		input    string
		declared []string
	}{
		{"show bgp rib | received | status | summary", []string{pipeOpReceived, pipeOpStatus}},
		{"show bgp rib | totals | status", []string{pipeOpTotals}},
		{"show bgp rib | graph | count", []string{pipeOpGraph}},
		{"show bgp rib | best | reason | count", []string{pipeOpBest, pipeOpReason}},
	} {
		line, err := command.ReadDispatchLine(tc.input)
		require.NoError(t, err, tc.input)
		require.NoError(t, line.ResidualRefusal(), tc.input)
		var names []string
		for _, op := range line.DeclaredOperations() {
			names = append(names, op.Name)
		}
		require.Equal(t, tc.declared, names, "%s: the operations handed the RIB", tc.input)
	}
}
