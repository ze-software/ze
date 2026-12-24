// Design: docs/architecture/doctor-and-health-checks.md -- one refused BGP-LS domain keeps its row while another is accepted.
// Related: export_state.go -- sourceErrors, keyed by native domain.
// Related: doctor.go -- the rows and their fixes.

package ls_export

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/linkstateevents"
)

// overLimitSnapshot returns a snapshot of domain with one node more than the
// exporter accepts.
func overLimitSnapshot(domain linkstateevents.Domain) *linkstateevents.Snapshot {
	return &linkstateevents.Snapshot{Domain: domain, Nodes: make([]linkstateevents.Node, linkstateevents.RouteMax+1)}
}

// TestDoctorLSExportRefusedDomainKeepsItsRow refuses one IS-IS level, then
// accepts the other level of the same source.
//
// VALIDATES: AC-40: each refused native domain has its own row, which names the
// source, protocol, instance and area, and only an accepted snapshot of that
// domain removes it.
// PREVENTS: a refused level or area hidden by the next good snapshot of another
// one, so its stale topology reads as healthy.
func TestDoctorLSExportRefusedDomainKeepsItsRow(t *testing.T) {
	exporter := newTopologyExporter(&exportDelivery{commands: make(map[string][]string)})
	exporter.configure(exportConfig{enabled: true})

	level1 := linkstateevents.Domain{Protocol: linkstateevents.ISISLevel1, Instance: 1, Area: 1}
	level2 := linkstateevents.Domain{Protocol: linkstateevents.ISISLevel2, Instance: 1, Area: 2}

	require.Error(t, exporter.replace("isis", overLimitSnapshot(level2)))
	require.NoError(t, exporter.replace("isis", &linkstateevents.Snapshot{
		Domain: level1, Nodes: []linkstateevents.Node{{ID: nativeTestNode()}},
	}))

	findings := exporter.runtimeDoctorCheck()
	require.Len(t, findings, 1, "level 2 is still refused after level 1 was accepted")
	assert.Equal(t, codeDoctorBGPLSExportStale, findings[0].Code)
	assert.Contains(t, findings[0].Message, "isis domain protocol-id 2 native-instance 1 native-area 2")
	assert.Contains(t, findings[0].Message, "exceeds route limit")

	require.Error(t, exporter.replace("isis", overLimitSnapshot(level1)))
	findings = exporter.runtimeDoctorCheck()
	require.Len(t, findings, 2, "each refused level has its own row")
	assert.Contains(t, findings[0].Message, "protocol-id 1 ")
	assert.Contains(t, findings[1].Message, "protocol-id 2 ")

	for _, domain := range []linkstateevents.Domain{level1, level2} {
		require.NoError(t, exporter.replace("isis", &linkstateevents.Snapshot{Domain: domain}))
	}
	assert.Empty(t, exporter.runtimeDoctorCheck(), "an accepted snapshot of a domain removes its row")
}

// TestDoctorLSExportFixesLeaveTheReport asserts the literal repair of the two
// rows whose cause is not a peer.
//
// VALIDATES: the fix of a failed snapshot request reads the logged error, and
// the fix of a refused snapshot is a command Ze answers.
// PREVENTS: a fix that sends the operator back to the report they are reading,
// and `ze show config bgp ls-export`, which the command tree does not have.
func TestDoctorLSExportFixesLeaveTheReport(t *testing.T) {
	exporter := newTopologyExporter(&exportDelivery{commands: make(map[string][]string)})
	exporter.configure(exportConfig{enabled: true})
	exporter.setSnapshotRequestErr(errors.New("event bus unavailable"))
	require.Error(t, exporter.replace("isis", nil))

	findings := exporter.runtimeDoctorCheck()
	require.Len(t, findings, 2)
	assert.Equal(t, "ze show log recent", findings[0].Fix)
	assert.Equal(t, "ze show config running | get bgp.ls-export", findings[1].Fix)
}
