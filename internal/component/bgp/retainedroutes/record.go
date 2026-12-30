// Design: docs/architecture/storage-backends.md -- what BGP keeps across a planned restart
// Detail: codec.go -- the bytes of the record
// Related: start.go -- the start, which puts the recorded routes back
// RFC: standards/rfc/short/rfc4724.md -- Section 4.1, forwarding state retained across a restart

// Package retainedroutes carries the BGP routes the forwarding plane holds
// across a planned restart of Ze. The stop records them, the storage owner keeps
// the bytes beside its restart record, and the next start puts them back in the
// Loc-RIB as stale candidates until BGP has selected its routes again.
package retainedroutes

import (
	"errors"
	"fmt"
	"net/netip"
	"os"
	"strings"
	"sync/atomic"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/redistevents"
	"github.com/ze-software/ze/internal/core/rib/locrib"
)

// Source is the Loc-RIB source of every BGP route. bgp-rib registers the same
// name, and a name has one identity whoever registers it first.
var Source = redistevents.RegisterProtocol("bgp", redistevents.DrainedBy("bgp"))

// bootIdentityPath names the string the running kernel made once, at its boot.
const bootIdentityPath = "/proc/sys/kernel/random/boot_id"

var bootIdentityReader atomic.Pointer[func() (string, error)]

// ReplaceBootIdentityForTest makes every record name the boot read answers, and
// returns the function that restores the kernel's own answer.
func ReplaceBootIdentityForTest(read func() (string, error)) (restore func()) {
	previous := bootIdentityReader.Swap(&read)
	return func() { bootIdentityReader.Store(previous) }
}

// bootIdentity answers which boot of the kernel this is. Only Linux answers.
func bootIdentity() (string, error) {
	if read := bootIdentityReader.Load(); read != nil {
		return (*read)()
	}
	raw, err := os.ReadFile(bootIdentityPath)
	if err != nil {
		return "", fmt.Errorf("read which boot of the kernel this is: %w", err)
	}
	identity := strings.TrimSpace(string(raw))
	if identity == "" {
		return "", errors.New("the kernel gives an empty boot identity in " + bootIdentityPath)
	}
	return identity, nil
}

// runningFIBWriters answers the FIB writers of ze that run now, by name. The stop asks
// it, and not what a start would load for the same configuration: a reload keeps the
// writer that ze loaded, also when the data plane changes. An error means that nobody
// can say what runs.
func runningFIBWriters() ([]string, error) {
	running, known := registry.LoadedPlugins()
	if !known {
		return nil, errors.New("find which plugin installs the routes: no plugin server says which plugins run")
	}
	var writers []string
	for _, name := range running {
		if registry.ProgramsFIB(name) {
			writers = append(writers, name)
		}
	}
	return writers, nil
}

// fibWritersOfStart answers the FIB writers that this start loads for active, a
// configuration without its inactive parts. No plugin runs yet, so only the
// configuration can say it. One that Ze loads itself, for a static route or an OSPF
// route, is in the answer: it keeps its routes as a written one does.
func fibWritersOfStart(active map[string]any) ([]string, error) {
	tree, err := config.TreeFromPluginMap(active)
	if err != nil {
		return nil, fmt.Errorf("read the configuration: %w", err)
	}
	writers, err := config.FIBWritersThatWillRun(tree)
	if err != nil {
		return nil, fmt.Errorf("find which plugin installs the routes: %w", err)
	}
	return writers, nil
}

// Record answers the bytes to store for a planned restart: every route BGP won
// in tables, in any network instance of tree, that the forwarding planes hold.
// tree is the running configuration. A record with no route is still a record:
// it says that this stop left the forwarding plane alone on this kernel boot.
//
// It answers nil and no error when no FIB writer that runs keeps its routes under
// tree. The caller MUST ask while the plugins still run. On an
// error nothing may be stored, and the caller MUST report it: a record that
// leaves out routes nobody could ask about would read as routes BGP never had.
//
// RFC 4724 Section 4.1: "When the Restarting Speaker restarts, it MUST retain, if possible, the forwarding state for the BGP routes in the Loc-RIB and MUST mark them as stale."
func Record(tree map[string]any, tables *locrib.TableSet) ([]byte, error) {
	active := config.ActiveConfigMap(tree)
	writers, err := runningFIBWriters()
	if err != nil {
		return nil, err
	}
	if !registry.ForwardingStatePreserved(active, writers) {
		return nil, nil
	}
	instances, err := networkinstance.ParseMap(active)
	if err != nil {
		return nil, fmt.Errorf("read the network instances: %w", err)
	}
	boot, err := bootIdentity()
	if err != nil {
		return nil, err
	}
	routes := selectedRoutes(tables, instances.Named())
	held, err := registry.ForwardingStateHeld(active, writers, forwardingRoutes(routes))
	if err != nil {
		return nil, fmt.Errorf("ask which routes the forwarding plane holds: %w", err)
	}
	kept := routes[:0]
	for i := range routes {
		if held[i] {
			kept = append(kept, routes[i])
		}
	}
	encoded, err := encodeRecord(boot, kept)
	if err != nil {
		return nil, fmt.Errorf("encode the routes: %w", err)
	}
	return encoded, nil
}

// recordFamilies are the Loc-RIB families whose routes are recorded. The
// forwarding planes are asked by prefix and table, which names a unicast route
// alone: a multicast route would get the answer about the unicast one.
var recordFamilies = []family.Family{family.IPv4Unicast, family.IPv6Unicast}

// selectedRoutes answers the routes BGP won in the table of the default instance
// and in the table of each named one. A route BGP has not selected in this run
// is left out: Ze put it back itself, and does not know that it still holds.
func selectedRoutes(tables *locrib.TableSet, named []networkinstance.Instance) []Route {
	var routes []Route
	collect := func(instance string, table uint32) {
		rib, known := tables.Lookup(table)
		if !known {
			return // no route ever needed this table
		}
		for _, fam := range recordFamilies {
			rib.Iterate(fam, func(prefix netip.Prefix, group locrib.PathGroup) bool {
				if group.Best < 0 {
					return true
				}
				best := group.Paths[group.Best]
				if best.Source == Source && !best.Stale {
					routes = append(routes, Route{Instance: instance, Table: table, Family: fam, Prefix: prefix, Path: best})
				}
				return true
			})
		}
	}
	collect("", networkinstance.DefaultTableID)
	for i := range named {
		collect(named[i].Name, named[i].TableID)
	}
	return routes
}

func forwardingRoutes(routes []Route) []registry.ForwardingRoute {
	asked := make([]registry.ForwardingRoute, len(routes))
	for i := range routes {
		asked[i] = registry.ForwardingRoute{
			Prefix:     routes[i].Prefix,
			Table:      routes[i].Table,
			NextTables: nextTables(&routes[i].Path),
		}
	}
	return asked
}

// labelImplicitNull asks for no label (RFC 3032 Section 2.1), so a stack of it
// alone leaves the route unlabeled.
const labelImplicitNull = 3

// nextTables answers the table each redirect of path names, nil for a path with
// none. fib-kernel makes a redirect of a next hop that has neither an address
// nor a device, when the path names the table of its next hops, unless a label
// or a segment identifier already says where the packet goes. All members of one
// BGP path share that table.
func nextTables(path *locrib.Path) []uint32 {
	if path.NextHopTableID == 0 {
		return nil
	}
	if path.RouteType.Discards() {
		return nil
	}
	if path.SRv6SID.IsValid() {
		return nil
	}
	for _, label := range path.Labels {
		if label != labelImplicitNull {
			return nil
		}
	}
	redirects := !path.NextHop.IsValid() && path.Interface == ""
	for i := range path.ECMP {
		if !path.ECMP[i].Addr.IsValid() && path.ECMP[i].Interface == "" {
			redirects = true
		}
	}
	if !redirects {
		return nil
	}
	return []uint32{path.NextHopTableID}
}
