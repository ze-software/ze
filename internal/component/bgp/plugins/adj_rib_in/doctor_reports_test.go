// Design: docs/architecture/doctor-and-health-checks.md -- commands, bounds and records of the bgp-adj-rib-in reports.
// Related: doctor.go -- pruneValidationTimeoutsLocked, reportInternalDefect.
// Related: rib_validation.go -- sweepExpiredPending prunes once per sweep.

package adj_rib_in

import (
	"errors"
	"net/netip"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// VALIDATES: the peer reset fix of bgp-adj-rib-in, on its own and in the
// explanation of doctor-bgp-peer-up-replay-incomplete, is the command
// "request peer <selector> teardown <subcode>" of ze-peer-cmd.yang.
// PREVENTS: a fix line naming "ze clear bgp peer", which Ze does not have.
func TestDoctorPeerResetFixIsACommandZeHas(t *testing.T) {
	assert.Equal(t, "ze request peer 192.0.2.8 teardown 4", bgp.ResetPeerCommand("", "192.0.2.8"))

	meta := diagnostic.Lookup("doctor-bgp-peer-up-replay-incomplete")
	require.NotNil(t, meta)
	assert.Contains(t, meta.Description, "`ze request peer <peer> teardown 4`")
	assert.NotContains(t, meta.Description, "ze clear bgp peer")
}

// VALIDATES: one sweep drops every validation timeout record past the report
// window, with no pending route expiring, and keeps a record inside it.
// PREVENTS: pruning inside the per-route path, which walks every peer for each
// expired route and never runs when no route expires.
func TestDoctorValidationTimeoutRecordsPrunedBySweep(t *testing.T) {
	r := newTestManager(t)
	old := receivedPeerOf(netip.MustParseAddr("192.0.2.1"), 1, 1)
	fresh := receivedPeerOf(netip.MustParseAddr("192.0.2.2"), 2, 2)
	now := time.Now()

	r.mu.Lock()
	defer r.mu.Unlock()
	r.recordValidationTimeoutLocked(old, now.Add(-2*validationTimeoutReportWindow))
	r.recordValidationTimeoutLocked(fresh, now)
	require.Contains(t, r.validationTimeouts, old)

	r.sweepExpiredPending()
	assert.NotContains(t, r.validationTimeouts, old)
	assert.Contains(t, r.validationTimeouts, fresh)
}

// VALIDATES: an internal defect whose text and subject exceed the report limits
// reaches the daemon cut at a character boundary, inside both limits. The two
// rows shift the two-byte characters by one byte, so one of them always has a
// character across the limit.
// PREVENTS: a report holding half a character, which is not valid UTF-8.
func TestDoctorInternalDefectCutAtACharacter(t *testing.T) {
	for _, lead := range []string{"d", "dd"} {
		t.Run(lead, func(t *testing.T) {
			r := newTestManager(t)
			pub, q := startDoctorIssueQueue(t, r)
			r.reportInternalDefect(lead+strings.Repeat("\u00e9", rpc.ReportSubjectMax), lead,
				errors.New(strings.Repeat("\u00e9", rpc.ReportMessageMax)))
			q.Flush()

			issues := snapshotDoctorIssues(pub)
			require.Len(t, issues, 1)
			assert.True(t, utf8.ValidString(issues[0].Message), "message is valid UTF-8")
			assert.LessOrEqual(t, len(issues[0].Message), rpc.ReportMessageMax)
			assert.True(t, utf8.ValidString(issues[0].Subject), "subject is valid UTF-8")
			assert.LessOrEqual(t, len(issues[0].Subject), rpc.ReportSubjectMax)
		})
	}
}
