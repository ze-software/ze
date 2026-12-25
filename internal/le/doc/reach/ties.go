// Design: docs/architecture/le-tooling.md -- the public pages a change reaches
// Overview: reach.go -- the derivation that gathers these ties

package docreach

import (
	"cmp"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/core/textbuf"
)

// TieKind is the sort of declaration that ties a page to a change. Their order
// is the order a page's ties are listed in.
type TieKind uint8

// The kinds of tie.
const (
	// TieUnspecified is no kind. Derive never answers it.
	TieUnspecified TieKind = iota
	// TieComponents ties a declaration whose Components row holds a changed
	// path.
	TieComponents
	// TieNamed ties the declaration of the feature the change is filed under.
	TieNamed
	// TiePage ties the page a declaration's Page row names.
	TiePage
	// TieDocs ties a page a declaration's Docs row names.
	TieDocs
	// TieSymbol ties a page whose source link names a changed symbol.
	TieSymbol
	// TieFile ties a page whose source link names a changed file.
	TieFile
	// TieDirectory ties a page whose source link names the directory a changed
	// file is directly in.
	TieDirectory
)

// String answers the kind as JSON and a reader spell it.
func (k TieKind) String() string {
	switch k {
	case TieUnspecified:
		return "unspecified"
	case TieComponents:
		return "components"
	case TieNamed:
		return "named"
	case TiePage:
		return "page"
	case TieDocs:
		return "docs"
	case TieSymbol:
		return "symbol"
	case TieFile:
		return "file"
	case TieDirectory:
		return "directory"
	}
	panic("BUG: docreach: a TieKind outside the declared set")
}

// MarshalText spells the kind in JSON.
func (k TieKind) MarshalText() ([]byte, error) { return []byte(k.String()), nil }

// Tie is one declaration that ties a page to a change.
type Tie struct {
	Kind TieKind `json:"kind"`
	// Feature is the feature whose declaration makes the tie, for the kinds a
	// declaration makes.
	Feature string `json:"feature,omitempty"`
	// Path is the Components entry, or the path the source link names.
	Path string `json:"path,omitempty"`
	// Symbols is the changed symbols the link names, for TieSymbol.
	Symbols []string `json:"symbols,omitempty"`
}

// String says the tie in words, for a list or a refusal.
func (t Tie) String() string {
	var text textbuf.Buffer
	switch t.Kind {
	case TieUnspecified:
		return t.Kind.String()
	case TieComponents:
		text.Str("Components of feature ").Str(t.Feature).Str(": ").Str(t.Path)
	case TieNamed:
		text.Str("declaration of the feature named, ").Str(t.Feature)
	case TiePage:
		text.Str("Page of feature ").Str(t.Feature)
	case TieDocs:
		text.Str("Docs of feature ").Str(t.Feature)
	case TieSymbol:
		text.Str("source link to ").Str(t.Path).Str(", changed symbols ").Str(strings.Join(t.Symbols, ", "))
	case TieFile:
		text.Str("source link to ").Str(t.Path)
	case TieDirectory:
		text.Str("source link to the directory ").Str(t.Path)
	}
	return text.String()
}

// IsLink reports whether a source link makes the tie.
func (t Tie) IsLink() bool {
	return t.Kind == TieSymbol || t.Kind == TieFile || t.Kind == TieDirectory
}

// absorb merges other into t when both are the same tie, and reports whether
// they were. A link to a changed file and a link to a changed symbol of that
// file are one tie, by the symbol.
func (t *Tie) absorb(other Tie) bool {
	if t.Feature != other.Feature {
		return false
	}
	if t.Path != other.Path {
		return false
	}
	if t.Kind != other.Kind {
		if !t.namesFile() {
			return false
		}
		if !other.namesFile() {
			return false
		}
		t.Kind = TieSymbol
	}
	for _, symbol := range other.Symbols {
		if !slices.Contains(t.Symbols, symbol) {
			t.Symbols = append(t.Symbols, symbol)
		}
	}
	slices.Sort(t.Symbols)
	return true
}

// namesFile reports whether the tie is a link to a changed file.
func (t Tie) namesFile() bool { return t.Kind == TieSymbol || t.Kind == TieFile }

func compareTies(a, b Tie) int {
	return cmp.Or(cmp.Compare(a.Kind, b.Kind), cmp.Compare(a.Feature, b.Feature), cmp.Compare(a.Path, b.Path))
}
