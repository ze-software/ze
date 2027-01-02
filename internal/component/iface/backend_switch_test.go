// Design: docs/architecture/iface/management.md -- a commit that changes the interface backend
// Related: backend_switch.go -- the code under test
// Related: adoption_test.go -- windowRouter, which verifies, plans and applies each reload

package iface

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	tx "github.com/ze-software/ze/internal/component/config/transaction"
)

const (
	switchedName    = "test-switched"
	switchedEarlier = `{"interface":{"backend":"test","dummy":{` + ruleDum0 + `}}}`
	switchedMade    = `{"interface":{"backend":"` + switchedName + `","dummy":{` + ruleDum0 + `}}}`
)

// newSwitchRouter answers a router that runs switchedEarlier, with dum0 in red, on the backend
// test. other is the kernel of the second backend.
func newSwitchRouter(t *testing.T) (r *windowRouter, other *ruleKernel) {
	t.Helper()
	r = newWindowRouter(t, nil)
	other = newRuleKernel(t)
	backendsMu.Lock()
	first, hadFirst := backends["test"]
	previous := loadActiveBackend()
	backends["test"] = func() (Backend, error) { return r.k, nil }
	backends[switchedName] = func() (Backend, error) { return other, nil }
	backendsMu.Unlock()
	t.Cleanup(func() {
		backendsMu.Lock()
		defer backendsMu.Unlock()
		storeExactActiveBackendLocked(previous)
		delete(backends, switchedName)
		delete(backends, "test")
		if hadFirst {
			backends["test"] = first
		}
	})
	r.live = true
	r.networks = map[string]string{switchedEarlier: ruleInstance("red", "1001", "dum0")}
	require.NoError(t, r.reload(switchedEarlier, tx.ReloadApplies))
	require.Equal(t, "red", r.k.nameOf(r.k.ifaces["dum0"].masterIndex))
	return r, other
}

// VALIDATES: a window that deletes the instances and changes the backend ends on the backend
// before, with its instances. A commit of the operator that does the same is refused, before the
// first change.
// PREVENTS: a revert that is refused because of what the window did, and instances that are made
// with the backend that goes.
//
// MUTATION: answer the refusal in judgeBackend whatever the record, and the revert is refused.
// Answer nil from settleBackend, and the operator is not. Drop placedByConfigure from the
// decomposer, and red is made on the other backend.
func TestARevertBringsTheBackendAndItsInstancesBack(t *testing.T) {
	r, other := newSwitchRouter(t)
	before := r.k.state()
	require.NoError(t, r.window.Confirmed("alice", time.Hour, false, r.commit(switchedMade)), "%v", other.log)
	require.Equal(t, switchedName, ActiveBackendName())
	require.Contains(t, other.ifaces, "dum0")

	writes := len(r.k.log) + len(other.log)
	assertBondOperErr(t, r.reload(switchedEarlier, tx.ReloadApplies),
		"network instance red: this commit also changes the interface backend to test", "set interface backend test")
	assert.Equal(t, writes, len(r.k.log)+len(other.log), "nothing is written")

	require.NoError(t, r.window.Abort("alice"))
	r.wait(t)
	assert.Equal(t, "test", ActiveBackendName())
	assert.Equal(t, before, r.k.state(), "%v", r.k.log)
	assert.NotContains(t, other.ifaces, "red")
}

// VALIDATES: a revert that fails after it changed the backend goes back to the backend of the
// window, and can run again.
// PREVENTS: the config of the window applied to the backend of the earlier config.
//
// MUTATION: drop switchBack from configUndo.run, and the active backend is test.
func TestARevertThatFailsKeepsTheBackendOfTheWindow(t *testing.T) {
	r, other := newSwitchRouter(t)
	before := r.k.state()
	require.NoError(t, r.window.Confirmed("alice", time.Hour, false, r.commit(switchedMade)))
	made := other.state()

	r.refuse = true
	require.ErrorIs(t, r.reload(switchedEarlier, tx.ReloadReverts), errOtherPluginRefuses)
	assert.Equal(t, switchedName, ActiveBackendName())
	assert.Equal(t, made, other.state(), "%v", other.log)

	require.NoError(t, r.reload(switchedEarlier, tx.ReloadReverts))
	assert.Equal(t, "test", ActiveBackendName())
	assert.Equal(t, before, r.k.state(), "%v", r.k.log)
}

// VALIDATES: a commit that changes the backend and is undone ends on the backend before, with what
// its own operations took from it.
// PREVENTS: a router that runs the old config on the backend of a commit that failed.
//
// MUTATION: drop switchBack from configUndo.run.
func TestTheUndoOfABackendChangeLoadsTheOldBackend(t *testing.T) {
	r, _ := newSwitchRouter(t)
	before := r.k.state()
	r.refuse = true
	require.ErrorIs(t, r.reload(switchedMade, tx.ReloadApplies), errOtherPluginRefuses)
	assert.Equal(t, "test", ActiveBackendName())
	assert.Equal(t, before, r.k.state(), "%v", r.k.log)
}

// VALIDATES: a window that changes the backend, changes it back and gives the name of a network
// instance to a dummy ends with the instance, also after one more commit.
// PREVENTS: a revert that is refused by what the window made, because a commit that changes the
// backend reads nothing.
//
// MUTATION: answer r.since from found, and both cases are refused. Drop withoutMade from readHeld,
// and "one more commit" is.
func TestARevertAfterTheBackendWentAndCameBack(t *testing.T) {
	const (
		back = `{"interface":{"backend":"test","dummy":{` + ruleDum0 + `,"red":{}}}}`
		more = `{"interface":{"backend":"test","dummy":{` + ruleDum0 + `,"red":{},"dum9":{}}}}`
	)
	for name, commits := range map[string][]string{"no other commit": nil, "one more commit": {more}} {
		t.Run(name, func(t *testing.T) {
			r, _ := newSwitchRouter(t)
			before := r.k.state()
			require.NoError(t, r.window.Confirmed("alice", time.Hour, false, r.commit(switchedMade)))
			for _, config := range append([]string{back}, commits...) {
				require.NoError(t, r.window.Confirmed("alice", time.Hour, true, r.commit(config)), "%v", r.k.log)
			}
			require.Equal(t, TypeDummy, r.k.ifaces["red"].linkType)

			require.Error(t, r.reload(switchedEarlier, tx.ReloadApplies), "a commit of the operator does not get the name")
			require.NoError(t, r.window.Abort("alice"))
			r.wait(t)
			assert.Equal(t, before, r.k.state(), "%v", r.k.log)
		})
	}
}
