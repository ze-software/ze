// Design: docs/architecture/bgp/structural-forwarding.md -- the one time budget of a peer-up replay
// Related: rib.go -- commandDecls, the declarations under test
package adj_rib_in

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/bgp/ribevents"
)

// VALIDATES: the two commands with which bgp-rs and bgp-rr read this store for a
// peer-up replay, the pages with the question about the sources and the
// eligibility of a route, declare the whole replay budget as their timeout.
// Every other command declares none and keeps the engine's default.
// PREVENTS: the engine ending a page read after 30 seconds, which fails a replay
// whose page needs 40 although its owner would have waited.
func TestReplayReadsDeclareTheBudget(t *testing.T) {
	want := map[string]time.Duration{
		ribevents.ReplayRoutesCommand: ribevents.ReplayTimeBudget,
		eligibilityCommand:            ribevents.ReplayTimeBudget,
	}
	seen := 0
	for _, decl := range commandDecls() {
		declared := time.Duration(decl.Timeout) * time.Second
		require.Equal(t, want[decl.Name], declared, decl.Name)
		if _, reads := want[decl.Name]; reads {
			seen++
		}
	}
	require.Equal(t, len(want), seen, "both commands of the replay are declared")
}
