// Design: docs/guide/flowspec-protected-router.md -- what the bridge enforces, and what it refuses
// Related: apply.go -- settle, refuseRule and retryRules

package flowspecfirewall

import (
	"bytes"
	"errors"
	"log/slog"
	"strconv"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/firewall"
	"github.com/ze-software/ze/internal/core/bgp/nlri/flowspec"
	"github.com/ze-software/ze/internal/core/slogutil"
)

const (
	protoTCP  = 6
	protoUDP  = 17
	protoSCTP = 132
)

// refusingBackend stands for a kernel that refuses the tables refuses names, and
// that answers unanswered instead while that is set.
type refusingBackend struct {
	lowerOnlyCanonicalBackend
	refuses    func([]firewall.Table) bool
	unanswered error
	applies    int
}

func (k *refusingBackend) Apply(desired []firewall.Table) error {
	k.applies++
	if k.unanswered != nil {
		return k.unanswered
	}
	if k.refuses != nil && k.refuses(desired) {
		return errors.New("numerical result out of range")
	}
	k.flushed = append([]firewall.Table{}, desired...)
	return nil
}

func loadRefusingBackend(t *testing.T) (*refusingBackend, *reasonRegistry) {
	t.Helper()
	kernel := &refusingBackend{}
	name := "flowspec-refusing-" + t.Name()
	require.NoError(t, firewall.RegisterBackend(name, func() (firewall.Backend, error) { return kernel, nil }))
	// Registered first, so it runs after the CloseBackend cleanup below.
	t.Cleanup(func() {
		if err := firewall.UnregisterBackendForTest(name); err != nil {
			t.Errorf("UnregisterBackendForTest: %v", err)
		}
	})
	require.NoError(t, firewall.LoadBackend(name))
	t.Cleanup(func() {
		_ = firewall.RegisterTables("flowspec", nil)
		_ = firewall.RegisterTables("local-firewall", nil)
		_ = firewall.CloseBackend()
	})
	reg := newReasonRegistry()
	previous := bridgeMetricsPtr.Load()
	bindMetrics(reg)
	t.Cleanup(func() { bridgeMetricsPtr.Store(previous) })
	return kernel, reg
}

func refusedRuleBridge(t *testing.T, log *slog.Logger) *bridge {
	t.Helper()
	b := newBridge(log)
	t.Cleanup(func() {
		b.selectedMu.Lock()
		defer b.selectedMu.Unlock()
		b.stopWaiting()
		b.stopped = true
	})
	return b
}

// hasProtocol reports a FlowSpec term that matches protocol.
func hasProtocol(tables []firewall.Table, protocol string) bool {
	for _, table := range tables {
		if table.Name != tableName {
			continue
		}
		for _, chain := range table.Chains {
			for _, term := range chain.Terms {
				for _, match := range term.Matches {
					if match == (firewall.MatchProtocol{Protocol: protocol}) {
						return true
					}
				}
			}
		}
	}
	return false
}

func refusesSCTP(tables []firewall.Table) bool { return hasProtocol(tables, "sctp") }

// VALIDATES: a new rule the kernel refuses installs nothing, is counted under its
// own reason and logged with its route key, and later rules are installed.
// PREVENTS: one refused rule staying in the map and blocking every later change.
// MUTATION: drop b.rules.remove from refuseRule, and the UDP rule never arrives.
func TestRefusedNewRuleLeavesTheOthersEnforced(t *testing.T) {
	kernel, reg := loadRefusingBackend(t)
	kernel.refuses = refusesSCTP
	var logged bytes.Buffer
	b := refusedRuleBridge(t, slog.New(slog.NewTextHandler(&logged, nil)))

	b.handleSelected(selectedFixture(t, "10.1.0.0/24", discardTrafficRate, flowspec.NewFlowIPProtocolComponent(protoTCP)))
	b.handleSelected(selectedFixture(t, "10.2.0.0/24", discardTrafficRate, flowspec.NewFlowIPProtocolComponent(protoSCTP)))
	require.True(t, hasProtocol(kernel.flushed, "tcp"), "the rule from before stays enforced")
	require.False(t, hasProtocol(kernel.flushed, "sctp"))
	require.Equal(t, 1, reg.count(refusedReasonFirewall))
	require.Contains(t, logged.String(), codeRuleRefused)
	require.Contains(t, logged.String(), "route="+flowFamily().String()+"|", "the log names the route key")

	b.handleSelected(selectedFixture(t, "10.3.0.0/24", discardTrafficRate, flowspec.NewFlowIPProtocolComponent(protoUDP)))
	require.True(t, hasProtocol(kernel.flushed, "udp"), "a later rule is installed")
	require.Equal(t, 1, reg.count(refusedReasonFirewall), "the refused rule is not tried again")
}

// VALIDATES: the old action of a replaced rule goes when the kernel refuses the
// new one, and the other rules stay.
// PREVENTS: an old discard that survives its replacement.
// MUTATION: skip applyConfirmed in settle, and the kernel keeps the TCP rule.
func TestRefusedReplacementRemovesTheOldAction(t *testing.T) {
	kernel, reg := loadRefusingBackend(t)
	kernel.refuses = selectedKernelAction[firewall.SetDSCP]
	b := refusedRuleBridge(t, slogutil.DiscardLogger())

	replaced := selectedFixture(t, "10.1.0.0/24", discardTrafficRate, flowspec.NewFlowIPProtocolComponent(protoTCP))
	b.handleSelected(replaced)
	b.handleSelected(selectedFixture(t, "10.2.0.0/24", discardTrafficRate, flowspec.NewFlowIPProtocolComponent(protoUDP)))
	require.True(t, hasProtocol(kernel.flushed, "tcp"))

	replaced.ExtendedCommunities = []byte{0x80, 9, 0, 0, 0, 0, 0, 46}
	b.handleSelected(replaced)
	require.False(t, hasProtocol(kernel.flushed, "tcp"), "neither the old action nor the new one is active")
	require.True(t, hasProtocol(kernel.flushed, "udp"), "the other rule stays enforced")
	require.Equal(t, 1, reg.count(refusedReasonFirewall))
}

// VALIDATES: a withdrawal reaches the kernel after a refusal.
// PREVENTS: a peer that cannot withdraw a discard because another rule is refused.
// MUTATION: drop b.rules.remove from refuseRule.
func TestWithdrawalAfterARefusalReachesTheKernel(t *testing.T) {
	kernel, _ := loadRefusingBackend(t)
	kernel.refuses = refusesSCTP
	b := refusedRuleBridge(t, slogutil.DiscardLogger())

	discard := selectedFixture(t, "10.1.0.0/24", discardTrafficRate, flowspec.NewFlowIPProtocolComponent(protoTCP))
	b.handleSelected(discard)
	b.handleSelected(selectedFixture(t, "10.2.0.0/24", discardTrafficRate, flowspec.NewFlowIPProtocolComponent(protoSCTP)))
	require.True(t, hasProtocol(kernel.flushed, "tcp"))
	discard.Withdraw = true
	b.handleSelected(discard)
	require.False(t, selectedTablePresent(kernel.flushed))
}

// VALIDATES: a replay that holds a refused rule installs every other rule, at one
// apply for each accepted event and two for the refused one.
// PREVENTS: a start that enforces only the rules replayed before the refused one,
// and a refusal that tries the accepted rules again one by one.
// MUTATION: drop b.rules.remove from refuseRule.
func TestReplayWithARefusedRuleInstallsTheOthers(t *testing.T) {
	kernel, reg := loadRefusingBackend(t)
	kernel.refuses = refusesSCTP
	b := refusedRuleBridge(t, slogutil.DiscardLogger())

	const events = 40
	for i := range events {
		protocol := uint8(protoTCP)
		if i == events/2 {
			protocol = protoSCTP
		}
		b.handleSelected(selectedFixture(t, "10.1."+strconv.Itoa(i)+".0/24", discardTrafficRate, flowspec.NewFlowIPProtocolComponent(protocol)))
	}
	require.Len(t, b.rules.rules, events-1)
	require.Empty(t, b.rules.unconfirmed())
	require.False(t, hasProtocol(kernel.flushed, "sctp"))
	require.Equal(t, 1, reg.count(refusedReasonFirewall))
	require.Equal(t, events+1, kernel.applies)
}

// VALIDATES: a kernel that does not answer refuses no rule, and the retry applies
// the rules. One refused rule among 64 that waited is found by halves.
// PREVENTS: a timeout counted as a refusal, and one apply for each waiting rule.
// MUTATION: make unanswered return false, or search the batch one rule at a time.
func TestRulesWaitForAKernelThatDoesNotAnswer(t *testing.T) {
	kernel, reg := loadRefusingBackend(t)
	kernel.unanswered = firewall.ErrKernelTimeout
	b := refusedRuleBridge(t, slogutil.DiscardLogger())

	const waiting = 64
	for i := range waiting {
		protocol := uint8(protoTCP)
		if i == 20 {
			protocol = protoSCTP
		}
		b.handleSelected(selectedFixture(t, "10.1."+strconv.Itoa(i)+".0/24", discardTrafficRate, flowspec.NewFlowIPProtocolComponent(protocol)))
	}
	require.Len(t, b.rules.unconfirmed(), waiting)
	require.Zero(t, reg.count(refusedReasonFirewall), "no answer is not a refusal")
	require.NotNil(t, b.retry)

	kernel.unanswered = nil
	kernel.refuses = refusesSCTP
	kernel.applies = 0
	b.retryRules()
	require.Len(t, b.rules.rules, waiting-1)
	require.Empty(t, b.rules.unconfirmed())
	require.True(t, hasProtocol(kernel.flushed, "tcp"))
	require.Equal(t, 1, reg.count(refusedReasonFirewall))
	// One refused offer of all, one apply that takes the unanswered set out of the
	// kernel, two offers for each of the log2(64) halvings, and one apply of the
	// confirmed rules.
	require.LessOrEqual(t, kernel.applies, 15)
	require.Nil(t, b.retry, "the retry ends when the kernel holds every rule")
}

// VALIDATES: a refusal of another owner's table refuses no FlowSpec rule, and the
// retry applies the rule when that table is gone.
// PREVENTS: a peer's rule lost because of a table it has nothing to do with.
// MUTATION: refuse the rule in settle without applyConfirmed.
func TestRefusalOfAnotherOwnersTableRefusesNoRule(t *testing.T) {
	kernel, reg := loadRefusingBackend(t)
	other := otherOwnerTable()
	kernel.refuses = func(tables []firewall.Table) bool {
		for _, table := range tables {
			if table.Name == other.Name {
				return true
			}
		}
		return false
	}
	require.NoError(t, firewall.RegisterTables("local-firewall", []firewall.Table{other}))
	b := refusedRuleBridge(t, slogutil.DiscardLogger())

	b.handleSelected(selectedFixture(t, "10.1.0.0/24", discardTrafficRate, flowspec.NewFlowIPProtocolComponent(protoTCP)))
	require.Zero(t, reg.count(refusedReasonFirewall))
	require.Len(t, b.rules.unconfirmed(), 1)

	require.NoError(t, firewall.RegisterTables("local-firewall", nil))
	b.retryRules()
	require.True(t, hasProtocol(kernel.flushed, "tcp"))
	require.Empty(t, b.rules.unconfirmed())
}
