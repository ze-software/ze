package cli

import (
	"testing"

	"github.com/ze-software/ze/internal/component/config"
)

// oneRowDiffSchema has a static route's next container: a hop list (no key
// name, so never grouped) and an interface list keyed by name whose entries
// take a weight, which the printer groups.
func oneRowDiffSchema() *config.Schema {
	hop := config.List(config.TypeString, config.Field("weight", config.Leaf(config.TypeUint16)))
	iface := config.List(config.TypeString, config.Field("weight", config.Leaf(config.TypeUint16)))
	iface.KeyName = "name"

	schema := config.NewSchema()
	schema.Define("next", config.Container(config.Field("hop", hop), config.Field("interface", iface)))
	return schema
}

// TestTreeDiffOneRow checks the change view of a grouped list that gains or
// loses its second entry.
//
// VALIDATES: adding a second interface to `next interface ppp0 2` shows the
// unfolded block and group with the new row added; removing the second
// interface shows `~ next interface ppp0 2` followed by the removed
// `interface eth0 3`; a lone interface beside a hop shows its line unchanged
// and the removed interface below it; a lone interface's weight changed is
// one modified line; a lone interface's weight deleted shows the weight
// inside the entry's own `interface ppp0 {` and `}` lines, all three removed
// rows. Every non-removed row matches the working text.
// PREVENTS: `~ next interface ppp0 2` alone, which hides the deleted
// interface, a removed row printed as a bare group row with no group
// around it, and a deleted weight printed as `weight 2` under no line naming
// the interface that held it.
func TestTreeDiffOneRow(t *testing.T) {
	runEdgeFoldDiffCases(t, oneRowDiffSchema(), []edgeFoldDiffCase{
		{
			name:     "a second interface added",
			original: "next {\n\tinterface {\n\t\tppp0 2\n\t}\n}\n",
			modified: "next {\n\tinterface {\n\t\tppp0 2\n\t\teth0 3\n\t}\n}\n",
			want: []diffLine{
				{diffUnchanged, "next {"},
				{diffUnchanged, "\tinterface {"},
				{diffUnchanged, "\t\tppp0 2"},
				{diffAdded, "\t\teth0 3"},
				{diffUnchanged, "\t}"},
				{diffUnchanged, "}"},
			},
		},
		{
			name:     "the second interface removed",
			original: "next {\n\tinterface {\n\t\tppp0 2\n\t\teth0 3\n\t}\n}\n",
			modified: "next {\n\tinterface {\n\t\tppp0 2\n\t}\n}\n",
			want: []diffLine{
				{diffModified, "next interface ppp0 2"},
				{diffRemoved, "\tinterface eth0 3"},
			},
		},
		{
			name:     "the second interface removed beside a hop",
			original: "next {\n\thop 192.0.2.1\n\tinterface {\n\t\tppp0 2\n\t\teth0 3\n\t}\n}\n",
			modified: "next {\n\thop 192.0.2.1\n\tinterface {\n\t\tppp0 2\n\t}\n}\n",
			want: []diffLine{
				{diffUnchanged, "next {"},
				{diffUnchanged, "\thop 192.0.2.1"},
				{diffUnchanged, "\tinterface ppp0 2"},
				{diffRemoved, "\tinterface eth0 3"},
				{diffUnchanged, "}"},
			},
		},
		{
			name:     "a lone interface's weight changed",
			original: "next {\n\tinterface {\n\t\tppp0 2\n\t}\n}\n",
			modified: "next {\n\tinterface {\n\t\tppp0 3\n\t}\n}\n",
			want: []diffLine{
				{diffModified, "next interface ppp0 3"},
			},
		},
		{
			name:     "a lone interface's weight deleted",
			original: "next {\n\tinterface {\n\t\tppp0 2\n\t}\n}\n",
			modified: "next {\n\tinterface {\n\t\tppp0\n\t}\n}\n",
			want: []diffLine{
				{diffModified, "next interface ppp0"},
				{diffRemoved, "\tinterface ppp0 {"},
				{diffRemoved, "\t\tweight 2"},
				{diffRemoved, "\t}"},
			},
		},
	})
}
