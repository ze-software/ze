// Design: docs/architecture/doctor-and-health-checks.md -- "Discovery beats enumeration", the probe of a listener in a network instance
// Related: checks_listener.go -- probeListener, which calls it
// Related: probe_device_linux.go -- the probe of a UDP socket bound to a device

package doctor

import (
	"context"

	"github.com/ze-software/ze/internal/core/vrfnet"
)

// bindInstanceProbe opens a TCP listener at addr in the network instance with
// this VRF device, and closes it at once. It opens the socket through the
// function that the service uses, so a socket of another instance on the same
// address and port does not conflict, and an absent device is an error.
func bindInstanceProbe(ctx context.Context, network, addr, device string) error {
	ln, err := vrfnet.Listen(ctx, device, network, addr)
	if err != nil {
		return err
	}
	return ln.Close()
}
