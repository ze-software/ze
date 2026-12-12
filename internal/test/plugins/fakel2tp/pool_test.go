// Design: docs/functional-tests.md -- portable reload proof through the real subscriber pool handlers
// Related: pool.go -- keywordValues, poolRequest, poolRelease

package fakel2tp

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestKeywordValuesReadsWhatTheDispatcherForwards proves the pool commands read
// their keyword-only leaves as the dispatcher binds them: in any order, each
// keyword without regard to case.
//
// VALIDATES: `id 3 pool gold`, `pool gold id 3` and `ID 3 Pool gold` answer the
// same values; an odd count, an unknown keyword, a keyword typed twice and a
// missing keyword answer false.
// PREVENTS: a line the dispatcher accepted being refused by the handler because
// it read fixed positions or exact spellings.
func TestKeywordValuesReadsWhatTheDispatcherForwards(t *testing.T) {
	for _, args := range [][]string{
		{"id", "3", "pool", "gold"},
		{"pool", "gold", "id", "3"},
		{"ID", "3", "Pool", "gold"},
	} {
		values, ok := keywordValues(args, "id", "pool")
		require.True(t, ok, "%q", args)
		assert.Equal(t, map[string]string{"id": "3", "pool": "gold"}, values, "%q", args)
	}
	for _, args := range [][]string{
		{"id", "3", "pool"},
		{"id", "3", "name", "gold"},
		{"id", "3", "id", "4"},
		{"id", "3"},
		nil,
	} {
		_, ok := keywordValues(args, "id", "pool")
		assert.False(t, ok, "%q", args)
	}
}

// TestPoolRequestRefusesABadSession proves the session number is judged after
// the keywords are read.
//
// VALIDATES: a zero, a non-number and a number past 65535 are refused, and
// `default` names the default pool.
// PREVENTS: a malformed session reaching the pool handler.
func TestPoolRequestRefusesABadSession(t *testing.T) {
	id, name, err := poolRequest([]string{"pool", "default", "id", "4"})
	require.NoError(t, err)
	assert.Equal(t, uint16(4), id)
	assert.Empty(t, name)

	for _, session := range []string{"0", "x", "65536"} {
		_, _, err := poolRequest([]string{"id", session, "pool", "gold"})
		assert.Error(t, err, "session %q", session)
	}
}
