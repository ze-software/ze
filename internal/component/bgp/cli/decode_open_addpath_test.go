package cli

import (
	"encoding/hex"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

// decodeOneCapability decodes an OPEN whose one capability is tlv and returns
// that capability as `show bgp decode` answers it.
func decodeOneCapability(t *testing.T, tlv []byte) map[string]any {
	t.Helper()
	body := []byte{4, 0xfd, 0xea, 0, 90, 192, 0, 2, 1, byte(2 + len(tlv)), 2, byte(len(tlv))}
	body = append(body, tlv...)
	frame := make([]byte, 0, 19+len(body))
	for range 16 {
		frame = append(frame, 0xff)
	}
	frame = append(frame, 0, byte(19+len(body)), 1)
	frame = append(frame, body...)

	output, err := decodeHexPacket(nil, hex.EncodeToString(frame), "open", "", true)
	require.NoError(t, err)
	var answer struct {
		BGP struct {
			Open struct {
				Capabilities []map[string]any `json:"capabilities"`
			} `json:"open"`
		} `json:"bgp"`
	}
	require.NoError(t, json.Unmarshal([]byte(output), &answer), output)
	require.Len(t, answer.BGP.Open.Capabilities, 1, output)
	return answer.BGP.Open.Capabilities[0]
}

// TestDecodeOpenShowsIgnoredAddPathOctets decodes an ADD-PATH that holds
// Send/Receive 4 for IPv6 unicast, and a valid one.
//
// VALIDATES: the first is answered as its received octets, and the second still
// goes to the ADD-PATH decoder.
// PREVENTS: the decoder listing the families of a capability a session ignores,
// with nothing in the answer to show why.
// MUTATION: without the IsIgnored test in capabilityToZeJSON the first answers
// name add-path and no raw octets.
func TestDecodeOpenShowsIgnoredAddPathOctets(t *testing.T) {
	ignored := decodeOneCapability(t, []byte{69, 8, 0, 1, 1, 3, 0, 2, 1, 4})
	require.Equal(t, map[string]any{"code": float64(69), "name": capNameUnknown, jsonKeyRaw: "0001010300020104"}, ignored)

	valid := decodeOneCapability(t, []byte{69, 4, 0, 1, 1, 3})
	require.Equal(t, "add-path", valid["name"])
}
