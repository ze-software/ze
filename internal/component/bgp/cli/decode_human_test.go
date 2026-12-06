// VALIDATES: formatAttributesHuman renders every present path attribute in
//            `ze bgp decode` human mode (aggregator, originator-id,
//            cluster-list, atomic-aggregate, plugin-decoded bgp-ls, and
//            unknown attribute codes as code plus hex) while preserving exact
//            labels and formatting for the previously rendered attributes.
// PREVENTS: human decode silently dropping path attributes that JSON decode
//           produces.

package cli

import (
	"net"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// TestFormatAttributesHumanAllAndUnknown drives both direct map formatting and
// real wire UPDATE decoding in human mode with atomic-aggregate, aggregator,
// originator-id, cluster-list, plugin-decoded bgp-ls, and an unknown code.
//
// VALIDATES: every attribute present in the decoded UPDATE appears in the human
// output, unknown codes appear as "attr-<code>" plus hex, and existing labels
// (origin, as-path, local-preference, med, community, extended-community,
// ipv6-extended-community, large-community) retain their exact formatting.
// PREVENTS: silent fall-through omitting non-community attributes in human mode.
func TestFormatAttributesHumanAllAndUnknown(t *testing.T) {
	saved := registry.Snapshot()
	t.Cleanup(func() { registry.Restore(saved) })
	registry.Reset()

	require.NoError(t, registry.Register(registry.Registration{
		Name:        "test-bgpls-human-decoder",
		Description: "BGP-LS attribute JSON decoder for human decode test",
		RunEngine:   func(net.Conn) int { return 0 },
		CLIHandler:  func([]string) int { return 0 },
		AttributeJSONDecoders: map[uint8]registry.AttributeJSONDecoder{
			29: {
				Key: "bgp-ls",
				Decode: func([]byte) map[string]any {
					return map[string]any{
						"igp-metric": uint32(10),
						"link-name":  "eth0",
					}
				},
			},
		},
	}))

	attr := func(flags, code byte, value []byte) []byte {
		return append([]byte{flags, code, byte(len(value))}, value...)
	}

	var attrs []byte
	attrs = append(attrs, attr(0x40, 1, []byte{0x00})...)                                      // ORIGIN = igp
	attrs = append(attrs, attr(0x40, 2, []byte{0x02, 0x01, 0x00, 0x00, 0xfd, 0xe9})...)        // AS_PATH = [65001]
	attrs = append(attrs, attr(0x40, 3, []byte{192, 0, 2, 1})...)                              // NEXT_HOP
	attrs = append(attrs, attr(0x80, 4, []byte{0x00, 0x00, 0x00, 0x32})...)                    // MED = 50
	attrs = append(attrs, attr(0x40, 5, []byte{0x00, 0x00, 0x00, 0xc8})...)                    // LOCAL_PREF = 200
	attrs = append(attrs, attr(0x40, 6, nil)...)                                               // ATOMIC_AGGREGATE
	attrs = append(attrs, attr(0xc0, 7, []byte{0x00, 0x00, 0xfd, 0xe8, 192, 0, 2, 9})...)      // AGGREGATOR = 65000:192.0.2.9
	attrs = append(attrs, attr(0xc0, 8, []byte{0xfd, 0xe9, 0x00, 0x64})...)                    // COMMUNITIES = 65001:100
	attrs = append(attrs, attr(0x80, 9, []byte{198, 51, 100, 1})...)                           // ORIGINATOR_ID = 198.51.100.1
	attrs = append(attrs, attr(0x80, 10, []byte{198, 51, 100, 2, 198, 51, 100, 3})...)         // CLUSTER_LIST
	attrs = append(attrs, attr(0xc0, 16, []byte{0x00, 0x02, 0x00, 0x64, 0, 0, 0, 1})...)       // EXTENDED_COMMUNITIES
	attrs = append(attrs, attr(0x80, 29, []byte{0x04, 0x47, 0x00, 0x03, 0x00, 0x00, 0x0a})...) // BGP-LS (plugin-decoded)
	attrs = append(attrs, attr(0xc0, 32, []byte{0, 0, 0xfd, 0xe9, 0, 0, 0, 1, 0, 0, 0, 2})...) // LARGE_COMMUNITIES
	attrs = append(attrs, attr(0xe0, 200, []byte{0xde, 0xad, 0xbe, 0xef})...)                  // unknown code 200

	output, err := decodeHexPacket(nil, string(updateHex(t, attrs)), "", "", false)
	require.NoError(t, err)

	// Existing rendered attributes preserve exact labels and formatting.
	assert.Contains(t, output, "    origin               igp\n")
	assert.Contains(t, output, "    as-path              65001\n")
	assert.Contains(t, output, "    local-preference     200\n")
	assert.Contains(t, output, "    med                  50\n")
	assert.Contains(t, output, "    community            65001:100\n")
	assert.Contains(t, output, "    extended-community   target:100:1\n")
	assert.Contains(t, output, "    large-community      65001:1:2\n")

	// Previously dropped standard attributes now appear.
	assert.Contains(t, output, "    atomic-aggregate     true\n")
	assert.Contains(t, output, "    aggregator           65000:192.0.2.9\n")
	assert.Contains(t, output, "    originator-id        198.51.100.1\n")
	assert.Contains(t, output, "    cluster-list         198.51.100.2 198.51.100.3\n")

	// Plugin-decoded map (bgp-ls) renders its fields deterministically.
	assert.Contains(t, output, "    bgp-ls:\n")
	assert.Contains(t, output, "      igp-metric           10\n")
	assert.Contains(t, output, "      link-name            eth0\n")

	// Unknown attribute code prints code plus hex.
	assert.Contains(t, output, "    attr-200             deadbeef\n")

	// Direct formatAttributesHuman check verifies next-hop label and nested maps.
	var sb textbuf.Buffer
	formatAttributesHuman(&sb, map[string]any{
		"next-hop": "192.0.2.1",
		"attr-17":  map[string]any{"value": "020100010002", "optional": true, "transitive": true, "partial": false},
	})
	direct := sb.String()
	assert.Contains(t, direct, "    next-hop             192.0.2.1\n")
	assert.Contains(t, direct, "    attr-17              020100010002\n")
}
