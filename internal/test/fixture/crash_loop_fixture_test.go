// Design: docs/architecture/api/process-protocol.md -- "A restart is bounded"
// Related: crash_loop_fixture.go -- the plugin under test

package fixture

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// VALIDATES: the number of deaths is read, and anything that is no such number
// is refused.
func TestParseCrashLoop(t *testing.T) {
	deaths, err := parseCrashLoop([]string{"6"})
	require.NoError(t, err)
	assert.Equal(t, 6, deaths)
	for _, args := range [][]string{nil, {"0"}, {"-1"}, {"101"}, {"six"}, {"6", "7"}} {
		_, err := parseCrashLoop(args)
		assert.Error(t, err, "arguments %q", args)
	}
}

// VALIDATES: each count is one more than the last, across calls that share only
// the marker file, as two processes do.
func TestCountGeneration(t *testing.T) {
	t.Chdir(t.TempDir())
	for want := 1; want <= 3; want++ {
		got, err := countGeneration(crashLoopMarker)
		require.NoError(t, err)
		assert.Equal(t, want, got)
	}
}
