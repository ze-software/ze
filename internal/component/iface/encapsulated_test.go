package iface

import "testing"

// VALIDATES: each kind whose packets another device carries is encapsulated, and so is a
// VLAN unit of one. An ethernet interface, a name that only starts the same, and a router
// with no config are not.
// PREVENTS: a DDoS victim in a named instance judged by the instance of the device that
// carries the tunnel.
//
// MUTATION: remove one of the four loops of IsEncapsulated, or its prefix test.
func TestIsEncapsulated(t *testing.T) {
	const tunnel = "gre1"
	before := runningConfig.Load()
	t.Cleanup(func() { runningConfig.Store(before) })

	runningConfig.Store(nil)
	if IsEncapsulated(tunnel) {
		t.Errorf("%s is encapsulated with no config", tunnel)
	}
	runningConfig.Store(&ifaceConfig{
		Ethernet:    []ifaceEntry{{Name: "eth0"}},
		Tunnel:      []tunnelEntry{{Name: tunnel}},
		Wireguard:   []wireguardEntry{{Name: "wg1"}},
		XFRM:        []xfrmEntry{{Name: "xfrm1"}},
		PPPoEClient: []pppoeClientEntry{{Name: "isp1"}},
	})
	for name, want := range map[string]bool{
		tunnel: true, tunnel + ".100": true, "wg1": true, "xfrm1": true, "isp1": true,
		"eth0": false, "eth0.100": false, tunnel + "0": false, "": false,
	} {
		if got := IsEncapsulated(name); got != want {
			t.Errorf("IsEncapsulated(%q) = %v, want %v", name, got, want)
		}
	}
}
