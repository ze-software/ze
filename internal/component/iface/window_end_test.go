// Design: docs/architecture/config/apply-ordering.md -- the record of a confirmed-commit window ends with the window
// Related: window_end.go -- the code under test
// Related: adoption_test.go -- windowRouter, the router of these commits

package iface

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	txevents "github.com/ze-software/ze/internal/component/config/transaction/events"
)

// VALIDATES: the event of the daemon deletes the stored record of the window, and a section apply
// after `commit accept` does not store it again.
// PREVENTS: a start on the earlier config, long after the accept, that gives back what the
// accepted commit took over.
//
// MUTATION: drop the Subscribe from watchWindowEnd, or removeWindow from dropEndedWindow, and the
// record stays. Compare trial with 0 in inWindow, and the section apply stores it again.
func TestTheEndOfAWindowDeletesItsRecord(t *testing.T) {
	setupMACTestStore(t, "boot-1")
	r := newRoutedRouter(t)
	r.endLost = true // Only the event tells of the end here.
	bus := newRecordingEventBus()
	watchWindowEnd(bus)
	t.Cleanup(func() { watchWindowEnd(nil) })
	require.NoError(t, r.window.Confirmed("alice", time.Hour, false, r.commit(otherCard)))
	require.True(t, windowIsStored(t))
	require.NoError(t, r.window.Accept("alice"))
	require.True(t, windowIsStored(t))

	_, err := bus.Emit(txevents.Namespace, txevents.EventTrialEnded, `{"trial":1}`)
	require.NoError(t, err)
	require.Len(t, windowEnds, 1, "the worker of the plugin wakes")
	<-windowEnds
	dropEndedWindow()
	assert.False(t, windowIsStored(t))

	require.NoError(t, r.applySection())
	assert.False(t, windowIsStored(t), "no window is open")
}

// VALIDATES: the end of one window leaves the stored record of the next one.
// PREVENTS: a late worker that deletes the record of an open window.
//
// MUTATION: drop the test of storedTrial from dropEndedWindow.
func TestTheEndOfAWindowKeepsTheRecordOfTheNextOne(t *testing.T) {
	setupMACTestStore(t, "boot-1")
	r := newRoutedRouter(t)
	r.endLost = true
	require.NoError(t, r.window.Confirmed("alice", time.Hour, false, r.commit(otherCard)))
	require.NoError(t, r.window.Accept("alice"))
	require.NoError(t, r.window.Confirmed("alice", time.Hour, false, r.commit(bareCard)))

	windowEnded(1)
	dropEndedWindow()
	assert.True(t, windowIsStored(t))
	windowEnded(2)
	dropEndedWindow()
	assert.False(t, windowIsStored(t))
}

// VALIDATES: the plugin that starts again in an open window, on the config of the window, keeps
// the stored record and gives nothing back. A stop of Ze after that still gives it back.
// PREVENTS: a restart of the plugin that costs the operator the revert at the deadline.
//
// MUTATION: drop the test of adoptions from applyAtStart, and the record is gone.
func TestAPluginThatStartsAgainInTheWindowKeepsTheRecord(t *testing.T) {
	setupMACTestStore(t, "boot-1")
	r := newRoutedRouter(t)
	require.NoError(t, r.window.Confirmed("alice", time.Hour, false, r.commit(otherCard)))

	require.Empty(t, applyAtStart(parsedConfig(t, otherCard, networkNone), nil, r.k))

	require.True(t, windowIsStored(t))
	require.Equal(t, []string{"198.51.100.1/24"}, r.k.addrs["eth0"])
	r.restart(t, noInterfaces)
	assert.ElementsMatch(t, []string{managementAddress, otherAddress}, r.k.addrs["eth0"])
}
