// VALIDATES: AC-3 the severity verdict moved out of the neutral trafficstat layer
// and is now computed display-only in the CLI from Snapshot.History, reproducing
// the historical ">2x recent-average caution / >5x danger" thresholds (need >=5
// samples; a zero average is normal).
// PREVENTS: a monitor-TUI severity regression when the verdict left window.go, and
// divide-by-zero on a cold/zero history.

package cmd

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/commandtest"
	"github.com/ze-software/ze/internal/component/plugin"
)

func TestDisplaySeverityFromHistory(t *testing.T) {
	cases := []struct {
		name    string
		history []float64
		want    string
	}{
		{"too-few-samples", []float64{1, 100, 100, 100}, "normal"},
		{"zero-average", []float64{0, 0, 0, 0, 0, 0}, "normal"},
		{"steady", []float64{5, 5, 5, 5, 5, 5}, "normal"},
		{"caution-over-2x", []float64{1, 1, 1, 1, 1, 10}, "caution"},
		{"danger-over-5x", []float64{1, 1, 1, 1, 1, 30}, "danger"},
		{"nil-history", nil, "normal"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := displaySeverity(tc.history); got != tc.want {
				t.Errorf("displaySeverity(%v) = %q, want %q", tc.history, got, tc.want)
			}
		})
	}
}

// VALIDATES: show traffic stat and monitor traffic stat declare ShapeDoc and
// keyed | limit name, and refuse retired positional name arguments with
// actionable pipe guidance.
// PREVENTS: Gate 1/2/3 regressions on show/monitor traffic stat.
func TestTrafficStatMetadataAndPipes(t *testing.T) {
	for _, cmdPath := range []string{cmdShowTrafficStat, cmdMonitorTrafficStat} {
		shape, ok := command.ShapeForCommand(cmdPath)
		require.True(t, ok, "missing shape for %s", cmdPath)
		assert.Equal(t, command.ShapeDoc, shape)

		filters := command.PipeFiltersForCommand(cmdPath)
		require.Len(t, filters, 1, "expected single limit filter for %s", cmdPath)
		assert.Equal(t, pipeOpLimit, filters[0].Name)
		assert.Equal(t, command.ArgText, filters[0].Argument)
		assert.Equal(t, []string{limitKeyName}, filters[0].Keys)
	}

	resp, err := handleShowTraffic(nil, commandtest.Args("name", "eth0"))
	require.NoError(t, err)
	assert.Equal(t, plugin.StatusError, resp.Status)
	assert.Contains(t, resp.Error, fixShowTrafficStatLimit)

	resp, err = handleMonitorTraffic(nil, commandtest.Args("name", "eth0"))
	require.NoError(t, err)
	assert.Equal(t, plugin.StatusError, resp.Status)
	assert.Contains(t, resp.Error, fixMonitorTrafficStatLimit)
}
