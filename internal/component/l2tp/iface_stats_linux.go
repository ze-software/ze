// Design: docs/architecture/l2tp/bng-1-radius-attributes.md -- idle timeout traffic detection
//go:build linux

package l2tp

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
)

// errIfaceUnnamed is the read error of a session that has no PPP interface
// name to read the counter of.
var errIfaceUnnamed = errors.New("the session has no PPP interface name")

// ReadIfaceRXBytes answers the current RX byte counter of the named
// interface, read from /sys/class/net/<iface>/statistics/rx_bytes. It answers
// an error when the counter cannot be read (interface gone, no such name,
// permission, unparsable content): a counter it could not read is never
// answered as a zero reading, because the idle timer would read a zero as no
// traffic. Safe for concurrent use.
func ReadIfaceRXBytes(iface string) (uint64, error) {
	if iface == "" {
		return 0, errIfaceUnnamed
	}
	path := "/sys/class/net/" + iface + "/statistics/rx_bytes"
	data, err := os.ReadFile(path) //nolint:gosec // fixed /sys/class/net base plus a kernel interface name; read-only sysfs
	if err != nil {
		return 0, err
	}
	rx, err := strconv.ParseUint(strings.TrimSpace(string(data)), 10, 64)
	if err != nil {
		return 0, fmt.Errorf("%s: %w", path, err)
	}
	return rx, nil
}
