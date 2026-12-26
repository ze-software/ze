// Design: docs/architecture/hub-architecture.md -- the answer of a subsystem command reached before its subsystem started
// Related: subsystem_absence.go -- SubsystemPhaseOf, SubsystemAbsence

package server

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/dispatch"
)

var testAbsence = dispatch.SubsystemAbsence{
	Problem:       "demo: subsystem not running",
	Subject:       "Demo",
	StatusCommand: "show demo",
	NotRunningWhy: "the demo block is not configured",
	NotRunningFix: "set demo enabled true",
	Published:     func() bool { return false },
}

// VALIDATES: a service published after the handler read none, and before the
// engine released the hold, is answered as a start still settling, with the
// status command, not as a subsystem that is not configured.
// PREVENTS: "set demo enabled true, then restart" told to an operator whose
// subsystem started while the command ran.
// MUTATION: dropping the Published re-read from SubsystemAbsence.phase turns
// this red.
func TestSubsystemAbsencePublishedAtTheReleaseIsStarting(t *testing.T) {
	s, err := NewServer(&ServerConfig{}, nil)
	require.NoError(t, err)
	release, err := s.HoldPostStartup()
	require.NoError(t, err)
	release()

	published := testAbsence
	published.Published = func() bool { return true }

	lines := absenceLines(t, published.Response(&dispatch.CommandContext{Server: s}))
	require.Equal(t, "demo: subsystem not running", lines[0])
	require.Contains(t, lines[1], "still starting")
	require.Equal(t, "fix: show demo", lines[2])
}

// VALIDATES: a subsystem that is configured and refused to start is answered
// with ze doctor, and with the configuration fix again once the record is
// cleared. Another subsystem's record changes nothing.
// PREVENTS: an operator told to enable a service that is enabled and cannot
// start.
// MUTATION: dropping the SubsystemStartRefused case of Response turns this red.
func TestSubsystemAbsenceAfterRefusedStartNamesDoctor(t *testing.T) {
	s, err := NewServer(&ServerConfig{}, nil)
	require.NoError(t, err)
	const other = "another demo"
	t.Cleanup(func() {
		dispatch.SetSubsystemStartRefused(testAbsence.Subject, false)
		dispatch.SetSubsystemStartRefused(other, false)
	})
	absence := testAbsence
	absence.Published = func() bool { return false }

	dispatch.SetSubsystemStartRefused(other, true)
	lines := absenceLines(t, absence.Response(&dispatch.CommandContext{Server: s}))
	require.Equal(t, "fix: "+testAbsence.NotRunningFix, lines[2])

	dispatch.SetSubsystemStartRefused(testAbsence.Subject, true)
	lines = absenceLines(t, absence.Response(&dispatch.CommandContext{Server: s}))
	require.Equal(t, "demo: subsystem not running", lines[0])
	require.Contains(t, lines[1], "could not start")
	require.Equal(t, "fix: ze doctor", lines[2])

	dispatch.SetSubsystemStartRefused(testAbsence.Subject, false)
	lines = absenceLines(t, absence.Response(&dispatch.CommandContext{Server: s}))
	require.Equal(t, "fix: "+testAbsence.NotRunningFix, lines[2])
}

// absenceLines splits an operator error answer into its three lines:
// problem, why, fix.
func absenceLines(t *testing.T, resp *plugin.Response) []string {
	t.Helper()
	require.Equal(t, plugin.StatusError, resp.Status)
	lines := strings.Split(resp.Error, "\n")
	require.Len(t, lines, 3, "an operator error is problem, why and fix: %q", resp.Error)
	return lines
}

// VALIDATES: while the engine holds the post-startup fan-out, a subsystem
// command with no service answers that ze is still starting and names the
// subsystem's status command, not its enable config.
// PREVENTS: an operator told to enable a configured subsystem that is only
// still starting.
// MUTATION: making SubsystemsStarting answer false turns this red.
func TestSubsystemAbsenceWhileStartingNamesTheStatusCommand(t *testing.T) {
	s, err := NewServer(&ServerConfig{}, nil)
	require.NoError(t, err)
	release, err := s.HoldPostStartup()
	require.NoError(t, err)
	t.Cleanup(release)

	require.True(t, s.SubsystemsStarting())
	require.Equal(t, dispatch.SubsystemPhaseStarting, dispatch.SubsystemPhaseOf(&dispatch.CommandContext{Server: s}))

	lines := absenceLines(t, testAbsence.Response(&dispatch.CommandContext{Server: s}))
	require.Equal(t, "demo: subsystem not running", lines[0])
	require.Contains(t, lines[1], "still starting")
	require.Contains(t, lines[1], "Demo")
	require.Equal(t, "fix: show demo", lines[2])
}

// VALIDATES: once the engine released the fan-out, the same command answers
// with the subsystem's own why and its enable fix.
// PREVENTS: a daemon that started without the subsystem reporting that it is
// still starting forever.
func TestSubsystemAbsenceAfterStartNamesTheEnableFix(t *testing.T) {
	s, err := NewServer(&ServerConfig{}, nil)
	require.NoError(t, err)
	release, err := s.HoldPostStartup()
	require.NoError(t, err)
	release()

	require.False(t, s.SubsystemsStarting())
	require.Equal(t, dispatch.SubsystemPhaseStarted, dispatch.SubsystemPhaseOf(&dispatch.CommandContext{Server: s}))

	lines := absenceLines(t, testAbsence.Response(&dispatch.CommandContext{Server: s}))
	require.Equal(t, "demo: subsystem not running", lines[0])
	require.Equal(t, "the demo block is not configured", lines[1])
	require.Equal(t, "fix: set demo enabled true", lines[2])
}

// VALIDATES: a server whose owner never armed the hold starts no subsystem
// after its plugins, so a missing service there is not a start in progress.
func TestSubsystemAbsenceWithoutHoldIsStarted(t *testing.T) {
	s, err := NewServer(&ServerConfig{}, nil)
	require.NoError(t, err)

	require.False(t, s.SubsystemsStarting())
	require.Equal(t, dispatch.SubsystemPhaseStarted, dispatch.SubsystemPhaseOf(&dispatch.CommandContext{Server: s}))
}

// VALIDATES: with no server to ask, the answer says it cannot tell a start in
// progress from a subsystem that is not configured, and still names the fix.
// PREVENTS: a nil context read as "started", which would claim the subsystem
// is not configured when it may only be starting.
func TestSubsystemAbsenceWithoutServerIsUnknown(t *testing.T) {
	require.Equal(t, dispatch.SubsystemPhaseUnknown, dispatch.SubsystemPhaseOf(nil))
	require.Equal(t, dispatch.SubsystemPhaseUnknown, dispatch.SubsystemPhaseOf(&dispatch.CommandContext{}))

	lines := absenceLines(t, testAbsence.Response(nil))
	require.Equal(t, "demo: subsystem not running", lines[0])
	require.Contains(t, lines[1], "cannot tell whether Demo is still starting")
	require.Contains(t, lines[1], "the demo block is not configured")
	require.Equal(t, "fix: set demo enabled true", lines[2])
}
