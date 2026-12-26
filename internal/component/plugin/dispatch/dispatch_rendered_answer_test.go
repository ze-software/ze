// Design: docs/architecture/api/json-format.md — what `data` holds for a piped line
// Related: command.go -- applyAnswerStep and renderedAnswer, the producer under test.

package dispatch

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin"
)

// TestRenderedAnswerMarshalsAsJSONString asks whether the engine's rendered
// answer marshals to the text as one JSON string, the data D-6 decided, while
// plugin.RawJSON keeps refusing the same string from a handler.
//
// Method: marshal a response carrying a renderedAnswer of a two-line table and
// decode it back; marshal the quoted text as RawJSON and expect the refusal.
//
// Red before the fix: applyAnswerStep carried the text as RawJSON, so the
// first marshal failed with "must be a JSON object or an array".
func TestRenderedAnswerMarshalsAsJSONString(t *testing.T) {
	t.Parallel()
	const text = "NAME  STATE\na     up\n"
	encoded, err := plugin.ResponseJSON(&plugin.Response{Status: plugin.StatusDone, Data: renderedAnswer{text: text}}, nil)
	require.NoError(t, err)
	var decoded string
	require.NoError(t, json.Unmarshal([]byte(encoded), &decoded), "the data is one JSON string")
	assert.Equal(t, text, decoded)

	quoted, err := json.Marshal(text)
	require.NoError(t, err)
	_, err = json.Marshal(plugin.RawJSON(quoted))
	require.Error(t, err, "RawJSON still refuses finished text from a handler")
}
