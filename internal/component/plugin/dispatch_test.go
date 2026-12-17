package plugin

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"iter"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// sampleData is a typed ResponseData payload used to check that ResponseJSON
// marshals Data exactly as the historical hub adapters did (json.Marshal).
type sampleData struct {
	DataMarker
	PeerCount int    `json:"peer-count"`
	Name      string `json:"name"`
}

// VALIDATES: AC-3 / R-3 -- the single flatten helper produces the exact client
// bytes the two old hub adapters produced for done / error / nil / nil-Data /
// typed-Data cases.
// PREVENTS: byte-drift on the text surfaces after collapsing the two adapters.
func TestResponseJSON(t *testing.T) {
	tests := []struct {
		name    string
		resp    *Response
		err     error
		want    string
		wantErr string
	}{
		{
			name: "typed data",
			resp: NewResponse(StatusDone, &sampleData{PeerCount: 3, Name: "edge"}),
			want: `{"peer-count":3,"name":"edge"}`,
		},
		{
			name: "raw json data passes through",
			resp: NewResponse(StatusDone, RawJSON(`{"a":1}`)),
			want: `{"a":1}`,
		},
		{
			// The one escape from the structured-data invariant was a Text
			// payload that ResponseJSON returned verbatim. It is gone: a
			// payload carrying newlines is marshaled like any other, so
			// "| json", "| yaml" and "| table" all have data to render.
			name: "text-carrying data is marshaled, never passed through verbatim",
			resp: NewResponse(StatusDone, Map{"lines": "line one\nline two"}),
			want: `{"lines":"line one\nline two"}`,
		},
		{
			name: "nil response yields empty",
			resp: nil,
			want: "",
		},
		{
			name: "done with nil data yields empty",
			resp: &Response{Status: StatusDone},
			want: "",
		},
		{
			name:    "error message surfaces as go error",
			resp:    newErrorResponse("boom"),
			wantErr: "boom",
		},
		{
			name:    "status error without message is unknown error",
			resp:    &Response{Status: StatusError},
			wantErr: "unknown error",
		},
		{
			name:    "dispatch error propagates",
			resp:    nil,
			err:     errors.New("server not ready"),
			wantErr: "server not ready",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ResponseJSON(tc.resp, tc.err)
			if tc.wantErr != "" {
				if err == nil || err.Error() != tc.wantErr {
					t.Fatalf("want error %q, got %v", tc.wantErr, err)
				}
				if got != "" {
					t.Fatalf("want empty output on error, got %q", got)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tc.want {
				t.Fatalf("want %q, got %q", tc.want, got)
			}
		})
	}
}

// VALIDATES: CommandDispatcher.JSON dispatches then flattens via ResponseJSON,
// threading the caller and command through to the underlying dispatcher.
// PREVENTS: text surfaces diverging from the shared flatten path.
func TestCommandDispatcherJSON(t *testing.T) {
	var gotCaller CallerIdentity
	var gotCmd string
	completed := false
	d := CommandDispatcher(func(_ context.Context, caller CallerIdentity, cmd string) (*Response, error) {
		gotCaller = caller
		gotCmd = cmd
		resp := NewResponse(StatusDone, RawJSON(`{"ok":true}`))
		resp.OnTransportComplete(func() { completed = true })
		return resp, nil
	})

	out, err := d.JSON(context.Background(), CallerIdentity{Username: "admin", Surface: "web"}, "show status")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if out.Output != `{"ok":true}` {
		t.Fatalf("want flattened data, got %q", out.Output)
	}
	if completed {
		t.Fatal("JSON conversion completed the response before its transport wrote it")
	}
	out.TransportComplete()
	if !completed {
		t.Fatal("transport completion did not release the accepted action")
	}
	if gotCmd != "show status" {
		t.Fatalf("command not threaded: %q", gotCmd)
	}
	if gotCaller.Username != "admin" || gotCaller.Surface != "web" {
		t.Fatalf("caller not threaded: %+v", gotCaller)
	}
}

// VALIDATES: JSON surfaces an error Response as a Go error with empty output.
// PREVENTS: error responses being rendered as command output on text surfaces.
func TestCommandDispatcherJSONError(t *testing.T) {
	d := CommandDispatcher(func(_ context.Context, _ CallerIdentity, _ string) (*Response, error) {
		return newErrorResponse("denied"), nil
	})
	out, err := d.JSON(context.Background(), CallerIdentity{}, "request reload")
	if err == nil || err.Error() != "denied" {
		t.Fatalf("want denied error, got %v", err)
	}
	if out.Output != "" {
		t.Fatalf("want empty output, got %q", out.Output)
	}
	out.TransportComplete()
}

// TestAnswerReportsAFailedGeneratorRatherThanItsRows checks the one thing
// Answer must NOT do differently from JSON: a response that reported a failure
// is a failure whether or not its payload is a row generator.
//
// The method: the same failed response is put through both renderings, once
// carrying a generator and once carrying a built payload, and the four results
// are compared. A generator that reached the surface would be walked and would
// answer done over rows the command never produced.
//
// VALIDATES: ai/rules/evidence.md, fail closed -- the record surface reports a
// failure rather than an answer of no rows.
// PREVENTS: a command that failed reading as a successful empty answer on the
// exec channel, where the same command reads as an error on every other one.
func TestAnswerReportsAFailedGeneratorRatherThanItsRows(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name string
		data ResponseData
	}{
		{name: "a row generator", data: Records{Key: "peers", Rows: peerRows(3)}},
		{name: "a built payload", data: Map{"peers": []string{"10.0.0.1"}}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			newDispatcher := func() CommandDispatcher {
				return func(_ context.Context, _ CallerIdentity, _ string) (*Response, error) {
					resp := newErrorResponse("denied")
					resp.Data = tt.data
					return resp, nil
				}
			}

			answered, answerErr := newDispatcher().Answer(context.Background(), CallerIdentity{}, "show bgp peer list")
			if answerErr == nil || answerErr.Error() != "denied" {
				t.Fatalf("Answer reported %v, want the response's own denied", answerErr)
			}
			if answered.Output != "" {
				t.Errorf("Answer rendered %q for a failed response, want nothing", answered.Output)
			}

			_, jsonErr := newDispatcher().JSON(context.Background(), CallerIdentity{}, "show bgp peer list")
			if jsonErr == nil || jsonErr.Error() != answerErr.Error() {
				t.Errorf("JSON reported %v and Answer reported %v: one projection, two answers", jsonErr, answerErr)
			}
		})
	}
}

// TestGeneratorAnswerReachesTheEncoder checks that a handler answering with a
// row generator reaches the answer encoder, and that the encoder writes the one
// shape every answer has. The method: a generator of one row past the buffering
// threshold is written to a buffer, and its first and last lines are compared
// with the wire grammar.
//
// VALIDATES: AC-6 -- a walk past the threshold produces one item line for each
// row and a terminator whose first positional count is N, with no count stated
// before it.
// PREVENTS: a generator payload being flattened into one line, which is the
// whole-answer materialization this protocol exists to remove.
func TestGeneratorAnswerReachesTheEncoder(t *testing.T) {
	rowCount := rpc.AnswerBufferThreshold + 1

	var answer bytes.Buffer
	if err := WriteAnswer(&answer, 7, NewResponse(StatusDone, Records{Key: "peers", Rows: peerRows(rowCount)})); err != nil {
		t.Fatalf("WriteAnswer: %v", err)
	}

	got := strings.Split(strings.TrimSuffix(answer.String(), "\n"), "\n")
	if len(got) != rowCount+2 {
		t.Fatalf("answer has %d lines, want %d: a head, %d records and a terminator", len(got), rowCount+2, rowCount)
	}

	// The record payload states its own byte count, so each line is spelled by
	// the shipped appender rather than by a second copy of the grammar here.
	recordLine := func(peer string) string {
		return string(rpc.AppendAnswerItem(nil, 7, json.RawMessage(`{"peer":"`+peer+`"}`)))
	}
	want := map[int]string{
		0:            "#7 top map 5:peers 0:",
		1:            recordLine("10.0.0.0"),
		2:            recordLine("10.0.0.1"),
		rowCount:     recordLine("10.0.0." + strconv.Itoa(rowCount-1)),
		rowCount + 1: "#7 " + string(rpc.AppendAnswerTerminator(nil, rpc.AnswerNoID, uint64(rowCount), 0, "")),
	}
	for index, line := range want {
		if got[index] != line {
			t.Errorf("answer line %d is %q, want %q", index+1, got[index], line)
		}
	}
}

// answerLine is one line of an answer as a consumer holds it: the id and kind
// rpc.ParseLine cut off, and the tail rpc.ParseAnswerTail decoded. The tests
// below read an answer with the shipped reader rather than with string
// matching, so a grammar change that breaks a consumer breaks them too.
type answerLine struct {
	id   uint64
	kind string
	tail rpc.AnswerTail
}

// readAnswer decodes every line WriteAnswer produced.
func readAnswer(t *testing.T, wire []byte) []answerLine {
	t.Helper()
	text := strings.TrimSuffix(string(wire), "\n")
	if text == "" {
		return nil
	}
	var lines []answerLine
	for raw := range strings.SplitSeq(text, "\n") {
		id, kind, payload, err := rpc.ParseLine([]byte(raw))
		if err != nil {
			t.Fatalf("ParseLine(%q): %v", raw, err)
		}
		tail, err := rpc.ParseAnswerTail(kind, payload)
		if err != nil {
			t.Fatalf("ParseAnswerTail(%q): %v", raw, err)
		}
		lines = append(lines, answerLine{id: id, kind: kind, tail: tail})
	}
	return lines
}

// assertAnswerShape checks the one shape every answer has: a head carrying the
// verdict and the type, then the records, then a terminator carrying the
// counts. It takes the record counts as arguments and branches on nothing else,
// which is the property AC-2 states: a reader of a one-record answer runs the
// same code as a reader of a thousand-record one.
//
// The counts come from the terminator rather than from the line count, because
// the type the encoder chose decides how many lines carry them: a walk within
// the buffering threshold puts every record in one document.
func assertAnswerShape(t *testing.T, lines []answerLine, wantID, wantItems, wantFaults uint64) {
	t.Helper()
	if len(lines) < 2 {
		t.Fatalf("answer has %d lines, want a head and a terminator at least", len(lines))
	}
	for i := range lines {
		if lines[i].id != wantID {
			t.Errorf("line %d carries id %d, want %d", i+1, lines[i].id, wantID)
		}
		if lines[i].kind == "" {
			t.Errorf("line %d states no kind", i+1)
		}
	}

	head := lines[0].tail
	if head.Type == "" {
		t.Error("the head states no item type, so a consumer cannot read the records that follow it")
	}
	if head.Kind != rpc.AnswerKindHead {
		t.Errorf("the answer opens with a %q line, so a reader cannot tell it from the terminator", head.Kind)
	}
	records := lines[1 : len(lines)-1]
	for i := range records {
		tail := &records[i].tail
		if len(tail.Item) == 0 && len(tail.Fault) == 0 {
			t.Errorf("record %d carries no payload at all", i+1)
		}
		if tail.Kind != rpc.AnswerKindRecord && tail.Kind != rpc.AnswerKindFault {
			t.Errorf("record %d states kind %q, which is no record kind", i+1, tail.Kind)
		}
	}

	terminator := lines[len(lines)-1].tail
	if terminator.Kind != rpc.AnswerKindTerminator {
		t.Fatalf("the last line states kind %q, so the answer reads as truncated: %+v", terminator.Kind, terminator)
	}
	if terminator.Count != wantItems {
		t.Errorf("the terminator counts %d records, want %d", terminator.Count, wantItems)
	}
	if terminator.Faults != wantFaults {
		t.Errorf("the terminator counts %d rejected rows, want %d", terminator.Faults, wantFaults)
	}
}

// peerRows is a generator of count result records. It stops when the consumer
// stops, which is what a walk over a table nobody wants whole must do.
func peerRows(count int) iter.Seq[rpc.RowRecord] {
	return func(yield func(rpc.RowRecord) bool) {
		var item rpc.RawRow
		for i := range count {
			item = rpc.RawRow(`{"peer":"10.0.0.` + strconv.Itoa(i) + `"}`)
			if !yield(rpc.RowRecord{Item: &item}) {
				return
			}
		}
	}
}

// peerColumns is the column schema columnRows produces its rows against.
var peerColumns = []string{"peer", "as", "state"}

// columnRows is a generator of count positional rows, each an array of values
// in peerColumns order. It is what a handler that declares its columns yields:
// the names live on the head, and the rows carry values alone.
func columnRows(count int) iter.Seq[rpc.RowRecord] {
	return func(yield func(rpc.RowRecord) bool) {
		var row rpc.RawRow
		for i := range count {
			row = rpc.RawRow(`["10.0.0.` + strconv.Itoa(i) + `",6500` + strconv.Itoa(i%10) + `,"established"]`)
			if !yield(rpc.RowRecord{Item: &row}) {
				return
			}
		}
	}
}

// objectRows is a generator of the same count rows columnRows produces, as the
// self-describing objects a handler that declares NO columns yields: each row
// carries the names peerColumns holds, in the same order.
//
// The two generators are the same answer in the two forms a handler can produce
// it, which is what lets a test compare them.
func objectRows(count int) iter.Seq[rpc.RowRecord] {
	return func(yield func(rpc.RowRecord) bool) {
		var row rpc.RawRow
		for i := range count {
			row = rpc.RawRow(`{"peer":"10.0.0.` + strconv.Itoa(i) + `","as":6500` + strconv.Itoa(i%10) + `,"state":"established"}`)
			if !yield(rpc.RowRecord{Item: &row}) {
				return
			}
		}
	}
}

// mixedRows is a generator of itemCount result records and faultCount rejected
// ones, interleaved rather than arriving in two blocks. The walk ends when both
// pools are empty, and each pass takes one row from one of them.
func mixedRows(itemCount, faultCount int) iter.Seq[rpc.RowRecord] {
	return func(yield func(rpc.RowRecord) bool) {
		var row rpc.RawRow
		items, faults := itemCount, faultCount
		for i := 0; items > 0 || faults > 0; i++ {
			leaf := strconv.Itoa(i)
			row = rpc.RawRow(`{"leaf":` + leaf + `}`)
			record := rpc.RowRecord{Item: &row}
			if faults > 0 && (items == 0 || i%2 == 1) {
				faults--
				row = rpc.RawRow(`{"leaf":` + leaf + `,"message":"invalid"}`)
				record = rpc.RowRecord{Fault: &row}
			} else {
				items--
			}
			if !yield(record) {
				return
			}
		}
	}
}

// TestSingleRecordUsesTheSameReaderPath checks that the record count changes
// nothing but how the records are framed. The method: the same generator answer
// is written for 0, 1, 2 and 1000 rows, and one assertion that takes the counts
// as arguments reads all four; a payload that is no generator at all is read by
// that same assertion as a one-record answer.
//
// VALIDATES: AC-2 -- a one-record answer is the shared shape carrying one
// record, and no reader branches on how many records arrive.
// PREVENTS: a short-answer special case, which is the branch that later
// disagrees with the general path about what an answer means.
func TestSingleRecordUsesTheSameReaderPath(t *testing.T) {
	for _, rowCount := range []int{0, 1, 2, 1000} {
		t.Run(fmt.Sprintf("%d rows", rowCount), func(t *testing.T) {
			var answer bytes.Buffer
			resp := NewResponse(StatusDone, Records{Key: "peers", Rows: peerRows(rowCount)})
			if err := WriteAnswer(&answer, 3, resp); err != nil {
				t.Fatalf("WriteAnswer: %v", err)
			}

			// A walk within the threshold is one document, whatever the number
			// of rows in it; a walk past the threshold is one line for each.
			wantLines := 3
			if rowCount > rpc.AnswerBufferThreshold {
				wantLines = rowCount + 2
			}
			lines := readAnswer(t, answer.Bytes())
			if len(lines) != wantLines {
				t.Fatalf("answer has %d lines, want %d for %d rows", len(lines), wantLines, rowCount)
			}
			assertAnswerShape(t, lines, 3, uint64(rowCount), 0)
		})
	}

	t.Run("a payload that is no generator", func(t *testing.T) {
		var answer bytes.Buffer
		if err := WriteAnswer(&answer, 3, NewResponse(StatusDone, Map{"version": "1.0"})); err != nil {
			t.Fatalf("WriteAnswer: %v", err)
		}
		assertAnswerShape(t, readAnswer(t, answer.Bytes()), 3, 1, 0)
	})
}

// TestFaultDoesNotEndTheWalk checks that a rejected row is recorded and the
// walk goes on. The method: a five-row generator rejects rows 2 and 4, and the
// test counts what the generator produced as well as what reached the wire.
//
// VALIDATES: AC-8 -- item and fault lines interleave, the terminator carries
// both counts, and the verdict derives to partial.
// PREVENTS: one rejected leaf ending a commit of a hundred, which collapses
// 97-of-100 into the 0-of-100 this protocol exists to tell apart.
func TestFaultDoesNotEndTheWalk(t *testing.T) {
	produced := 0
	rows := func(yield func(rpc.RowRecord) bool) {
		var row rpc.RawRow
		for i := range 5 {
			leaf := strconv.Itoa(i)
			row = rpc.RawRow(`{"leaf":` + leaf + `}`)
			record := rpc.RowRecord{Item: &row}
			if i%2 == 1 {
				row = rpc.RawRow(`{"leaf":` + leaf + `,"message":"invalid"}`)
				record = rpc.RowRecord{Fault: &row}
			}
			produced++
			if !yield(record) {
				return
			}
		}
	}

	var answer bytes.Buffer
	resp := NewResponse(StatusDone, Records{Key: "leaves", Rows: rows})
	if err := WriteAnswer(&answer, 9, resp); err != nil {
		t.Fatalf("WriteAnswer: %v", err)
	}

	if produced != 5 {
		t.Errorf("the walk produced %d of 5 rows, so a rejected row ended it", produced)
	}
	lines := readAnswer(t, answer.Bytes())
	assertAnswerShape(t, lines, 9, 3, 2)

	terminator := lines[len(lines)-1].tail
	if got := rpc.Verdict(&terminator); got != rpc.VerdictPartial {
		t.Errorf("the terminator derives verdict %q, want %q", got, rpc.VerdictPartial)
	}
}

// errTransportGone is the transport failure failingWriter reports: the
// connection the answer was being written to has died.
var errTransportGone = errors.New("connection reset by peer")

// failingWriter accepts writes until failAt, then reports a dead transport. It
// keeps what it accepted, so a test can read how far the answer got.
type failingWriter struct {
	failAt   int
	writes   int
	accepted bytes.Buffer
}

func (w *failingWriter) Write(p []byte) (int, error) {
	w.writes++
	if w.writes == w.failAt {
		return 0, errTransportGone
	}
	return w.accepted.Write(p)
}

// TestTransportErrorEndsTheWalk checks the one thing that DOES end a walk: the
// transport failing. The method: a writer that dies on its third write takes a
// hundred-row answer, and the test counts what the generator produced.
//
// The Go error slot carries transport failure alone. A rejected ROW is a
// bad line and the walk continues (TestFaultDoesNotEndTheWalk); a dead
// connection has nobody left to produce rows for, so the walk stops and no
// terminator is claimed.
//
// VALIDATES: the error return of WriteAnswer is transport-only, and it stops
// the generator.
// PREVENTS: a daemon walking a million-row table into a socket that closed.
func TestTransportErrorEndsTheWalk(t *testing.T) {
	available := rpc.AnswerBufferThreshold + 100
	produced := 0
	rows := func(yield func(rpc.RowRecord) bool) {
		var row rpc.RawRow
		for i := range available {
			produced++
			row = rpc.RawRow(`{"row":` + strconv.Itoa(i) + `}`)
			if !yield(rpc.RowRecord{Item: &row}) {
				return
			}
		}
	}

	// The walk holds rpc.AnswerBufferThreshold records and passes the threshold on
	// the next one, which is where the first line is written. Write 1 is the
	// head and write 2 is the first held record, so the transport dies while
	// the second one is being written.
	transport := &failingWriter{failAt: 3}
	err := WriteAnswer(transport, 4, NewResponse(StatusDone, Records{Key: "rows", Rows: rows}))
	if !errors.Is(err, errTransportGone) {
		t.Fatalf("WriteAnswer returned %v, want the transport error", err)
	}
	if produced != rpc.AnswerBufferThreshold+1 {
		t.Errorf("the generator produced %d of %d rows, want %d: a dead transport ends the walk",
			produced, available, rpc.AnswerBufferThreshold+1)
	}
	written := readAnswer(t, transport.accepted.Bytes())
	for i := range written {
		if written[i].tail.Kind == rpc.AnswerKindTerminator {
			t.Errorf("line %d is a terminator, so a truncated answer claims to be complete", i+1)
		}
	}
}

// reassembleAnswer rebuilds the JSON a consumer of the record path holds once
// the terminator arrives. It reads the head's type= and takes the one route
// that type names: a document arrives whole in a single item, self-describing
// objects go under the head's envelope, and positional rows are zipped with the
// head's fields on the way. It derives all of that from the WIRE rather than
// calling the producer, so an agreement between the two paths is evidence and
// not a tautology.
func reassembleAnswer(t *testing.T, wire []byte) string {
	t.Helper()
	lines := readAnswer(t, wire)
	if len(lines) < 2 {
		t.Fatalf("answer has %d lines, want a head and a terminator at least", len(lines))
	}
	head := lines[0].tail
	records := lines[1 : len(lines)-1]

	if head.Type == rpc.AnswerTypeDocument {
		switch len(records) {
		case 0:
			return ""
		case 1:
			return string(records[0].tail.Item)
		default:
			t.Fatalf("a type=%s answer carries %d item lines, want one document", rpc.AnswerTypeDocument, len(records))
		}
	}

	items := []json.RawMessage{}
	var faults []json.RawMessage
	for i := range records {
		if fault := records[i].tail.Fault; len(fault) > 0 {
			faults = append(faults, fault)
			continue
		}
		items = append(items, zipStreamedRow(t, head, records[i].tail.Item))
	}

	var (
		reassembled []byte
		err         error
	)
	key := head.Key
	switch {
	case faults == nil && key == "":
		reassembled, err = json.Marshal(items)
	case faults == nil:
		reassembled, err = json.Marshal(map[string][]json.RawMessage{key: items})
	default:
		if key == "" {
			key = rpc.AnswerDefaultKey
		}
		reassembled, err = json.Marshal(map[string][]json.RawMessage{key: items, rpc.AnswerErrorsKey: faults})
	}
	if err != nil {
		t.Fatalf("marshal the reassembled answer: %v", err)
	}
	return string(reassembled)
}

// zipStreamedRow renders one row the way a consumer of a tab answer must: the
// head's column names over the row's values, in the head's column order. A map
// row describes itself and passes through.
//
// It is written here rather than called from the encoder, because a consumer of
// the wire has only the wire: an agreement reached by calling the producer's
// own zip would prove nothing about what a consumer can rebuild.
func zipStreamedRow(t *testing.T, head rpc.AnswerTail, item json.RawMessage) json.RawMessage {
	t.Helper()
	if head.Type != rpc.AnswerTypeTable {
		return item
	}

	var values []json.RawMessage
	if err := json.Unmarshal(item, &values); err != nil {
		t.Fatalf("a type=%s row is not a positional array: %v", rpc.AnswerTypeTable, err)
	}
	if len(values) != len(head.Fields) {
		t.Fatalf("the row carries %d values and the head declares %d fields", len(values), len(head.Fields))
	}

	var object bytes.Buffer
	object.WriteByte('{')
	for i, field := range head.Fields {
		if i > 0 {
			object.WriteByte(',')
		}
		name, err := json.Marshal(field)
		if err != nil {
			t.Fatalf("marshal field %q: %v", field, err)
		}
		object.Write(name)
		object.WriteByte(':')
		object.Write(values[i])
	}
	object.WriteByte('}')
	return object.Bytes()
}

// TestStreamedAndBufferedAnswersAreIdentical is the control of the whole
// protocol. The method: one generator payload is taken through WriteAnswer and
// reassembled from its lines, and through ResponseJSON, and the two renderings
// are compared byte for byte.
//
// VALIDATES: AC-10 / R-7 -- the two paths cannot drift, because a consumer
// reads the same JSON whichever one it took.
// PREVENTS: two ledgers of one answer, where what an operator sees depends on
// which surface asked.
func TestStreamedAndBufferedAnswersAreIdentical(t *testing.T) {
	tests := []struct {
		name   string
		key    string
		fields []string
		rows   func() iter.Seq[rpc.RowRecord]
	}{
		{name: "an envelope over many rows", key: "peers", rows: func() iter.Seq[rpc.RowRecord] { return peerRows(3) }},
		{name: "an envelope over one row", key: "peers", rows: func() iter.Seq[rpc.RowRecord] { return peerRows(1) }},
		{name: "an envelope over no rows", key: "peers", rows: func() iter.Seq[rpc.RowRecord] { return peerRows(0) }},
		{name: "no envelope", key: "", rows: func() iter.Seq[rpc.RowRecord] { return peerRows(3) }},
		{name: "an envelope over items and faults", key: "leaves", rows: func() iter.Seq[rpc.RowRecord] { return mixedRows(3, 2) }},
		{name: "no envelope over items and faults", key: "", rows: func() iter.Seq[rpc.RowRecord] { return mixedRows(3, 2) }},
		{name: "an envelope over faults alone", key: "leaves", rows: func() iter.Seq[rpc.RowRecord] { return mixedRows(0, 2) }},

		// The threshold decides how the SAME answer is framed, so each shape is
		// taken once on each side of it. A pair that agrees only below the
		// threshold would leave every long answer unproven.
		{name: "an envelope over a walk within the threshold", key: "peers", rows: func() iter.Seq[rpc.RowRecord] { return peerRows(rpc.AnswerBufferThreshold) }},
		{name: "an envelope over a walk past the threshold", key: "peers", rows: func() iter.Seq[rpc.RowRecord] { return peerRows(rpc.AnswerBufferThreshold + 1) }},
		{name: "no envelope past the threshold", key: "", rows: func() iter.Seq[rpc.RowRecord] { return peerRows(rpc.AnswerBufferThreshold + 1) }},
		{name: "items and faults past the threshold", key: "leaves", rows: func() iter.Seq[rpc.RowRecord] { return mixedRows(rpc.AnswerBufferThreshold, 3) }},

		// A declared column schema changes the wire and not the answer: the
		// rows travel as positional arrays, and both paths render the objects.
		{name: "columns within the threshold", key: "peers", fields: peerColumns, rows: func() iter.Seq[rpc.RowRecord] { return columnRows(3) }},
		{name: "columns past the threshold", key: "peers", fields: peerColumns, rows: func() iter.Seq[rpc.RowRecord] { return columnRows(rpc.AnswerBufferThreshold + 1) }},
		{name: "columns with no envelope", key: "", fields: peerColumns, rows: func() iter.Seq[rpc.RowRecord] { return columnRows(rpc.AnswerBufferThreshold + 1) }},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			// One Records value walks once, so each path gets its own over the
			// same rows.
			var answer bytes.Buffer
			streamedResp := NewResponse(StatusDone, Records{Key: tc.key, Fields: tc.fields, Rows: tc.rows()})
			if err := WriteAnswer(&answer, 11, streamedResp); err != nil {
				t.Fatalf("WriteAnswer: %v", err)
			}
			streamed := reassembleAnswer(t, answer.Bytes())

			bufferedResp := NewResponse(StatusDone, Records{Key: tc.key, Fields: tc.fields, Rows: tc.rows()})
			buffered, err := ResponseJSON(bufferedResp, nil)
			if err != nil {
				t.Fatalf("ResponseJSON: %v", err)
			}

			if streamed != buffered {
				t.Errorf("the two paths disagree:\n  record path:   %s\n  buffered path: %s", streamed, buffered)
			}
		})
	}
}

// TestBufferedAnswerCarriesRejectedRowsBesideTheRows pins the buffered
// collapse. The method: three answers are rendered through ResponseJSON, and
// each rendering is compared with the exact JSON a buffered consumer receives.
//
// The rejected rows go under a sibling key, never into the item array: the
// terminator counts the two separately, so mixing them would make `| count`
// answer one number on the record path and another on this one. The sibling is
// written only when a row was rejected, so an ordinary answer keeps the shape
// every buffered surface already reads.
//
// VALIDATES: a commit that applied 97 leaves and rejected 3 renders both on a
// buffered surface, rather than the 97 being lost with the error.
// PREVENTS: web, MCP, REST, gRPC and the looking glass rendering nothing for an
// answer that partly succeeded.
func TestBufferedAnswerCarriesRejectedRowsBesideTheRows(t *testing.T) {
	tests := []struct {
		name string
		key  string
		rows iter.Seq[rpc.RowRecord]
		want string
	}{
		{
			name: "a rejected row rides beside the rows it did not join",
			key:  "leaves",
			rows: mixedRows(1, 1),
			want: `{"errors":[{"leaf":1,"message":"invalid"}],"leaves":[{"leaf":0}]}`,
		},
		{
			name: "with no envelope the rows move under the default key",
			key:  "",
			rows: mixedRows(1, 1),
			want: `{"data":[{"leaf":0}],"errors":[{"leaf":1,"message":"invalid"}]}`,
		},
		{
			name: "an answer that rejected nothing gains no key",
			key:  "leaves",
			rows: mixedRows(1, 0),
			want: `{"leaves":[{"leaf":0}]}`,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ResponseJSON(NewResponse(StatusDone, Records{Key: tc.key, Rows: tc.rows}), nil)
			if err != nil {
				t.Fatalf("ResponseJSON: %v", err)
			}
			if got != tc.want {
				t.Errorf("buffered answer is %s, want %s", got, tc.want)
			}
		})
	}
}

// TestReservedEnvelopeKeyIsRefusedOnBothPaths checks that a handler cannot name
// its envelope after the sibling the rejected rows use. The method: the same
// Records is taken through both paths.
//
// Both refuse, and they refuse whether or not a row is rejected, so a handler
// learns on its first answer rather than on the first answer that happens to
// reject a row.
//
// VALIDATES: the two collections of a buffered answer cannot land under one
// key.
// PREVENTS: an answer's rows silently replacing its rejected rows, or the
// reverse, in a map with one key.
func TestReservedEnvelopeKeyIsRefusedOnBothPaths(t *testing.T) {
	if err := WriteAnswer(&bytes.Buffer{}, 8, NewResponse(StatusDone, Records{Key: rpc.AnswerErrorsKey, Rows: peerRows(2)})); !errors.Is(err, rpc.ErrReservedEnvelopeKey) {
		t.Errorf("WriteAnswer returned %v, want %v", err, rpc.ErrReservedEnvelopeKey)
	}
	if _, err := ResponseJSON(NewResponse(StatusDone, Records{Key: rpc.AnswerErrorsKey, Rows: peerRows(2)}), nil); !errors.Is(err, rpc.ErrReservedEnvelopeKey) {
		t.Errorf("ResponseJSON returned %v, want %v", err, rpc.ErrReservedEnvelopeKey)
	}
}

// TestEmptyRecordIsRefusedOnBothPaths checks that a row carrying neither an
// item nor a fault is named rather than written. The method: the same generator
// is taken through both paths.
//
// VALIDATES: rpc.Record's contract that exactly one of Item and Fault is set.
// PREVENTS: a record line with no value, which no consumer can decode, and a
// null in the buffered array, which reads like a row the command produced.
func TestEmptyRecordIsRefusedOnBothPaths(t *testing.T) {
	empty := func(yield func(rpc.RowRecord) bool) { yield(rpc.RowRecord{}) }

	if err := WriteAnswer(&bytes.Buffer{}, 5, NewResponse(StatusDone, Records{Rows: empty})); !errors.Is(err, rpc.ErrEmptyAnswerRecord) {
		t.Errorf("WriteAnswer returned %v, want %v", err, rpc.ErrEmptyAnswerRecord)
	}
	if _, err := ResponseJSON(NewResponse(StatusDone, Records{Rows: empty}), nil); !errors.Is(err, rpc.ErrEmptyAnswerRecord) {
		t.Errorf("ResponseJSON returned %v, want %v", err, rpc.ErrEmptyAnswerRecord)
	}
}

// TestRecordsWithNoGeneratorIsAnEmptyAnswer checks that a Records naming an
// envelope and carrying no generator is an empty collection on both paths.
//
// VALIDATES: a command that produced nothing answers completely.
// PREVENTS: a panic on ranging a nil iter.Seq, which would take the daemon down
// on a handler's omission rather than answering a terminator that counts zero.
func TestRecordsWithNoGeneratorIsAnEmptyAnswer(t *testing.T) {
	var answer bytes.Buffer
	if err := WriteAnswer(&answer, 6, NewResponse(StatusDone, Records{Key: "peers"})); err != nil {
		t.Fatalf("WriteAnswer: %v", err)
	}
	assertAnswerShape(t, readAnswer(t, answer.Bytes()), 6, 0, 0)

	buffered, err := ResponseJSON(NewResponse(StatusDone, Records{Key: "peers"}), nil)
	if err != nil {
		t.Fatalf("ResponseJSON: %v", err)
	}
	if buffered != `{"peers":[]}` {
		t.Errorf("buffered answer is %s, want {\"peers\":[]}", buffered)
	}
}

// TestTheThresholdChoosesTheAnswerType is the decision the encoder exists to
// make. The method: the same generator is written one row short of the
// buffering threshold and one row past it, and each answer is read back for the
// type its head states, the number of lines it took, and the ORDER of the
// records the encoder was holding when it decided.
//
// The order is the half most easily lost: the records held while the encoder
// waits are written after the head and before the row that ended the wait, so a
// flush that dropped them, reversed them, or wrote them after the rest would
// leave an answer that is complete on the terminator and wrong in the middle.
//
// VALIDATES: a walk within the threshold is one document, and a walk past it
// streams every record it held, in walk order, ahead of the rest.
// PREVENTS: an answer whose first records are lost to the decision that framed
// them, which no count and no terminator can report.
func TestTheThresholdChoosesTheAnswerType(t *testing.T) {
	t.Run("a walk within the threshold is one document", func(t *testing.T) {
		rowCount := rpc.AnswerBufferThreshold - 1

		var answer bytes.Buffer
		if err := WriteAnswer(&answer, 2, NewResponse(StatusDone, Records{Key: "peers", Rows: peerRows(rowCount)})); err != nil {
			t.Fatalf("WriteAnswer: %v", err)
		}

		lines := readAnswer(t, answer.Bytes())
		if len(lines) != 3 {
			t.Fatalf("answer has %d lines, want 3: a head, one document and a terminator", len(lines))
		}
		head := lines[0].tail
		if head.Type != rpc.AnswerTypeDocument {
			t.Errorf("the head states type=%q, want %q", head.Type, rpc.AnswerTypeDocument)
		}
		if head.Key != "" {
			t.Errorf("the head names envelope %q, which the document already carries", head.Key)
		}

		var document map[string][]json.RawMessage
		if err := json.Unmarshal(lines[1].tail.Item, &document); err != nil {
			t.Fatalf("the item is not the answer document: %v", err)
		}
		if len(document["peers"]) != rowCount {
			t.Errorf("the document carries %d rows, want %d", len(document["peers"]), rowCount)
		}
		assertAnswerShape(t, lines, 2, uint64(rowCount), 0)
	})

	t.Run("a walk past the threshold streams every record in order", func(t *testing.T) {
		rowCount := rpc.AnswerBufferThreshold + 1

		var answer bytes.Buffer
		if err := WriteAnswer(&answer, 2, NewResponse(StatusDone, Records{Key: "peers", Rows: peerRows(rowCount)})); err != nil {
			t.Fatalf("WriteAnswer: %v", err)
		}

		lines := readAnswer(t, answer.Bytes())
		if len(lines) != rowCount+2 {
			t.Fatalf("answer has %d lines, want %d: a head, %d records and a terminator", len(lines), rowCount+2, rowCount)
		}
		head := lines[0].tail
		if head.Type != rpc.AnswerTypeMap {
			t.Errorf("the head states type=%q, want %q", head.Type, rpc.AnswerTypeMap)
		}
		if head.Key != "peers" {
			t.Errorf("the head names envelope %q, want peers: a streamed record carries none", head.Key)
		}

		records := lines[1 : len(lines)-1]
		for i := range records {
			want := `{"peer":"10.0.0.` + strconv.Itoa(i) + `"}`
			if got := string(records[i].tail.Item); got != want {
				t.Fatalf("record %d is %s, want %s: the held records did not reach the wire in walk order", i+1, got, want)
			}
		}
		assertAnswerShape(t, lines, 2, uint64(rowCount), 0)
	})

	t.Run("a declared schema streams as positional rows", func(t *testing.T) {
		rowCount := rpc.AnswerBufferThreshold + 1

		var answer bytes.Buffer
		records := Records{Key: "peers", Fields: peerColumns, Rows: columnRows(rowCount)}
		if err := WriteAnswer(&answer, 2, NewResponse(StatusDone, records)); err != nil {
			t.Fatalf("WriteAnswer: %v", err)
		}

		lines := readAnswer(t, answer.Bytes())
		head := lines[0].tail
		if head.Type != rpc.AnswerTypeTable {
			t.Errorf("the head states type=%q, want %q", head.Type, rpc.AnswerTypeTable)
		}
		if !slices.Equal(head.Fields, peerColumns) {
			t.Errorf("the head declares fields %q, want %q", head.Fields, peerColumns)
		}
		if got := string(lines[1].tail.Item); got != `["10.0.0.0",65000,"established"]` {
			t.Errorf("the first record is %s, want the positional row", got)
		}
	})

	t.Run("a declared schema within the threshold is still one document", func(t *testing.T) {
		var answer bytes.Buffer
		records := Records{Key: "peers", Fields: peerColumns, Rows: columnRows(2)}
		if err := WriteAnswer(&answer, 2, NewResponse(StatusDone, records)); err != nil {
			t.Fatalf("WriteAnswer: %v", err)
		}

		lines := readAnswer(t, answer.Bytes())
		if len(lines) != 3 {
			t.Fatalf("answer has %d lines, want 3: a head, one document and a terminator", len(lines))
		}
		if head := lines[0].tail; head.Type != rpc.AnswerTypeDocument || len(head.Fields) != 0 {
			t.Errorf("the head states type=%q with %d fields, want %q and none", head.Type, len(head.Fields), rpc.AnswerTypeDocument)
		}
		want := `{"peers":[{"peer":"10.0.0.0","as":65000,"state":"established"},{"peer":"10.0.0.1","as":65001,"state":"established"}]}`
		if got := string(lines[1].tail.Item); got != want {
			t.Errorf("the document is %s, want %s", got, want)
		}
	})
}

// TestStreamAnswerDeclaresFields is the wiring test for the column schema: what
// a handler puts in Records.Fields reaches the head of the answer its walk
// produces, and the rows then travel as values alone.
//
// The method is to answer the same peer table twice, from two handlers that
// differ in one thing. One declares its columns and yields positional rows. The
// other declares none and yields self-describing objects. Each answer is read
// back off the wire and out of the in-process sibling. The two are compared
// against each other rather than against a literal, because what an operator
// receives must not depend on which form the handler chose.
//
// VALIDATES: AC-6 -- a handler that declares a column schema past the threshold
// answers with the `tab` item type, the head carries the names in column order,
// and every record is a positional array whose arity matches.
// VALIDATES: AC-7 -- a handler that declares no schema past the threshold
// answers with the `map` item type and rows that carry their own names.
// PREVENTS: Records.Fields being a field nothing reads, which is what it was
// before this spec: the `tab` item type would stay unreachable and every
// streamed row would repeat its keys.
func TestStreamAnswerDeclaresFields(t *testing.T) {
	const rowCount = rpc.AnswerBufferThreshold + 1

	t.Run("a declared schema answers a table", func(t *testing.T) {
		records := Records{Key: "peers", Fields: peerColumns, Rows: columnRows(rowCount)}

		var wire bytes.Buffer
		if err := WriteAnswer(&wire, 9, NewResponse(StatusDone, records)); err != nil {
			t.Fatalf("WriteAnswer: %v", err)
		}
		lines := readAnswer(t, wire.Bytes())
		assertAnswerShape(t, lines, 9, rowCount, 0)

		head := lines[0].tail
		if head.Type != rpc.AnswerTypeTable {
			t.Errorf("the head states type=%q, want %q", head.Type, rpc.AnswerTypeTable)
		}
		if !slices.Equal(head.Fields, peerColumns) {
			t.Errorf("the head declares fields %q, want %q", head.Fields, peerColumns)
		}
		if head.Key != "peers" {
			t.Errorf("the head names envelope %q, want peers", head.Key)
		}
		for i, record := range lines[1 : len(lines)-1] {
			var values []json.RawMessage
			if err := json.Unmarshal(record.tail.Item, &values); err != nil {
				t.Fatalf("record %d is not a positional row: %v (%s)", i+1, err, record.tail.Item)
			}
			if len(values) != len(peerColumns) {
				t.Fatalf("record %d carries %d values and the head declares %d fields", i+1, len(values), len(peerColumns))
			}
		}

		// The in-process sibling declares the same schema, so a consumer that
		// never meets the socket reads the answer the same way.
		records.Rows = columnRows(rowCount)
		answer, err := AnswerFor(NewResponse(StatusDone, records))
		if err != nil {
			t.Fatalf("AnswerFor: %v", err)
		}
		if answer.Type != rpc.AnswerTypeTable {
			t.Errorf("the in-process answer states type=%q, want %q", answer.Type, rpc.AnswerTypeTable)
		}
		if !slices.Equal(answer.Fields, peerColumns) {
			t.Errorf("the in-process answer declares fields %q, want %q", answer.Fields, peerColumns)
		}
	})

	t.Run("no schema keeps the rows self-describing", func(t *testing.T) {
		records := Records{Key: "peers", Rows: objectRows(rowCount)}

		var wire bytes.Buffer
		if err := WriteAnswer(&wire, 9, NewResponse(StatusDone, records)); err != nil {
			t.Fatalf("WriteAnswer: %v", err)
		}
		lines := readAnswer(t, wire.Bytes())
		assertAnswerShape(t, lines, 9, rowCount, 0)

		head := lines[0].tail
		if head.Type != rpc.AnswerTypeMap {
			t.Errorf("the head states type=%q, want %q", head.Type, rpc.AnswerTypeMap)
		}
		if len(head.Fields) != 0 {
			t.Errorf("the head declares fields %q, and a handler that declared none must carry none", head.Fields)
		}
		for i, record := range lines[1 : len(lines)-1] {
			var row map[string]json.RawMessage
			if err := json.Unmarshal(record.tail.Item, &row); err != nil {
				t.Fatalf("record %d is not a self-describing row: %v (%s)", i+1, err, record.tail.Item)
			}
			for _, name := range peerColumns {
				if _, carried := row[name]; !carried {
					t.Fatalf("record %d carries no %q, so the row does not describe itself: %s", i+1, name, record.tail.Item)
				}
			}
		}
	})

	t.Run("the operator reads one payload either way", func(t *testing.T) {
		declared, err := ResponseJSON(NewResponse(StatusDone, Records{
			Key: "peers", Fields: peerColumns, Rows: columnRows(rowCount),
		}), nil)
		if err != nil {
			t.Fatalf("ResponseJSON over positional rows: %v", err)
		}
		bare, err := ResponseJSON(NewResponse(StatusDone, Records{
			Key: "peers", Rows: objectRows(rowCount),
		}), nil)
		if err != nil {
			t.Fatalf("ResponseJSON over self-describing rows: %v", err)
		}
		if declared != bare {
			t.Errorf("the declared schema answered\n%.200q\nwant the self-describing answer's\n%.200q", declared, bare)
		}
	})
}

// TestABoundedStageStopsTheWalkDuringBuffering checks that the buffering the
// encoder does to choose a type does not defeat cancellation. The method: a
// stage that stops after ten rows is put between a thousand-row generator and
// the encoder, and the test counts what the generator produced.
//
// Ten is under the threshold, so the whole exchange happens while the encoder
// is still holding records: the walk ends before the decision point is reached,
// and the answer is the document those ten rows collapse to. This is the
// encoder's half of `| first 10`, whose pipe half is TestFirstNStopsTheGenerator
// (internal/component/command/pipe_test.go).
//
// VALIDATES: AC-14 -- a consumer that stops reading stops the walk.
// PREVENTS: the encoder pulling rows a stage above it has already refused,
// which would put the daemon back to walking a table nobody reads.
func TestABoundedStageStopsTheWalkDuringBuffering(t *testing.T) {
	produced := 0
	source := func(yield func(rpc.RowRecord) bool) {
		var row rpc.RawRow
		for i := range 1000 {
			produced++
			row = rpc.RawRow(`{"peer":"10.0.0.` + strconv.Itoa(i) + `"}`)
			if !yield(rpc.RowRecord{Item: &row}) {
				return
			}
		}
	}
	firstTen := func(yield func(rpc.RowRecord) bool) {
		kept := 0
		for record := range source {
			if !yield(record) {
				return
			}
			kept++
			if kept == 10 {
				return
			}
		}
	}

	var answer bytes.Buffer
	if err := WriteAnswer(&answer, 12, NewResponse(StatusDone, Records{Key: "peers", Rows: firstTen})); err != nil {
		t.Fatalf("WriteAnswer: %v", err)
	}

	if produced != 10 {
		t.Errorf("the generator produced %d rows, want 10: the encoder pulled past the stage that stopped", produced)
	}
	lines := readAnswer(t, answer.Bytes())
	if len(lines) != 3 {
		t.Fatalf("answer has %d lines, want 3: ten rows are one document", len(lines))
	}
	if head := lines[0].tail; head.Type != rpc.AnswerTypeDocument {
		t.Errorf("the head states type=%q, want %q", head.Type, rpc.AnswerTypeDocument)
	}
	assertAnswerShape(t, lines, 12, 10, 0)
}

// TestRowArityIsRefusedOnBothPaths checks that a row and the schema it is read
// against must agree. The method: a short row and a long one are taken through
// both paths, once inside the buffering threshold and once past it, and a row
// that is no array at all follows them.
//
// Neither path repairs the row. A short row padded with a null would invent a
// value the command never produced, and a long row truncated would drop one it
// did, and a consumer reading by position cannot tell either from real data.
//
// VALIDATES: a row whose length disagrees with the head's fields is refused.
// PREVENTS: a column schema and its rows drifting apart silently, which turns
// every later column of that answer into the wrong value.
func TestRowArityIsRefusedOnBothPaths(t *testing.T) {
	oneRow := func(item string) iter.Seq[rpc.RowRecord] {
		return func(yield func(rpc.RowRecord) bool) {
			row := rpc.RawRow(item)
			yield(rpc.RowRecord{Item: &row})
		}
	}
	pastThreshold := func(item string) iter.Seq[rpc.RowRecord] {
		return func(yield func(rpc.RowRecord) bool) {
			for record := range columnRows(rpc.AnswerBufferThreshold + 1) {
				if !yield(record) {
					return
				}
			}
			row := rpc.RawRow(item)
			yield(rpc.RowRecord{Item: &row})
		}
	}

	tests := []struct {
		name string
		rows func(string) iter.Seq[rpc.RowRecord]
		item string
		want error
	}{
		{name: "a short row in the document", rows: oneRow, item: `["10.0.0.1",65001]`, want: rpc.ErrRowArity},
		{name: "a long row in the document", rows: oneRow, item: `["10.0.0.1",65001,"established","extra"]`, want: rpc.ErrRowArity},
		{name: "a row that is no array", rows: oneRow, item: `{"peer":"10.0.0.1"}`, want: rpc.ErrRowNotPositional},
		{name: "a short row in the stream", rows: pastThreshold, item: `["10.0.0.1",65001]`, want: rpc.ErrRowArity},
		{name: "a long row in the stream", rows: pastThreshold, item: `["10.0.0.1",65001,"established","extra"]`, want: rpc.ErrRowArity},
		{name: "a row that is no array in the stream", rows: pastThreshold, item: `{"peer":"10.0.0.1"}`, want: rpc.ErrRowNotPositional},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			records := Records{Key: "peers", Fields: peerColumns, Rows: tc.rows(tc.item)}
			if err := WriteAnswer(&bytes.Buffer{}, 1, NewResponse(StatusDone, records)); !errors.Is(err, tc.want) {
				t.Errorf("WriteAnswer returned %v, want %v", err, tc.want)
			}

			records.Rows = tc.rows(tc.item)
			if _, err := ResponseJSON(NewResponse(StatusDone, records), nil); !errors.Is(err, tc.want) {
				t.Errorf("ResponseJSON returned %v, want %v", err, tc.want)
			}
		})
	}
}

// oversizedItem is a result record wider than one wire message: a JSON string
// of rpc.MaxMessageSize characters, so its line is over the limit whatever the
// id costs. Sixteen megabytes is the point of the test, and no smaller record
// reaches the limit the transport enforces.
func oversizedItem() json.RawMessage {
	item := bytes.Repeat([]byte{'x'}, rpc.MaxMessageSize+2)
	item[0] = '"'
	item[len(item)-1] = '"'
	return item
}

// framedWriter is what an answer is written to in production: a writer that
// takes one framed line at a time and refuses a line wider than one wire
// message, which is the check rpc.Conn makes under the answer writer it hands
// the encoder. The newline is part of the line here, as it is there.
//
// A bytes.Buffer accepts a line of any width, so an answer written to one
// cannot show what a record too wide for the wire costs.
type framedWriter struct {
	lines bytes.Buffer
}

func (w *framedWriter) Write(line []byte) (int, error) {
	if len(line) > rpc.MaxMessageSize+1 {
		return 0, fmt.Errorf("message exceeds maximum size %d", rpc.MaxMessageSize)
	}
	return w.lines.Write(line)
}

// rejectedRow is one entry of the errors collection a buffered consumer reads,
// as answerRecordTooLargeFault writes it (pkg/plugin/rpc/answer_write.go).
type rejectedRow struct {
	Message      string `json:"message"`
	Record       uint64 `json:"record"`
	EncodedBytes int64  `json:"encoded-bytes"`
	LimitBytes   int64  `json:"limit-bytes"`
}

// answerRows is the answer a subtest of TestRecordOverMaxMessageSizeFaults
// writes: good result records with one record too wide for a line among them.
type answerRows struct {
	items     int
	oversized int
}

// rows yields the good records in order and the oversized one before the good
// record at index oversized, so the walk has records to produce after the
// rejection as well as before it.
func (a answerRows) rows() iter.Seq[rpc.RowRecord] {
	return func(yield func(rpc.RowRecord) bool) {
		var row rpc.RawRow
		for i := range a.items {
			if i == a.oversized {
				row = rpc.RawRow(oversizedItem())
				if !yield(rpc.RowRecord{Item: &row}) {
					return
				}
			}
			row = rpc.RawRow(`{"peer":"10.0.0.` + strconv.Itoa(i) + `"}`)
			if !yield(rpc.RowRecord{Item: &row}) {
				return
			}
		}
	}
}

// TestRecordOverMaxMessageSizeFaults checks that one record too wide for a line
// costs the operator that record and nothing else. The method: an answer of
// good records carries one record of rpc.MaxMessageSize+2 bytes among them, and
// the wire is read back for the good records, the terminator and the counts.
// Both answer types are driven, because a bounded answer collapses its records
// into one document and a streamed one writes each as a line.
//
// VALIDATES: AC-15 -- the wide record is refused with a fault naming it, and
// the answer continues to its terminator.
// PREVENTS: the write error the transport returns for a wide line ending the
// walk, which discards every later record and reaches no terminator. A consumer
// then reads a lost connection where one row was too wide.
func TestRecordOverMaxMessageSizeFaults(t *testing.T) {
	const id = 7

	tests := []struct {
		name  string
		items int
	}{
		{name: "a bounded answer", items: 4},
		{name: "a streamed answer", items: rpc.AnswerBufferThreshold + 2},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			answer := answerRows{items: tc.items, oversized: tc.items / 2}

			var wire framedWriter
			records := Records{Key: "peers", Rows: answer.rows()}
			if err := WriteAnswer(&wire, id, NewResponse(StatusDone, records)); err != nil {
				t.Fatalf("WriteAnswer returned %v, want the answer to reach its terminator", err)
			}

			lines := readAnswer(t, wire.lines.Bytes())
			assertAnswerShape(t, lines, id, uint64(tc.items), 1)

			terminator := lines[len(lines)-1].tail
			if verdict := rpc.Verdict(&terminator); verdict != rpc.VerdictPartial {
				t.Errorf("the answer derives to %q, want %q: a rejected row is not a lost connection", verdict, rpc.VerdictPartial)
			}

			var collapsed struct {
				Peers  []json.RawMessage `json:"peers"`
				Errors []rejectedRow     `json:"errors"`
			}
			if err := json.Unmarshal([]byte(reassembleAnswer(t, wire.lines.Bytes())), &collapsed); err != nil {
				t.Fatalf("read the reassembled answer: %v", err)
			}
			if len(collapsed.Peers) != tc.items {
				t.Errorf("the answer carries %d rows, want the %d the walk produced beside the rejected one", len(collapsed.Peers), tc.items)
			}
			if len(collapsed.Errors) != 1 {
				t.Fatalf("the answer carries %d rejected rows, want one", len(collapsed.Errors))
			}

			rejected := collapsed.Errors[0]
			if want := uint64(answer.oversized + 1); rejected.Record != want {
				t.Errorf("the rejected row names record %d, want %d", rejected.Record, want)
			}
			if rejected.EncodedBytes <= rpc.MaxMessageSize {
				t.Errorf("the rejected row states %d encoded bytes, want more than the %d limit", rejected.EncodedBytes, rpc.MaxMessageSize)
			}
			if rejected.LimitBytes != rpc.MaxMessageSize {
				t.Errorf("the rejected row states a limit of %d, want %d", rejected.LimitBytes, rpc.MaxMessageSize)
			}
			if rejected.Message == "" {
				t.Error("the rejected row states no message, so an operator reads two numbers and no reason")
			}
		})
	}
}

// answerRecordsOf ranges answer to its end and returns its records as text, the
// rejected rows marked, so the in-process answer can be compared with the wire
// row for row. It reads Verdict after the range, which is where Answer says it
// must be read.
func answerRecordsOf(answer *rpc.Answer) ([]string, string) {
	var rows []string
	for record := range answer.Records {
		if len(record.Fault) > 0 {
			rows = append(rows, "fault "+string(record.Fault))
			continue
		}
		rows = append(rows, string(record.Item))
	}
	return rows, answer.Verdict()
}

// wireRecordsOf reads the lines WriteAnswer produced and reports the same facts
// answerRecordsOf reports for the in-process answer: the head, the records
// between it and the terminator, and the verdict that terminator derives.
//
// It derives all of them from the WIRE rather than from the producer, so an
// agreement between the two paths is evidence and not a tautology.
func wireRecordsOf(t *testing.T, wire []byte) ([]string, rpc.AnswerTail, string) {
	t.Helper()
	lines := readAnswer(t, wire)
	if len(lines) < 2 {
		t.Fatalf("answer has %d lines, want a head and a terminator at least", len(lines))
	}
	terminator := lines[len(lines)-1].tail
	if terminator.Kind != rpc.AnswerKindTerminator {
		t.Fatal("the last line is not a terminator, so the answer never reached one")
	}
	var rows []string
	records := lines[1 : len(lines)-1]
	for i := range records {
		if fault := records[i].tail.Fault; len(fault) > 0 {
			rows = append(rows, "fault "+string(fault))
			continue
		}
		rows = append(rows, string(records[i].tail.Item))
	}
	return rows, lines[0].tail, rpc.Verdict(&terminator)
}

// TestAnswerForAgreesWithTheWire is the control over the two ANSWER PRODUCERS.
// The method: one response shape is built twice, from a fresh generator each
// time, and taken through WriteAnswer and through AnswerFor; the head, the
// records and the verdict are compared.
//
// The two are separate implementations of one decision. WriteAnswer hands its
// lines to rpc.WriteRecordAnswer, which holds up to rpc.AnswerBufferThreshold
// records and collapses a walk that ends inside them. AnswerFor walks the
// generator itself and makes the same choice from the same constant, because
// DirectBridge carries no line for a record. Nothing but a test holds the two
// to one answer.
//
// VALIDATES: AC-7 of spec-record-answers-1-sdk-path -- the same command served
// over the socket and over DirectBridge produces the same row sequence and the
// same terminator counts. TestDirectBridgeDispatchCommandAnswer
// (pkg/plugin/rpc/bridge_test.go) proves the two TRANSPORTS carry one answer;
// this proves the two PRODUCERS build one.
// PREVENTS: an internal plugin reading a different answer from an external one
// for the same command, which is what two producers of one grammar drift into.
func TestAnswerForAgreesWithTheWire(t *testing.T) {
	const id = 11

	tests := []struct {
		name string
		resp func() *Response
	}{
		{
			name: "a payload the handler built",
			resp: func() *Response { return NewResponse(StatusDone, Map{"peers": 2}) },
		},
		{
			name: "a response carrying no data at all",
			resp: func() *Response { return NewResponse(StatusDone, nil) },
		},
		{
			name: "a walk that ends inside the threshold",
			resp: func() *Response {
				return NewResponse(StatusDone, Records{Key: "peers", Rows: peerRows(3)})
			},
		},
		{
			name: "a walk that ends exactly at the threshold",
			resp: func() *Response {
				return NewResponse(StatusDone, Records{Key: "peers", Rows: peerRows(rpc.AnswerBufferThreshold)})
			},
		},
		{
			name: "a walk one row past the threshold",
			resp: func() *Response {
				return NewResponse(StatusDone, Records{Key: "peers", Rows: peerRows(rpc.AnswerBufferThreshold + 1)})
			},
		},
		{
			name: "a walk that declares its columns",
			resp: func() *Response {
				return NewResponse(StatusDone, Records{
					Key:    "peers",
					Fields: peerColumns,
					Rows:   columnRows(rpc.AnswerBufferThreshold + 2),
				})
			},
		},
		{
			name: "a walk with no generator",
			resp: func() *Response { return NewResponse(StatusDone, Records{Key: "peers"}) },
		},
		{
			name: "a command that failed and collapsed to one document",
			resp: func() *Response {
				resp := NewResponse(StatusError, Records{Key: "peers", Rows: peerRows(2)})
				resp.Error = "the registry is not ready"
				return resp
			},
		},
		{
			// The failure text rides the TERMINATOR, so a walk long enough to
			// stream is the only case that proves the streamed producer carries
			// it. A collapsed walk reaches the terminator by another route.
			name: "a command that failed and streamed its rows",
			resp: func() *Response {
				resp := NewResponse(StatusError, Records{Key: "peers", Rows: peerRows(rpc.AnswerBufferThreshold + 4)})
				resp.Error = "the walk stopped at row 260"
				return resp
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var wire bytes.Buffer
			if err := WriteAnswer(&wire, id, tc.resp()); err != nil {
				t.Fatalf("WriteAnswer: %v", err)
			}
			wireRows, head, wireVerdict := wireRecordsOf(t, wire.Bytes())

			answer, err := AnswerFor(tc.resp())
			if err != nil {
				t.Fatalf("AnswerFor: %v", err)
			}
			if answer.Type != head.Type {
				t.Errorf("the in-process head states type=%s and the wire states type=%s", answer.Type, head.Type)
			}
			if answer.Key != head.Key {
				t.Errorf("the in-process head names envelope %q and the wire names %q", answer.Key, head.Key)
			}
			if !slices.Equal(answer.Fields, head.Fields) {
				t.Errorf("the in-process head declares fields %v and the wire declares %v", answer.Fields, head.Fields)
			}

			rows, verdict := answerRecordsOf(answer)
			if !slices.Equal(rows, wireRows) {
				t.Errorf("the two producers carry %d records in process and %d on the wire",
					len(rows), len(wireRows))
				for i := range min(len(rows), len(wireRows)) {
					if rows[i] != wireRows[i] {
						t.Errorf("record %d is %q in process and %q on the wire", i+1, rows[i], wireRows[i])
						break
					}
				}
			}
			if verdict != wireVerdict {
				t.Errorf("the in-process answer ends %s and the wire answer ends %s", verdict, wireVerdict)
			}
			if answer.Message() != tc.resp().Error {
				t.Errorf("the in-process terminator states message %q, want the response's own %q",
					answer.Message(), tc.resp().Error)
			}
		})
	}
}

// TestFailedCommandStatesItsReasonOnTheTerminator checks that a response that
// FAILED always puts a reason on the one line an answer states its outcome on.
// The method: the three failing responses the projection can meet are each
// written to the wire and read back through the shipped parser, and the
// terminator is required to carry a message and to derive to an error verdict.
//
// The middle case is the one this exists for. responseFailure carries
// errStatusErrorNoMessage for a response whose Status is StatusError and whose
// Error is empty, which is a branch somebody wrote because the path is
// reachable. Its terminator used to carry no message at all, and rpc.Verdict
// reads an empty message with zero counts as a completed answer, so the failure
// reached a consumer as a SUCCESS.
//
// VALIDATES: AC-11 and A-5 -- the terminator carries the whole outcome, so the
// head's status states nothing a consumer still needs.
// PREVENTS: a failure with no reason reading as done once the head stops
// stating one (ai/rules/evidence.md: a zero value must never be a valid-looking
// answer).
func TestFailedCommandStatesItsReasonOnTheTerminator(t *testing.T) {
	tests := []struct {
		name string
		resp func() *Response
		want string
	}{
		{
			name: "a failure that names its reason",
			resp: func() *Response {
				resp := NewResponse(StatusError, nil)
				resp.Error = "peer 10.0.0.1 not configured"
				return resp
			},
			want: "peer 10.0.0.1 not configured",
		},
		{
			name: "a failure that names no reason",
			resp: func() *Response { return NewResponse(StatusError, nil) },
			want: rpc.AnswerFailureUnstated,
		},
		{
			name: "no response at all",
			resp: func() *Response { return nil },
			want: "no response",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var wire bytes.Buffer
			if err := WriteAnswer(&wire, 5, tc.resp()); err != nil {
				t.Fatalf("WriteAnswer: %v", err)
			}

			lines := readAnswer(t, wire.Bytes())
			if len(lines) == 0 {
				t.Fatal("the failing answer wrote no line at all")
			}
			terminator := lines[len(lines)-1].tail
			if terminator.Kind != rpc.AnswerKindTerminator {
				t.Fatalf("the answer ends with a %q line, so it reads as truncated", terminator.Kind)
			}
			if terminator.Message != tc.want {
				t.Errorf("the terminator states message %q, want %q", terminator.Message, tc.want)
			}
			if verdict := rpc.Verdict(&terminator); verdict != rpc.VerdictError {
				t.Errorf("a consumer reading the terminator alone derives %q, want %q", verdict, rpc.VerdictError)
			}
		})
	}

	t.Run("the in-process answer agrees", func(t *testing.T) {
		answer, err := AnswerFor(NewResponse(StatusError, nil))
		if err != nil {
			t.Fatalf("AnswerFor: %v", err)
		}
		for range answer.Records {
			t.Error("a failing response with no data yielded a record")
		}
		if answer.Message() != rpc.AnswerFailureUnstated {
			t.Errorf("the in-process terminator states message %q, want %q", answer.Message(), rpc.AnswerFailureUnstated)
		}
		if answer.Verdict() != rpc.VerdictError {
			t.Errorf("the in-process answer derives %q, want %q", answer.Verdict(), rpc.VerdictError)
		}
	})
}

// pooledAnswerRows is the row count the streamed measurements below walk. It is
// also the native allocation verifier's pinned benchtime, so the number measured
// here and the number that gate reports describe one
// walk.
const pooledAnswerRows = 300

// pooledAnswerRuns is how many answers one measurement averages over.
// testing.AllocsPerRun truncates that average to an integer, so a stray
// allocation from a garbage collection that emptied the pool between two runs
// does not reach the number, and a per-answer allocation does.
const pooledAnswerRuns = 200

// answerEnvelopeAllocs is what one streamed answer costs BEYOND its rows: the
// records it holds until the threshold decides the answer type, the loop
// variables a range over a generator moves to the heap, and everything else
// that is not a row. It is 17 with pooled buffers and was 19 with a line buffer
// of the answer's own, measured on 2026-08-22.
//
// It does NOT grow with the walk. The rows themselves cost nothing once a row
// appends into the encoder's buffer rather than into a slice of its own, which
// is why the streamed measurement below is held to this number rather than to
// this number plus a row count.
//
// What it pins is the buffers: an answer that allocates one of its own reads as
// two more, because the buffer is one allocation and the slice header the loop
// moves to the heap beside it is the other.
const answerEnvelopeAllocs = 17

// answerWriteErrorAllocs is what wrapping a failed write costs: the formatted
// message and the error that carries it (writeAnswerLineFrom,
// pkg/plugin/rpc/answer_write.go). An exit path that reports a dead transport
// pays it on top of the answer it had written so far.
const answerWriteErrorAllocs = 2

// builtPayloadResponse is the response a handler that built its whole payload
// before the answer opened hands back. It is the fixture every measurement over
// a document answer uses, so builtPayloadAllocs measures the marshal those
// measurements pay for.
func builtPayloadResponse() *Response {
	return NewResponse(StatusDone, sampleData{PeerCount: 3, Name: "core"})
}

// builtPayloadAllocs is what marshaling that payload costs on the toolchain
// running the test, measured rather than stated.
//
// It belongs in the ceiling of every measurement over a built payload, and it
// is DERIVED because it is not this file's cost to pin: encoding/json's price
// is the standard library's and it moves between Go releases. These ceilings
// were written against a marshal of one allocation, Go measured two on
// 2026-08-22, and two exit paths went red over an allocation that has nothing
// to do with the line buffer they exist to guard.
//
// The answer writer's own cost is what the ceilings state ON TOP of this: zero
// for the answer that reaches its terminator, and answerWriteErrorAllocs for
// the one whose transport died.
func builtPayloadAllocs(t *testing.T) int {
	t.Helper()

	resp := builtPayloadResponse()
	allocs := testing.AllocsPerRun(pooledAnswerRuns, func() {
		if _, err := json.Marshal(resp.Data); err != nil {
			t.Fatalf("marshal the built payload: %v", err)
		}
	})
	return int(allocs)
}

// pooledAnswerID is the request id every measured answer is written under. One
// id for all of them keeps the line width the same across the measurements, and
// a wider id writes a wider line.
const pooledAnswerID = 42

// answerAllocs reports the allocations one answer costs, and the error that
// answer returned.
//
// testing.AllocsPerRun writes the answer once before it measures, so every
// measured answer is written by a daemon that has answered before, which is the
// state a pooled buffer exists for. It also pins GOMAXPROCS for the duration,
// which is what makes a pooled buffer measurable at all: a sync.Pool is per-P,
// so a goroutine the scheduler moves between two Ps reads a pool that is empty
// through no fault of the writer. A test that calls this MUST NOT call
// t.Parallel.
func answerAllocs(t *testing.T, w io.Writer, resp *Response) (float64, error) {
	t.Helper()
	var writeErr error
	allocs := testing.AllocsPerRun(pooledAnswerRuns, func() {
		writeErr = WriteAnswer(w, pooledAnswerID, resp)
	})
	return allocs, writeErr
}

// assertAnswerAllocs checks one answer's allocation count against the ceiling
// its exit path was measured at, and says what it read either way.
//
// The ceilings are exact WITHOUT the race detector, which is the pass that runs
// over the whole tree on every push (stage 2 of ze-precommit-verify), and there
// a buffer the answer allocates or fails to return reads as one more. The
// changed-group pass runs with -race, whose own allocations are worth up to two
// on these answers, so answerAllocRaceOverhead gives that pass the slack rather
// than the ceiling being loosened for both.
func assertAnswerAllocs(t *testing.T, allocs float64, ceiling int) {
	t.Helper()
	t.Logf("one answer allocates %.0f, against a ceiling of %d", allocs, ceiling+answerAllocRaceOverhead)
	if allocs > float64(ceiling+answerAllocRaceOverhead) {
		t.Errorf("one answer allocates %.0f, want at most %d: the line buffer must come from the pool and go back to it",
			allocs, ceiling+answerAllocRaceOverhead)
	}
}

// answerCutTransport reports a dead transport on the failAt-th line of EVERY
// answer written to it. It resets its count when it fails, so a measurement
// that writes one answer many times cuts each of them at the same line.
//
// It keeps nothing it accepted: these tests read the allocation count rather
// than the bytes, and a buffer that grew across runs would put its own growth
// into that count.
type answerCutTransport struct {
	failAt int
	writes int
}

func (w *answerCutTransport) Write(line []byte) (int, error) {
	w.writes++
	if w.writes == w.failAt {
		w.writes = 0
		return 0, errTransportGone
	}
	return len(line), nil
}

// pooledRow, pooledPositionalRow and pooledShortRow are the rows the exit-path
// measurements yield: a self-describing one, one read against peerColumns, and
// one a value short of them. They are package-level values rather than rows
// built inside a generator, because a row built for each yield allocates and
// these measurements are about what the ANSWER costs around its rows.
var (
	pooledRow           = rpc.RawRow(`{"peer":"10.0.0.1","state":"up"}`)
	pooledPositionalRow = rpc.RawRow(`["10.0.0.1",65001,"established"]`)
	pooledShortRow      = rpc.RawRow(`["10.0.0.1",65001]`)
)

// emptyRecordRows yields rows and then one record carrying neither an item nor
// a fault, which is the refusal a producer earns after the answer has taken its
// line buffer and written lines through it.
func emptyRecordRows(before int) iter.Seq[rpc.RowRecord] {
	return func(yield func(rpc.RowRecord) bool) {
		for range before {
			if !yield(rpc.RowRecord{Item: &pooledRow}) {
				return
			}
		}
		yield(rpc.RowRecord{})
	}
}

// shortColumnRows yields positional rows against peerColumns and then one row
// carrying a value too few, which the wire writer refuses (checkRowArity). The
// short row comes after the buffering threshold, so the refusal happens while
// the answer is streaming and its line buffer is in hand.
func shortColumnRows(before int) iter.Seq[rpc.RowRecord] {
	return func(yield func(rpc.RowRecord) bool) {
		for range before {
			if !yield(rpc.RowRecord{Item: &pooledPositionalRow}) {
				return
			}
		}
		yield(rpc.RowRecord{Item: &pooledShortRow})
	}
}

// oversizedRows yields rows with one record too wide for a line among them, so
// the walk reaches the width rejection and carries on to its terminator.
func oversizedRows(before int, wide rpc.RawRow) iter.Seq[rpc.RowRecord] {
	return func(yield func(rpc.RowRecord) bool) {
		for i := range before {
			if i == before/2 && !yield(rpc.RowRecord{Item: &wide}) {
				return
			}
			if !yield(rpc.RowRecord{Item: &pooledRow}) {
				return
			}
		}
	}
}

// TestWriteAnswerUsesPooledBuffer checks that an answer takes its line buffer
// from the pool and gives it back, rather than allocating one for each answer.
// The method: one answer is written many times over, and the allocations of a
// single one are counted against a ceiling that leaves no room for a buffer of
// its own. A buffer that is taken and returned costs nothing; one that is
// allocated, or taken and lost, costs the same either way.
//
// Both producers are driven, because each takes the buffer itself: a row
// generator answers through rpc.WriteRecordAnswer and a payload the handler
// built whole answers through rpc.WriteDocumentAnswer.
//
// VALIDATES: AC-2 of spec-record-answers-3-zero-alloc -- the line buffer comes
// from the pool and goes back to it, so the answer after it allocates none.
// PREVENTS: the fresh 512-byte make each answer carried, and the leak that
// costs the same: a buffer that is never returned makes every later answer
// allocate its own.
func TestWriteAnswerUsesPooledBuffer(t *testing.T) {
	tests := []struct {
		name    string
		resp    *Response
		ceiling int
	}{
		{
			name:    "a streamed walk",
			resp:    NewResponse(StatusDone, Records{Key: "peers", Rows: benchmarkPeerRows(pooledAnswerRows)}),
			ceiling: answerEnvelopeAllocs,
		},
		{
			name:    "a payload built whole",
			resp:    builtPayloadResponse(),
			ceiling: builtPayloadAllocs(t),
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			allocs, err := answerAllocs(t, io.Discard, tc.resp)
			if err != nil {
				t.Fatalf("WriteAnswer returned %v, want the answer to reach its terminator", err)
			}
			assertAnswerAllocs(t, allocs, tc.ceiling)
		})
	}
}

// TestWriteAnswerReleasesBufferOnError checks that the line buffer goes back to
// the pool on every way OUT of an answer, not only on the way that reaches a
// terminator. The method: each exit is forced many times over, and one answer's
// allocations are counted; a buffer that is not returned makes the answer after
// it take a new one from the pool, which reads as one more.
//
// The width rejection is here as well, though it returns no error: a record too
// wide for one wire message takes a branch of its own on the way to the
// terminator, and a rejected row must not cost the pool a buffer either.
//
// VALIDATES: AC-2 and R-1 of spec-record-answers-3-zero-alloc -- every exit
// path returns the line buffer.
// PREVENTS: a pool that drains under the errors a daemon meets in production. A
// leak on an error path shows up as latency hours later, never as a failing
// answer, which is why it is measured rather than reasoned about.
func TestWriteAnswerReleasesBufferOnError(t *testing.T) {
	tests := []struct {
		name    string
		writer  io.Writer
		resp    *Response
		wantErr error
		ceiling int
	}{
		{
			name:    "the transport dies on the head",
			writer:  &answerCutTransport{failAt: 1},
			resp:    NewResponse(StatusDone, Records{Key: "peers", Rows: benchmarkPeerRows(pooledAnswerRows)}),
			wantErr: errTransportGone,
			ceiling: answerEnvelopeAllocs + answerWriteErrorAllocs,
		},
		{
			name:    "the transport dies on a record",
			writer:  &answerCutTransport{failAt: 3},
			resp:    NewResponse(StatusDone, Records{Key: "peers", Rows: benchmarkPeerRows(pooledAnswerRows)}),
			wantErr: errTransportGone,
			ceiling: answerEnvelopeAllocs + answerWriteErrorAllocs,
		},
		{
			name:    "the transport dies on the terminator of a document",
			writer:  &answerCutTransport{failAt: 3},
			resp:    builtPayloadResponse(),
			wantErr: errTransportGone,
			ceiling: builtPayloadAllocs(t) + answerWriteErrorAllocs,
		},
		{
			name:    "a row carries neither an item nor a fault",
			writer:  io.Discard,
			resp:    NewResponse(StatusDone, Records{Key: "rows", Rows: emptyRecordRows(pooledAnswerRows)}),
			wantErr: rpc.ErrEmptyAnswerRecord,
			ceiling: answerEnvelopeAllocs,
		},
		{
			name:    "a row does not fit the columns the head declares",
			writer:  io.Discard,
			resp:    NewResponse(StatusDone, Records{Key: "peers", Fields: peerColumns, Rows: shortColumnRows(pooledAnswerRows)}),
			wantErr: rpc.ErrRowArity,
			ceiling: 21,
		},
		{
			// A row of 16 MB is APPENDED before its width is known, because a
			// row states its width by writing itself and by nothing else
			// (appendAnswerRow, pkg/plugin/rpc/answer_write.go). Growing a
			// pooled buffer from 512 bytes to 16 MB costs the doublings, and
			// the answer gives that buffer back to nobody: the pool drops one
			// wider than 64 KB rather than holding it. Eight allocations on a
			// producer's own defect is the price of a row type that no producer
			// has to build twice, and the answer still reaches its terminator.
			name:    "a record is wider than one wire message",
			writer:  io.Discard,
			resp:    NewResponse(StatusDone, Records{Key: "peers", Rows: oversizedRows(pooledAnswerRows, rpc.RawRow(oversizedItem()))}),
			wantErr: nil,
			ceiling: answerEnvelopeAllocs + 8,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			allocs, err := answerAllocs(t, tc.writer, tc.resp)
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("WriteAnswer returned %v, want %v: this test is not on the exit path it names", err, tc.wantErr)
			}
			assertAnswerAllocs(t, allocs, tc.ceiling)
		})
	}
}

// TestPooledLineCarriesNoResidue checks that a pooled buffer hands the answer
// after it none of the bytes the answer before it left in it. The method: one
// answer states a long, distinctive message on its terminator, and the short
// answer written next is read back BYTE by byte for those bytes.
//
// It asserts on the bytes rather than on the line lengths, because a line whose
// stated width and whose content both grew by the same residue is
// self-consistent and still carries one operator's data to another.
//
// VALIDATES: AC-13 and R-8 of spec-record-answers-3-zero-alloc -- a short line
// written into a buffer that last held a long one carries none of it.
// PREVENTS: the memory disclosure a shared buffer makes possible. Every line is
// written from the start of the buffer, so a line is exactly as long as it was
// written; dropping that one reslice sends one answer inside the next.
func TestPooledLineCarriesNoResidue(t *testing.T) {
	const id = 42
	const marker = "RESIDUEMARKER"

	// The first answer fails, so its terminator carries the message, and that
	// terminator is the last line written into the buffer the pool then holds.
	long := NewResponse(StatusError, nil)
	long.Error = strings.Repeat(marker, 8)

	var first bytes.Buffer
	if err := WriteAnswer(&first, id, long); err != nil {
		t.Fatalf("WriteAnswer for the long answer: %v", err)
	}
	if !bytes.Contains(first.Bytes(), []byte(marker)) {
		t.Fatal("the first answer carries no marker, so the buffer it leaves behind holds nothing to leak")
	}

	var second bytes.Buffer
	if err := WriteAnswer(&second, id, NewResponse(StatusDone, sampleData{PeerCount: 1, Name: "core"})); err != nil {
		t.Fatalf("WriteAnswer for the short answer: %v", err)
	}

	if index := bytes.Index(second.Bytes(), []byte(marker)); index >= 0 {
		t.Errorf("the second answer carries the first answer's bytes at offset %d: %q", index, second.String())
	}
	lines := readAnswer(t, second.Bytes())
	assertAnswerShape(t, lines, id, 1, 0)

	var payload sampleData
	if err := json.Unmarshal([]byte(reassembleAnswer(t, second.Bytes())), &payload); err != nil {
		t.Fatalf("read the second answer back: %v", err)
	}
	if payload.Name != "core" || payload.PeerCount != 1 {
		t.Errorf("the second answer carries %+v, want the payload it was written with", payload)
	}
}

// appendSite is what one row was handed when the encoder asked it to append
// itself: how many bytes that buffer already held, and how much room it had.
type appendSite struct {
	length   int
	capacity int
}

// appendSiteRow is a row that records the buffer it is handed and then appends
// its payload into it. It is ONE value for the whole walk, refilled by nothing:
// the payload never changes, so what the sites say is where the encoder put
// each row rather than what the row decided to write.
type appendSiteRow struct {
	payload string
	sites   []appendSite
}

// AppendTo records the buffer and appends the payload to it.
func (r *appendSiteRow) AppendTo(buf []byte) []byte {
	r.sites = append(r.sites, appendSite{length: len(buf), capacity: cap(buf)})
	return append(buf, r.payload...)
}

// appendSiteRows walks one appendSiteRow count times, which is what a producer
// that hands back one Row value for every row of its walk does.
func appendSiteRows(row *appendSiteRow, count int) iter.Seq[rpc.RowRecord] {
	return func(yield func(rpc.RowRecord) bool) {
		record := rpc.RowRecord{Item: row}
		for range count {
			if !yield(record) {
				return
			}
		}
	}
}

// TestRecordRowAppendsInPlace checks that a row is appended into a buffer the
// ENCODER owns, rather than into a slice of its own that the encoder then
// copies. That is the whole of A-1, and it is the reason Row is an appender. A
// row that built its own slice puts one allocation on every row of every walk,
// and no later work takes it back off.
//
// The method: one walk crosses the buffering threshold, so it exercises both
// places a row lands. Each row records what it was handed. In the window the
// encoder holds, row N+1 must be handed the buffer already carrying rows 1..N,
// which is what "in place" means. An AppendTo(nil) for each row cannot produce
// it. Once the answer streams, every row must be handed the same offset of
// one reused line buffer.
//
// VALIDATES: A-1 and AC-1 of spec-record-answers-3-zero-alloc -- a row appends
// into the encoder's buffer without the encoder knowing the row's type.
// PREVENTS: the hop this phase removed, where the walk appended each row into a
// fresh slice and handed the encoder the bytes (Records.wire, deleted).
func TestRecordRowAppendsInPlace(t *testing.T) {
	const rows = rpc.AnswerBufferThreshold + 4

	row := &appendSiteRow{payload: `{"peer":"10.0.0.1"}`}
	resp := NewResponse(StatusDone, Records{Key: "peers", Rows: appendSiteRows(row, rows)})
	if err := WriteAnswer(io.Discard, 7, resp); err != nil {
		t.Fatalf("WriteAnswer: %v", err)
	}

	if len(row.sites) != rows {
		t.Fatalf("the walk appended %d rows, want %d", len(row.sites), rows)
	}
	for i, site := range row.sites {
		if site.capacity == 0 {
			t.Fatalf("row %d was handed a buffer of no capacity, so it was built into a slice of its own", i+1)
		}
	}

	// The held window. Each row lands behind the rows already held, so the
	// buffer it is handed grows by exactly one row every time.
	for i := 1; i <= rpc.AnswerBufferThreshold; i++ {
		want := row.sites[i-1].length + len(row.payload)
		if row.sites[i].length != want {
			t.Fatalf("held row %d was handed a buffer of %d bytes, want %d: the rows before it are not in it",
				i+1, row.sites[i].length, want)
		}
	}

	// The streamed rows. Each is written through one line buffer, so each is
	// handed the same offset: the room the record line's prefix is written into
	// once the row has stated its width.
	prefix := row.sites[rpc.AnswerBufferThreshold+1].length
	if prefix == 0 {
		t.Fatal("a streamed row was handed an empty buffer, so its line has no room for the prefix in front of it")
	}
	for i := rpc.AnswerBufferThreshold + 1; i < rows; i++ {
		if row.sites[i].length != prefix {
			t.Errorf("streamed row %d was handed a buffer of %d bytes, want %d: the line buffer is not reused",
				i+1, row.sites[i].length, prefix)
		}
	}
}

// TestWriteAnswerZeroAllocPerRow measures the allocation cost of ONE ROW, as
// the difference between two answers of different lengths. The envelope around
// the rows is the same for both, whatever it costs, so what the subtraction
// leaves is the rows and nothing else.
//
// It is the assertion form of what the alloc gate reads from
// BenchmarkRecordAnswerRows. Both are here because they fail differently: the
// gate fails a push, and this fails the package's own suite, where a session
// changing the record path meets it first.
//
// Both walks pass rpc.AnswerBufferThreshold, so both hold the same window and
// stream the rest. A walk that ended inside the window would measure the
// collapse instead, which holds every row by design.
//
// VALIDATES: AC-1 of spec-record-answers-3-zero-alloc -- the measured
// allocation count per row is zero.
// PREVENTS: a per-row allocation reappearing anywhere between the generator and
// the wire, which is invisible in a total that grows with the walk.
func TestWriteAnswerZeroAllocPerRow(t *testing.T) {
	const shortWalk = rpc.AnswerBufferThreshold + 44
	const longWalk = shortWalk + 1000

	short, err := answerAllocs(t, io.Discard,
		NewResponse(StatusDone, Records{Key: "peers", Rows: benchmarkPeerRows(shortWalk)}))
	if err != nil {
		t.Fatalf("the short walk returned %v, want the answer to reach its terminator", err)
	}
	long, err := answerAllocs(t, io.Discard,
		NewResponse(StatusDone, Records{Key: "peers", Rows: benchmarkPeerRows(longWalk)}))
	if err != nil {
		t.Fatalf("the long walk returned %v, want the answer to reach its terminator", err)
	}

	// The two answers are held to the same count, with the slack the race
	// detector's own bookkeeping earns: the full pass of ze-precommit-verify
	// runs without it and reads the difference exactly, and one allocation for
	// each row would be a thousand of them here whichever pass measured it.
	t.Logf("%d rows allocate %.0f and %d rows allocate %.0f", shortWalk, short, longWalk, long)
	if long > short+float64(answerAllocRaceOverhead) {
		t.Errorf("%d more rows cost %.0f more allocations, want none: a row must append into the encoder's buffer",
			longWalk-shortWalk, long-short)
	}
}

// buildCountingRow is a row that counts how many times it is asked to append
// itself. It is what proves a rejection costs no second build.
type buildCountingRow struct {
	payload string
	builds  int
}

// AppendTo counts the build and appends the payload.
func (r *buildCountingRow) AppendTo(buf []byte) []byte {
	r.builds++
	return append(buf, r.payload...)
}

// TestRejectedRowIsBuiltOnce checks that a row the encoder refuses is built
// ONCE, whichever refusal it earns.
//
// A row states its width by writing itself, so the encoder cannot judge one
// before it exists. What AC-9 forbids is judging it and then building it AGAIN:
// the rejection would have moved the allocation rather than removed it, and a
// 16 MB row would be copied twice on the way to being refused.
//
// Both refusals a produced row can earn are driven. A row wider than one wire
// message is rejected in place, and the walk carries on to its terminator. A
// row that disagrees with the columns the head declares ends the answer, which
// is the refusal both renderings of that answer make
// (TestRowArityIsRefusedOnBothPaths).
//
// VALIDATES: AC-9 of spec-record-answers-3-zero-alloc -- a rejected row costs
// no second build.
// PREVENTS: a width check or an arity check that measures a row by building it
// into a scratch buffer and then building it again into the line.
func TestRejectedRowIsBuiltOnce(t *testing.T) {
	const id = 3

	t.Run("a row wider than one wire message", func(t *testing.T) {
		wide := &buildCountingRow{payload: string(oversizedItem())}
		rows := func(yield func(rpc.RowRecord) bool) {
			for record := range peerRows(rpc.AnswerBufferThreshold + 1) {
				if !yield(record) {
					return
				}
			}
			yield(rpc.RowRecord{Item: wide})
		}

		var answer bytes.Buffer
		if err := WriteAnswer(&answer, id, NewResponse(StatusDone, Records{Key: "peers", Rows: rows})); err != nil {
			t.Fatalf("WriteAnswer: %v", err)
		}
		if wide.builds != 1 {
			t.Errorf("the rejected row was built %d times, want once", wide.builds)
		}
		assertAnswerShape(t, readAnswer(t, answer.Bytes()), id, rpc.AnswerBufferThreshold+1, 1)
	})

	t.Run("a row that does not fit the columns the head declares", func(t *testing.T) {
		short := &buildCountingRow{payload: `["10.0.0.1",65001]`}
		rows := func(yield func(rpc.RowRecord) bool) {
			for record := range columnRows(rpc.AnswerBufferThreshold + 1) {
				if !yield(record) {
					return
				}
			}
			yield(rpc.RowRecord{Item: short})
		}

		records := Records{Key: "peers", Fields: peerColumns, Rows: rows}
		if err := WriteAnswer(&bytes.Buffer{}, id, NewResponse(StatusDone, records)); !errors.Is(err, rpc.ErrRowArity) {
			t.Fatalf("WriteAnswer returned %v, want %v", err, rpc.ErrRowArity)
		}
		if short.builds != 1 {
			t.Errorf("the refused row was built %d times, want once", short.builds)
		}
	})
}

// VALIDATES: AC-1 of spec-record-answers-3-zero-alloc -- the allocation cost of
//
//	ONE ROW of a record answer, which the alloc gate holds to a ceiling of
//	zero (perf.AllocCeilings, internal/perf/allocgate.go).
//
// PREVENTS: the zero-allocation claim resting on a reading of the code. The
//
//	gate reads this benchmark's allocs/op, so a per-row allocation
//	reintroduced anywhere between the generator and the wire reddens
//	`./le verify deps alloc` rather than being argued about.
//
// The op is ONE ROW and not one answer. The walk yields b.N rows into a single
// answer, so allocs/op reads as allocations per row. That is what AC-1 bounds
// and what a ceiling of zero states. A per-answer op would hide the row cost
// inside a number that grows with the walk.
// The native allocation verifier pins -benchtime=300x, so b.N is 300. That is
// past rpc.AnswerBufferThreshold, so the answer STREAMS, which is the shape the
// per-row cost matters in. A shorter benchtime collapses
// the walk into one document and measures the collapse instead. The collapse
// costs more for each row, so that mistake turns the gate red, never green.
//
// io.Discard is the writer because this measures the encoder, not a socket. Its
// Write returns the length and allocates nothing, so nothing it does reaches
// the count.
func BenchmarkRecordAnswerRows(b *testing.B) {
	resp := NewResponse(StatusDone, Records{Key: "peers", Rows: benchmarkPeerRows(b.N)})

	b.ReportAllocs()
	b.ResetTimer()

	if err := WriteAnswer(io.Discard, benchmarkAnswerID, resp); err != nil {
		b.Fatalf("WriteAnswer: %v", err)
	}
}

// BenchmarkRecordAnswerRowsHarness measures what BenchmarkRecordAnswerRows's
// own scaffolding costs. It walks the same generator shape the same way, with
// one row built before the timer starts and nothing written. It is the control
// that says the number above belongs to the record path rather than to the
// benchmark, and it is expected to read zero.
//
// It is deliberately NOT registered in perf.AllocCeilings. A ceiling on it
// would gate the harness rather than the product. It is committed rather than
// run once because a control nobody can re-run is an assertion
// (`ai/rules/evidence.md`). It prints beside the measured benchmark in
// tmp/verify/alloc-gate-bench.txt, so the two numbers are read together.
func BenchmarkRecordAnswerRowsHarness(b *testing.B) {
	row := &benchmarkPeerRow{peer: 1}
	record := rpc.RowRecord{Item: row}
	var rows iter.Seq[rpc.RowRecord] = func(yield func(rpc.RowRecord) bool) {
		for range b.N {
			if !yield(record) {
				return
			}
		}
	}

	b.ReportAllocs()
	b.ResetTimer()

	walked := 0
	for range rows {
		walked++
	}

	b.StopTimer()
	if walked != b.N {
		b.Fatalf("the harness walked %d rows, want %d", walked, b.N)
	}
}

// benchmarkAnswerID is the request id the benchmarked answer is written under.
// Every line of an answer carries it, and a wider id writes a wider line, so it
// is stated rather than left at zero.
const benchmarkAnswerID = 42

// benchmarkPeerRow is one row of the benchmarked walk: a peer address and a
// state, appended into whatever buffer the encoder hands it.
//
// It states the row the cheapest way the record path allows. Nothing is built
// for the row and nothing is kept after it, so the count the gate reads is the
// cost the ENCODER cannot avoid rather than one handler's choice of payload.
type benchmarkPeerRow struct{ peer int }

// AppendTo appends the row's JSON to buf and returns the extended slice. It
// allocates nothing: every byte is written into the buffer the answer owns.
func (r *benchmarkPeerRow) AppendTo(buf []byte) []byte {
	buf = append(buf, `{"peer":"10.0.0.`...)
	buf = strconv.AppendInt(buf, int64(r.peer), 10)
	return append(buf, `","state":"up"}`...)
}

// benchmarkPeerRows yields rows the cheapest way the record path allows. ONE
// row value carries the whole walk, refilled for each row: the encoder appends
// it before the yield returns and keeps no reference to it (rpc.Row), so a walk
// of any length allocates for none of its rows.
//
// It is deliberately the FLOOR of the record path rather than a real handler. A
// handler pays its own payload on top. The one record generator in the tree
// today marshals a struct for each row (yieldCompletion,
// internal/component/plugin/server/system.go), measured at 4 allocs/row on
// 2026-08-22, and marshaling a plugin.Map measured 12. Both sit above this
// floor, so no cheaper producer can satisfy the gate.
func benchmarkPeerRows(rows int) iter.Seq[rpc.RowRecord] {
	return func(yield func(rpc.RowRecord) bool) {
		row := &benchmarkPeerRow{}
		record := rpc.RowRecord{Item: row}
		for i := range rows {
			row.peer = i % 256
			if !yield(record) {
				return
			}
		}
	}
}

// TestWriteAnswerRefusedPayloadStillAnswers proves a response whose payload
// cannot become an answer is answered as that failure, rather than left
// unanswered.
//
// VALIDATES: a payload plugin.RawJSON refuses (a JSON scalar, as a plugin's
// Go string arrives) writes a terminator whose message names the refusal and
// whose verdict is error, and WriteAnswer still returns the build error for
// the transport's log.
// PREVENTS: WriteAnswer returning before any line, so the transport sent
// nothing for the id and the caller waited until its own timeout (the
// rib-graph functional tests hung 20 s on `show bgp rib ... graph`).
func TestWriteAnswerRefusedPayloadStillAnswers(t *testing.T) {
	var wire bytes.Buffer
	err := WriteAnswer(&wire, 9, NewResponse(StatusDone, RawJSON(`"AS64501\n"`)))
	if err == nil {
		t.Fatal("WriteAnswer returned no error for a payload RawJSON refuses")
	}

	lines := readAnswer(t, wire.Bytes())
	if len(lines) == 0 {
		t.Fatal("the refused payload wrote no line, so the caller is never answered")
	}
	terminator := lines[len(lines)-1].tail
	if terminator.Kind != rpc.AnswerKindTerminator {
		t.Fatalf("the answer ends with a %q line, so it reads as truncated", terminator.Kind)
	}
	if !strings.Contains(terminator.Message, "object or an array") {
		t.Errorf("the terminator states %q, want the refusal's reason", terminator.Message)
	}
	if verdict := rpc.Verdict(&terminator); verdict != rpc.VerdictError {
		t.Errorf("the answer derives %q, want %q", verdict, rpc.VerdictError)
	}
}

// TestAnswerForRefusesInvalidStreamedScalars proves AnswerFor validates
// envelope scalars on streamed in-process answers (> AnswerBufferThreshold
// rows), matching WriteRecordAnswerFinal on the wire path.
//
// VALIDATES: C-10 -- AnswerFor refuses colliding, duplicate, and invalid
// envelope scalars on >256-row streamed answers with rpc.ErrEnvelopeScalar,
// including collisions with rpc.AnswerDefaultKey when Records.Key is empty.
// PREVENTS: an in-process streamed answer bypassing scalar validation and
// publishing colliding or invalid scalars past AnswerFor.
func TestAnswerForRefusesInvalidStreamedScalars(t *testing.T) {
	const streamedRows = rpc.AnswerBufferThreshold + 1
	one := json.RawMessage("1")

	cases := []struct {
		name    string
		key     string
		scalars []rpc.EnvelopeScalar
	}{
		{
			name:    "collides with explicit envelope key",
			key:     "routes",
			scalars: []rpc.EnvelopeScalar{{Key: "routes", Value: one}},
		},
		{
			name:    "collides with default envelope key when Key is empty",
			key:     "",
			scalars: []rpc.EnvelopeScalar{{Key: rpc.AnswerDefaultKey, Value: one}},
		},
		{
			name:    "collides with errors key",
			key:     "routes",
			scalars: []rpc.EnvelopeScalar{{Key: rpc.AnswerErrorsKey, Value: one}},
		},
		{
			name:    "duplicate scalar key",
			key:     "routes",
			scalars: []rpc.EnvelopeScalar{{Key: "routes-total", Value: one}, {Key: "routes-total", Value: one}},
		},
		{
			name:    "invalid key charset",
			key:     "routes",
			scalars: []rpc.EnvelopeScalar{{Key: "BadKey", Value: one}},
		},
		{
			name:    "collection value",
			key:     "routes",
			scalars: []rpc.EnvelopeScalar{{Key: "routes-total", Value: json.RawMessage("[1]")}},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := Records{
				Key:     tc.key,
				Rows:    benchmarkPeerRows(streamedRows),
				Scalars: func() []rpc.EnvelopeScalar { return tc.scalars },
			}
			_, err := AnswerFor(NewResponse(StatusDone, rec))
			if !errors.Is(err, rpc.ErrEnvelopeScalar) {
				t.Fatalf("AnswerFor(%s) error = %v, want errors.Is(_, rpc.ErrEnvelopeScalar)", tc.name, err)
			}
		})
	}
}
