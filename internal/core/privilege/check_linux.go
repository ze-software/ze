// Design: docs/architecture/system-architecture.md -- daemon privilege checking
// Overview: drop.go -- privilege package
// Related: capabilities.go -- DaemonCapabilities, the set this inventories
// Related: drop_caps.go -- parseStatusCapabilities, shared /proc/self/status parser

//go:build linux

package privilege

import "os"

// CheckPrivileges answers the generic capability inventory: the capabilities of
// DaemonCapabilities this process's effective set lacks, in the set's order, or
// the error that kept it from reading the set. A missing capability is not a
// problem by itself, since a config that uses nothing it serves runs without
// it: each feature that needs one checks for it and reports its own impact.
// A root process is read like any other, because root can run with a reduced
// set (a container, a unit's CapabilityBoundingSet=).
func CheckPrivileges() ([]Capability, error) {
	eff, err := effectiveCapabilities()
	if err != nil {
		return nil, err
	}
	var missing []Capability
	for _, c := range daemonCapabilities {
		if eff&(1<<c.Bit) == 0 {
			missing = append(missing, c)
		}
	}
	return missing, nil
}

// readStatusCapabilities reads this process's five capability sets from
// /proc/self/status.
func readStatusCapabilities() (statusCapabilities, error) {
	data, err := os.ReadFile(selfStatusPath)
	if err != nil {
		return statusCapabilities{}, err
	}
	return parseStatusCapabilities(data)
}

// effectiveCapabilities reads this process's effective capability set from
// /proc/self/status, one bit per Capability.Bit.
func effectiveCapabilities() (uint64, error) {
	caps, err := readStatusCapabilities()
	if err != nil {
		return 0, err
	}
	return caps.eff, nil
}
