// Design: docs/architecture/le-tooling.md -- the duplicate YANG declaration check
// Overview: duplicates.go -- the check that fills this answer

package yangduplicates

import (
	"encoding/json"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// Kind says what a finding is about.
type Kind uint8

const (
	KindUnspecified Kind = iota
	// KindDuplicate is one declaration written in more than one place.
	KindDuplicate
	// KindAlias is a typedef that only renames another.
	KindAlias
	// KindException is an allowlist entry that does no work.
	KindException
)

// String names the kind as the answer spells it.
func (k Kind) String() string {
	switch k {
	case KindUnspecified:
		return "unspecified"
	case KindDuplicate:
		return "duplicate"
	case KindAlias:
		return "alias"
	case KindException:
		return "exception"
	default:
		panic("BUG: yangduplicates: unnamed finding kind")
	}
}

// MarshalText spells the kind in JSON by its name.
func (k Kind) MarshalText() ([]byte, error) { return []byte(k.String()), nil }

// Place is one declaration of a finding. Declaration is the name an allowlist
// entry gives it, and At is its file, line and column.
type Place struct {
	Declaration string `json:"declaration"`
	At          string `json:"at"`
}

// Finding is one row of the answer. Err says what is wrong, why it matters and
// what to change in the modules or the allowlist.
type Finding struct {
	Kind         Kind
	Declarations []Place
	Err          *opererr.Error
}

// MarshalJSON writes the three parts of Err as fields of the row, because an
// operator error has no exported field for encoding/json to read.
func (f Finding) MarshalJSON() ([]byte, error) {
	return json.Marshal(struct {
		Kind         Kind    `json:"kind"`
		Problem      string  `json:"problem"`
		Declarations []Place `json:"declarations"`
		Why          string  `json:"why"`
		Fix          string  `json:"fix"`
	}{f.Kind, f.Err.Problem(), f.Declarations, f.Err.Why(), f.Err.Fix()})
}

// Report is what `le yang duplicates check` answers. Modules is how many
// modules it compared, and Findings is the answer's only row set.
type Report struct {
	Modules  int       `json:"modules"`
	Findings []Finding `json:"findings"`
}

// Text renders the verdict for a person. It ends in a newline.
func (r Report) Text() string {
	var tb textbuf.Buffer
	tb.Str(area).Str(": ")
	if len(r.Findings) == 0 {
		return tb.Str("no duplicate declaration in ").Int(int64(r.Modules)).Str(" module(s)\n").String()
	}
	tb.Int(int64(len(r.Findings))).Str(" finding(s) in ").Int(int64(r.Modules)).Str(" module(s)\n")
	for _, finding := range r.Findings {
		tb.Str("\n[").Str(finding.Kind.String()).Str("] ").Str(finding.Err.Problem()).Byte('\n')
		for _, place := range finding.Declarations {
			tb.Str("  ").Str(place.At).Str("  ").Str(place.Declaration).Byte('\n')
		}
		tb.Str("  why: ").Str(finding.Err.Why()).Byte('\n')
		tb.Str("  fix: ").Str(finding.Err.Fix()).Byte('\n')
	}
	tb.Str("\nWhen copies must stay apart, add an entry to ").Str(allowlistFile).
		Str(" that names every declaration listed and gives the reason.\nThen run the check again:\n")
	return tb.Str(checkCommand).Byte('\n').String()
}
