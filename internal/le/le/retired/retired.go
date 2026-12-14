// Design: docs/architecture/core-design.md -- the retired tooling names, read by the sweep
// Related: ../../doc/check/retired.go -- the sweep that finds callers still naming an old form
//
// Package leretired is the ONE declaration of every tooling name le retired
// that is not a command: the build tags, the harness file names and the
// harness variables, and no other surface lists one. `le doc check
// retired-commands` reads it to find the tracked files that still name one.
// le itself does not read it. A former le command is not listed: it is a word
// le does not hold, so dispatch refuses it as any unknown word is, and the
// same check's citation judgement refuses a tracked line that cites it.
//
// It is a leaf: it imports nothing from le.
package leretired

import "slices"

// RetiredKind says what sort of name a Retirement retires. The zero value is
// no kind, so a row that names none is visibly incomplete.
type RetiredKind uint8

const (
	RetiredKindUnspecified RetiredKind = iota
	// RetiredTag is a Go build tag: `ze_chaos`.
	RetiredTag
	// RetiredFile is a file name a builder writes or a container carries.
	RetiredFile
	// RetiredVariable is a registered environment key, in its dotted form.
	RetiredVariable
)

// String names the kind for a report.
func (k RetiredKind) String() string {
	switch k {
	case RetiredTag:
		return "build-tag"
	case RetiredFile:
		return "file"
	case RetiredVariable:
		return "variable"
	case RetiredKindUnspecified:
		return "unspecified"
	default:
		panic("BUG: retired name has an unknown kind")
	}
}

// Retirement is one retired tooling name. Replacement is what a caller
// writes instead, for the report to print. It is text for a person, never
// parsed.
type Retirement struct {
	Kind        RetiredKind `json:"-"`
	Old         string      `json:"old"`
	Replacement string      `json:"replacement"`
}

// retirements are the retired tooling names.
//
//nolint:goconst // a row reads whole: a constant per repeated word hides which name a row retires
var retirements = []Retirement{
	{Kind: RetiredTag, Old: "ze_test", Replacement: "none: le carries the harness"},
	{Kind: RetiredTag, Old: "ze_chaos", Replacement: "none: le chaos run"},
	{Kind: RetiredTag, Old: "ze_analyze", Replacement: "none: le mrt"},
	{Kind: RetiredTag, Old: "ze_perf", Replacement: "none: le perf"},
	{Kind: RetiredFile, Old: "bin/ze-test", Replacement: "none: le test <name>"},
	{Kind: RetiredFile, Old: "bin/ze-test-linux-", Replacement: "none: a linux le built by internal/le/linuxle"},
	{Kind: RetiredFile, Old: "test/interop/ze-test-linux", Replacement: "none: a linux le at bin/interop/le-linux"},
	{Kind: RetiredFile, Old: "/usr/local/bin/ze-test", Replacement: "none: a linux le at /usr/local/bin/le"},
	{Kind: RetiredFile, Old: "bin/le-test", Replacement: "none: le test <name>"},
	{Kind: RetiredFile, Old: "bin/le-test-linux-", Replacement: "none: a linux le built by internal/le/linuxle"},
	{Kind: RetiredFile, Old: "test/interop/le-test-linux", Replacement: "none: a linux le at bin/interop/le-linux"},
	{Kind: RetiredFile, Old: "/usr/local/bin/le-test", Replacement: "none: a linux le at /usr/local/bin/le"},
	{Kind: RetiredFile, Old: "bin/ze-perf", Replacement: "none: a linux le at /usr/local/bin/le"},
	{Kind: RetiredFile, Old: "bin/ze-perf-linux", Replacement: "none: a linux le at /usr/local/bin/le"},
	{Kind: RetiredVariable, Old: "ze.perf.bin", Replacement: "none: the perf runner builds le"},
	{Kind: RetiredVariable, Old: "ze.test.bin", Replacement: "none: the runner runs its own executable"},
	{Kind: RetiredVariable, Old: "le.test.bin", Replacement: "none: the runner runs its own executable"},
	{Kind: RetiredVariable, Old: "ze.test.binary", Replacement: "none: l2tp scale runs its own executable"},
	{Kind: RetiredVariable, Old: "le.test.binary", Replacement: "none: l2tp scale runs its own executable"},
	{Kind: RetiredVariable, Old: "ze.qemu.test.bin", Replacement: "none: the qemu action builds the guest le"},
	{Kind: RetiredVariable, Old: "le.qemu.test.bin", Replacement: "none: the qemu action builds the guest le"},
	{Kind: RetiredVariable, Old: "ze.test.no.build", Replacement: "le.test.no.build"},
}

// Retirements answers a copy of the retired tooling names, in declaration
// order.
func Retirements() []Retirement {
	return slices.Clone(retirements)
}
