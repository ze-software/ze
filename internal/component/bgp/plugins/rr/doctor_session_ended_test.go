// Design: docs/architecture/doctor-and-health-checks.md -- owed session-ready reports of an ended session.
// Related: doctor.go -- recordSessionReadyFailure and storeSessionReadyFailure.
// Related: actor.go -- sessionLive.

package rr

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// VALIDATES: a session-ready failure recorded after the DOWN of its session
// leaves no finding, though the event is raised, and a record stored while the
// DOWN runs is taken away again. A live session keeps its finding.
// PREVENTS: a finding for an ended session, which no later DOWN clears.
func TestDoctorReflectorSessionReadyAfterDown(t *testing.T) {
	captureRRDoctorLogs(t)
	id, err := newPeerIdentity("192.0.2.71", 971, 81)
	require.NoError(t, err)
	state := &peerState{Address: "192.0.2.71", Identity: id, DestinationSession: 181, ReplayGen: 1}
	rr := &routeReflector{
		peers:       map[peerIdentity]*peerState{id: state},
		withdrawals: make(map[string]map[withdrawalKey]withdrawalInfo),
	}
	published, queue := startRRDoctorQueue(t, rr)
	target := peerTarget{identity: id, session: 181, generation: 1}

	rr.recordSessionReadyFailure(target, 55, errors.New("the session ended"))
	queue.Flush()
	assert.Empty(t, rr.runtimeDoctorCheck(), "the session ended before the failure was recorded")
	issues := published.snapshot()
	require.Len(t, issues, 1)
	assert.Equal(t, codeDoctorBGPSessionReadyFailed, issues[0].Code)

	rr.storeSessionReadyFailure(target, 55, "the session ended")
	assert.Empty(t, rr.runtimeDoctorCheck(), "the second look removes a record the DOWN could not see")

	rr.mu.Lock()
	state.Up = true
	rr.mu.Unlock()
	rr.recordSessionReadyFailure(target, 55, errors.New("engine refused"))
	assert.Len(t, rr.runtimeDoctorCheck(), 1)
}
