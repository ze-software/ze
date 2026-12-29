// Design: docs/architecture/fleet-config.md -- a device name forms a key in the hub store
// Related: envelope.go -- the client's name identifies the authenticated session

package fleet

import "strings"

// ValidDeviceKeyName reports whether a name fits one store key segment and
// can also be used in the client's configuration and held/version key templates.
func ValidDeviceKeyName(name string) bool {
	if name == "" {
		return false
	}
	if name == "." {
		return false
	}
	if strings.Contains(name, "/") {
		return false
	}
	if strings.Contains(name, "\\") {
		return false
	}
	if strings.Contains(name, "..") {
		return false
	}
	for i := range len(name) {
		ch := name[i]
		if ch <= 0x20 {
			return false
		}
		if ch >= 0x7f {
			return false
		}
	}
	return true
}
