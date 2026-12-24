// Design: docs/architecture/static-routes.md -- static routes of the network instances
// Design: docs/architecture/forked-route-install.md -- one route-install sink for each table
// Related: locrib.go -- insertPathLocked and removePathLocked, which publish into the store named here
// Related: config.go -- parseRouteMap, the parser of a route list at each of its three places
// Related: register.go -- verifyStaticSections, which hands over the section of each instance

package static

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/configtext"
	"github.com/ze-software/ze/internal/core/configvalue"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/rib/locrib"
	"github.com/ze-software/ze/internal/core/rib/routeinstall"
	"github.com/ze-software/ze/internal/core/textbuf"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	// instanceBlock is the schema path of the `static` block of a network instance.
	instanceBlock = ni.ConfigRoot + "/" + ni.InstanceListKey + "/" + pluginName
	// instanceRoot is the same block as a declared root. The engine makes one section
	// for each instance that has one.
	instanceRoot = ni.ConfigRoot + "/" + ni.InstanceListKey + "/" + registry.AnyEntry + "/" + pluginName
	// instancePlugin owns the list of network instances. It carries the need that
	// loads static when only an instance has a `static` block.
	instancePlugin = "network-instance"
)

// routeStore is where the routes of one route table are published: its Loc-RIB
// in-process, or a sink to the engine when static runs forked. The zero store
// publishes nowhere.
type routeStore struct {
	loc    *locrib.RIB
	remote routeSink
}

// instanceStores opens the store of the network instance that owns a route table.
type instanceStores func(table uint32) (routeStore, error)

// localInstanceStores answers the stores of an in-process run.
func localInstanceStores(tables *locrib.TableSet) instanceStores {
	if tables == nil {
		return nil
	}
	return func(table uint32) (routeStore, error) {
		rib, err := tables.Table(table)
		if err != nil {
			return routeStore{}, err
		}
		return routeStore{loc: rib}, nil
	}
}

// forkedInstanceStores answers the stores of a forked run, one sink for each table.
func forkedInstanceStores(ctx context.Context, client routeinstall.Client) instanceStores {
	return func(table uint32) (routeStore, error) {
		return routeStore{remote: routeinstall.NewForTable(ctx, client, table)}, nil
	}
}

// setInstanceStores records how the store of a network instance is opened. Called
// once at plugin start, before any route is applied.
func (rm *routeManager) setInstanceStores(stores instanceStores) {
	rm.mu.Lock()
	defer rm.mu.Unlock()
	rm.instances = stores
}

// errNoInstanceStores is the answer of openStoreLocked in a run that was given the
// main table alone.
var errNoInstanceStores = errors.New("this run of static has no way to open the Loc-RIB of a network instance")

// openStoreLocked answers the store of the table r is in, and opens the one of a
// network instance at its first route. r MUST be a route of a Loc-RIB
// (throughLocRIB).
//
// REQUIRES: the caller holds rm.mu.
func (rm *routeManager) openStoreLocked(r staticRoute) (routeStore, error) {
	if r.ofMainTable() {
		return routeStore{loc: rm.loc, remote: rm.remote}, nil
	}
	if store, open := rm.opened[r.Table]; open {
		return store, nil
	}
	if rm.instances == nil {
		return routeStore{}, errNoInstanceStores
	}
	store, err := rm.instances(r.Table)
	if err != nil {
		return routeStore{}, fmt.Errorf("open the Loc-RIB of network instance %s: %w", r.NetworkInstance, err)
	}
	rm.opened[r.Table] = store
	return store, nil
}

// storeLocked answers the store r was published in. It is the zero store when none
// was opened for the table, and then there is no route to remove.
//
// REQUIRES: the caller holds rm.mu.
func (rm *routeManager) storeLocked(r staticRoute) routeStore {
	if r.ofMainTable() {
		return routeStore{loc: rm.loc, remote: rm.remote}
	}
	return rm.opened[r.Table]
}

// answersFor reports whether a `show rib static` line for instance lists row: the
// bare command lists every table. No routing table has the number of an instance,
// because routingtable.ValidateTableID refuses the range of those numbers, so the
// number alone names the rows of the instance.
func answersFor(instance sdk.CommandInstance, row *ribRow) bool {
	if instance.Name == "" {
		return true
	}
	table := row.TableID
	if table == 0 {
		table = ni.DefaultTableID
	}
	return table == instance.TableID
}

// staticBlock is the `static` block of one network instance.
type staticBlock struct {
	instance string
	fields   map[string]any
	// path is the config path of the block, as an operator types it.
	path string
}

// instanceStaticBlocks answers the `static` block of each network instance in root,
// a config in Tree.ToPluginMap form, in the order of the list keys.
func instanceStaticBlocks(root map[string]any) []staticBlock {
	var blocks []staticBlock
	for _, entry := range configvalue.ListEntries(configvalue.Section(ni.ConfigRoot, root)[ni.InstanceListKey]) {
		fields := configvalue.Section(pluginName, entry.Fields)
		if fields == nil {
			continue
		}
		blocks = append(blocks, staticBlock{
			instance: entry.Key,
			fields:   fields,
			path:     ni.ConfigRoot + " " + ni.InstanceListKey + " " + configtext.QuoteCommandWord(entry.Key) + " " + pluginName,
		})
	}
	return blocks
}

// parseInstanceStaticRoutes parses the section of one network instance. Its data is
//
//	{"network": {"instance": {"<name>": {"static": {"route": {"<prefix>": {...}}}}}}}
//
// or {} when the block is gone. The name and the table come from the section, which
// the engine read from the instance.
func parseInstanceStaticRoutes(section sdk.ConfigSection) ([]staticRoute, error) {
	var data map[string]any
	if err := json.Unmarshal([]byte(section.Data), &data); err != nil {
		return nil, fmt.Errorf("unmarshal the static routes of network instance %s: %w", section.NetworkInstance, err)
	}
	var routes []staticRoute
	for _, block := range instanceStaticBlocks(data) {
		if block.instance != section.NetworkInstance {
			return nil, fmt.Errorf("the section of network instance %q holds the static routes of %q", section.NetworkInstance, block.instance)
		}
		routeMap, held := block.fields["route"].(map[string]any)
		if !held {
			continue
		}
		// Table 0 is the main table here, so a section that states none must not
		// put the routes of an instance there.
		if err := ni.ValidateTableID(section.NetworkInstance, section.Table); err != nil {
			return nil, err
		}
		if err := refuseInstanceBFD(block); err != nil {
			return nil, err
		}
		parsed, err := parseRouteMap(routeMap, routeScope{
			table:           section.Table,
			tableName:       section.NetworkInstance,
			networkInstance: section.NetworkInstance,
		})
		if err != nil {
			return nil, fmt.Errorf("%s: %w", block.path, err)
		}
		routes = append(routes, parsed...)
	}
	return routes, nil
}

// refuseInstanceBFD refuses the first next hop of block that has a bfd-profile. The
// session setupBFDLocked asks for names no network instance.
func refuseInstanceBFD(block staticBlock) error {
	for _, route := range configvalue.ListEntries(block.fields["route"]) {
		next := configvalue.Section("next", route.Fields)
		for _, hop := range configvalue.ListEntries(next["hop"]) {
			if _, monitored := hop.Fields["bfd-profile"]; !monitored {
				continue
			}
			var path textbuf.Buffer
			path.Str(block.path).Str(" route ").Str(configtext.QuoteCommandWord(route.Key)).
				Str(" next hop ").Str(configtext.QuoteCommandWord(hop.Key)).Str(" bfd-profile")
			leaf := path.String()
			return opererr.New(
				leaf+": a BFD session of a static route runs in the default instance only",
				"the session would test a path of the default instance, not the path of this route",
				"delete "+leaf,
			)
		}
	}
	return nil
}
