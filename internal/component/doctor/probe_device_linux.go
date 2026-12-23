// Design: docs/architecture/doctor-and-health-checks.md -- "Discovery beats enumeration", the probe of a device-bound socket
// Related: checks_listener.go -- probeListener, which calls it
// Related: probe_device_other.go -- the same probe where a socket cannot be bound to a device

//go:build linux

package doctor

import (
	"context"
	"net"
	"syscall"
)

// bindDeviceProbe binds a UDP socket to addr and device, and releases it at
// once. It sets SO_BINDTODEVICE before the bind, as the TFTP server does, so
// the kernel refuses the port only for a socket that conflicts on this device,
// and never for one bound to another device.
func bindDeviceProbe(ctx context.Context, addr, device string) error {
	lc := net.ListenConfig{
		Control: func(_, _ string, c syscall.RawConn) error {
			var optErr error
			err := c.Control(func(fd uintptr) {
				optErr = syscall.SetsockoptString(int(fd), syscall.SOL_SOCKET, syscall.SO_BINDTODEVICE, device)
			})
			if err != nil {
				return err
			}
			return optErr
		},
	}
	pc, err := lc.ListenPacket(ctx, "udp4", addr)
	if err != nil {
		return err
	}
	return pc.Close()
}
