// Design: docs/architecture/fleet-interface.md -- a value that knows where it came from
// Related: component_table.go -- shownPlace, which chooses the form a place draws a Shown in
// Related: component_unavailable.templ -- cellText, which draws a Shown in every state
// Related: source_errors.go -- the errors a part fails with

package fleetui

import "strings"

// A fact nobody reported must never read as an empty or a zero value. So what
// a part answers is a Fact, which says whether it holds a value and why not,
// and what a place draws is a Shown, which says the same of a text. Their
// methods answer a value only together with whether there is one, or as words
// that say there is none. The handlers are in this package and can name the
// private fields, which nothing checks: they MUST ask the methods.

// factState says whether a fact holds a value, and why it holds none.
type factState uint8

const (
	// factNotReported is the zero value: the part left the fact alone.
	factNotReported factState = iota
	// factGiven is a value, a measured 0 included.
	factGiven
	// factNone means the part knows that there is no value.
	factNone
	// factNotAvailable means no part answers the fact on this hub.
	factNotAvailable
	// factFailed means the part answered an error in place of the fact.
	factFailed
)

// Fact is one value a part answers, or the reason there is none. The zero
// value is a fact nobody reported. A part answers Given or None. Only partFact
// answers failedFact, because it asks the part and so knows what became of it,
// and only partFact and missingPart answer notAvailableFact, because they look
// for the part. Both are private to this package. A fact derived from another
// keeps its state (factOf, stateOf).
type Fact[T any] struct {
	value   T
	failure error
	part    string
	state   factState
}

// Given answers a fact that holds value, which may be the zero of its type.
func Given[T any](value T) Fact[T] {
	return Fact[T]{value: value, state: factGiven}
}

// None answers a fact the part knows has no value, such as the group of a
// device that is in none.
func None[T any]() Fact[T] {
	return Fact[T]{state: factNone}
}

// notAvailableFact answers a fact of a part this hub does not have. part is
// the kebab-case name of the part.
func notAvailableFact[T any](part string) Fact[T] {
	return Fact[T]{part: part, state: factNotAvailable}
}

// failedFact answers a fact of a part that answered err, which MUST be
// non-nil. part is the kebab-case name of the part.
func failedFact[T any](part string, err error) Fact[T] {
	return Fact[T]{part: part, failure: err, state: factFailed}
}

// Value answers the value and true, or the zero of the type and false for a
// fact in any other state.
func (fact Fact[T]) Value() (T, bool) {
	return fact.value, fact.state == factGiven
}

// none reports whether the part knows that there is no value, for a place with
// words of its own for that.
func (fact Fact[T]) none() bool {
	return fact.state == factNone
}

// Shown answers what a place draws for the fact: the text write makes of its
// value, or the state of the missing one. write is called for a given fact
// only.
func (fact Fact[T]) Shown(write func(T) string) Shown {
	switch fact.state {
	case factGiven:
		return Own(write(fact.value))
	case factFailed:
		return Shown{text: activityRefusalText(fact.failure), part: fact.part, state: factFailed}
	case factNotReported, factNone, factNotAvailable:
		return Shown{part: fact.part, state: fact.state}
	default:
		panic("BUG: fleetui: Fact.Shown met a state no constructor of a fact sets")
	}
}

// missing answers the state of a fact that holds no value, for a place that
// draws many things from one fact: a table, a menu, a list, a chart. It answers
// nil for a given fact, so the place then draws what the value holds.
func (fact Fact[T]) missing() *Shown {
	if fact.state == factGiven {
		return nil
	}
	state := fact.Shown(nil)

	return &state
}

// unanswered answers the state of a fact whose part gave no answer: this hub
// does not have it, or it failed. It answers nil for a fact in any other state,
// one the device did not report included. It is for a place that has words of its
// own for a device that reported nothing, which are true only when the part
// answered.
func (fact Fact[T]) unanswered() *Shown {
	// The part answered in every other state.
	//exhaustive:ignore
	switch fact.state {
	case factNotAvailable, factFailed:
		return fact.missing()
	}

	return nil
}

// failed answers the error of a part that failed, for a place that draws it as
// the state of a section, with its illustration and its retry. It answers nil
// for a fact in any other state.
func (fact Fact[T]) failed() error {
	return fact.failure
}

// factOf answers the fact read makes of the value of fact, or the state of the
// missing one, for a fact derived from another: the alarms of one device out of
// those of the estate. read is called for a given fact only.
func factOf[T, U any](fact Fact[T], read func(T) U) Fact[U] {
	derived := Fact[U]{failure: fact.failure, part: fact.part, state: fact.state}
	if value, given := fact.Value(); given {
		derived.value = read(value)
	}

	return derived
}

// stateOf answers the state of a missing fact as a fact of another type: each
// figure of a sample no part answered. fact MUST be missing, because a given one
// has no state to hand on.
func stateOf[U, T any](fact Fact[T]) Fact[U] {
	return factOf(fact, func(T) U { panic("BUG: fleetui: stateOf was given a fact that holds a value") })
}

// Shown is what a place of a page draws: a text, or the state of a missing
// one. The zero value is a text nobody reported, so a view that leaves its
// Shown out says so. A Shown comes from a Fact, or from Own.
type Shown struct {
	// text is the given text, or the words of the error of a failed part.
	text string
	// part names the part a missing text would have come from.
	part  string
	state factState
	// name is what a title says before the state of a missing text, or empty:
	// two states then stay apart (named).
	name string
}

// named answers a missing text that a title shows under name, as "version" and
// then the state: a title that held the state alone would not say what is
// missing. shown MUST be missing.
func (shown Shown) named(name string) Shown {
	named := shown
	named.name = name

	return named
}

// Own answers a text that needs no origin: the page's own words, a fact of the
// estate part, and a value of a table whose one part has answered. It takes a
// text and not a Fact, whose Shown method answers what a place draws for it.
// An empty text is a value known to be absent, and a place with room for a
// mark draws the "No value" dash for it.
func Own(text string) Shown {
	return Shown{text: text, state: factGiven}
}

// ownText writes the text of a fact as it is, for a place that asks Fact.Shown
// what to draw for it.
func ownText(text string) string {
	return text
}

// ShownNumber is what a place draws as a length as well as a text: the count
// of a donut segment, the percentage of a usage bar. It is a number, or the
// state of a missing one, and the zero value is a number nobody reported. A
// view holds it in place of a Fact, whose type parameter the typed-data guard
// of the views cannot follow.
type ShownNumber struct {
	// state is what is drawn in place of a missing number. It is given, with
	// no text, for a number there is.
	state  Shown
	number int
}

// Number answers what a place draws as a length for the fact: the number read
// makes of its value, or the state of the missing one. It is Fact.Shown for a
// number, and read is called for a given fact only.
func Number[T any](fact Fact[T], read func(T) int) ShownNumber {
	shown := ShownNumber{state: fact.Shown(func(T) string { return "" })}
	if value, given := fact.Value(); given {
		shown.number = read(value)
	}

	return shown
}

// OwnNumber answers a number that needs no origin, as Own does for a text.
func OwnNumber(number int) ShownNumber {
	return ShownNumber{state: Own(""), number: number}
}

// Value answers the number and true, or 0 and false for a missing one.
func (shown ShownNumber) Value() (int, bool) {
	return shown.number, shown.state.state == factGiven
}

// Shown answers the text write makes of the number, or the state of a missing
// one.
func (shown ShownNumber) Shown(write func(int) string) Shown {
	if shown.state.state != factGiven {
		return shown.state
	}

	return Own(write(shown.number))
}

// The words of a missing value.
const (
	wordNoValue      = "No value"
	wordNotReported  = "Not reported"
	wordNotAvailable = "Not available on this hub yet."
)

// Value answers the text and true, or the empty text and false for a missing
// one.
func (shown Shown) Value() (string, bool) {
	if shown.state != factGiven {
		return "", false
	}

	return shown.text, true
}

// Words answers the text, or the words of the state of a missing one, for a
// place that holds text and no markup: a document title, a tooltip, an
// accessible name. A missing text that has a name says it first: "version, not
// available on this hub yet", or "version, " and the error of a part that failed
// or refused the account.
func (shown Shown) Words() string {
	words := shown.stateWords()
	if shown.name == "" {
		return words
	}
	if shown.state == factNotAvailable {
		// The sentence goes on after the name.
		words = strings.TrimSuffix(strings.ToLower(words[:1])+words[1:], ".")
	}

	return shown.name + ", " + words
}

// stateWords answers the text, or the whole words of the state of a missing one,
// without its name.
func (shown Shown) stateWords() string {
	switch shown.state {
	case factGiven, factFailed:
		return shown.text
	case factNone:
		return wordNoValue
	case factNotReported:
		return wordNotReported
	case factNotAvailable:
		return wordNotAvailable
	default:
		panic("BUG: fleetui: Shown.stateWords met a state neither Own nor a fact sets")
	}
}

// absence answers the words of a Shown that a place draws no text for. An
// empty text is no value. The name of a missing text is no part of it, because
// the place draws that name beside it.
func (shown Shown) absence() string {
	if shown.state == factGiven {
		return wordNoValue
	}

	return shown.stateWords()
}

// partClass answers the class that names the part of a missing value, with a
// space before it, or the empty text for a state that names no part.
func (shown Shown) partClass() string {
	// The other states name no part.
	//exhaustive:ignore
	switch shown.state {
	case factNotAvailable:
		return " fleet-not-available-" + shown.part
	case factFailed:
		return " fleet-failed-" + shown.part
	}

	return ""
}
