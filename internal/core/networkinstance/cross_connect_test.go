package networkinstance

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/iface/ifacekind"
)

// This binary does not link the interface component, which registers the two
// kinds whose entry is not simply one device.
func init() {
	for kind, names := range map[string]ifacekind.Names{
		"veth":          {PeerLeaf: "peer"},
		"cross-connect": {PortList: "port"},
	} {
		if err := ifacekind.Register(kind, names); err != nil && !errors.Is(err, ifacekind.ErrRegistered) {
			panic("BUG: networkinstance test: " + err.Error())
		}
	}
}

func crossConnectRoot(t *testing.T) map[string]any {
	t.Helper()
	var root map[string]any
	require.NoError(t, json.Unmarshal([]byte(`{"interface":{"cross-connect":{"rb":{"port":{
		"rb-red":{"unit":{"0":{"ipv4":{"address":"192.0.2.1/30"}},"100":{"vlan-id":"100","ipv4":{"address":"198.51.100.1/30"}}}},
		"rb-blue":{"unit":{"0":{"ipv4":{"address":"192.0.2.2/30"}}}}}}}}}`), &root))
	return root
}

// VALIDATES: an instance can list a port of a cross-connect and a VLAN unit over
// it, each with the config path of the port, and the entry itself is no interface.
// PREVENTS: a member list that refuses a port, and one that accepts the name of
// the cable.
//
// MUTATION: read entries in configuredInterfaces with no ifacekind.Devices, and rb
// is there in place of the ports.
func TestCrossConnectPortsAreInterfaces(t *testing.T) {
	root, kinds := crossConnectRoot(t), []string{"cross-connect"}
	assert.Equal(t, map[string]string{
		"rb-red":     "interface cross-connect rb port rb-red",
		"rb-red.100": "interface cross-connect rb port rb-red unit 100",
		"rb-blue":    "interface cross-connect rb port rb-blue",
	}, configuredInterfaces(root, kinds))
}

// VALIDATES: the address of a port in an instance is one of that instance, and the
// address of the other port, in the default instance, is not.
// PREVENTS: a service of the default instance that binds an address of red.
//
// MUTATION: read units directly under the entry in addressHolders, and the address
// of rb-red has no holder, so the first use is accepted.
func TestCrossConnectPortHoldsItsAddress(t *testing.T) {
	root, kinds := crossConnectRoot(t), []string{"cross-connect"}
	r, err := NewRegistry([]Instance{{Name: "red", TableID: 1001, Interfaces: []string{"rb-red"}}})
	require.NoError(t, err)
	use := func(address string) InterfaceUse {
		return InterfaceUse{
			Feature: "a test", SchemaPaths: []string{"test"}, Kind: InterfaceUseLocalAddress,
			Values: func(map[string]any) []InterfaceUseValue {
				return []InterfaceUseValue{{Value: address, Path: "test"}}
			},
		}
	}
	defer ReplaceInterfaceUsesForTest()()
	require.ErrorContains(t, ValidateInterfaceUses(r, root, kinds, use("192.0.2.1")), `"rb-red"`)
	require.NoError(t, ValidateInterfaceUses(r, root, kinds, use("192.0.2.2")))
}
