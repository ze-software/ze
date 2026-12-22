// Design: docs/architecture/core-design.md -- kernel route redistribution
// Related: maintable_linux.go -- ipv6AddressRemoved, under test
// Related: maintable_deliver_linux_test.go -- readingTable, tell
//
// It carries the integration tag because it writes skipNotifySetting, which the
// kernel shows only to the initial user namespace.

//go:build integration && linux

package routewatch

import (
	"os"
	"testing"

	"github.com/stretchr/testify/require"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/test/userns"
)

// VALIDATES: the removal of an IPv6 address tells of IPv6 losses, and marks an IPv6
// read under way, while the kernel hides the routes dropped with a link. It tells of
// nothing otherwise, also when only the losses of nexthop objects are hidden.
// PREVENTS: the routes of a link whose disable_ipv6 became 1 staying announced, and
// an IPv6 read for each expired address of an ordinary router.
func TestIntegration_IPv6AddressRemovalTellsOfHiddenLosses(t *testing.T) {
	if !userns.EnterAsRoot(t) {
		return
	}
	for _, tc := range []struct {
		skipNotify, compatMode string
		linkChanges            int
	}{
		{"0", "1", 0},
		{"0", "0", 0},
		{"1", "1", 1},
	} {
		require.NoError(t, os.WriteFile("/proc/sys/net/"+skipNotifySetting, []byte(tc.skipNotify), 0o600))
		require.NoError(t, os.WriteFile("/proc/sys/net/ipv4/nexthop_compat_mode", []byte(tc.compatMode), 0o600))
		table := readingTable(true)
		address := make([]byte, unix.SizeofIfAddrmsg)
		address[0] = unix.AF_INET6
		var got tableRecorder
		tell(t, table, &got, unix.RTM_DELADDR, 0, address)
		require.Equal(t, tc.linkChanges, got.linkChanges, tc)
		require.Equal(t, tc.linkChanges > 0, got.hiddenIPv6, tc)
		require.Equal(t, tc.linkChanges > 0, table.read.mayMiss, tc)
	}
}
