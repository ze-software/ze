// Design: docs/guide/configuration.md -- NTP Client: the servers DHCP names
// Related: session.go -- clientSession, which holds the one learnedServers of the plugin
// Related: ntp.go -- syncWorker, which asks the servers of the union

package ntp

import (
	"encoding/json"
	"slices"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/component/plugin/issuequeue"
	"github.com/ze-software/ze/internal/core/clock"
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

	// news holds one signal: the union changed, or a new lease arrived. The
	// worker compares snapshot with what it read last, so a late signal is
	// harmless.
	news chan struct{}

	mu     sync.Mutex
	lists  map[leaseUnit][]string
	union  []string  // sorted, with no duplicate; replaced and never edited
	leases uint64    // how many new leases DHCP announced
	warned time.Time // when an unreadable event was last reported
}

func newLearnedServers() *learnedServers {
	return &learnedServers{
		clock:  clientClock,
		issues: func() *issuequeue.Queue { return nil },
		news:   make(chan struct{}, 1),
		lists:  map[leaseUnit][]string{},
	}
}

// subscribe starts listening to the DHCP events that can name NTP servers: a new
// lease and a renewal. The caller MUST call the returned function to stop.
func (l *learnedServers) subscribe(eb ze.EventBus) func() {
	acquired := eb.Subscribe(ifaceevents.Namespace, ifaceevents.EventDHCPAcquired,
		events.AsString(func(data string) { l.handleLease(data, true) }))
	renewed := eb.Subscribe(ifaceevents.Namespace, ifaceevents.EventDHCPRenewed,
		events.AsString(func(data string) { l.handleLease(data, false) }))
	return func() {
		acquired()
		renewed()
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

// record replaces the list of one unit with servers, when there are any, and
// signals the worker when the union changed or the lease is new.
func (l *learnedServers) record(unit leaseUnit, servers []string, isNew bool) {
	union, changed := l.store(unit, servers, isNew)
	if changed {
		loggerPtr.Load().Info("ntp: DHCP changed the NTP servers",
			"interface", unit.name, "unit", unit.unit, "named", servers, "all", union)
	}
	if !changed && !isNew {
		return
	}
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
