// Design: docs/architecture/iface/management.md -- a commit that changes the interface backend
// Related: backend_switch.go -- takeBackend, under test
// Related: owned_bridge_link.go -- closeBackendAfterOwnedDevices, the stop of Ze
// Related: owned_macvlan_test.go -- what the switch deletes first

package iface

import (
	"errors"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/pkg/ze"
)

// watchedBackend has a monitor that announces one more link change when it stops, and whose end
// waits for that announcement, as the monitor of Linux does.
type watchedBackend struct {
	*fakeBackend
	t        *testing.T
	startErr error
	running  bool
	starts   int
}

func (b *watchedBackend) StartMonitor(ze.EventBus) error {
	b.starts++
	if b.running {
		b.t.Error("a second monitor started beside the first one")
	}
	b.running = b.startErr == nil
	return b.startErr
}

func (b *watchedBackend) StopMonitor() {
	if !b.running {
		return
	}
	b.running = false
	announced := make(chan struct{})
	go func() {
		defer close(announced)
		globalResolver.onLinkEvent("enp3s0", LinkDown, 9)
	}()
	select {
	case <-announced:
	case <-time.After(5 * time.Second):
		b.t.Error("the monitor cannot announce its last link change, so its end never comes")
	}
}

func (b *watchedBackend) Close() error {
	b.StopMonitor()
	return b.fakeBackend.Close()
}

// TestBackendOfACommitIsWatched proves that a commit that changes the backend ends the monitor of
// the old one without a hang, and that the monitor of the active backend runs afterwards.
//
// VALIDATES: a commit that changes the interface backend (docs/architecture/iface/management.md).
// PREVENTS: an interface component that hangs until Ze restarts, because the close of the backend
// waits under backendsMu for a subscriber that takes it; and a router that hears no link change
// after the switch, or after its undo.
// MUTATION: remove the StopMonitor of takeBackend, and the watchLinksOf of takeBackend.
func TestBackendOfACommitIsWatched(t *testing.T) {
	errBroken := errors.New("this backend does not start")
	SetEventBus(&recordingEventBus{})
	t.Cleanup(func() { SetEventBus(nil) })
	for _, tc := range []struct {
		title      string
		loadErr    error
		startErr   error
		oldWatched bool
		newWatched bool
		finding    bool
	}{
		{"the new backend is watched", nil, nil, false, true, false},
		{"a backend that is not ready does not fail the commit", nil, ErrBackendNotReady, false, false, false},
		{"a monitor that does not start is a finding", nil, errBroken, false, false, true},
		{"a switch that fails watches the old one again", errBroken, nil, true, false, false},
	} {
		t.Run(tc.title, func(t *testing.T) {
			report.ResetForTest()
			t.Cleanup(report.ResetForTest)
			from, to := t.Name()+"-from", t.Name()+"-to"
			old := &watchedBackend{fakeBackend: &fakeBackend{}, t: t}
			next := &watchedBackend{fakeBackend: &fakeBackend{}, t: t, startErr: tc.startErr}
			require.NoError(t, RegisterBackend(from, func() (Backend, error) { return old, nil }))
			require.NoError(t, RegisterBackend(to, func() (Backend, error) { return next, tc.loadErr }))
			require.NoError(t, LoadBackend(from))
			require.NoError(t, old.StartMonitor(nil))
			t.Cleanup(func() {
				GetBackend().StopMonitor() // CloseBackend alone would wait under the lock.
				assert.NoError(t, CloseBackend())
			})

			_, _, err := backendFor(&ifaceConfig{Backend: to}, &ifaceConfig{Backend: from})

			require.ErrorIs(t, err, tc.loadErr)
			assert.Equal(t, tc.oldWatched, old.running, "the monitor of the old backend runs")
			assert.Equal(t, tc.newWatched, next.running, "the monitor of the new backend runs")
			found := slices.ContainsFunc(report.Warnings(), func(w report.Issue) bool { return w.Code == codeDoctorIfaceMonitor })
			assert.Equal(t, tc.finding, found, "ze doctor says that nothing is heard")
			if tc.loadErr == nil {
				assert.Equal(t, 1, next.starts, "starts of the new monitor")
			}
		})
	}
}

// TestTheMonitorEndsBeforeItsBackendCloses proves that the stop of Ze, and a VPP that started
// again, end the monitor of the backend before they close it.
//
// VALIDATES: the order of stopActiveMonitor.
// PREVENTS: a stop of Ze, or an interface component after a restart of VPP, that hangs while the
// monitor announces a link change.
// MUTATION: remove the stopActiveMonitor of closeBackendAfterOwnedDevices, or the one of
// reconcileOnVPPEvent.
func TestTheMonitorEndsBeforeItsBackendCloses(t *testing.T) {
	SetEventBus(&recordingEventBus{})
	t.Cleanup(func() { SetEventBus(nil) })
	for _, tc := range []struct {
		title   string
		close   func(t *testing.T)
		watched bool
	}{
		{"Ze stops", func(t *testing.T) {
			ownedErr, closeErr := closeBackendAfterOwnedDevices()
			assert.NoError(t, ownedErr)
			assert.NoError(t, closeErr)
		}, false},
		{"VPP started again", func(t *testing.T) {
			clearOwedApply(t)
			var active atomic.Pointer[ifaceConfig]
			active.Store(testConfigWithAddresses())
			reconcileOnVPPReady(&active)
		}, true},
	} {
		t.Run(tc.title, func(t *testing.T) {
			var made []*watchedBackend
			require.NoError(t, RegisterBackend(vppBackendName, func() (Backend, error) {
				b := &watchedBackend{fakeBackend: &fakeBackend{ifaces: map[string]fakeIface{}}, t: t}
				made = append(made, b)
				return b, nil
			}))
			t.Cleanup(func() {
				stopActiveMonitor()
				assert.NoError(t, CloseBackend())
				backendsMu.Lock()
				delete(backends, vppBackendName)
				backendsMu.Unlock()
			})
			require.NoError(t, LoadBackend(vppBackendName))
			require.NoError(t, made[0].StartMonitor(nil))
			report.ResetForTest()
			t.Cleanup(report.ResetForTest)
			report.RaiseWarningFix(reportSourceIface, codeDoctorIfaceMonitor, monitorSubject, "an earlier commit could not start it", "restart ze")

			tc.close(t)

			assert.False(t, made[0].running, "the monitor of the closed backend runs")
			if tc.watched {
				require.Len(t, made, 2)
				assert.True(t, made[1].running, "the monitor of the new backend runs")
				assert.Empty(t, report.Warnings(), "ze doctor still says that nothing is heard")
			}
		})
	}
}

// TestAStartOfTheEngineEndsTheMonitorFinding proves that an interface engine that starts again
// in the same daemon, and watches the links, ends the finding of the one before it.
//
// PREVENTS: ze doctor asking for a restart of Ze after `request plugin restart interface` cured it.
// MUTATION: remove the clearMonitorFailure of OnConfigure.
func TestAStartOfTheEngineEndsTheMonitorFinding(t *testing.T) {
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)
	report.RaiseWarningFix(reportSourceIface, codeDoctorIfaceMonitor, monitorSubject, "an earlier commit could not start it", "restart ze")
	backend := t.Name()
	require.NoError(t, RegisterBackend(backend, func() (Backend, error) {
		return &fakeBackend{ifaces: map[string]fakeIface{}}, nil
	}))

	startEngineWith(t, &engineBus{recordingEventBus: newRecordingEventBus()}, `{"interface":{"backend":"`+backend+`"}}`)

	assert.False(t, slices.ContainsFunc(report.Warnings(), func(w report.Issue) bool { return w.Code == codeDoctorIfaceMonitor }))
}
