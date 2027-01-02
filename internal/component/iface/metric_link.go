// Design: docs/plugin-development/metrics.md -- the link of an interface in the metrics
// Overview: metric_objects.go -- the interfaces of a configuration, and when an object comes and goes
// Related: metric_traffic.go -- interfaceListing, which finds the interface of a device
// Related: link_queue.go -- the queue, whose events are counted here
// Related: resolve.go -- onLinkEvent, which counts what a slow subscriber lost

package iface

import (
	"strings"

	"github.com/ze-software/ze/internal/core/metrics"
)

// The states of the subject link. A device that somebody turned off by hand is down.
const (
	linkIsUp metrics.State = iota
	linkIsDown
	linkIsMissing
	linkIsDisabled
	linkIsUnreadable
)

const (
	numberEventsTotal = "events_total"
	detailResult      = "result"
)

// The results of a link event. One event can be counted under two of them, so their sum
// says nothing.
const (
	// linkCoalesced is an event that a later one replaced in the queue before the worker
	// took it. It says that the worker fell behind the kernel, which a commit causes. The
	// state that the interface ended in is not lost.
	linkCoalesced = "coalesced"
	// linkQueuedWhileBlocked is an event that came while the worker waited for the lock
	// that a commit holds. linkWorkerWaited cannot say it: the worker takes the lock once
	// for each entry, so one wait counts once, and mostly for the resync.
	linkQueuedWhileBlocked = "queued-while-blocked"
	// linkWorkerWaited is an entry for which the worker had to wait for that lock.
	linkWorkerWaited = "worker-waited"
	// linkResolverDropped is an event that the resolver took out of the full channel of a
	// slow subscriber. It is the oldest one, never the last, so the subscriber still learns
	// the state that the interface ended in.
	linkResolverDropped = "resolver-dropped"
	// linkRouteMetricRepaired is a route metric that the resync put right, because it
	// contradicted the carrier. An event was lost then, or a write of a route failed.
	linkRouteMetricRepaired = "route-metric-repaired"
)

// linkSubject is the link of each interface. An interface has one link, so a unit has no
// object: what its device reports is counted for the interface.
var linkSubject = metrics.MustDeclareSubject(metrics.SubjectDeclaration{
	Target: metricTargetInterface,
	About:  "link",
	Labels: []string{metricTargetInterface},
	States: []string{
		linkIsUp:         LinkStateUp,
		linkIsDown:       LinkStateDown,
		linkIsMissing:    metricStateMissing,
		linkIsDisabled:   metricStateDisabled,
		linkIsUnreadable: metricStateUnreadable,
	},
	Numbers: []metrics.NumberDeclaration{{
		Type: numberEventsTotal, Kind: metrics.NumberCounter,
		Details: []metrics.DetailDeclaration{{Label: detailResult, Options: []string{
			linkCoalesced, linkQueuedWhileBlocked, linkWorkerWaited, linkResolverDropped, linkRouteMetricRepaired,
		}}},
	}},
	Owner:    componentNameInterface,
	FreshFor: listingFreshFor,
})

// linkObjects answers the objects of the subject link in a configuration.
func linkObjects(interfaces []configuredInterface) []metrics.ObjectUse {
	objects := make([]metrics.ObjectUse, 0, len(interfaces))
	for i := range interfaces {
		objects = append(objects, metrics.ObjectUse{
			Name: metrics.ObjectName{interfaces[i].name}, Use: useOf(interfaces[i].disabled),
		})
	}
	return objects
}

// linkStateOf answers what a listing says of a link. info is nil when the listing does not
// have the device. The comparison ignores case, as carrierFromInterfaces does.
func linkStateOf(info *InterfaceInfo) metrics.State {
	if info == nil {
		return linkIsMissing
	}
	if strings.EqualFold(info.State, LinkStateUp) {
		return linkIsUp
	}
	if strings.EqualFold(info.State, LinkStateDown) {
		return linkIsDown
	}
	return linkIsUnreadable // Nobody knows what another word of the backend means.
}

// noteLinkDevice gives a device that a link event names its objects, when no listing had it
// yet and no interface of the configuration stands for it.
//
// It runs on the read loop of the monitor. It waits for the two locks of the metrics, which
// nobody holds while the system is read, and it allocates only for a device that is new.
func noteLinkDevice(device string) {
	l := listedInterfaces
	l.mu.Lock()
	defer l.mu.Unlock()
	if device == "" {
		return // A subject refuses an object that nothing names.
	}
	if _, stands := l.standsFor[device]; stands {
		return
	}
	if _, configured := l.names[device]; configured {
		return // It is not the device of that interface, and the name is taken.
	}
	if l.selectsMAC {
		// The configuration names a card by its MAC, and an event has none. So this can be
		// the card of an interface, and would stand beside it. The next listing tells.
		return
	}
	l.addDevice(device)
}

// addDevice MUST be called with l.mu held, with a device that no configured interface stands
// for. A listing that runs now then writes nothing, because it can lack the device.
func (l *interfaceListing) addDevice(device string) {
	object := metrics.ObjectName{device}
	added := trafficSubject.AddDevice(object, metrics.UseOn)
	if linkSubject.AddDevice(object, metrics.UseOn) {
		added = true
	}
	if bondSubject.AddDevice(object, metrics.UseOff) {
		added = true
	}
	if added {
		// A listing under an open reload gives this list again.
		l.devices = append(l.devices, metrics.ObjectUse{Name: object, Use: metrics.UseOn})
	}
}

// countLinkEvent counts one link event for the interface of a device. An event about an
// object that left counts nowhere, and does not bring it back. It allocates nothing.
func countLinkEvent(device, result string) {
	listedInterfaces.mu.Lock()
	name, shown := listedInterfaces.objectOfDevice(device)
	listedInterfaces.mu.Unlock()
	if shown {
		addLinkEvent(name, result)
	}
}

// countLinkEventByName is countLinkEvent for a name of the configuration: that of an
// interface, or of a unit as in "wan0.100". It takes that of a device too.
func countLinkEventByName(name, result string) {
	listedInterfaces.mu.Lock()
	object, shown := listedInterfaces.objectOfName(name)
	listedInterfaces.mu.Unlock()
	if shown {
		addLinkEvent(object, result)
	}
}

// addLinkEvent takes the handle for each event, so it needs no care when the process manager
// puts other objects in the place of these.
func addLinkEvent(name, result string) {
	events, found := linkSubject.CounterOf(metrics.ObjectName{name}, numberEventsTotal, result)
	if found {
		events.Inc()
	}
}
