// Design: docs/architecture/config/apply-ordering.md -- what somebody removed by hand counts as removed
// Related: operation.go -- unlessUndone and deviceHolds, which judge a failed write by a fresh read
// Related: config_apply.go -- the removals of an apply, and the undo of what it made
// Related: instance_place.go -- unlessAbsent, the same for a write to a device of an instance

package iface

import "errors"

// UnlistedHolder is a backend with devices that GetLink and ListInterfaces do not report. The
// VPP backend is one: its bridges are bridge domains, and those are no interfaces.
type UnlistedHolder interface {
	// HoldsUnlisted reports whether the backend has such a device with this name.
	HoldsUnlisted(name string) bool
}

// deviceGone reports whether the backend has no device with this name, from a fresh read.
func deviceGone(b Backend, name string) (bool, error) {
	if holder, ok := b.(UnlistedHolder); ok && holder.HoldsUnlisted(name) {
		return false, nil
	}
	exists, err := interfaceExists(b, name)
	if err != nil {
		return false, err
	}
	return !exists, nil
}

// takenAway judges err, the outcome of a removal. removed is true when the removal took
// something away, so its undo gives that back. A removal that failed because gone reports that
// nothing is there is no failure: somebody else was first, and the undo has nothing to give
// back. ErrStaleInterfaceIndex is never hidden: the cached index pointed at another interface
// and the refusal must reach the caller intact. Any other failure is answered as it is.
func takenAway(err error, gone func() (bool, error)) (removed bool, failure error) {
	if err == nil {
		return true, nil
	}
	if errors.Is(err, ErrStaleInterfaceIndex) {
		return false, err
	}
	return false, unlessUndone(err, gone)
}

// deleteDevice deletes the device name. See takenAway for what it answers. The kernel can delete a
// device and answer an error all the same, so one that was there right before the delete, and is
// gone after it, counts as deleted here: the undo makes it again.
func deleteDevice(b Backend, name string) (removed bool, err error) {
	gone, readErr := deviceGone(b, name)
	removed, err = takenAway(b.DeleteInterface(name), func() (bool, error) { return deviceGone(b, name) })
	if err != nil {
		return false, err
	}
	return removed || (readErr == nil && !gone), nil
}

// deleteIfThere is deleteDevice for a caller with nothing to give back, such as the undo of a
// creation.
func deleteIfThere(b Backend, name string) error {
	_, err := deleteDevice(b, name)
	return err
}

// removeAddress takes the address cidr from device. See takenAway for what it answers.
func removeAddress(b Backend, device, cidr string) (removed bool, err error) {
	return takenAway(b.RemoveAddress(device, cidr), func() (bool, error) {
		held, err := deviceHolds(b, device, cidr)
		if err != nil {
			return false, err
		}
		return !held, nil
	})
}

// removeAddressIfThere is removeAddress for a caller with nothing to give back.
func removeAddressIfThere(b Backend, device, cidr string) error {
	_, err := removeAddress(b, device, cidr)
	return err
}

// removeMirror takes the mirror from device. See takenAway for what it answers.
func removeMirror(b Backend, device string) (removed bool, err error) {
	return takenAway(b.RemoveMirror(device), func() (bool, error) { return deviceGone(b, device) })
}

// removeMirrorIfThere is removeMirror for a caller with nothing to give back.
func removeMirrorIfThere(b Backend, device string) error {
	_, err := removeMirror(b, device)
	return err
}

// releasePort takes port out of its bridge or bond with release. See takenAway for what it
// answers.
func releasePort(b Backend, port string, release func(port string) error) (removed bool, err error) {
	return takenAway(release(port), func() (bool, error) { return deviceGone(b, port) })
}

// portReturned judges err, the outcome of the undo that gives a port back to holder, a bridge or
// a bond. One that somebody deleted before the commit of cfg takes no port back. One that the
// commit itself deleted does, so the failure is answered.
func (cfg *ifaceConfig) portReturned(b Backend, holder string, err error) error {
	if cfg.held == nil {
		return err // Nobody read what was there before the commit.
	}
	if cfg.held.has(holder) {
		return err
	}
	return unlessUndone(err, func() (bool, error) { return deviceGone(b, holder) })
}
