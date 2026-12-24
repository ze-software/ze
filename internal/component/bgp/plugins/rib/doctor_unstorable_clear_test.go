// Design: docs/architecture/doctor-and-health-checks.md -- the unstorable family row of bgp-rib-runtime-health.
// Related: rib_unstorable.go -- reportUnstorableFamily and forgetUnstorableFamilies.
// Related: rib.go -- settlePeerTransition clears per-peer doctor state on DOWN.

package rib

import (
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// VALIDATES: the doctor-bgp-family-unstorable row of a peer goes when its
// session ends, on both state rails, the row of another peer stays, and the
// next session that still carries the family is warned about and reported again.
// PREVENTS: a row that no action of the operator clears, because removing the
// family or the peer ends the session and left the record behind.
func TestDoctorFamilyUnstorableClearsWhenTheSessionEnds(t *testing.T) {
	const (
		structuredPeer = "192.0.2.30"
		textPeer       = "192.0.2.31"
	)
	logs := captureRIBLogs(t)
	r := newTestRIBManager(t)
	unstorable := family.Family{AFI: family.AFIIPv4, SAFI: 250}

	r.peerMu.Lock()
	r.peerUp[30] = true
	r.peerMeta[30] = &peerMetadata{Address: netip.MustParseAddr(structuredPeer), Session: 300}
	r.peerUp[31] = true
	r.peerMeta[31] = &peerMetadata{Address: netip.MustParseAddr(textPeer), Session: 310}
	r.peerMu.Unlock()

	r.reportUnstorableFamily(structuredPeer, unstorable)
	r.reportUnstorableFamily(structuredPeer, unstorable)
	r.reportUnstorableFamily(textPeer, unstorable)
	assert.Equal(t, 2, logs.count(t, "WARN", codeDoctorBGPFamilyUnstorable), "one warning per session, peer and family")

	findings, err := r.doctorCheck(runtimeHealthDoctorName)
	require.NoError(t, err)
	require.Len(t, findings, 2)

	r.handleStructuredState(&rpc.StructuredEvent{
		EventType:          rpc.EventKindState,
		PeerOwner:          30,
		DestinationSession: 300,
		PeerAddress:        structuredPeer,
		State:              rpc.SessionStateDown,
	})
	findings, err = r.doctorCheck(runtimeHealthDoctorName)
	require.NoError(t, err)
	require.Len(t, findings, 1, "only the ended session's row goes")
	assert.Equal(t, codeDoctorBGPFamilyUnstorable, findings[0].Code)
	assert.Contains(t, findings[0].Message, textPeer)

	r.handleState(&Event{
		PeerOwner:          31,
		DestinationSession: 310,
		Peer:               []byte(`{"state":"down","remote":{"address":"192.0.2.31"}}`),
	})
	findings, err = r.doctorCheck(runtimeHealthDoctorName)
	require.NoError(t, err)
	assert.Empty(t, findings)

	r.reportUnstorableFamily(structuredPeer, unstorable)
	assert.Equal(t, 3, logs.count(t, "WARN", codeDoctorBGPFamilyUnstorable), "a new session warns again")
	findings, err = r.doctorCheck(runtimeHealthDoctorName)
	require.NoError(t, err)
	require.Len(t, findings, 1)
	assert.Contains(t, findings[0].Message, structuredPeer)
}
