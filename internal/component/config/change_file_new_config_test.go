package config

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// VALIDATES: the new-config and mixed-config lines round-trip beside entries
// and structural ops, count as neither, and go with their own session alone.
// PREVENTS: a line read as a pending change, one word read as the other, or a
// line lost by a reader that writes the change file back.
func TestChangeFileNewConfigLine(t *testing.T) {
	const (
		alice = "alice@web%2026-12-27T10:00:00Z"
		bob   = "alice@ssh%2026-12-27T11:00:00Z"
	)
	for second, baseline := range map[string]ChangeBaseline{
		ChangeFileNewConfigToken:   ChangeBaselineNew,
		ChangeFileMixedConfigToken: ChangeBaselineMixed,
	} {
		t.Run(second, func(t *testing.T) {
			content := "#alice @web %2026-12-27T10:00:00Z new-config\n" +
				"#alice @ssh %2026-12-27T11:00:00Z " + second + "\n" +
				"#alice @web %2026-12-27T10:00:00Z rename bgp peer rome to paris\n" +
				"#alice @web %2026-12-27T10:00:00Z set bgp peer paris description one\n"
			schema := testChangeFileSchema()
			tree, meta, ops, err := ParseChangeFile(content, NewSetParser(schema))
			require.NoError(t, err)
			assert.Len(t, ops, 1)
			assert.Equal(t, []string{alice}, meta.AllSessions(), "a line with no change names no session")
			assert.Len(t, meta.SessionEntries(schema, alice), 1)
			assert.Equal(t, []string{alice, bob}, meta.BaselineSessions())
			assert.Equal(t, ChangeBaselineNew, meta.Baseline(alice))
			assert.Equal(t, baseline, meta.Baseline(bob))
			assert.Equal(t, content, SerializeChangeFile(tree, meta, ops, schema))
			assert.Equal(t, content, SerializeChangeFile(tree, meta.Clone(), ops, schema))

			meta.RemoveSession(alice)
			assert.Equal(t, ChangeBaselineExisting, meta.Baseline(alice))
			assert.Equal(t, baseline, meta.Baseline(bob))
		})
	}
}

// VALIDATES: a new-config or mixed-config line with no owner, or with more
// words, is refused.
// PREVENTS: a line no session can remove, and a misspelled line read as one.
func TestChangeFileRejectsMalformedNewConfigLine(t *testing.T) {
	for _, line := range []string{
		"new-config", "#alice @web new-config now",
		"mixed-config", "#alice @web mixed-config now",
	} {
		_, _, _, err := ParseChangeFile(line+"\n", NewSetParser(testChangeFileSchema()))
		require.Error(t, err, line)
	}
}
