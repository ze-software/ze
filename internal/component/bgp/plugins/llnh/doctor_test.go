// Design: docs/architecture/doctor-and-health-checks.md -- an engine-contract fault is raised
// Related: llnh.go -- llnhCapabilityExtractor

package llnh

import (
	"bytes"
	"context"
	"log/slog"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin/issuequeue"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// issueRecorder keeps what the queue's one worker raises. Read it after Flush.
type issueRecorder struct {
	raised []sdk.Issue
}

func (p *issueRecorder) RaiseIssue(_ context.Context, issue sdk.Issue) error {
	p.raised = append(p.raised, issue)
	return nil
}

func (p *issueRecorder) ClearIssue(_ context.Context, _, _ string) error {
	return nil
}

// VALIDATES: spec-doctor-coverage-7-bgp-plugins AC-80: a bgp section the
// engine delivers unreadable is logged with doctor-internal-defect and raised
// to the daemon through the plugin's queue.
// PREVENTS: a peer that loses its capability with nothing in `ze show doctor`.
func TestDoctorLLNHInternalDefect(t *testing.T) {
	var logs bytes.Buffer
	previous := logger()
	setLLNHLogger(slog.New(slog.NewTextHandler(&logs, nil)))
	t.Cleanup(func() { setLLNHLogger(previous) })
	recorder := &issueRecorder{}
	queue := issuequeue.Start(recorder)
	t.Cleanup(queue.Stop)
	var issues atomic.Pointer[issuequeue.Queue]
	issues.Store(queue)

	caps, err := llnhCapabilityExtractor(&issues)([]sdk.ConfigSection{{Root: "bgp", Data: "not-json"}})
	require.Error(t, err, "a section that is not JSON refuses the declaration")
	assert.Empty(t, caps)
	queue.Flush()

	require.Len(t, recorder.raised, 1)
	assert.Equal(t, diagnostic.CodeDoctorInternalDefect, recorder.raised[0].Code)
	assert.Equal(t, rpc.ReportError, recorder.raised[0].Severity)
	assert.Contains(t, recorder.raised[0].Message, "bgp-llnh")
	assert.Equal(t, "ze show doctor", recorder.raised[0].Fix)
	assert.Contains(t, logs.String(), "code="+diagnostic.CodeDoctorInternalDefect)
}
