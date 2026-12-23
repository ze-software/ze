// Design: docs/architecture/aaa-tacacs.md -- a replaced AAA bundle stops its server checks
// Related: aaa_lifecycle.go -- closeRetiredAAABundle

package hub

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/aaa"
	"github.com/ze-software/ze/internal/core/report"
)

// retiringBackend is an infraBootBackend whose contribution also has checks to
// stop.
type retiringBackend struct {
	infraBootBackend
	retire func()
}

func (b *retiringBackend) Build(params aaa.BuildParams) (aaa.Contribution, error) {
	contribution, err := b.infraBootBackend.Build(params)
	contribution.Retire = b.retire
	return contribution, err
}

// VALIDATES: a reload that replaces the AAA bundle while an accounted command
// runs stops the checks of the old servers and clears their warning at once. The
// old bundle stays usable until the command's STOP, and closes after it.
// PREVENTS: a server the operator removed that Ze goes on checking and reporting
// for as long as a streaming command runs.
func TestRetiredBundleStopsServerChecksBeforeStop(t *testing.T) {
	resetAAABundleForTest(t)
	const (
		protocol = "retire-test"
		address  = "192.0.2.1:49"
	)
	checking := make(chan struct{})
	checkEnded := make(chan struct{})
	monitor := aaa.NewServerMonitor(aaa.ServerMonitorConfig{
		Protocol: protocol,
		Purpose:  aaa.PurposeLogin,
		Servers:  []string{address},
		Check: func(ctx context.Context, _ string) error {
			close(checking)
			<-ctx.Done()
			close(checkEnded)
			return ctx.Err()
		},
	})
	t.Cleanup(monitor.Close)
	monitor.NoteUnanswered(address, monitor.Now(), aaa.CauseNoAnswer)
	<-checking
	warnings := func() int {
		count := 0
		for _, issue := range report.Warnings() {
			if issue.Source == protocol {
				count++
			}
		}
		return count
	}
	require.Equal(t, 1, warnings())

	accounting := &bundleAccountantProbe{name: "old"}
	var closed bool
	swapAAABundle(buildInfraBootBundle(t, &retiringBackend{
		name: "old", authenticator: &stubAuthn{}, accountant: accounting, closed: &closed,
		retire: monitor.Close,
	}), nil)
	accountant := newLiveAAABundleAccountant()
	taskID := accountant.CommandStart("alice", "192.0.2.7", "show log")

	swapAAABundle(&aaa.Bundle{}, nil)
	assert.False(t, closed, "the running command still owes its STOP")
	assert.Zero(t, warnings(), "the warning of a removed server ends with the reload")
	select {
	case <-checkEnded:
	default: // Close joins the worker, so an unfinished check is a defect
		assert.Fail(t, "the check of a removed server still runs")
	}

	accountant.CommandStop(taskID, "alice", "192.0.2.7", "show log")
	assert.Equal(t, []string{"show log"}, accounting.stops)
	assert.True(t, closed, "the STOP releases the retired bundle")
}
