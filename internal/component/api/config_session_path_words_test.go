// Design: docs/architecture/api/architecture.md -- config session path words
// Related: config_session.go -- SetSegments, DeleteSegments, refuseEmptyPathWord

package api

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/sourceaccess"
)

type recordingPathEditor struct {
	sets    [][]string
	deletes [][]string
	value   string
	diff    string
}

func (e *recordingPathEditor) SetValue(path []string, key, value string) error {
	words := make([]string, 0, len(path)+1)
	words = append(words, path...)
	words = append(words, key)
	e.sets = append(e.sets, words)
	e.value = value
	e.diff = "+changed\n"
	return nil
}

func (e *recordingPathEditor) DeleteByPath(fullPath []string) error {
	words := make([]string, len(fullPath))
	copy(words, fullPath)
	e.deletes = append(e.deletes, words)
	e.diff = "-deleted\n"
	return nil
}

func (e *recordingPathEditor) EnableDeltaTracking()              {}
func (e *recordingPathEditor) Diff() string                      { return e.diff }
func (e *recordingPathEditor) ClearCandidate() error             { return nil }
func (e *recordingPathEditor) MarkCommittedContent(string) error { return nil }
func (e *recordingPathEditor) Discard() error                    { return nil }
func (e *recordingPathEditor) OriginalContent() string           { return "" }
func (e *recordingPathEditor) WorkingContent() string            { return "" }
func (e *recordingPathEditor) CommitDelta(sourceaccess.CommitOrigin, func(string, string) error) ([]string, error) {
	return nil, nil
}
func (e *recordingPathEditor) VerifyDelta(sourceaccess.CommitOrigin, func(string, string) error) (previous, candidate string, err error) {
	return "", "", nil
}

func (e *recordingPathEditor) StageDeltaCandidate(time.Time, sourceaccess.CommitOrigin, func(string, string) error) (string, string, []string, error) {
	return "", "v1", nil, nil
}

// VALIDATES: ConfigSessionManager preserves keys holding dots, slashes, and
// colons as single path words on Set/SetSegments and Delete/DeleteSegments, and
// refuses empty words without mutating the candidate.
// PREVENTS: dotted splitting cutting IP address keys into separate elements or
// empty path words reaching the editor.
func TestConfigSessionPathWords(t *testing.T) {
	cases := []struct {
		name  string
		words []string
	}{
		{"dotted ipv4 key", []string{"system", "name-server", "192.0.2.53", "source-address"}},
		{"slash key", []string{"policy", "prefix-list", "edge/in", "description"}},
		{"colon ipv6 key", []string{"system", "name-server", "2001:db8::53", "source-address"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			editor := &recordingPathEditor{}
			mgr := NewConfigSessionManager(func() (ConfigEditor, error) { return editor, nil })
			id, err := mgr.Enter("admin")
			require.NoError(t, err)

			require.NoError(t, mgr.Set(&ConfigSetRequest{Username: "admin", SessionID: id, Path: tc.words, Value: "auto"}))
			require.Len(t, editor.sets, 1)
			assert.Equal(t, tc.words, editor.sets[0])
			assert.Equal(t, "auto", editor.value)

			deleteWords := tc.words[:len(tc.words)-1]
			require.NoError(t, mgr.Delete(&ConfigDeleteRequest{Username: "admin", SessionID: id, Path: deleteWords}))
			require.Len(t, editor.deletes, 1)
			assert.Equal(t, deleteWords, editor.deletes[0])
		})
	}

	t.Run("empty word refused without changing draft", func(t *testing.T) {
		editor := &recordingPathEditor{}
		mgr := NewConfigSessionManager(func() (ConfigEditor, error) { return editor, nil })
		id, err := mgr.Enter("admin")
		require.NoError(t, err)

		err = mgr.SetSegments("admin", id, []string{"system", "", "name-server"}, "auto")
		require.Error(t, err)
		assert.Contains(t, err.Error(), "empty word")
		assert.Empty(t, editor.sets)
		assert.Empty(t, editor.diff)

		err = mgr.DeleteSegments("admin", id, []string{"system", ""})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "empty word")
		assert.Empty(t, editor.deletes)
		assert.Empty(t, editor.diff)
	})
}
