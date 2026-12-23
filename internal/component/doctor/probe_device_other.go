// Design: docs/architecture/doctor-and-health-checks.md -- "Discovery beats enumeration", the probe of a device-bound socket
// Related: checks_listener.go -- probeListener, which calls it
// Related: probe_device_linux.go -- the probe that binds the device

//go:build !linux

package doctor

import (
	"context"
	"net"
)

// bindDeviceProbe binds a UDP socket to addr and releases it at once. SO_BINDTODEVICE is
// Linux-only, and off Linux the TFTP server binds the address alone too, so
// the probe meets what the server meets.
func bindDeviceProbe(ctx context.Context, addr, _ string) error {
	var lc net.ListenConfig
	pc, err := lc.ListenPacket(ctx, "udp4", addr)
	if err != nil {
		return err
	}
	return pc.Close()
}
