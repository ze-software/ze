//go:build ze_bfd

// Design: docs/architecture/doctor-and-health-checks.md -- the BFD authentication fix.
package bgpconfig

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	bfdapi "github.com/ze-software/ze/internal/component/bfd/api"
	"github.com/ze-software/ze/internal/component/config"
)

// The example credentials stand for the values agreed with this one peer.
// The config editor and BFD's commit check must accept the complete fix.
func TestDoctorBFDAuthFixResolvesProfile(t *testing.T) {
	schema := testSchema(t)
	for _, hasProfile := range []bool{false, true} {
		input := bfdPeerConfig("65002")
		if hasProfile {
			input += "\nbfd { profile edge { detect-multiplier 3; } }"
		} else {
			input = strings.Replace(input, "profile edge;", "", 1)
		}
		tree := parsedTree(t, input)
		findings := doctorCheckBGPBFDAuth(diagnosticContext(tree))
		require.Len(t, findings, 1)
		edits := strings.NewReplacer("<new-profile>", "edge",
			"<peer-auth-type>", "meticulous-keyed-sha1", "<peer-key-id>", "7", "<shared-key-hex>", "01020304").Replace(findings[0].Fix)
		changed, err := config.NewSetParser(schema).Parse(config.SerializeSet(tree, schema) + "\n" + edits)
		require.NoError(t, err)
		peers, _, err := buildPeerPopulations(changed.Clone())
		require.NoError(t, err)
		require.Len(t, peers, 1)
		require.Equal(t, "edge", peers[0].BFD.Profile)
		sections, err := config.BuildPluginConfigSections(changed.ToPluginMap(), []string{bfdapi.ConfigRoot})
		require.NoError(t, err)
		require.Len(t, sections, 1)
		authenticated, err := bfdapi.CheckProfile(sections[0].Data, peers[0].BFD.Profile, bfdapi.SingleHop)
		require.NoError(t, err)
		require.True(t, authenticated)
		require.Empty(t, doctorCheckBGPBFDAuth(diagnosticContext(changed)))
	}
}
