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
//	first-tick-01  the first sample of a device: no CPU, no traffic, a memory
//	               total without the used figure, and the figures it does carry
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

// DeviceSystem answers the clock the Identity section asks for.
func (*sampledSource) DeviceSystem(context.Context, string) (DeviceSystem, error) {
	return DeviceSystem{Time: testNow}, nil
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

// TestFactZeroValueIsNotReported reads a sample whose figures nobody filled,
// and one whose every figure is a measured 0.
//
// VALIDATES: AC-19 -- the zero value of each host and traffic figure and of the
// start time is a gap that reads "Not reported"; a measured 0 is carried, and is
// shown, ranked, filtered and sorted as 0.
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
