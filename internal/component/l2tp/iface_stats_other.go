// Design: docs/architecture/l2tp/bng-1-radius-attributes.md -- idle timeout traffic detection
//go:build !linux

package l2tp

import "errors"

// errIfaceStatsUnsupported is the read error on a platform with no Linux
// sysfs interface statistics.
var errIfaceStatsUnsupported = errors.New("interface receive counters are read from Linux sysfs, which this platform does not have")

// ReadIfaceRXBytes answers an error on non-Linux platforms, which have no
// sysfs interface statistics: the idle timer then keeps the session up and
// reports the counter it cannot read, rather than reading a zero as idle.
func ReadIfaceRXBytes(_ string) (uint64, error) {
	return 0, errIfaceStatsUnsupported
}
