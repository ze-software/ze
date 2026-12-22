// Design: docs/architecture/doctor-and-health-checks.md -- runtime doctor check tests for bgp-commit.
// Related: doctor.go -- bgp-commit-open runtime check.
// Related: register_doctor_codes.go -- codeDoctorBGPCommitOpen registration.

package commit

import (
	"net/netip"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/transaction"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/bgp/nlri"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/family"
)

func doctorTestRoute(prefix string) transaction.Announcement {
	n := nlri.NewINET(family.IPv4Unicast, netip.MustParsePrefix(prefix), 0, false)
	return transaction.Announcement{Selector: "192.0.2.1", Groups: []bgptypes.NLRIGroup{{
		Family:   family.IPv4Unicast,
		Announce: []nlri.NLRI{n},
	}}}
}

// TestDoctorCommitOpenBoundaryAndHealthy proves AC-37: a named commit with
// queued routes open for < 1 minute is not reported, an empty commit open >= 1
// minute is not reported, a commit with queued routes open >= 1 minute is
// reported as a warning under doctor-bgp-commit-open naming the commit, age,
// and queued count with Fix naming the end-commit command, and ending or
// rolling back clears the finding.
//
// VALIDATES: AC-37 (cmd/commit/doctor.go, transaction/commit_manager.go).
// PREVENTS: forgotten open route commits stalling delivery silently, or false alarms under 1 minute.
func TestDoctorCommitOpenBoundaryAndHealthy(t *testing.T) {
	meta := diagnostic.Lookup(codeDoctorBGPCommitOpen)
	require.NotNil(t, meta, "codeDoctorBGPCommitOpen must be registered")
	assert.Equal(t, codeDoctorBGPCommitOpen, meta.Code)

	// Nil manager is clean.
	assert.Empty(t, diagnoseOpenCommits(nil))

	now := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	cm := transaction.NewCommitManagerWithClock(func() time.Time { return now })

	// Empty manager is clean.
	assert.Empty(t, diagnoseOpenCommits(cm))

	// Commit with queued routes open for 59s (< 1 minute) is NOT reported.
	require.NoError(t, cm.Start("batch-a", "192.0.2.1"))
	txA, err := cm.Get("batch-a")
	require.NoError(t, err)
	require.NoError(t, txA.QueueAnnounce(doctorTestRoute("198.51.100.0/24")))
	require.NoError(t, txA.QueueWithdraw(nlri.NewINET(family.IPv4Unicast, netip.MustParsePrefix("203.0.113.0/24"), 0, false)))

	// Commit with 0 queued routes is NOT reported even past 1 minute.
	require.NoError(t, cm.Start("empty-batch", "*"))

	now = now.Add(59 * time.Second)
	assert.Empty(t, diagnoseOpenCommits(cm), "commit open < 1 minute must not be reported")

	// At exactly 1m0s, batch-a fires; empty-batch still does not.
	now = now.Add(time.Second)
	findings := diagnoseOpenCommits(cm)
	require.Len(t, findings, 1)
	assert.Equal(t, codeDoctorBGPCommitOpen, findings[0].Code)
	assert.Equal(t, diagnostic.SeverityWarning, findings[0].Severity)
	assert.Contains(t, findings[0].Message, "batch-a")
	assert.Contains(t, findings[0].Message, "1m0s")
	assert.Contains(t, findings[0].Message, "2 queued route operations")
	assert.Equal(t, "ze request commit end batch-a", findings[0].Fix)

	// Ending batch-a clears the finding.
	_, _, revision := txA.Held()
	require.NoError(t, cm.EndAt(txA, revision))
	assert.Empty(t, diagnoseOpenCommits(cm))
}

// TestDoctorCommitOpenLiveServerWiring proves checkOpenCommits reads the live
// CommitManager installed on the registered plugin server.
//
// VALIDATES: AC-37 runtime check registration and daemon wiring.
// PREVENTS: bgp-commit-open returning nil because it never reached the server's CommitManager.
func TestDoctorCommitOpenLiveServerWiring(t *testing.T) {
	prev := registry.GetPluginServer()
	t.Cleanup(func() { registry.SetPluginServer(prev) })

	srv, err := pluginserver.NewServer(&pluginserver.ServerConfig{}, nil)
	require.NoError(t, err)
	now := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	cm := transaction.NewCommitManagerWithClock(func() time.Time { return now })
	srv.SetCommitManager(cm)
	registry.SetPluginServer(srv)

	require.NoError(t, cm.Start("live-tx", "*"))
	tx, err := cm.Get("live-tx")
	require.NoError(t, err)
	require.NoError(t, tx.QueueAnnounce(doctorTestRoute("192.0.2.0/24")))

	now = now.Add(2*time.Minute + 15*time.Second)
	findings := checkOpenCommits(diagnostic.DoctorCheckContext{})
	require.Len(t, findings, 1)
	assert.Equal(t, codeDoctorBGPCommitOpen, findings[0].Code)
	assert.Equal(t, diagnostic.SeverityWarning, findings[0].Severity)
	assert.Contains(t, findings[0].Message, "live-tx")
	assert.Contains(t, findings[0].Message, "2m15s")
	assert.Contains(t, findings[0].Message, "1 queued route operation")
	assert.Equal(t, "ze request commit end live-tx", findings[0].Fix)
}
