// Design: docs/architecture/fleet-interface.md -- the pages of a task's results, read from the hub's answer

package activity

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin"
)

// pagedTaskViewer answers a task of three results, two on the first page.
func pagedTaskViewer() *stubViewer {
	return &stubViewer{dispatch: func(_ context.Context, line string) (*plugin.Response, error) {
		results := []any{
			map[string]any{"device": "cpe-01", "state": "failed"},
			map[string]any{"device": "cpe-02", "state": "unknown"},
		}
		more := true
		if strings.Contains(line, "limit cursor") {
			results = []any{map[string]any{"device": "cpe-03", "state": "failed"}}
			more = false
		}

		return testJSONResponse(map[string]any{
			"id": "T-1", "kind": "config-push", "state": "failed", "devices": []string{"cpe-01", "cpe-02", "cpe-03"},
			"counts":  map[string]any{"failed": 2, "unknown": 1, "finished": 3},
			"results": results, "results-total": 3, "has-more": more, "cursor": "c1",
		}), nil
	}}
}

// TestResultsOnAnotherPageAreNotOmitted reads both pages of a task.
//
// VALIDATES: neither page says that a result is gone, because each of the three
// stands on one of them.
// PREVENTS: "older device results are no longer listed" over results the next page
// holds.
func TestResultsOnAnotherPageAreNotOmitted(t *testing.T) {
	first, err := taskFor(t.Context(), pagedTaskViewer(), "T-1", "")
	require.NoError(t, err)
	require.True(t, first.HasMore)
	assert.Zero(t, first.OmittedResults)

	last, err := taskFor(t.Context(), pagedTaskViewer(), "T-1", "c1")
	require.NoError(t, err)
	assert.Zero(t, last.OmittedResults)
}
