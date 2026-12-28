// Design: docs/architecture/fleet-interface.md -- a sample that carries only some of its figures

package fleetui

import (
	"context"
	"net/http"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The devices of this file, all connected:
//
//	busy-01        cpu 71, memory 40, 4 Mbit/s in, up 41 days
//	idle-01        a measured 0 for every figure, just started
//	first-tick-01  the first sample of a device that runs no BGP: no CPU, no
//	               traffic, a memory total without the used figure, no count of
//	               peers or interfaces, and the figures it does carry
const (
	sampledBusy  = "busy-01"
	sampledIdle  = "idle-01"
	sampledFirst = "first-tick-01"
)

// sampledUptimeCell is the place of the Uptime cell in a row of the devices
// table: after the checkbox, Device, State, Labels, Version and Config.
const sampledUptimeCell = 6

// sampledSource is the dashboard test source over the devices of a test.
type sampledSource struct {
	*dashboardTestSource
	devices []Device
	// resources is what each device answers of its resource use.
	resources Resources
}

// newSampledSource answers a source over devices.
func newSampledSource(devices ...Device) *sampledSource {
	source := &sampledSource{dashboardTestSource: newDashboardSource(), devices: devices}
	source.facts = source.Devices

	return source
}

func (source *sampledSource) Devices(context.Context) ([]Device, error) {
	return source.devices, nil
}

// DeviceSystem answers the clock the Identity section asks for, and the resource
// use of the test.
func (source *sampledSource) DeviceSystem(context.Context, string) (DeviceSystem, error) {
	return DeviceSystem{Time: testNow, Resources: source.resources}, nil
}

// sampledFirstTick answers the device whose sample is its first.
func sampledFirstTick() Device {
	device := testConnected(sampledFirst, "1.4.2", 0, 0)
	device.Latest = LatestSample{
		Reported:          true,
		At:                testNow,
		StartedAt:         Given(testNow.Add(-24 * time.Hour)),
		StoragePercent:    Given(25.0),
		Load:              Given(0.5),
		MemoryTotalBytes:  Given(uint64(4 << 30)),
		StorageUsedBytes:  Given(uint64(1 << 30)),
		StorageTotalBytes: Given(uint64(4 << 30)),
	}

	return device
}

// sampledDevices answers the three devices of this file.
func sampledDevices() []Device {
	busy := testConnected(sampledBusy, "1.4.2", 71, 40)
	busy.Latest.TrafficInBps = Given(uint64(4_000_000))
	busy.Latest.StartedAt = Given(testNow.Add(-41 * 24 * time.Hour))

	idle := testConnected(sampledIdle, "1.4.2", 0, 0)
	idle.Latest.StartedAt = Given(testNow)

	return []Device{busy, idle, sampledFirstTick()}
}

// sampledViews answers the views of devices as of testNow.
func sampledViews(devices ...Device) []DeviceView {
	return DeriveDevices(devices, Given([]Alarm{}), Given([]Task{}), testNow)
}

// sampledFiltered answers the names of the devices the filter keeps.
func sampledFiltered(t *testing.T, views []DeviceView, text string) []string {
	t.Helper()

	filter, err := DeviceFilters().Parse(text, LabelKeys(views))
	require.NoError(t, err, text)

	return namesOf(filter.Apply(views))
}

// sampledSorted answers the names of the devices in the order of sort.
func sampledSorted(t *testing.T, views []DeviceView, sort string) []string {
	t.Helper()

	sorted, err := DeviceColumns().Sort(views, ParseSort(sort))
	require.NoError(t, err, sort)

	return namesOf(sorted)
}

// sampledBody answers the page at target over devices.
func sampledBody(t *testing.T, target string, devices ...Device) string {
	t.Helper()

	answer := getFleet(t, dashboardHandler(newSampledSource(devices...)), target)
	require.Equal(t, http.StatusOK, answer.Code, target)

	return answer.Body.String()
}

// The parts of a page these tests read.
var (
	sampledRowMarkup  = regexp.MustCompile(`(?s)<tr[ >].*?</tr>`)
	sampledCellMarkup = regexp.MustCompile(`(?s)<t[dh][ >].*?</t[dh]>`)
	sampledNowMarkup  = regexp.MustCompile(`(?s)<section class="fleet-panel-card" aria-label="Now">.*?</section>`)
	sampledTag        = regexp.MustCompile(`<[^>]*>`)
)

// sampledText answers the text of markup, one space between two words.
func sampledText(markup string) string {
	return strings.Join(strings.Fields(sampledTag.ReplaceAllString(markup, " ")), " ")
}

// sampledRow answers the markup of the row of the device named name in the
// devices table over devices.
func sampledRow(t *testing.T, name string, devices ...Device) string {
	t.Helper()

	for _, row := range sampledRowMarkup.FindAllString(sampledBody(t, devicesTestPath, devices...), -1) {
		if strings.Contains(row, `name="row" value="`+name+`"`) {
			return row
		}
	}
	require.Fail(t, "the devices table has no row", name)

	return ""
}

// sampledUptime answers the markup of the Uptime cell of the device named name.
func sampledUptime(t *testing.T, name string, devices ...Device) string {
	t.Helper()

	cells := sampledCellMarkup.FindAllString(sampledRow(t, name, devices...), -1)
	require.Greater(t, len(cells), sampledUptimeCell)

	return cells[sampledUptimeCell]
}

// sampledNow answers the markup of the Now section of the side panel of the
// device named name.
func sampledNow(t *testing.T, name string, devices ...Device) string {
	t.Helper()

	section := sampledNowMarkup.FindString(sampledBody(t, devicesTestPath+"?id="+name, devices...))
	require.NotEmpty(t, section, "the side panel has a Now section")

	return section
}

// sampledCard answers the markup of one dashboard card of the device named name.
func sampledCard(t *testing.T, name, card string, devices ...Device) string {
	t.Helper()

	fragments := http.HandlerFunc(dashboardHandler(newSampledSource(devices...)).serveFragment)
	answer := getFleet(t, fragments, "/fleet/fragment/"+fragmentDashboardCard+"/device/"+name+"/dashboard/?item="+card)
	require.Equal(t, http.StatusOK, answer.Code, card)

	return answer.Body.String()
}

// sampledBusiest answers the markup of the Busiest devices card of the estate,
// ranked by metric.
func sampledBusiest(t *testing.T, metric Metric, devices ...Device) string {
	t.Helper()

	request := dashboardRequest(t, newSampledSource(devices...), pathEstate+"?sort="+metric.Key())
	view, err := busiestCardView(request, dashboardScopeFor(t, request), CardView{Title: titleBusiest})
	require.NoError(t, err)

	return renderMarkup(t, dashboardBusiest(view))
}

// sampledCounts answers a connected device of the site lon whose last sample
// carries the given peer counts, and a measured 0 for every other figure.
func sampledCounts(name string, established, down, adminDown Fact[int]) Device {
	device := testConnected(name, "1.4.2", 0, 0, "site=lon")
	device.Latest.PeersEstablished = established
	device.Latest.PeersDown = down
	device.Latest.PeersAdminDown = adminDown

	return device
}

// sampledPeersUp answers the markup of the "Peers up" figure of the dashboard at
// target, over devices.
func sampledPeersUp(t *testing.T, target string, devices ...Device) string {
	t.Helper()

	request := dashboardRequest(t, newSampledSource(devices...), target)
	for _, figure := range estateFigures(request, dashboardScopeFor(t, request)) {
		if figure.Caption == "Peers up" {
			return renderMarkup(t, Figure(figure))
		}
	}
	require.Fail(t, "the dashboard has no Peers up figure", target)

	return ""
}

// sampledResources answers the markup of the Resources section of the System
// tab of a device that answers resources.
func sampledResources(t *testing.T, resources *Resources) string {
	t.Helper()

	source := newSampledSource(testConnected(sampledBusy, "1.4.2", 0, 0))
	source.resources = *resources
	request := dashboardRequest(t, source, "/fleet/device/"+sampledBusy+"/system/")
	view, err := FindDevice(request.Snapshot.Views, sampledBusy)
	require.NoError(t, err)

	return renderMarkup(t, resourcesSection(t.Context(), request, view))
}

// TestFactZeroValueIsNotReported reads a sample whose figures nobody filled,
// and one whose every figure is a measured 0.
//
// VALIDATES: AC-19 -- the zero value of each figure, the counts and the start
// time included, is a gap that reads "Not reported"; a measured 0 is carried, and
// is shown, ranked, filtered and sorted as 0.
// PREVENTS: a figure that never arrived shown as 0, and a real 0 hidden as if
// it had not arrived.
func TestFactZeroValueIsNotReported(t *testing.T) {
	var empty LatestSample
	_, started := empty.StartedAt.Value()
	assert.False(t, started, "the start time")

	writeFloat := func(float64) string { return "a number" }
	writeSize := func(uint64) string { return "a number" }
	measured := testSample(0, 0)

	floats := map[string]func(*LatestSample) Fact[float64]{
		"cpu":     func(sample *LatestSample) Fact[float64] { return sample.CPUPercent },
		"memory":  func(sample *LatestSample) Fact[float64] { return sample.MemoryPercent },
		"storage": func(sample *LatestSample) Fact[float64] { return sample.StoragePercent },
		"load":    func(sample *LatestSample) Fact[float64] { return sample.Load },
	}
	for name, read := range floats {
		assert.Equal(t, wordNotReported, read(&empty).Shown(writeFloat).Words(), name)
		assert.Equal(t, Given(0.0), read(&measured), name)
	}

	sizes := map[string]func(*LatestSample) Fact[uint64]{
		"memory used":   func(sample *LatestSample) Fact[uint64] { return sample.MemoryUsedBytes },
		"memory total":  func(sample *LatestSample) Fact[uint64] { return sample.MemoryTotalBytes },
		"storage used":  func(sample *LatestSample) Fact[uint64] { return sample.StorageUsedBytes },
		"storage total": func(sample *LatestSample) Fact[uint64] { return sample.StorageTotalBytes },
		"traffic in":    func(sample *LatestSample) Fact[uint64] { return sample.TrafficInBps },
		"traffic out":   func(sample *LatestSample) Fact[uint64] { return sample.TrafficOutBps },
	}
	for name, read := range sizes {
		assert.Equal(t, wordNotReported, read(&empty).Shown(writeSize).Words(), name)
		assert.Equal(t, Given(uint64(0)), read(&measured), name)
	}

	writeCount := func(int) string { return "a number" }
	counts := map[string]func(*LatestSample) Fact[int]{
		"peers established":     func(sample *LatestSample) Fact[int] { return sample.PeersEstablished },
		"peers down":            func(sample *LatestSample) Fact[int] { return sample.PeersDown },
		"peers admin down":      func(sample *LatestSample) Fact[int] { return sample.PeersAdminDown },
		"interfaces up":         func(sample *LatestSample) Fact[int] { return sample.InterfacesUp },
		"interfaces down":       func(sample *LatestSample) Fact[int] { return sample.InterfacesDown },
		"interfaces admin down": func(sample *LatestSample) Fact[int] { return sample.InterfacesAdminDown },
	}
	for name, read := range counts {
		assert.Equal(t, wordNotReported, read(&empty).Shown(writeCount).Words(), name)
		assert.Equal(t, Given(0), read(&measured), name)
	}

	devices := sampledDevices()
	views := sampledViews(devices...)

	t.Run("a measured 0 is shown", func(t *testing.T) {
		row := sampledRow(t, sampledIdle, devices...)
		assert.Contains(t, row, `aria-label="CPU 0%"`)
		assert.Contains(t, row, `aria-label="Memory 0%"`)
		assert.NotContains(t, row, "ot reported")

		now := sampledNow(t, sampledIdle, devices...)
		assert.Contains(t, now, `aria-label="CPU 0%"`)
		assert.Contains(t, now, `aria-label="Storage 0%"`)
		assert.NotContains(t, now, "ot reported")

		assert.Contains(t, sampledText(sampledCard(t, sampledIdle, cardMemory, devices...)), "Used 0.0 B Total 0.0 B")
	})

	t.Run("a measured 0 is ranked", func(t *testing.T) {
		ranked, err := Busiest(views, MetricCPU, len(views))
		require.NoError(t, err)
		assert.Equal(t, []Ranked{{sampledBusy, 71}, {sampledIdle, 0}}, ranked)

		assert.Contains(t, sampledText(sampledBusiest(t, MetricTrafficIn, devices...)), sampledIdle+" 0% 0.0 bit/s")

		const otherIdle = "idle-02"
		card := sampledBusiest(t, MetricTrafficIn, testConnected(sampledIdle, "1.4.2", 0, 0), testConnected(otherIdle, "1.4.2", 0, 0))
		assert.Contains(t, sampledText(card), sampledIdle+" 0% 0.0 bit/s", "every ranked device measured 0")
		assert.Contains(t, sampledText(card), otherIdle+" 0% 0.0 bit/s", "every ranked device measured 0")
		assert.Equal(t, 2, strings.Count(card, `aria-label="Traffic in 0%"`))
		assert.NotContains(t, card, "ot reported")
	})

	t.Run("a measured 0 is filtered", func(t *testing.T) {
		assert.Equal(t, []string{sampledIdle}, sampledFiltered(t, views, "cpu:0"))
		assert.Equal(t, []string{sampledIdle}, sampledFiltered(t, views, "cpu:<10"))
		assert.Equal(t, []string{sampledIdle}, sampledFiltered(t, views, "memory:<10"))
		assert.Equal(t, []string{sampledIdle}, sampledFiltered(t, views, "uptime:<1h"))
	})

	t.Run("a measured 0 is sorted between a missing figure and a larger one", func(t *testing.T) {
		assert.Equal(t, []string{sampledFirst, sampledIdle, sampledBusy}, sampledSorted(t, views, fieldCPU))
		assert.Equal(t, []string{sampledFirst, sampledIdle, sampledBusy}, sampledSorted(t, views, fieldMemory))
	})
}

// TestFirstTickSampleNotReported shows a device whose last sample is its first,
// so that it has no CPU figure, no traffic figure, and a memory total without
// the used figure.
//
// VALIDATES: AC-19 -- each missing figure reads "Not reported" and draws no
// bar, the device matches no filter on it in either direction, keeps its row in
// a sort, and is in no ranking by it. Each figure the sample carries is shown.
// PREVENTS: a device that has not measured its processor shown as idle.
func TestFirstTickSampleNotReported(t *testing.T) {
	devices := sampledDevices()
	views := sampledViews(devices...)

	t.Run("the cells", func(t *testing.T) {
		row := sampledRow(t, sampledFirst, devices...)
		assert.Contains(t, row, `aria-label="CPU, not reported"`)
		assert.Contains(t, row, `aria-label="Memory, not reported"`)
		assert.Equal(t, 2, strings.Count(row, `title="Not reported"`), "the CPU and the Memory cell")
		assert.NotContains(t, row, "fleet-usage-fill", "a missing figure draws no bar")
		assert.NotContains(t, row, "0%")
	})

	t.Run("the Now section", func(t *testing.T) {
		now := sampledNow(t, sampledFirst, devices...)
		assert.Contains(t, now, `aria-label="CPU, not reported"`)
		assert.Contains(t, now, `aria-label="Memory, not reported"`)
		assert.Contains(t, now, `aria-label="Storage 25%"`, "the sample carries this figure")
		assert.Contains(t, sampledText(now), "Uptime 1d", "the sample carries the start time")
	})

	t.Run("the filters", func(t *testing.T) {
		assert.Equal(t, []string{sampledIdle}, sampledFiltered(t, views, "cpu:<50"))
		assert.Equal(t, []string{sampledBusy}, sampledFiltered(t, views, "cpu:>50"))
		assert.NotContains(t, sampledFiltered(t, views, "cpu:0"), sampledFirst)
	})

	t.Run("the sort", func(t *testing.T) {
		assert.Equal(t, []string{sampledFirst, sampledIdle, sampledBusy}, sampledSorted(t, views, fieldCPU))
		assert.Equal(t, []string{sampledBusy, sampledIdle, sampledFirst}, sampledSorted(t, views, "-"+fieldCPU))
	})

	t.Run("the rankings", func(t *testing.T) {
		for _, metric := range []Metric{MetricCPU, MetricMemory, MetricTrafficIn, MetricTrafficOut} {
			ranked, err := Busiest(views, metric, len(views))
			require.NoError(t, err, metric.Key())
			require.Len(t, ranked, 2, metric.Key())
			for _, entry := range ranked {
				assert.NotEqual(t, sampledFirst, entry.Device, metric.Key())
			}
		}

		byLoad, err := Busiest(views, MetricLoad, 1)
		require.NoError(t, err)
		assert.Equal(t, []Ranked{{sampledFirst, 0.5}}, byLoad, "the sample carries the load")
	})

	t.Run("a ranking with no device", func(t *testing.T) {
		card := sampledBusiest(t, MetricCPU, sampledFirstTick())
		assert.Contains(t, card, `<p class="fleet-dashboard-note">Not reported</p>`)
		assert.NotContains(t, card, sampledFirst)
	})

	t.Run("a memory total without the used figure", func(t *testing.T) {
		card := sampledCard(t, sampledFirst, cardMemory, devices...)
		assert.Contains(t, card, `aria-label="Used, not reported"`)
		assert.NotContains(t, card, "fleet-usage-fill")
		assert.Contains(t, sampledText(card), "Used Not reported Total 4.0 GiB")
	})

	t.Run("a storage card with every figure", func(t *testing.T) {
		card := sampledCard(t, sampledFirst, cardStorage, devices...)
		assert.Contains(t, card, `aria-label="Used 25%"`)
		assert.Contains(t, sampledText(card), "Used 1.0 GiB Total 4.0 GiB")
	})
}

// TestMissingStartTimeNotReported shows a connected and an offline device whose
// last sample does not say when the daemon started, and a connected device with
// no sample at all.
//
// VALIDATES: AC-19 -- the uptime of each connected device reads "Not reported"
// in the table, the side panel, the dashboard and the System tab, matches no
// uptime filter in either direction and sorts beside the unknown ones. The
// offline device keeps the dash of a value it cannot have.
// PREVENTS: an uptime counted from the zero time, or shown as 0, and a missing
// sample shown as an uptime known to be absent.
func TestMissingStartTimeNotReported(t *testing.T) {
	const connectedName, silentName, offlineName = "connected-01", "silent-01", "offline-01"

	connected := testConnected(connectedName, "1.4.2", 10, 20)
	connected.Latest.StartedAt = Fact[time.Time]{}
	silent := testConnected(silentName, "1.4.2", 0, 0)
	silent.Latest = LatestSample{}
	offline := testConnected(offlineName, "1.4.2", 10, 20)
	offline.Connection = Connection{EverConnected: true, LastSeen: testNow.Add(-time.Hour)}
	offline.Latest.StartedAt = Fact[time.Time]{}
	devices := []Device{testConnected(sampledBusy, "1.4.2", 71, 40), connected, silent, offline}
	views := sampledViews(devices...)

	assert.Contains(t, sampledUptime(t, connectedName, devices...), `title="Not reported"`)
	assert.Contains(t, sampledUptime(t, silentName, devices...), `title="Not reported"`)
	assert.Contains(t, sampledUptime(t, offlineName, devices...), `title="No value"`)

	for name, want := range map[string]string{
		connectedName: "Uptime Not reported", silentName: "Uptime Not reported", offlineName: "Uptime -",
	} {
		assert.Contains(t, sampledText(sampledNow(t, name, devices...)), want, name)
		assert.Contains(t, sampledText(sampledCard(t, name, cardQuickInfo, devices...)), want, name)

		request := dashboardRequest(t, newSampledSource(devices...), "/fleet/device/"+name+"/system/")
		view, err := FindDevice(request.Snapshot.Views, name)
		require.NoError(t, err)
		assert.Contains(t, sampledText(renderMarkup(t, identitySection(t.Context(), request, view))), want, name)
	}

	assert.Equal(t, []string{sampledBusy}, sampledFiltered(t, views, "uptime:>1h"))
	assert.Empty(t, sampledFiltered(t, views, "uptime:<1h"))
	assert.Equal(t, sampledBusy, sampledSorted(t, views, "uptime")[3], "the known uptime comes after the unknown ones")
}

// sampledNoCount is the one line of a card whose sample carries none of its
// counts.
const sampledNoCount = `<p class="fleet-dashboard-note">Not reported</p>`

// sampledArc opens one drawn arc of a donut.
const sampledArc = `class="fleet-donut-arc `

// TestNoBGPSampleNotReported shows a device that runs no BGP, whose last sample
// carries no peer count, beside a device that runs BGP with no peer and one with
// peers.
//
// VALIDATES: AC-19 -- without a count the Peers and Interfaces cards read "Not
// reported" and draw no donut, the ranking by peers leaves the device out, and
// "Peers up" leaves it out and says how many devices it covers, in a tooltip and
// for a screen reader. Over devices with no count at all it reads "Not
// reported". A measured 0 is shown, ranked and covered.
// PREVENTS: a device with no BGP said to have 0 peers, and an estate figure that
// passes for the whole estate.
func TestNoBGPSampleNotReported(t *testing.T) {
	missing := Fact[int]{}
	noBGP := sampledFirstTick()
	noBGP.Labels = testLabels("site=lon")
	noPeer := sampledCounts(sampledIdle, Given(0), Given(0), Given(0))
	peered := sampledCounts(sampledBusy, Given(3), Given(1), Given(1))

	t.Run("a card with no count", func(t *testing.T) {
		for _, name := range []string{cardPeers, cardInterfaces} {
			card := sampledCard(t, sampledFirst, name, noBGP, noPeer)
			assert.Contains(t, card, sampledNoCount, name)
			assert.NotContains(t, card, "fleet-donut", name)
			assert.NotContains(t, card, dashboardNoSample, "a sample did arrive")
		}
	})

	t.Run("a card with a measured 0", func(t *testing.T) {
		peers := sampledCard(t, sampledIdle, cardPeers, noBGP, noPeer)
		assert.Contains(t, sampledText(peers), "Established 0 Not established 0 Administratively down 0 Total 0")
		assert.Contains(t, peers, `total 0"`)
		assert.NotContains(t, peers, "ot reported")

		interfaces := sampledCard(t, sampledIdle, cardInterfaces, noBGP, noPeer)
		assert.Contains(t, sampledText(interfaces), "Up 0 Down 0 Administratively down 0 Total 0")
		assert.NotContains(t, interfaces, "ot reported")
	})

	t.Run("one count of two missing", func(t *testing.T) {
		const halfName = "half-01"
		half := sampledCounts(halfName, Given(3), missing, Given(1))
		card := sampledCard(t, halfName, cardPeers, half)
		assert.Contains(t, sampledText(card), "Established 3 Not established - Administratively down 1 Total -")
		assert.Contains(t, card, `total Not reported"`, "the name of the ring says that the total is missing")
		assert.Equal(t, 2, strings.Count(card, `title="Not reported"`), "the count and the total")
		assert.Equal(t, 2, strings.Count(card, sampledArc), "a missing count draws no arc")
		assert.Equal(t, "Peers up 3 of 5 Covers 1 of 2 devices.", sampledText(sampledPeersUp(t, pathEstate, peered, half)),
			"how many peers the device has configured is not known")

		half = sampledCounts(halfName, missing, Given(2), Given(0))
		half.Latest.InterfacesUp = missing
		half.Latest.InterfacesDown = Given(4)
		assert.Contains(t, sampledText(sampledCard(t, halfName, cardPeers, half)),
			"Established - Not established 2 Administratively down 0 Total -")
		assert.Contains(t, sampledText(sampledCard(t, halfName, cardInterfaces, half)),
			"Up - Down 4 Administratively down 0 Total -")
		assert.Equal(t, "Peers up Not reported", sampledText(sampledPeersUp(t, pathEstate, half)))
	})

	t.Run("the ranking", func(t *testing.T) {
		views := sampledViews(noBGP, noPeer, peered)
		ranked, err := Busiest(views, MetricPeersEstablished, len(views))
		require.NoError(t, err)
		assert.Equal(t, []Ranked{{sampledBusy, 3}, {sampledIdle, 0}}, ranked)
	})

	for name, target := range map[string]string{"estate": pathEstate, "group": pathDashboardGroup} {
		t.Run("Peers up of the "+name, func(t *testing.T) {
			mixed := sampledPeersUp(t, target, noBGP, noPeer, peered)
			assert.Equal(t, "Peers up 3 of 5 Covers 2 of 3 devices.", sampledText(mixed))
			assert.Contains(t, mixed, `title="Covers 2 of 3 devices."`)
			assert.Contains(t, mixed, `<span class="fleet-visually-hidden">Covers 2 of 3 devices.</span>`)

			none := sampledPeersUp(t, target, noBGP)
			assert.Equal(t, "Peers up Not reported", sampledText(none))
			assert.NotContains(t, none, "fleet-info-mark")

			assert.Equal(t, "Peers up 0 of 0", sampledText(sampledPeersUp(t, target, noPeer)), "a measured 0")

			whole := sampledPeersUp(t, target, noPeer, peered)
			assert.Equal(t, "Peers up 3 of 5", sampledText(whole))
			assert.NotContains(t, whole, "fleet-info-mark", "every device is covered, so there is nothing to explain")
		})
	}

	t.Run("a device with no sample", func(t *testing.T) {
		const silentName = "silent-01"
		silent := testConnected(silentName, "1.4.2", 0, 0)
		silent.Latest = LatestSample{}
		assert.Contains(t, sampledCard(t, silentName, cardPeers, silent), dashboardNoSample)
		assert.Equal(t, "Peers up 3 of 5 Covers 1 of 2 devices.", sampledText(sampledPeersUp(t, pathEstate, peered, silent)))
	})
}

// TestAdminDownNotReported shows a device whose last sample does not count what
// is administratively down apart, so that its down counts include it.
//
// VALIDATES: AC-19 -- the administratively-down row of the Peers and of the
// Interfaces card has no count, no link and no arc, and the total is still
// known. The row of the down count says what it includes, and its link opens
// exactly as many rows. "Peers up" says that these peers are not reported apart,
// in a tooltip and for a screen reader.
// PREVENTS: an administratively-down count that never arrived shown as 0, and a
// down count that differs from the rows behind it.
func TestAdminDownNotReported(t *testing.T) {
	mixed := sampledCounts(edgeLon01, Given(10), Given(2), Fact[int]{})
	mixed.Latest.InterfacesUp = Given(2)
	mixed.Latest.InterfacesDown = Given(2)
	mixed.Latest.InterfacesAdminDown = Fact[int]{}
	request := dashboardRequest(t, newSampledSource(mixed), "/fleet/device/"+edgeLon01+"/dashboard/")
	scope := dashboardScopeFor(t, request)
	rows := newLinksSource()

	t.Run("the Peers card", func(t *testing.T) {
		const info = "Includes the peers that are administratively down, which this device does not report apart."
		component, err := dashboardPeersCard(t.Context(), request, scope, CardView{Title: "Peers"})
		require.NoError(t, err)
		card := renderMarkup(t, component)
		assert.Contains(t, sampledText(card), "Established 10 Not established 2 "+info+" Administratively down - Total 12")
		assert.Contains(t, card, `title="`+info+`"`)
		assert.Contains(t, card, `total 12"`)
		assert.Equal(t, 1, strings.Count(card, `title="Not reported"`))
		assert.Equal(t, 2, strings.Count(card, sampledArc))

		peers, err := rows.DevicePeers(t.Context(), edgeLon01)
		require.NoError(t, err)
		links := cardLinks(t, component, "/fleet/device/"+edgeLon01+"/"+dashTabRouting+"/")
		require.Len(t, links, 2, "the missing count has no link")
		for index, want := range []int{10, 2} {
			filter, parseErr := peerFilters.Parse(testAddress(t, links[index]).View.Filter, nil)
			require.NoError(t, parseErr, links[index])
			assert.Len(t, filter.Apply(peers), want, links[index])
		}
	})

	t.Run("the Interfaces card", func(t *testing.T) {
		const info = "Includes the interfaces that are administratively down, which this device does not report apart."
		component, err := dashboardInterfacesCard(t.Context(), request, scope, CardView{Title: titleInterfaces})
		require.NoError(t, err)
		card := renderMarkup(t, component)
		assert.Contains(t, sampledText(card), "Up 2 Down 2 "+info+" Administratively down - Total 4")
		assert.Contains(t, card, `title="`+info+`"`)
		assert.Equal(t, 1, strings.Count(card, `title="Not reported"`))
		assert.Equal(t, 2, strings.Count(card, sampledArc))

		interfaces, err := rows.DeviceInterfaces(t.Context(), edgeLon01)
		require.NoError(t, err)
		links := cardLinks(t, component, "/fleet/device/"+edgeLon01+"/"+dashTabInterfaces+"/")
		require.Len(t, links, 2, "the missing count has no link")
		for index, want := range [][]string{{"eth0", "eth1"}, {"eth2", "eth3"}} {
			filter, parseErr := interfaceFilters.Parse(testAddress(t, links[index]).View.Filter, nil)
			require.NoError(t, parseErr, links[index])
			kept := filter.Apply(interfaces)
			names := make([]string, 0, len(kept))
			for at := range kept {
				names = append(names, kept[at].Name)
			}
			assert.Equal(t, want, names, links[index])
		}
	})

	t.Run("Peers up", func(t *testing.T) {
		const note = "Peers that are administratively down are counted too, and are not reported apart."
		apart := sampledCounts(sampledBusy, Given(3), Given(1), Given(1))

		for _, target := range []string{pathEstate, pathDashboardGroup} {
			figure := sampledPeersUp(t, target, mixed, apart)
			assert.Equal(t, "Peers up 13 of 17 "+note, sampledText(figure), target)
			assert.Contains(t, figure, `title="`+note+`"`, target)
			assert.Contains(t, figure, `<span class="fleet-visually-hidden">`+note+`</span>`, target)

			assert.NotContains(t, sampledPeersUp(t, target, apart), "fleet-info-mark", "a count of its own needs no note")
		}

		assert.Equal(t, "Peers up 10 of 12 Covers 1 of 2 devices. "+note,
			sampledText(sampledPeersUp(t, pathEstate, mixed, sampledFirstTick())))
	})
}

// TestResourcesNotReported shows the Resources section of devices that answered
// some of its figures, none of them, and a measured 0 for each.
//
// VALIDATES: AC-19 -- each missing figure reads "Not reported" and draws no bar,
// a used size without its total and a total without the used size are each shown
// on their own, and a measured 0 is shown as 0.
// PREVENTS: a device that measured no processor shown as idle, and a memory that
// nobody read shown as 0 bytes.
func TestResourcesNotReported(t *testing.T) {
	names := []string{"CPU", "Memory", "Storage"}

	t.Run("no CPU figure", func(t *testing.T) {
		section := sampledResources(t, &Resources{
			Load:            Given(1.5),
			MemoryUsedBytes: Given(uint64(1 << 30)), MemoryTotalBytes: Given(uint64(4 << 30)),
			StorageUsedBytes: Given(uint64(2 << 30)), StorageTotalBytes: Given(uint64(4 << 30)),
		})
		text := sampledText(section)
		assert.Contains(t, section, `aria-label="CPU, not reported"`)
		assert.NotContains(t, section, `aria-label="CPU 0%"`)
		assert.Contains(t, text, "Load 1.50")
		assert.Contains(t, section, `aria-label="Memory 25%"`)
		assert.Contains(t, text, "USED 1.0 GiB AVAILABLE 3.0 GiB TOTAL 4.0 GiB")
		assert.Contains(t, section, `aria-label="Storage 50%"`)
		assert.Equal(t, 2, strings.Count(section, "fleet-usage-fill"), "the CPU draws no bar")
	})

	t.Run("no figure", func(t *testing.T) {
		section := sampledResources(t, &Resources{})
		text := sampledText(section)
		for _, name := range names {
			assert.Contains(t, section, `aria-label="`+name+`, not reported"`)
		}
		assert.NotContains(t, section, "fleet-usage-fill")
		assert.Contains(t, text, "Load not reported")
		assert.Contains(t, text, "LOAD Not reported")
		assert.Equal(t, 2, strings.Count(text, "USED Not reported AVAILABLE Not reported TOTAL Not reported"),
			"the memory and the storage")
		assert.NotContains(t, text, "0%")
		assert.NotContains(t, text, "0.0 B")
	})

	t.Run("one size of two", func(t *testing.T) {
		section := sampledResources(t, &Resources{
			CPUPercent: Given(5.0), Load: Given(0.5),
			MemoryTotalBytes: Given(uint64(4 << 30)), StorageUsedBytes: Given(uint64(1 << 30)),
		})
		text := sampledText(section)
		assert.Contains(t, text, "USED Not reported AVAILABLE Not reported TOTAL 4.0 GiB")
		assert.Contains(t, text, "USED 1.0 GiB AVAILABLE Not reported TOTAL Not reported")
		assert.Contains(t, section, `aria-label="Memory, not reported"`)
		assert.Contains(t, section, `aria-label="Storage, not reported"`)
		assert.Equal(t, 1, strings.Count(section, "fleet-usage-fill"), "the CPU alone draws a bar")
	})

	t.Run("a measured 0", func(t *testing.T) {
		section := sampledResources(t, &Resources{
			CPUPercent: Given(0.0), Load: Given(0.0),
			MemoryUsedBytes: Given(uint64(0)), MemoryTotalBytes: Given(uint64(4 << 30)),
			StorageUsedBytes: Given(uint64(0)), StorageTotalBytes: Given(uint64(4 << 30)),
		})
		text := sampledText(section)
		for _, name := range names {
			assert.Contains(t, section, `aria-label="`+name+` 0%"`)
		}
		assert.Contains(t, text, "LOAD 0.00")
		assert.Equal(t, 2, strings.Count(text, "USED 0.0 B AVAILABLE 4.0 GiB TOTAL 4.0 GiB"))
		assert.NotContains(t, section, "ot reported")
	})
}
