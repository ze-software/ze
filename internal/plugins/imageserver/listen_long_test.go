// Design: docs/architecture/provisioning/image-server.md -- a device name longer than Linux allows is refused

package imageserver

import (
	"strings"
	"testing"
)

// TestLongDeviceNameIsNotServed names a VLAN whose device name no Linux device
// can have.
//
// VALIDATES: the boot skips it and logs the length and the fix, and a reload is
// refused with both.
// PREVENTS: a refusal that says only that the interface was not found, which
// sends the operator to create a device Linux cannot create.
// MUTATION: return nil at the top of iface.LongListenDevice.
func TestLongDeviceNameIsNotServed(t *testing.T) {
	const long = "enp129s0f0np0.1000"
	log, buf := captureServerLog()
	targets, err := listenTargets([]string{long}, log, false)
	if err != nil {
		t.Fatalf("boot: %v", err)
	}
	if len(targets) != 0 {
		t.Fatalf("boot listens on %+v, want nothing", targets)
	}
	targets, err = listenTargets([]string{long}, log, true)
	if err == nil {
		t.Fatalf("reload listens on %+v, want a refusal", targets)
	}
	for _, want := range []string{"Linux allows 15", "delete service image-server listen-interface " + long} {
		if !strings.Contains(buf.String(), want) {
			t.Errorf("boot log does not say %q:\n%s", want, buf)
		}
		if !strings.Contains(err.Error(), want) {
			t.Errorf("reload refusal does not say %q: %v", want, err)
		}
	}
}
