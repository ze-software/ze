// Design: docs/architecture/doctor-and-health-checks.md -- "Discovery beats enumeration", the probe of a device-bound socket

//go:build linux

package doctor

import (
	"errors"
	"syscall"
	"testing"

	"github.com/ze-software/ze/internal/core/diagnostic"
)

// TestProbeListenerBindsTheDevice probes a listener on a device this host does
// not have. The other TFTP tests replace the probe, so only this one reaches
// the kernel.
//
// VALIDATES: the kernel refuses the probe because of the device, and the same
// probe with no device binds.
// PREVENTS: a probe of the address alone, which reports a port free that is
// taken on the device, or taken because of another device.
// MUTATION: call bindProbe in place of bindDeviceProbe in probeListener.
func TestProbeListenerBindsTheDevice(t *testing.T) {
	listener := serviceListener{
		service: "tftp-server", network: "udp", host: "0.0.0.0", port: "0",
		code: "doctor-tftp-listen", severity: diagnostic.SeverityWarning,
	}
	if err := probeListener(listener); err != nil {
		t.Fatalf("a probe with no device: %v", err)
	}
	listener.device = "ze-absent0"
	if err := probeListener(listener); !errors.Is(err, syscall.ENODEV) {
		t.Fatalf("a probe on an absent device answered %v, want ENODEV", err)
	}
}
