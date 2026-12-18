// Design: docs/architecture/api/commands.md -- "Discovery: what each catalog reader can see"
// Related: plugin_fixture_11_alias.go -- startFixtureDaemon and cli11, reused here
// Related: register_command_catalog.go -- the fixture name this driver answers to

package fixture

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"time"
)

const (
	catalogCommandRPKI     = "show bgp rpki"
	catalogCommandIRR      = "show bgp irr"
	catalogCommandIRRCheck = "show bgp irr check"
	catalogCommandNTP      = "show system ntp"
	// catalogCommandRib and catalogCommandRibRPF are the ancestor and the
	// child of the resolution rule this fixture reads last. sysrib declares
	// `show rib` and its child boundary `show rib rpf` (internal/component/sysrib/register.go)
	// and bgp-rib registers the `bgp` protocol provider on `show rib`
	// (internal/component/bgp/plugins/cmd/rib/show_rib_provider.go); the
	// child's own shape, fields, and empty filter floor sit below the child
	// boundary so exact-path resolution wins over the ancestor.
	catalogCommandRib    = "show rib"
	catalogCommandRibRPF = "show rib rpf"
	// catalogSourceRPKI is the plugin instance the configuration below names.
	// commandHelp answers cmd.Process.Name() for a command the plugin registry
	// holds, and "builtin" for one the dispatcher's own table holds
	// (BuildCommandHelp, internal/component/plugin/server/system.go). So this
	// value is what says a PLUGIN's declaration is the thing being reported.
	catalogSourceRPKI = "rpki"
	catalogKeyShape   = "answer-shape"
	catalogKeyColumns = "column-orders"
	catalogKeyAddress = "address-fields"
	// Both surfaces answer one `pipe-operations` list (BuildCommandHelp,
	// internal/component/plugin/server/system.go; commandEntry,
	// internal/plugins/help/help_command.go), each entry naming its source.
	catalogKeyOperations = "pipe-operations"
	// An override, a command operation and a provider operation are what the
	// command and its protocol providers run themselves.
	catalogSourceOverride = "override"
	catalogSourceCommand  = "command"
	catalogSourceProvider = "provider"
)

// catalogRPKIColumns is the column ORDER `show bgp rpki` declares
// (commandDecls, internal/component/bgp/plugins/rpki/rpki.go). Nothing else in
// the answer carries it: it is neither alphabetical nor a shape a reader could
// derive from the rows, so a surface that invented a list rather than reading
// the declaration answers a different one.
var catalogRPKIColumns = []string{
	columnAddress, columnPort, "preference", columnState, "synced", "version",
	"session-id", "serial", "refresh-interval", "retry-interval",
	"expire-interval",
}

// catalogAddressFieldsRPKI is the field `show bgp rpki` declares as an IP
// address. Its presence is what admits `| resolve` and `| origin` there.
var catalogAddressFieldsRPKI = []string{columnAddress}

// catalogRibOrders and catalogAddressFieldsRib are the core column order and
// address fields `show rib` declares (internal/component/sysrib/register.go),
// beside the distinct `show rib rpf` declaration below it.
var (
	catalogRibOrders = [][]string{
		{
			columnPrefix, fieldFamily, "protocol", "selected", columnNextHop,
			argInterface, "distance", "metric", "age", "table", "route-type",
			"hidden", "hidden-reason", "ecmp-paths",
		},
	}
	catalogAddressFieldsRib    = []string{columnPrefix, columnNextHop}
	catalogRibRPFColumns       = []string{columnSource, fieldFamily, "found", "matched-prefix", columnNextHop, "distance", "metric"}
	catalogAddressFieldsRibRPF = []string{columnSource, "matched-prefix", columnNextHop}
)

// catalogConfig starts the in-tree plugins under test and no peer. bgp-rpki
// declares an answer shape, non-alphabetical column order, address field, and
// pipe operations; bgp-filter-irr declares `summary` on `show bgp irr` and no
// override on child `show bgp irr check`; ntp declares a shape (`doc`) and
// deliberately no column order on `show system ntp`; rib declares `show rib`
// and child `show rib rpf`; bgp-rib registers the `bgp` protocol provider on
// `show rib`. None of them needs a session, a cache server or a peer to declare
// any of it: a declaration reaches the daemon in the plugin's Stage 1 message
// at startup.
const catalogConfig = `bgp {
    router-id 192.0.2.254
    session {
        asn {
            local 65000
        }
    }
}
bus {
    endpoint rpki {
        internal bgp-rpki
    }
    endpoint irr {
        internal irr
    }
    endpoint filter-irr {
        internal bgp-filter-irr
    }
    endpoint ntp {
        internal ntp
    }
    endpoint sysrib {
        internal rib
    }
    endpoint rib {
        internal bgp-rib
    }
}
system {
    authentication {
        user ci {
            password "$PASSWORD_HASH"
            profile [ admin ]
        }
    }
    authorization {
        profile admin { run { default-action allow; } edit { default-action allow; } }
    }
}
`

// commandCatalogPluginShape proves the command catalog reports what a plugin
// declares, over both channels the declaration travels.
//
// A running daemon answers `show command help "<name>"` from the registries a
// plugin's Stage 1 message filled. A short-lived client answers
// `ze help command '|' json` from registry.Registration, with no daemon in reach.
// Both are read here for one command and compared, because the contract is that
// they agree by deriving from one declaration rather than by a check
// reconciling two producers.
func commandCatalogPluginShape(ctx context.Context, args []string) error {
	daemon, cliEnv, err := startFixtureDaemon(ctx, args, catalogConfig)
	if err != nil {
		return err
	}
	defer daemon.stop() //nolint:errcheck // fixture teardown, so a close failure changes no assertion

	// A plugin's commands reach the registry on its Stage 1 message, which is
	// sent after the daemon writes its ready file. Poll the answers rather than
	// the elapsed time.
	var rpkiHelp map[string]any
	if !Poll(ctx, 200, 100*time.Millisecond, func() bool {
		doc, helpErr := catalogHelp(ctx, cliEnv, catalogCommandRPKI)
		if helpErr != nil {
			return false
		}
		if doc[fieldCommand] != catalogCommandRPKI {
			return false
		}
		irrDoc, irrErr := catalogHelp(ctx, cliEnv, catalogCommandIRR)
		if irrErr != nil {
			return false
		}
		if catalogSummaryOverride(irrDoc) == nil {
			return false
		}
		ntpDoc, ntpErr := catalogHelp(ctx, cliEnv, catalogCommandNTP)
		if ntpErr != nil {
			return false
		}
		if ntpDoc[catalogKeyShape] != shapeDoc {
			return false
		}
		rpkiHelp = doc
		return true
	}) {
		return fmt.Errorf("plugin Stage 1 declarations never settled in `show command help`: last rpki=%v\n%s", rpkiHelp, daemon.stderr.String())
	}

	if err := catalogCheckDaemon(ctx, cliEnv, rpkiHelp); err != nil {
		return err
	}
	published, err := catalogCheckClient(ctx)
	if err != nil {
		return err
	}
	if err := catalogCheckAgreement(rpkiHelp, published[catalogCommandRPKI]); err != nil {
		return err
	}

	fmt.Println("OK")
	return nil
}

// catalogCheckDaemon reads the declaration keys and both halves of the override
// barrier from the running daemon.
func catalogCheckDaemon(ctx context.Context, cliEnv []string, rpkiHelp map[string]any) error {
	if source, _ := rpkiHelp["source"].(string); source != catalogSourceRPKI {
		return fmt.Errorf("`show command help %q` reports source %q, want the plugin instance %q: the daemon answered about something other than a plugin's command", catalogCommandRPKI, source, catalogSourceRPKI)
	}
	if err := catalogCheckRPKIFields(rpkiHelp, "show command help"); err != nil {
		return err
	}

	// The override barrier, both halves. bgp-filter-irr declares `summary` as
	// an override on `show bgp irr`; `show bgp irr check` is a command the same
	// plugin declares below that path, so it must not inherit the override.
	irrHelp, err := catalogHelp(ctx, cliEnv, catalogCommandIRR)
	if err != nil {
		return err
	}
	override := catalogSummaryOverride(irrHelp)
	if override == nil {
		return fmt.Errorf("`show command help %q` reports no `%s` override, only %v", catalogCommandIRR, aliasSummary, catalogOverrideNames(irrHelp))
	}
	desc, ok := override["description"].(string)
	if !ok {
		return fmt.Errorf("`show command help %q` reports `%s` override with non-string description: %v", catalogCommandIRR, aliasSummary, override)
	}
	if desc == "" {
		return fmt.Errorf("`show command help %q` reports `%s` override with empty description: %v", catalogCommandIRR, aliasSummary, override)
	}
	irrCheckHelp, err := catalogHelp(ctx, cliEnv, catalogCommandIRRCheck)
	if err != nil {
		return err
	}
	if catalogSummaryOverride(irrCheckHelp) != nil {
		return fmt.Errorf("`show command help %q` inherits `%s` override from its parent: the override barrier is gone", catalogCommandIRRCheck, aliasSummary)
	}

	// A second plugin, declaring a shape and deliberately no column order, so
	// a reader answering a constant rather than the declaration is caught.
	ntpHelp, err := catalogHelp(ctx, cliEnv, catalogCommandNTP)
	if err != nil {
		return err
	}
	if err := catalogCheckNTPFields(ntpHelp, "show command help"); err != nil {
		return err
	}

	// The exact path against its ancestor, on the channel a daemon reads.
	ribHelp, err := catalogHelp(ctx, cliEnv, catalogCommandRib)
	if err != nil {
		return err
	}
	ribRPFHelp, err := catalogHelp(ctx, cliEnv, catalogCommandRibRPF)
	if err != nil {
		return err
	}
	if err := catalogCheckExactPathWins(ribHelp, ribRPFHelp, "show command help"); err != nil {
		return err
	}
	return nil
}

// catalogCheckClient reads the same declarations from `ze help command '|' json`,
// which runs in a short-lived process with no daemon in reach.
func catalogCheckClient(ctx context.Context) (map[string]map[string]any, error) {
	entries, err := catalogPublished(ctx, catalogCommandRPKI)
	if err != nil {
		return nil, err
	}
	rpki := entries[catalogCommandRPKI]
	if rpki == nil {
		return nil, fmt.Errorf("`ze help command %q '|' json` names no %q: a plugin's command is absent from the published catalog: %v", catalogCommandRPKI, catalogCommandRPKI, catalogPaths(entries))
	}
	if err := catalogCheckRPKIFields(rpki, "ze help command '|' json"); err != nil {
		return nil, err
	}

	irrEntries, err := catalogPublished(ctx, catalogCommandIRR)
	if err != nil {
		return nil, err
	}
	irrParent := irrEntries[catalogCommandIRR]
	if irrParent == nil {
		return nil, fmt.Errorf("`ze help command %q '|' json` names no %q: %v",
			catalogCommandIRR, catalogCommandIRR, catalogPaths(irrEntries))
	}
	irrChild := irrEntries[catalogCommandIRRCheck]
	if irrChild == nil {
		return nil, fmt.Errorf("`ze help command %q '|' json` names no %q: %v",
			catalogCommandIRR, catalogCommandIRRCheck, catalogPaths(irrEntries))
	}
	if catalogSummaryOverride(irrParent) == nil {
		return nil, fmt.Errorf("`ze help command '|' json` reports no `%s` override on %q, only %v", aliasSummary, catalogCommandIRR, catalogOverrideNames(irrParent))
	}
	if catalogSummaryOverride(irrChild) != nil {
		return nil, fmt.Errorf("`ze help command '|' json` gives %q the `%s` override its parent declares: the override barrier is gone", catalogCommandIRRCheck, aliasSummary)
	}

	ntpEntries, err := catalogPublished(ctx, catalogCommandNTP)
	if err != nil {
		return nil, err
	}
	ntp := ntpEntries[catalogCommandNTP]
	if ntp == nil {
		return nil, fmt.Errorf("`ze help command %q '|' json` names no %q: %v", catalogCommandNTP, catalogCommandNTP, catalogPaths(ntpEntries))
	}
	if err := catalogCheckNTPFields(ntp, "ze help command '|' json"); err != nil {
		return nil, err
	}

	ribEntries, err := catalogPublished(ctx, catalogCommandRib)
	if err != nil {
		return nil, err
	}
	rib := ribEntries[catalogCommandRib]
	if rib == nil {
		return nil, fmt.Errorf("`ze help command %q '|' json` names no %q: %v",
			catalogCommandRib, catalogCommandRib, catalogPaths(ribEntries))
	}
	ribRPF := ribEntries[catalogCommandRibRPF]
	if ribRPF == nil {
		return nil, fmt.Errorf("`ze help command %q '|' json` names no %q: %v",
			catalogCommandRib, catalogCommandRibRPF, catalogPaths(ribEntries))
	}
	if err := catalogCheckExactPathWins(rib, ribRPF, "ze help command '|' json"); err != nil {
		return nil, err
	}
	return entries, nil
}

// catalogCheckExactPathWins holds one surface to the resolution rule the two
// declaration channels share: the longest declared path that is a prefix of the
// command answers, whichever channel it came from.
//
// `show rib` declares its answer shape (`tab`), the fourteen core columns,
// two address fields, its shared RIB pipe operations, and the `bgp` protocol
// provider's operations; `show rib rpf` declares its own `doc` shape, RPF
// column order, three RPF address fields, and empty filter floor. The ancestor
// is asserted beside the child so the test compares both rather than pinning
// one absence.
func catalogCheckExactPathWins(parent, child map[string]any, surface string) error {
	shape, _ := parent[catalogKeyShape].(string)
	if shape != shapeTab {
		return fmt.Errorf("%s reports shape %q for %q, want %s: %v", surface, shape, catalogCommandRib, shapeTab, parent)
	}
	orders := catalogOrders(parent[catalogKeyColumns])
	if len(orders) != len(catalogRibOrders) {
		return fmt.Errorf("%s reports %d column orders %v for %q, want %d orders %v", surface, len(orders), orders, catalogCommandRib, len(catalogRibOrders), catalogRibOrders)
	}
	for i, want := range catalogRibOrders {
		if !slices.Equal(orders[i], want) {
			return fmt.Errorf("%s reports column order %d as %v for %q, want %v", surface, i, orders[i], catalogCommandRib, want)
		}
	}
	if fields := catalogStrings(parent[catalogKeyAddress]); !slices.Equal(fields, catalogAddressFieldsRib) {
		return fmt.Errorf("%s reports address fields %v for %q, want %v", surface, fields, catalogCommandRib, catalogAddressFieldsRib)
	}
	if !catalogHasProviderOperation(parent, "bgp", directionReceived) {
		return fmt.Errorf("%s reports no bgp provider `%s` operation on %q: %v", surface, directionReceived, catalogCommandRib, parent[catalogKeyOperations])
	}

	if shape, _ := child[catalogKeyShape].(string); shape != shapeDoc {
		return fmt.Errorf("%s reports shape %q for %q, want %s: %v", surface, shape, catalogCommandRibRPF, shapeDoc, child)
	}
	rpfOrders := catalogOrders(child[catalogKeyColumns])
	if len(rpfOrders) != 1 {
		return fmt.Errorf("%s reports %d column orders %v for %q, want one order %v", surface, len(rpfOrders), rpfOrders, catalogCommandRibRPF, catalogRibRPFColumns)
	}
	if !slices.Equal(rpfOrders[0], catalogRibRPFColumns) {
		return fmt.Errorf("%s reports column order %v for %q, want %v", surface, rpfOrders[0], catalogCommandRibRPF, catalogRibRPFColumns)
	}
	if fields := catalogStrings(child[catalogKeyAddress]); !slices.Equal(fields, catalogAddressFieldsRibRPF) {
		return fmt.Errorf("%s reports address fields %v for %q, want %v", surface, fields, catalogCommandRibRPF, catalogAddressFieldsRibRPF)
	}
	if filters := catalogOperations(child, catalogSourceOverride, catalogSourceCommand, catalogSourceProvider); len(filters) != 0 {
		return fmt.Errorf("%s gives %q the route pipe operations of %q, and its answer has no route to filter: %v",
			surface, catalogCommandRibRPF, catalogCommandRib, filters)
	}
	return nil
}

// catalogCheckRPKIFields holds one surface to the three values bgp-rpki
// declares for `show bgp rpki`. The column order is the load-bearing one: no
// reader published a column order at all before the catalog read the
// declaration.
func catalogCheckRPKIFields(entry map[string]any, surface string) error {
	shape, _ := entry[catalogKeyShape].(string)
	if shape != shapeTab {
		return fmt.Errorf("%s reports shape %q for %q, want %s: %v", surface, shape, catalogCommandRPKI, shapeTab, entry)
	}
	orders := catalogOrders(entry[catalogKeyColumns])
	if len(orders) != 1 {
		return fmt.Errorf("%s reports %d column orders %v for %q, want one order %v", surface, len(orders), orders, catalogCommandRPKI, catalogRPKIColumns)
	}
	if !slices.Equal(orders[0], catalogRPKIColumns) {
		return fmt.Errorf("%s reports column order %v for %q, want %v", surface, orders[0], catalogCommandRPKI, catalogRPKIColumns)
	}
	fields := catalogStrings(entry[catalogKeyAddress])
	if !slices.Equal(fields, catalogAddressFieldsRPKI) {
		return fmt.Errorf("%s reports address fields %v for %q, want %v", surface, fields, catalogCommandRPKI, catalogAddressFieldsRPKI)
	}
	return nil
}

// catalogCheckNTPFields holds one surface to what ntp declares for
// `show system ntp`: the `doc` shape, and no column order. A surface that
// reports a column order is answering something it derived rather than
// something the plugin declared.
func catalogCheckNTPFields(entry map[string]any, surface string) error {
	shape, _ := entry[catalogKeyShape].(string)
	if shape != shapeDoc {
		return fmt.Errorf("%s reports shape %q for %q, want %s: %v", surface, shape, catalogCommandNTP, shapeDoc, entry)
	}
	if _, present := entry[catalogKeyColumns]; present {
		return fmt.Errorf("%s reports a column order %q declares nowhere: %v", surface, catalogCommandNTP, entry[catalogKeyColumns])
	}
	return nil
}

// catalogCheckAgreement holds the daemon's answer and the client's answer to
// the same three values. They read two different channels of one declaration,
// so a disagreement means one of them derived its answer somewhere else.
func catalogCheckAgreement(fromDaemon, fromClient map[string]any) error {
	if fromClient == nil {
		return errors.New("the published catalog carries no entry to compare the daemon's answer against")
	}
	for _, key := range []string{catalogKeyShape, catalogKeyColumns, catalogKeyAddress} {
		daemonValue, err := catalogCanonical(fromDaemon[key])
		if err != nil {
			return fmt.Errorf("the daemon's %q is not JSON: %w", key, err)
		}
		clientValue, err := catalogCanonical(fromClient[key])
		if err != nil {
			return fmt.Errorf("the published catalog's %q is not JSON: %w", key, err)
		}
		if daemonValue != clientValue {
			return fmt.Errorf("%q disagrees on %q: the daemon says %s and the published catalog says %s", catalogCommandRPKI, key, daemonValue, clientValue)
		}
	}
	return nil
}

// catalogHelp asks the running daemon for one command's help, through a second
// process, and decodes the JSON answer.
func catalogHelp(ctx context.Context, cliEnv []string, name string) (map[string]any, error) {
	command := `show command help "` + name + `" | json`
	code, stdout, stderr, err := cli11(ctx, cliEnv, command)
	if err != nil {
		return nil, fmt.Errorf("ze cli for %s did not run: %w\n%s%s", command, err, stdout, stderr)
	}
	if code != 0 {
		return nil, fmt.Errorf("%s exited %d, want 0\n%s%s", command, code, stdout, stderr)
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(stdout), &doc); err != nil {
		return nil, fmt.Errorf("decode %s: %w: %s", command, err, stdout)
	}
	return doc, nil
}

// catalogPublished runs the offline client catalog and keys its entries by
// path. No daemon serves this: `ze help command` is registered
// commandModeOffline (cmd/ze/ze_core_dispatch.go), so it answers from what its
// own process links.
func catalogPublished(ctx context.Context, filter string) (map[string]map[string]any, error) {
	code, stdout, stderr, err := runCaptured(ctx, os.Environ(), "", "ze", "help", argCommand, filter, "|", renderJSON)
	if err != nil {
		return nil, fmt.Errorf("ze help command %q '|' json did not run: %w\n%s%s", filter, err, stdout, stderr)
	}
	if code != 0 {
		return nil, fmt.Errorf("ze help command %q '|' json exited %d, want 0\n%s%s", filter, code, stdout, stderr)
	}
	var list []map[string]any
	if err := json.Unmarshal([]byte(stdout), &list); err != nil {
		return nil, fmt.Errorf("decode ze help command %q '|' json: %w: %s", filter, err, stdout)
	}
	entries := make(map[string]map[string]any, len(list))
	for _, entry := range list {
		path, _ := entry["path"].(string)
		if path != "" {
			entries[path] = entry
		}
	}
	return entries, nil
}

// catalogSummaryOverride answers the `summary` pipe override of one catalog
// entry, or nil when the entry declares no such override. It is the one
// override bgp-rpki declares on `show bgp rpki`, and both surfaces spell the
// list the same way.
func catalogSummaryOverride(entry map[string]any) map[string]any {
	rows := catalogOperations(entry, catalogSourceOverride)
	for _, raw := range rows {
		row, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		if row[fieldName] == aliasSummary {
			return row
		}
	}
	return nil
}

// catalogOverrideNames names every pipe override one catalog entry declares,
// for the report of an override it does not carry or one it should not.
func catalogOverrideNames(entry map[string]any) []string {
	rows := catalogOperations(entry, catalogSourceOverride)
	names := make([]string, 0, len(rows))
	for _, raw := range rows {
		row, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		if name, ok := row[fieldName].(string); ok {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	return names
}

// catalogStrings reads a JSON string list. A value of another shape answers
// nil, and every caller compares that against the list it wants and reports it.
func catalogStrings(value any) []string {
	items, ok := value.([]any)
	if !ok {
		return nil
	}
	result := make([]string, 0, len(items))
	for _, item := range items {
		text, ok := item.(string)
		if !ok {
			return nil
		}
		result = append(result, text)
	}
	return result
}

// catalogOrders reads the list of column orders, one per record shape the
// command renders.
func catalogOrders(value any) [][]string {
	items, ok := value.([]any)
	if !ok {
		return nil
	}
	result := make([][]string, 0, len(items))
	for _, item := range items {
		names := catalogStrings(item)
		if names == nil {
			return nil
		}
		result = append(result, names)
	}
	return result
}

// catalogCanonical writes one decoded JSON value back as text, so two surfaces
// are compared by what they published rather than by the Go shapes they decoded
// to.
func catalogCanonical(value any) (string, error) {
	encoded, err := json.Marshal(value)
	if err != nil {
		return "", err
	}
	return string(encoded), nil
}

// catalogPaths names what a catalog answer did carry, for the report of an
// entry it did not.
func catalogPaths(entries map[string]map[string]any) []string {
	paths := make([]string, 0, len(entries))
	for path := range entries {
		paths = append(paths, path)
	}
	slices.Sort(paths)
	return paths
}

// catalogOperations answers the `pipe-operations` entries of one catalog or
// help entry whose source is one of sources, in list order.
func catalogOperations(entry map[string]any, sources ...string) []any {
	rows, _ := entry[catalogKeyOperations].([]any)
	var matched []any
	for _, raw := range rows {
		row, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		if source, _ := row["source"].(string); slices.Contains(sources, source) {
			matched = append(matched, row)
		}
	}
	return matched
}

// catalogHasProviderOperation answers whether entry's `pipe-operations` list
// includes an operation from the named protocol provider.
func catalogHasProviderOperation(entry map[string]any, protocol, name string) bool {
	for _, raw := range catalogOperations(entry, catalogSourceProvider) {
		row, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		if row["protocol"] == protocol && row[fieldName] == name {
			return true
		}
	}
	return false
}
