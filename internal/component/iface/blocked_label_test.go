package iface

import (
	"strings"
	"testing"
)

// The lines of a worker that waited. The resync is about no interface, so its line is one of
// Ze itself.
const resyncWaitedLine = `ze_daemon_events_total{about="link-resync",result="worker-waited"}`

// waitedLines answers each line at which a wait of the worker was counted.
func waitedLines(t *testing.T) []string {
	t.Helper()
	var counted []string
	for line, value := range scrapeSubjects(t) {
		if value != 0 && strings.Contains(line, `result="worker-waited"`) {
			counted = append(counted, line)
		}
	}
	return counted
}

// VALIDATES: every queue key a worker block can be counted under raises exactly
// one line, which names an interface or Ze itself, and never an empty name.
//
// PREVENTS: the defect that cost a session most of a night on 2026-09-03. The
// worker labels a block with the interface name on the entry it was about to
// handle. A carrier resync is about every interface at once and carries no
// name, so the block landed on a `name=""` series. A functional test summing
// only `name="zeflapv0"` therefore read zero through a genuine block, reported
// "the scenario was never built", and sent the session hunting a stimulus that
// was never missing. An empty label value is not a neutral default here: it is
// the thing that made a real signal unreadable.
//
// This is a table over every linkEventClass, so a class added later that counts
// nowhere fails here.
//
// MUTATION: return at once for a resync in countBlocked, and it raises no line.
func TestBlockedLabelIsNeverEmpty(t *testing.T) {
	classes := []struct {
		name  string
		class linkEventClass
	}{
		{"carrier", linkEventCarrier},
		{"router", linkEventRouter},
		{"resync", linkEventResync},
	}
	for _, entry := range classes {
		t.Run(entry.name, func(t *testing.T) {
			isolateMetricObjects(t)
			startDaemonMetrics()
			// The key as the producer actually builds it for this class: a
			// resync carries no interface name, the others do.
			key := linkEventKey{class: entry.class}
			if entry.class != linkEventResync {
				key.ifaceName = "eth0"
				noteLinkDevice(key.ifaceName)
			}
			countBlocked(key, linkWorkerWaited)
			counted := waitedLines(t)
			if len(counted) != 1 {
				t.Fatalf("class %s raised %v, want one line", entry.name, counted)
			}
			if strings.Contains(counted[0], `=""`) {
				t.Fatalf("class %s produced an empty metric label: %s", entry.name, counted[0])
			}
		})
	}
}

// VALIDATES: a named entry keeps its own name, so the count is still per
// interface where an interface exists, and the resync counts for Ze itself
// rather than for another interface.
//
// MUTATION: drop the test of an empty name from objectOfDevice and from
// noteLinkDevice, and the last entry panics or has a line.
func TestBlockedLabelKeepsTheInterfaceNameWhenThereIsOne(t *testing.T) {
	isolateMetricObjects(t)
	startDaemonMetrics()
	noteLinkDevice("zeflapv0")
	countBlocked(linkEventKey{class: linkEventCarrier, ifaceName: "zeflapv0"}, linkWorkerWaited)
	if got := waitedLines(t); len(got) != 1 || got[0] != linkEventsLine("zeflapv0", linkWorkerWaited) {
		t.Errorf("a named carrier entry counted at %v, want the line of zeflapv0", got)
	}
	countBlocked(linkEventKey{class: linkEventResync}, linkWorkerWaited)
	if got := scrapeSubjects(t).number(t, resyncWaitedLine); got != 1 {
		t.Errorf("a resync entry counted %v for Ze itself, want 1", got)
	}
	// An entry that names nothing cannot come from the bus. It counts nowhere,
	// rather than under an empty name.
	noteLinkDevice("")
	countBlocked(linkEventKey{class: linkEventCarrier}, linkWorkerWaited)
	if got := waitedLines(t); len(got) != 2 {
		t.Errorf("an unnamed carrier entry was counted: %v", got)
	}
}
