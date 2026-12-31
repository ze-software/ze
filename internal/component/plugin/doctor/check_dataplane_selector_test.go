// Design: docs/architecture/doctor-and-health-checks.md -- plugin lifecycle checks
// Related: check_dataplane_writer.go -- checkDataPlaneWriter, the check under test

package doctor

import (
	"net"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/diagnostic"
)

// TestDataPlaneWriterCheckReportsAnUnregisteredSelector runs the check in a
// registry that holds a route producer and no data-plane selector.
//
// VALIDATES: one error row names the producer and says why the data plane was
// not read, with the fix of that refusal, as the start does. A config that
// loads no producer has no row.
// PREVENTS: a row that names an empty data plane, and a healthy config reported
// for a selector it does not need.
// MUTATION: return rows for a refusal too in checkDataPlaneWriter (first half
// red), or drop its `len(rows) == 0` guard (second half red).
func TestDataPlaneWriterCheckReportsAnUnregisteredSelector(t *testing.T) {
	snapshot := registry.Snapshot()
	registry.Reset()
	t.Cleanup(func() { registry.Restore(snapshot) })
	if err := registry.Register(registry.Registration{
		Name: dataPlaneProducerFixture, Description: "test",
		RunEngine: func(net.Conn) int { return 0 }, CLIHandler: func([]string) int { return 0 },
		NeedsDataPlane: true, ConfigRoots: []string{dataPlaneProducerRoot},
	}); err != nil {
		t.Fatal(err)
	}
	_, refusal := server.ConfigDataPlane(map[string]any{})
	if refusal == nil {
		t.Fatal("the fixture registry still answers a data plane")
	}

	rows := checkDataPlaneWriter(diagnostic.DoctorCheckContext{Tree: dataPlaneWriterTree(false, "")})
	if len(rows) != 1 {
		t.Fatalf("rows = %+v; want exactly one", rows)
	}
	if rows[0].Severity != diagnostic.SeverityError {
		t.Errorf("severity = %q; want %q", rows[0].Severity, diagnostic.SeverityError)
	}
	for _, want := range []string{dataPlaneProducerFixture, config.ErrNoPrimaryDataPlane.Error()} {
		if !strings.Contains(rows[0].Message, want) {
			t.Errorf("message %q does not hold %q", rows[0].Message, want)
		}
	}
	if rows[0].Fix != refusal.Fix() {
		t.Errorf("fix = %q; want the fix of the refusal, %q", rows[0].Fix, refusal.Fix())
	}

	if rows := checkDataPlaneWriter(diagnostic.DoctorCheckContext{Tree: config.NewTree()}); len(rows) != 0 {
		t.Errorf("no producer: rows = %+v; want none", rows)
	}
}
