// Design: docs/architecture/policyroute/policy-routing.md -- the direct look at ze_pr
// Related: left.go -- the only caller; every install goes through the firewall registry

package policyroute

import (
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/google/nftables"
	"github.com/mdlayher/netlink"
	"golang.org/x/sys/unix"
)

// nftablesWait bounds one exchange with nftables, as for the table ze_iface_rpf.
const nftablesWait = 10 * time.Second

func openNftables() (*nftables.Conn, error) {
	conn, err := nftables.New(nftables.WithSockOptions(func(c *netlink.Conn) error {
		return c.SetDeadline(time.Now().Add(nftablesWait))
	}))
	if err != nil {
		return nil, fmt.Errorf("open nftables: %w", err)
	}
	return conn, nil
}

// policyTableHeld asks for ze_pr. A kernel with no nftables holds no such table.
func (rm *linuxRuleManager) policyTableHeld() (bool, error) {
	conn, err := openNftables()
	if err != nil {
		return false, err
	}
	tables, err := conn.ListTablesOfFamily(nftables.TableFamilyINet)
	if err != nil {
		if errors.Is(err, os.ErrPermission) {
			return false, errTableUnseen
		}
		// The first is a kernel with no netfilter netlink. The other two are one whose
		// netfilter netlink has no nftables behind it.
		for _, absent := range []error{unix.EPROTONOSUPPORT, unix.EINVAL, unix.EOPNOTSUPP} {
			if errors.Is(err, absent) {
				return false, nil
			}
		}
		return false, fmt.Errorf("list the nftables tables: %w", err)
	}
	for _, table := range tables {
		if table.Name == policyRoutingTable {
			return true, nil
		}
	}
	return false, nil
}

// deletePolicyTable deletes ze_pr. One that is gone already answers nil.
func (rm *linuxRuleManager) deletePolicyTable() error {
	conn, err := openNftables()
	if err != nil {
		return err
	}
	conn.DelTable(&nftables.Table{Family: nftables.TableFamilyINet, Name: policyRoutingTable})
	if err := conn.Flush(); err != nil && !errors.Is(err, unix.ENOENT) {
		return fmt.Errorf("delete the nftables table %s: %w", policyRoutingTable, err)
	}
	return nil
}
