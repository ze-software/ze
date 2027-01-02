// Design: docs/architecture/route-selection.md -- AIGP origination is off unless the operator asks for it
// RFC: standards/rfc/short/rfc7311.md -- RFC7311-3.4.1-2, the default of AIGP_ORIGINATE
// Related: config_aigp.go -- applyAIGPSettings, which reads the setting
// Related: session_aigp.go -- aigpOriginAllowed, which acts on it

package reactor

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/bgp/wire"
)

// TestRFC7311AbsentOriginateSettingRemovesTheMetric parses a peer whose aigp block
// names no `originate`, gives the parsed settings to an Established session, and
// originates a route that carries a metric.
//
// The default is stated twice, so it is read twice. The configuration loader
// fills an absent leaf with the default of the YANG schema (bgpconfig
// applyPeerSchemaDefaults) before the parser runs: that is what a daemon does. A
// reactor with no loader installed hands the parser the tree as it is
// (loadPeersFromFileOrBlock), and there the parser decides alone.
//
// VALIDATES: RFC 7311 Section 3.4.1: "The default value of AIGP_ORIGINATE MUST be
// "disabled"."
// PREVENTS: a default that turns into "enabled" in either place while a test that
// writes the settings field by hand stays green. The third case is the control:
// the same route keeps its metric once the operator writes `originate true`.
//
// RFC requirement: RFC7311-3.4.1-2 positive -- a peer configured with AIGP enabled and no
// originate setting, parsed with the schema defaults filled in, as the daemon's loader does,
// sends a local route that was given a metric with its NLRI and without the AIGP attribute.
func TestRFC7311AbsentOriginateSettingRemovesTheMetric(t *testing.T) {
	schema, err := config.YANGSchema()
	require.NoError(t, err)
	peerSchema, err := schema.Lookup("bgp/peer")
	require.NoError(t, err)

	for _, tc := range []struct {
		name           string
		originate      string
		schemaDefaults bool
		want           bool
	}{
		// A guard of the parser alone, outside the claim: the daemon's loader always
		// fills the schema default in before it parses.
		{"absent", "", false, false},
		{"absent, schema defaults filled in", "", true, false},
		{"originate true", "true", true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			aigp := map[string]any{"enabled": "true"}
			if tc.originate != "" {
				aigp["originate"] = tc.originate
			}
			tree := map[string]any{
				"connection": map[string]any{
					"remote": map[string]any{"ip": "192.0.2.2"},
					"local":  map[string]any{"ip": "192.0.2.1"},
				},
				"session": map[string]any{
					"asn":  map[string]any{"local": "65000", "remote": "65000"},
					"aigp": aigp,
				},
			}
			if tc.schemaDefaults {
				config.ApplyDefaults(tree, peerSchema)
			}
			parsed, err := parsePeerFromTree("paris", tree, 65000, 0x01020301)
			require.NoError(t, err)

			peer, conn := newAnnouncePeer(t, "192.0.2.2")
			*peer.settings = *parsed

			// aigpTestBody names 192.0.2.1, this speaker, as the next hop and has an
			// empty AS_PATH, so the originate setting is the only reason to refuse
			// the metric.
			body := aigpTestBody(99)
			sections, err := wire.ParseUpdateSections(body)
			require.NoError(t, err)
			require.NoError(t, peer.session.SendUpdate(&message.Update{
				PathAttributes: sections.Attrs(body), NLRI: sections.NLRI(body),
			}))

			frame := conn.written()
			require.Greater(t, len(frame), message.HeaderLen, "the route is sent")
			sent := frame[message.HeaderLen:]
			sentSections, err := wire.ParseUpdateSections(sent)
			require.NoError(t, err)
			require.Equal(t, []byte{24, 10, 20, 0}, sentSections.NLRI(sent), "the route is announced either way")
			metric, present := aigpReceivedMetric(t, sent)
			require.Equal(t, tc.want, present, "AIGP attribute on the sent route")
			if tc.want {
				require.Equal(t, uint64(99), metric)
			}
		})
	}
}
