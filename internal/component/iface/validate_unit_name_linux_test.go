//go:build linux

// Design: docs/features/interfaces.md -- Interface-name validation
// Related: validate_linux.go -- ValidateUnitName

package iface

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// TestValidateUnitNameHoldsOnlyTheEntryToTheKernelLength covers the name a DHCP
// client is started with.
//
// VALIDATES: <entry>.<vlan-id> is accepted when the entry's name is, up to the
// longest entry name and the highest VLAN id.
// PREVENTS: an entry bound by a selector losing DHCP on its VLAN because its
// logical name is longer than the kernel's own name for the device.
func TestValidateUnitNameHoldsOnlyTheEntryToTheKernelLength(t *testing.T) {
	for _, name := range []string{"eth0", "eth0.100", "wan-provider.100", "exactly15-chars.4094", "eth0.uplink"} {
		assert.NoError(t, ValidateUnitName(name), name)
	}
	for _, name := range []string{"", "sixteen-chars-ab", "sixteen-chars-ab.100", "wan-provider.4095", "wan-provider-x.0", "a/b.100", ".100"} {
		assert.Error(t, ValidateUnitName(name), name)
	}
}
