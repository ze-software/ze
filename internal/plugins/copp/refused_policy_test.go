// Design: docs/architecture/traffic/cp-survival-2-copp-port179.md -- what a failed apply leaves active
// Related: apply.go -- coppEngine, startPolicy and replacePolicy

package copp

import (
	"errors"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/firewall"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

const otherOwnersTable = "ze_other_owner"

var errKernelRefused = errors.New("numerical result out of range")

// scriptedAnswer is one answer of the fake kernel. installs says that the kernel
// took the tables although it reported err.
type scriptedAnswer struct {
	err      error
	installs bool
}

// scriptedKernel answers each Apply with the next entry of script, and accepts
// when script is empty. It refuses every set that holds the table refused.
type scriptedKernel struct {
	active  []firewall.Table
	script  []scriptedAnswer
	refused string
}

func (k *scriptedKernel) Apply(desired []firewall.Table) error {
	for i := range desired {
		if k.refused != "" && desired[i].Name == k.refused {
			return errKernelRefused
		}
	}
	answer := scriptedAnswer{installs: true}
	if len(k.script) > 0 {
		answer, k.script = k.script[0], k.script[1:]
	}
	if answer.installs {
		k.active = append([]firewall.Table{}, desired...)
	}
	return answer.err
}

func (k *scriptedKernel) ListTables() ([]firewall.Table, error) { return k.active, nil }

func (k *scriptedKernel) GetCounters(string) ([]firewall.ChainCounters, error) { return nil, nil }

func (k *scriptedKernel) Close() error { return nil }

func loadScriptedKernel(t *testing.T) *scriptedKernel {
	t.Helper()
	kernel := &scriptedKernel{}
	name := "copp-scripted-" + t.Name()
	require.NoError(t, firewall.RegisterBackend(name, func() (firewall.Backend, error) { return kernel, nil }))
	// Registered first, so it runs after the CloseBackend cleanup below.
	t.Cleanup(func() {
		if err := firewall.UnregisterBackendForTest(name); err != nil {
			t.Errorf("UnregisterBackendForTest: %v", err)
		}
	})
	require.NoError(t, firewall.LoadBackend(name))
	t.Cleanup(func() {
		_ = firewall.RegisterTables(coppOwner, nil)
		_ = firewall.RegisterTables("other", nil)
		_ = firewall.CloseBackend()
	})
	return kernel
}

// policyWithRate has a neighbor, because only a neighbor's term carries the rate:
// without one, two rates give the same table.
func policyWithRate(rate uint64) *coppPolicy {
	policy := samplePolicy()
	policy.Neighbors = []netip.Prefix{netip.MustParsePrefix("192.0.2.1/32")}
	policy.RateLimit.Rate = rate
	return policy
}

// runningEngine starts copp with policy, and answers the tables the kernel holds.
func runningEngine(t *testing.T, kernel *scriptedKernel, policy *coppPolicy) (engine *coppEngine, running []firewall.Table) {
	t.Helper()
	require.NoError(t, startPolicy(policy))
	engine = &coppEngine{current: policy}
	require.Len(t, kernel.active, 1)
	return engine, kernel.active
}

func commitPolicy(engine *coppEngine, policy *coppPolicy) error {
	engine.pending.stage(policy)
	return engine.apply()
}

// VALIDATES: a commit the kernel refuses leaves the running policy in the kernel
// and registered, whatever the refused change was.
// PREVENTS: the control plane left open by a commit that failed.
// MUTATION: register nil after the error in replacePolicy, as applyCoppPolicy did.
func TestRefusedCommitKeepsTheRunningPolicy(t *testing.T) {
	for name, next := range map[string]*coppPolicy{
		"replacement": policyWithRate(5),
		"withdrawal":  nil,
	} {
		t.Run(name, func(t *testing.T) {
			kernel := loadScriptedKernel(t)
			policy := policyWithRate(100)
			engine, running := runningEngine(t, kernel, policy)

			kernel.script = []scriptedAnswer{{err: errKernelRefused}}
			require.ErrorIs(t, commitPolicy(engine, next), errKernelRefused)
			require.Equal(t, running, kernel.active)
			require.Same(t, policy, engine.current)

			require.NoError(t, firewall.ApplyAll(), "the next reconcile of any owner")
			require.Equal(t, running, kernel.active, "the registry holds the running policy")
		})
	}
}

// VALIDATES: a commit that fails on another owner's table keeps the running policy.
// PREVENTS: another owner's fault removing the control-plane protection.
// MUTATION: register nil after the error in replacePolicy.
func TestCommitRefusedForAnotherOwnersTableKeepsTheRunningPolicy(t *testing.T) {
	kernel := loadScriptedKernel(t)
	engine, running := runningEngine(t, kernel, policyWithRate(100))
	require.NoError(t, firewall.RegisterTables("other", []firewall.Table{{Name: otherOwnersTable, Family: firewall.FamilyInet}}))
	kernel.refused = otherOwnersTable

	require.ErrorIs(t, commitPolicy(engine, policyWithRate(5)), errKernelRefused)
	require.Equal(t, running, kernel.active)

	require.NoError(t, firewall.RegisterTables("other", nil))
	require.NoError(t, firewall.ApplyAll())
	require.Equal(t, running, kernel.active)
}

// VALIDATES: a refused first policy fails the start and the commit, and leaves
// nothing registered that a later reconcile would fail on.
// PREVENTS: a refused policy that blocks every other firewall owner.
// MUTATION: register the refused policy after the error.
func TestRefusedFirstPolicyLeavesNothing(t *testing.T) {
	for name, install := range map[string]func(*coppPolicy) error{
		"start":  startPolicy,
		"commit": func(policy *coppPolicy) error { return commitPolicy(&coppEngine{}, policy) },
	} {
		t.Run(name, func(t *testing.T) {
			kernel := loadScriptedKernel(t)
			kernel.script = []scriptedAnswer{{err: errKernelRefused}}
			require.ErrorIs(t, install(policyWithRate(100)), errKernelRefused)
			require.NoError(t, firewall.ApplyAll())
			require.Empty(t, kernel.active)
		})
	}
}

// VALIDATES: a start the kernel does not answer keeps the policy registered and
// the plugin running, so the next reconcile installs it.
// PREVENTS: a router with no control-plane protection after one slow answer.
// MUTATION: return the error from startPolicy when unanswered says so.
func TestStartWithoutAnAnswerKeepsThePolicyRegistered(t *testing.T) {
	kernel := loadScriptedKernel(t)
	kernel.script = []scriptedAnswer{{err: firewall.ErrKernelTimeout}}
	require.NoError(t, startPolicy(policyWithRate(100)))
	require.Empty(t, kernel.active)
	require.NoError(t, firewall.ApplyAll())
	require.Len(t, kernel.active, 1)
}

// VALIDATES: a commit whose answer is lost puts the running policy back.
// PREVENTS: a failed commit whose policy stays in the kernel.
// MUTATION: drop the ApplyTables of the running policy from replacePolicy.
func TestCommitWithALostAnswerPutsTheRunningPolicyBack(t *testing.T) {
	kernel := loadScriptedKernel(t)
	engine, running := runningEngine(t, kernel, policyWithRate(100))
	kernel.script = []scriptedAnswer{{err: firewall.ErrApplyUnconfirmed, installs: true}}

	err := commitPolicy(engine, policyWithRate(5))
	require.ErrorIs(t, err, firewall.ErrApplyUnconfirmed)
	require.NotErrorIs(t, err, sdk.ErrRunningConfigLost)
	require.Equal(t, running, kernel.active)
}

// VALIDATES: when the running policy cannot be put back, the error says so and the
// rollback installs it: the policy of the last commit, not of an earlier one.
// PREVENTS: a rollback that replays the undo of a committed transaction.
// MUTATION: return a nil journal with sdk.ErrRunningConfigLost in applyStagedPolicy.
func TestRollbackInstallsThePolicyACommitLost(t *testing.T) {
	kernel := loadScriptedKernel(t)
	engine, _ := runningEngine(t, kernel, policyWithRate(100))
	require.NoError(t, commitPolicy(engine, policyWithRate(50)))
	committed := kernel.active

	kernel.script = []scriptedAnswer{{err: firewall.ErrApplyUnconfirmed, installs: true}, {err: errKernelRefused}}
	require.ErrorIs(t, commitPolicy(engine, policyWithRate(5)), sdk.ErrRunningConfigLost)
	require.NotEqual(t, committed, kernel.active)

	require.NoError(t, engine.rollback())
	require.Equal(t, committed, kernel.active)
}

// VALIDATES: a rollback the kernel refuses reports the cause, and the next
// reconcile installs the policy it goes back to.
// PREVENTS: a refused rollback that leaves the rolled-back policy registered.
// MUTATION: drop the RegisterTables from replacePolicy.
func TestRefusedRollbackRegistersThePolicyItGoesBackTo(t *testing.T) {
	kernel := loadScriptedKernel(t)
	engine, running := runningEngine(t, kernel, policyWithRate(100))
	require.NoError(t, commitPolicy(engine, policyWithRate(5)))

	kernel.script = []scriptedAnswer{{err: errKernelRefused}}
	require.ErrorIs(t, engine.rollback(), errKernelRefused)
	require.NoError(t, firewall.ApplyAll())
	require.Equal(t, running, kernel.active)
}
