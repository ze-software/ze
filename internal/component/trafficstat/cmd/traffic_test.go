// VALIDATES: AC-3 the severity verdict moved out of the neutral trafficstat layer
// and is now computed display-only in the CLI from Snapshot.History, reproducing
// the historical ">2x recent-average caution / >5x danger" thresholds (need >=5
// samples; a zero average is normal).
// PREVENTS: a monitor-TUI severity regression when the verdict left window.go, and
// divide-by-zero on a cold/zero history.

package cmd

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/trafficstat"
	"github.com/ze-software/ze/internal/core/opererr"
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

// VALIDATES: show traffic stat and monitor traffic stat declare ShapeDoc, a
// keyed | limit name typed by the name kind, and name as their default
// selector.
// PREVENTS: Gate 1/2/3 regressions on show/monitor traffic stat; an untyped
// key or a missing default (AC-9, AC-11).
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
		assert.Equal(t, map[string]string{limitKeyName: command.ValueKindName}, filters[0].KeyKinds)

		selector, declared := command.DefaultSelectorForCommand(cmdPath)
		require.True(t, declared, "no default selector for %s", cmdPath)
		key, isKey := selector.Key()
		assert.True(t, isKey, cmdPath)
		assert.Equal(t, limitKeyName, key, cmdPath)
	}
}

// dispatchFixture records the command paths and installs a model answer with
// no leaves, so command.CanonicalLine judges a line by this package's own
// declarations alone.
func dispatchFixture(t *testing.T, paths ...string) {
	t.Helper()
	restore := command.ReplaceArgDefSourceForTest(func(string) ([]command.ArgDef, error) { return nil, nil })
	t.Cleanup(func() { command.ReplaceArgDefSourceForTest(restore) })
	for _, path := range paths {
		require.NoError(t, command.RegisterCommandPath(path))
	}
}

// operatorRefusal asserts err is an operator refusal and answers it.
func operatorRefusal(t *testing.T, err error) *opererr.Error {
	t.Helper()
	require.Error(t, err, "the line was accepted; want an operator refusal")
	refusal, ok := errors.AsType[*opererr.Error](err)
	require.True(t, ok, "refusal %v is not an operator error", err)
	return refusal
}

// VALIDATES: a word typed after show/monitor traffic stat is judged by the
// dispatcher from this package's declarations: one word is the interface
// (`| limit name <word>`), the retired `name` and `name <interface>` keep
// their pipe fix, and two words are refused.
// PREVENTS: a handler reading or refusing a positional word itself (AC-9),
// and `name` taken as an interface name.
func TestTrafficStatWordJudgedByDispatcher(t *testing.T) {
	dispatchFixture(t, cmdShowTrafficStat, cmdMonitorTrafficStat)

	for _, tc := range []struct{ input, want string }{
		{"show traffic stat eth0", "show traffic stat | limit name eth0"},
		{"monitor traffic stat eth0", "monitor traffic stat | limit name eth0"},
		{"show traffic stat | limit name eth0", "show traffic stat | limit name eth0"},
	} {
		got, err := command.CanonicalLine(tc.input)
		require.NoError(t, err, tc.input)
		assert.Equal(t, tc.want, got, tc.input)
	}

	for _, tc := range []struct{ input, fix string }{
		{"show traffic stat name", fixShowTrafficStatLimit},
		{"show traffic stat name eth0", "show traffic stat | limit name eth0"},
		{"monitor traffic stat name", fixMonitorTrafficStatLimit},
		{"monitor traffic stat name eth0", "monitor traffic stat | limit name eth0"},
	} {
		_, err := command.CanonicalLine(tc.input)
		assert.Equal(t, tc.fix, operatorRefusal(t, err).Fix(), tc.input)
	}

	_, err := command.CanonicalLine("show traffic stat eth0 eth1")
	require.NotNil(t, operatorRefusal(t, err), "two words must be refused")
}

// VALIDATES: a name the sampled snapshot does not hold is refused, listing the
// interfaces it holds, whether or not a traffic collector feeds it (a degraded
// snapshot carrying interface rates is judged too); a held name and a snapshot
// with no interface list (not sampled yet) pass.
// PREVENTS: a mistyped interface answered with an empty interface list (the
// name-kind owner refusal of AC-13), including on a box with no collector.
func TestTrafficStatRefusesUnknownInterface(t *testing.T) {
	snap := &trafficstat.Snapshot{Interfaces: []trafficstat.InterfaceEntry{{Name: "eth1"}, {Name: "eth0"}}}

	assert.Nil(t, unknownInterfaceRefusal(cmdShowTrafficStat, snap, ""))
	assert.Nil(t, unknownInterfaceRefusal(cmdShowTrafficStat, snap, "eth0"))

	refusal := unknownInterfaceRefusal(cmdShowTrafficStat, snap, "eth9")
	require.NotNil(t, refusal)
	assert.Contains(t, refusal.Problem(), `"eth9"`)
	assert.Contains(t, refusal.Why(), "eth0, eth1")
	assert.Equal(t, cmdShowTrafficStat, refusal.Fix())

	unsampled := &trafficstat.Snapshot{Degraded: true}
	assert.Nil(t, unknownInterfaceRefusal(cmdShowTrafficStat, unsampled, "eth9"))

	ratesOnly := &trafficstat.Snapshot{Degraded: true, Interfaces: []trafficstat.InterfaceEntry{{Name: "eth0"}}}
	assert.Nil(t, unknownInterfaceRefusal(cmdShowTrafficStat, ratesOnly, "eth0"))
	refusal = unknownInterfaceRefusal(cmdShowTrafficStat, ratesOnly, "eth9")
	require.NotNil(t, refusal, "a degraded snapshot carrying interface rates judges the name")
	assert.Contains(t, refusal.Why(), "eth0")

	empty := &trafficstat.Snapshot{Interfaces: []trafficstat.InterfaceEntry{}}
	refusal = unknownInterfaceRefusal(cmdShowTrafficStat, empty, "eth9")
	require.NotNil(t, refusal, "a sampled snapshot holding no interface refuses every name")
	assert.Contains(t, refusal.Why(), "hold no interface")
}
