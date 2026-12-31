// Design: docs/architecture/hub-architecture.md -- BGP's work before the first plugin phase
// Detail: wait.go -- how the wait of the stale candidates ends
// Related: record.go -- the stop, which wrote the record
// RFC: standards/rfc/short/rfc4724.md -- Section 4.1, stale routes kept until route selection

package retainedroutes

import (
	"errors"
	"maps"
	"net/netip"
	"slices"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/clock"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/rib/locrib"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// DefaultMaxDelay is how long a restarting start defers route selection at most
// in a network instance whose `bgp update-delay max-delay` is not written. The
// start hook and the reactor both read it, so what the hook waits for is what the
// reactor decides (reactor.UpdateDelay.DeferralBound). It ends before the
// 360 seconds after which FRR gives up the old routes of a restarting neighbor
// (docs/architecture/testing/interop.md).
//
// RFC 4724 Section 4.1: "To put an upper bound on the amount of time a router defers its route selection, an implementation MUST support a (configurable) timer that imposes this upper bound."
const DefaultMaxDelay = 120 * time.Second

// MissingPrefix is a prefix the record names and the forwarding plane no longer
// holds. It says nothing about another network instance or another table.
type MissingPrefix struct {
	// Instance is the network instance that advertised the route, empty for the
	// default one.
	Instance string
	Table    uint32
	// Family names the forwarding table, which labeled unicast shares with unicast.
	Family family.Family
	Prefix netip.Prefix
}

// Start is what one start of BGP learned from the restart record, and the wait
// of the routes it put back.
//
// Lifecycle: BeforeStart builds it before any plugin runs and gives the plugin
// server its stop function. The first reactor takes it (TakeStart). BGP calls
// JudgeNamedInstances once, when it is configured, and BoundsDecided when its
// peers start. A Start of a later reactor (WithoutHook) holds the answer of the
// storage owner alone: it puts nothing back and has nothing to end.
//
// Safe for concurrent use.
type Start struct {
	env   environment
	wait  *wait // nil when no network instance can defer
	tree  map[string]any
	named []networkinstance.Instance

	writers      []string        // the FIB writers that run for tree
	writersKnown bool            // false also for a Start that WithoutHook built
	families     []family.Family // the forwarding tables no writer that programs them loses in a restart

	ranBefore   bool
	deadlines   map[uint32]time.Time
	recordValid bool

	mu      sync.Mutex
	later   []Route // judged by JudgeNamedInstances
	missing []MissingPrefix
	lost    map[instanceFamily]LostRoutes // missing, counted by forwarding table
}

// instanceFamily names one address family of one network instance, "" for the
// default one. Where it names a forwarding table, the family is the one that
// ribevents.LocRIBTarget answers.
type instanceFamily struct {
	instance string
	family   family.Family
}

// LostRoutes says how many recorded routes of one forwarding table in one network
// instance the forwarding plane no longer holds, and names one of them. Count zero
// is an answer: it lost none.
type LostRoutes struct {
	Count int
	First netip.Prefix
}

// environment is what a Start reaches outside its input. Tests replace it.
type environment struct {
	clock           clock.Clock
	tables          *locrib.TableSet
	defaultMaxDelay time.Duration
}

var firstStart struct {
	sync.Mutex
	start *Start
}

// BeforeStart is BGP's work before the first plugin phase
// (registry.Registration.BeforeStart). It uses up the restart record, puts back
// the recorded routes of the default instance that the forwarding plane still
// holds, and starts their wait. It cannot refuse the start: it reports what
// failed and the start goes on.
func BeforeStart(input registry.BeforeStartInput) (stop func()) {
	start := newStart(input, environment{
		clock:           clock.RealClock{},
		tables:          locrib.DefaultTables(),
		defaultMaxDelay: DefaultMaxDelay,
	})
	firstStart.Lock()
	firstStart.start = start
	firstStart.Unlock()
	return func() {
		firstStart.Lock()
		if firstStart.start == start {
			firstStart.start = nil
		}
		firstStart.Unlock()
		start.stop()
	}
}

// TakeStart answers what BeforeStart found, once: the record describes the
// restart of the daemon, so only the first reactor it builds may use it. It
// answers nil to every later caller, and to one in a process whose plugin server
// called no hook.
func TakeStart() *Start {
	firstStart.Lock()
	defer firstStart.Unlock()
	start := firstStart.start
	firstStart.start = nil
	return start
}

// WithoutHook uses up the restart record for a reactor that has no answer of
// BeforeStart to take. Plugins run by then, so the routes of the record are too
// late to be put back: they are dropped. The start keeps its deadlines, and
// whether BGP ran before, which is true for a BGP that starts a second time in
// one run of the daemon.
func WithoutHook(owner storage.RestartMarkerStorage) *Start {
	grant := consume(owner, time.Now())
	return &Start{ranBefore: grant.RanBefore, deadlines: grant.Deadlines}
}

// consume uses up the record and reports each failure. A failure grants nothing.
// When the record was read and only its use could not be saved, the answer still
// says that BGP ran before.
func consume(owner storage.RestartMarkerStorage, now time.Time) storage.RestartGrant {
	grant, err := owner.ConsumeRestartMarkerTables(now)
	// refuse-by-default: guards newStart -- a record that cannot be read grants nothing, and the failure is reported
	if err != nil {
		reportConsumeFailure(err, grant.RanBefore)
		return storage.RestartGrant{RanBefore: grant.RanBefore}
	}
	if grant.RoutesFailure != nil {
		ReportRoutesFailure(grant.RoutesFailure)
	}
	return grant
}

func newStart(input registry.BeforeStartInput, env environment) *Start {
	s := &Start{env: env, tree: config.ActiveConfigMap(input.Config)}
	var grant storage.RestartGrant
	if input.Store != nil {
		owner, err := storage.RestartMarkerFor(input.Store)
		if err != nil {
			ReportMarkerFailure(OperationOpen, err, StartupFix)
		} else {
			grant = consume(owner, env.clock.Now())
		}
	}
	s.ranBefore = grant.RanBefore
	s.deadlines = grant.Deadlines
	writers, err := fibWritersOfStart(s.tree)
	if err != nil {
		// Boot refuses the same configuration. No writer is asked then, so every
		// recorded route is missing.
		reportNotKept("BGP cannot tell which plugin installs its routes, so it keeps no route of the last run", err)
	}
	s.writers = writers
	s.writersKnown = err == nil
	s.families = registry.PreservedFamilies(s.tree, writers)
	routes := s.decode(grant.Routes)

	instances, err := networkinstance.ParseMap(s.tree)
	if err != nil {
		// The configuration is validated before a start. Without its instances
		// no route can be matched to one, so every recorded one is missing.
		reportNotKept("BGP cannot read the network instances, so it keeps no route of the last run", err)
		s.addMissing(routes)
		return s
	}
	s.named = instances.Named()

	// The wait exists before the first route is put back, so nothing that ends
	// it can come too early.
	bounds := deferralBounds(s.tree, s.named, s.ranBefore, env.defaultMaxDelay)
	s.wait = startWait(env, input.EventBus, s.named, bounds)

	var now []Route
	for i := range routes {
		if s.waitsForInstance(&routes[i]) {
			s.later = append(s.later, routes[i])
		} else {
			now = append(now, routes[i])
		}
	}
	s.judge(now)
	return s
}

// decode answers the recorded routes and settles whether the record is valid.
func (s *Start) decode(raw []byte) []Route {
	if raw == nil {
		return nil
	}
	boot, err := bootIdentity()
	// refuse-by-default: guards newStart -- a record that cannot be read grants nothing, and the failure is reported
	if err != nil {
		ReportRoutesFailure(err)
		return nil
	}
	routes, err := decodeRecord(raw, boot)
	if errors.Is(err, errOtherBoot) {
		slogutil.Logger("bgp.gr").Info("BGP keeps no route of the last run: the kernel booted again since the restart was requested")
		return nil
	}
	// refuse-by-default: guards newStart -- a record that cannot be read grants nothing, and the failure is reported
	if err != nil {
		ReportRoutesFailure(err)
		return nil
	}
	s.recordValid = true
	return routes
}

// waitsForInstance reports whether route can be judged only when BGP is
// configured. Whether the device of a named instance outlived the restart is
// known once the interfaces are placed. That decides the routes of its own table,
// and those of the default table that redirect into it.
func (s *Start) waitsForInstance(route *Route) bool {
	if route.Table != networkinstance.DefaultTableID {
		return true
	}
	return slices.ContainsFunc(nextTables(&route.Path), func(table uint32) bool {
		return table != networkinstance.DefaultTableID
	})
}

// JudgeNamedInstances judges the recorded routes of the named network instances,
// and those of the default table that redirect into one. preserved answers
// whether the device of an instance outlived the restart: a table made again
// holds nothing. The caller MUST have the interfaces placed, and MUST call it
// before a route producer installs into the table of a named instance. The
// missing prefixes are final when it returns. A second call does nothing.
func (s *Start) JudgeNamedInstances(preserved func(instance string) bool) {
	s.mu.Lock()
	routes := s.later
	s.later = nil
	s.mu.Unlock()

	outlived := make(map[uint32]string, len(s.named))
	for i := range s.named {
		if preserved(s.named[i].Name) {
			outlived[s.named[i].TableID] = s.named[i].Name
		}
	}
	var ask, lost []Route
	for i := range routes {
		if standsOn(&routes[i], outlived) {
			ask = append(ask, routes[i])
		} else {
			lost = append(lost, routes[i])
		}
	}
	s.addMissing(lost)
	s.judge(ask)
}

// standsOn reports whether each table route needs is one of outlived, the tables
// of the instances whose device outlived the restart: its own, under the
// instance name it was recorded with, and each one it redirects into.
func standsOn(route *Route, outlived map[uint32]string) bool {
	if route.Table != networkinstance.DefaultTableID {
		// Every configured instance has a name, so a table that is not in the map
		// answers the empty one, which no route of a named instance carries.
		if outlived[route.Table] != route.Instance {
			return false
		}
	}
	return !slices.ContainsFunc(nextTables(&route.Path), func(table uint32) bool {
		_, known := outlived[table]
		return table != networkinstance.DefaultTableID && !known
	})
}

// judge asks the forwarding planes about routes. It puts back each one they
// still hold, and notes each other one as missing. A failed question holds
// nothing, and is reported.
//
// RFC 4724 Section 4.1: "When the Restarting Speaker restarts, it MUST retain, if possible, the forwarding state for the BGP routes in the Loc-RIB and MUST mark them as stale."
func (s *Start) judge(routes []Route) {
	if len(routes) == 0 {
		return
	}
	held, err := registry.ForwardingStateHeld(s.tree, s.writers, forwardingRoutes(routes))
	if err != nil {
		ReportRoutesFailure(err)
	}
	var lost []Route
	kept := 0
	for i := range routes {
		if !held[i] {
			lost = append(lost, routes[i])
			continue
		}
		if s.putBack(&routes[i]) {
			kept++
		}
	}
	s.addMissing(lost)
	slogutil.Logger("bgp.gr").Info("BGP compared the routes of the last run with the forwarding plane",
		"recorded", len(routes), "missing", len(lost), "kept-until-selection", kept)
}

// putBack stores route as a stale candidate, unless nothing would end its wait.
func (s *Start) putBack(route *Route) bool {
	if !s.wait.holds(route.Instance) {
		return false
	}
	rib, err := s.env.tables.Table(route.Table)
	// refuse-by-default: guards judge -- a route that was not put back is not counted as kept
	if err != nil {
		var problem textbuf.Buffer
		problem.Str("BGP cannot put the route ").Str(route.Prefix.String()).Str(" of the last run back in table ").Uint32(route.Table)
		reportNotKept(problem.String(), err)
		return false
	}
	path := route.Path
	path.Source = Source
	rib.InsertStale(route.Family, route.Prefix, path)
	// The wait can end while this runs. Its sweep then may have passed already.
	if !s.wait.holds(route.Instance) {
		rib.RemoveStaleFamily(route.Family, Source, path.Instance)
		return false
	}
	return true
}

func (s *Start) addMissing(routes []Route) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range routes {
		s.missing = append(s.missing, MissingPrefix{
			Instance: routes[i].Instance, Table: routes[i].Table,
			Family: routes[i].Family, Prefix: routes[i].Prefix,
		})
		if s.lost == nil {
			s.lost = make(map[instanceFamily]LostRoutes)
		}
		key := instanceFamily{instance: routes[i].Instance, family: routes[i].Family}
		lost := s.lost[key]
		if lost.Count == 0 {
			lost.First = routes[i].Prefix
		}
		lost.Count++
		s.lost[key] = lost
	}
}

// RanBefore reports whether this start is a restarting one: BGP ran with graceful
// restart on this database before, however that run ended. It depends on no
// window, and it says nothing about what the forwarding plane kept.
//
// RFC 4724 Section 4: "In the following sections, "Restarting Speaker" refers to a router whose BGP has restarted, and "Receiving Speaker" refers to a router that peers with the restarting speaker."
func (s *Start) RanBefore() bool { return s.ranBefore }

// Deadlines answers the end of each restart window that is still open, by route
// table.
func (s *Start) Deadlines() map[uint32]time.Time { return maps.Clone(s.deadlines) }

// RecordValid reports whether the stop recorded its routes on this boot of the
// kernel and the whole record was read back. It says nothing about one route.
func (s *Start) RecordValid() bool { return s.recordValid }

// Missing answers the recorded prefixes the forwarding plane no longer holds.
// It is final once JudgeNamedInstances returned.
func (s *Start) Missing() []MissingPrefix {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.missing)
}

// Lost answers what Missing lists of the forwarding table of the BGP family fam in one
// network instance, "" for the default one, without a copy of the list. A missing route
// counts for each family that uses the table, so for unicast and labeled unicast alike:
// the record holds only the winner of a prefix, and cannot say whether the other family
// had a route for it too. It is final once JudgeNamedInstances returned.
func (s *Start) Lost(instance string, fam family.Family) LostRoutes {
	table, _ := ribevents.LocRIBTarget(fam)
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.lost[instanceFamily{instance: instance, family: table}]
}

// StaleState says whether the routes of the last run stay in place for one address
// family in one network instance until BGP has selected its routes again, and why
// not.
type StaleState uint8

const (
	StaleUnspecified StaleState = iota // no answer: Start.StaleState never gives it
	// StaleKept: BGP still waits with its route selection.
	StaleKept
	// StaleSelectionOver: the wait ended, and what nothing refreshed is removed.
	StaleSelectionOver
	// StaleTableSwept: BGP still waits for this family. The wait of another family that
	// uses the same forwarding table ended, and took a route of the last run out of it.
	StaleTableSwept
	// StaleNeverWaited: the instance waits for nothing, because its max-delay is 0, so
	// no route was put back. A Start that WithoutHook built answers it too.
	StaleNeverWaited
)

// StaleState answers for the BGP family fam in one network instance, "" for the
// default one. bgp-rib releases labeled unicast and unicast each on its own, but both
// are in one forwarding table: what the end of one removes there counts for the other.
func (s *Start) StaleState(instance string, fam family.Family) StaleState {
	return s.wait.staleState(instance, fam)
}

// Selecting reports whether some network instance still waits for the end of its
// route selection.
func (s *Start) Selecting() bool { return s.wait.runs() }

// ForwardingPreserved reports whether FamilyPreserved is true for any family. It
// says nothing about the last run: RecordValid does.
func (s *Start) ForwardingPreserved() bool { return len(s.families) > 0 }

// NoWriterKeepsRoutes reports that the FIB writers of this start are known, and
// that none of them keeps a route over a restart. A caller MUST NOT read false as
// "the routes were kept": the writers can be unknown, and one can keep its routes
// where another loses the same family. FamilyPreserved says that.
func (s *Start) NoWriterKeepsRoutes() bool {
	return s.writersKnown && !registry.ForwardingStatePreserved(s.tree, s.writers)
}

// FamilyPreserved reports whether the FIB writers that run for the configuration
// of this start keep the routes of the BGP family fam over a restart: one of them
// declares the forwarding table of the family, and each one that declares it keeps
// its routes.
//
// The routes of that table are the whole forwarding state of labeled unicast,
// because ze binds no label of its own to such a route. A ze that binds one MUST ask
// for the entry of that label here too, because the neighbors then send to it.
func (s *Start) FamilyPreserved(fam family.Family) bool {
	table, _ := ribevents.LocRIBTarget(fam)
	return slices.Contains(s.families, table)
}

// WritersLosingFamily answers the FIB writers of this start that declare the
// forwarding table of the BGP family fam and do not claim to keep their routes over
// a restart, by name.
func (s *Start) WritersLosingFamily(fam family.Family) []string {
	table, _ := ribevents.LocRIBTarget(fam)
	return registry.WritersLosingFamily(s.tree, s.writers, table)
}

// BoundsDecided says how long the reactor defers at most, over every network
// instance, when it starts its first peers. The wait of the stale candidates
// starts again with it, or ends at once when longest is zero. Only the first
// call counts.
func (s *Start) BoundsDecided(longest time.Duration) { s.wait.boundsDecided(longest) }

func (s *Start) stop() { s.wait.endAll("ze stops") }
