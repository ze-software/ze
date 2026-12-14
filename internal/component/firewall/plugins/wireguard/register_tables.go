// Design: docs/architecture/firewall/table-ownership-and-shutdown-flush.md -- Rule 2b, a producer's table name is reserved
// Related: table.go -- tableName constant
// Related: register.go -- RegisterTables("firewall-wireguard")

package wireguard

import "github.com/ze-software/ze/internal/component/firewall"

// init reserves this producer's firewall table name so no other owner and no
// operator table can share it. The owner MUST match the one passed to
// firewall.RegisterTables.
//
//nolint:gochecknoinits // registration: a reservation is declared from init, before any RegisterTables
func init() {
	firewall.MustReserveTableNames(tableOwner, firewall.TableControl{
		Plugin:  "firewall-wireguard plugin",
		Decides: "the allow-from and deny-from source access lists on interface wireguard entries",
		Command: "show firewall ruleset | limit name wireguard_source_access",
	}, tableName)
}
