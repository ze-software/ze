package iface

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/metrics"
	"github.com/ze-software/ze/internal/core/networkinstance"
)

const instanceInterfacesSeries = "ze_network_instance_interfaces{"

// namedInstanceSeries answers the series of the numbers of each named instance, with its
// value. The one of the default instance MUST be there too.
func namedInstanceSeries(t *testing.T) []string {
	t.Helper()
	reg := metrics.NewPrometheusRegistry()
	reg.RegisterSubjects()
	var named []string
	sawDefault := false
	for line := range strings.Lines(scrapeMetrics(t, reg)) {
		series, isInstance := strings.CutPrefix(line, instanceInterfacesSeries)
		if !isInstance {
			continue
		}
		if strings.Contains(series, `network_instance="default"`) {
			sawDefault = true
			continue
		}
		named = append(named, "{"+strings.TrimSpace(series))
	}
	require.True(t, sawDefault, "the default instance has no number")
	return named
}

func instanceSeries(name string, interfaces int) string {
	return fmt.Sprintf(`{about="interfaces",network_instance=%q} %d`, name, interfaces)
}

// VALIDATES: the gauge follows the kernel at each tick of the rate tracker: it counts the
// interfaces in the device of an instance, and is 0 while that device is gone or does not
// carry the mark of Ze. The series of an instance that the config drops goes away, and the
// one of the default instance is always there.
// PREVENTS: a gauge that shows the config and not the kernel, and a series that stays at its
// last value for an instance that is no more.
//
// MUTATION: drop the call of writeInstances in interfaceListing.publish, and every count is
// 0. Drop the isInstanceOfZe test of instanceOfVRF, and the unmarked device has 1. Extend in
// place of Reconcile for instanceSubject in settleMetricObjects, and the series of red stays.
func TestInstanceMetricFollowsTheKernel(t *testing.T) {
	isolateMetricObjects(t)
	k := newDoctorKernel(t, redAndBlue(t))
	settleMetricObjects(runningConfig.Load())
	commit := func(cfg *ifaceConfig) {
		runningConfig.Store(cfg)
		settleMetricObjects(cfg)
	}
	tracker := newRateTracker()
	steps := []struct {
		name   string
		change func()
		want   []string // every series of a named instance
	}{
		{"as configured", func() {}, []string{instanceSeries("blue", 1), instanceSeries("red", 2)}},
		{"one member out", func() { k.move("dum0", "") }, []string{instanceSeries("blue", 1), instanceSeries("red", 1)}},
		{"no mark", func() { k.edit("red", func(link *fakeIface) { link.alias = "" }) }, []string{instanceSeries("blue", 1), instanceSeries("red", 0)}},
		{"device gone", func() { k.remove("blue") }, []string{instanceSeries("blue", 0), instanceSeries("red", 0)}},
		{"instance removed", func() { commit(instancesConfig(t, instance("blue", 1002))) }, []string{instanceSeries("blue", 0)}},
		{"last instance removed", func() { commit(instancesConfig(t)) }, nil},
	}
	for _, step := range steps {
		step.change()
		tracker.collect()
		require.ElementsMatch(t, step.want, namedInstanceSeries(t), step.name)
	}
}

// VALIDATES: a router with no named instance has the series of the default instance alone,
// also with a VRF device that Ze did not make, and so has a process that applied no config.
//
// MUTATION: drop the test of a nil config in followInstances, and the last part panics.
func TestInstanceMetricWithNoInstance(t *testing.T) {
	isolateMetricObjects(t)
	k := newDoctorKernel(t, instancesConfig(t))
	k.addVRF("cust", 1005, "", LinkStateUp)
	k.move("dum0", "cust")
	for _, running := range []*ifaceConfig{runningConfig.Load(), nil} {
		runningConfig.Store(running)
		settleMetricObjects(running)
		newRateTracker().collect()
		require.Empty(t, namedInstanceSeries(t))
		require.Equal(t, statePresent, scrapeSubjects(t).state(t, metricTargetInstance, aboutInterfaces, networkinstance.DefaultName))
	}
}

// vrfDevice is the device of a network instance, as Ze makes it.
func vrfDevice(name string, index int) InterfaceInfo {
	return InterfaceInfo{Name: name, Type: linkTypeVRF, Index: index, State: LinkStateUp, Alias: ownedDeviceAliasPrefix + componentNameInterface}
}

func cardUnder(name string, index, master int) InterfaceInfo {
	info := card(name, index, 0)
	info.MasterIndex = master
	return info
}

// VALIDATES: AC-15 -- an instance whose VRF device is gone is missing, and one that has the
// device and no interface is present. Both have the number 0. The default instance is
// unreadable until a listing worked, and is present after that.
// PREVENTS: a deleted VRF device that looks like an instance nobody uses.
//
// MUTATION: start each instance with present at true in writeInstances, and red stays
// present without its device.
func TestInstanceStateTellsGoneFromEmpty(t *testing.T) {
	isolateMetricObjects(t)
	settleMetricObjects(instancesConfig(t, instance("red", 1001), instance("blue", 1002)))
	state := func(name string) string {
		return scrapeSubjects(t).state(t, metricTargetInstance, aboutInterfaces, name)
	}
	count := func(name string) float64 {
		return scrapeSubjects(t).number(t, "ze_network_instance_interfaces"+`{about="interfaces",network_instance="`+name+`"}`)
	}
	for _, name := range []string{"default", "red", "blue"} {
		require.Equal(t, stateUnreadable, state(name), name)
	}

	list(card("eth0", 2, 0), vrfDevice("red", 10), vrfDevice("blue", 11), cardUnder("dum0", 3, 11))
	require.Equal(t, statePresent, state("red"))
	require.Zero(t, count("red"))
	require.Equal(t, statePresent, state("blue"))
	require.InDelta(t, 1, count("blue"), 0)
	require.InDelta(t, 1, count("default"), 0)

	list(card("eth0", 2, 0), card("dum0", 3, 0))
	require.Equal(t, stateMissing, state("red"))
	require.Zero(t, count("red"))
	require.Equal(t, stateMissing, state("blue"))
	require.Zero(t, count("blue"), "the kernel deleted the device, so nothing is in it")
	require.Equal(t, statePresent, state("default"))
	require.InDelta(t, 2, count("default"), 0)
}

// VALIDATES: the default instance counts the interfaces that no VRF device has: not the VRF
// devices, not what another program put into a VRF device of its own, and not the port of a
// bridge that is in an instance. The port of a bridge outside every instance counts.
// PREVENTS: an interface of an instance that is counted as one of the default instance.
//
// MUTATION: answer defaultInstance in place of the walk in instanceOf, and it is 4. Count the
// VRF devices too, and it is 5.
func TestDefaultInstanceCountsWhatNoInstanceHas(t *testing.T) {
	isolateMetricObjects(t)
	settleMetricObjects(instancesConfig(t, instance("red", 1001)))
	foreign := vrfDevice("cust", 12)
	foreign.Alias = ""
	list(
		vrfDevice("red", 10), foreign,
		cardUnder("br-red", 20, 10), cardUnder("port-red", 21, 20),
		cardUnder("dum-cust", 22, 12),
		card("eth0", 2, 0), card("br-lan", 30, 0), cardUnder("port-lan", 31, 30),
	)
	require.Equal(t, []string{instanceSeries("red", 1)}, namedInstanceSeries(t))
	require.InDelta(t, 3, scrapeSubjects(t).number(t, `ze_network_instance_interfaces{about="interfaces",network_instance="default"}`), 0)
}

// tableStep is one change of a data plane that keeps an instance as a table.
type tableStep struct {
	what   string
	change func()
	state  string // of red
	red    float64
	rest   float64 // of the default instance
}

// VALIDATES: AC-15 on a data plane that has a table for each network instance and no VRF
// device: an instance is present when both its tables are there, and has the interfaces that
// are in them. It is missing when one table is gone. When the tables cannot be read, every
// instance is unreadable and keeps its number.
// PREVENTS: an instance on VPP that is missing for ever, and whose interfaces count for the
// default instance.
//
// MUTATION: drop the call of readInstanceTables from rateTracker.collect, and red has 0. Look
// at ipv4 alone in countByTables, and red stays present without its IPv6 table. Drop the line
// that sets wait to 0 after a failure, and the instances are unreadable for four listings more.
func TestInstanceMetricFollowsTheTables(t *testing.T) {
	isolateMetricObjects(t)
	backend := newVPPTableFakeBackend()
	for _, link := range instanceLinks() {
		backend.ifaces[link.name] = link
		backend.ifTable4[link.name], backend.ifTable6[link.name] = 0, 0
	}
	require.NoError(t, backend.EnsureInstanceTable(1001, "red"))
	in := func(table4, table6 uint32, names ...string) {
		for _, name := range names {
			backend.ifTable4[name], backend.ifTable6[name] = table4, table6
		}
	}
	in(1001, 1001, "eth0", "dum0")
	backendsMu.Lock()
	previous := loadActiveBackend()
	storeActiveBackendLocked(backend, "")
	backendsMu.Unlock()
	t.Cleanup(func() {
		backendsMu.Lock()
		storeExactActiveBackendLocked(previous)
		backendsMu.Unlock()
	})
	settleMetricObjects(instancesConfig(t, instance("red", 1001, "eth0", "dum0")))
	tracker := newRateTracker()
	for _, step := range []tableStep{
		{"as configured", func() {}, statePresent, 2, 1},
		{"one interface out", func() { in(0, 0, "dum0") }, statePresent, 1, 2},
		{"one on its way", func() { in(1001, 0, "dum0") }, statePresent, 1, 1},
		{"the IPv6 table is gone", func() { in(0, 0, "eth0", "dum0"); delete(backend.tables6, 1001) }, stateMissing, 0, 3},
		{"it is back", func() { backend.tables6[1001] = "red"; in(1001, 1001, "eth0") }, statePresent, 1, 2},
		{"no answer", func() { backend.failOn["list-bindings"] = errors.New("no answer") }, stateUnreadable, 1, 2},
	} {
		step.change()
		for range listingsPerTableRead {
			tracker.collect()
		}
		lines := scrapeSubjects(t)
		require.Equal(t, step.state, lines.state(t, metricTargetInstance, aboutInterfaces, "red"), step.what)
		number := func(name string) float64 {
			return lines.number(t, "ze_network_instance_interfaces"+`{about="interfaces",network_instance="`+name+`"}`)
		}
		require.InDelta(t, step.red, number("red"), 0, step.what)
		require.InDelta(t, step.rest, number(networkinstance.DefaultName), 0, step.what)
	}
	tracker.collect() // One more, or the next reading would be due by the count alone.
	delete(backend.failOn, "list-bindings")
	tracker.collect()
	require.Equal(t, statePresent, scrapeSubjects(t).state(t, metricTargetInstance, aboutInterfaces, "red"), "the listing after the failure asks again")

	// A commit is not shown with the tables from before it.
	require.NoError(t, backend.EnsureInstanceTable(1002, "blue"))
	in(1002, 1002, "eth0.100")
	settleMetricObjects(instancesConfig(t, instance("red", 1001, "eth0"), instance("blue", 1002, "eth0.100")))
	tracker.collect()
	require.Equal(t, statePresent, scrapeSubjects(t).state(t, metricTargetInstance, aboutInterfaces, "blue"))
}

// VALIDATES: a listing that comes before the first configuration was applied writes nothing
// and stops nothing, on a data plane with VRF devices and on one with tables.
// PREVENTS: a Ze that dies at its start, when the first tick of the rate tracker is faster
// than the first apply.
//
// MUTATION: make newInstanceListing without the default instance, and both parts panic.
func TestListingBeforeTheFirstConfiguration(t *testing.T) {
	kernel := &stubBackend{interfaces: []InterfaceInfo{card("eth0", 2, 10)}}
	tables := newVPPTableFakeBackend()
	tables.ifaces["eth0"] = instanceLinks()[0]
	for name, backend := range map[string]Backend{"devices": kernel, "tables": tables} {
		t.Run(name, func(t *testing.T) {
			isolateMetricObjects(t)
			configured := listedInterfaces
			listedInterfaces = newInterfaceListing()
			backendsMu.Lock()
			previous := loadActiveBackend()
			storeActiveBackendLocked(backend, "")
			backendsMu.Unlock()
			t.Cleanup(func() {
				listedInterfaces = configured
				backendsMu.Lock()
				storeExactActiveBackendLocked(previous)
				backendsMu.Unlock()
			})
			require.NotPanics(t, newRateTracker().collect)
			settleMetricObjects(wanConfig())
			newRateTracker().collect()
			lines := scrapeSubjects(t)
			require.Equal(t, statePresent, lines.state(t, metricTargetInstance, aboutInterfaces, networkinstance.DefaultName))
		})
	}
}

// VALIDATES: removing every named instance clears a prior table-read failure
// and stale bindings so default stays readable with all interfaces.
// PREVENTS: a failed VPP table read leaving default permanently unreadable
// once named VRFs are deleted and readInstanceTables stops polling.
func TestRemovingAllNamedInstancesClearsTableFailure(t *testing.T) {
	isolateMetricObjects(t)
	backend := newVPPTableFakeBackend()
	for _, link := range instanceLinks() {
		backend.ifaces[link.name] = link
		backend.ifTable4[link.name], backend.ifTable6[link.name] = 0, 0
	}
	require.NoError(t, backend.EnsureInstanceTable(1001, "red"))
	backend.ifTable4["eth0"], backend.ifTable6["eth0"] = 1001, 1001
	backendsMu.Lock()
	previous := loadActiveBackend()
	storeActiveBackendLocked(backend, "")
	backendsMu.Unlock()
	t.Cleanup(func() {
		backendsMu.Lock()
		storeExactActiveBackendLocked(previous)
		backendsMu.Unlock()
	})

	settleMetricObjects(instancesConfig(t, instance("red", 1001, "eth0")))
	tracker := newRateTracker()
	tracker.collect()

	backend.failOn["list-bindings"] = errors.New("no answer")
	for range listingsPerTableRead {
		tracker.collect()
	}
	require.Equal(t, stateUnreadable, scrapeSubjects(t).state(t, metricTargetInstance, aboutInterfaces, networkinstance.DefaultName))

	// Remove all named VRFs while backend table reads would still fail.
	settleMetricObjects(wanConfig())
	tracker.collect()
	lines := scrapeSubjects(t)
	require.Equal(t, statePresent, lines.state(t, metricTargetInstance, aboutInterfaces, networkinstance.DefaultName))
	got := lines.number(t, "ze_network_instance_interfaces"+`{about="interfaces",network_instance="`+networkinstance.DefaultName+`"}`)
	require.InDelta(t, float64(len(instanceLinks())), got, 0)
}
