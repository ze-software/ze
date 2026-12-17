// Design: docs/architecture/rib/unified-locrib.md -- connected answers show rib connected as a protocol provider
// Related: cmd_show.go -- the builtin proxy of the hidden command the dispatcher forwards show rib connected to
// Related: register.go -- init registers the provider; commandDecls declares the hidden command
// Related: connected.go -- routeObserver, the connected prefixes and covering addresses the rows are built from

package connected

import (
	"cmp"
	"net/netip"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/core/family"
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
// unit it sits on and the address itself.
type ribRowAttributes struct {
	Unit    int        `json:"unit"`
	Address netip.Addr `json:"address"`
}

// executeCommand answers the commands this plugin serves: only the hidden
// command show rib connected is forwarded to.
func (o *routeObserver) executeCommand(name string, pipes []sdk.PipeOperation) (string, any, error) {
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
	return rpc.StatusDone, ribrows.Answer(o.ribRows(&query), &query), nil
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
// query keeps, IPv4 first, each family in prefix order, a prefix's addresses
// by device then address, so a prefix's rows are contiguous.
//
// Every row is selected: the prefix's one Loc-RIB path is connected's choice,
// and which protocol's path the system RIB chose is bare show rib's answer.
// A connected path names no next hop, and the Loc-RIB ranks it at the
// distance configured for connected, so next-hop and distance are null. Every
// connected prefix enters the Loc-RIB, which holds the main table only, so its
// table is the main table's name. The path carries one member per covering
// device, so a prefix covered on two or more devices carries that count in
// ecmp-paths on each of its rows. No row is hidden: connected hides no
// prefix, and the Loc-RIB import gate's verdict is bare show rib's answer.
func (o *routeObserver) ribRows(query *ribrows.Query) []ribRow {
	o.mu.Lock()
	defer o.mu.Unlock()

	prefixes := make([]netip.Prefix, 0, len(o.prefixes))
	for prefix := range o.prefixes {
		prefixes = append(prefixes, prefix)
	}
	slices.SortFunc(prefixes, compareConnectedPrefixes)

	rows := make([]ribRow, 0, len(prefixes))
	for _, prefix := range prefixes {
		covering := o.prefixes[prefix]
		addresses := make([]connectedAddr, 0, len(covering))
		devices := make([]string, 0, len(covering))
		for address := range covering {
			addresses = append(addresses, address)
			devices = append(devices, address.device())
		}
		slices.SortFunc(addresses, compareCoveringAddresses)
		slices.Sort(devices)
		devices = slices.Compact(devices)

		row := ribRow{
			Prefix:   prefix,
			Family:   familyOf(prefix),
			Protocol: pluginName,
			Selected: true,
			Table:    ribrows.Text(routingtable.MainTableName),
		}
		if len(devices) >= 2 {
			row.ECMPPaths = ribrows.MemberCount(len(devices))
		}
		for _, address := range addresses {
			addressRow := row
			addressRow.Interface = ribrows.Text(address.device())
			addressRow.Attributes = ribRowAttributes{Unit: address.unit, Address: address.address}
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
