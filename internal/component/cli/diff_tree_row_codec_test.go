// Design: docs/architecture/config/syntax.md -- compact rows with repeated keys in change view.
package cli

import (
	"testing"

	"github.com/stretchr/testify/require"

	_ "github.com/ze-software/ze/internal/component/bgp/nlriconfig"
	"github.com/ze-software/ze/internal/component/config"
)

// TestTreeDiffRepeatedNLRIRowCodecKeys checks the change view when an ordered
// ze:row-codec list holds repeated written keys stored under generated keys
// such as ipv4/unicast#1.
//
// VALIDATES: Adding a second ipv4/unicast NLRI row to a config that already
// held one keeps both rows in grouped compact row form, leaving the first row
// unchanged; removing the second row or comparing two identical configs with
// repeated ipv4/unicast keys likewise preserves grouped compact rows and maps
// every non-removed row onto the screen's working text.
// PREVENTS: ListUsesMultiBlock checking generated storage keys like
// ipv4/unicast#1 against the bgp-nlri codec, which rejected them and flipped
// even unchanged rows into named-field blocks in show | compare.
func TestTreeDiffRepeatedNLRIRowCodecKeys(t *testing.T) {
	schema, err := config.YANGSchema()
	require.NoError(t, err)

	oneRow := "bgp {\n" +
		"\tupdate {\n" +
		"\t\tnlri {\n" +
		"\t\t\tipv4/unicast add 10.0.0.0/24\n" +
		"\t\t}\n" +
		"\t}\n" +
		"}\n"
	twoRows := "bgp {\n" +
		"\tupdate {\n" +
		"\t\tnlri {\n" +
		"\t\t\tipv4/unicast add 10.0.0.0/24\n" +
		"\t\t\tipv4/unicast add 10.0.1.0/24\n" +
		"\t\t}\n" +
		"\t}\n" +
		"}\n"

	runEdgeFoldDiffCases(t, schema, []edgeFoldDiffCase{
		{
			name:     "second ipv4/unicast row added",
			original: oneRow,
			modified: twoRows,
			want: []diffLine{
				{diffUnchanged, "bgp {"},
				{diffUnchanged, "\tupdate {"},
				{diffUnchanged, "\t\tnlri {"},
				{diffUnchanged, "\t\t\tipv4/unicast add 10.0.0.0/24"},
				{diffAdded, "\t\t\tipv4/unicast add 10.0.1.0/24"},
				{diffUnchanged, "\t\t}"},
				{diffUnchanged, "\t}"},
				{diffUnchanged, "}"},
			},
		},
		{
			name:     "second ipv4/unicast row removed",
			original: twoRows,
			modified: oneRow,
			want: []diffLine{
				{diffUnchanged, "bgp {"},
				{diffUnchanged, "\tupdate {"},
				{diffUnchanged, "\t\tnlri {"},
				{diffUnchanged, "\t\t\tipv4/unicast add 10.0.0.0/24"},
				{diffRemoved, "\t\t\tipv4/unicast add 10.0.1.0/24"},
				{diffUnchanged, "\t\t}"},
				{diffUnchanged, "\t}"},
				{diffUnchanged, "}"},
			},
		},
		{
			name:     "two identical ipv4/unicast rows unchanged",
			original: twoRows,
			modified: twoRows,
			want: []diffLine{
				{diffUnchanged, "bgp {"},
				{diffUnchanged, "\tupdate {"},
				{diffUnchanged, "\t\tnlri {"},
				{diffUnchanged, "\t\t\tipv4/unicast add 10.0.0.0/24"},
				{diffUnchanged, "\t\t\tipv4/unicast add 10.0.1.0/24"},
				{diffUnchanged, "\t\t}"},
				{diffUnchanged, "\t}"},
				{diffUnchanged, "}"},
			},
		},
	})
}
