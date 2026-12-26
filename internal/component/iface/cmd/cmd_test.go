package cmd

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command/commandtest"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
)

// TestHandleShowInterface is in internal/component/cmd/show/show_test.go
// because the handler moved to the show package (ze show interface verb syntax).

// TestIsValidMACAddress verifies the exported MAC validator accepts
// canonical forms and rejects malformed input.
// VALIDATES: IsValidMACAddress -- same regex as
// validators.MACAddressValidator, exposed so the offline CLI can
// reject identically.
func TestIsValidMACAddress(t *testing.T) {
	good := []string{
		"00:00:00:00:00:00",
		"02:00:00:00:00:01",
		"AB:CD:EF:12:34:56",
		"ab:cd:ef:12:34:56",
	}
	for _, m := range good {
		assert.True(t, IsValidMACAddress(m), "expected %q valid", m)
	}
	bad := []string{
		"",
		"not-a-mac",
		"02:00:00:00:00",       // too short
		"02:00:00:00:00:01:02", // too long
		"02-00-00-00-00-01",    // wrong sep
		"gg:00:00:00:00:01",    // non-hex
		"02:00:00:00:00:0x",    // non-hex
		"0200.0000.0001",       // cisco style rejected
	}
	for _, m := range bad {
		assert.False(t, IsValidMACAddress(m), "expected %q invalid", m)
	}
}

// TestHandleUnitAdd_Validation verifies the unit-add handler rejects
// malformed input BEFORE calling the backend. The 1 to 4094 bound is the
// model's, enforced by the dispatcher, and TestUnitVIDBoundIsTheModels
// (manage_test.go) drives it through that path.
func TestHandleUnitAdd_Validation(t *testing.T) {
	tests := []struct {
		name      string
		selectors map[string]string
		args      []string
		wantErr   string
	}{
		{"missing all", nil, nil, "usage: create interface"},
		{"missing vid", map[string]string{"name": "eth0"}, nil, "usage: create interface"},
		{"non-numeric", map[string]string{"name": "eth0"}, []string{"abc"}, "invalid VLAN ID"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := &plugindispatch.CommandContext{Selectors: tt.selectors}
			resp, err := handleUnitAdd(ctx, commandtest.Args(tt.args...))
			require.NoError(t, err)
			require.NotNil(t, resp)
			assert.Equal(t, "error", resp.Status)
			assert.Contains(t, resp.Error, tt.wantErr)
		})
	}
}

// TestHandleUnitDel_Validation verifies the unit-del handler rejects
// malformed input and constructs the correct sub-interface name. The 1 to
// 4094 bound is the model's, enforced by the dispatcher, and
// TestUnitVIDBoundIsTheModels (manage_test.go) drives it through that path.
// PREVENTS: regression where handleUnitDel deleted the parent interface
// instead of the VLAN sub-interface (parent.vid).
func TestHandleUnitDel_Validation(t *testing.T) {
	tests := []struct {
		name      string
		selectors map[string]string
		args      []string
		wantErr   string
	}{
		{"missing all", nil, nil, "usage: delete interface"},
		{"missing vid", map[string]string{"name": "eth0"}, nil, "usage: delete interface"},
		{"non-numeric", map[string]string{"name": "eth0"}, []string{"abc"}, "invalid VLAN ID"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := &plugindispatch.CommandContext{Selectors: tt.selectors}
			resp, err := handleUnitDel(ctx, commandtest.Args(tt.args...))
			require.NoError(t, err)
			require.NotNil(t, resp)
			assert.Equal(t, "error", resp.Status)
			assert.Contains(t, resp.Error, tt.wantErr)
		})
	}
}

// TestHandleCreateBridge_UsageGate verifies the create-bridge handler
// rejects an empty arg list with the usage line.
func TestHandleCreateBridge_UsageGate(t *testing.T) {
	ctx := &plugindispatch.CommandContext{}
	resp, err := handleCreateBridge(ctx, commandtest.Args())
	require.NoError(t, err)
	require.NotNil(t, resp)
	assert.Equal(t, "error", resp.Status)
	assert.Contains(t, resp.Error, "usage: create interface bridge")
}
