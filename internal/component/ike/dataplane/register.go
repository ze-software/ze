package dataplane

func init() {
	if err := RegisterProduction("kernel", newXFRMBackend); err != nil {
		panic("BUG: dataplane: kernel registration failed: " + err.Error())
	}
	// The vpp backend registers from register_vpp.go (//go:build ze_vpp); a
	// vpp-less build rejects `vpn ipsec backend vpp` as an absent optional
	// provider.
	// Test infrastructure: side-effect-free backend for unprivileged
	// control-plane tests (selected via ze.test.ike.dataplane=noop; see
	// noop.go for why EPERM on the real kernel backend stays fatal instead).
	if err := Register("noop", newNoopBackend); err != nil {
		panic("BUG: dataplane: noop registration failed: " + err.Error())
	}
}
