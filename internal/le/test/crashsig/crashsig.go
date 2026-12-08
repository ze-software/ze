// Design: docs/functional-tests.md -- shared stderr crash signatures
//
// Package crashsig holds the single authoritative list of runtime stderr crash
// signatures used by le test harnesses (stress-repro and smoke). Every harness
// reads this package rather than carrying a local copy.
package crashsig

import (
	"slices"
	"strings"
)

// signatures is the ordered set of Go runtime stderr crash markers.
var signatures = []string{
	"slice bounds out of range",
	"panic:",
	"fatal error:",
	"DATA RACE",
	"runtime error:",
	"index out of range",
	"invalid memory address",
	"nil pointer dereference",
}

// All returns a fresh copy of the authoritative runtime stderr crash signatures.
func All() []string {
	return slices.Clone(signatures)
}

// Match reports whether output contains any runtime crash signature, returning
// the first matched signature in canonical order.
func Match(output string) (signature string, matched bool) {
	for _, sig := range signatures {
		if strings.Contains(output, sig) {
			return sig, true
		}
	}
	return "", false
}

// MatchLine scans output line by line and returns the first line that contains
// a runtime crash signature along with the matched signature.
func MatchLine(output string) (signature, line string, matched bool) {
	for candidate := range strings.SplitSeq(output, "\n") {
		if sig, ok := Match(candidate); ok {
			return sig, candidate, true
		}
	}
	return "", "", false
}
