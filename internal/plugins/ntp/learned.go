// Design: docs/guide/configuration.md -- NTP Client: the servers DHCP names
// Related: session.go -- clientSession, which holds the one learnedServers of the plugin
// Related: ntp.go -- syncWorker, which asks the servers of the union

package ntp

import (
	"encoding/json"
	"net/netip"
	"slices"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/component/plugin/issuequeue"
	"github.com/ze-software/ze/internal/core/clock"
	"github.com/ze-software/ze/internal/core/dnssource"
	"github.com/ze-software/ze/internal/core/events"
	ifaceevents "github.com/ze-software/ze/internal/core/iface/events"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/pkg/ze"
)

// leaseUnit is the interface unit that holds a DHCP lease.
type leaseUnit struct {
	name string
	unit string
}

// learnedServers holds the NTP servers DHCP named, one list for each interface
// unit. The plugin holds it, not the worker: a lease is announced once, so a
// worker that started later would have no servers until the renewal.
//
// A lease that names no server, and one that ends, change nothing. The DHCPv6
// client publishes its leases under the same unit and never names an NTP server,
// so an empty list says nothing about what DHCPv4 named there.
//
// Safe for concurrent use: the event bus writes it and the worker reads it.
type learnedServers struct {
	clock  clock.Clock
	issues func() *issuequeue.Queue // the report queue; it may answer nil

	// news holds one signal: the union changed, a new lease arrived, or the router
	// has other DNS servers. The worker compares snapshot with what it read last,
	// so a late signal is harmless.
	news chan struct{}

	mu    sync.Mutex
	lists map[leaseUnit][]string
	live  map[leaseUnit]bool // the units whose events named servers since the last request
	union []string           // sorted, with no duplicate; replaced and never edited
	// leases counts the signs that an uplink has just come up: a new lease, or other
	// DNS servers for the router.
	leases         uint64
	resolvers      []netip.Addr // the DNS servers the router uses
	resolversKnown bool         // a snapshot arrived since subscribe
	warned         time.Time    // when an unreadable event was last reported
}

func newLearnedServers() *learnedServers {
	return &learnedServers{
		clock:  clientClock,
		issues: func() *issuequeue.Queue { return nil },
		news:   make(chan struct{}, 1),
		lists:  map[leaseUnit][]string{},
		live:   map[leaseUnit]bool{},
	}
}

// subscribe starts listening to the DHCP events that can name NTP servers: a new
// lease, a renewal, and a lease a DHCP client repeats because Ze asked. It listens to
// the changes of the router's DNS servers too (handleResolvers). It then asks for the
// leases held now and for the current DNS servers, because the DHCP clients start
// before this plugin and announce each lease once. The caller MUST call the returned
// function to stop.
func (l *learnedServers) subscribe(eb ze.EventBus) func() {
	l.mu.Lock()
	clear(l.live)
	l.resolversKnown = false
	l.mu.Unlock()
	acquired := eb.Subscribe(ifaceevents.Namespace, ifaceevents.EventDHCPAcquired,
		events.AsString(func(data string) { l.handleLease(data, true) }))
	renewed := eb.Subscribe(ifaceevents.Namespace, ifaceevents.EventDHCPRenewed,
		events.AsString(func(data string) { l.handleLease(data, false) }))
	held := eb.Subscribe(ifaceevents.Namespace, ifaceevents.EventDHCPHeld,
		events.AsString(l.handleHeldLease))
	resolvers := dnssource.SnapshotEvent.Subscribe(eb, l.handleResolvers)
	if _, err := ifaceevents.DHCPReplayRequest.Emit(eb); err != nil {
		l.reportNotAsked(subjectDHCPLeaseEvent, "NTP could not ask the DHCP clients for the leases they hold; NTP servers named by a lease obtained before NTP started are unknown until its renewal", err)
	}
	if _, err := dnssource.SnapshotRequest.Emit(eb); err != nil {
		l.mu.Lock()
		l.resolversKnown = true // no answer will come, so the next snapshot is a change
		l.mu.Unlock()
		l.reportNotAsked(subjectDNSServers, "NTP could not ask which DNS servers the router uses; it learns of them at their next change", err)
	}
	return func() {
		acquired()
		renewed()
		held()
		resolvers()
	}
}

// snapshot returns the union of the lists and the number of new leases so far.
// The caller MUST NOT edit the slice.
func (l *learnedServers) snapshot() ([]string, uint64) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.union, l.leases
}

// handleLease reads one DHCP lease event. isNew tells a new lease from a renewal.
func (l *learnedServers) handleLease(data string, isNew bool) {
	var payload iface.DHCPPayload
	if err := json.Unmarshal([]byte(data), &payload); err != nil {
		l.reportUnreadable(err)
		return
	}
	l.record(leaseUnit{name: payload.Name, unit: payload.Unit}, payload.NTPServers, isNew)
}

// handleHeldLease reads a lease a DHCP client had before Ze asked for it.
func (l *learnedServers) handleHeldLease(data string) {
	var payload iface.DHCPPayload
	if err := json.Unmarshal([]byte(data), &payload); err != nil {
		l.reportUnreadable(err)
		return
	}
	union, changed := l.storeHeld(leaseUnit{name: payload.Name, unit: payload.Unit}, payload.NTPServers)
	if changed {
		l.announce(payload.Name, payload.Unit, payload.NTPServers, union)
	}
}

// handleResolvers reads the DNS servers the router uses, which Ze announces at each
// change. A server given by name can resolve now, so an unsynchronized worker does
// not wait out a back-off of up to unsyncedWaitMax (roundOwed).
func (l *learnedServers) handleResolvers(snapshot *dnssource.Snapshot) {
	if l.storeResolvers(snapshot.Router.Servers) {
		l.signal()
	}
}

// storeResolvers reports whether the router has other DNS servers than before. The
// first snapshot after subscribe is the answer to its request, so it changes nothing.
// Neither does an empty one: nothing resolves then.
func (l *learnedServers) storeResolvers(servers []netip.Addr) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	known := l.resolversKnown
	l.resolversKnown = true
	if slices.Equal(servers, l.resolvers) {
		return false
	}
	l.resolvers = slices.Clone(servers)
	if !known {
		return false
	}
	if len(servers) == 0 {
		return false
	}
	l.leases++
	return true
}

// record replaces the list of one unit with servers, when there are any, and
// signals the worker when the union changed or the lease is new.
func (l *learnedServers) record(unit leaseUnit, servers []string, isNew bool) {
	union, changed := l.store(unit, servers, isNew)
	if changed {
		l.announce(unit.name, unit.unit, servers, union)
		return
	}
	if isNew {
		l.signal()
	}
}

// announce logs a change of the union and signals the worker.
func (l *learnedServers) announce(name, unit string, servers, union []string) {
	loggerPtr.Load().Info("ntp: DHCP changed the NTP servers",
		"interface", name, "unit", unit, "named", servers, "all", union)
	l.signal()
}

func (l *learnedServers) signal() {
	select {
	case l.news <- struct{}{}:
	default: // a signal is already waiting, and its reader sees the newest list
	}
}

// store does the part of record that holds the lock. It returns the union and
// whether it changed.
func (l *learnedServers) store(unit leaseUnit, servers []string, isNew bool) ([]string, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if isNew {
		l.leases++
	}
	// DHCPv6 announces its leases for the same unit and names no NTP server. That
	// says nothing about the servers of the DHCPv4 lease.
	if len(servers) > 0 {
		l.live[unit] = true
	}
	return l.replace(unit, servers)
}

// storeHeld is store for a lease a client repeated. The answer can cross a renewal,
// which is newer, so a unit is left alone once a live event since the request named
// its servers. A list from before the request can be out of date, and the answer replaces it.
func (l *learnedServers) storeHeld(unit leaseUnit, servers []string) ([]string, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.live[unit] {
		return l.union, false
	}
	return l.replace(unit, servers)
}

// replace gives one unit a new list, when there is one. The caller MUST hold mu.
func (l *learnedServers) replace(unit leaseUnit, servers []string) ([]string, bool) {
	if len(servers) == 0 {
		return l.union, false
	}
	l.lists[unit] = servers
	union := unionOf(l.lists)
	changed := !slices.Equal(union, l.union)
	l.union = union
	return union, changed
}

// unionOf returns every server of the lists once. Sorting gives one order
// whatever interface was renewed last and however a DHCP server rotates its
// answer, so neither looks like a change.
func unionOf(lists map[leaseUnit][]string) []string {
	var union []string
	for _, servers := range lists {
		union = append(union, servers...)
	}
	slices.Sort(union)
	return slices.Compact(union)
}

// reportUnreadable warns about a DHCP event Ze could not decode, once in each
// dhcpEventWarnInterval.
func (l *learnedServers) reportUnreadable(cause error) {
	if !l.warnDue() {
		return
	}
	log := loggerPtr.Load()
	msg := report.FitMessage("NTP could not decode a DHCP lease event payload on the event bus; NTP servers advertised via DHCP option 42 in that event were ignored. Cause: " + cause.Error())
	failed := func(err error) {
		log.Warn("NTP could not deliver the malformed DHCP-event report to the daemon; check daemon health",
			"code", codeDoctorNTPDHCPEventMalformed, "error", err, "fix", fixShowSystemNTP)
	}
	queued := l.issues().RaiseError(codeDoctorNTPDHCPEventMalformed, subjectDHCPLeaseEvent, msg, fixShowSystemNTP, failed)
	log.Warn("NTP could not decode a DHCP lease event payload; DHCP option 42 NTP servers in that event were ignored",
		"code", codeDoctorNTPDHCPEventMalformed, "error", cause, "fix", fixShowSystemNTP, issuequeue.Outcome(queued))
}

// reportNotAsked warns that a request NTP makes when it starts was not published.
// subject names what it asked for, and problem says what the operator misses.
func (l *learnedServers) reportNotAsked(subject, problem string, cause error) {
	log := loggerPtr.Load()
	failed := func(err error) {
		log.Warn("NTP could not deliver the report of a failed start request to the daemon; check daemon health",
			"code", codeDoctorNTPStartRequestFailed, "error", err, "fix", fixShowSystemNTP)
	}
	queued := l.issues().RaiseError(codeDoctorNTPStartRequestFailed, subject,
		report.FitMessage(problem+". Cause: "+cause.Error()), fixShowSystemNTP, failed)
	log.Warn(problem,
		"code", codeDoctorNTPStartRequestFailed, "error", cause, "fix", fixShowSystemNTP, issuequeue.Outcome(queued))
}

func (l *learnedServers) warnDue() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.clock.Now()
	if !l.warned.IsZero() {
		if now.Sub(l.warned) < dhcpEventWarnInterval {
			return false
		}
	}
	l.warned = now
	return true
}
