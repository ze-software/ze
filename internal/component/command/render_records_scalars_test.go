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
	assert.Equal(t, `{"commands-selected":null,"commands-total":300}`, lines[count])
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

// countedDocument builds the collapsed document of count rows with the two
// envelope counters beside the rows.
func countedDocument(t *testing.T, count int) string {
	t.Helper()
	return strings.TrimSuffix(collapseForTest(t, recordEnvelope, count), "}") +
		`,"` + recordCounter + `":` + textbuf.StringInt(int64(count)) + `,"` + unknownCounter + `":null}`
}

// renderCountedDocument runs chain over the collapsed counted document of count
// rows through the whole-document pipe path.
func renderCountedDocument(t *testing.T, chain string, count int) string {
	t.Helper()
	_, format, problem := ProcessPipesDefaultFormatChecked(chain, "")
	require.Empty(t, problem)
	return strings.TrimRight(format(countedDocument(t, count)), "\n")
}

// splitNonEmptyLines returns the lines of body, or nil when body is empty.
func splitNonEmptyLines(body string) []string {
	if body == "" {
		return nil
	}
	return strings.Split(body, "\n")
}

// renderCountedWith renders count rows through chain with sessionFormat, opts,
// and their counters, requiring the counters to be read at most once.
func renderCountedWith(t *testing.T, chain, sessionFormat string, count int, opts RenderOptions) (string, RecordAnswer) {
	t.Helper()
	asked := 0
	opts.Scalars = func() []rpc.EnvelopeScalar {
		asked++
		return countedScalars(count)
	}
	var body strings.Builder
	answer, err := RenderRecordsWithOptions(&body, chain, sessionFormat, recordEnvelope, nil, commandRecords(count, nil), opts)
	require.NoError(t, err)
	assert.LessOrEqual(t, asked, 1, "the scalars of one answer are read once")
	return strings.TrimRight(body.String(), "\n"), answer
}

// canonicalCountedScalars returns the canonical alphabetical JSON object for
// countedScalars(count).
func canonicalCountedScalars(count int) string {
	return `{"` + unknownCounter + `":null,"` + recordCounter + `":` + textbuf.StringInt(int64(count)) + `}`
}

// TestNDJSONOneShapeAtEverySize exercises `| ndjson` on an answer with rows and
// counters at 0, 1, 256 and 257 rows across the record renderer, the
// whole-document path, and DispatchLine.ApplyAnswerStep, including protocol
// provider shorthand vs canonical lines, line transforms, folded display
// metadata, a single-list envelope, collapsed rejected rows, a two-list
// document, a scalar-only envelope, unescaped HTML characters in scalars, and
// configured sessionFormat="ndjson".
//
// VALIDATES: spec-show-rib-5-bgp-rib C-15, AC-22 -- one shape at every size
// (one canonical JSON line per row followed by one last canonical JSON line
// carrying every other envelope key; zero rows prints the counters line alone;
// byte-for-byte identical across 256 vs 257 and across all surfaces); declared
// command-owned operations (`| limit protocol proto`, views, and shorthand)
// stream past 256 and emit N+1 lines identically on every surface; line
// transforms after `| ndjson` (`| count`, `| first 1`, `| last 1`, `| match`,
// `| exclude`) never read the counters line; `| first 5 | ndjson` stays one
// document at every size; a single-list envelope prints no trailing line; a
// two-list document and a scalar-only envelope stay one line; collapsed
// `errors` print one line per rejected row; string scalars containing `<>&`
// stay unescaped at 256 and 257; and sessionFormat="ndjson" matches explicit
// `| ndjson`.
// PREVENTS: `| ndjson` changing shape at 256 rows, shorthand and canonical
// provider lines diverging or collapsing to one giant line, key order or HTML
// escaping drifting between streamed and collapsed paths, or `| ndjson | count`
// answering 1 or N+1 on a bounded answer with counters.
func TestNDJSONOneShapeAtEverySize(t *testing.T) {
	sizes := []int{0, 1, rpc.AnswerBufferThreshold, rpc.AnswerBufferThreshold + 1}

	const (
		ndjsonChain        = "system command list | ndjson"
		ndjsonCountChain   = "system command list | ndjson | count"
		ndjsonFirstChain   = "system command list | ndjson | first 1"
		ndjsonLastChain    = "system command list | ndjson | last 1"
		ndjsonExcludeChain = "system command list | ndjson | exclude cmd-0"
		firstFiveChain     = "system command list | first 5 | ndjson"
		pathRecords        = "records"
		pathDocument       = "document"
		pathDispatch       = "dispatch"
	)

	var linesAt256 []string
	for _, count := range sizes {
		label := textbuf.StringInt(int64(count)) + " rows"
		wantScalars := canonicalCountedScalars(count)

		t.Run("ndjson/"+label, func(t *testing.T) {
			recBody, answer := renderCounted(t, ndjsonChain, count)
			docBody := renderCountedDocument(t, ndjsonChain, count)

			assert.Equal(t, uint64(count), answer.Count, "counters line is not a record")
			if count > rpc.AnswerBufferThreshold {
				assert.Equal(t, rpc.AnswerTypeMap, answer.Type, "answers past the buffering window must stream")
			} else {
				assert.Equal(t, rpc.AnswerTypeDocument, answer.Type)
			}
			assert.Equal(t, docBody, recBody, "records and document paths must be byte-for-byte identical")
			for name, body := range map[string]string{pathRecords: recBody, pathDocument: docBody} {
				lines := splitNonEmptyLines(body)
				require.Len(t, lines, count+1, "%s must print one line per row plus one counters line", name)
				if count > 0 {
					assert.Equal(t, `{"help":"row 0","value":"show cmd-0"}`, lines[0], name+" first row")
					last := textbuf.StringInt(int64(count - 1))
					assert.Equal(t, `{"help":"row `+last+`","value":"show cmd-`+last+`"}`, lines[count-1], name+" last row")
				}
				assert.Equal(t, wantScalars, lines[count], name+" counters line")
			}
			if count == rpc.AnswerBufferThreshold {
				linesAt256 = splitNonEmptyLines(recBody)
			}
			if count == rpc.AnswerBufferThreshold+1 {
				linesAt257 := splitNonEmptyLines(recBody)
				assert.Equal(t, linesAt256[:rpc.AnswerBufferThreshold], linesAt257[:rpc.AnswerBufferThreshold], "row bytes must match across 256 and 257")
			}
		})

		t.Run("ndjson count/"+label, func(t *testing.T) {
			want := `{"count":` + textbuf.StringInt(int64(count)) + `,"pipe":[{"op":"count"}]}`
			recBody, answer := renderCounted(t, ndjsonCountChain, count)
			docBody := renderCountedDocument(t, ndjsonCountChain, count)

			assert.Equal(t, docBody, recBody, "records and document paths must match")
			assert.JSONEq(t, want, recBody, pathRecords)
			assert.JSONEq(t, want, docBody, pathDocument)
			assert.Equal(t, uint64(1), answer.Count)
		})

		t.Run("ndjson first 1/"+label, func(t *testing.T) {
			recBody, _ := renderCounted(t, ndjsonFirstChain, count)
			docBody := renderCountedDocument(t, ndjsonFirstChain, count)

			assert.Equal(t, docBody, recBody, "records and document paths must match")
			if count == 0 {
				assert.Empty(t, recBody, "records: zero rows must not return the counters line")
				assert.Empty(t, docBody, "document: zero rows must not return the counters line")
				return
			}
			const want = `{"help":"row 0","pipe":[{"op":"first","arg":"1"}],"value":"show cmd-0"}`
			assert.Equal(t, want, recBody, pathRecords)
			assert.Equal(t, want, docBody, pathDocument)
		})

		t.Run("ndjson last 1/"+label, func(t *testing.T) {
			recBody, _ := renderCounted(t, ndjsonLastChain, count)
			docBody := renderCountedDocument(t, ndjsonLastChain, count)

			assert.Equal(t, docBody, recBody, "records and document paths must match")
			if count == 0 {
				assert.Empty(t, recBody, "records: zero rows must not return the counters line")
				assert.Empty(t, docBody, "document: zero rows must not return the counters line")
				return
			}
			last := textbuf.StringInt(int64(count - 1))
			want := `{"help":"row ` + last + `","pipe":[{"op":"last","arg":"1"}],"value":"show cmd-` + last + `"}`
			assert.Equal(t, want, recBody, pathRecords)
			assert.Equal(t, want, docBody, pathDocument)
		})

		t.Run("ndjson exclude/"+label, func(t *testing.T) {
			recBody, _ := renderCounted(t, ndjsonExcludeChain, count)
			docBody := renderCountedDocument(t, ndjsonExcludeChain, count)

			assert.Equal(t, docBody, recBody, "records and document paths must match")
			wantRows := max(0, count-1)
			assert.Len(t, splitNonEmptyLines(recBody), wantRows, pathRecords)
			assert.Len(t, splitNonEmptyLines(docBody), wantRows, pathDocument)
			assert.NotContains(t, recBody, "cmd-0")
			assert.NotContains(t, recBody, recordCounter)
		})

		t.Run("ndjson match omits counters/"+label, func(t *testing.T) {
			matchCounterChain := ndjsonChain + " | match " + recordCounter
			recBody, _ := renderCounted(t, matchCounterChain, count)
			docBody := renderCountedDocument(t, matchCounterChain, count)
			assert.Empty(t, recBody, "records: line match must not see the counters line")
			assert.Empty(t, docBody, "document: line match must not see the counters line")

			matchRowsChain := ndjsonChain + " | match cmd"
			recRows, _ := renderCounted(t, matchRowsChain, count)
			docRows := renderCountedDocument(t, matchRowsChain, count)
			assert.Equal(t, docRows, recRows, "records and document paths must match")
			assert.Len(t, splitNonEmptyLines(recRows), count, pathRecords)
			assert.Len(t, splitNonEmptyLines(docRows), count, pathDocument)
			assert.NotContains(t, recRows, recordCounter)
			assert.NotContains(t, docRows, recordCounter)
		})

		t.Run("first 5 ndjson stays one document/"+label, func(t *testing.T) {
			recBody, _ := renderCounted(t, firstFiveChain, count)
			docBody := renderCountedDocument(t, firstFiveChain, count)

			assert.Equal(t, docBody, recBody, "records and document paths must match")
			wantRows := min(count, 5)
			for name, body := range map[string]string{pathRecords: recBody, pathDocument: docBody} {
				lines := splitNonEmptyLines(body)
				require.Len(t, lines, 1, "%s must stay one JSON document when display metadata is folded", name)
				var doc struct {
					Commands []json.RawMessage `json:"commands"`
					Total    *int              `json:"commands-total"`
					Pipe     []struct {
						Op  string `json:"op"`
						Arg string `json:"arg"`
					} `json:"pipe"`
				}
				require.NoError(t, json.Unmarshal([]byte(lines[0]), &doc), name)
				assert.Len(t, doc.Commands, wantRows, name)
				require.NotNil(t, doc.Total, name)
				assert.Equal(t, count, *doc.Total, name)
				require.Len(t, doc.Pipe, 1, name)
				assert.Equal(t, "first", doc.Pipe[0].Op, name)
				assert.Equal(t, "5", doc.Pipe[0].Arg, name)
			}
		})

		t.Run("single-list envelope/"+label, func(t *testing.T) {
			recBody, _, _ := renderRecordsForTest(t, ndjsonChain, count)
			docBody := renderedDocument(t, ndjsonChain, recordEnvelope, count)

			assert.Equal(t, docBody, recBody, "records and document paths must match")
			assert.Len(t, splitNonEmptyLines(recBody), count, pathRecords)
			assert.Len(t, splitNonEmptyLines(docBody), count, pathDocument)
		})

		t.Run("sessionFormat ndjson/"+label, func(t *testing.T) {
			const bareCmd = "system command list"
			recBody, answer := renderCountedWith(t, bareCmd, "ndjson", count, RenderOptions{})
			_, format, problem := ProcessPipesDefaultFormatChecked(bareCmd, "ndjson")
			require.Empty(t, problem)
			docBody := strings.TrimRight(format(countedDocument(t, count)), "\n")

			assert.Equal(t, uint64(count), answer.Count)
			if count > rpc.AnswerBufferThreshold {
				assert.Equal(t, rpc.AnswerTypeMap, answer.Type, "sessionFormat=ndjson must stream past 256")
			} else {
				assert.Equal(t, rpc.AnswerTypeDocument, answer.Type)
			}
			assert.Equal(t, docBody, recBody, "sessionFormat=ndjson must match byte-for-byte")
			lines := splitNonEmptyLines(recBody)
			require.Len(t, lines, count+1)
			assert.Equal(t, wantScalars, lines[count])
		})
	}

	t.Run("protocol provider shorthand and canonical", func(t *testing.T) {
		const (
			providerCmd = "show ndjson-test"
			protoName   = "proto"
			kindName    = "test-ndjson-protocol"
		)
		t.Cleanup(EmptyProtocolProvidersForTest())
		t.Cleanup(EmptyPipeFiltersForTest())
		t.Cleanup(defaultSelectorRegistry.emptyForTest())
		registerValueKindForTest(t, testKind(kindName, protoName, func(v string) bool { return v == protoName }))
		RegisterPipeFilters([]string{providerCmd},
			PipeFilter{
				Name:     pipeNameLimit,
				Argument: ArgText,
				Keys:     []string{"protocol"},
				KeyKinds: map[string]string{"protocol": kindName},
			},
			PipeFilter{Name: "best", Argument: ArgNone},
		)
		RegisterProviderCommand(providerCmd)
		RegisterDefaultSelector([]string{providerCmd}, SelectByKey("protocol"))
		RegisterProtocolProvider(ProtocolProvider{
			Command:       providerCmd,
			Protocol:      protoName,
			HiddenCommand: "request ndjson-test proto",
		})
		resolve := func(words []string) (CommandResolution, error) {
			if len(words) >= 2 && words[0] == "show" && words[1] == "ndjson-test" {
				return CommandResolution{Path: providerCmd, Consumed: 2, Known: true}, nil
			}
			return CommandResolution{}, nil
		}

		const (
			shorthandNDJSON     = "show ndjson-test proto | ndjson"
			canonicalNDJSON     = "show ndjson-test | limit protocol proto | ndjson"
			shorthandBestNDJSON = "show ndjson-test proto | best | ndjson"
			shorthandBare       = "show ndjson-test proto"
			shorthandFirstFive  = "show ndjson-test proto | first 5 | ndjson"
			canonicalFirstFive  = "show ndjson-test | limit protocol proto | first 5 | ndjson"
			shorthandJSON       = "show ndjson-test proto | json"
		)

		var protoLinesAt256 []string
		for _, count := range sizes {
			label := textbuf.StringInt(int64(count)) + " rows"
			wantScalars := canonicalCountedScalars(count)
			doc := countedDocument(t, count)

			t.Run("shorthand vs canonical/"+label, func(t *testing.T) {
				var canonicalRec string
				for _, chain := range []string{shorthandNDJSON, canonicalNDJSON, shorthandBestNDJSON} {
					recBody, answer := renderCountedWith(t, chain, "", count, RenderOptions{Resolve: resolve})
					_, format, problem := ProcessPipesDefaultFormatCheckedWithOptions(chain, "", RenderOptions{Resolve: resolve})
					require.Empty(t, problem, chain)
					docBody := strings.TrimRight(format(doc), "\n")

					dispatchLine, err := ReadDispatchLineWith(chain, resolve)
					require.NoError(t, err, chain)
					require.NoError(t, dispatchLine.ResidualRefusal(), chain)
					dispBody, isText, failure := dispatchLine.ApplyAnswerStep(doc)
					require.Empty(t, failure, chain)
					assert.True(t, isText, chain)
					dispBody = strings.TrimRight(dispBody, "\n")

					countedBody, countedAnswer, err := RenderCountedDocumentWithOptions(chain, "", doc, uint64(count), 0, RenderOptions{Resolve: resolve})
					require.NoError(t, err, chain)
					countedBody = strings.TrimRight(countedBody, "\n")

					assert.Equal(t, uint64(count), answer.Count, chain)
					assert.Equal(t, uint64(count), countedAnswer.Count, chain)
					if count > rpc.AnswerBufferThreshold {
						assert.Equal(t, rpc.AnswerTypeMap, answer.Type, "%s must stream past 256", chain)
					} else {
						assert.Equal(t, rpc.AnswerTypeDocument, answer.Type, chain)
					}
					assert.Equal(t, docBody, recBody, "%s: %s vs %s", chain, pathRecords, pathDocument)
					assert.Equal(t, dispBody, recBody, "%s: %s vs %s", chain, pathRecords, pathDispatch)
					assert.Equal(t, countedBody, recBody, "%s: %s vs counted-document", chain, pathRecords)

					lines := splitNonEmptyLines(recBody)
					require.Len(t, lines, count+1, chain)
					assert.Equal(t, wantScalars, lines[count], chain)
					if chain == canonicalNDJSON {
						canonicalRec = recBody
					}
					if chain == shorthandNDJSON {
						if count == rpc.AnswerBufferThreshold {
							protoLinesAt256 = lines
						}
						if count == rpc.AnswerBufferThreshold+1 {
							assert.Equal(t, protoLinesAt256[:rpc.AnswerBufferThreshold], lines[:rpc.AnswerBufferThreshold], "provider row bytes must match across 256 and 257")
						}
					}
				}
				shorthandRec, _ := renderCountedWith(t, shorthandNDJSON, "", count, RenderOptions{Resolve: resolve})
				assert.Equal(t, canonicalRec, shorthandRec, "shorthand and canonical must be byte-for-byte identical")
			})

			t.Run("provider sessionFormat ndjson/"+label, func(t *testing.T) {
				recBody, answer := renderCountedWith(t, shorthandBare, "ndjson", count, RenderOptions{Resolve: resolve})
				_, format, problem := ProcessPipesDefaultFormatCheckedWithOptions(shorthandBare, "ndjson", RenderOptions{Resolve: resolve})
				require.Empty(t, problem)
				docBody := strings.TrimRight(format(doc), "\n")

				assert.Equal(t, uint64(count), answer.Count)
				if count > rpc.AnswerBufferThreshold {
					assert.Equal(t, rpc.AnswerTypeMap, answer.Type, "provider sessionFormat=ndjson must stream past 256")
				} else {
					assert.Equal(t, rpc.AnswerTypeDocument, answer.Type)
				}
				assert.Equal(t, docBody, recBody)
				lines := splitNonEmptyLines(recBody)
				require.Len(t, lines, count+1)
				assert.Equal(t, wantScalars, lines[count])
			})

			t.Run("provider first 5 ndjson stays one document/"+label, func(t *testing.T) {
				wantRows := min(count, 5)
				for _, chain := range []string{shorthandFirstFive, canonicalFirstFive} {
					recBody, _ := renderCountedWith(t, chain, "", count, RenderOptions{Resolve: resolve})
					_, format, problem := ProcessPipesDefaultFormatCheckedWithOptions(chain, "", RenderOptions{Resolve: resolve})
					require.Empty(t, problem, chain)
					docBody := strings.TrimRight(format(doc), "\n")

					dispatchLine, err := ReadDispatchLineWith(chain, resolve)
					require.NoError(t, err, chain)
					require.NoError(t, dispatchLine.ResidualRefusal(), chain)
					dispBody, isText, failure := dispatchLine.ApplyAnswerStep(doc)
					require.Empty(t, failure, chain)
					assert.True(t, isText, chain)
					dispBody = strings.TrimRight(dispBody, "\n")

					assert.Equal(t, docBody, recBody, chain)
					assert.Equal(t, dispBody, recBody, chain)

					lines := splitNonEmptyLines(recBody)
					require.Len(t, lines, 1, "%s must stay one document", chain)
					var parsed struct {
						Commands []json.RawMessage `json:"commands"`
						Pipe     []pipeChainStep   `json:"pipe"`
					}
					require.NoError(t, json.Unmarshal([]byte(lines[0]), &parsed), chain)
					assert.Len(t, parsed.Commands, wantRows, chain)
					assert.Equal(t, []pipeChainStep{
						{Op: "limit", Arg: "protocol proto"},
						{Op: "first", Arg: "5"},
					}, parsed.Pipe, chain)
				}
			})
		}

		t.Run("provider json still carries pipe metadata", func(t *testing.T) {
			doc := countedDocument(t, 2)
			_, format, problem := ProcessPipesDefaultFormatCheckedWithOptions(shorthandJSON, "", RenderOptions{Resolve: resolve})
			require.Empty(t, problem)
			var parsed struct {
				Pipe []pipeChainStep `json:"pipe"`
			}
			require.NoError(t, json.Unmarshal([]byte(format(doc)), &parsed))
			assert.Equal(t, []pipeChainStep{{Op: "limit", Arg: "protocol proto"}}, parsed.Pipe)
		})
	})

	t.Run("scalar-only envelope stays one line", func(t *testing.T) {
		const payload = `{"version":"1.0"}`
		_, format, problem := ProcessPipesDefaultFormatChecked(ndjsonChain, "")
		require.Empty(t, problem)
		lines := splitNonEmptyLines(strings.TrimRight(format(payload), "\n"))
		require.Len(t, lines, 1)
		assert.Equal(t, payload, lines[0])
	})

	t.Run("string scalar containing html characters stays unescaped at 256 and 257", func(t *testing.T) {
		const rawNote = `a < b & c > d`
		for _, count := range []int{rpc.AnswerBufferThreshold, rpc.AnswerBufferThreshold + 1} {
			var body strings.Builder
			answer, err := RenderRecordsWithOptions(&body, ndjsonChain, "", recordEnvelope, nil, commandRecords(count, nil), RenderOptions{
				Scalars: func() []rpc.EnvelopeScalar {
					return []rpc.EnvelopeScalar{
						{Key: "z-count", Value: json.RawMessage(textbuf.StringInt(int64(count)))},
						{Key: "a-note", Value: json.RawMessage(`"` + rawNote + `"`)},
					}
				},
			})
			require.NoError(t, err)
			if count > rpc.AnswerBufferThreshold {
				assert.Equal(t, rpc.AnswerTypeMap, answer.Type)
			}
			doc := strings.TrimSuffix(collapseForTest(t, recordEnvelope, count), "}") +
				`,"z-count":` + textbuf.StringInt(int64(count)) + `,"a-note":"` + rawNote + `"}`
			_, format, problem := ProcessPipesDefaultFormatChecked(ndjsonChain, "")
			require.Empty(t, problem)
			docBody := strings.TrimRight(format(doc), "\n")
			recBody := strings.TrimRight(body.String(), "\n")

			assert.Equal(t, docBody, recBody, "html chars in scalars must match byte-for-byte at %d rows", count)
			lines := splitNonEmptyLines(recBody)
			require.Len(t, lines, count+1)
			want := `{"a-note":"` + rawNote + `","z-count":` + textbuf.StringInt(int64(count)) + `}`
			assert.Equal(t, want, lines[count])
		}
	})

	t.Run("two-list document stays one line", func(t *testing.T) {
		const payload = `{"roas":[{"prefix":"10.0.0.0/24"}],"aspas":[{"customer-as":65001}],"total":2}`
		_, format, problem := ProcessPipesDefaultFormatChecked(ndjsonChain, "")
		require.Empty(t, problem)
		lines := splitNonEmptyLines(strings.TrimRight(format(payload), "\n"))
		require.Len(t, lines, 1)
		assert.JSONEq(t, payload, lines[0])
	})

	t.Run("document-pipeline sort ndjson keeps exact row count excluding trailing scalars", func(t *testing.T) {
		const sortNDJSON = "system command list | sort value desc | ndjson"
		for _, count := range []int{0, 1, rpc.AnswerBufferThreshold + 1} {
			recBody, answer := renderCounted(t, sortNDJSON, count)
			assert.Equal(t, uint64(count), answer.Count, "trailing scalars line must not inflate count at %d rows", count)
			lines := splitNonEmptyLines(recBody)
			require.Len(t, lines, count+1, "expected %d row lines plus 1 trailing scalars line", count)
			wantScalars := `{"` + unknownCounter + `":null,"` + recordCounter + `":` + textbuf.StringInt(int64(count)) + `}`
			assert.Equal(t, wantScalars, lines[count])
		}
	})

	t.Run("collapsed errors print one line per rejected row", func(t *testing.T) {
		const withScalars = `{"commands":[{"value":"a"},{"value":"b"}],"errors":[{"message":"bad row"}],"commands-total":2}`
		_, formatNDJSON, problem := ProcessPipesDefaultFormatChecked(ndjsonChain, "")
		require.Empty(t, problem)
		lines := splitNonEmptyLines(strings.TrimRight(formatNDJSON(withScalars), "\n"))
		require.Len(t, lines, 4)
		assert.JSONEq(t, `{"value":"a"}`, lines[0])
		assert.JSONEq(t, `{"value":"b"}`, lines[1])
		assert.JSONEq(t, `{"message":"bad row"}`, lines[2])
		assert.JSONEq(t, `{"commands-total":2}`, lines[3])

		_, formatCount, problem := ProcessPipesDefaultFormatChecked(ndjsonCountChain, "")
		require.Empty(t, problem)
		assert.JSONEq(t, `{"count":3,"pipe":[{"op":"count"}]}`, strings.TrimSpace(formatCount(withScalars)))

		const withoutScalars = `{"commands":[{"value":"a"}],"errors":[{"message":"bad row"}]}`
		noScalarLines := splitNonEmptyLines(strings.TrimRight(formatNDJSON(withoutScalars), "\n"))
		require.Len(t, noScalarLines, 2)
		assert.JSONEq(t, `{"value":"a"}`, noScalarLines[0])
		assert.JSONEq(t, `{"message":"bad row"}`, noScalarLines[1])
	})
}
