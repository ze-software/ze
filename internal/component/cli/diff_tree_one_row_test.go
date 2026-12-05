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
// loses its second entry, or whose one entry changes.
//
// VALIDATES: a grouped list holding one entry prints its group in its block,
// `next {`, `interface {`, `ppp0 2`, `}`, `}`, in every case: adding or
// removing a second interface is one added or removed row in the group; a
// lone interface beside a hop keeps its group and the hop its block; a lone
// interface's weight revalued is one modified row; a row that lost its weight
// is its original row removed and its working row added; a survivor that
// lost its weight beside a removed interface gives two removed rows in the
// same row form. Every non-removed row maps onto the screen's working text,
// where a lone interface prints as `next interface ppp0 2`
// (assertEdgeFoldMapping).
// PREVENTS: the screen's one-row line (`next interface ppp0 2`) in the change
// view (syntax.md, "Design decisions": "Show compare never collapse"), and a
// deleted weight hidden behind one `~` row.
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
				{diffUnchanged, "next {"},
				{diffUnchanged, "\tinterface {"},
				{diffUnchanged, "\t\tppp0 2"},
				{diffRemoved, "\t\teth0 3"},
				{diffUnchanged, "\t}"},
				{diffUnchanged, "}"},
			},
		},
		{
			name:     "the second interface removed beside a hop",
			original: "next {\n\thop 192.0.2.1\n\tinterface {\n\t\tppp0 2\n\t\teth0 3\n\t}\n}\n",
			modified: "next {\n\thop 192.0.2.1\n\tinterface {\n\t\tppp0 2\n\t}\n}\n",
			want: []diffLine{
				{diffUnchanged, "next {"},
				{diffUnchanged, "\thop 192.0.2.1 {"},
				{diffUnchanged, "\t}"},
				{diffUnchanged, "\tinterface {"},
				{diffUnchanged, "\t\tppp0 2"},
				{diffRemoved, "\t\teth0 3"},
				{diffUnchanged, "\t}"},
				{diffUnchanged, "}"},
			},
		},
		{
			name:     "a lone interface's weight changed",
			original: "next {\n\tinterface {\n\t\tppp0 2\n\t}\n}\n",
			modified: "next {\n\tinterface {\n\t\tppp0 3\n\t}\n}\n",
			want: []diffLine{
				{diffUnchanged, "next {"},
				{diffUnchanged, "\tinterface {"},
				{diffModified, "\t\tppp0 3"},
				{diffUnchanged, "\t}"},
				{diffUnchanged, "}"},
			},
		},
		{
			name:     "a lone interface's weight deleted",
			original: "next {\n\tinterface {\n\t\tppp0 2\n\t}\n}\n",
			modified: "next {\n\tinterface {\n\t\tppp0\n\t}\n}\n",
			want: []diffLine{
				{diffUnchanged, "next {"},
				{diffUnchanged, "\tinterface {"},
				{diffRemoved, "\t\tppp0 2"},
				{diffAdded, "\t\tppp0"},
				{diffUnchanged, "\t}"},
				{diffUnchanged, "}"},
			},
		},
		{
			name:     "a survivor's weight deleted beside a removed interface",
			original: "next {\n\tinterface {\n\t\tppp0 2\n\t\teth0 3\n\t}\n}\n",
			modified: "next {\n\tinterface {\n\t\tppp0\n\t}\n}\n",
			want: []diffLine{
				{diffUnchanged, "next {"},
				{diffUnchanged, "\tinterface {"},
				{diffRemoved, "\t\tppp0 2"},
				{diffAdded, "\t\tppp0"},
				{diffRemoved, "\t\teth0 3"},
				{diffUnchanged, "\t}"},
				{diffUnchanged, "}"},
			},
		},
	})
}
