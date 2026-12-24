// Design: docs/architecture/doctor-and-health-checks.md -- the peer reset fix of bgp-ls-export.
// Related: doctor.go -- fixLSExportResetPeer.

package ls_export

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/linkstateevents"
)

// VALIDATES: a failed advertisement gives "ze request peer <address> teardown
// 4", the command ze-peer-cmd.yang declares as "request peer <selector>
// teardown <subcode>".
// PREVENTS: a fix line naming "ze clear bgp peer", which Ze does not have.
func TestDoctorLSExportPeerResetFixIsACommandZeHas(t *testing.T) {
	delivery := &exportDelivery{refused: "192.0.2.8", commands: make(map[string][]string)}
	exporter := newTopologyExporter(delivery)
	exporter.configure(exportConfig{enabled: true})
	exporter.peerState("192.0.2.8", true)
	require.NoError(t, exporter.replace("isis", &linkstateevents.Snapshot{
		Domain: linkstateevents.Domain{Protocol: linkstateevents.ISISLevel1},
		Nodes:  []linkstateevents.Node{{ID: nativeTestNode()}},
	}))
	require.Error(t, exporter.reconcile(context.Background()))

	findings, err := exporter.doctorCheck(lsExportStateDoctorName)
	require.NoError(t, err)
	require.Len(t, findings, 1)
	assert.Equal(t, "ze request peer 192.0.2.8 teardown 4", findings[0].Fix)
}
