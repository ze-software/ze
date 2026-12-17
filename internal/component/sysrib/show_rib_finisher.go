// Design: docs/architecture/rib/unified-locrib.md -- the show rib answers: the counters of a provider's answer
// Related: register.go -- init, which registers the finisher beside the command it opens to providers
// Related: ../../core/rib/ribrows/counter.go -- the counting rule the finisher feeds

package sysrib

import (
	"bytes"
	"encoding/json"
	"slices"
	"strconv"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/core/rib/ribrows"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// showRIBFinisher completes the answer of every protocol provider of show rib
// (command.ProviderAnswerFinisher): the routes envelope's counters, taken over
// the rows the provider answered, where the provider did not write them. It
// names no protocol. It holds no state, so it is safe for concurrent use.
type showRIBFinisher struct{}

// FinishDocument adds the counters a whole answer lacks. An answer that
// already carries them, as every answer built by ribrows does, is left as it
// came without its rows being read, and so is an answer that is not the routes
// envelope.
func (showRIBFinisher) FinishDocument(document json.RawMessage) (json.RawMessage, bool) {
	var envelope map[string]json.RawMessage
	if err := json.Unmarshal(document, &envelope); err != nil {
		// Not an object, so not the routes envelope: its own reader judges it.
		return nil, false
	}
	routes, held := envelope[ribrows.EnvelopeRoutes]
	if !held {
		return nil, false
	}
	var stated []rpc.EnvelopeScalar
	for _, key := range showRIBCounterKeys() {
		if value, written := envelope[key]; written {
			stated = append(stated, rpc.EnvelopeScalar{Key: key, Value: value})
		}
	}
	if len(stated) == len(showRIBCounterKeys()) {
		return nil, false
	}
	var rows []json.RawMessage
	if err := json.Unmarshal(routes, &rows); err != nil {
		// A routes key that holds no list is another answer's own key.
		return nil, false
	}
	var counted showRIBRows
	for i := range rows {
		counted.Row(rows[i])
	}
	// The document is a JSON object holding at least its routes, so the
	// counters go before its closing brace, each behind a comma.
	trimmed := bytes.TrimSpace(document)
	finished := slices.Clone(trimmed[:len(trimmed)-1])
	for _, scalar := range counted.Scalars(stated)[len(stated):] {
		finished = append(append(append(finished, ',', '"'), scalar.Key...), '"', ':')
		finished = append(finished, scalar.Value...)
	}
	return append(finished, '}'), true
}

// FinishRows counts the rows of a streamed answer that go under the envelope's
// rows key. Rows under any other key are an answer-replacing view's.
func (showRIBFinisher) FinishRows(key string, fields []string) (command.ProviderRowsFinisher, bool) {
	if key != ribrows.EnvelopeRoutes {
		return nil, false
	}
	return &showRIBRows{fields: fields}, true
}

// showRIBCounterKeys is the counters of the routes envelope, in its order.
func showRIBCounterKeys() []string {
	return []string{ribrows.EnvelopeRoutesTotal, ribrows.EnvelopePrefixesTotal, ribrows.EnvelopeRoutesSelected}
}

// showRIBRows counts the rows of one answer as they pass, and holds none of
// them (command.ProviderRowsFinisher). fields names the columns of positional
// rows and is empty for rows that name their own. NOT safe for concurrent use.
type showRIBRows struct {
	fields  []string
	counter ribrows.Counter
	// row and cells are the scratch each row decodes into, so a walk of a
	// million rows reuses one set of buffers.
	row   showRIBCountedRow
	cells []json.RawMessage
}

// showRIBCountedRow is the three core keys of a show rib row (ribrows.Core)
// its counters read.
type showRIBCountedRow struct {
	Prefix   json.RawMessage `json:"prefix"`
	Family   json.RawMessage `json:"family"`
	Selected json.RawMessage `json:"selected"`
}

// Row counts one row. A row that does not state a key, or states it null,
// leaves the counter that key feeds with no answer, never with a number that
// ignores the row.
func (r *showRIBRows) Row(row []byte) {
	r.row.Prefix, r.row.Family, r.row.Selected = r.row.Prefix[:0], r.row.Family[:0], r.row.Selected[:0]
	if err := r.decode(row); err != nil {
		// The row holds no key to count by. Its reader refuses it by name.
		r.counter.Count(nil, nil, ribrows.SelectionUnspecified)
		return
	}
	selection := ribrows.SelectionUnspecified
	switch string(r.row.Selected) {
	case "true":
		selection = ribrows.SelectionSelected
	case "false":
		selection = ribrows.SelectionNotSelected
	}
	r.counter.Count(statedValue(r.row.Family), statedValue(r.row.Prefix), selection)
}

// decode reads the counted keys of row, by name, or by the position of their
// column when the answer declares its columns.
func (r *showRIBRows) decode(row []byte) error {
	if len(r.fields) == 0 {
		return json.Unmarshal(row, &r.row)
	}
	if err := json.Unmarshal(row, &r.cells); err != nil {
		return err
	}
	for i, field := range r.fields {
		if i == len(r.cells) {
			break
		}
		switch field {
		case columnPrefix:
			r.row.Prefix = append(r.row.Prefix, r.cells[i]...)
		case columnFamily:
			r.row.Family = append(r.row.Family, r.cells[i]...)
		case showRIBColumnSelected:
			r.row.Selected = append(r.row.Selected, r.cells[i]...)
		}
	}
	return nil
}

// showRIBColumnSelected is the column of a row's selected core key.
const showRIBColumnSelected = "selected"

// statedValue is value, and nothing for a key the row wrote as null or empty.
func statedValue(value json.RawMessage) []byte {
	switch string(value) {
	case "null", `""`:
		return nil
	}
	return value
}

// Scalars answers the provider's own scalars, then each counter it did not
// state itself. A counter with no answer is null: the count of selected rows
// on a view that precedes the protocol's selection.
func (r *showRIBRows) Scalars(stated []rpc.EnvelopeScalar) []rpc.EnvelopeScalar {
	scalars := slices.Clone(stated)
	for _, key := range showRIBCounterKeys() {
		if slices.ContainsFunc(stated, func(s rpc.EnvelopeScalar) bool { return s.Key == key }) {
			continue
		}
		scalars = append(scalars, rpc.EnvelopeScalar{Key: key, Value: r.counterValue(key)})
	}
	return scalars
}

// counterValue is the JSON value of the counter key names.
func (r *showRIBRows) counterValue(key string) json.RawMessage {
	total, known := r.counter.RoutesTotal(), true
	switch key {
	case ribrows.EnvelopeRoutesTotal:
	case ribrows.EnvelopePrefixesTotal:
		total, known = r.counter.PrefixesTotal()
	case ribrows.EnvelopeRoutesSelected:
		total, known = r.counter.RoutesSelected()
	default:
		panic("BUG: sysrib: show rib has no counter " + key)
	}
	if !known {
		return json.RawMessage("null")
	}
	return strconv.AppendInt(nil, int64(total), 10)
}
