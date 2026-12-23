// Design: docs/architecture/iface/management.md -- VRF devices, their members and sockets
// Overview: vrfnet.go -- Listen and Dial, which bind through this function

package vrfnet

import (
	"errors"
	"fmt"

	"golang.org/x/sys/unix"
)

// errNoDevice refuses an empty name. The kernel reads one as "bound to no device",
// which would leave the socket in the default instance without a word.
var errNoDevice = errors.New("bind a socket to a network instance: no device named")

// Bind puts the socket fd in the network instance with this device. It MUST be called
// before the socket is bound to an address or connected. The kernel refuses a device
// it does not have, so a socket never stays in the default instance by mistake. Bind
// does not check that the device is a VRF device: the interface component refuses a
// config whose instance has the name of another device.
func Bind(fd int, device string) error {
	if device == "" {
		return errNoDevice
	}
	// The kernel cuts a longer name to this length, and would bind to the device with
	// the shorter name.
	if len(device) >= unix.IFNAMSIZ {
		return fmt.Errorf("bind socket to network instance device %q: the name is longer than %d bytes", device, unix.IFNAMSIZ-1)
	}
	if err := unix.SetsockoptString(fd, unix.SOL_SOCKET, unix.SO_BINDTODEVICE, device); err != nil {
		return fmt.Errorf("bind socket to network instance device %q: %w", device, err)
	}
	return nil
}
