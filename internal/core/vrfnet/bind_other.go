// Design: docs/architecture/iface/management.md -- VRF devices, their members and sockets
// Overview: vrfnet.go -- Listen and Dial, which bind through this function

//go:build !linux

package vrfnet

import (
	"errors"
	"fmt"
)

// Bind refuses: a network instance is a Linux VRF device.
func Bind(_ int, device string) error {
	return fmt.Errorf("bind socket to network instance device %q: a network instance needs Linux: %w", device, errors.ErrUnsupported)
}
