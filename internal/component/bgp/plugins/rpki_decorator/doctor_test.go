// Design: docs/architecture/doctor-and-health-checks.md -- AC-67 decorator emit failure reporting
// Detail: decorator.go -- reportDecoratorEmitFailed

package rpki_decorator

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin/issuequeue"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

type recordingDecoratorIssuePublisher struct {
	mu     sync.Mutex
	raised []sdk.Issue
}

func (p *recordingDecoratorIssuePublisher) RaiseIssue(_ context.Context, issue sdk.Issue) error {
	p.mu.Lock()
	p.raised = append(p.raised, issue)
	p.mu.Unlock()
	return nil
}

func (p *recordingDecoratorIssuePublisher) ClearIssue(_ context.Context, _, _ string) error {
	return nil
}

func (p *recordingDecoratorIssuePublisher) issues() []sdk.Issue {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := make([]sdk.Issue, len(p.raised))
	copy(out, p.raised)
	return out
}

// TestDoctorDecoratorEmitFailedRaisesEvent proves AC-67 for bgp-rpki-decorator:
// when emitting a decorated update-rpki event fails, the Warn line carries
// doctor-rpki-verdict-undelivered and a transient error event is raised stating
// subscribers miss validation state.
//
// VALIDATES: AC-67 log code tagging and RaiseIssue delivery in rpki_decorator.
// PREVENTS: undelivered decorated RPKI events going invisible to show doctor.
func TestDoctorDecoratorEmitFailedRaisesEvent(t *testing.T) {
	prev := logger()
	t.Cleanup(func() { setLogger(prev) })
	var logBuf bytes.Buffer
	setLogger(slog.New(slog.NewTextHandler(&logBuf, &slog.HandlerOptions{Level: slog.LevelWarn})))

	pub := &recordingDecoratorIssuePublisher{}
	q := issuequeue.Start(pub)
	t.Cleanup(q.Stop)

	reportDecoratorEmitFailed(q, "192.0.2.1", errors.New("event bus closed"))
	q.Flush()

	logged := logBuf.String()
	assert.Contains(t, logged, "code="+codeDoctorRPKIVerdictUndelivered)
	assert.Contains(t, logged, "192.0.2.1")

	raised := pub.issues()
	require.Len(t, raised, 1)
	assert.Equal(t, rpc.ReportError, raised[0].Severity)
	assert.Equal(t, codeDoctorRPKIVerdictUndelivered, raised[0].Code)
	assert.Equal(t, "emit-update-rpki/192.0.2.1", raised[0].Subject)
	assert.Contains(t, raised[0].Message, "192.0.2.1")
	assert.Contains(t, raised[0].Message, "subscribers miss validation state")
	assert.Equal(t, fixShowDoctor, raised[0].Fix)
	assert.NotContains(t, raised[0].Fix, "\n")
}
