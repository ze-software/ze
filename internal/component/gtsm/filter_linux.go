//go:build linux

// Design: docs/architecture/gtsm.md -- the ze_gtsm table an earlier process left
// Design: docs/architecture/firewall/table-ownership-and-shutdown-flush.md -- Rule 4, a stale table is claimed, then withdrawn
// Overview: gtsm.go -- clearEarlierFilter, the only caller

package gtsm

import (
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/google/nftables"
	"github.com/mdlayher/netlink"
	"golang.org/x/sys/unix"
)

// nftablesWait bounds the exchange with nftables, as the look of policy routing
// at its own table does.
const nftablesWait = 10 * time.Second

// kernelFilterHeld reports whether the kernel holds a ze_gtsm table. It asks
// nftables itself, because a firewall backend answers only once it is loaded,
// and a router with no GTSM session loads none. A kernel with no nftables holds
// no such table. Without CAP_NET_ADMIN nobody can tell, and the error is
// errFilterUnseen.
func kernelFilterHeld() (bool, error) {
	conn, err := nftables.New(nftables.WithSockOptions(func(c *netlink.Conn) error {
		return c.SetDeadline(time.Now().Add(nftablesWait))
	}))
	if err != nil {
		return false, fmt.Errorf("open nftables: %w", err)
	}
	tables, err := conn.ListTablesOfFamily(nftables.TableFamilyINet)
	if err != nil {
		if errors.Is(err, os.ErrPermission) {
			return false, errFilterUnseen
		}
		// The first is a kernel with no netfilter sockets. The other two are one
		// whose netfilter sockets have no nftables behind it.
		for _, absent := range []error{unix.EPROTONOSUPPORT, unix.EINVAL, unix.EOPNOTSUPP} {
			if errors.Is(err, absent) {
				return false, nil
			}
		}
		return false, fmt.Errorf("list the nftables tables: %w", err)
	}
	for _, table := range tables {
		if table.Name == filterTableName {
			return true, nil
		}
	}
	return false, nil
}
