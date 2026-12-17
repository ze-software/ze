package rpc

import (
	"bytes"
	"encoding/json"
	"fmt"
	"iter"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// scalarRows yields n rows, each its own JSON object.
func scalarRows(n int) iter.Seq[RowRecord] {
	return func(yield func(RowRecord) bool) {
		for i := range n {
			row := RawRow(fmt.Sprintf(`{"n":%d}`, i))
			if !yield(RowRecord{Item: &row}) {
				return
			}
		}
	}
}

// writtenAnswer writes the answer of rows with scalars and reads its lines back
// as a peer does: the answer, and the kind token of its last line.
func writtenAnswer(t *testing.T, rows int, completion AnswerTail) (answer *Answer, lastKind string) {
	t.Helper()
	var wire bytes.Buffer
	walked := 0
	counted := func(yield func(RowRecord) bool) {
		for row := range scalarRows(rows) {
			walked++
			if !yield(row) {
				return
			}
		}
	}
	require.NoError(t, WriteRecordAnswerFinal(&wire, 7, AnswerTail{Key: "routes"}, counted, func() AnswerTail {
		assert.Equal(t, rows, walked, "the scalars are read once the walk has ended")
		return completion
	}))

	lines := bytes.Count(wire.Bytes(), []byte{'\n'})
	reader := NewFrameReader(&wire)
	var head, terminator AnswerTail
	var records []Record
	for i := range lines {
		line, err := reader.Read()
		require.NoError(t, err)
		id, kind, payload, err := ParseLine(line)
		require.NoError(t, err)
		require.Equal(t, uint64(7), id)
		tail, err := ParseAnswerTail(kind, payload)
		require.NoError(t, err, "line %q", line)
		switch {
		case i == 0:
			head = tail
		case tail.Kind == AnswerKindTerminator:
			terminator, lastKind = tail, kind
		default:
			records = append(records, Record{Item: slices.Clone(tail.Item), Fault: slices.Clone(tail.Fault)})
		}
	}
	return NewAnswer(head, terminator, slices.Values(records)), lastKind
}

// TestRecordAnswerTrailingEnvelopeScalars writes one answer on either side of
// the buffering threshold with scalars known only at its end, reads the wire
// back, and collapses what arrived.
//
// VALIDATES: spec-show-rib-5-bgp-rib C-10, R-11, AC-5 -- the scalars stand
// beside the rows in the collapsed document, a streamed answer's terminator
// carries the same ones, and both answers are one document.
// PREVENTS: a counter reaching an operator on a short answer and vanishing from
// a long one, or a reader dropping the scalars of a stream.
func TestRecordAnswerTrailingEnvelopeScalars(t *testing.T) {
	t.Parallel()

	for _, shape := range []struct {
		rows int
		kind string
	}{{2, AnswerKindTerminator}, {AnswerBufferThreshold + 3, AnswerKindSummary}} {
		t.Run(strconv.Itoa(shape.rows), func(t *testing.T) {
			t.Parallel()
			scalars := []EnvelopeScalar{
				{Key: "routes-total", Value: json.RawMessage(strconv.Itoa(shape.rows))},
				{Key: "routes-selected", Value: json.RawMessage("null")},
			}
			answer, kind := writtenAnswer(t, shape.rows, AnswerTail{Scalars: scalars})
			assert.Equal(t, shape.kind, kind)

			document, err := CollapseAnswer(answer)
			require.NoError(t, err)
			assert.Equal(t, VerdictDone, answer.Verdict())

			var rows bytes.Buffer
			for i := range shape.rows {
				if i > 0 {
					rows.WriteByte(',')
				}
				fmt.Fprintf(&rows, `{"n":%d}`, i)
			}
			want := fmt.Sprintf(`{"routes":[%s],"routes-total":%d,"routes-selected":null}`, rows.String(), shape.rows)
			assert.Equal(t, want, string(document))
		})
	}

	t.Run("an answer that states none is unchanged", func(t *testing.T) {
		t.Parallel()
		_, kind := writtenAnswer(t, AnswerBufferThreshold+3, AnswerTail{})
		assert.Equal(t, AnswerKindTerminator, kind)
	})

	t.Run("the outcome survives beside them", func(t *testing.T) {
		t.Parallel()
		scalars := []EnvelopeScalar{{Key: "routes-total", Value: json.RawMessage("1")}}
		rows := AnswerBufferThreshold + 3
		for _, outcome := range []struct {
			tail    AnswerTail
			verdict string
		}{
			{AnswerTail{Scalars: scalars, Warning: true}, VerdictWarning},
			{AnswerTail{Scalars: scalars, Warning: true, Warnings: []string{"one", "two"}}, VerdictWarning},
			{AnswerTail{Scalars: scalars, Message: "the walk stopped"}, VerdictAborted},
		} {
			answer, kind := writtenAnswer(t, rows, outcome.tail)
			assert.Equal(t, AnswerKindSummary, kind)
			_, err := CollapseAnswer(answer)
			require.NoError(t, err)
			assert.Equal(t, outcome.verdict, answer.Verdict())
			assert.Equal(t, outcome.tail.Message, answer.Message())
			assert.ElementsMatch(t, outcome.tail.Warnings, answer.Warnings())
			assert.Equal(t, scalars, answer.EnvelopeScalars())
		}
	})
}

// TestEnvelopeScalarsRefused offers scalars no document can carry to the
// collapse, to the stream's writer and to the terminator's reader.
//
// VALIDATES: C-10 -- a scalar never overwrites the rows, the rejected rows or
// another scalar, and is never a collection.
// PREVENTS: a document that holds one key twice, which readers resolve
// differently.
func TestEnvelopeScalarsRefused(t *testing.T) {
	t.Parallel()

	one := json.RawMessage("1")
	for name, scalars := range map[string][]EnvelopeScalar{
		"the rows' key":          {{Key: "routes", Value: one}},
		"the rejected rows' key": {{Key: AnswerErrorsKey, Value: one}},
		"one key twice":          {{Key: "total", Value: one}, {Key: "total", Value: one}},
		"no key":                 {{Value: one}},
		"a key to escape":        {{Key: `a"b`, Value: one}},
		"a list":                 {{Key: "total", Value: json.RawMessage("[1]")}},
		"an object":              {{Key: "total", Value: json.RawMessage(`{"a":1}`)}},
		"no value":               {{Key: "total"}},
	} {
		final := func() AnswerTail { return AnswerTail{Scalars: scalars} }
		for _, rows := range []int{1, AnswerBufferThreshold + 1} {
			err := WriteRecordAnswerFinal(&bytes.Buffer{}, 7, AnswerTail{Key: "routes"}, scalarRows(rows), final)
			require.ErrorIs(t, err, ErrEnvelopeScalar, "%s over %d rows", name, rows)
		}
	}

	for _, payload := range []string{
		"1 0 0: 0: 2:{}",
		"1 0 0: 0: 0:",
		"1 0 0: 0: 3:[1]",
		`1 0 0: 0: 9:{"a":[1]}`,
		`1 0 0: 0: 7:{"a":1} 1:x`,
		`1 0 0: 1:x 7:{"a":1}`,
		`1 0 0: 4:null 7:{"a":1}`,
		`1 0 0: 1:  7:{"a":1}`,
		`1 0 0: 4:true 7:{"a":1}`,
		"1 0 0:",
	} {
		_, err := ParseAnswerTail(AnswerKindSummary, []byte(payload))
		require.Error(t, err, "the reader accepted %q", payload)
	}

	_, err := AppendScalarsObject(nil, "routes", nil)
	require.ErrorIs(t, err, ErrEnvelopeScalar, "AppendScalarsObject accepted an empty scalar slice")
}

// TestEnvelopeScalarsBoundsEnforced proves both the producer check and the wire
// reader enforce EnvelopeScalarsMax and EnvelopeScalarKeyLenMax.
//
// VALIDATES: C-10 -- an answer carrying at most EnvelopeScalarsMax scalars and
// keys of at most EnvelopeScalarKeyLenMax bytes is accepted, and exceeding
// either bound is refused on both encode and decode with ErrEnvelopeScalar.
// PREVENTS: an untrusted wire peer exhausting memory or quadratic duplicate-key
// scanning with thousands of scalars or megabyte keys.
func TestEnvelopeScalarsBoundsEnforced(t *testing.T) {
	t.Parallel()

	one := json.RawMessage("1")

	makeScalars := func(n int) []EnvelopeScalar {
		out := make([]EnvelopeScalar, n)
		for i := range n {
			out[i] = EnvelopeScalar{Key: fmt.Sprintf("k-%d", i), Value: one}
		}
		return out
	}

	// Exact scalar count bound is accepted on both encode and decode.
	atCount := makeScalars(EnvelopeScalarsMax)
	require.NoError(t, CheckEnvelopeScalars("routes", atCount))
	atCountLine := AppendAnswerSummary(nil, 7, 1, 0, "", "", atCount)
	_, _, atCountPayload, err := ParseLine(atCountLine)
	require.NoError(t, err)
	parsedCount, err := ParseAnswerTail(AnswerKindSummary, atCountPayload)
	require.NoError(t, err)
	assert.Len(t, parsedCount.Scalars, EnvelopeScalarsMax)

	// One scalar past the count bound is refused on encode and decode.
	overCount := makeScalars(EnvelopeScalarsMax + 1)
	require.ErrorIs(t, CheckEnvelopeScalars("routes", overCount), ErrEnvelopeScalar)
	for _, rows := range []int{1, AnswerBufferThreshold + 1} {
		err := WriteRecordAnswerFinal(&bytes.Buffer{}, 7, AnswerTail{Key: "routes"}, scalarRows(rows), func() AnswerTail {
			return AnswerTail{Scalars: overCount}
		})
		require.ErrorIs(t, err, ErrEnvelopeScalar, "too many scalars over %d rows", rows)
	}
	overCountLine := AppendAnswerSummary(nil, 7, 1, 0, "", "", overCount)
	_, _, overCountPayload, err := ParseLine(overCountLine)
	require.NoError(t, err)
	_, err = ParseAnswerTail(AnswerKindSummary, overCountPayload)
	require.ErrorIs(t, err, ErrEnvelopeScalar)

	// Exact key length bound is accepted on both encode and decode.
	atKey := []EnvelopeScalar{{Key: strings.Repeat("a", EnvelopeScalarKeyLenMax), Value: one}}
	require.NoError(t, CheckEnvelopeScalars("routes", atKey))
	atKeyLine := AppendAnswerSummary(nil, 7, 1, 0, "", "", atKey)
	_, _, atKeyPayload, err := ParseLine(atKeyLine)
	require.NoError(t, err)
	parsedKey, err := ParseAnswerTail(AnswerKindSummary, atKeyPayload)
	require.NoError(t, err)
	assert.Equal(t, atKey, parsedKey.Scalars)

	// One byte past the key length bound is refused on encode and decode.
	overKey := []EnvelopeScalar{{Key: strings.Repeat("a", EnvelopeScalarKeyLenMax+1), Value: one}}
	require.ErrorIs(t, CheckEnvelopeScalars("routes", overKey), ErrEnvelopeScalar)
	for _, rows := range []int{1, AnswerBufferThreshold + 1} {
		err := WriteRecordAnswerFinal(&bytes.Buffer{}, 7, AnswerTail{Key: "routes"}, scalarRows(rows), func() AnswerTail {
			return AnswerTail{Scalars: overKey}
		})
		require.ErrorIs(t, err, ErrEnvelopeScalar, "overlong key over %d rows", rows)
	}
	overKeyLine := AppendAnswerSummary(nil, 7, 1, 0, "", "", overKey)
	_, _, overKeyPayload, err := ParseLine(overKeyLine)
	require.NoError(t, err)
	_, err = ParseAnswerTail(AnswerKindSummary, overKeyPayload)
	require.ErrorIs(t, err, ErrEnvelopeScalar)
}

// TestAnswerSummaryLineStatesItsWidth holds the summary terminator to the rule
// every other kind keeps: the frame reader computes its width from its fields.
//
// VALIDATES: C-10, R-11 -- a summary whose message holds a raw newline is one
// frame.
// PREVENTS: a kind the writer spells and the frame reader cuts short.
func TestAnswerSummaryLineStatesItsWidth(t *testing.T) {
	t.Parallel()

	scalars := []EnvelopeScalar{{Key: "routes-total", Value: json.RawMessage("3")}}
	line := AppendAnswerSummary(nil, 7, 3, 0, "two\nlines", "", scalars)
	assert.Equal(t, "#7 sum 3 0 9:two\nlines 0: 18:{\"routes-total\":3}", string(line))
	width, state := answerLineWidth(line)
	require.Equal(t, answerLineStated, state)
	assert.Equal(t, uint64(len(line)), width)
}
