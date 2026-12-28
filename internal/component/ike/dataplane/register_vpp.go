// Design: ai/rules/plugins.md -- ze_vpp partition of the dataplane registry

//go:build ze_vpp

package dataplane

// The GoVPP-backed IPsec dataplane (vpp.go) registers only in ze_vpp builds;
// without the tag the backend name is absent and selecting `vpn ipsec backend vpp`
// fails closed at config load and Load with "not registered". RegisterProduction's
// only error is a duplicate name (dataplane.go RegisterProduction) -- two init()s
// claiming "vpp" is a programmer error, so it panics like the registry convention
// rather than limping on with a half-registered backend.
func init() {
	if err := RegisterProduction("vpp", newVPPBackend); err != nil {
		panic("BUG: dataplane: vpp registration failed: " + err.Error())
	}
	RegisterCapabilities("vpp", BackendCapabilities{
		PolicyInterfaceRequired: true,
		CatchAllUnavailable:     false,
		SACountersUnavailable:   true,
		SAOptionsCheck:          vppValidateSAOptions,
	})
}
