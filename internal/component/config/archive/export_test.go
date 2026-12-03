// Design: docs/guide/config-archive.md -- test-only hooks for archive_test package

package archive

import (
	"context"
	"net/http"
	"testing"
)

// WithArchiveClientForTest replaces archiveClient with a copy of client that
// preserves refuseArchiveRedirect and restores the original on t.Cleanup.
func WithArchiveClientForTest(t *testing.T, client *http.Client) {
	t.Helper()
	prev := archiveClient
	cp := *client
	cp.CheckRedirect = refuseArchiveRedirect
	archiveClient = &cp
	t.Cleanup(func() { archiveClient = prev })
}

// FireAllForTest runs the boot archive pass synchronously.
func (s *Scheduler) FireAllForTest(ctx context.Context) {
	s.fireAll(ctx)
}

// FireByTriggerForTest runs one trigger pass synchronously.
func (s *Scheduler) FireByTriggerForTest(ctx context.Context, trigger string) {
	s.fireByTrigger(ctx, trigger)
}
