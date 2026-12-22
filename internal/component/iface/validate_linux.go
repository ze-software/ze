// Design: docs/features/interfaces.md -- Linux-specific bounds (VLAN / MTU)

//go:build linux

package iface

import (
	"fmt"
	"strconv"
	"strings"
)

// VLAN ID range per IEEE 802.1Q.
const (
	minVLANID = 1
	maxVLANID = 4094
)

// MTU limits. 68 is the minimum for IPv4 (RFC 791). 16000 is a practical
// upper bound for common virtual/physical NICs (jumbo frames).
const (
	minMTU = 68
	maxMTU = 16000
)

func validateVLANID(id int) error {
	if id < minVLANID || id > maxVLANID {
		return fmt.Errorf("iface: vlan id %d not in [%d, %d]", id, minVLANID, maxVLANID)
	}
	return nil
}

func validateMTU(mtu int) error {
	if mtu < minMTU || mtu > maxMTU {
		return fmt.Errorf("iface: mtu %d not in [%d, %d]", mtu, minMTU, maxMTU)
	}
	return nil
}

// ValidateUnitName checks the logical name of the device a unit configures: an
// entry's name, or <entry>.<vlan-id> for a VLAN unit. Only the entry's name is
// held to the kernel's length. The VLAN's kernel device is named after the
// device the entry's selector chose, so a logical name longer than the kernel
// allows can name a valid device; the kernel refuses the device when it is not.
func ValidateUnitName(name string) error {
	entry, vlan, dotted := strings.CutLast(name, ".")
	if !dotted {
		return ValidateIfaceName(name)
	}
	id, err := strconv.Atoi(vlan)
	if err != nil {
		// The dot is part of an entry's own name.
		return ValidateIfaceName(name)
	}
	if err := validateVLANID(id); err != nil {
		return ValidateIfaceName(name)
	}
	return ValidateIfaceName(entry)
}
