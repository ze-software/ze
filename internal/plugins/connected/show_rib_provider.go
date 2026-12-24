// Design: docs/architecture/rib/unified-locrib.md -- connected answers show rib connected as a protocol provider
// Related: cmd_show.go -- the builtin proxy of the hidden command the dispatcher forwards show rib connected to
// Related: register.go -- init registers the provider; commandDecls declares the hidden command
// Related: connected.go -- routeObserver, the connected prefixes and covering addresses the rows are built from

package connected

import (
	"cmp"
	"maps"
	"net/netip"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/redistevents"
	"github.com/ze-software/ze/internal/core/rib/ribrows"
	"github.com/ze-software/ze/internal/core/routingtable"
	connectedevents "github.com/ze-software/ze/internal/plugins/connected/events"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// cmdShowRIBProvider is the hidden command a `show rib` line selecting the
// protocol connected is forwarded to (`show rib connected`, `show rib | limit
// protocol connected`). Its YANG node carries ze:hidden, so no operator types
// or completes it, and the dispatcher refuses it typed with the canonical line
// as its fix.
const cmdShowRIBProvider = "show connected rib"

// ribProviderCommand is the command connected answers for as a protocol
// provider; its owner, sysrib, opened it to providers.
const ribProviderCommand = "show rib"

// ribProvider is the connected provider of show rib: keyed by the name
// connected registered with the redistribution protocol registry, answering
// through cmdShowRIBProvider, for the two families an interface address
// covers. It adds no `| limit` key and no view: show rib's shared keys and
// views answer every question a connected prefix is asked.
func ribProvider() command.ProtocolProvider {
	return command.ProtocolProvider{
		Command:       ribProviderCommand,
		Protocol:      redistevents.ProtocolName(connectedevents.ProtocolID),
		HiddenCommand: cmdShowRIBProvider,
		Families:      []string{family.IPv4Unicast.String(), family.IPv6Unicast.String()},
	}
}

// ribRow is one row of `show rib connected`: one address covering one
// connected prefix, with show rib's core keys and the address under
// attributes.
type ribRow = ribrows.Row[ribRowAttributes]

// ribRowAttributes holds the covering address of the row: the interface
// unit it sits on and the address itself. TableID is the route table of a named
// network instance, omitted for the main table.
type ribRowAttributes struct {
	Unit    int        `json:"unit"`
	Address netip.Addr `json:"address"`
	TableID uint32     `json:"table-id,omitempty"`
}

// executeCommand answers the commands this plugin serves: only the hidden
// command show rib connected is forwarded to. instance is the network instance
// the line names, the zero value for the bare command.
func (o *routeObserver) executeCommand(instance sdk.CommandInstance, name string, pipes []sdk.PipeOperation) (string, any, error) {
	if !strings.EqualFold(name, cmdShowRIBProvider) {
		return rpc.StatusError, "", opererr.New(
			"unknown command: "+name,
			"The connected plugin answers only the hidden command show rib connected is forwarded to.",
			"ze show rib connected",
		)
	}
	query, err := parseRIBProviderQuery(pipes)
	if err != nil {
		return rpc.StatusError, "", err
	}
	return rpc.StatusDone, ribrows.Answer(o.ribRows(&query, instance), &query), nil
}

// parseRIBProviderQuery reads the operations the dispatcher forwarded through
// show rib's own query, which refuses an operation, key or value it cannot
// read rather than read it as no narrowing.
func parseRIBProviderQuery(pipes []sdk.PipeOperation) (ribrows.Query, error) {
	var query ribrows.Query
	for _, op := range pipes {
		if err := query.Add(op.Name, op.Args); err != nil {
			return ribrows.Query{}, err
		}
	}
	return query, nil
}

// ribRows builds one row per covering address of each connected prefix the
// query keeps, the default instance first and then each named instance by its
// table number, IPv4 first in each, each family in prefix order, a prefix's addresses
// by device then address, so a prefix's rows are contiguous. A line that names
// an instance gets the rows of that instance's table alone.
//
// Every row is selected: the prefix's one Loc-RIB path is connected's choice,
// and which protocol's path the system RIB chose is bare show rib's answer.
// A connected path names no next hop, and the Loc-RIB ranks it at the
// distance configured for connected, so next-hop and distance are null. A
// prefix enters the Loc-RIB of its own table, so its table is the main table's
// name, or the name of its network instance beside attributes.table-id. The path carries one member per covering
// device, so a prefix covered on two or more devices carries that count in
// ecmp-paths on each of its rows. No row is hidden: connected hides no
// prefix, and the Loc-RIB import gate's verdict is bare show rib's answer.
func (o *routeObserver) ribRows(query *ribrows.Query, instance sdk.CommandInstance) []ribRow {
	o.mu.Lock()
	defer o.mu.Unlock()

	rows := make([]ribRow, 0, len(o.prefixes))
	if answersFor(instance, networkinstance.DefaultTableID) {
		rows = appendTableRows(rows, query, o.prefixes, ribRow{Table: ribrows.Text(routingtable.MainTableName)})
	}
	names := instanceNames()
	if instance.Name != "" {
		// A forked process holds no names, and the line has the one it needs.
		names[instance.TableID] = instance.Name
	}
	for _, table := range slices.Sorted(maps.Keys(o.members)) {
		if !answersFor(instance, table) {
			continue
		}
		// A table whose instance has no published name is told by its number.
		place := ribRow{Table: ribrows.Text(names[table]), TableID: table}
		place.Attributes.TableID = table
		rows = appendTableRows(rows, query, o.members[table], place)
	}
	return rows
}

// answersFor reports whether a line for instance lists the rows of table: the
// bare command lists every table.
func answersFor(instance sdk.CommandInstance, table uint32) bool {
	if instance.Name == "" {
		return true
	}
	return instance.TableID == table
}

// instanceNames answers the name of each named network instance by its route table.
// It is empty in a forked process, which holds no registry.
func instanceNames() map[uint32]string {
	named := networkinstance.GetRegistry().Named()
	names := make(map[uint32]string, len(named))
	for i := range named {
		names[named[i].TableID] = named[i].Name
	}
	return names
}

// appendTableRows appends the rows of one route table that the query keeps. place
// carries what every row of that table says about it.
func appendTableRows(rows []ribRow, query *ribrows.Query, set prefixSet, place ribRow) []ribRow {
	prefixes := slices.SortedFunc(maps.Keys(set), compareConnectedPrefixes)
	for _, prefix := range prefixes {
		covering := set[prefix]
		addresses := make([]connectedAddr, 0, len(covering))
		devices := make([]string, 0, len(covering))
		for address := range covering {
			addresses = append(addresses, address)
			devices = append(devices, address.device())
		}
		slices.SortFunc(addresses, compareCoveringAddresses)
		slices.Sort(devices)
		devices = slices.Compact(devices)

		row := place
		row.Prefix = prefix
		row.Family = familyOf(prefix)
		row.Protocol = pluginName
		row.Selected = true
		if len(devices) >= 2 {
			row.ECMPPaths = ribrows.MemberCount(len(devices))
		}
		for _, address := range addresses {
			addressRow := row
			addressRow.Interface = ribrows.Text(address.device())
			addressRow.Attributes.Unit = address.unit
			addressRow.Attributes.Address = address.address
			if query.Keeps(&addressRow.Core) {
				rows = append(rows, addressRow)
			}
		}
	}
	return rows
}

// compareConnectedPrefixes orders the prefixes IPv4 first, then by address,
// then by length.
func compareConnectedPrefixes(a, b netip.Prefix) int {
	if a.Addr().Is4() != b.Addr().Is4() {
		if a.Addr().Is4() {
			return -1
		}
		return 1
	}
	if c := a.Addr().Compare(b.Addr()); c != 0 {
		return c
	}
	return cmp.Compare(a.Bits(), b.Bits())
}

// compareCoveringAddresses orders a prefix's covering addresses by device,
// then by address.
func compareCoveringAddresses(a, b connectedAddr) int {
	if c := cmp.Compare(a.device(), b.device()); c != 0 {
		return c
	}
	return a.address.Compare(b.address)
}
