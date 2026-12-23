// Design: docs/architecture/firewall/table-ownership-and-shutdown-flush.md -- Rule 2b, a producer's table name is reserved
// Related: apply.go -- tableOwner, the owner that applies the table

package flowspecfirewall

import "github.com/ze-software/ze/internal/component/firewall"

// init reserves this producer's firewall table names, so no other owner and no
// operator table can share them: ApplyAll would merge the two into one kernel
// table. The owner MUST be the one this package passes to RegisterTables, or
// its own registration is refused.
//
//nolint:gochecknoinits // registration: a reservation is declared from init, before any RegisterTables
func init() {
	firewall.MustReserveTableNames("flowspec", firewall.TableControl{
		Plugin: "flowspec-firewall plugin",
		Decides: "the BGP FlowSpec routes Ze selected: each rule leaves the kernel when the peer " +
			"that sent its route withdraws it",
		Command: "show rib bgp | limit family ipv4/flow | best",
	}, tableName)
}
