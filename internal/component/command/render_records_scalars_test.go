// Design: docs/architecture/api/ipc_protocol.md -- the envelope scalars an answer states after its rows
// Related: render_records.go -- RenderRecordsWithOptions, writeScalarsLine

package command

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// recordCounter is the counter every answer of this file carries beside its
// rows, and unknownCounter one whose value the producer cannot state.
const (
	recordCounter  = "commands-total"
	unknownCounter = "commands-selected"
)

// countedScalars states the two counters of an answer of count rows.
func countedScalars(count int) []rpc.EnvelopeScalar {
	return []rpc.EnvelopeScalar{
		{Key: recordCounter, Value: json.RawMessage(textbuf.StringInt(int64(count)))},
		{Key: unknownCounter, Value: json.RawMessage("null")},
	}
}

// renderCounted renders count rows through chain with their counters, and
// requires the counters to be asked for at most once.
func renderCounted(t *testing.T, chain string, count int) (string, RecordAnswer) {
	t.Helper()
	asked := 0
	var body strings.Builder
	answer, err := RenderRecordsWithOptions(&body, chain, "", recordEnvelope, nil, commandRecords(count, nil), RenderOptions{
		Scalars: func() []rpc.EnvelopeScalar {
			asked++
			return countedScalars(count)
		},
	})
	require.NoError(t, err)
	assert.LessOrEqual(t, asked, 1, "the scalars of one answer are read once")
	return strings.TrimRight(body.String(), "\n"), answer
}

// TestRenderedRecordsCarryEnvelopeScalars renders a counted walk on both sides
// of the buffering window and compares it with the same chain over a document
// this file builds by hand.
//
// VALIDATES: spec-show-rib-5-bgp-rib C-10, R-11 -- every format that renders a
// document carries the counters beside the rows, whichever rows the chain kept
// or reordered; an operator that names fields leaves the counters it leaves of
// a document; and the counters are no record of the answer.
// PREVENTS: an answer losing its counters, or keeping ones the chain removed,
// the day its walk passes 256 rows.
func TestRenderedRecordsCarryEnvelopeScalars(t *testing.T) {
	t.Setenv("ze.cli.format", "text")
	env.ResetCache()
	t.Cleanup(env.ResetCache)

	// first2 is a chain that keeps two rows; total and selected are the
	// counters it leaves.
	type want struct {
		first2, total, selected bool
	}
	for chain, want := range map[string]want{
		"system command list":                                {total: true, selected: true},
		"system command list | text":                         {total: true, selected: true},
		"system command list | table":                        {total: true, selected: true},
		"system command list | json":                         {total: true, selected: true},
		"system command list | yaml":                         {total: true, selected: true},
		"system command list | raw":                          {total: true, selected: true},
		"system command list | sort value desc | json":       {total: true, selected: true},
		"system command list | first 2 | json":               {first2: true, total: true, selected: true},
		"system command list | hide help | json":             {total: true, selected: true},
		"system command list | hide commands-total | json":   {selected: true},
		"system command list | select value | json":          {},
		"system command list | first 2 | select value | raw": {first2: true},
	} {
		for _, count := range []int{3, rpc.AnswerBufferThreshold + 44} {
			t.Run(chain+", "+textbuf.StringInt(int64(count))+" rows", func(t *testing.T) {
				document := strings.TrimSuffix(collapseForTest(t, recordEnvelope, count), "}") +
					`,"` + recordCounter + `":` + textbuf.StringInt(int64(count)) + `,"` + unknownCounter + `":null}`
				_, format, problem := ProcessPipesDefaultFormatChecked(chain, "")
				require.Empty(t, problem)

				got, answer := renderCounted(t, chain, count)

				assert.Equal(t, want.total, strings.Contains(got, recordCounter), recordCounter)
				assert.Equal(t, want.selected, strings.Contains(got, unknownCounter), unknownCounter)
				assert.Equal(t, strings.TrimRight(format(document), "\n"), got)
				rows := uint64(count)
				if want.first2 {
					rows = 2
				}
				assert.Equal(t, rows, answer.Count, "a counter is not a record")
			})
		}
	}
}

// TestStreamedNDJSONEndsWithEnvelopeScalars streams a counted walk, which no
// document is left to carry the counters of.
//
// VALIDATES: spec-show-rib-5-bgp-rib C-10 -- a streamed `| ndjson` writes its
// rows and then one line holding the counters, counted as no record; a chain
// that transforms its lines, and one that answers for itself, state none.
// PREVENTS: a streamed answer dropping its counters, and `| ndjson | last 1`
// or `| count` answering a counter line in place of what was asked.
func TestStreamedNDJSONEndsWithEnvelopeScalars(t *testing.T) {
	const count = rpc.AnswerBufferThreshold + 44

	body, answer := renderCounted(t, "system command list | ndjson", count)
	lines := strings.Split(body, "\n")
	require.Len(t, lines, count+1)
	assert.JSONEq(t, `{"value":"show cmd-299","help":"row 299"}`, lines[count-1])
	assert.Equal(t, `{"commands-total":300,"commands-selected":null}`, lines[count])
	assert.Equal(t, uint64(count), answer.Count)
	assert.Equal(t, rpc.AnswerTypeMap, answer.Type)

	for chain, want := range map[string]string{
		"system command list | ndjson | last 1":        `{"help":"row 299","value":"show cmd-299","pipe":[{"op":"last","arg":"1"}]}`,
		"system command list | ndjson | match cmd-299": `{"help":"row 299","value":"show cmd-299","pipe":[{"op":"match","arg":"cmd-299"}]}`,
		"system command list | ndjson | count":         `{"count":300,"pipe":[{"op":"count"}]}`,
		"system command list | count | ndjson":         `{"count":300,"pipe":[{"op":"count"}]}`,
	} {
		t.Run(chain, func(t *testing.T) {
			body, answer := renderCounted(t, chain, count)
			assert.JSONEq(t, want, body)
			assert.Equal(t, uint64(1), answer.Count)
		})
	}

	t.Run("a line transform that keeps every row", func(t *testing.T) {
		body, _ := renderCounted(t, "system command list | ndjson | match cmd", count)
		assert.Len(t, strings.Split(body, "\n"), count)
		assert.NotContains(t, body, recordCounter)
	})
}

// TestRenderedRecordsRefuseAScalarUnderTheRowsKey names the rows' own key as a
// counter, on the rendered and on the streamed path.
//
// VALIDATES: a scalar no envelope can carry is refused by name on both.
// PREVENTS: a counter line that reads as the rows of the answer.
func TestRenderedRecordsRefuseAScalarUnderTheRowsKey(t *testing.T) {
	for _, chain := range []string{"system command list | json", "system command list | ndjson"} {
		t.Run(chain, func(t *testing.T) {
			var body strings.Builder
			_, err := RenderRecordsWithOptions(&body, chain, "", recordEnvelope, nil,
				commandRecords(rpc.AnswerBufferThreshold+1, nil), RenderOptions{
					Scalars: func() []rpc.EnvelopeScalar {
						return []rpc.EnvelopeScalar{{Key: recordEnvelope, Value: json.RawMessage("1")}}
					},
				})
			require.ErrorIs(t, err, rpc.ErrEnvelopeScalar)
		})
	}
}
