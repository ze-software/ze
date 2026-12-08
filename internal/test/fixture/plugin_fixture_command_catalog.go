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
	catalogCommandROA      = "show bgp rpki roa"
	catalogCommandAdjRIBIn = "show bgp adj-rib-in"
	// catalogCommandRib and catalogCommandRibHelp are the ancestor and the
	// child of the resolution rule this fixture reads last. The ancestor's
	// declaration is in the REGISTRY (RegisterShape and RegisterColumns,
	// internal/component/bgp/plugins/cmd/rib/rib.go) and the child's is on the
	// plugin's registration, so the two channels have to be weighed together.
	catalogCommandRib     = "show bgp rib"
	catalogCommandRibHelp = "show bgp rib help"
	// catalogSourceRPKI is the plugin instance the configuration below names.
	// commandHelp answers cmd.Process.Name() for a command the plugin registry
	// holds, and "builtin" for one the dispatcher's own table holds
	// (handleBgpCommandHelp, internal/plugins/meta/cmd/help.go). So this value
	// is what says a PLUGIN's declaration is the thing being reported.
	catalogSourceRPKI = "rpki"
	catalogShapeMap   = "map"
	catalogKeyShape   = "answer-shape"
	catalogKeyColumns = "column-orders"
	catalogKeyAddress = "address-fields"
	// Both surfaces answer one `pipe-operations` list (commandHelp,
	// internal/plugins/meta/cmd/help.go; commandEntry,
	// internal/plugins/help/help_command.go), each entry naming its source.
	catalogKeyOperations = "pipe-operations"
	catalogSourceAlias   = "alias"
	// An override and a command operation are what the command runs itself.
	catalogSourceOverride = "override"
	catalogSourceCommand  = "command"
)

// catalogROAColumns is the column ORDER `show bgp rpki roa` declares
// (commandDecls, internal/component/bgp/plugins/rpki/rpki.go). Nothing else in
// the answer carries it: it is neither alphabetical (asn, max-length, prefix)
// nor a shape a reader could derive from the rows, so a surface that invented a
// list rather than reading the declaration answers a different one.
var catalogROAColumns = []string{columnPrefix, "max-length", "asn"}

// catalogAddressFieldsROA is the field `show bgp rpki roa` declares as an IP
// address. Its presence is what admits `| resolve` and `| origin` there.
var catalogAddressFieldsROA = []string{columnPrefix}

// catalogRibColumns is the ROUTE column order `show bgp rib` declares in the
// registry, and catalogAddressFieldsRib its two address fields. They are what
// `show bgp rib help` published until the two channels were weighed by path
// length together: an operator was offered eleven route columns and
// `| resolve` on an answer that lists subcommand names.
var (
	catalogRibColumns = []string{
		fieldPeer, "direction", fieldFamily, columnPrefix, columnNextHop, "path-id",
		fieldASPath, columnOrigin, "local-preference", fieldMED, "community",
	}
	catalogAddressFieldsRib = []string{fieldPeer, columnNextHop}
)

// catalogConfig starts two in-tree plugins and no peer. bgp-rpki declares an
// answer shape, a column order, an address field and a pipe alias;
// bgp-adj-rib-in declares a shape and deliberately no column order. bgp-rib
// declares a shape for `show bgp rib help` under a `show bgp rib` whose
// declaration is in the REGISTRY, which is the one case where the two channels
// answer for the same command at different depths. None of the three needs a
// session, a cache server or a peer to declare any of it: a declaration reaches
// the daemon in the plugin's Stage 1 message at startup.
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
    endpoint adj-rib-in {
        internal bgp-adj-rib-in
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
// `ze help command --json` from registry.Registration, with no daemon in reach.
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
	// sent after the daemon writes its ready file. Poll the answer rather than
	// the elapsed time.
	var roaHelp map[string]any
	if !Poll(ctx, 200, 100*time.Millisecond, func() bool {
		doc, helpErr := catalogHelp(ctx, cliEnv, catalogCommandROA)
		if helpErr != nil {
			return false
		}
		roaHelp = doc
		return doc["command"] == catalogCommandROA
	}) {
		return fmt.Errorf("`show command help %q` never named the command: %v\n%s", catalogCommandROA, roaHelp, daemon.stderr.String())
	}

	if err := catalogCheckDaemon(ctx, cliEnv, roaHelp); err != nil {
		return err
	}
	published, err := catalogCheckClient(ctx)
	if err != nil {
		return err
	}
	if err := catalogCheckAgreement(roaHelp, published[catalogCommandROA]); err != nil {
		return err
	}

	fmt.Println("OK")
	return nil
}

// catalogCheckDaemon reads the declaration keys and both halves of the alias
// barrier from the running daemon.
func catalogCheckDaemon(ctx context.Context, cliEnv []string, roaHelp map[string]any) error {
	if source, _ := roaHelp["source"].(string); source != catalogSourceRPKI {
		return fmt.Errorf("`show command help %q` reports source %q, want the plugin instance %q: the daemon answered about something other than a plugin's command", catalogCommandROA, source, catalogSourceRPKI)
	}
	if err := catalogCheckROAFields(roaHelp, "show command help"); err != nil {
		return err
	}

	// The override barrier, both halves. bgp-rpki declares `summary` as an
	// override on `show bgp rpki`; `show bgp rpki roa` is a command the same
	// plugin declares below that path, so it must not inherit the override.
	rpkiHelp, err := catalogHelp(ctx, cliEnv, catalogCommandRPKI)
	if err != nil {
		return err
	}
	override := catalogSummaryOverride(rpkiHelp)
	if override == nil {
		return fmt.Errorf("`show command help %q` reports no `%s` override, only %v", catalogCommandRPKI, aliasSummary, catalogOverrideNames(rpkiHelp))
	}
	desc, ok := override["description"].(string)
	if !ok {
		return fmt.Errorf("`show command help %q` reports `%s` override with non-string description: %v", catalogCommandRPKI, aliasSummary, override)
	}
	if desc == "" {
		return fmt.Errorf("`show command help %q` reports `%s` override with empty description: %v", catalogCommandRPKI, aliasSummary, override)
	}
	if catalogSummaryOverride(roaHelp) != nil {
		return fmt.Errorf("`show command help %q` inherits `%s` override from its parent: the override barrier is gone", catalogCommandROA, aliasSummary)
	}

	// A second plugin, declaring a shape and deliberately no column order, so
	// a reader answering a constant rather than the declaration is caught.
	adjHelp, err := catalogHelp(ctx, cliEnv, catalogCommandAdjRIBIn)
	if err != nil {
		return err
	}
	if err := catalogCheckAdjRIBInFields(adjHelp, "show command help"); err != nil {
		return err
	}

	// The exact path against its ancestor, on the channel a daemon reads.
	ribHelp, err := catalogHelp(ctx, cliEnv, catalogCommandRib)
	if err != nil {
		return err
	}
	ribHelpHelp, err := catalogHelp(ctx, cliEnv, catalogCommandRibHelp)
	if err != nil {
		return err
	}
	if err := catalogCheckExactPathWins(ribHelp, ribHelpHelp, "show command help"); err != nil {
		return err
	}
	return nil
}

// catalogCheckClient reads the same declarations from `ze help command --json`,
// which runs in a short-lived process with no daemon in reach, and asks for the
// whole `show bgp rpki` subtree so the alias barrier is read on this side too.
func catalogCheckClient(ctx context.Context) (map[string]map[string]any, error) {
	entries, err := catalogPublished(ctx, catalogCommandRPKI)
	if err != nil {
		return nil, err
	}
	roa := entries[catalogCommandROA]
	if roa == nil {
		return nil, fmt.Errorf("`ze help command %q --json` names no %q: a plugin's command is absent from the published catalog: %v", catalogCommandRPKI, catalogCommandROA, catalogPaths(entries))
	}
	if err := catalogCheckROAFields(roa, "ze help command --json"); err != nil {
		return nil, err
	}

	parent := entries[catalogCommandRPKI]
	if parent == nil {
		return nil, fmt.Errorf("`ze help command %q --json` names no %q: %v", catalogCommandRPKI, catalogCommandRPKI, catalogPaths(entries))
	}
	if catalogSummaryOverride(parent) == nil {
		return nil, fmt.Errorf("`ze help command --json` reports no `%s` override on %q, only %v", aliasSummary, catalogCommandRPKI, catalogOverrideNames(parent))
	}
	if catalogSummaryOverride(roa) != nil {
		return nil, fmt.Errorf("`ze help command --json` gives %q the `%s` override its parent declares: the override barrier is gone", catalogCommandROA, aliasSummary)
	}

	adjEntries, err := catalogPublished(ctx, catalogCommandAdjRIBIn)
	if err != nil {
		return nil, err
	}
	adj := adjEntries[catalogCommandAdjRIBIn]
	if adj == nil {
		return nil, fmt.Errorf("`ze help command %q --json` names no %q: %v", catalogCommandAdjRIBIn, catalogCommandAdjRIBIn, catalogPaths(adjEntries))
	}
	if err := catalogCheckAdjRIBInFields(adj, "ze help command --json"); err != nil {
		return nil, err
	}

	ribEntries, err := catalogPublished(ctx, catalogCommandRib)
	if err != nil {
		return nil, err
	}
	rib, ribHelp := ribEntries[catalogCommandRib], ribEntries[catalogCommandRibHelp]
	if rib == nil || ribHelp == nil {
		return nil, fmt.Errorf("`ze help command %q --json` names no %q or no %q: %v",
			catalogCommandRib, catalogCommandRib, catalogCommandRibHelp, catalogPaths(ribEntries))
	}
	if err := catalogCheckExactPathWins(rib, ribHelp, "ze help command --json"); err != nil {
		return nil, err
	}
	return entries, nil
}

// catalogCheckExactPathWins holds one surface to the resolution rule the two
// declaration channels share: the longest declared path that is a prefix of the
// command answers, whichever channel it came from.
//
// `show bgp rib` declares its answer in the REGISTRY (RegisterShape and
// RegisterColumns, internal/component/bgp/plugins/cmd/rib/rib.go) and
// `show bgp rib help` declares its own on the plugin's registration
// (commandDecls, internal/component/bgp/plugins/rib/rib.go). A reader that asks
// the registries first and the plugin second answers the ancestor's for the
// child, which is what published eleven route columns and `| resolve` on an
// answer holding no address. The ancestor is asserted beside the child, so the
// test compares two answers rather than pinning one absence.
func catalogCheckExactPathWins(parent, child map[string]any, surface string) error {
	shape, _ := parent[catalogKeyShape].(string)
	if shape != shapeTab {
		return fmt.Errorf("%s reports shape %q for %q, want %s: %v", surface, shape, catalogCommandRib, shapeTab, parent)
	}
	orders := catalogOrders(parent[catalogKeyColumns])
	if len(orders) != 1 || !slices.Equal(orders[0], catalogRibColumns) {
		return fmt.Errorf("%s reports column orders %v for %q, want one order %v", surface, orders, catalogCommandRib, catalogRibColumns)
	}
	if fields := catalogStrings(parent[catalogKeyAddress]); !slices.Equal(fields, catalogAddressFieldsRib) {
		return fmt.Errorf("%s reports address fields %v for %q, want %v", surface, fields, catalogCommandRib, catalogAddressFieldsRib)
	}

	if shape, _ := child[catalogKeyShape].(string); shape != catalogShapeMap {
		return fmt.Errorf("%s reports shape %q for %q, want %s: %v", surface, shape, catalogCommandRibHelp, catalogShapeMap, child)
	}
	if _, present := child[catalogKeyColumns]; present {
		return fmt.Errorf("%s gives %q the column order of %q: the exact path lost to its ancestor: %v",
			surface, catalogCommandRibHelp, catalogCommandRib, child[catalogKeyColumns])
	}
	if _, present := child[catalogKeyAddress]; present {
		return fmt.Errorf("%s gives %q the address fields of %q, so `| resolve` is offered on an answer holding no address: %v",
			surface, catalogCommandRibHelp, catalogCommandRib, child[catalogKeyAddress])
	}
	// The pipe filters are the fourth declaration a command path resolves, and
	// the only one a plugin cannot declare: rpc.CommandDecl carries no filter
	// list, so the barrier is an in-tree RegisterPipeFilters
	// (internal/component/bgp/plugins/cmd/rib/rib.go). Without it a list of
	// subcommand names published `| peer`, `| prefix` and `| community`.
	if filters := catalogOperations(child, catalogSourceOverride, catalogSourceCommand); len(filters) != 0 {
		return fmt.Errorf("%s gives %q the route pipe operations of %q, and its answer has no route to filter: %v",
			surface, catalogCommandRibHelp, catalogCommandRib, filters)
	}
	return nil
}

// catalogCheckROAFields holds one surface to the three values bgp-rpki declares
// for `show bgp rpki roa`. The column order is the load-bearing one: no reader
// published a column order at all before the catalog read the declaration.
func catalogCheckROAFields(entry map[string]any, surface string) error {
	shape, _ := entry[catalogKeyShape].(string)
	if shape != shapeTab {
		return fmt.Errorf("%s reports shape %q for %q, want %s: %v", surface, shape, catalogCommandROA, shapeTab, entry)
	}
	orders := catalogOrders(entry[catalogKeyColumns])
	if len(orders) != 1 || !slices.Equal(orders[0], catalogROAColumns) {
		return fmt.Errorf("%s reports column orders %v for %q, want one order %v", surface, orders, catalogCommandROA, catalogROAColumns)
	}
	fields := catalogStrings(entry[catalogKeyAddress])
	if !slices.Equal(fields, catalogAddressFieldsROA) {
		return fmt.Errorf("%s reports address fields %v for %q, want %v", surface, fields, catalogCommandROA, catalogAddressFieldsROA)
	}
	return nil
}

// catalogCheckAdjRIBInFields holds one surface to what bgp-adj-rib-in declares
// for `show bgp adj-rib-in`: the `map` shape, and no column order. A row there
// is a peer's route LIST, whose keys sit one level below the row, so the plugin
// declares no order and a surface that reports one is answering something it
// derived rather than something a plugin said.
func catalogCheckAdjRIBInFields(entry map[string]any, surface string) error {
	shape, _ := entry[catalogKeyShape].(string)
	if shape != catalogShapeMap {
		return fmt.Errorf("%s reports shape %q for %q, want %s: %v", surface, shape, catalogCommandAdjRIBIn, catalogShapeMap, entry)
	}
	if _, present := entry[catalogKeyColumns]; present {
		return fmt.Errorf("%s reports a column order %q declares nowhere: %v", surface, catalogCommandAdjRIBIn, entry[catalogKeyColumns])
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
			return fmt.Errorf("%q disagrees on %q: the daemon says %s and the published catalog says %s", catalogCommandROA, key, daemonValue, clientValue)
		}
	}
	return nil
}

// catalogHelp asks the running daemon for one command's help, through a second
// process, and decodes the JSON answer.
func catalogHelp(ctx context.Context, cliEnv []string, name string) (map[string]any, error) {
	command := `show command help "` + name + `" | json`
	code, stdout, stderr, err := cli11(ctx, cliEnv, command)
	if err != nil || code != 0 {
		return nil, fmt.Errorf("%s exit=%d: %w %s%s", command, code, err, stdout, stderr)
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
	code, stdout, stderr, err := runCaptured(ctx, os.Environ(), "", "ze", "help", "command", filter, "--json")
	if err != nil || code != 0 {
		return nil, fmt.Errorf("ze help command %q --json exit=%d: %w %s%s", filter, code, err, stdout, stderr)
	}
	var list []map[string]any
	if err := json.Unmarshal([]byte(stdout), &list); err != nil {
		return nil, fmt.Errorf("decode ze help command %q --json: %w: %s", filter, err, stdout)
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
		if row["name"] == aliasSummary {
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
		if name, ok := row["name"].(string); ok {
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
