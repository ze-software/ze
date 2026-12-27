// Design: docs/architecture/api/architecture.md -- gNMI show command tests

package gnmi

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command/commandtest"
	zeconfig "github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin"
)

func TestShowGNMIStatus_NotRunning(t *testing.T) {
	RegisterGlobal(nil)
	defer RegisterGlobal(nil)

	resp, err := handleShowGNMI(nil, commandtest.Args())
	require.NoError(t, err)
	assert.Equal(t, plugin.StatusDone, resp.Status)

	st, ok := resp.Data.(ServerStatus)
	require.True(t, ok)
	assert.False(t, st.Enabled)
}

func TestShowGNMIStatus_Running(t *testing.T) {
	srv := NewServer(Config{
		ListenAddr: "0.0.0.0:9339",
		AuthMode:   zeconfig.GNMIAuthModeSecret,
		Secret:     "secret",
	}, nil, nil, nil, NewChangeNotifier())

	RegisterGlobal(srv)
	defer RegisterGlobal(nil)

	resp, err := handleShowGNMI(nil, commandtest.Args())
	require.NoError(t, err)
	assert.Equal(t, plugin.StatusDone, resp.Status)

	st, ok := resp.Data.(ServerStatus)
	require.True(t, ok)
	assert.True(t, st.Enabled)
	assert.Equal(t, zeconfig.GNMIAuthModeSecret, st.AuthMode)
	assert.True(t, st.SecretSet)
	assert.False(t, st.TLSConfigured)
	assert.Equal(t, 0, st.Subscribers)
}

// VALIDATES: AC-22 / spec-vrf-management-listeners AC-7 -- show gnmi JSON
// includes auth-mode ("user" or "secret") and secret-set alongside enabled,
// listeners (each with name, address, network-instance, and state),
// tls-configured, and subscribers, and omits legacy token-set and
// listen-address fields.
// PREVENTS: show gnmi omitting the active authentication mode, omitting
// per-listener network-instance rows, or emitting deleted legacy keys.
func TestShowGNMIIncludesAuthMode(t *testing.T) {
	cases := []struct {
		name          string
		mode          string
		secret        string
		wantSecretSet bool
	}{
		{"user mode", zeconfig.GNMIAuthModeUser, "", false},
		{"secret mode", zeconfig.GNMIAuthModeSecret, "s3cret", true},
	}

	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			srv := NewServer(Config{
				ListenAddr: "127.0.0.1:9339",
				AuthMode:   tt.mode,
				Secret:     tt.secret,
			}, nil, nil, nil, NewChangeNotifier())
			RegisterGlobal(srv)
			t.Cleanup(func() { RegisterGlobal(nil) })

			resp, err := handleShowGNMI(nil, commandtest.Args())
			require.NoError(t, err)

			raw, err := json.Marshal(resp.Data)
			require.NoError(t, err)

			var payload map[string]any
			require.NoError(t, json.Unmarshal(raw, &payload))

			assert.Equal(t, true, payload["enabled"])
			assert.Equal(t, tt.mode, payload["auth-mode"])
			assert.Equal(t, tt.wantSecretSet, payload["secret-set"])
			assert.Contains(t, payload, "listeners")
			listeners, ok := payload["listeners"].([]any)
			require.True(t, ok, "listeners must be a JSON array")
			require.Len(t, listeners, 1)
			row, ok := listeners[0].(map[string]any)
			require.True(t, ok)
			assert.Equal(t, "default", row["name"])
			assert.Equal(t, "127.0.0.1:9339", row["address"])
			assert.Equal(t, "default", row["network-instance"])
			assert.Equal(t, "listening", row["state"])
			assert.Contains(t, payload, "tls-configured")
			assert.Contains(t, payload, "subscribers")
			assert.NotContains(t, payload, "token-set")
			assert.NotContains(t, payload, "listen-address")
		})
	}
}
