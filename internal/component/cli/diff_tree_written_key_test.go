package cli

import "testing"

// TestTreeDiffPairsEntriesByWrittenKey checks how the change view pairs the
// entries of a list that holds a repeat.
//
// VALIDATES: two entries are the same entry only when both their storage key
// and the key the operator wrote match (config.Tree.ListEntryKey). A literal
// `hop "x#1"` replaced by a repeat of `hop x` (stored under the generated key
// `x#1`) shows the literal entry removed and the repeat added; the reverse
// shows the repeat removed and the literal added; the same entries on both
// sides are unchanged rows.
// PREVENTS: pairing by storage key alone, which shows `hop x { weight 7 }` as
// unchanged when the original wrote it as `hop "x#1"` (syntax.md, "Entries
// written under one key": "a repeat of `x` and a literal `x#1` are different
// entries to the change view").
func TestTreeDiffPairsEntriesByWrittenKey(t *testing.T) {
	literal := "next {\n\thop x {\n\t}\n\thop \"x#1\" {\n\t\tweight 7\n\t}\n}\n"
	repeat := "next {\n\tinactive: hop x {\n\t}\n\thop x {\n\t\tweight 7\n\t}\n}\n"

	runEdgeFoldDiffCases(t, edgeFoldDiffSchema(), []edgeFoldDiffCase{
		{
			name:     "a literal key replaced by a repeat",
			original: literal,
			modified: repeat,
			want: []diffLine{
				{diffUnchanged, "next {"},
				{diffModified, "\tinactive: hop x {"},
				{diffUnchanged, "\t}"},
				{diffRemoved, "\thop \"x#1\" {"},
				{diffRemoved, "\t\tweight 7"},
				{diffRemoved, "\t}"},
				{diffAdded, "\thop x {"},
				{diffAdded, "\t\tweight 7"},
				{diffAdded, "\t}"},
				{diffUnchanged, "}"},
			},
		},
		{
			name:     "a repeat replaced by a literal key",
			original: repeat,
			modified: literal,
			want: []diffLine{
				{diffUnchanged, "next {"},
				{diffModified, "\thop x {"},
				{diffUnchanged, "\t}"},
				{diffRemoved, "\thop x {"},
				{diffRemoved, "\t\tweight 7"},
				{diffRemoved, "\t}"},
				{diffAdded, "\thop \"x#1\" {"},
				{diffAdded, "\t\tweight 7"},
				{diffAdded, "\t}"},
				{diffUnchanged, "}"},
			},
		},
		{
			name:     "a literal key beside its look-alike unchanged",
			original: literal,
			modified: literal,
			want: []diffLine{
				{diffUnchanged, "next {"},
				{diffUnchanged, "\thop x {"},
				{diffUnchanged, "\t}"},
				{diffUnchanged, "\thop \"x#1\" {"},
				{diffUnchanged, "\t\tweight 7"},
				{diffUnchanged, "\t}"},
				{diffUnchanged, "}"},
			},
		},
	})
}
