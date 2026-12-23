package tftpserver

import "testing"

// TestBindDeviceForNameWithNoSelector pins the install/provision fix: when no
// iface backend is loaded (GetBackend()==nil, as in the `ze-setup install
// remote` scenario where provision configures the interface directly
// via netlink), bindDeviceFor returns the configured interface name verbatim so the
// listener still binds. An earlier version treated the resolve error as fatal
// and dropped the interface, leaving the TFTP server with zero listeners. The
// name carries no selector, so it is its own kernel device and no error is
// answered. TestSelectorThatNamesNoSingleDeviceBindsNothing holds the other
// half: a name whose selector fails is refused.
func TestBindDeviceForNameWithNoSelector(t *testing.T) {
	for _, name := range []string{"enp2s0", "lo", "eth0"} {
		got, err := bindDeviceFor(name)
		if err != nil {
			t.Errorf("bindDeviceFor(%q) = %v, want no error for a name with no selector", name, err)
		}
		if got != name {
			t.Errorf("bindDeviceFor(%q) device = %q, want %q (no backend -> verbatim name)", name, got, name)
		}
	}
}
