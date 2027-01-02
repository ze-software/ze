// Design: docs/plugin-development/metrics.md -- the traffic of an interface in the metrics
// Related: metric_reload_test.go -- the same objects through the callbacks of a reload

package iface

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/metrics"
)

// The words of the states, as a scrape shows them. noLines stands for an object that is not
// in the scrape.
const (
	statePresent    = "present"
	stateMissing    = "missing"
	stateDisabled   = "disabled"
	stateUnreadable = "unreadable"
	noLines         = ""
)

// isolateMetricObjects gives a test the subjects of the interfaces with no object, and takes
// the objects of the test away at its end.
func isolateMetricObjects(t *testing.T) {
	t.Helper()
	forget := func() {
		listedInterfaces.mu.Lock()
		defer listedInterfaces.mu.Unlock()
		listedInterfaces.reloadIsOpen = false
		listedInterfaces.follow(nil)
		listedInterfaces.followInstances(nil)
		listedInterfaces.devices = nil
		listedInterfaces.tables = instanceTables{}
		metrics.RemoveSubjectObjects(componentNameInterface)
	}
	forget()
	t.Cleanup(forget)
}

// trafficLines is the value of each line of one scrape.
type trafficLines map[string]float64

// scrapeTraffic reads the metrics as Prometheus does.
func scrapeTraffic(t *testing.T) trafficLines {
	t.Helper()
	reg := metrics.NewPrometheusRegistry()
	reg.RegisterSubjects()
	lines := trafficLines{}
	for line := range strings.Lines(scrapeMetrics(t, reg)) {
		if !strings.Contains(line, `about="traffic"`) {
			continue
		}
		at := strings.LastIndexByte(line, ' ')
		value, err := strconv.ParseFloat(strings.TrimSpace(line[at:]), 64)
		require.NoError(t, err, line)
		lines[line[:at]] = value
	}
	return lines
}

func unitLabel(unit string) string {
	if unit == "" {
		return ""
	}
	return `,unit="` + unit + `"`
}

// state answers the one state at 1 of an object, or noLines. unit is "" for the interface.
func (l trafficLines) state(t *testing.T, name, unit string) string {
	t.Helper()
	var holds []string
	found := 0
	for _, state := range []string{statePresent, stateMissing, stateDisabled, stateUnreadable} {
		value, there := l[fmt.Sprintf(`ze_interface_state{about="traffic",interface=%q,state=%q%s}`, name, state, unitLabel(unit))]
		if !there {
			continue
		}
		found++
		if value == 1 {
			holds = append(holds, state)
		}
	}
	if found == 0 {
		return noLines
	}
	require.Equal(t, 4, found, "%s has not all its states: %v", name, l)
	require.Len(t, holds, 1, "%s has not exactly one state at 1: %v", name, l)
	return holds[0]
}

// total answers a number of an object. It fails the test when the line is not there.
func (l trafficLines) total(t *testing.T, number, direction, name, unit string) float64 {
	t.Helper()
	line := fmt.Sprintf(`ze_interface_%s{about="traffic",direction=%q,interface=%q%s}`, number, direction, name, unitLabel(unit))
	value, there := l[line]
	require.True(t, there, "no line %s in %v", line, l)
	return value
}

// bytesIn is total for the received bytes.
func (l trafficLines) bytesIn(t *testing.T, name, unit string) float64 {
	t.Helper()
	return l.total(t, "bytes_total", "in", name, unit)
}

// names answers the interfaces that have a line.
func (l trafficLines) names() []string {
	named := map[string]struct{}{}
	for line := range l {
		_, rest, _ := strings.Cut(line, `interface="`)
		name, _, _ := strings.Cut(rest, `"`)
		named[name] = struct{}{}
	}
	return slices.Sorted(maps.Keys(named))
}

// card is one device of a listing that received so many bytes.
func card(name string, index int, received uint64) InterfaceInfo {
	return InterfaceInfo{Name: name, OsName: name, Type: linkTypeDevice, Index: index, State: LinkStateUp, Stats: &InterfaceStats{RxBytes: received}}
}

func cardWithMAC(name string, index int, mac string) InterfaceInfo {
	info := card(name, index, 0)
	info.MAC = mac
	return info
}

// list makes one listing that answers infos, as the rate tracker does.
func list(infos ...InterfaceInfo) {
	listedInterfaces.publish(startListings(), infos)
}

// wanConfig has an interface that stands for a card with another name, with a unit that has
// a device of its own.
func wanConfig() *ifaceConfig {
	return &ifaceConfig{Ethernet: []ifaceEntry{{
		Name: "wan0", OSName: "eth0",
		Units: []unitEntry{{Label: "0"}, {Label: "100", VLANID: 100}, {Label: "200", VLANID: 200, Disable: true}},
	}}}
}

// VALIDATES: spec-metrics-one-form-1-interfaces AC-1 and AC-2 -- an interface of the
// configuration has every line before the first listing, with unreadable at 1 and its
// numbers at 0, and every line when its card is missing.
// PREVENTS: an alert on a missing card that never fires, because the card has no metric.
//
// MUTATION: leave a configured interface without a device out of the writes of
// interfaceListing.publish, and it stays unreadable.
func TestInterfaceObjects(t *testing.T) {
	isolateMetricObjects(t)
	cfg := wanConfig()
	cfg.Ethernet = append(cfg.Ethernet, ifaceEntry{Name: "spare", Disable: true})
	settleMetricObjects(cfg)

	before := scrapeTraffic(t)
	// Four objects, each with 4 states and 8 numbers: wan0, two units and spare.
	require.Len(t, before, 4*(4+8))
	require.Equal(t, stateUnreadable, before.state(t, "wan0", ""))
	require.Equal(t, stateUnreadable, before.state(t, "wan0", "100"))
	require.Equal(t, stateDisabled, before.state(t, "wan0", "200"))
	require.Equal(t, stateDisabled, before.state(t, "spare", ""))
	require.Equal(t, noLines, before.state(t, "wan0", "0"), "the interface counts the traffic of a unit without a VLAN")
	for _, number := range []string{"bytes_total", "packets_total", "errors_total", "drops_total"} {
		for _, direction := range []string{"in", "out"} {
			require.Zero(t, before.total(t, number, direction, "wan0", ""))
		}
	}

	list(card("lo", 1, 0))
	missing := scrapeTraffic(t)
	require.Equal(t, stateMissing, missing.state(t, "wan0", ""))
	require.Equal(t, stateMissing, missing.state(t, "wan0", "100"))
	require.Equal(t, stateDisabled, missing.state(t, "wan0", "200"), "the configuration says it, and no listing")
	for line := range before {
		require.Contains(t, missing, line, "a missing card took a line away")
	}
}

// VALIDATES: AC-12 -- a device that no interface of the configuration stands for appears
// with a listing that has it, stays while listings fail, and goes with one that lacks it.
// PREVENTS: a device that leaves the metrics because a listing failed.
func TestDevicesOfTheSystemComeWithTheListing(t *testing.T) {
	isolateMetricObjects(t)
	stub, restore := withStubBackend(t, []InterfaceInfo{card("lo", 1, 0), card("test0", 5, 0)})
	t.Cleanup(restore)
	settleMetricObjects(&ifaceConfig{})
	tracker := newRateTracker()

	tracker.collect()
	lines := scrapeTraffic(t)
	require.Equal(t, []string{"lo", "test0"}, lines.names())
	require.Equal(t, statePresent, lines.state(t, "test0", ""))

	stub.err = errors.New("the kernel does not answer")
	tracker.collect()
	require.Equal(t, stateUnreadable, scrapeTraffic(t).state(t, "test0", ""))

	stub.err = nil
	stub.interfaces = []InterfaceInfo{card("lo", 1, 0)}
	tracker.collect()
	require.Equal(t, []string{"lo"}, scrapeTraffic(t).names())
}

// VALIDATES: AC-13 and AC-14 -- an interface counts the traffic of its card under the name
// of the configuration, and a unit with a VLAN counts its own. Neither device has a line
// under its own name.
// PREVENTS: one card that is counted under two names.
func TestInterfaceCountsTheTrafficOfItsDevice(t *testing.T) {
	isolateMetricObjects(t)
	settleMetricObjects(wanConfig())
	list(card("eth0", 2, 1000), card("eth0.100", 3, 500), card("eth0.200", 4, 0))
	list(card("eth0", 2, 1700), card("eth0.100", 3, 540), card("eth0.200", 4, 0))

	lines := scrapeTraffic(t)
	require.Equal(t, []string{"wan0"}, lines.names())
	require.InDelta(t, 700, lines.bytesIn(t, "wan0", ""), 0)
	require.InDelta(t, 40, lines.bytesIn(t, "wan0", "100"), 0)
	require.Equal(t, statePresent, lines.state(t, "wan0", "100"))
}

// VALIDATES: a device that only has the name of a configured interface, and is not its card,
// is not shown: the name is that of the interface.
// PREVENTS: two devices whose traffic is added up under one name.
func TestDeviceWithTheNameOfAnInterfaceIsNotShown(t *testing.T) {
	isolateMetricObjects(t)
	settleMetricObjects(wanConfig())
	list(card("wan0", 7, 90))
	list(card("wan0", 7, 99))

	lines := scrapeTraffic(t)
	require.Equal(t, stateMissing, lines.state(t, "wan0", ""))
	require.Zero(t, lines.bytesIn(t, "wan0", ""))
}

// VALIDATES: each number has the count of the listing that belongs to it.
// PREVENTS: two counts of the kernel that are mixed up.
func TestEachNumberHasItsOwnCount(t *testing.T) {
	isolateMetricObjects(t)
	settleMetricObjects(&ifaceConfig{})
	device := card("lo", 1, 0)
	list(device)
	device.Stats = &InterfaceStats{RxBytes: 1, TxBytes: 2, RxPackets: 3, TxPackets: 4, RxErrors: 5, TxErrors: 6, RxDropped: 7, TxDropped: 8}
	list(device)

	lines := scrapeTraffic(t)
	got := make([]float64, 0, 8)
	for _, number := range []string{"bytes_total", "packets_total", "errors_total", "drops_total"} {
		got = append(got, lines.total(t, number, "in", "lo", ""), lines.total(t, number, "out", "lo", ""))
	}
	require.Equal(t, []float64{1, 2, 3, 4, 5, 6, 7, 8}, got)
}

// VALIDATES: AC-29 and AC-31 -- the counter holds what Ze saw the count of the card gain. It
// does not fall when the kernel sets the count back, and another card does not add its own.
// PREVENTS: a graph that shows traffic that never was, at a start and after a new card.
//
// MUTATION: give SetDevice the same device for each card in trafficNumbers.write, and the
// count of the second card is added.
func TestTrafficCountsWhatWasGained(t *testing.T) {
	isolateMetricObjects(t)
	settleMetricObjects(wanConfig())
	for _, step := range []struct {
		what    string
		listing []InterfaceInfo
		want    float64
	}{
		{"the first listing is the start", []InterfaceInfo{card("eth0", 2, 10_000)}, 0},
		{"what came since", []InterfaceInfo{card("eth0", 2, 10_300)}, 300},
		{"the kernel set its count back", []InterfaceInfo{card("eth0", 2, 50)}, 350},
		{"the card is out", nil, 350},
		{"another card with a count of its own", []InterfaceInfo{card("eth0", 9, 3000)}, 350},
		{"what the new card counted", []InterfaceInfo{card("eth0", 9, 3010)}, 360},
		{"a third card, and no listing without one", []InterfaceInfo{card("eth0", 12, 9000)}, 360},
		{"what the third card counted", []InterfaceInfo{card("eth0", 12, 9005)}, 365},
	} {
		list(step.listing...)
		require.InDelta(t, step.want, scrapeTraffic(t).bytesIn(t, "wan0", ""), 0, step.what)
	}
}

// VALIDATES: a device that left and came back is counted again.
// PREVENTS: a handle of the object from before, which writes where no scrape looks.
//
// MUTATION: keep the entry of a device that left in writeDevices, and it stays at 0.
func TestDeviceThatCameBackIsCounted(t *testing.T) {
	isolateMetricObjects(t)
	settleMetricObjects(&ifaceConfig{})
	list(card("test0", 5, 10))
	list()
	list(card("test0", 6, 20))
	list(card("test0", 6, 25))
	require.InDelta(t, 5, scrapeTraffic(t).bytesIn(t, "test0", ""), 0)
}

// VALIDATES: AC-3 -- a listing that fails, and a Ze with no backend, make each interface
// unreadable and keep its numbers. The listing after that adds what came in between. One
// interface whose counters were not read is unreadable alone.
// PREVENTS: a graph that looks healthy while Ze cannot read the system.
//
// MUTATION: drop markListingUnreadable from rateTracker.collect, and the states stay.
func TestListingFailureMarksUnreadable(t *testing.T) {
	isolateMetricObjects(t)
	stub, restore := withStubBackend(t, nil)
	t.Cleanup(restore)
	cfg := wanConfig()
	cfg.Ethernet = append(cfg.Ethernet, ifaceEntry{Name: "lan0"})
	settleMetricObjects(cfg)
	tracker := newRateTracker()
	works := func(received uint64) {
		stub.err = nil
		stub.interfaces = []InterfaceInfo{card("eth0", 2, received), card("lan0", 3, 0)}
		tracker.collect()
	}
	works(100)
	works(150)
	require.InDelta(t, 50, scrapeTraffic(t).bytesIn(t, "wan0", ""), 0)

	stub.err = errors.New("the kernel does not answer")
	tracker.collect()
	lines := scrapeTraffic(t)
	require.Equal(t, stateUnreadable, lines.state(t, "wan0", ""))
	require.Equal(t, stateUnreadable, lines.state(t, "lan0", ""))
	require.Equal(t, stateDisabled, lines.state(t, "wan0", "200"), "the configuration says it, and no listing")
	require.InDelta(t, 50, lines.bytesIn(t, "wan0", ""), 0)

	works(190)
	lines = scrapeTraffic(t)
	require.Equal(t, statePresent, lines.state(t, "wan0", ""))
	require.InDelta(t, 90, lines.bytesIn(t, "wan0", ""), 0, "the traffic of the time between is missing")

	backendsMu.Lock()
	storeActiveBackendLocked(nil, "")
	backendsMu.Unlock()
	tracker.collect()
	require.Equal(t, stateUnreadable, scrapeTraffic(t).state(t, "wan0", ""))
	backendsMu.Lock()
	storeActiveBackendLocked(stub, "")
	backendsMu.Unlock()

	notRead := card("eth0", 2, 0)
	notRead.Stats = nil
	stub.interfaces = []InterfaceInfo{notRead, card("lan0", 3, 0)}
	tracker.collect()
	lines = scrapeTraffic(t)
	require.Equal(t, stateUnreadable, lines.state(t, "wan0", ""))
	require.Equal(t, statePresent, lines.state(t, "lan0", ""))
	require.InDelta(t, 90, lines.bytesIn(t, "wan0", ""), 0)

	works(200)
	require.InDelta(t, 100, scrapeTraffic(t).bytesIn(t, "wan0", ""), 0, "a counter that was not read began a new start")
}

// commitDuringListing is a backend that a commit overtakes while it lists the devices.
type commitDuringListing struct {
	stubBackend
	commit func()
}

func (b *commitDuringListing) ListInterfaces() ([]InterfaceInfo, error) {
	b.commit()
	return b.stubBackend.ListInterfaces()
}

// VALIDATES: a listing that began before a commit writes no state, no number and no device.
// PREVENTS: an interface that shows the card of the configuration before, because the old
// listing ended after the commit.
//
// MUTATION: move StartListing after ListInterfaces in rateTracker.collect, and wan0 is
// present.
func TestListingFromBeforeACommitWritesNothing(t *testing.T) {
	for name, commit := range map[string]func(*ifaceConfig){"apply": extendMetricObjects, "end of a reload": settleMetricObjects} {
		t.Run(name, func(t *testing.T) {
			isolateMetricObjects(t)
			settleMetricObjects(&ifaceConfig{})
			_, restore := withStubBackend(t, nil)
			t.Cleanup(restore)
			overtaken := &commitDuringListing{
				interfaces: []InterfaceInfo{card("eth0", 2, 7), card("test0", 5, 0)},
				commit:     func() { commit(wanConfig()) },
			}
			backendsMu.Lock()
			storeActiveBackendLocked(overtaken, "")
			backendsMu.Unlock()
			tracker := newRateTracker()

			tracker.collect()
			lines := scrapeTraffic(t)
			require.Equal(t, []string{"wan0"}, lines.names())
			require.Equal(t, stateUnreadable, lines.state(t, "wan0", ""))

			overtaken.commit = func() {}
			tracker.collect()
			require.Equal(t, statePresent, scrapeTraffic(t).state(t, "wan0", ""))
		})
	}
}

// VALIDATES: while a reload is open, a listing writes values and adds and removes no device.
// The card of an interface that the reload drops does not stand beside it. After the end of
// the reload it has its own name again.
// PREVENTS: one card under two names, and a commit that is refused and leaves a device.
//
// MUTATION: call unclaimed for an open reload too in interfaceListing.publish, and eth0
// appears.
func TestOpenReloadAddsNoDevice(t *testing.T) {
	isolateMetricObjects(t)
	settleMetricObjects(wanConfig())
	list(card("eth0", 2, 0), card("test0", 5, 0))
	dropped := &ifaceConfig{Ethernet: []ifaceEntry{{Name: "lan0"}}}

	extendMetricObjects(dropped)
	list(card("eth0", 2, 0), card("new0", 6, 0))
	lines := scrapeTraffic(t)
	require.Equal(t, []string{"lan0", "test0", "wan0"}, lines.names())
	require.Equal(t, statePresent, lines.state(t, "wan0", ""), "nobody writes an interface that the reload drops")
	require.Equal(t, stateMissing, lines.state(t, "test0", ""), "it left")

	settleMetricObjects(dropped)
	list(card("eth0", 2, 0), card("new0", 6, 0))
	require.Equal(t, []string{"eth0", "lan0", "new0"}, scrapeTraffic(t).names())
}

// VALIDATES: a listing that answers the same interfaces again allocates nothing, with a card
// under another name, its units and devices of the system among them.
// PREVENTS: garbage each second for each interface of a large router.
func TestListingOfTheSameInterfacesAllocatesNothing(t *testing.T) {
	isolateMetricObjects(t)
	cfg := wanConfig()
	infos := []InterfaceInfo{card("eth0", 2, 1), card("eth0.100", 3, 1)}
	for i := range 50 {
		name := "port" + strconv.Itoa(i)
		cfg.Ethernet = append(cfg.Ethernet, ifaceEntry{Name: name})
		infos = append(infos, card(name, 10+i, 1), card("veth"+strconv.Itoa(i), 100+i, 1))
	}
	settleMetricObjects(cfg)
	list(infos...)
	list(infos...) // The lists of devices take turns, so each one needs its size once.
	require.Zero(t, testing.AllocsPerRun(20, func() {
		listedInterfaces.publish(startListings(), infos)
	}))
}

// VALIDATES: the listing finds the same device for each interface as the apply (bindDevices)
// and as the resolver (selectedDeviceFor), for each kind of selector.
// PREVENTS: a counter of one card under the name of an interface that Ze runs on another.
//
// MUTATION: drop the test of isStackedDevice from selectorMAC, and "stacked" has two devices.
func TestListingFindsTheDeviceOfTheApply(t *testing.T) {
	const wanted, shared, aggregated = "02:00:00:00:00:01", "02:00:00:00:00:02", "02:00:00:00:00:03"
	cfg := &ifaceConfig{Ethernet: []ifaceEntry{
		{Name: "eth5"},
		{Name: "alias", OSName: "eth6"},
		{Name: "absent"},
		{Name: "absent-alias", OSName: "eth99"},
		{Name: "stacked", MatchMAC: strings.ToUpper("02-00-00-00-00-01"), Units: []unitEntry{{Label: "7", VLANID: 7}}},
		{Name: "ambiguous", MatchMAC: shared},
		{Name: "member", MatchMAC: aggregated},
		{Name: "no-such-mac", MatchMAC: "02:00:00:00:00:99"},
		{Name: "off", OSName: "eth7", Disable: true},
	}}
	vlan := cardWithMAC("eth1.7", 11, wanted)
	vlan.ParentIndex = 1
	bridge := cardWithMAC("br0", 12, aggregated)
	port := cardWithMAC("eth4", 4, aggregated)
	port.MasterIndex = 12
	infos := []InterfaceInfo{
		cardWithMAC("eth1", 1, wanted), cardWithMAC("eth2", 2, shared), cardWithMAC("eth3", 3, shared), port,
		card("eth5", 5, 0), card("eth6", 6, 0), card("eth7", 7, 0), vlan, bridge,
	}

	listing := newInterfaceListing()
	listing.follow(cfg.configuredInterfaces())
	listing.index(infos)
	listing.bind(infos)
	apply := cfg.bindDevices(infos)
	shown := &resolver{cache: map[string]cachedBinding{}, subs: map[string]map[int]chan LinkEvent{}}
	shown.setMapping(cfg.osNameMap(), cfg.permMACMap(), cfg.selectedUnitMap())
	read := func(name string) (*InterfaceInfo, error) {
		if info := findInterface(infos, name); info != nil {
			return info, nil
		}
		return nil, ErrInterfaceNotFound
	}
	units := 0
	for i := range listing.configured {
		found := &listing.configured[i]
		name := found.object.Name[0]
		device := ""
		if info := infoAt(infos, found.at); info != nil {
			device = info.Name
		}
		if found.vlanID > 0 {
			units++
			name += "." + strconv.Itoa(found.vlanID)
		} else {
			assert.Equal(t, apply[name], device, "the apply of %s", name)
		}
		resolved := ""
		if info, err := shown.selectedDeviceFor(name, read, func() ([]InterfaceInfo, error) { return infos, nil }); err == nil {
			resolved = info.Name
		}
		assert.Equal(t, resolved, device, "the resolver for %s", name)
	}
	require.Equal(t, 1, units)
	assert.Equal(t, "eth1", apply["stacked"], "the sample does not select by MAC")
}

// VALIDATES: A-6 of the spec -- each kind of interface that the model of the configuration
// has gives an object for each interface in it, a kind without units and the loopback too.
// PREVENTS: a new kind whose interfaces are in no metric.
func TestEveryKindOfInterfaceHasItsObject(t *testing.T) {
	samples := map[string]struct {
		entry string
		names []string
	}{
		"ethernet":      {`{"port0":{}}`, []string{"port0"}},
		"dummy":         {`{"dum0":{}}`, []string{"dum0"}},
		"veth":          {`{"veth0":{"peer":"veth1"}}`, []string{"veth0"}},
		"cross-connect": {`{"rb":{"port":{"rb-red":{},"rb-blue":{}}}}`, []string{"rb-blue", "rb-red"}},
		"bond":          {`{"bond0":{"mode":"802.3ad","member":["eth1"]}}`, []string{"bond0"}},
		"bridge":        {`{"br0":{}}`, []string{"br0"}},
		"tunnel":        {`{"gre0":{"encapsulation":{"gre":{"local":{"ip":"192.0.2.1"},"remote":{"ip":"198.51.100.1"}}}}}`, []string{"gre0"}},
		"wireguard":     {`{"wg0":{"private-key":"` + testPrivKeyB64 + `"}}`, []string{"wg0"}},
		"xfrm":          {`{"xfrm0":{"if-id":"42"}}`, []string{"xfrm0"}},
		"pppoe-client":  {`{"pppoe0":{"source-interface":"eth0","authentication":{"username":"user","password":"pass"}}}`, []string{"pppoe0"}},
	}
	t.Cleanup(config.SetSchemaOSForTest("linux"))
	kinds, err := configuredInterfaceKinds()
	require.NoError(t, err)
	require.ElementsMatch(t, kinds, slices.Collect(maps.Keys(samples)), "the samples are not the kinds of the model")
	samples[zeTypeLoopback] = struct {
		entry string
		names []string
	}{`{"unit":{"0":{}}}`, []string{loopbackConfigName}}

	for kind, sample := range samples {
		t.Run(kind, func(t *testing.T) {
			cfg, err := parseIfaceConfig(`{"interface":{"backend":"kernel","` + kind + `":` + sample.entry + `}}`)
			require.NoError(t, err)
			var names []string
			for _, object := range trafficObjects(cfg.configuredInterfaces()) {
				require.Equal(t, metrics.UseOn, object.Use)
				names = append(names, object.Name[0])
			}
			slices.Sort(names)
			require.Equal(t, sample.names, names)
		})
	}
}
