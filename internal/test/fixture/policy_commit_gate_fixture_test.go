// Design: docs/architecture/config/apply-ordering.md -- where a section apply runs in a commit that moves an interface
// Related: policy_commit_gate_fixture.go -- the gate under test

package fixture

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	gatePrefix   = "203.0.113.0/24"
	gateState    = "chain hold\nmaster red\n"
	gateAddition = `{"static/table/default/route/203.0.113.0/24":{"blackhole":{}}}`
)

// testPolicyGate answers a gate in an empty directory. Its kernel answers gateState, and its
// daemon has ended when ended says so.
func testPolicyGate(t *testing.T, mode string, ended func() bool) *policyCommitGate {
	t.Helper()
	t.Chdir(t.TempDir())
	gate, err := newPolicyCommitGate([]string{mode, gatePrefix})
	require.NoError(t, err)
	gate.kernel = func(context.Context) (string, error) { return gateState, nil }
	gate.daemon = func() (func() bool, error) { return ended, nil }
	gate.attempts, gate.delay = 3, time.Millisecond
	return gate
}

func staticAdds(added string) []sdk.ConfigDiffSection {
	return []sdk.ConfigDiffSection{{Root: policyGateRoot, Added: added}}
}

func daemonRuns() bool { return false }

// VALIDATES: the gate stays out of each commit that does not add its prefix, so a commit that
// goes back to the old config passes.
// PREVENTS: a gate that refuses the way back, or a commit that the test does not mean.
//
// MUTATION: let addsStaticRoute read Removed beside Added, and "the way back" is refused. Drop
// the slash before the prefix, and "a longer name" is refused.
func TestPolicyCommitGatePassesOtherCommits(t *testing.T) {
	for name, sections := range map[string][]sdk.ConfigDiffSection{
		"no section":    nil,
		"nothing added": staticAdds(""),
		"another route": staticAdds(`{"static/table/default/route/192.0.2.0/24":{}}`),
		"a longer name": staticAdds(`{"static/table/default/route/1203.0.113.0/24":{}}`),
		"the way back":  {{Root: policyGateRoot, Removed: gateAddition}},
		"another root":  {{Root: "interface", Added: gateAddition}},
	} {
		t.Run(name, func(t *testing.T) {
			gate := testPolicyGate(t, policyGateModeRefuse, daemonRuns)
			require.NoError(t, gate.apply(t.Context(), sections))
			assert.NoFileExists(t, policyGateReceipt)
		})
	}
}

// VALIDATES: `refuse` writes what the kernel holds and then fails the commit.
// PREVENTS: a commit that goes through, and a receipt with nothing in it.
//
// MUTATION: return nil in place of the refusal in apply.
func TestPolicyCommitGateRefuses(t *testing.T) {
	gate := testPolicyGate(t, policyGateModeRefuse, func() bool {
		t.Error("a gate that refuses waits for nobody")
		return true
	})
	require.ErrorContains(t, gate.apply(t.Context(), staticAdds(gateAddition)), "refuses this commit on purpose")
	receipt, err := os.ReadFile(policyGateReceipt)
	require.NoError(t, err)
	assert.Equal(t, gateState, string(receipt))
}

// VALIDATES: `wait` has written the receipt when it begins to wait, and ends with the daemon.
// PREVENTS: a gate that outlives the daemon a test killed.
//
// MUTATION: write the receipt after the Poll in apply, and the first look finds no file.
func TestPolicyCommitGateWaitsForTheEndOfTheDaemon(t *testing.T) {
	looks := 0
	gate := testPolicyGate(t, policyGateModeWait, func() bool {
		looks++
		assert.FileExists(t, policyGateReceipt)
		return looks == 2
	})
	require.ErrorContains(t, gate.apply(t.Context(), staticAdds(gateAddition)), "the daemon ended")
	assert.Equal(t, 2, looks)
}

// VALIDATES: a wait that nobody ends fails the commit, and says why.
// PREVENTS: a commit that goes through because the test forgot its daemon.
//
// MUTATION: return nil at the end of apply.
func TestPolicyCommitGateEndsAForgottenWait(t *testing.T) {
	gate := testPolicyGate(t, policyGateModeWait, daemonRuns)
	require.ErrorContains(t, gate.apply(t.Context(), staticAdds(gateAddition)), "nobody stopped the daemon")
}

// VALIDATES: a gate that cannot read the kernel, or find the daemon, fails the commit and
// leaves no receipt.
// PREVENTS: a test that takes an empty receipt for the state of the kernel.
//
// MUTATION: write the receipt before the error of kernel is judged.
func TestPolicyCommitGateLeavesNoReceiptWithoutAnAnswer(t *testing.T) {
	broken := errors.New("no answer")
	for name, breakIt := range map[string]func(*policyCommitGate){
		"the kernel": func(g *policyCommitGate) {
			g.kernel = func(context.Context) (string, error) { return "", broken }
		},
		"the daemon": func(g *policyCommitGate) {
			g.daemon = func() (func() bool, error) { return nil, broken }
		},
	} {
		t.Run(name, func(t *testing.T) {
			gate := testPolicyGate(t, policyGateModeRefuse, daemonRuns)
			breakIt(gate)
			require.ErrorIs(t, gate.apply(t.Context(), staticAdds(gateAddition)), broken)
			assert.NoFileExists(t, policyGateReceipt)
		})
	}
}

// VALIDATES: a wrong command line is refused.
// PREVENTS: a gate with a mistyped mode, which would wait where the test wants a refusal.
//
// MUTATION: drop the default of the switch in newPolicyCommitGate.
func TestPolicyCommitGateArguments(t *testing.T) {
	for _, args := range [][]string{nil, {policyGateModeWait}, {"hold", gatePrefix}, {policyGateModeWait, gatePrefix, "more"}} {
		_, err := newPolicyCommitGate(args)
		require.Error(t, err, "%q", args)
	}
}
