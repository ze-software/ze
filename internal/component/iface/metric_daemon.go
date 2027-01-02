// Design: docs/plugin-development/metrics.md -- what the interface plugin counts for Ze itself
// Overview: metric_objects.go -- the subjects of the interfaces
// Related: link_queue.go -- pushResync, whose waits are counted here
// Related: register.go -- runEngine, which starts these subjects and counts each apply

package iface

import "github.com/ze-software/ze/internal/core/metrics"

// metricTargetDaemon is Ze itself. There is one of it, so no label names it.
const metricTargetDaemon = "daemon"

// The states of both subjects. They say whether the interface plugin runs: when it died,
// the process manager makes them unreadable, and the numbers stand still.
const (
	daemonPresent metrics.State = iota
	daemonUnreadable
)

const (
	numberAppliesTotal = "applies_total"
	applyStarted       = "started"
)

// linkResyncSubject is the check of every interface that the link worker makes each second.
// It is about no interface alone, so its waits are counted for Ze itself.
var linkResyncSubject = metrics.MustDeclareSubject(metrics.SubjectDeclaration{
	Target: metricTargetDaemon,
	About:  "link-resync",
	States: daemonStates(),
	Numbers: []metrics.NumberDeclaration{{
		Type: numberEventsTotal, Kind: metrics.NumberCounter,
		Details: []metrics.DetailDeclaration{{Label: detailResult, Options: []string{linkQueuedWhileBlocked, linkWorkerWaited}}},
	}},
	Owner: componentNameInterface,
})

// applySubject counts the applies of the interfaces that started to work on the DHCP clients
// and the router advertisements. Each is counted before it takes the lock that the link
// worker needs, so the count is there while the lock is held. An apply that was refused
// before that is not in it, and neither is a reload without a change: a count that stands
// still during a reload says that the apply did not come this far.
//
// Nothing counts the end, so an apply that hangs looks like one that ended.
var applySubject = metrics.MustDeclareSubject(metrics.SubjectDeclaration{
	Target: metricTargetDaemon,
	About:  aboutInterfaces,
	States: daemonStates(),
	Numbers: []metrics.NumberDeclaration{{
		Type: numberAppliesTotal, Kind: metrics.NumberCounter,
		Details: []metrics.DetailDeclaration{{Label: detailResult, Options: []string{applyStarted}}},
	}},
	Owner: componentNameInterface,
})

func daemonStates() []string {
	return []string{daemonPresent: metricStatePresent, daemonUnreadable: metricStateUnreadable}
}

// startDaemonMetrics says that the interface plugin runs and counts. runEngine MUST call it
// at each start, before the first apply: a plugin that comes back is unreadable until then.
func startDaemonMetrics() {
	for _, subject := range []*metrics.Subject{linkResyncSubject, applySubject} {
		subject.Reconcile([]metrics.ObjectUse{{Use: metrics.UseOn}})
		subject.SetState(metrics.ObjectName{}, daemonPresent)
	}
}

// countBlocked counts an entry of the link queue that met the lock of a commit, for the
// interface that it is about. A resync is about all of them, so it counts for Ze itself.
func countBlocked(key linkEventKey, result string) {
	if key.class != linkEventResync {
		countLinkEvent(key.ifaceName, result)
		return
	}
	resyncs, found := linkResyncSubject.CounterOf(metrics.ObjectName{}, numberEventsTotal, result)
	if found {
		resyncs.Inc()
	}
}

// countConfigApply counts one apply that starts, for applySubject. It MUST be called before
// the lock of the link worker is taken.
func countConfigApply() {
	applies, found := applySubject.CounterOf(metrics.ObjectName{}, numberAppliesTotal, applyStarted)
	if found {
		applies.Inc()
	}
}
