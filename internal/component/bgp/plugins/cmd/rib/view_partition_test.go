// Detail: show_rib_provider.go -- the bgp provider's views, | reason and | graph marked as replacing the answer

package rib

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	// The BGP value kinds the bgp provider's `| limit` keys name.
	_ "github.com/ze-software/ze/internal/component/bgp/plugin"
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/core/rib/ribrows"
)

// TestRIBViewEndsTheCommandData asks whether a view of `show rib bgp`, a
// catalog view (`| status`, `| summary`, `| count`), one of show rib's shared
// views marked as replacing the answer (`| totals`, `| histogram`) or one of
// the bgp provider's (`| graph`, `| reason`), ends the operations the
// dispatcher hands the RIB.
//
// Method: the dispatcher reads each line; its refusal and fix, or the
// operations it hands the command, are checked. The provider partition writes
// the fix in the shorthand `show rib bgp`, and hands the selecting
// `| limit protocol bgp` stage first.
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
		{"show rib bgp | status | limit peer edge1", "show rib bgp | limit peer edge1 | status"},
		{"show rib bgp | summary | limit family ipv4/unicast", "show rib bgp | limit family ipv4/unicast | summary"},
		{"show rib bgp | status | received", "show rib bgp | received | status"},
		{"show rib bgp | totals | received", "show rib bgp | received | totals"},
		{"show rib bgp | histogram | best", "show rib bgp | best | histogram"},
		{"show rib bgp | count | limit peer edge1", "show rib bgp | limit peer edge1 | count"},
		{"show rib bgp | status | totals", "show rib bgp | totals"},
		{"show rib bgp | histogram | graph", "show rib bgp | graph"},
		{"show rib bgp | best | reason | limit peer edge1", "show rib bgp | best | limit peer edge1 | reason"},
		{"show rib bgp | best | reason | cidr-only", "show rib bgp | best | cidr-only | reason"},
		{"show rib bgp | best | count | reason", "show rib bgp | best | reason"},
	} {
		line, err := command.ReadDispatchLineWith(tc.input, deletedShowRIBResolver)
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
		{"show rib bgp | received | status | summary", []string{"limit", pipeOpReceived, pipeOpStatus}},
		{"show rib bgp | totals | status", []string{"limit", ribrows.ViewTotals}},
		{"show rib bgp | graph | count", []string{"limit", pipeOpGraph}},
		{"show rib bgp | best | reason | count", []string{"limit", ribrows.ViewBest, pipeOpReason}},
	} {
		line, err := command.ReadDispatchLineWith(tc.input, deletedShowRIBResolver)
		require.NoError(t, err, tc.input)
		require.NoError(t, line.ResidualRefusal(), tc.input)
		var names []string
		for _, op := range line.DeclaredOperations() {
			names = append(names, op.Name)
		}
		require.Equal(t, tc.declared, names, "%s: the operations handed the RIB", tc.input)
	}
}
