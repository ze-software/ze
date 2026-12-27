// Design: docs/architecture/iface/management.md -- VRF devices, their members and sockets
// Overview: vrfnet.go -- what a named network instance is

//go:build !linux

package vrfnet

// InstanceLinks answers no link: a named network instance exists on Linux only.
func InstanceLinks() (map[int]struct{}, error) { return map[int]struct{}{}, nil }

// InstanceLinkNames answers no link: a named network instance exists on Linux only.
func InstanceLinkNames() (map[int]string, error) { return map[int]string{}, nil }
