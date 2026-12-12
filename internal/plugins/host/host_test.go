package host

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// VALIDATES: AC-19 & Choice C-3(a) -- `ze show host <word>` with no daemon,
// through the offline route an operator reaches (runOfflineCapture), exits 1
// for a word that names no view of `show host` (`bogus`, the retired `all`),
// prints no inventory and runs no detector, rather than answering the
// overview. A word that names a view (`cpu`, `platform`) runs as that view:
// TestOfflineShowHostPipeParityAndLazyEvaluation, "lone view word runs as its
// pipe form" (AC-9, Choice B).
// PREVENTS: a positional section word accepted silently by the offline
// fallback.
func TestOfflineShowHostRefusesWordNamingNoView(t *testing.T) {
	spy := newSpyOfflineDetector()
	t.Cleanup(setOfflineDetectorForTest(spy))

	for _, input := range []string{"show host bogus", "show host all"} {
		code, served, stdout, stderr := runOfflineCapture(t, input)
		require.True(t, served, "%s must be served by the offline fallback route", input)
		assert.Equal(t, 1, code, "%s must exit 1, stderr: %s", input, stderr)
		assert.Empty(t, stdout, "%s must print no inventory", input)
		assert.Contains(t, stderr, "fix: ", "%s must name its fix", input)
	}
	assert.Empty(t, spy.snapshot(), "a refused word must not run any detector")
}

// VALIDATES: AC-18 -- bare `ze show host` with no daemon, through the offline
// route and the real detector, exits 0. On darwin the inventory is mostly
// unsupported and the route still exits 0.
// PREVENTS: the offline fallback failing on the plain command.
func TestOfflineShowHostBareExitsZero(t *testing.T) {
	code, served, _, stderr := runOfflineCapture(t, "show host")
	require.True(t, served, "show host must be served by the offline fallback route")
	assert.Equal(t, 0, code, "show host must exit 0, stderr: %s", stderr)
}
