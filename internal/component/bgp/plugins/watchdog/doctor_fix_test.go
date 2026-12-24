// Design: docs/architecture/doctor-and-health-checks.md -- the peer reset fix of bgp-watchdog.
// Related: doctor.go -- fixResetBGPPeer.

package watchdog

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// VALIDATES: the finding and the raised event of an owed session-ready report
// give "ze request peer <address> teardown 4", the command ze-peer-cmd.yang
// declares as "request peer <selector> teardown <subcode>".
// PREVENTS: a fix line naming "ze clear bgp peer", which Ze does not have.
func TestDoctorWatchdogPeerResetFixIsACommandZeHas(t *testing.T) {
	const want = "ze request peer 10.0.0.1 teardown 4"
	pub, q := startTestIssueQueue(t)
	srv := newWatchdogServer(func(_, _ string) error { return nil }, nil)
	srv.issues = q

	srv.recordSessionReadyFailure("10.0.0.1", 42, errors.New("engine dispatch timeout"))
	q.Flush()

	findings, err := srv.doctorCheck(watchdogRuntimeDoctorName)
	require.NoError(t, err)
	require.Len(t, findings, 1)
	assert.Equal(t, want, findings[0].Fix)
	issues := pub.issues()
	require.Len(t, issues, 1)
	assert.Equal(t, want, issues[0].Fix)
}
