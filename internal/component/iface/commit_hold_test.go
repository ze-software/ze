// Design: docs/architecture/config/apply-ordering.md -- a commit that fails or is cut off gives back what it cost
// Related: commit_hold.go -- the code under test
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

// managedCard gives eth0 the address of the operator, and no other.
const managedCard = `{"interface":{"backend":"test","ethernet":{"eth0":{"unit":{"default":{"ipv4":{"address":"192.0.2.10/24"}}}}}}}`

// newManagedRouter answers a router that runs managedCard, with a default route that Ze did not
// make. A commit of otherCard removes the one address of eth0 before it adds another, so the
// kernel deletes the route.
func newManagedRouter(t *testing.T) *windowRouter {
	t.Helper()
	r := newWindowRouter(t, map[string][]string{"eth0": {managementAddress}},
		fakeIface{name: "eth0", linkType: zeTypeEthernet, index: 2, state: LinkStateUp})
	require.NoError(t, r.reload(managedCard, tx.ReloadApplies))
	require.Equal(t, []string{managementAddress}, r.k.addrs["eth0"])
	r.k.routes = map[string][]string{"eth0": {operatorRoute}}
	r.k.log = nil
	return r
}

// VALIDATES: eth0 has its address and its default route again after a refused commit, whichever
// operation failed: the undo of remove-address writes the address only.
// PREVENTS: a commit that is refused early and leaves a router with its address and no route.
//
// MUTATION: drop giveBackHeld from commitHold.end, and each case fails.
func TestARefusalAtAnyOperationReturnsTheRoute(t *testing.T) {
	for _, refused := range []tx.ConfigOperationType{operationAddAddress, operationConfigureIfaces} {
		t.Run(string(refused), func(t *testing.T) {
			r := newManagedRouter(t)
			r.refuseAt = refused
			require.ErrorIs(t, r.reload(otherCard, tx.ReloadApplies), errOtherPluginRefuses)
			require.Contains(t, r.k.log, unrouteEth0, "the commit cost the route")
			assert.Equal(t, []string{managementAddress}, r.k.addrs["eth0"])
			assert.Equal(t, []string{operatorRoute}, r.k.routes["eth0"])
		})
	}
	t.Run("after the last operation", func(t *testing.T) {
		r := newManagedRouter(t)
		r.refuse = true
		require.ErrorIs(t, r.reload(otherCard, tx.ReloadApplies), errOtherPluginRefuses)
		assert.Equal(t, []string{managementAddress}, r.k.addrs["eth0"])
		assert.Equal(t, []string{operatorRoute}, r.k.routes["eth0"])
	})
}

// VALIDATES: Ze that stops between two operations of a confirmed commit gives the address and the
// default route back: an orderly stop at once, with a warning, and a crash at the next start. The
// record is stored before the first operation, and stays for the next start in both cases.
// PREVENTS: a crash or a stop in the middle of `commit confirmed` that leaves a router nobody
// reaches.
//
// MUTATION: drop following.store from holdCommit, or setOrigin for remove-address from
// decomposeIfaceOperations, and "crash" fails. Drop the test of cut before record.store in
// commitHold.end, or the warning, or keepWindow, or cutOff, and "stop" fails.
func TestAStartAfterACommitThatWasCutOffGivesBack(t *testing.T) {
	for name, standsDown := range map[string]bool{"crash": false, "stop": true} {
		t.Run(name, func(t *testing.T) {
			setupMACTestStore(t, "boot-1")
			r := newManagedRouter(t)
			r.stopAt, r.standsDown = operationRemoveAddress, standsDown
			r.endLost = !standsDown // After a crash nobody says that the window is over.
			warnings := warningsFrom(t, func() {
				require.ErrorIs(t, r.window.Confirmed("alice", time.Hour, false, r.commit(otherCard)), errZeStopped)
			})
			require.Contains(t, r.k.log, unrouteEth0)
			if standsDown {
				require.Equal(t, []string{managementAddress}, r.k.addrs["eth0"])
				require.Equal(t, []string{operatorRoute}, r.k.routes["eth0"])
				require.Contains(t, strings.Join(warnings, "\n"), "the commit was cut off")
			} else {
				require.Empty(t, r.k.addrs["eth0"])
				require.Empty(t, r.k.routes["eth0"])
			}
			require.True(t, windowIsStored(t))

			r.restart(t, managedCard)

			assert.Equal(t, []string{managementAddress}, r.k.addrs["eth0"])
			assert.Equal(t, []string{operatorRoute}, r.k.routes["eth0"])
		})
	}
}

// VALIDATES: a commit that is accepted after the next one began leaves the stored record of that
// one alone.
// PREVENTS: a late accept that deletes the record of an open window.
//
// MUTATION: drop the test of superseded from commitHold.end.
func TestALateAcceptKeepsTheRecordOfTheNextCommit(t *testing.T) {
	setupMACTestStore(t, "boot-1")
	r := newManagedRouter(t)
	next, err := r.verified(otherCard)
	require.NoError(t, err)
	holds := commitHolds{}
	require.NotNil(t, holds.open("older", tx.ReloadOrigin{Cause: tx.ReloadApplies}, next, r.running))
	require.False(t, windowIsStored(t))
	require.NotNil(t, holds.open("newer", tx.ReloadOrigin{Cause: tx.ReloadApplies, Trial: 7}, next, r.running))
	require.True(t, windowIsStored(t))

	holds.end("older", true, r.k)

	assert.True(t, windowIsStored(t))
}

// VALIDATES: a revert that is cut off leaves the record of its window in the store, and one that
// is refused does too. Only a revert whose reload is over deletes it.
// PREVENTS: a crash during the revert at the deadline, after which a start gives nothing back.
//
// MUTATION: drop the test of inWindow from holdCommit, and "cut off" fails. Store following in
// commitHold.end for a refused reload too, and "refused" fails.
func TestARevertKeepsTheStoredRecordUntilItIsOver(t *testing.T) {
	setupMACTestStore(t, "boot-1")
	r := newManagedRouter(t)
	require.NoError(t, r.window.Confirmed("alice", time.Hour, false, r.commit(otherCard)))

	r.refuse = true
	require.ErrorIs(t, r.reload(managedCard, tx.ReloadReverts), errOtherPluginRefuses)
	require.True(t, windowIsStored(t), "refused")
	r.stopAt = operationConfigureIfaces
	require.ErrorIs(t, r.reload(managedCard, tx.ReloadReverts), errZeStopped)
	require.True(t, windowIsStored(t), "cut off")
}
