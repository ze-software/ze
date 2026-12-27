// Design: docs/contributing/gh-pages.md -- what a lab check may read as "nothing yet"
// Related: validate_topics.go -- namesNothingYet

package siteterminaldemo

import (
	"errors"
	"testing"
)

// VALIDATES: only Ze's own "holds no" answer for the asked name means nothing yet.
// PREVENTS: a failed command read as an empty log or a zero counter.
func TestOnlyTheHoldsNoAnswerMeansNothingYet(t *testing.T) {
	const says = `show log recent holds no component "bgp.rpki"`
	for text, want := range map[string]bool{
		"exit status 1\nerror: " + says:                           true,
		`error: show log recent holds no component "bgp.session"`: false,
		"dial tcp 127.0.0.1:2222: connect: connection refused":    false,
	} {
		if got := namesNothingYet(errors.New(text), says); got != want {
			t.Errorf("%q reads as nothing yet = %t, want %t", text, got, want)
		}
	}
	if namesNothingYet(nil, says) {
		t.Error("a command that worked reads as nothing yet")
	}
}
