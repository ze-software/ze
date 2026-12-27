// Design: docs/features/dns-resolver.md -- the router's resolvers: resolv.conf and Ze's own lookups
// Design: docs/architecture/resolve.md -- Ze never reads or uses resolv.conf; opt-in writer off appliance
// Related: resolv_linux.go -- the file write on Linux
// Related: system.go -- ExtractSystemConfig, the static name-servers and the path
// Related: dns_no_server.go -- doctor-dns-no-server waiting-name tracker and DaemonDNSState snapshot

package system

import (
	"errors"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/core/clock"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/dnssource"
	"github.com/ze-software/ze/internal/core/network"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/pkg/ze"
)

// ResolverOrigin is a lease protocol registered with RegisterResolverOrigin.
// Its rank is the order that protocol's sources appear in the selection and
// any generated resolv.conf. The zero value is no registered origin: a source
// built from it names nothing and Resolvers.SetLease refuses it.
type ResolverOrigin struct {
	rank uint16
	name string
}

// resolverOriginRegistry holds every registered origin. Each lease producer
// registers its own from its package, so adding a lease protocol edits only
// that protocol's package: the order is the ranks, each one declared beside
// its producer. Safe for concurrent use.
type resolverOriginRegistry struct {
	mu    sync.Mutex
	names map[string]uint16
	ranks map[uint16]string
}

var resolverOrigins resolverOriginRegistry

// RegisterResolverOrigin registers the lease protocol name with rank and
// answers the origin its sources are built from. A lower rank lists first. It
// MUST be called from a package-level declaration or init(): rank zero, an
// empty name, or a name or rank already registered is a Ze defect, and it
// panics.
func RegisterResolverOrigin(name string, rank uint16) ResolverOrigin {
	return resolverOrigins.register(name, rank)
}

func (g *resolverOriginRegistry) register(name string, rank uint16) ResolverOrigin {
	if name == "" {
		panic("BUG: resolver origin registered with no name")
	}
	if rank == 0 {
		panic("BUG: resolver origin " + name + " registered with rank 0, which names no origin")
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if _, taken := g.names[name]; taken {
		panic("BUG: resolver origin " + name + " registered twice")
	}
	if holder, taken := g.ranks[rank]; taken {
		panic("BUG: resolver origin " + name + " registered with the rank of " + holder)
	}
	if g.names == nil {
		g.names = make(map[string]uint16)
		g.ranks = make(map[uint16]string)
	}
	g.names[name] = rank
	g.ranks[rank] = name
	return ResolverOrigin{rank: rank, name: name}
}

// Source names the lease of this origin's client on iface and unit.
func (o ResolverOrigin) Source(iface, unit string) ResolverSource {
	return ResolverSource{origin: o, iface: iface, unit: unit}
}

// ResolverSource names one lease that supplied resolver servers: one client,
// keyed by its registered origin, interface and unit. Build it with
// ResolverOrigin.Source; the zero value names no source and
// Resolvers.SetLease refuses it.
type ResolverSource struct {
	origin ResolverOrigin
	iface  string
	unit   string
}

// lease is what one source supplied, when, and until when.
type lease struct {
	servers  []netip.Addr
	received time.Time
	end      leaseEnd
}

// LeaseValidity is how long a lease's servers stay usable, counted from the
// moment the registry records them. Build a bounded one with ValidFor; the
// zero value is UntilWithdrawn, a named state.
//
// It is a span, never an instant: a producer reads its own clock, which need
// not be the registry's, and an instant read on one clock and compared on
// the other ends the lease early or late.
type LeaseValidity struct {
	lifetime time.Duration
	bounded  bool
}

// UntilWithdrawn keeps a lease's servers until its producer sets or
// withdraws the source again: an IPCP lease or an infinite DHCP lease.
var UntilWithdrawn = LeaseValidity{}

// ValidFor keeps a lease's servers for lifetime from the moment the registry
// records them, measured on the registry's clock, after which the registry
// withdraws them as if the producer had sent an empty list. A lifetime of
// zero or less withdraws the source at once.
func ValidFor(lifetime time.Duration) LeaseValidity {
	return LeaseValidity{lifetime: lifetime, bounded: true}
}

// from anchors the validity on now, the registry's time of receipt.
func (v LeaseValidity) from(now time.Time) leaseEnd {
	if !v.bounded {
		return leaseEnd{}
	}
	return leaseEnd{at: now.Add(v.lifetime), bounded: true}
}

// leaseEnd is the registry-clock instant a recorded lease ends; the zero
// value is a lease that stays until withdrawn.
type leaseEnd struct {
	at      time.Time
	bounded bool
}

// expired reports whether the lease ended at or before now.
func (e leaseEnd) expired(now time.Time) bool {
	if !e.bounded {
		return false
	}
	return !now.Before(e.at)
}

// same reports whether e and other end at the same instant, or both stay
// until withdrawn.
func (e leaseEnd) same(other leaseEnd) bool {
	if e.bounded != other.bounded {
		return false
	}
	return e.at.Equal(other.at)
}

// routerDNSSourcePath is the config path of the router consumer's list.
const routerDNSSourcePath = "system dns-source"

// routerDefault is the router consumer's built-in default list: the static
// name-servers when any are configured, else every learned record.
// RFC 3646 Section 6: "Where DNS parameters such as the domain searchlist or
// DNS servers have been manually configured, these parameters SHOULD NOT be
// overridden by DHCP." First-usable over configured then received is exactly
// that order.
var routerDefault = dnssource.StatedDefault(routerDNSSourcePath, dnssource.FamilyAll, dnssource.AudienceZe,
	dnssource.ModeFirstUsable, dnssource.ClassConfigured, dnssource.ClassReceived)

// Resolvers is the router's resolver registry and the only writer of
// resolv.conf. It records the resolver servers each source supplied, selects
// the router's servers from them with the shared rule (dnssource.Select over
// the router's list), rewrites the file from that selection, and hands every
// change to its watchers (Ze's internal resolver) and, once PublishOn wires a
// bus, to the system-dns event. Withdrawing one source removes that source's
// servers and no other's.
//
// Under the router's built-in default the selection is the static
// name-servers alone when any are configured, otherwise every learned
// record's servers ordered by origin rank (DHCPv4, DHCPv6, PPP, RA), each
// group by interface then unit, each in the order its source sent them, and a
// server already listed is not repeated.
//
// A lease with a bounded validity is withdrawn when it ends, by one timer
// armed to the earliest end (no goroutine per lease): an expired lease never
// reaches the file, the internal resolver or the event.
//
// The zero value is ready to use: it writes nothing until Configure names a
// path, it never reads any resolv.conf, and it selects with the router's
// built-in default list until Configure hands it another. Safe for
// concurrent use.
type Resolvers struct {
	mu              sync.Mutex
	path            string                   // empty: writing disabled
	static          []netip.Addr             // usable system { name-server } entries
	staticSources   map[netip.Addr]string    // source-address text per usable static entry
	staticPorts     map[netip.Addr]uint16    // optional non-default port per usable static entry
	staticInstances map[netip.Addr]string    // normalized network-instance device per usable static entry
	staticHeld      bool                     // true when any system { name-server } entry is configured
	firstSourceless string                   // first configured system name-server entry lacking a usable source-address
	list            dnssource.List           // system dns-source; zero: the built-in default
	leases          map[ResolverSource]lease // non-empty server lists only
	// holdWrites keeps startup selections and leases in memory until Configure
	// runs after startup succeeds.
	holdWrites bool

	// fleetFrozenCheck, reportNoServer, and waiting* back doctor-dns-no-server
	// (dns_no_server.go).
	fleetFrozenCheck  func() bool
	reportNoServer    bool
	waitingNames      []string
	waitingSeen       map[string]struct{}
	waitingExtraSeen  map[string]struct{}
	waitingExtraCount int

	// written is a guard: an empty server set rewrites the file only once ze
	// has written servers to it, so a resolv.conf ze never managed is never
	// replaced by an empty one.
	written       bool
	last          []string           // the servers the file holds, valid when written
	lastInstances []string           // normalized network-instance devices aligned with snapshot.Router.Servers
	snapshot      dnssource.Snapshot // the current published state
	// consumers holds each consumer's last Publication, keyed by its name;
	// the registry names no consumer, it keeps what each one publishes.
	consumers map[string][]dnssource.ConsumerSelection
	// metrics is nil until SetMetrics hands the registry its collectors.
	metrics *resolverMetrics
	clock   clock.Clock // nil: the real clock
	expiry  clock.Timer // armed to the earliest lease end; nil until one is bounded

	// notifyMu serializes delivery to watchers, so each watcher sees the
	// snapshots in sequence order. It is taken before mu, never inside it.
	notifyMu         sync.Mutex
	delivered        uint64
	watchers         map[uint64]func(*dnssource.Snapshot)
	instanceWatchers map[uint64]func(*dnssource.Snapshot, []string)
	watcherNext      uint64
}

// errUnnamedResolverSource refuses the zero ResolverSource: servers recorded
// under it could never be withdrawn by the lease that supplied them.
var errUnnamedResolverSource = errors.New("resolver servers from an unnamed source: build the source with Source on the origin RegisterResolverOrigin returned")

// processResolvers is the daemon's resolver registry. Ze never reads
// resolv.conf on any platform; servers come exclusively from configured
// name-server entries and dynamically learned leases.
var processResolvers Resolvers

// ProcessResolvers answers the daemon's resolver registry: the hub configures
// it and every lease producer (the DHCP and PPPoE clients) sets its lease on
// it.
func ProcessResolvers() *Resolvers { return &processResolvers }

// errNoRouterList refuses a Configure with no router list: the config's
// system dns-source was not read (ExtractSystemConfig logged why), so the
// registry keeps the list it selects with now rather than guess one.
var errNoRouterList = errors.New("the router's dns-source list could not be read from the config, so Ze keeps its current resolvers\n" +
	"run ze config validate to see why system dns-source is refused")

// Prepare publishes the startup selection from configured name-servers and
// already-recorded leases to in-memory watchers without touching resolv.conf
// (neither reading the host file nor writing an output file). Lease changes
// arriving during startup also stay in memory until Configure runs after
// engine startup and PID creation succeed. A zero list is refused and changes
// nothing.
func (r *Resolvers) Prepare(static []NameServer, list dnssource.List) error {
	if list.IsZero() {
		return errNoRouterList
	}
	parsed := parseConfiguredNameServers(static)
	r.mu.Lock()
	r.holdWrites = true
	r.list = list
	r.static = parsed.usable
	r.staticSources = parsed.sources
	r.staticPorts = parsed.ports
	r.staticInstances = parsed.instances
	r.staticHeld = parsed.held
	r.firstSourceless = parsed.firstSourceless
	reportAction, err := r.refresh()
	r.mu.Unlock()
	r.syncNoServerReport(reportAction)
	r.deliver()
	return err
}

// Configure sets the resolv.conf output path for other programs (empty
// disables writing; ignored on the appliance), the static name-servers and
// the router's dns-source list, and rewrites the output file when configured
// on a platform that supports it. After Prepare the hub MUST wait for engine
// startup and PID creation before calling Configure. It also calls it on
// every reload. A name-server that is not an IP address is dropped with a
// warning: YANG types the leaf as an address, so only a Ze defect reaches
// that branch. A zero list is refused and changes nothing.
func (r *Resolvers) Configure(path string, static []NameServer, list dnssource.List) error {
	if list.IsZero() {
		return errNoRouterList
	}
	if !resolvConfSupported {
		path = ""
	}
	parsed := parseConfiguredNameServers(static)
	r.mu.Lock()
	r.holdWrites = false
	r.list = list
	if path != r.path {
		r.written = false
	}
	r.path = path
	r.static = parsed.usable
	r.staticSources = parsed.sources
	r.staticPorts = parsed.ports
	r.staticInstances = parsed.instances
	r.staticHeld = parsed.held
	r.firstSourceless = parsed.firstSourceless
	reportAction, err := r.refresh()
	r.mu.Unlock()
	r.syncNoServerReport(reportAction)
	r.deliver()
	return err
}

// SetLease records the servers source's lease now carries, valid as validity
// says, and rewrites the file. An empty list, or a validity already ended,
// withdraws the source: its lease ended, or its latest reply carried no
// resolver servers. A server that is not an IP address is dropped with a
// warning naming the source.
func (r *Resolvers) SetLease(source ResolverSource, servers []string, validity LeaseValidity) error {
	if source.origin.rank == 0 {
		return errUnnamedResolverSource
	}
	parsed := parseServers(servers, source.origin.name, source.iface)
	r.mu.Lock()
	r.setLeaseLocked(source, parsed, validity)
	reportAction, err := r.refresh()
	r.mu.Unlock()
	r.syncNoServerReport(reportAction)
	r.deliver()
	return err
}

// setLeaseLocked records servers for source, or withdraws it when there are
// none or validity already ended. The caller MUST hold r.mu.
func (r *Resolvers) setLeaseLocked(source ResolverSource, servers []netip.Addr, validity LeaseValidity) {
	now := r.now()
	if len(servers) == 0 {
		delete(r.leases, source)
		return
	}
	end := validity.from(now)
	if end.expired(now) {
		delete(r.leases, source)
		return
	}
	if r.leases == nil {
		r.leases = make(map[ResolverSource]lease)
	}
	received := now
	// A source that sets the servers and the validity it already holds (a reply
	// that repeats the lease) changes nothing, so it keeps its received time:
	// refresh then sees no change and publishes no snapshot.
	if held, recorded := r.leases[source]; recorded && slices.Equal(held.servers, servers) && held.end.same(end) {
		received = held.received
	}
	r.leases[source] = lease{servers: servers, received: received, end: end}
}

// now answers the registry's clock's time.
func (r *Resolvers) now() time.Time {
	if r.clock == nil {
		return time.Now()
	}
	return r.clock.Now()
}

// expire is the expiry timer's callback: it withdraws every lease whose
// validity ended, then publishes the change as SetLease does.
func (r *Resolvers) expire() {
	r.mu.Lock()
	path := r.path
	reportAction, err := r.refresh()
	r.mu.Unlock()
	r.syncNoServerReport(reportAction)
	if err != nil {
		slogutil.Logger("dns.resolv").Warn("resolv.conf write failed after a lease expired", "code", "doctor-write-destination", "path", path, "err", err)
	}
	r.deliver()
}

// armExpiryLocked arms the one expiry timer to the earliest end of a bounded
// lease, or stops it when no lease ends. The caller MUST hold r.mu.
func (r *Resolvers) armExpiryLocked(now time.Time) {
	var earliest time.Time
	for _, held := range r.leases {
		if !held.end.bounded {
			continue
		}
		if earliest.IsZero() || held.end.at.Before(earliest) {
			earliest = held.end.at
		}
	}
	if earliest.IsZero() {
		if r.expiry != nil {
			r.expiry.Stop()
		}
		return
	}
	wait := earliest.Sub(now)
	if r.expiry == nil {
		clk := r.clock
		if clk == nil {
			clk = clock.RealClock{}
		}
		r.expiry = clk.AfterFunc(wait, r.expire)
		return
	}
	r.expiry.Stop()
	r.expiry.Reset(wait)
}

// Servers answers the router's currently selected DNS servers.
func (r *Resolvers) Servers() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return serverTexts(r.snapshot.Router.Servers)
}

// Snapshot answers the current state: every record and the router's
// selection. The value is shared; the caller MUST NOT modify its slices.
func (r *Resolvers) Snapshot() dnssource.Snapshot {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.snapshot
}

// ServerNetworkInstances answers the normalized network-instance device names
// aligned with Snapshot().Router.Servers. Nil means every server uses the
// default instance.
func (r *Resolvers) ServerNetworkInstances() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.lastInstances)
}

func (r *Resolvers) snapshotWithInstances() (dnssource.Snapshot, []string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.snapshot, slices.Clone(r.lastInstances)
}

// Watch registers fn, calls it at once with the current snapshot, then on
// every change, in sequence order, until the returned stop is called. fn
// runs on the goroutine that made the change and MUST NOT call back into r
// (Configure, SetLease, Watch). The caller MUST call stop when fn's receiver
// goes away.
func (r *Resolvers) Watch(fn func(*dnssource.Snapshot)) (stop func()) {
	r.notifyMu.Lock()
	defer r.notifyMu.Unlock()
	if r.watchers == nil {
		r.watchers = make(map[uint64]func(*dnssource.Snapshot))
	}
	id := r.watcherNext
	r.watcherNext++
	r.watchers[id] = fn
	current := r.Snapshot()
	fn(&current)
	return func() {
		r.notifyMu.Lock()
		defer r.notifyMu.Unlock()
		delete(r.watchers, id)
	}
}

// WatchWithInstances registers fn, calls it at once with the current snapshot
// and its aligned normalized network-instance device names, then on every
// change until the returned stop is called.
func (r *Resolvers) WatchWithInstances(fn func(*dnssource.Snapshot, []string)) (stop func()) {
	r.notifyMu.Lock()
	defer r.notifyMu.Unlock()
	if r.instanceWatchers == nil {
		r.instanceWatchers = make(map[uint64]func(*dnssource.Snapshot, []string))
	}
	id := r.watcherNext
	r.watcherNext++
	r.instanceWatchers[id] = fn
	current, instances := r.snapshotWithInstances()
	fn(&current, instances)
	return func() {
		r.notifyMu.Lock()
		defer r.notifyMu.Unlock()
		delete(r.instanceWatchers, id)
	}
}

// PublishOn emits every snapshot on bus as (system-dns, snapshot), starting
// with the current one, and answers each (system-dns, snapshot-request) by
// emitting the current snapshot again, so a consumer plugin that subscribes
// late, in this process or another, gets the state without waiting for a
// change. The caller MUST call the returned stop before bus goes away.
func (r *Resolvers) PublishOn(bus ze.EventBus) (stop func()) {
	stopWatch := r.Watch(func(snapshot *dnssource.Snapshot) { emitDNSSnapshot(bus, snapshot) })
	stopRequests := dnssource.SnapshotRequest.Subscribe(bus, func() {
		current := r.Snapshot()
		emitDNSSnapshot(bus, &current)
	})
	stopPublications := dnssource.PublicationEvent.Subscribe(bus, func(publication *dnssource.Publication) {
		if err := r.SetPublication(publication); err != nil {
			slogutil.Logger("dns.resolv").Warn("system-dns selection not kept", "code", diagnostic.CodeDoctorInternalDefect, "err", err)
		}
	})
	return func() {
		stopPublications()
		stopRequests()
		stopWatch()
	}
}

// errUnnamedConsumer refuses a publication with no consumer name: the
// registry could never replace it, so it would stand after the consumer left.
var errUnnamedConsumer = errors.New("a dns-source selection was published with no consumer name, so show system dns cannot attribute it\n" +
	"the publishing plugin MUST set Publication.Consumer to its plugin name")

// errWithdrawalWithSelections refuses a withdrawal that also carries
// selections: the registry cannot both forget the consumer and keep them.
var errWithdrawalWithSelections = errors.New("a dns-source withdrawal carried selections, so the registry kept the consumer's previous ones\n" +
	"the publishing plugin MUST send dnssource.NewWithdrawal, which carries none, when it stops")

// SetPublication replaces the selections kept for publication's consumer
// with its set. An empty set keeps the consumer listed with no selection,
// which is what a consumer with no list publishes. A withdrawal forgets the
// consumer, so show system dns lists it as absent, the state of a plugin
// that is not running; it is not counted as a selection change. The
// publication is not modified, and its slices are kept as they are: a
// publisher MUST NOT modify a Publication after it emits it.
func (r *Resolvers) SetPublication(publication *dnssource.Publication) error {
	if publication.Consumer == "" {
		return errUnnamedConsumer
	}
	if publication.Withdrawn && len(publication.Selections) != 0 {
		return errWithdrawalWithSelections
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if publication.Withdrawn {
		delete(r.consumers, publication.Consumer)
		return nil
	}
	if r.consumers == nil {
		r.consumers = make(map[string][]dnssource.ConsumerSelection)
	}
	previous, held := r.consumers[publication.Consumer]
	r.consumers[publication.Consumer] = publication.Selections
	if held && r.metrics != nil && !dnssource.SameSelections(previous, publication.Selections) {
		r.metrics.selectionChanged(publication.Consumer)
	}
	return nil
}

// Consumers answers every consumer's last publication, sorted by consumer
// name, so show system dns and ze doctor read one stable order. The router
// is not among them: its selection is Snapshot().Router. The slices are
// shared; the caller MUST NOT modify them.
func (r *Resolvers) Consumers() []dnssource.Publication {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]dnssource.Publication, 0, len(r.consumers))
	for consumer, selections := range r.consumers {
		out = append(out, dnssource.Publication{Consumer: consumer, Selections: selections})
	}
	slices.SortFunc(out, func(a, b dnssource.Publication) int { return strings.Compare(a.Consumer, b.Consumer) })
	return out
}

// emitDNSSnapshot publishes one snapshot. Delivery is best effort: a failure
// is logged at WARN, and the next change or request publishes again.
func emitDNSSnapshot(bus ze.EventBus, snapshot *dnssource.Snapshot) {
	if _, err := dnssource.SnapshotEvent.Emit(bus, snapshot); err != nil {
		slogutil.Logger("dns.resolv").Warn("system-dns snapshot not published", "code", diagnostic.CodeDoctorInternalDefect, "sequence", snapshot.Sequence, "err", err)
	}
}

// deliver hands the current snapshot to every watcher when it is newer than
// the last one delivered. It MUST be called without r.mu held.
func (r *Resolvers) deliver() {
	r.notifyMu.Lock()
	defer r.notifyMu.Unlock()
	current, instances := r.snapshotWithInstances()
	if current.Sequence == r.delivered {
		return
	}
	r.delivered = current.Sequence
	for _, fn := range r.watchers {
		fn(&current)
	}
	for _, fn := range r.instanceWatchers {
		fn(&current, instances)
	}
}

// refresh withdraws every lease whose validity ended, re-arms the expiry
// timer, recomputes the snapshot from the recorded sources with the router's
// list, and writes the file when its servers changed. A new snapshot, with
// the next Sequence, replaces the current one only when its records or the
// router's selection changed, so a Configure or SetLease that changes
// nothing delivers and publishes nothing. The caller MUST hold r.mu.
func (r *Resolvers) refresh() (noServerReportAction, error) {
	now := r.now()
	for source, held := range r.leases {
		if held.end.expired(now) {
			delete(r.leases, source)
		}
	}
	r.armExpiryLocked(now)
	list := r.list
	// The zero Resolvers selects with the built-in default until Configure
	// hands it a list it read; Configure itself refuses a zero list.
	// refuse-by-default: guards Configure -- a zero list here is the zero Resolvers, never a refused config
	if list.IsZero() {
		list = routerDefault
	}
	records := r.records()
	candidates := dnssource.Candidates{
		dnssource.ClassConfigured: r.static,
		dnssource.ClassReceived:   list.Received(records, now),
	}
	var held map[dnssource.Class]bool
	if r.staticHeld {
		held = map[dnssource.Class]bool{dnssource.ClassConfigured: true}
	}
	selection := dnssource.SelectWithHeld(list, candidates, held)
	router := dnssource.NewConsumerSelection(list, "", selection)
	router.ServerSources = serverSourcesFor(list, candidates, selection, r.staticSources)
	router.ServerPorts = serverPortsFor(list, candidates, selection, r.staticPorts)
	instances := serverInstancesFor(list, candidates, selection, r.staticInstances)
	// Sequence 0 is the zero Resolvers' snapshot, which was never delivered,
	// so the first refresh always publishes.
	if r.snapshot.Sequence == 0 || !dnssource.SameRecords(records, r.snapshot.Records) || !router.Equal(&r.snapshot.Router) || !slices.Equal(instances, r.lastInstances) {
		r.snapshot = dnssource.Snapshot{
			Sequence: r.snapshot.Sequence + 1,
			Records:  records,
			Router:   router,
		}
		r.lastInstances = slices.Clone(instances)
	}
	reportAction := noServerReportNone
	if len(selection.Servers) > 0 {
		if len(r.waitingNames) > 0 {
			r.clearWaitingNamesLocked()
			if r.reportNoServer {
				reportAction = noServerReportClear
			}
		}
	} else if len(r.waitingNames) > 0 && r.reportNoServer {
		reportAction = noServerReportRefresh
	}
	return reportAction, r.flush(serverTexts(selection.Servers))
}

// records answers every recorded lease as a fresh record, in received-class
// order. The caller MUST hold r.mu.
func (r *Resolvers) records() []dnssource.Record {
	records := make([]dnssource.Record, 0, len(r.leases))
	for source, held := range r.leases {
		records = append(records, dnssource.Record{
			Origin:    source.origin.name,
			Rank:      source.origin.rank,
			Interface: source.iface,
			Unit:      source.unit,
			Addresses: slices.Clone(held.servers),
			Received:  held.received,
			Expires:   held.end.at,
		})
	}
	slices.SortFunc(records, func(a, b dnssource.Record) int { return dnssource.CompareRecords(&a, &b) })
	return records
}

// flush writes servers to the file when they changed. The caller MUST hold
// r.mu.
func (r *Resolvers) flush(servers []string) error {
	if !resolvConfSupported {
		return nil
	}
	if r.holdWrites {
		return nil
	}
	if r.path == "" {
		return nil
	}
	if len(servers) == 0 && !r.written {
		return nil
	}
	if r.written && slices.Equal(servers, r.last) {
		return nil
	}
	if err := writeResolvFile(r.path, servers); err != nil {
		return err
	}
	r.written = true
	r.last = servers
	return nil
}

type configuredNameServers struct {
	usable          []netip.Addr
	sources         map[netip.Addr]string
	ports           map[netip.Addr]uint16
	instances       map[netip.Addr]string
	held            bool
	firstSourceless string
}

// parseConfiguredNameServers splits configured system name-server entries into
// usable addresses, their source-address text, whether any entry is configured
// (held), and the first configured address lacking a usable source-address
// (firstSourceless). held is true whenever at least one entry is configured
// (even if none has a usable source-address), so ClassConfigured holds its
// position under ModeFirstUsable (AC-25).
func parseConfiguredNameServers(entries []NameServer) configuredNameServers {
	if len(entries) == 0 {
		return configuredNameServers{}
	}
	out := configuredNameServers{
		held:    true,
		usable:  make([]netip.Addr, 0, len(entries)),
		sources: make(map[netip.Addr]string, len(entries)),
	}
	for _, entry := range entries {
		addr, port, err := parseConfiguredNameServerAddr(strings.TrimSpace(entry.Address))
		if err != nil {
			slogutil.Logger("dns.resolv").Warn("resolver server dropped: not an IP address",
				"code", codeDoctorServiceNotStarted,
				"origin", "system name-server", "server", entry.Address, "err", err)
			continue
		}
		addr = addr.Unmap()
		src, err := network.ParseSourceAddress(entry.SourceAddress)
		if err != nil {
			if out.firstSourceless == "" {
				out.firstSourceless = addr.String()
			}
			slogutil.Logger("dns.resolv").Warn("system name-server skipped: unusable source-address",
				"code", codeDoctorServiceNotStarted,
				"server", addr.String(), "source-address", entry.SourceAddress, "err", err,
				"fix", "set system name-server "+addr.String()+" source-address auto")
			continue
		}
		if src.IsListener() {
			if out.firstSourceless == "" {
				out.firstSourceless = addr.String()
			}
			slogutil.Logger("dns.resolv").Warn("system name-server skipped: source-address listener is not supported",
				"code", codeDoctorServiceNotStarted,
				"server", addr.String(),
				"fix", "set system name-server "+addr.String()+" source-address auto")
			continue
		}
		if err := network.CheckSourceFamily(src, addr.String()); err != nil {
			if out.firstSourceless == "" {
				out.firstSourceless = addr.String()
			}
			slogutil.Logger("dns.resolv").Warn("system name-server skipped: source-address family mismatch",
				"code", codeDoctorServiceNotStarted,
				"server", addr.String(), "source-address", src.String(), "err", err,
				"fix", "set system name-server "+addr.String()+" source-address auto")
			continue
		}
		out.usable = append(out.usable, addr)
		out.sources[addr] = src.String()
		if port != 0 {
			if out.ports == nil {
				out.ports = make(map[netip.Addr]uint16)
			}
			out.ports[addr] = port
		}
		if inst := network.NormalizeDevice(entry.NetworkInstance); inst != "" {
			if out.instances == nil {
				out.instances = make(map[netip.Addr]string)
			}
			out.instances[addr] = inst
		}
	}
	return out
}

func parseConfiguredNameServerAddr(raw string) (netip.Addr, uint16, error) {
	if addr, err := netip.ParseAddr(raw); err == nil {
		return addr, 0, nil
	}
	ap, err := netip.ParseAddrPort(raw)
	if err != nil {
		return netip.Addr{}, 0, err
	}
	if ap.Port() == 0 {
		return netip.Addr{}, 0, errors.New("DNS server port must be 1-65535")
	}
	return ap.Addr(), ap.Port(), nil
}

func alignConfiguredServerValues[T comparable](
	list dnssource.List,
	candidates dnssource.Candidates,
	selection dnssource.Selection,
	staticValues map[netip.Addr]T,
	omitWhenAllZero bool,
) []T {
	if len(selection.Servers) == 0 {
		return nil
	}
	if omitWhenAllZero && len(staticValues) == 0 {
		return nil
	}
	if !slices.Contains(selection.Used, dnssource.ClassConfigured) {
		return nil
	}
	byAddr := make(map[netip.Addr]T, len(selection.Servers))
	for _, class := range list.Sources() {
		for _, addr := range candidates[class] {
			if !dnssource.Usable(addr) {
				continue
			}
			if _, seen := byAddr[addr]; seen {
				continue
			}
			if class == dnssource.ClassConfigured {
				byAddr[addr] = staticValues[addr]
			} else {
				var zero T
				byAddr[addr] = zero
			}
		}
		if list.Mode() != dnssource.ModeMerge && slices.Contains(selection.Used, class) {
			break
		}
	}
	out := make([]T, len(selection.Servers))
	var zero T
	hasNonZero := !omitWhenAllZero
	for i, addr := range selection.Servers {
		out[i] = byAddr[addr]
		if out[i] != zero {
			hasNonZero = true
		}
	}
	if !hasNonZero {
		return nil
	}
	return out
}

// serverPortsFor aligns per-server non-default ports with selection.Servers.
// Returns nil when every selected server uses default port 53.
func serverPortsFor(list dnssource.List, candidates dnssource.Candidates, selection dnssource.Selection, staticPorts map[netip.Addr]uint16) []uint16 {
	return alignConfiguredServerValues(list, candidates, selection, staticPorts, true)
}

// serverSourcesFor aligns per-server source-address text with selection.Servers.
// Returns nil when no configured entry contributed to selection.Servers.
func serverSourcesFor(list dnssource.List, candidates dnssource.Candidates, selection dnssource.Selection, staticSources map[netip.Addr]string) []string {
	return alignConfiguredServerValues(list, candidates, selection, staticSources, false)
}

// serverInstancesFor aligns normalized network-instance device names with
// selection.Servers. Returns nil when every selected server uses the default
// network instance.
func serverInstancesFor(list dnssource.List, candidates dnssource.Candidates, selection dnssource.Selection, staticInstances map[netip.Addr]string) []string {
	return alignConfiguredServerValues(list, candidates, selection, staticInstances, true)
}

// parseServers converts the server texts a source supplied into addresses,
// in order. A text that is not an IP address (a line break included, which
// would inject a directive into resolv.conf) cannot be a resolver: it is
// dropped with a warning naming the source.
func parseServers(texts []string, origin, iface string) []netip.Addr {
	out := make([]netip.Addr, 0, len(texts))
	for _, text := range texts {
		addr, err := netip.ParseAddr(strings.TrimSpace(text))
		if err != nil {
			slogutil.Logger("dns.resolv").Warn("resolver server dropped: not an IP address",
				"code", codeDoctorServiceNotStarted,
				"origin", origin, "interface", iface, "server", text, "err", err)
			continue
		}
		out = append(out, addr)
	}
	return out
}

// serverTexts renders addresses in the canonical text resolv.conf and the
// internal resolver take.
func serverTexts(servers []netip.Addr) []string {
	out := make([]string, len(servers))
	for i, addr := range servers {
		out[i] = addr.String()
	}
	return out
}
