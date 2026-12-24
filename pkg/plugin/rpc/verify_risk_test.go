package rpc

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestVerifyOriginAndWarningsJSON verifies kebab-case JSON encoding,
// omitempty compatibility, and round-trips for VerifyOrigin, SessionRoute,
// VerifyWarning, ConfigVerifyInput/Output, and ConfigOperationVerifyInput/Output.
//
// VALIDATES: AC-1 and AC-2 wire format and A-1 omitempty backward compatibility.
// PREVENTS: Malformed JSON keys or unexpected fields breaking legacy plugins.
func TestVerifyOriginAndWarningsJSON(t *testing.T) {
	t.Parallel()

	origin := &VerifyOrigin{
		Surface:         "ssh",
		RemoteAddr:      "198.51.100.7",
		LocalAddr:       "192.0.2.1",
		LocalVerified:   false,
		Confirmed:       false,
		SupportsConfirm: true,
		Force:           false,
		SessionRoute: &SessionRoute{
			EgressInterface: "eth0",
			VRF:             "mgmt",
			RoutePrefix:     "198.51.100.0/24",
			RouteProtocol:   "bgp",
			NextHop:         "192.0.2.254",
		},
	}
	warnings := []VerifyWarning{
		{
			Code:     "bgp-session-path",
			Severity: VerifyWarningSeverityRisk,
			Subject:  "peer 192.0.2.254",
			Message:  "peer carries the route to your SSH session",
			Fix:      "run commit confirmed 120",
		},
	}

	verifyIn := ConfigVerifyInput{
		Sections: []ConfigSection{{Root: "bgp", Data: `{}`}},
		Origin:   origin,
	}
	raw, err := json.Marshal(verifyIn)
	require.NoError(t, err)
	var m map[string]any
	require.NoError(t, json.Unmarshal(raw, &m))
	originMap, ok := m["origin"].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, "ssh", originMap["surface"])
	assert.Equal(t, "198.51.100.7", originMap["remote-addr"])
	assert.Equal(t, "192.0.2.1", originMap["local-addr"])
	assert.Equal(t, true, originMap["supports-confirm"])
	routeMap, ok := originMap["session-route"].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, "eth0", routeMap["egress-interface"])
	assert.Equal(t, "mgmt", routeMap["vrf"])
	assert.Equal(t, "198.51.100.0/24", routeMap["route-prefix"])
	assert.Equal(t, "bgp", routeMap["route-protocol"])
	assert.Equal(t, "192.0.2.254", routeMap["next-hop"])

	var decodedIn ConfigVerifyInput
	require.NoError(t, json.Unmarshal(raw, &decodedIn))
	assert.Equal(t, origin, decodedIn.Origin)

	verifyOut := ConfigVerifyOutput{Status: StatusOK, Warnings: warnings}
	rawOut, err := json.Marshal(verifyOut)
	require.NoError(t, err)
	var decodedOut ConfigVerifyOutput
	require.NoError(t, json.Unmarshal(rawOut, &decodedOut))
	assert.Equal(t, warnings, decodedOut.Warnings)

	opIn := ConfigOperationVerifyInput{
		TransactionID: "tx-1",
		Operation:     ConfigOperation{ID: "op-1", Root: "bgp", Owner: "bgp", Verb: VerbModify},
		Origin:        origin,
	}
	rawOpIn, err := json.Marshal(opIn)
	require.NoError(t, err)
	var decodedOpIn ConfigOperationVerifyInput
	require.NoError(t, json.Unmarshal(rawOpIn, &decodedOpIn))
	assert.Equal(t, origin, decodedOpIn.Origin)

	opOut := ConfigOperationVerifyOutput{Status: StatusOK, Warnings: warnings}
	rawOpOut, err := json.Marshal(opOut)
	require.NoError(t, err)
	var decodedOpOut ConfigOperationVerifyOutput
	require.NoError(t, json.Unmarshal(rawOpOut, &decodedOpOut))
	assert.Equal(t, warnings, decodedOpOut.Warnings)

	// Verify omitempty leaves wire payload free of new keys when unset.
	plainIn, err := json.Marshal(ConfigVerifyInput{Sections: []ConfigSection{{Root: "bgp", Data: `{}`}}})
	require.NoError(t, err)
	var plainMap map[string]any
	require.NoError(t, json.Unmarshal(plainIn, &plainMap))
	assert.NotContains(t, plainMap, "origin")

	plainOut, err := json.Marshal(ConfigVerifyOutput{Status: StatusOK})
	require.NoError(t, err)
	var plainOutMap map[string]any
	require.NoError(t, json.Unmarshal(plainOut, &plainOutMap))
	assert.NotContains(t, plainOutMap, "warnings")
}
