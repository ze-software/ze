// Design: docs/architecture/bgp/healthcheck-plugin.md -- the repair of a service IP the interface does not match.
// Related: ip.go -- unappliedFindings.

package healthcheck

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestDoctorHealthcheckIPFixShowsTheInterface refuses an add, then a remove.
//
// VALIDATES: AC-55: the fix of a service IP that was not added, or not removed,
// shows the interface that refused it.
// PREVENTS: `ze show doctor` as the fix of a row the operator is reading in
// `ze show doctor`.
func TestDoctorHealthcheckIPFixShowsTheInterface(t *testing.T) {
	want := "ze show interface | limit name " + testIfaceLo + " | extensive"
	ipMgr := &failingIPManager{
		addErrs:    map[string]error{testVIP2: errors.New("permission denied")},
		removeErrs: map[string]error{testVIP1: errors.New("device busy")},
	}
	tracker := newIPTracker(ipMgr, testIfaceLo, []string{testVIP1, testVIP2})

	tracker.addAll()
	findings := tracker.unappliedFindings(testProbeDNS)
	require.Len(t, findings, 1)
	assert.Contains(t, findings[0].Message, "not added")
	assert.Equal(t, want, findings[0].Fix)

	tracker.removeAll()
	findings = tracker.unappliedFindings(testProbeDNS)
	require.Len(t, findings, 1)
	assert.Contains(t, findings[0].Message, "not removed")
	assert.Equal(t, want, findings[0].Fix)
}
