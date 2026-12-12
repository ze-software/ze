// Design: docs/plugin-development/protocol.md -- Stage 2 configuration.
// Related: types.go -- configuration and diff callbacks.

package rpc

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

// VALIDATES: A full section and a diff preserve a projection replacement on the wire.
// PREVENTS: A JSON round trip dropping a clear or adding one to a plain section.
func TestConfigProjectionWire(t *testing.T) {
	for _, tc := range []struct {
		body string
		dst  any
	}{
		{`{"root":"example","data":"{}","resolved":"[]"}`, &ConfigSection{}},
		{`{"root":"example","resolved":"[]"}`, &ConfigDiffSection{}},
		{`{"root":"example","data":"{}"}`, &ConfigSection{}},
		{`{"root":"example","added":"{}"}`, &ConfigDiffSection{}},
	} {
		require.NoError(t, json.Unmarshal([]byte(tc.body), tc.dst))
		body, err := json.Marshal(tc.dst)
		require.NoError(t, err)
		require.JSONEq(t, tc.body, string(body))
	}
}
