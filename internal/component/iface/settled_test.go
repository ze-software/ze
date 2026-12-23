// Design: docs/architecture/config/apply-ordering.md -- what somebody removed in a confirmed-commit window stays removed
// Related: settled.go -- the code under test
// Related: adoption_test.go -- windowRouter, the router of these commits

package iface

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	tx "github.com/ze-software/ze/internal/component/config/transaction"
)

// VALIDATES: an address and a route that were still there after the commit, and that somebody
// removed in the window, do not come back at its end, nor at a start in the window. What the
// commit itself removed does.
// PREVENTS: an old address of the operator on the card again, after he took it away.
//
// MUTATION: drop settle from commitHold.end, or withoutRemoved from released, and "abort" fails.
// Drop withoutRemoved from decomposeIfaceOperations, and "abort" fails too. Drop it from
// applyAtStart, or stayed from storedForm, and "start" fails. Drop routed(true) from readHeld,
// and "a card that the revert does not disturb" fails.
func TestWhatSomebodyRemovedInTheWindowStaysRemoved(t *testing.T) {
	open := func(t *testing.T) *windowRouter {
		t.Helper()
		setupMACTestStore(t, "boot-1")
		r := newRoutedRouter(t)
		require.NoError(t, r.window.Confirmed("alice", time.Hour, false, r.commit(managedCard)))
		require.Equal(t, []string{managementAddress}, r.k.addrs["eth0"], "the commit removes the other address")
		require.Equal(t, []string{operatorRoute}, r.k.routes["eth0"])
		delete(r.k.addrs, "eth0")
		delete(r.k.routes, "eth0")
		return r
	}
	t.Run("abort", func(t *testing.T) {
		r := open(t)
		require.NoError(t, r.window.Abort("alice"))
		r.wait(t)
		assert.Equal(t, []string{otherAddress}, r.k.addrs["eth0"])
		assert.Empty(t, r.k.routes["eth0"])
	})
	t.Run("a card that the revert does not disturb", func(t *testing.T) {
		r := newRoutedRouter(t)
		both := strings.Replace(managedCard, `"192.0.2.10/24"`, `["192.0.2.10/24","203.0.113.5/24"]`, 1)
		require.NoError(t, r.reload(both, tx.ReloadApplies))
		require.NoError(t, r.window.Confirmed("alice", time.Hour, false, r.commit(managedCard)))
		require.Equal(t, []string{operatorRoute}, r.k.routes["eth0"])
		delete(r.k.routes, "eth0")
		require.NoError(t, r.window.Abort("alice"))
		r.wait(t)
		assert.ElementsMatch(t, []string{managementAddress, otherAddress}, r.k.addrs["eth0"])
		assert.Empty(t, r.k.routes["eth0"])
	})
	t.Run("start", func(t *testing.T) {
		r := open(t)
		r.restart(t, noInterfaces)
		assert.Equal(t, []string{otherAddress}, r.k.addrs["eth0"])
		assert.Empty(t, r.k.routes["eth0"])
	})
}

// VALIDATES: nothing counts as removed when nobody read the kernel, or its routes.
// PREVENTS: a revert that gives nothing back because a listing was not there.
//
// MUTATION: drop the test of len(found), or that of there.routes, from withoutRemoved.
func TestAnUnreadKernelRemovesNothing(t *testing.T) {
	route := HeldRoute{Text: operatorRoute, Message: []byte{1}, Stayed: true}
	a := &adoption{held: heldInterfaces{"eth0": {
		addrs: []string{managementAddress}, stayed: map[string]bool{managementAddress: true}, routes: []HeldRoute{route},
	}}}
	assert.Equal(t, a, a.withoutRemoved(nil))
	read := a.withoutRemoved(heldInterfaces{"eth0": {}})
	assert.Empty(t, read.held["eth0"].addrs)
	assert.Equal(t, []HeldRoute{route}, read.held["eth0"].routes)
	assert.Empty(t, a.withoutRemoved(heldInterfaces{"eth0": {routes: []HeldRoute{}}}).held["eth0"].routes)
}
