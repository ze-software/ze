// Design: docs/plugin-development/metrics.md -- the link and the bond of an interface in the metrics
// Related: metric_traffic_test.go -- the traffic of the same interfaces, and the helpers

package iface

import (
	"errors"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/metrics"
)

const stateNotConfigured = "not-configured"

// subjectLines is the value of each line of one scrape, for every subject.
type subjectLines map[string]float64

func scrapeSubjects(t *testing.T) subjectLines {
	t.Helper()
	reg := metrics.NewPrometheusRegistry()
	reg.RegisterSubjects()
	lines := subjectLines{}
	for line := range strings.Lines(scrapeMetrics(t, reg)) {
		if strings.HasPrefix(line, "#") {
			continue
		}
		at := strings.LastIndexByte(line, ' ')
		value, err := strconv.ParseFloat(strings.TrimSpace(line[at:]), 64)
		require.NoError(t, err, line)
		lines[line[:at]] = value
	}
	return lines
}

// state answers the one state at 1 of an object without a unit, or noLines. name is "" for
// Ze itself.
func (l subjectLines) state(t *testing.T, target, about, name string) string {
	t.Helper()
	start := "ze_" + target + `_state{about="` + about + `",`
	if name != "" {
		start += target + `="` + name + `",`
	}
	start += `state="`
	found := false
	var holds []string
	for line, value := range l {
		rest, ofObject := strings.CutPrefix(line, start)
		if !ofObject {
			continue
		}
		word, whole := strings.CutSuffix(rest, `"}`)
		if !whole {
			continue
		}
		if strings.Contains(word, `"`) {
			continue // A unit of the interface.
		}
		found = true
		if value == 1 {
			holds = append(holds, word)
		}
	}
	if !found {
		return noLines
	}
	require.Len(t, holds, 1, "%s %s has not exactly one state at 1: %v", about, name, l)
	return holds[0]
}

func (l subjectLines) link(t *testing.T, name string) string {
	t.Helper()
	return l.state(t, metricTargetInterface, "link", name)
}

func (l subjectLines) bond(t *testing.T, name string) string {
	t.Helper()
	return l.state(t, metricTargetInterface, "bond", name)
}

// number answers a number. It fails the test when the line is not there.
func (l subjectLines) number(t *testing.T, line string) float64 {
	t.Helper()
	value, there := l[line]
	require.True(t, there, "no line %s in %v", line, l)
	return value
}

func linkEventsLine(name, result string) string {
	return `ze_interface_events_total{about="link",interface="` + name + `",result="` + result + `"}`
}

func membersLine(name, member string) string {
	return `ze_interface_members{about="bond",interface="` + name + `",member="` + member + `"}`
}

var linkResults = []string{"coalesced", "queued-while-blocked", "worker-waited", "resolver-dropped", "route-metric-repaired"}

// linkOf is the card of wan0 in a listing.
func linkOf(index int, state string) InterfaceInfo {
	info := card("eth0", index, 0)
	info.State = state
	return info
}

// listedBond is the bond uplink in a listing with so many members that carry traffic, and one that does not.
func listedBond(active int) InterfaceInfo {
	info := card("uplink", 5, 0)
	info.Type = TypeBond
	info.Bond = &BondInfo{Mode: "active-backup", Members: []BondMemberInfo{{Name: "spare", State: "backup", MIIStatus: LinkStateDown}}}
	for i := range active {
		info.Bond.Members = append(info.Bond.Members, BondMemberInfo{Name: "port" + strconv.Itoa(i), State: "active", MIIStatus: LinkStateUp})
	}
	return info
}

// bondConfig has wan0 of wanConfig, a bond with three members, and two disabled interfaces.
func bondConfig() *ifaceConfig {
	cfg := wanConfig()
	cfg.Ethernet = append(cfg.Ethernet, ifaceEntry{Name: "spare", Disable: true})
	cfg.Bond = []bondEntry{
		{Name: "uplink", Members: []string{"port0", "port1", "port2"}},
		{Name: "backup", Disable: true, Members: []string{"port3"}},
	}
	return cfg
}

// VALIDATES: AC-1 and AC-2 of spec-metrics-one-form-1-interfaces for link and bond -- an
// interface of the configuration has every line before the first listing and when its card is
// missing. An interface that is no bond says so and has no members. A bond has the members
// of its configuration at once.
// PREVENTS: an alert on a link that never fires, because the link has no metric yet.
//
// MUTATION: take linkSubject out of interfaceSubjects, and wan0 has no link. Drop
// writeConfiguredMembers from settleMetricObjects, and the bond has 0 configured members.
func TestInterfaceObjectsHaveALinkAndABond(t *testing.T) {
	isolateMetricObjects(t)
	settleMetricObjects(bondConfig())

	before := scrapeSubjects(t)
	require.Equal(t, stateUnreadable, before.link(t, "wan0"))
	require.Equal(t, stateUnreadable, before.link(t, "uplink"))
	require.Equal(t, stateDisabled, before.link(t, "spare"))
	for _, name := range []string{"wan0", "spare", "uplink", "backup"} {
		for _, result := range linkResults {
			require.Zero(t, before.number(t, linkEventsLine(name, result)))
		}
	}
	require.Equal(t, stateNotConfigured, before.bond(t, "wan0"))
	require.NotContains(t, before, membersLine("wan0", "active"))
	require.Equal(t, stateUnreadable, before.bond(t, "uplink"))
	require.InDelta(t, 3, before.number(t, membersLine("uplink", "configured")), 0)
	require.Zero(t, before.number(t, membersLine("uplink", "active")))
	require.Equal(t, stateDisabled, before.bond(t, "backup"))
	require.InDelta(t, 1, before.number(t, membersLine("backup", "configured")), 0)
	for line := range before {
		if strings.Contains(line, `about="link"`) || strings.Contains(line, `about="bond"`) {
			require.NotContains(t, line, "unit=", "a unit has no link and no bond")
		}
	}

	list(card("lo", 1, 0))
	missing := scrapeSubjects(t)
	require.Equal(t, stateMissing, missing.link(t, "wan0"))
	require.Equal(t, stateMissing, missing.bond(t, "uplink"))
	require.Equal(t, stateDisabled, missing.link(t, "spare"))
	require.Equal(t, LinkStateUp, missing.link(t, "lo"))
	require.Equal(t, stateNotConfigured, missing.bond(t, "lo"))
	for line := range before {
		require.Contains(t, missing, line, "a missing card took a line away")
	}
}

// VALIDATES: AC-28 -- the link says what the listing says of the device, under the name of
// the configuration. The traffic stays present while the cable is out. A card that is gone
// is missing and not down, and a word that is neither of the two is unreadable.
// PREVENTS: a backend with a new word whose links look healthy, or broken.
//
// MUTATION: answer linkIsDown at the end of linkStateOf, and "dormant" is down. Compare with
// == in place of EqualFold, and "UP" is unreadable.
func TestLinkStates(t *testing.T) {
	isolateMetricObjects(t)
	settleMetricObjects(wanConfig())
	for _, step := range []struct {
		what    string
		listing []InterfaceInfo
		link    string
		traffic string
	}{
		{"the cable is in", []InterfaceInfo{linkOf(2, "up")}, LinkStateUp, statePresent},
		{"the cable is out", []InterfaceInfo{linkOf(2, "down")}, LinkStateDown, statePresent},
		{"a backend with capitals", []InterfaceInfo{linkOf(2, "UP")}, LinkStateUp, statePresent},
		{"a word that nobody knows", []InterfaceInfo{linkOf(2, "dormant")}, stateUnreadable, statePresent},
		{"no word at all", []InterfaceInfo{linkOf(2, "")}, stateUnreadable, statePresent},
		{"the card is out", nil, stateMissing, stateMissing},
		{"the card is back", []InterfaceInfo{linkOf(3, "up")}, LinkStateUp, statePresent},
	} {
		list(step.listing...)
		lines := scrapeSubjects(t)
		require.Equal(t, step.link, lines.link(t, "wan0"), step.what)
		require.Equal(t, step.traffic, lines.state(t, metricTargetInterface, "traffic", "wan0"), step.what)
		require.Equal(t, noLines, lines.link(t, "eth0"), step.what)
	}
}

// VALIDATES: a bond is present with the members that carry traffic, missing without its
// device, and unreadable when the backend did not read its members. Its numbers stay then.
// PREVENTS: a bond without a working member that looks like one that nobody could read.
//
// MUTATION: drop the test of info.Bond from writeBond, and "no bond read" panics. Drop the test
// of MembersUnread, and the bond is present with 0. Count every member as active, and the first
// step has 3.
func TestBondStates(t *testing.T) {
	isolateMetricObjects(t)
	settleMetricObjects(bondConfig())
	unread := listedBond(0)
	unread.Bond.MembersUnread = true
	for _, step := range []struct {
		what    string
		listing []InterfaceInfo
		state   string
		active  float64
	}{
		{"two of three work", []InterfaceInfo{listedBond(2)}, statePresent, 2},
		{"none works", []InterfaceInfo{listedBond(0)}, statePresent, 0},
		{"one works", []InterfaceInfo{listedBond(1)}, statePresent, 1},
		{"no bond read", []InterfaceInfo{card("uplink", 5, 0)}, stateUnreadable, 1},
		{"one works again", []InterfaceInfo{listedBond(1)}, statePresent, 1},
		{"no members read", []InterfaceInfo{unread}, stateUnreadable, 1},
		{"no device", nil, stateMissing, 1},
	} {
		list(step.listing...)
		lines := scrapeSubjects(t)
		require.Equal(t, step.state, lines.bond(t, "uplink"), step.what)
		require.InDelta(t, step.active, lines.number(t, membersLine("uplink", "active")), 0, step.what)
		require.InDelta(t, 3, lines.number(t, membersLine("uplink", "configured")), 0, step.what)
	}
}

// VALIDATES: AC-3 for link, bond and the network instances -- a listing that fails makes each
// of them unreadable and keeps its numbers, and one that works again brings the states back.
// What Ze knows of itself does not come from the listing, so it stays present.
// PREVENTS: a link that looks up while Ze cannot read the system.
//
// MUTATION: drop one of the four lines of markListingUnreadable, and the state of that
// subject stays.
func TestListingFailureMarksUnreadableInEachSubject(t *testing.T) {
	isolateMetricObjects(t)
	stub, restore := withStubBackend(t, []InterfaceInfo{linkOf(2, "up"), listedBond(2)})
	t.Cleanup(restore)
	settleMetricObjects(bondConfig())
	startDaemonMetrics()
	tracker := newRateTracker()
	check := func(link, others string) {
		t.Helper()
		lines := scrapeSubjects(t)
		require.Equal(t, link, lines.link(t, "wan0"))
		require.Equal(t, others, lines.state(t, metricTargetInterface, "traffic", "wan0"))
		require.Equal(t, others, lines.bond(t, "uplink"))
		require.Equal(t, others, lines.state(t, metricTargetInstance, aboutInterfaces, "default"))
		require.Equal(t, stateDisabled, lines.link(t, "spare"), "the configuration says it, and no listing")
		require.InDelta(t, 2, lines.number(t, membersLine("uplink", "active")), 0)
		require.InDelta(t, 2, lines.number(t, `ze_network_instance_interfaces{about="interfaces",network_instance="default"}`), 0)
		require.Equal(t, statePresent, lines.state(t, metricTargetDaemon, "link-resync", ""))
		require.Equal(t, statePresent, lines.state(t, metricTargetDaemon, aboutInterfaces, ""))
	}
	tracker.collect()
	check(LinkStateUp, statePresent)
	stub.err = errors.New("the kernel does not answer")
	tracker.collect()
	check(stateUnreadable, stateUnreadable)
	stub.err = nil
	tracker.collect()
	check(LinkStateUp, statePresent)
}

// VALIDATES: a listing that began before a link event named a new device writes nothing: the
// device stays, and no other interface changes. The next listing decides about it.
// PREVENTS: a device that appears with its event, goes with a listing that is older than it,
// and comes back at 0.
//
// MUTATION: drop the line that raises changes from Subject.AddDevice, and the old listing
// takes new0 away.
func TestListingFromBeforeALinkEventWritesNothing(t *testing.T) {
	isolateMetricObjects(t)
	settleMetricObjects(wanConfig())
	_, restore := withStubBackend(t, nil)
	t.Cleanup(restore)
	overtaken := &commitDuringListing{
		interfaces: []InterfaceInfo{card("eth0", 2, 0)},
		commit:     func() { noteLinkDevice("new0") },
	}
	backendsMu.Lock()
	storeActiveBackendLocked(overtaken, "")
	backendsMu.Unlock()
	tracker := newRateTracker()

	tracker.collect()
	lines := scrapeSubjects(t)
	require.Equal(t, stateUnreadable, lines.link(t, "new0"))
	require.Equal(t, stateUnreadable, lines.state(t, metricTargetInterface, "traffic", "new0"))
	require.Equal(t, stateNotConfigured, lines.bond(t, "new0"))
	require.Equal(t, stateUnreadable, lines.link(t, "wan0"), "the old listing was written")

	overtaken.commit = func() {}
	tracker.collect()
	lines = scrapeSubjects(t)
	require.Equal(t, LinkStateUp, lines.link(t, "wan0"))
	require.Equal(t, noLines, lines.link(t, "new0"), "a listing without the device kept it")
}

// VALIDATES: a device that a link event names while a reload is open stays with the listings
// of that time, which add and remove no device, and has the states that they read.
// PREVENTS: a device that comes and goes each second until the reload ends.
//
// MUTATION: drop the append to l.devices from addDevice, and the listing takes test0 away.
func TestDeviceOfALinkEventStaysInAnOpenReload(t *testing.T) {
	isolateMetricObjects(t)
	settleMetricObjects(wanConfig())
	list(card("eth0", 2, 0))
	extendMetricObjects(wanConfig())
	noteLinkDevice("test0")
	noteLinkDevice("test0")
	list(card("eth0", 2, 0), card("test0", 5, 0))

	lines := scrapeSubjects(t)
	require.Equal(t, LinkStateUp, lines.link(t, "test0"))
	require.Equal(t, statePresent, lines.state(t, metricTargetInterface, "traffic", "test0"))
}

// VALIDATES: an event counts for the interface of the configuration that stands for its
// device, a unit and a name of the configuration included. A device that only has the name
// of an interface counts nowhere. A card that a MAC selects counts for its interface as soon
// as a listing found it, and has no line of its own before.
// PREVENTS: the events of one card under two names, as today under the name of the device.
//
// MUTATION: drop nameDevices from follow, and eth0 gets a line of its own. Drop the test of
// selectsMAC from noteLinkDevice, and eth3 does. Drop the lookup in unitNames, and the event
// of the unit counts nowhere. Look at standsFor alone in objectOfDevice, and the foreign wan0
// counts for the interface.
func TestLinkEventCountsForTheInterfaceOfItsDevice(t *testing.T) {
	isolateMetricObjects(t)
	cfg := wanConfig()
	settleMetricObjects(cfg)
	events := func(name string) float64 {
		t.Helper()
		return scrapeSubjects(t).number(t, linkEventsLine(name, linkCoalesced))
	}
	event := func(device string) {
		noteLinkDevice(device)
		countLinkEvent(device, linkCoalesced)
	}
	event("eth0")
	event("eth0.100")
	require.InDelta(t, 2, events("wan0"), 0)
	event("wan0")
	require.InDelta(t, 2, events("wan0"), 0, "the event of another device counted for wan0")
	countLinkEventByName("wan0", linkCoalesced)
	countLinkEventByName("wan0.100", linkCoalesced)
	countLinkEventByName("eth0", linkCoalesced)
	require.InDelta(t, 5, events("wan0"), 0)
	event("test0")
	require.InDelta(t, 1, events("test0"), 0)
	require.Equal(t, []string{"test0", "wan0"}, scrapeTraffic(t).names())

	const mac = "02:00:00:00:00:07"
	cfg.Ethernet = append(cfg.Ethernet, ifaceEntry{Name: "lan0", MatchMAC: mac, Units: []unitEntry{{Label: "7", VLANID: 7}}})
	settleMetricObjects(cfg)
	event("eth3")
	require.NotContains(t, scrapeTraffic(t).names(), "eth3", "the card of lan0 has a line of its own")
	list(card("eth0", 2, 0), cardWithMAC("eth3", 3, mac))
	event("eth3")
	event("eth3.7")
	require.InDelta(t, 2, events("lan0"), 0)
	settleMetricObjects(cfg) // The card is known across a commit.
	event("eth3")
	list(card("eth0", 2, 0))
	event("eth3") // The last word about a card that was taken out.
	require.InDelta(t, 4, events("lan0"), 0)
	list(card("eth0", 2, 0), cardWithMAC("eth3", 4, "02:00:00:00:00:08"))
	event("eth3")
	require.InDelta(t, 4, events("lan0"), 0, "another card with the name of the old one")
	require.InDelta(t, 1, events("eth3"), 0)
}

// VALIDATES: a count that comes after the object left does not bring it back.
// PREVENTS: a device that was deleted and stays in the graph, because the worker was late.
//
// MUTATION: call noteLinkDevice in countLinkEvent, and test0 is there again.
func TestLateLinkEventBringsNoObjectBack(t *testing.T) {
	isolateMetricObjects(t)
	settleMetricObjects(&ifaceConfig{})
	list(card("test0", 5, 0))
	require.Equal(t, LinkStateUp, scrapeSubjects(t).link(t, "test0"))
	list()
	countLinkEvent("test0", linkWorkerWaited)
	countLinkEventByName("test0", linkRouteMetricRepaired)
	require.Equal(t, noLines, scrapeSubjects(t).link(t, "test0"))
}

// VALIDATES: AC-23 -- the counts of the link events do not fall while a reload is open nor
// when it is refused, also those of an interface that the reload drops. An event of its card
// counts for it until the reload ends, and the card does not stand beside it. An accepted
// reload takes the interface away.
// PREVENTS: a graph that starts again at 0 for a commit that another plugin refused.
//
// MUTATION: clear standsFor in nameDevices for an open reload too, and lan-card gets a line
// beside lan0. Call Reconcile in place of Extend in extendMetricObjects, and lan0 is gone.
func TestEndOfReloadSettlesTheObjectsOfTheLink(t *testing.T) {
	before := &ifaceConfig{Ethernet: []ifaceEntry{{Name: "wan0", OSName: "eth0"}, {Name: "lan0", OSName: "lan-card"}}}
	after := &ifaceConfig{Ethernet: []ifaceEntry{{Name: "wan0", OSName: "eth0"}, {Name: "lan1"}}}
	listing := []InterfaceInfo{card("eth0", 2, 0), card("lan-card", 3, 0)}
	event := func(device string) {
		noteLinkDevice(device)
		countLinkEvent(device, linkCoalesced)
	}
	opened := func(t *testing.T) {
		t.Helper()
		isolateMetricObjects(t)
		settleMetricObjects(before)
		list(listing...)
		event("eth0")
		event("lan-card")
		extendMetricObjects(after)
		event("lan-card")
		list(listing...)
		event("lan-card")
		lines := scrapeSubjects(t)
		require.InDelta(t, 1, lines.number(t, linkEventsLine("wan0", linkCoalesced)), 0)
		require.InDelta(t, 3, lines.number(t, linkEventsLine("lan0", linkCoalesced)), 0)
		require.Equal(t, stateMissing, lines.link(t, "lan1"))
		require.Equal(t, noLines, lines.link(t, "lan-card"))
	}
	t.Run("refused", func(t *testing.T) {
		opened(t)
		settleMetricObjects(before)
		lines := scrapeSubjects(t)
		require.InDelta(t, 3, lines.number(t, linkEventsLine("lan0", linkCoalesced)), 0)
		require.Equal(t, noLines, lines.link(t, "lan1"))
	})
	t.Run("accepted", func(t *testing.T) {
		opened(t)
		settleMetricObjects(after)
		lines := scrapeSubjects(t)
		require.Equal(t, noLines, lines.link(t, "lan0"))
		require.InDelta(t, 1, lines.number(t, linkEventsLine("wan0", linkCoalesced)), 0)
		require.NotEqual(t, noLines, lines.link(t, "lan1"))
	})
}

// VALIDATES: what the read loop of the monitor does for the metrics of an event allocates
// nothing, for an interface of the configuration and for a device that is known.
// PREVENTS: garbage for each event of a link that flaps.
//
// MUTATION: build the name with fmt.Sprint(device) in countLinkEvent.
func TestLinkEventAllocatesNothing(t *testing.T) {
	isolateMetricObjects(t)
	settleMetricObjects(wanConfig())
	startDaemonMetrics()
	noteLinkDevice("test0")
	resync := linkEventKey{class: linkEventResync}
	require.Zero(t, testing.AllocsPerRun(100, func() {
		for _, device := range []string{"eth0", "test0"} {
			noteLinkDevice(device)
			countLinkEvent(device, linkCoalesced)
			countLinkEventByName(device, linkResolverDropped)
		}
		countBlocked(resync, linkQueuedWhileBlocked)
	}))
}

// VALIDATES: a start of the plugin makes every subject of this package complete, says that
// the interface plugin runs, and counts the apply of the start.
// PREVENTS: an apply of the start that counts before Ze has the object for it.
//
// MUTATION: drop startDaemonMetrics from OnConfigure, and Ze has no state.
func TestStartGivesEverySubjectItsObjects(t *testing.T) {
	startMetricEngine(t, metricsBefore)
	for about, subject := range map[string]*metrics.Subject{
		"link": linkSubject, "bond": bondSubject, "network instances": instanceSubject,
		"link-resync": linkResyncSubject, "applies": applySubject,
	} {
		require.True(t, subject.Complete(), about)
	}
	lines := scrapeSubjects(t)
	require.Equal(t, statePresent, lines.state(t, metricTargetDaemon, "link-resync", ""))
	require.Equal(t, statePresent, lines.state(t, metricTargetDaemon, aboutInterfaces, ""))
	require.Positive(t, lines.number(t, appliesStartedLine))
	require.NotEqual(t, noLines, lines.link(t, "wan0"))
	require.NotEqual(t, noLines, lines.state(t, metricTargetInstance, aboutInterfaces, "default"))
}
