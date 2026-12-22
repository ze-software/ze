// Design: docs/architecture/le-tooling.md -- the listener default check
// Related: selftest.go -- the cases that compare and print these
//
// A selftest detail is a sentence a person reads when a case fails, and it is
// built with textbuf rather than a format string because that is how a compiled
// Ze package writes its text.

package configports

import "github.com/ze-software/ze/internal/core/textbuf"

// describe answers the finding list as one clause per finding: its reason, its
// service, its leaf and the two defaults the row carries.
func describe(drifts []Drift) string {
	var tb textbuf.Buffer
	for i, drift := range drifts {
		if i > 0 {
			tb.Str("; ")
		}
		tb.Str(drift.Reason).Byte(' ').Str(drift.Service).Byte(' ').Str(drift.Leaf).
			Str(" ip=").Str(drift.YANGIP).Str(" port=").Int(int64(drift.YANGPort))
	}
	return tb.String()
}

// mismatch answers the failure of a case that drew got where it wants want.
func mismatch(got, want string) string {
	var tb textbuf.Buffer
	return tb.Str("got [").Str(got).Str("], want [").Str(want).Byte(']').String()
}
