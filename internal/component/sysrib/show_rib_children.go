// Design: docs/architecture/rib/unified-locrib.md -- show rib rpf and show rib nexthop read the consumer's own reader
// Related: register.go -- routeViewCommandHandler dispatches both children
// Related: cmd_show.go -- the proxies that forward both children
// Related: nhresolver.go -- the resolver whose Loc-RIB reader answers both

package sysrib

import (
	"cmp"
	"maps"
	"net/netip"
	"reflect"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/rib/igpcost"
	"github.com/ze-software/ze/internal/core/rib/ribrows"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// The leaves show rib rpf declares (yang/ze-sysrib-cmd.yang), each typed
// keyword before value, in the order its proxy forwards them.
const (
	rpfLeafFamily  = "family"
	rpfLeafAddress = "address"
)

// rpfExampleLine is the whole show rib rpf line a refusal fixes a line with
// when no typed value can be kept.
const rpfExampleLine = "ze show rib rpf family ipv4/unicast address 192.0.2.1"

// routeViewReadiness is the reader of a placement whose table can be
// unavailable after it was built: the forked placement's selected projection,
// which a reset leaves incomplete until the replacement snapshot completes. The
// local Loc-RIB is always readable and does not implement it.
type routeViewReadiness interface {
	Synchronized() bool
}

// nexthopLine is the whole show rib nexthop line, which a refusal of a
// consumer that has not started or is still reading its table offers to run
// again.
const nexthopLine = "ze " + cmdShowRIBNexthop

// readConsumer answers read over the next-hop resolvers of the running
// consumer, one per route table. The main resolver's reader is the consumer's own view of the daemon
// Loc-RIB in the placement it runs in: the Loc-RIB itself internal, the
// selected projection forked. Both children of show rib read it, so neither
// crosses into another component. retry is the whole line the operator typed,
// the fix of a refusal of a consumer that has not started or is still reading
// its table.
//
// A consumer that cannot answer is refused, never read as an empty table, both
// before read (consumerResolvers) and after it: a forked reader is published
// synchronized, and a reset replaces it with a new reader rather than
// synchronizing it again, so it only goes from synchronized to unsynchronized.
// A reader still synchronized after read was synchronized for the whole read.
// One that lapsed may have answered read from a table the reset discarded, a
// miss or an unresolved next hop the replacement snapshot would not give.
func readConsumer[T any](s *sysRIB, client *routeViewClient, retry string, read func(*nhResolvers) T) (T, error) {
	var refused T
	resolvers, err := consumerResolvers(s, client, retry)
	if err != nil {
		return refused, err
	}
	answer := read(resolvers)
	if err := resolversReadable(resolvers, retry); err != nil {
		return refused, err
	}
	return answer, nil
}

// consumerResolvers answers the next-hop resolvers of the running consumer, or
// refuses a consumer that cannot answer: one with no client, one that failed,
// one that holds no resolver (withoutResolver), and a forked one whose
// projection a reset left incomplete.
func consumerResolvers(s *sysRIB, client *routeViewClient, retry string) (*nhResolvers, error) {
	if client == nil {
		return nil, routeViewNotStartedRetry(retry)
	}
	if err := client.Failure(); err != nil {
		return nil, err
	}
	resolvers := s.resolvers.Load()
	if resolvers == nil {
		return nil, client.withoutResolver(retry)
	}
	if err := resolversReadable(resolvers, retry); err != nil {
		return nil, err
	}
	return resolvers, nil
}

// resolversReadable refuses resolvers whose reader is a forked selected
// projection a reset left incomplete. They are published only over a
// synchronized reader, so an unsynchronized one was reset. Every table is read
// from the one projection, so the main table's reader answers for all of them.
func resolversReadable(resolvers *nhResolvers, retry string) error {
	view, mayLapse := resolvers.main.rib.(routeViewReadiness)
	// refuse-by-default: guards readConsumer -- the internal placement's Loc-RIB has no unavailable state, so its resolver answers as it is.
	if !mayLapse {
		return nil
	}
	if !view.Synchronized() {
		return routeViewRebuilding(retry)
	}
	return nil
}

// withoutResolver refuses a command of a consumer that holds no next-hop
// resolver. A worker that has not started has none, and one that ended
// answers its stop. A running forked worker publishes its resolver only once
// its selected projection completes a snapshot, and withdraws it when a reset
// reopens the view (routeViewWorker.reopenOnce) until the replacement snapshot
// completes: it refuses with the snapshot it is reading, the first one or a
// replacement. The internal worker publishes its resolver as it starts and
// again as it reopens, so it reaches this only in between.
func (client *routeViewClient) withoutResolver(retry string) error {
	client.mu.Lock()
	worker := client.worker
	client.mu.Unlock()
	if worker == nil {
		return routeViewNotStartedRetry(retry)
	}
	select {
	case <-worker.done:
		return client.stoppedError()
	default:
	}
	if client.health.initializing() {
		return routeViewBuilding(retry)
	}
	// Past its first snapshot, a running worker holds no resolver only while a
	// reset rebuilds it. A worker that published one after the caller looked
	// answers the same line when it runs again.
	return routeViewRebuilding(retry)
}

// initializing reports whether the consumer is still reading its first
// snapshot: no reset has begun a resynchronization, and no reconciliation has
// completed (doctor_route_view.go owns the transitions). Safe for concurrent
// use.
func (health *routeViewHealth) initializing() bool {
	health.mu.Lock()
	defer health.mu.Unlock()
	_, first := health.state.(routeViewInitializing)
	return first
}

// routeViewBuilding refuses a command that reads the selected table while the
// worker reads its first snapshot of the daemon Loc-RIB. retry is the line the
// operator typed, which answers once the snapshot completes.
func routeViewBuilding(retry string) error {
	return routeViewRefusal("The system routing view is building its selected table",
		"The system RIB has started, and its first snapshot of the daemon Loc-RIB has not completed",
		retry)
}

// routeViewRebuilding refuses a command that reads the selected table while a
// reset has discarded it and the replacement snapshot has not completed. retry
// is the line the operator typed, which answers once the snapshot completes.
func routeViewRebuilding(retry string) error {
	return routeViewRefusal("The system routing view is rebuilding its selected table",
		"A reset discarded the table this command reads, and the replacement snapshot has not completed",
		retry)
}

// rpfAnswer is show rib rpf's answer: the selected Loc-RIB path a reverse-path
// forwarding check of source would use. Every key is present; a key the lookup
// holds no value for is JSON null, so a miss writes null where a hit writes
// the matched prefix, its next hop, distance and metric, and a connected path,
// which has no gateway, writes a null next hop.
type rpfAnswer struct {
	Source        netip.Addr       `json:"source"`
	Family        string           `json:"family"`
	Found         bool             `json:"found"`
	MatchedPrefix *netip.Prefix    `json:"matched-prefix"`
	NextHop       ribrows.Address  `json:"next-hop"`
	Distance      ribrows.Distance `json:"distance"`
	Metric        *uint32          `json:"metric"`
}

// rpfLookup is a show rib rpf line judged before the consumer is asked: the
// family and the address the operator typed, a pair a longest-prefix match
// can answer.
type rpfLookup struct {
	family  family.Family
	address netip.Addr
	// instance is the network instance the line names, whose table the lookup
	// reads; the zero value reads the main table.
	instance sdk.CommandInstance
}

// rpfLookupOf judges the words the show rib rpf proxy forwards, so a line
// no lookup can answer is refused whatever state the consumer is in.
func rpfLookupOf(args []string) (rpfLookup, error) {
	familyName, addressText, err := rpfArgs(args)
	if err != nil {
		return rpfLookup{}, err
	}
	address, err := netip.ParseAddr(addressText)
	// refuse-by-default: guards routeViewCommandHandler -- the address leaf's YANG type refuses a value that does not parse, so one here reached the plugin unjudged.
	if err != nil {
		return rpfLookup{}, rpfUnjudged("the address " + addressText + " does not parse")
	}
	fam, registered := family.LookupFamily(familyName)
	// refuse-by-default: guards routeViewCommandHandler -- the family leaf is judged against the daemon's registry, which a system RIB built from the same commit holds too.
	if !registered {
		return rpfLookup{}, rpfUnjudged("the family " + familyName + " is not registered")
	}
	if err := rpfLooksUp(fam, address); err != nil {
		return rpfLookup{}, err
	}
	return rpfLookup{family: fam, address: address}, nil
}

// line is the whole show rib rpf line of the lookup, which a refusal of a
// consumer that has not started or is still reading its table offers to run
// again.
func (lookup rpfLookup) line() string {
	words := command.WithInstance(strings.Fields(cmdShowRIBRPF), lookup.instance.Name)
	return "ze " + strings.Join(words, " ") + " " + rpfLeafFamily + " " + lookup.family.String() + " " + rpfLeafAddress + " " + lookup.address.String()
}

// showRIBRPF answers lookup from the table of the instance the line names, and
// from the main table for the bare command. A table this consumer has no reader
// for holds no route, so the lookup misses: it never falls back to main.
func (set *nhResolvers) showRIBRPF(lookup rpfLookup) *rpfAnswer {
	table := lookup.instance.TableID
	if lookup.instance.Name == "" {
		table = networkinstance.DefaultTableID
	}
	resolver := set.of(table)
	if resolver == nil {
		return &rpfAnswer{Source: lookup.address, Family: lookup.family.String()}
	}
	return showRIBRPF(resolver.rib, lookup)
}

// showRIBRPF answers lookup from reader, the consumer's own LPM view of the
// Loc-RIB (readConsumer): the most specific prefix with a selectable path
// covering the address, as the Loc-RIB's LPM answers it.
func showRIBRPF(reader igpcost.Reader, lookup rpfLookup) *rpfAnswer {
	answer := &rpfAnswer{Source: lookup.address, Family: lookup.family.String()}
	path, prefix, found := reader.LPM(lookup.family, lookup.address)
	// refuse-by-default: guards routeViewCommandHandler -- a miss of a reader readConsumer proved readable is the lookup's own answer, found false with every lookup field null.
	if !found {
		return answer
	}
	metric := path.Metric
	answer.Found = true
	answer.MatchedPrefix = &prefix
	answer.NextHop = ribrows.Address(path.NextHop)
	answer.Distance = ribrows.DistanceOf(path.AdminDistance)
	answer.Metric = &metric
	return answer
}

// rpfArgs reads the words the show rib rpf proxy forwards: family, then
// address, each keyword before its value (forwardShowRIBRPF).
func rpfArgs(args []string) (familyName, address string, err error) {
	// refuse-by-default: guards rpfLookupOf -- the proxy forwards exactly the two keyword leaves, so any other shape reached the plugin unjudged.
	if len(args) != 4 {
		return "", "", rpfUnjudged("the words after it are not family <family> address <address>")
	}
	// refuse-by-default: guards rpfLookupOf -- the proxy forwards the family keyword first.
	if args[0] != rpfLeafFamily {
		return "", "", rpfUnjudged("the words after it are not family <family> address <address>")
	}
	// refuse-by-default: guards rpfLookupOf -- the proxy forwards the address keyword second.
	if args[2] != rpfLeafAddress {
		return "", "", rpfUnjudged("the words after it are not family <family> address <address>")
	}
	return args[1], args[3], nil
}

// rpfLooksUp refuses a family or an address a reverse-path lookup cannot
// answer: a family whose routes are not IP prefixes, and an address of the
// other IP version than the family's.
func rpfLooksUp(fam family.Family, address netip.Addr) error {
	fix := "ze show rib rpf family " + addressFamilyOf(address) + " address " + address.String()
	if !isCIDRFamily(fam) {
		return opererr.New("show rib rpf cannot look up family "+fam.String(),
			"A reverse-path lookup is a longest-prefix match, which only the IPv4 and IPv6 unicast and multicast families hold",
			fix)
	}
	if address.Is4() != (fam.AFI == family.AFIIPv4) {
		return opererr.New("show rib rpf cannot look up "+address.String()+" in family "+fam.String(),
			"The address and the family name different IP versions, so no prefix of the family can cover the address",
			fix)
	}
	return nil
}

// isCIDRFamily reports whether fam's routes are IP prefixes: IPv4 or IPv6,
// unicast or multicast.
func isCIDRFamily(fam family.Family) bool {
	if fam.SAFI != family.SAFIUnicast {
		if fam.SAFI != family.SAFIMulticast {
			return false
		}
	}
	if fam.AFI == family.AFIIPv4 {
		return true
	}
	return fam.AFI == family.AFIIPv6
}

// addressFamilyOf is the unicast family of address's IP version, the family a
// fix offers for the address the operator typed.
func addressFamilyOf(address netip.Addr) string {
	return familyForAddr(address).String()
}

// rpfUnjudged refuses a show rib rpf line the dispatcher should have judged
// before the plugin was asked: a guard of a defect in Ze, never an answer to
// the operator's line.
func rpfUnjudged(what string) *opererr.Error {
	return opererr.New("show rib rpf reached the system RIB unjudged: "+what,
		"The dispatcher judges the family and address leaves of show rib rpf before the system RIB reads them, so this is a defect in Ze",
		rpfExampleLine)
}

// nextHopRow is one row of show rib nexthop: a next hop the system RIB tracks,
// the number of the route table it is looked up in (254 is the main table),
// whether it resolves, the directly connected next hop it resolves to and the
// IGP metric of the way there, and the routes that depend on it, each a prefix
// and the number of its own table. One next hop in two tables is two rows. Every key
// is present on every row: an unresolved next hop has no direct next hop and
// no metric, so it writes both JSON null, and a resolved one writes both, an
// IGP metric of zero included (the null rule of E-1).
type nextHopRow struct {
	NextHop       netip.Addr         `json:"next-hop"`
	TableID       uint32             `json:"table-id"`
	Resolved      bool               `json:"resolved"`
	DirectNextHop ribrows.Address    `json:"direct-next-hop"`
	IGPMetric     *uint32            `json:"igp-metric"`
	Dependents    []nextHopDependent `json:"dependents"`
}

// nextHopDependent is one route that uses a next hop: its prefix and the number
// of the table that holds it.
type nextHopDependent struct {
	Prefix  netip.Prefix `json:"prefix"`
	TableID uint32       `json:"table-id"`
}

// addressTypes are the Go types whose value is an address or a prefix: a key
// of nextHopRow holding one of them, or a list of them, is an address field.
var addressTypes = []reflect.Type{
	reflect.TypeFor[netip.Addr](),
	reflect.TypeFor[netip.Prefix](),
	reflect.TypeFor[ribrows.Address](),
}

// nextHopRowKeys is what show rib nexthop declares about its rows, read from
// nextHopRow itself, as ribrows.CoreColumns reads show rib's columns from the
// row: its columns, every JSON key in field order, and its address fields, the
// keys whose value is an address, a prefix or a list of either. A key added to
// the row reaches the declaration with no edit there. It answers new slices on
// each call.
func nextHopRowKeys() (columns, addressFields []string) {
	row := reflect.TypeFor[nextHopRow]()
	for field := range row.Fields() {
		key, _, _ := strings.Cut(field.Tag.Get("json"), ",")
		if key == "" {
			panic("BUG: sysrib: nextHopRow field " + field.Name + " carries no json key")
		}
		columns = append(columns, key)
		value := field.Type
		if value.Kind() == reflect.Slice {
			value = value.Elem()
		}
		if slices.Contains(addressTypes, value) {
			addressFields = append(addressFields, key)
		}
	}
	return columns, addressFields
}

// nextHopAnswer is show rib nexthop's answer: its rows under next-hops, the
// plural of the row's own next-hop field, as routes holds show rib's rows.
type nextHopAnswer struct {
	NextHops []nextHopRow `json:"next-hops"`
}

// showRIBNexthop answers show rib nexthop: every next hop tracked in any table,
// resolved through that table's reader, in address order with each row's
// dependents in prefix order, a tie going to the lower table number, so both
// placements answer alike.
func (set *nhResolvers) showRIBNexthop() nextHopAnswer {
	rows := make([]nextHopRow, 0)
	for _, held := range set.all() {
		rows = held.resolver.appendNextHopRows(held.table, rows)
	}
	slices.SortFunc(rows, compareNextHopRows)
	return nextHopAnswer{NextHops: rows}
}

func compareNextHopRows(a, b nextHopRow) int {
	if order := a.NextHop.Compare(b.NextHop); order != 0 {
		return order
	}
	return cmp.Compare(a.TableID, b.TableID)
}

// appendNextHopRows appends one row per next hop tracked in table, the one the
// resolver reads.
func (r *nhResolver) appendNextHopRows(table uint32, rows []nextHopRow) []nextHopRow {
	r.mu.RLock()
	defer r.mu.RUnlock()
	for nextHop, tracked := range r.tracking {
		dependents := make([]nextHopDependent, 0, len(tracked))
		for _, dependent := range slices.SortedFunc(maps.Keys(tracked), compareDependents) {
			dependents = append(dependents, nextHopDependent{Prefix: dependent.prefix, TableID: dependent.table})
		}
		row := nextHopRowOf(nextHop, r.Resolve(nextHop), dependents)
		row.TableID = table
		rows = append(rows, row)
	}
	return rows
}

// nextHopRowOf is the row of nextHop as resolved answers it, its table left to
// the caller. The direct next
// hop and the metric are written only for a resolved next hop: Resolve answers
// zero for both when it cannot resolve, and a zero metric is a real metric.
func nextHopRowOf(nextHop netip.Addr, resolved ResolvedNH, dependents []nextHopDependent) nextHopRow {
	row := nextHopRow{NextHop: nextHop, Resolved: resolved.Resolved, Dependents: dependents}
	// refuse-by-default: guards showRIBNexthop -- an unresolved next hop keeps direct-next-hop and igp-metric null, never the zeros Resolve answers.
	if !resolved.Resolved {
		return row
	}
	metric := resolved.Metric
	row.DirectNextHop = ribrows.Address(resolved.DirectNH)
	row.IGPMetric = &metric
	return row
}

// comparePrefixes orders prefixes by address, then by length.
func comparePrefixes(a, b netip.Prefix) int {
	if order := a.Addr().Compare(b.Addr()); order != 0 {
		return order
	}
	return cmp.Compare(a.Bits(), b.Bits())
}
