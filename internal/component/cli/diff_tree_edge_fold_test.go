package cli

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
)

// TestUnfoldedRest checks the match of a display line that opens a line the
// validated text folded.
//
// VALIDATES: `authentication {` opens `authentication user alice` and
// answers `\tuser alice` one tab deeper; a line that is not such an opening
// answers no match.
// PREVENTS: validation hints dropped for a lone user whose display-only
// password row unfolds its container.
func TestUnfoldedRest(t *testing.T) {
	rest, ok := unfoldedRest("\t\tauthentication {", "\t\tauthentication user alice")
	require.True(t, ok)
	assert.Equal(t, "\t\t\tuser alice", rest)

	// A leaf fold opened by a pending password row: the validated text writes
	// `basic-auth username u`, the display opens basic-auth to add the row.
	rest, ok = unfoldedRest("\t\tbasic-auth {", "\t\tbasic-auth username u")
	require.True(t, ok)
	assert.Equal(t, "\t\t\tusername u", rest)

	_, ok = unfoldedRest("\t\tauthentication user alice", "\t\tauthentication user alice")
	assert.False(t, ok, "a line that opens no block is the caller's plain match")
	_, ok = unfoldedRest("\t\tauth {", "\t\tauthentication user alice")
	assert.False(t, ok, "a head that is not a whole word of the folded line")
}

// edgeFoldDiffCase is one change-view comparison: the diff lines want, and
// the working text whose lines the non-removed diff lines must match.
type edgeFoldDiffCase struct {
	name               string
	original, modified string
	want               []diffLine
}

// runEdgeFoldDiffCases checks each case's diff lines, then that the lines
// which are not removed rows match the working text's lines one to one:
// renderDiffLines maps exactly those rows onto the working text, and a
// removed row maps to no working line.
func runEdgeFoldDiffCases(t *testing.T, schema *config.Schema, cases []edgeFoldDiffCase) {
	t.Helper()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			lines, err := computeTreeAnnotatedDiff(tc.original, tc.modified, schema)
			require.NoError(t, err)
			assert.Equal(t, tc.want, lines)

			tree, err := config.NewParser(schema).Parse(tc.modified)
			require.NoError(t, err)
			working := config.Serialize(tree, schema)
			var kept []string
			for _, line := range lines {
				if line.Marker != diffRemoved {
					kept = append(kept, line.Text)
				}
			}
			assert.Equal(t, splitDiffLines(working), kept,
				"the change view's non-removed lines differ from the working text:\n%s", working)
		})
	}
}

// TestTreeDiffEdgeFold checks that the change view prints a key-only list
// entry, and a container folded onto it, as the one line Serialize prints,
// and that a statement the working text no longer holds still shows.
//
// VALIDATES: an added, a changed and a folded key-only entry each give one
// diff line with no `{` and no `}` line; what the original held beneath a
// line that now folds (a peer's connection, a router-id the fold replaced, a
// whole peer beside a revalued router-id) follows that line as removed rows;
// a block the folded entry lost shows inside the entry's original `peer A {`
// and `}` lines, written as removed rows; a fold revalued in place is one
// modified line.
// PREVENTS: the change view treating the one-line entry as a block, drifting
// from the working text's line count that validation highlighting maps
// through, or hiding a deleted statement behind one `~` line.
func TestTreeDiffEdgeFold(t *testing.T) {
	schema, err := config.YANGSchema()
	require.NoError(t, err)

	withRemote := "bgp {\n\trouter-id 192.0.2.1\n\tpeer A {\n\t\tconnection {\n\t\t\tremote {\n\t\t\t\tip 192.0.2.9\n\t\t\t}\n\t\t}\n\t}\n}\n"
	keyOnly := "bgp {\n\trouter-id 192.0.2.1\n\tpeer A {\n\t}\n}\n"
	noPeer := "bgp {\n\trouter-id 192.0.2.1\n}\n"
	peerAlone := "bgp {\n\tpeer A {\n\t}\n}\n"
	otherRouterID := "bgp {\n\trouter-id 192.0.2.2\n}\n"

	runEdgeFoldDiffCases(t, schema, []edgeFoldDiffCase{
		{
			name:     "added",
			original: noPeer,
			modified: keyOnly,
			want: []diffLine{
				{diffUnchanged, "bgp {"},
				{diffUnchanged, "\trouter-id 192.0.2.1"},
				{diffAdded, "\tpeer A"},
				{diffUnchanged, "}"},
			},
		},
		{
			name:     "changed to key-only",
			original: withRemote,
			modified: keyOnly,
			want: []diffLine{
				{diffUnchanged, "bgp {"},
				{diffUnchanged, "\trouter-id 192.0.2.1"},
				{diffModified, "\tpeer A"},
				{diffRemoved, "\t\tconnection {"},
				{diffRemoved, "\t\t\tremote ip 192.0.2.9"},
				{diffRemoved, "\t\t}"},
				{diffUnchanged, "}"},
			},
		},
		{
			name:     "unchanged",
			original: keyOnly,
			modified: keyOnly,
			want: []diffLine{
				{diffUnchanged, "bgp {"},
				{diffUnchanged, "\trouter-id 192.0.2.1"},
				{diffUnchanged, "\tpeer A"},
				{diffUnchanged, "}"},
			},
		},
		{
			name:     "container folded onto the entry",
			original: noPeer,
			modified: peerAlone,
			want: []diffLine{
				{diffModified, "bgp peer A"},
				{diffRemoved, "\trouter-id 192.0.2.1"},
			},
		},
		{
			name:     "leaf fold beside a dropped peer",
			original: withRemote,
			modified: otherRouterID,
			want: []diffLine{
				{diffModified, "bgp router-id 192.0.2.2"},
				{diffRemoved, "\tpeer A {"},
				{diffRemoved, "\t\tconnection {"},
				{diffRemoved, "\t\t\tremote ip 192.0.2.9"},
				{diffRemoved, "\t\t}"},
				{diffRemoved, "\t}"},
			},
		},
		{
			name:     "container folded onto an entry that lost its block",
			original: withRemote,
			modified: peerAlone,
			want: []diffLine{
				{diffModified, "bgp peer A"},
				{diffRemoved, "\trouter-id 192.0.2.1"},
				{diffRemoved, "\tpeer A {"},
				{diffRemoved, "\t\tconnection {"},
				{diffRemoved, "\t\t\tremote ip 192.0.2.9"},
				{diffRemoved, "\t\t}"},
				{diffRemoved, "\t}"},
			},
		},
		{
			name:     "leaf fold revalued in place",
			original: noPeer,
			modified: otherRouterID,
			want: []diffLine{
				{diffModified, "bgp router-id 192.0.2.2"},
			},
		},
	})
}

// edgeFoldDiffSchema has a static route's next container (a hop list whose
// entries take a weight), and two presence containers: tracked holds a list,
// flagged holds one leaf.
func edgeFoldDiffSchema() *config.Schema {
	hop := config.List(config.TypeString, config.Field("weight", config.Leaf(config.TypeUint16)))
	tracked := config.Container(config.Field("probe", config.List(config.TypeString, config.Field("run", config.Leaf(config.TypeString)))))
	tracked.Presence = true
	flagged := config.Container(config.Field("level", config.Leaf(config.TypeString)))
	flagged.Presence = true

	schema := config.NewSchema()
	schema.Define("next", config.Container(config.Field("hop", hop)))
	schema.Define("tracked", tracked)
	schema.Define("flagged", flagged)
	return schema
}

// TestTreeDiffEdgeFoldShowsRemovedHops checks the change view of a next
// container that folds after a change.
//
// VALIDATES: deleting one of two hops shows `~ next hop 192.0.2.2` and the
// deleted hop as a removed row; dropping a hop's weight shows the folded line,
// then the weight inside the hop's original `hop 192.0.2.1 {` and `}` lines,
// all three as removed rows.
// PREVENTS: `~ next hop 192.0.2.2` alone, which hides the deleted hop the
// block form of the change view showed as `- hop 192.0.2.1`, and a removed
// `weight 5` two levels below the fold with no line naming the hop that held
// it.
func TestTreeDiffEdgeFoldShowsRemovedHops(t *testing.T) {
	runEdgeFoldDiffCases(t, edgeFoldDiffSchema(), []edgeFoldDiffCase{
		{
			name:     "one of two hops deleted",
			original: "next {\n\thop 192.0.2.1 {\n\t}\n\thop 192.0.2.2 {\n\t}\n}\n",
			modified: "next {\n\thop 192.0.2.2 {\n\t}\n}\n",
			want: []diffLine{
				{diffModified, "next hop 192.0.2.2"},
				{diffRemoved, "\thop 192.0.2.1"},
			},
		},
		{
			name:     "the hop's weight deleted",
			original: "next {\n\thop 192.0.2.1 {\n\t\tweight 5\n\t}\n}\n",
			modified: "next {\n\thop 192.0.2.1 {\n\t}\n}\n",
			want: []diffLine{
				{diffModified, "next hop 192.0.2.1"},
				{diffRemoved, "\thop 192.0.2.1 {"},
				{diffRemoved, "\t\tweight 5"},
				{diffRemoved, "\t}"},
			},
		},
		{
			name:     "one hop's weight deleted beside a deleted hop",
			original: "next {\n\thop 192.0.2.1 {\n\t\tweight 5\n\t}\n\thop 192.0.2.2 {\n\t}\n}\n",
			modified: "next {\n\thop 192.0.2.1 {\n\t}\n}\n",
			want: []diffLine{
				{diffModified, "next hop 192.0.2.1"},
				{diffRemoved, "\thop 192.0.2.1 {"},
				{diffRemoved, "\t\tweight 5"},
				{diffRemoved, "\t}"},
				{diffRemoved, "\thop 192.0.2.2"},
			},
		},
	})
}

// TestTreeDiffPresenceContainerKeepsBlock checks that the change view never
// folds a presence container, whether it holds one key-only entry or one
// leaf, added or changed.
//
// VALIDATES: diffPresenceContainer reaches diffContainer, and CanInlineContainer
// refuses the presence container there, so the view prints the block Serialize
// prints.
// PREVENTS: `+ tracked probe p1` or `~ flagged level 4`: a folded presence
// container does not parse, because the line after the name is read as the
// presence container's value.
func TestTreeDiffPresenceContainerKeepsBlock(t *testing.T) {
	runEdgeFoldDiffCases(t, edgeFoldDiffSchema(), []edgeFoldDiffCase{
		{
			name:     "list child added",
			original: "",
			modified: "tracked {\n\tprobe p1 {\n\t}\n}\n",
			want: []diffLine{
				{diffAdded, "tracked {"},
				{diffAdded, "\tprobe p1"},
				{diffAdded, "}"},
			},
		},
		{
			name:     "list child changed",
			original: "tracked {\n\tprobe p1 {\n\t}\n}\n",
			modified: "tracked {\n\tprobe p2 {\n\t}\n}\n",
			want: []diffLine{
				{diffUnchanged, "tracked {"},
				{diffRemoved, "\tprobe p1"},
				{diffAdded, "\tprobe p2"},
				{diffUnchanged, "}"},
			},
		},
		{
			name:     "leaf child added",
			original: "",
			modified: "flagged {\n\tlevel 3\n}\n",
			want: []diffLine{
				{diffAdded, "flagged {"},
				{diffAdded, "\tlevel 3"},
				{diffAdded, "}"},
			},
		},
		{
			name:     "leaf child changed",
			original: "flagged {\n\tlevel 3\n}\n",
			modified: "flagged {\n\tlevel 4\n}\n",
			want: []diffLine{
				{diffUnchanged, "flagged {"},
				{diffModified, "\tlevel 4"},
				{diffUnchanged, "}"},
			},
		},
	})
}
