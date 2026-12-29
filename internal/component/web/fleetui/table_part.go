// Design: docs/architecture/fleet-interface.md -- a filter term or a sort that reads a part with no answer is refused
// Related: filter.go -- the fields and the flags that name the part they read
// Related: table.go -- the sort columns that name the part they read, and the devices query
// Related: register_devices.go -- the parts the devices table reads
// Related: fact.go -- the state of a fact, which tells what became of its part
//
// The rows of the devices table join the answers of several parts of the data
// source. A test over a row holds no state: it reads a fact nobody answered as
// empty or 0. So version:!1.4.2 would match every device while no part answers
// the versions, and a sort by processor use would move nothing. A field, a flag
// and a sort column therefore name the part they read, and one whose part gave no
// answer is refused before any row is tested. A tree level names its part too:
// tree.go draws the state of a part that gave no answer, and refuses the address
// of one of its values.

package fleetui

import (
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// bugNoPart is the reason a registration that names no part is refused.
const bugNoPart = "names no part of the data source"

// rowPart is one part of the data source that rows of type T hold facts of.
type rowPart[T any] struct {
	// facts is what the part answers, in the words of a refusal: a plural.
	facts string
	// state answers what became of the part, read from any row, or is nil for
	// the part the rows themselves come from: with no answer of that one there
	// is no row.
	state func(row *T) Fact[struct{}]
	// snapshotState reads the batch status of the part from a Snapshot when
	// available, so callers with a Snapshot never peek at rows[0] and still
	// know the status when rows is empty.
	snapshotState func(snapshot *Snapshot) Fact[struct{}]
}

// partState answers the state of the part fact comes from, without its value.
func partState[T any](fact Fact[T]) Fact[struct{}] {
	return factOf(fact, func(T) struct{} { return struct{}{} })
}

// unansweredIn answers the state of the part and true when it gave no answer,
// preferring snapshot when non-nil and falling back to rows[0] for callers
// without a snapshot.
func (part *rowPart[T]) unansweredIn(snapshot *Snapshot, rows []T) (Fact[struct{}], bool) {
	if part == nil {
		return Fact[struct{}]{}, false
	}
	if snapshot != nil {
		if part.snapshotState != nil {
			state := part.snapshotState(snapshot)
			return state, state.unanswered() != nil
		}
	}

	return part.unanswered(rows)
}

// missingIn answers the state of the part to draw in place of a control or
// card, reading from snapshot when non-nil and falling back to rows[0].
func (part *rowPart[T]) missingIn(snapshot *Snapshot, rows []T) *Shown {
	state, _ := part.unansweredIn(snapshot, rows)

	return state.unanswered()
}

// unanswered answers the state of the part and true when it gave no answer: this
// hub does not have it, or it failed or refused the account. A part a row
// reported nothing of has answered.
//
// The first row tells for all of them, because each part is asked once for every
// row. With no row it answers false: no row can match by mistake then, none can
// be acted on, and there is no order to get wrong, so nothing is owed a refusal.
func (part *rowPart[T]) unanswered(rows []T) (Fact[struct{}], bool) {
	if part == nil {
		return Fact[struct{}]{}, false
	}
	if part.state == nil {
		return Fact[struct{}]{}, false
	}
	if len(rows) == 0 {
		return Fact[struct{}]{}, false
	}
	state := part.state(&rows[0])

	return state, state.unanswered() != nil
}

// termPartRefused is the refusal of a filter term that reads a part which gave
// no answer. cause is the error of the part, or nil for a part this hub does not
// have.
func termPartRefused(term, facts string, cause error) error {
	fix := textbuf.New().Str("remove the term ").Quoted(term).Str(" from the filter").Slice()

	return partRefused(ErrFilterRefused, termProblem(term), facts, cause,
		"Without these facts nobody can tell which rows match, so the filter was not applied and nothing was done.", fix)
}

// sortPartRefused is the refusal of a sort by a column that reads a part which
// gave no answer. others are the columns that can be sorted by.
func sortPartRefused(column, facts string, cause error, others []string) error {
	fix := textbuf.New().Str("sort by one of: ").Join(others, ", ").Slice()

	return partRefused(ErrSortRefused, textbuf.New().Str("The sort by ").Quoted(column), facts, cause,
		"Without these facts nobody can tell the order of the rows, so they were not sorted by this column.", fix)
}

// partRefused completes the problem line that names what was refused: with the
// part this hub does not have, or with the error of a part that failed, whose fix
// then follows fix.
func partRefused(refused error, problem *textbuf.Buffer, facts string, cause error, why, fix string) error {
	problem.Str(" needs ").Str(facts)
	if cause == nil {
		return opererr.Wrap(refused, problem.Str(", which are not available on this hub yet.").Slice(), why, fix)
	}

	failure := refusalOf(cause)
	problem.Str(", which could not be read. ").Str(failure.Problem()).Byte(' ').Str(failure.Why())

	return opererr.Wrap(refused, problem.Slice(), why, fix+", or clear the cause: "+failure.Fix())
}
