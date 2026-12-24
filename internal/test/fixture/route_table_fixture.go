// Design: docs/architecture/forked-route-install.md -- one prefix in two route tables, from a plugin to the kernel
// Related: register_route_table.go -- the fixture names this file serves
// Related: route_table_plugin.go -- the plugin that writes the table on the wire

package fixture

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/iprule"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	// routeTableInstance is a table of the range reserved for network
	// instances, the second table every scenario uses.
	routeTableInstance uint32 = 1001
	// routeTableUnused is a valid table number no scenario installs into.
	routeTableUnused uint32 = 1002

	routeTablePrefix       = "198.18.77.0/24"
	routeTableMainLink     = "zevrft0"
	routeTableMainGateway  = "192.0.2.1"
	routeTableOtherLink    = "zevrft1"
	routeTableOtherGateway = "198.51.100.1"
	routeTableSysRIBOwner  = "sysrib-owner"
	routeTablePlugName     = "route-table"
	ipKeywordTable         = "table" // The word iproute2 writes before a table number.
	routeTablePollAttempts = 60
	routeTablePollDelay    = 250 * time.Millisecond

	// The process modes `show system subsystem list` answers.
	routeTableModeInternal = "internal"
	routeTableModeExternal = "external"
)

// tableWord is a table number as a command or a refusal spells it.
func tableWord(table uint32) string {
	var word textbuf.Buffer
	return word.Uint32(table).String()
}

// showTableCommand is the command that lists one table by its number.
func showTableCommand(table uint32) string {
	var line textbuf.Buffer
	return line.Str(cmdShowRIB).Str(" | limit table-id ").Uint32(table).String()
}

// routeInTable is routeTablePrefix as a plugin offers it in table, through
// gateway on link.
func routeInTable(table uint32, gateway, link string) tableRoute {
	return tableRoute{
		Protocol: namespaceBGP, AFI: 1, SAFI: 1, Prefix: routeTablePrefix,
		TableID: table, NextHop: gateway, Interface: link,
	}
}

// routeTableDriver implements `le test fixture plugin/fib-vrf-table
// internal|external`: the argument is the process mode the system RIB MUST run
// in.
func routeTableDriver(ctx context.Context, args []string) error {
	mode, err := sysRIBModeArg("plugin/fib-vrf-table", args)
	if err != nil {
		return err
	}
	return runRouteTablePlugin(ctx, func(ctx context.Context, p routeTablePlugin) error {
		if err := requireSysRIBMode(ctx, p, mode); err != nil {
			return err
		}
		return routeTableScenario(ctx, p)
	})
}

// sysRIBModeArg reads the one argument of the fixture called name: the process
// mode the system RIB MUST run in.
func sysRIBModeArg(name string, args []string) (string, error) {
	if len(args) != 1 {
		return "", fmt.Errorf("%s takes the system RIB's process mode: internal or external", name)
	}
	mode := args[0]
	if mode != routeTableModeInternal && mode != routeTableModeExternal {
		return "", fmt.Errorf("%s: unknown process mode %q", name, mode)
	}
	return mode, nil
}

// requireSysRIBMode refuses a run whose system RIB is not where the test says
// it is: the forked twin would otherwise prove the internal path twice.
func requireSysRIBMode(ctx context.Context, p routeTablePlugin, mode string) error {
	data, err := p.command(ctx, "show system subsystem list")
	if err != nil {
		return err
	}
	var answer struct {
		Subsystems []struct {
			Name string `json:"name"`
			Mode string `json:"process-mode"`
		} `json:"subsystems"`
	}
	if err := decode02(data, &answer); err != nil {
		return fmt.Errorf("decode the subsystem list: %w", err)
	}
	for _, subsystem := range answer.Subsystems {
		if subsystem.Name != routeTableSysRIBOwner {
			continue
		}
		if subsystem.Mode != mode {
			return fmt.Errorf("the system RIB runs %s, want %s", subsystem.Mode, mode)
		}
		return importSay("the system RIB runs " + mode)
	}
	return fmt.Errorf("no subsystem is named %s: %s", routeTableSysRIBOwner, data)
}

func routeTableScenario(ctx context.Context, p routeTablePlugin) error {
	cleanup, err := routeTableLinks(ctx)
	if err != nil {
		return err
	}
	defer cleanup()

	main := routeInTable(networkinstance.DefaultTableID, routeTableMainGateway, routeTableMainLink)
	other := routeInTable(routeTableInstance, routeTableOtherGateway, routeTableOtherLink)
	mainOnly := map[uint32]string{networkinstance.DefaultTableID: routeTableMainLink}
	both := map[uint32]string{
		networkinstance.DefaultTableID: routeTableMainLink,
		routeTableInstance:             routeTableOtherLink,
	}

	// The control: with one table the route reaches the kernel, so a later
	// failure is about the second table and not about the devices or the plugin.
	if err := p.install(ctx, main); err != nil {
		return err
	}
	if err := awaitKernelTables(ctx, mainOnly); err != nil {
		return err
	}
	if err := importSay("control: the main-table route is in kernel table 254"); err != nil {
		return err
	}

	if err := p.install(ctx, other); err != nil {
		return err
	}
	if err := awaitKernelTables(ctx, both); err != nil {
		return err
	}
	if err := importSay("the kernel holds the prefix in tables 254 and 1001, each through its own device"); err != nil {
		return err
	}
	if err := requireShownTables(ctx, p); err != nil {
		return err
	}
	if err := importSay("show rib answers one table and counts the others"); err != nil {
		return err
	}

	if err := p.remove(ctx, other); err != nil {
		return err
	}
	if err := awaitKernelTables(ctx, mainOnly); err != nil {
		return err
	}
	if err := requireShownRoute(ctx, p, cmdShowRIB, shownRoute{link: routeTableMainLink, named: true}, 0); err != nil {
		return err
	}
	if err := requireEmptiedTable(ctx, p); err != nil {
		return err
	}
	return importSay("withdrawing the table 1001 route left the main-table route in place")
}

// routeTableLinks creates one dummy device per table, each holding the network
// its table's gateway is in, and answers the function that removes them.
func routeTableLinks(ctx context.Context) (func(), error) {
	return addDummyLinks(ctx, routeTableGatewayLinks)
}

// dummyLink is one dummy device and the address it holds.
type dummyLink struct{ name, address string }

// routeTableGatewayLinks are the devices of routeTableLinks.
var routeTableGatewayLinks = []dummyLink{
	{routeTableMainLink, "192.0.2.254/24"},
	{routeTableOtherLink, "198.51.100.254/24"},
}

// removeDummyLinks deletes the devices of links that exist. The kernel drops
// their routes with them.
func removeDummyLinks(links []dummyLink) {
	for _, link := range links {
		_, _, _ = runCommand08(context.Background(), false, "ip", "link", "del", link.name) //nolint:errcheck // best-effort cleanup
	}
}

// addDummyLinks creates links, in place of any device of the same name, and
// answers the function that removes them.
func addDummyLinks(ctx context.Context, links []dummyLink) (func(), error) {
	cleanup := func() { removeDummyLinks(links) }
	cleanup()
	for _, link := range links {
		for _, args := range [][]string{
			{"link", argAdd, link.name, fieldType, "dummy"},
			{"addr", argAdd, link.address, "dev", link.name},
			{"link", "set", link.name, "up"},
		} {
			if _, _, err := runCommand08(ctx, true, "ip", args...); err != nil {
				cleanup()
				return nil, err
			}
		}
	}
	return cleanup, nil
}

// kernelTables reads every kernel route for prefix and answers the route lines
// by table. `ip` leaves the table out of a line only for the main table.
func kernelTables(ctx context.Context, prefix string) (map[uint32][]string, error) {
	family := "-4"
	if strings.Contains(prefix, ":") {
		family = "-6"
	}
	output, err := netfilterCommandOutput(ctx, "ip", family, "-N", "route", "show", ipKeywordTable, "all", "exact", prefix)
	if err != nil {
		return nil, fmt.Errorf("list the kernel routes of %s: %w", prefix, err)
	}
	tables := make(map[uint32][]string)
	for line := range strings.SplitSeq(output, "\n") {
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		table := networkinstance.DefaultTableID
		for i, field := range fields[:len(fields)-1] {
			if field != ipKeywordTable {
				continue
			}
			number, err := strconv.ParseUint(fields[i+1], 10, 32)
			if err != nil {
				return nil, fmt.Errorf("read the table of the kernel route %q: %w", line, err)
			}
			table = uint32(number)
		}
		tables[table] = append(tables[table], strings.Join(fields, " ")+" ")
	}
	return tables, nil
}

// awaitKernelTables waits until the kernel holds routeTablePrefix in exactly
// the tables want names, once in each, as Ze's route through the device given.
func awaitKernelTables(ctx context.Context, want map[uint32]string) error {
	return awaitKernelPrefix(ctx, routeTablePrefix, func(tables map[uint32][]string) error {
		return checkKernelTables(tables, want)
	})
}

// awaitKernelPrefix waits until check accepts the kernel routes of prefix.
func awaitKernelPrefix(ctx context.Context, prefix string, check func(map[uint32][]string) error) error {
	var last error
	if Poll(ctx, routeTablePollAttempts, routeTablePollDelay, func() bool {
		tables, err := kernelTables(ctx, prefix)
		if err != nil {
			last = err
			return false
		}
		last = check(tables)
		return last == nil
	}) {
		return nil
	}
	return fmt.Errorf("the kernel never held %s in the tables expected: %w", prefix, last)
}

func checkKernelTables(tables map[uint32][]string, want map[uint32]string) error {
	if len(tables) != len(want) {
		return fmt.Errorf("found it in %d tables, want %d: %v", len(tables), len(want), tables)
	}
	for table, link := range want {
		routes := tables[table]
		if len(routes) != 1 {
			return fmt.Errorf("table %d holds %d routes, want 1: %v", table, len(routes), tables)
		}
		for _, word := range []string{"dev " + link + " ", "proto 250 "} {
			if !strings.Contains(routes[0], word) {
				return fmt.Errorf("the route of table %d is %q, want %q in it", table, routes[0], word)
			}
		}
	}
	return nil
}

// tableAnswer is what a scenario reads of a `show rib` answer.
type tableAnswer struct {
	Routes []tableRow `json:"routes"`
	// OtherTables is nil when the answer carries no such counter.
	OtherTables *int `json:"other-tables-total"`
}

type tableRow struct {
	Prefix     string  `json:"prefix"`
	Interface  *string `json:"interface"`
	Table      *string `json:"table"`
	Selected   bool    `json:"selected"`
	Attributes struct {
		TableID *uint32 `json:"table-id"`
	} `json:"attributes"`
}

func showTable(ctx context.Context, p routeTablePlugin, line string) (tableAnswer, error) {
	var answer tableAnswer
	data, err := p.command(ctx, line)
	if err != nil {
		return answer, err
	}
	if err := decode02(data, &answer); err != nil {
		return answer, fmt.Errorf("decode the answer of %s: %w", line, err)
	}
	if answer.Routes == nil {
		return answer, fmt.Errorf("%s answered no routes list: %s", line, data)
	}
	return answer, nil
}

// shownRoute is the row a `show rib` line must give for routeTablePrefix. named
// says the table is main, whose row holds the name "default". Any other table
// has no name yet, so its row holds the number alone.
type shownRoute struct {
	link  string
	named bool
}

// requireShownRoute checks that line lists routeTablePrefix once, as want, and
// counts otherTables tables beside the one it lists.
func requireShownRoute(ctx context.Context, p routeTablePlugin, line string, want shownRoute, otherTables int) error {
	answer, err := showTable(ctx, p, line)
	if err != nil {
		return err
	}
	var rows []tableRow
	for i := range answer.Routes {
		if answer.Routes[i].Prefix == routeTablePrefix {
			rows = append(rows, answer.Routes[i])
		}
	}
	if len(rows) != 1 {
		return fmt.Errorf("%s lists %s %d times, want once", line, routeTablePrefix, len(rows))
	}
	if err := checkShownRow(&rows[0], want); err != nil {
		return fmt.Errorf("%s: %w", line, err)
	}
	return requireOtherTables(line, &answer, otherTables)
}

// requireOtherTables checks that the answer of line counts want tables beside
// the one it lists.
func requireOtherTables(line string, answer *tableAnswer, want int) error {
	if answer.OtherTables == nil {
		return fmt.Errorf("%s carries no other-tables-total", line)
	}
	if *answer.OtherTables != want {
		return fmt.Errorf("%s counts %d other tables, want %d", line, *answer.OtherTables, want)
	}
	return nil
}

// requireEmptiedTable checks that `show rib | limit table-id 1001` is still
// accepted once table 1001 lost its last route, lists no route for
// routeTablePrefix, and counts the main table as the one other table.
//
// MUTATION: in the system RIB, leave a store with no route out of the known
// table numbers; the command is refused.
// MUTATION: count the listed table in place of the others; 0 is not 1.
func requireEmptiedTable(ctx context.Context, p routeTablePlugin) error {
	line := showTableCommand(routeTableInstance)
	answer, err := showTable(ctx, p, line)
	if err != nil {
		return err
	}
	for i := range answer.Routes {
		if answer.Routes[i].Prefix == routeTablePrefix {
			return fmt.Errorf("%s still lists %s after its withdrawal", line, routeTablePrefix)
		}
	}
	return requireOtherTables(line, &answer, 1)
}

func checkShownRow(row *tableRow, want shownRoute) error {
	if !row.Selected {
		return errors.New("the route is not selected")
	}
	if row.Interface == nil {
		return errors.New("the route has no interface")
	}
	if *row.Interface != want.link {
		return fmt.Errorf("the route leaves through %s, want %s", *row.Interface, want.link)
	}
	if want.named {
		if row.Table == nil {
			return errors.New("the main table's row names no table")
		}
		if *row.Table != networkinstance.DefaultName {
			return fmt.Errorf("the main table's row names table %q", *row.Table)
		}
		return nil
	}
	if row.Table != nil {
		return fmt.Errorf("a table with no name is shown as %q", *row.Table)
	}
	if row.Attributes.TableID == nil {
		return errors.New("the row of a table with no name carries no table-id")
	}
	if *row.Attributes.TableID != routeTableInstance {
		return fmt.Errorf("the row carries table-id %d, want %d", *row.Attributes.TableID, routeTableInstance)
	}
	return nil
}

// requireShownTables checks every way `show rib` selects a table while tables
// 254 and 1001 hold the prefix. `| limit table` takes a name, so it refuses the
// number 1001 that `| limit table-id` takes.
//
// MUTATION: let the check of a routing table name accept one the registry does
// not hold; `| limit table 1001` is then accepted.
func requireShownTables(ctx context.Context, p routeTablePlugin) error {
	main := shownRoute{link: routeTableMainLink, named: true}
	other := shownRoute{link: routeTableOtherLink}
	for _, view := range []struct {
		line string
		want shownRoute
	}{
		{cmdShowRIB, main},
		{cmdShowRIB + " | limit table default", main},
		{showTableCommand(networkinstance.DefaultTableID), main},
		{showTableCommand(routeTableInstance), other},
	} {
		if err := requireShownRoute(ctx, p, view.line, view.want, 1); err != nil {
			return err
		}
	}
	if err := requireRouteTableRefusal(func() error {
		_, err := p.command(ctx, showTableCommand(routeTableUnused))
		return err
	}, "a table that does not exist",
		tableWord(routeTableUnused), tableWord(networkinstance.DefaultTableID), tableWord(routeTableInstance)); err != nil {
		return err
	}
	number := tableWord(routeTableInstance)
	return requireRouteTableRefusal(func() error {
		_, err := p.command(ctx, cmdShowRIB+" | limit table "+number)
		return err
	}, "a table number where `| limit table` takes a name",
		"unknown routing table "+number, "A routing table is default, the kernel main table")
}

// requireRouteTableRefusal runs call and requires the daemon to refuse it with a message
// that holds every one of words.
func requireRouteTableRefusal(call func() error, subject string, words ...string) error {
	err := call()
	if err == nil {
		return fmt.Errorf("the daemon accepted %s", subject)
	}
	for _, word := range words {
		if !strings.Contains(err.Error(), word) {
			return fmt.Errorf("the refusal of %s does not say %q: %w", subject, word, err)
		}
	}
	return nil
}

const (
	noTableControlPrefix = "198.18.78.0/24"
	noTableGoodPrefix    = "198.18.79.0/24"
	noTableBadPrefix     = "198.18.80.0/24"
	noTableFencePrefix   = "198.18.81.0/24"
)

// noTableDriver implements `le test fixture plugin/route-install-no-table`.
func noTableDriver(ctx context.Context, args []string) error {
	if len(args) != 0 {
		return errors.New("plugin/route-install-no-table takes no arguments")
	}
	return runRouteTablePlugin(ctx, noTableScenario)
}

// noTableRoute is a route for prefix that names table, or none when it is 0.
func noTableRoute(prefix string, table uint32) tableRoute {
	return tableRoute{
		Protocol: namespaceBGP, AFI: 1, SAFI: 1, Prefix: prefix,
		TableID: table, NextHop: routeTableMainGateway,
	}
}

func noTableScenario(ctx context.Context, p routeTablePlugin) error {
	control := noTableRoute(noTableControlPrefix, networkinstance.DefaultTableID)
	good := noTableRoute(noTableGoodPrefix, networkinstance.DefaultTableID)

	// The control: a batch whose entry names the main table is applied.
	if err := p.install(ctx, control); err != nil {
		return err
	}
	if err := awaitShown(ctx, p, noTableControlPrefix); err != nil {
		return err
	}
	if err := importSay("control: an entry that names table 254 is applied"); err != nil {
		return err
	}

	const (
		missingWords = "names no route table"
		missingFix   = `"table-id": 254`
	)
	if err := requireRouteTableRefusal(func() error {
		return p.install(ctx, good, noTableRoute(noTableBadPrefix, 0))
	}, "a route-install entry that names no table", noTableBadPrefix, missingWords, missingFix); err != nil {
		return err
	}
	if err := requireRouteTableRefusal(func() error {
		return p.remove(ctx, noTableRoute(noTableControlPrefix, 0))
	}, "a route-remove entry that names no table", noTableControlPrefix, missingWords, missingFix); err != nil {
		return err
	}
	if err := importSay("an entry that names no table is refused with its fix"); err != nil {
		return err
	}

	for _, table := range []uint32{253, 255, 999, 2000, 3000} {
		if err := requireInvalidTableRefused(ctx, p, good, table); err != nil {
			return err
		}
	}
	if err := importSay("an entry that names an invalid table is refused with the valid ones"); err != nil {
		return err
	}

	// The fence travels the path a wrongly applied entry would have taken
	// before it, so once it is shown an absent prefix was never applied.
	if err := p.install(ctx, noTableRoute(noTableFencePrefix, networkinstance.DefaultTableID)); err != nil {
		return err
	}
	if err := awaitShown(ctx, p, noTableFencePrefix); err != nil {
		return err
	}
	for prefix, want := range map[string]int{noTableControlPrefix: 1, noTableGoodPrefix: 0, noTableBadPrefix: 0} {
		if err := requireShownCount(ctx, p, prefix, want); err != nil {
			return err
		}
	}
	return importSay("no entry of a refused batch was applied")
}

// requireInvalidTableRefused sends table as a route's own table and as the table
// of its next hop, each in a batch whose first entry is valid.
func requireInvalidTableRefused(ctx context.Context, p routeTablePlugin, good tableRoute, table uint32) error {
	number, mainTable := tableWord(table), tableWord(networkinstance.DefaultTableID)
	first, last := tableWord(iprule.VRFTables.First), tableWord(iprule.VRFTables.Last)
	// The whole phrase, because 1999 holds the digits of 999.
	refused := "route table " + number + " is not"
	if err := requireRouteTableRefusal(func() error {
		return p.install(ctx, good, noTableRoute(noTableBadPrefix, table))
	}, "a route in table "+number, refused, mainTable, first, last); err != nil {
		return err
	}
	crossed := noTableRoute(noTableBadPrefix, networkinstance.DefaultTableID)
	crossed.NextHopTableID = table
	return requireRouteTableRefusal(func() error {
		return p.install(ctx, good, crossed)
	}, "a next hop looked up in table "+number, refused, mainTable, first, last)
}

// awaitShown waits until the system RIB lists prefix once.
func awaitShown(ctx context.Context, p routeTablePlugin, prefix string) error {
	var last error
	if Poll(ctx, routeTablePollAttempts, routeTablePollDelay, func() bool {
		last = requireShownCount(ctx, p, prefix, 1)
		return last == nil
	}) {
		return nil
	}
	return fmt.Errorf("the system RIB never listed %s: %w", prefix, last)
}

func requireShownCount(ctx context.Context, p routeTablePlugin, prefix string, want int) error {
	line := cmdShowRIBExact + prefix
	answer, err := showTable(ctx, p, line)
	if err != nil {
		return err
	}
	if len(answer.Routes) != want {
		return fmt.Errorf("%s lists %d routes, want %d", line, len(answer.Routes), want)
	}
	return nil
}
