// Design: docs/architecture/core-design.md -- the sysctl section, a setting whose key the kernel does not have
// Related: backend.go -- keyToPath, which writes the path of such a key
// Related: sysctl.go -- write, which puts back what a copy changed

package sysctl

import (
	"slices"
	"strings"

	sysctlreg "github.com/ze-software/ze/internal/core/sysctl"
)

// mplsDevicePrefix is the one tree of deviceKeyPrefixes with no `default` directory.
const mplsDevicePrefix = "net.mpls.conf."

// The trees where Linux copies a write of `default` into each device whose own key was
// never written (net/ipv4/devinet.c devinet_copy_dflt_conf, and neigh_copy_dflt_parms
// under net/core). It does not do so under net.ipv6.conf.
const (
	ipv4DevicePrefix    = "net.ipv4.conf."
	ipv4NeighborsPrefix = "net.ipv4.neigh."
	ipv6NeighborsPrefix = "net.ipv6.neigh."
)

// uncopiedLeaves are the keys of net.ipv4.conf.default that Linux copies into no device
// (net/ipv4/devinet.c devinet_conf_proc, devinet_sysctl_forward).
var uncopiedLeaves = []string{
	"forwarding", "disable_xfrm", "disable_policy", "promote_secondaries", "drop_unicast_in_l2_multicast",
}

// deviceKeyPrefixes are the trees of /proc/sys with one directory per network device.
var deviceKeyPrefixes = []string{
	ipv4DevicePrefix, "net.ipv6.conf.", ipv4NeighborsPrefix, ipv6NeighborsPrefix, mplsDevicePrefix,
}

// allDevices and newDevices are the directories that stand for no device: the values for
// every device, and those a new device starts with.
const (
	allDevices = "all"
	newDevices = "default"
)

// deviceKey is a key of one of the trees above. A device name can hold dots (eth0.100) and
// the last part of a key never does, so the last dot ends the name.
type deviceKey struct {
	prefix string // with its last dot
	device string
	leaf   string
}

// splitDeviceKey reads key as a deviceKey. The device can be `all` or `default`.
func splitDeviceKey(key string) (deviceKey, bool) {
	for _, prefix := range deviceKeyPrefixes {
		rest, found := strings.CutPrefix(key, prefix)
		if !found {
			continue
		}
		device, leaf, found := strings.CutLast(rest, ".")
		if !found {
			return deviceKey{}, false
		}
		if device == "" {
			return deviceKey{}, false
		}
		return deviceKey{prefix: prefix, device: device, leaf: leaf}, true
	}
	return deviceKey{}, false
}

// ofOneDevice reads key as the key of one device, so not of `all` or `default`.
func ofOneDevice(key string) (deviceKey, bool) {
	split, found := splitDeviceKey(key)
	if !found {
		return deviceKey{}, false
	}
	if split.device == allDevices {
		return deviceKey{}, false
	}
	if split.device == newDevices {
		return deviceKey{}, false
	}
	return split, true
}

func isInstance(key string) bool {
	_, found := ofOneDevice(key)
	return found
}

// copyTemplates names the per-device keys into which Linux can copy a write of key: those that
// the registry declares, and those of the same name for a key of `default`.
func copyTemplates(key string) []string {
	if def, known := sysctlreg.Lookup(key); known {
		return def.Propagates
	}
	split, found := splitDeviceKey(key)
	// refuse-by-default: guards write -- a key of no device tree is copied nowhere
	if !found {
		return nil
	}
	if split.device != newDevices {
		return nil
	}
	switch split.prefix {
	case ipv4DevicePrefix:
		if slices.Contains(uncopiedLeaves, split.leaf) {
			return nil
		}
	case ipv4NeighborsPrefix, ipv6NeighborsPrefix:
	default: // The other trees copy nothing from `default`.
		return nil
	}
	return []string{split.prefix + "<iface>." + split.leaf}
}
