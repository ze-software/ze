package ifacekind

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// VALIDATES: an entry of a kind that registered nothing is one device, a peer
// leaf adds a device with no units, and a port list replaces the entry by its
// ports, each with its config path and its units.
// PREVENTS: a second device that no reader of the config knows, and an entry
// that is no device and is taken for one.
//
// MUTATION: drop the return of the PortList branch in Devices, and "pair" is a
// device too. Drop the PeerLeaf append, and the peer is missing.
func TestDevicesOfAnEntry(t *testing.T) {
	require.NoError(t, Register("test-peer", Names{PeerLeaf: "other"}))
	require.NoError(t, Register("test-ports", Names{PortList: "port"}))
	require.ErrorIs(t, Register("test-peer", Names{}), ErrRegistered)

	units := map[string]any{"unit": map[string]any{"0": map[string]any{}}}
	assert.Equal(t, []Device{{Name: "eth0", Fields: units}}, Devices("test-plain", "eth0", units))

	withPeer := map[string]any{"other": "v1"}
	assert.Equal(t, []Device{{Name: "v0", Fields: withPeer}, {Name: "v1", Path: "other"}}, Devices("test-peer", "v0", withPeer))
	assert.Equal(t, []Device{{Name: "v0", Fields: units}}, Devices("test-peer", "v0", units))

	pair := map[string]any{"port": map[string]any{"b": map[string]any{}, "a": units}}
	devices := Devices("test-ports", "pair", pair)
	require.Len(t, devices, 2)
	assert.ElementsMatch(t, []string{"a", "b"}, []string{devices[0].Name, devices[1].Name})
	for _, device := range devices {
		assert.Equal(t, "port "+device.Name, device.Path)
		if device.Name == "a" {
			assert.Equal(t, units, device.Fields)
		}
	}
	assert.Empty(t, Devices("test-ports", "pair", nil))
}
