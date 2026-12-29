package server

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestPluginSnapshotOfAConfigurationWithNoPlugin checks a server whose startup
// had no plugin to run, which therefore never makes a process manager.
//
// Method: the real startup of a server with no plugin configured, then the same
// state with a startup that failed.
//
// VALIDATES: once startup is complete, the snapshot answers no plugin and no
// error; a startup that failed before the first plugin answers its error.
// PREVENTS: "plugin startup has not begun" for as long as such a router runs, and
// a failed startup that reads as a router with no plugin.
func TestPluginSnapshotOfAConfigurationWithNoPlugin(t *testing.T) {
	s, _ := newLifecycleStartupServer(t)
	_, err := s.doctorSnapshot()
	require.ErrorIs(t, err, ErrDoctorSnapshotNotStarted, "startup is still to come")

	s.signalStartupComplete()
	require.Nil(t, s.procManager.Load(), "prerequisite: no plugin, so no process manager")
	snapshot, err := s.doctorSnapshot()
	require.NoError(t, err)
	require.Empty(t, snapshot.Plugins)

	cause := errors.New("the YANG schema does not load")
	failed, _ := newLifecycleStartupServer(t)
	failed.recordStartupFailure(cause)
	failed.signalStartupComplete()
	_, err = failed.doctorSnapshot()
	require.ErrorIs(t, err, cause)
}
