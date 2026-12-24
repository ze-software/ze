// Design: docs/architecture/rib/unified-locrib.md -- `| limit table` names a route table, and a row can have its number alone
// Related: query.go -- the `| limit table` and `| limit table-id` keys the rows are narrowed by
// Related: row.go -- tableIDOf, the number `| limit table-id` compares

package ribrows

import (
	"strings"

	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/routingtable"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// TableNumber answers the kernel number of the route table that name names in
// `| limit table`, and false for a name nothing has: `default` for the main
// table, a network instance, or a routing table of the running configuration.
// An instance and a routing table can have one name. The instance then wins,
// because the Loc-RIB holds no route of a routing table.
//
// It reads the registries of this process, so only the daemon can answer for a
// configured name: a forked plugin holds none. Safe for concurrent use.
func TableNumber(name string) (uint32, bool) {
	// The registry of the routing tables reads an omitted name as the main table.
	if name == "" {
		return 0, false
	}
	instances := networkinstance.GetRegistry().Instances()
	for i := range instances {
		if instances[i].Name == name {
			return instances[i].TableID, true
		}
	}
	number, err := routingtable.GetRegistry().Resolve(name)
	if err != nil {
		return 0, false
	}
	return number, true
}

// NumberedTable answers the arguments of one pipe operation, with
// `| limit table <name>` turned into `| limit table-id <number>`. The arguments
// of every other operation come back unchanged. A daemon proxy calls it for a
// producer whose rows can have the number of their table and no name, so the
// name selects the same rows in either placement of that producer.
//
// The dispatcher accepted the name with TableNumber, so a name that nothing has
// here is refused, never handed on to select no row.
func NumberedTable(operation string, args []string) ([]string, error) {
	if !strings.EqualFold(operation, OperationLimit) {
		return args, nil
	}
	if len(args) != 2 {
		return args, nil
	}
	if !strings.EqualFold(args[0], KeyTable) {
		return args, nil
	}
	number, known := TableNumber(args[1])
	if !known {
		return nil, unjudgedValue(KeyTable, args[1], limitFix(KeyTable))
	}
	return []string{KeyTableID, textbuf.StringUint32(number)}, nil
}
