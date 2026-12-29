// Design: docs/architecture/fleet-interface.md -- a last sample that is not of now
// Related: sampled_test.go -- the source and the readers of these tests

package fleetui

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The devices of this file, all of the site lon:
//
//	kept-01     offline for an hour, whose last sample is the highest in every
//	            figure: cpu 90, memory 80, 7 peers up of 9
//	busy-01     connected: cpu 10, memory 20, 3 peers up of 5
//	stopped-01  connected, and its last sample is two hours old
const (
	keptOffline = "kept-01"
	keptStopped = "stopped-01"
)

// The times of the devices of this file.
var (
	keptSeenAt    = testNow.Add(-time.Hour)
	keptSampledAt = testNow.Add(-2 * time.Hour)
)

// keptNote is what a card of an offline device says of its values.
func keptNote() string {
	return "The device is offline. These values were reported before it was last seen, 1 hour ago (" +
		exactTime(keptSeenAt) + ")."
}

// keptDevices answers the offline device with its kept sample, and the connected
// one.
func keptDevices() (offline, connected Device) {
	offline = sampledCounts(keptOffline, Given(7), Given(2), Given(0))
	offline.Connection = Connection{EverConnected: true, LastSeen: keptSeenAt}
	offline.Latest.At = keptSampledAt
	offline.Latest.CPUPercent = Given(90.0)
	offline.Latest.MemoryPercent = Given(80.0)
	offline.Latest.TrafficInBps = Given(uint64(8_000_000))

	connected = sampledCounts(sampledBusy, Given(3), Given(1), Given(1))
	connected.Latest.CPUPercent = Given(10.0)
	connected.Latest.MemoryPercent = Given(20.0)

	return offline, connected
}

// TestOfflineDeviceNotInFiguresOfNow draws the figures over several devices while
// the hub keeps the last sample of one that disconnected.
//
// VALIDATES: AC-19 -- "Peers up" of the estate and of a group counts the connected
// devices alone and says how many devices it covers. Busiest devices ranks the
// connected ones alone, by every metric. With no connected device both read "Not
// reported".
// PREVENTS: peers of a device that left counted as up now, and an offline device at
// the top of a ranking.
// MUTATION: peers.add outside the test of Connected in Figures, or Busiest without
// its test of Connected.
func TestOfflineDeviceNotInFiguresOfNow(t *testing.T) {
	offline, connected := keptDevices()

	for name, target := range map[string]string{"estate": pathEstate, "group": pathDashboardGroup} {
		t.Run("Peers up of the "+name, func(t *testing.T) {
			assert.Equal(t, "Peers up 3 of 5 Covers 1 of 2 devices.",
				sampledText(sampledPeersUp(t, target, offline, connected)))
			assert.Equal(t, "Peers up Not reported", sampledText(sampledPeersUp(t, target, offline)))
		})
	}

	t.Run("Busiest devices", func(t *testing.T) {
		for _, metric := range []Metric{MetricCPU, MetricMemory, MetricTrafficIn, MetricPeersEstablished} {
			ranked, err := Busiest(sampledViews(offline, connected), metric, 5)
			require.NoError(t, err)
			require.Len(t, ranked, 1, metric.Key())
			assert.Equal(t, sampledBusy, ranked[0].Device, metric.Key())
		}

		card := sampledBusiest(t, MetricCPU, offline, connected)
		assert.Contains(t, card, sampledBusy)
		assert.NotContains(t, card, keptOffline)
		assert.Contains(t, sampledText(sampledBusiest(t, MetricCPU, offline)), "Not reported")
	})
}

// TestOfflineDeviceHasNoUseNow reads the devices table over the same two devices.
//
// VALIDATES: AC-19 -- the CPU and Memory cells of the offline device hold the dash
// of a value it cannot have, no number filter matches the device in any direction,
// and a sort keeps it beside the devices without the figure. The cells and the
// filters of the connected device are as they were.
// PREVENTS: a kept figure shown as the use of now, and a cell that disagrees with
// the filter of its column.
// MUTATION: useNow answering its figure for an offline device; deviceCPU or a cell
// reading the last sample without useNow.
func TestOfflineDeviceHasNoUseNow(t *testing.T) {
	offline, connected := keptDevices()

	row := sampledRow(t, keptOffline, offline, connected)
	assert.Contains(t, row, `aria-label="CPU, No value"`)
	assert.Contains(t, row, `aria-label="Memory, No value"`)
	assert.NotContains(t, row, "90%")
	assert.NotContains(t, row, "80%")

	held := sampledRow(t, sampledBusy, offline, connected)
	assert.Contains(t, held, `aria-label="CPU 10%"`)
	assert.Contains(t, held, `aria-label="Memory 20%"`)

	views := sampledViews(offline, connected)
	for _, text := range []string{"cpu:>5", "cpu:<95", "memory:>5", "memory:<95"} {
		assert.Equal(t, []string{sampledBusy}, sampledFiltered(t, views, text), text)
	}
	assert.Empty(t, sampledFiltered(t, views, "cpu:90"))
	assert.Empty(t, sampledFiltered(t, views, "memory:80"))
	assert.Equal(t, []string{keptOffline, sampledBusy}, sampledSorted(t, views, "cpu"),
		"the known use comes after the unknown one")

	t.Run("a figure the sample lacks", func(t *testing.T) {
		lacking := offline
		lacking.Latest.CPUPercent = Fact[float64]{}
		assert.Contains(t, sampledRow(t, keptOffline, lacking, connected), `aria-label="CPU, not reported"`)
	})
}

// TestSidePanelSaysHowOldTheValuesAre opens the side panel of the offline device,
// of a connected one that stopped sampling, and of an offline one that never sent
// a sample.
//
// VALIDATES: AC-19 -- the Now and the Health cards of an offline device keep the
// values, under the note the System tab has. The Now card says when the hub
// received the last sample, of a connected device too.
// PREVENTS: an old figure that reads as a current one, and a note about values on a
// card that has none.
// MUTATION: devicesNowRows or devicesHealthRows without the note, or a "Last
// sample" row that reads the time of the connection.
func TestSidePanelSaysHowOldTheValuesAre(t *testing.T) {
	offline, connected := keptDevices()
	sampled := "Last sample 2 hours ago (" + exactTime(keptSampledAt) + ")"
	health := func(name string, devices ...Device) string {
		return sampledText(inventoryPanel(t, partsOf(newSampledSource(devices...)), name, titleHealth))
	}

	t.Run("offline", func(t *testing.T) {
		now := sampledNow(t, keptOffline, offline, connected)
		assert.Contains(t, sampledText(now), keptNote())
		assert.Contains(t, sampledText(now), sampled)
		assert.Contains(t, now, `aria-label="CPU 90%"`, "the panel keeps the value")
		assert.Contains(t, health(keptOffline, offline, connected), keptNote())
		assert.Contains(t, health(keptOffline, offline, connected), "bgp Healthy")
	})

	t.Run("connected and no longer sampling", func(t *testing.T) {
		stopped := sampledCounts(keptStopped, Given(1), Given(0), Given(0))
		stopped.Connection.Since = testNow.Add(-3 * time.Hour)
		stopped.Latest.At = keptSampledAt
		now := sampledText(sampledNow(t, keptStopped, stopped))
		assert.Contains(t, now, sampled)
		assert.NotContains(t, now, "The device is offline")
		assert.NotContains(t, health(keptStopped, stopped), "The device is offline")
	})

	t.Run("offline with no report and no sample", func(t *testing.T) {
		silent := offline
		silent.Latest = LatestSample{}
		silent.HealthReported, silent.Health = false, nil
		now := sampledText(sampledNow(t, keptOffline, silent))
		assert.Contains(t, now, "Last sample Not reported")
		assert.NotContains(t, now, "These values")
		assert.NotContains(t, health(keptOffline, silent), "These values")
	})
}

// TestUptimeFromBeforeTheConnectionNotReported shows a device that has just come
// back, while the hub still holds the sample from before.
//
// VALIDATES: AC-19 -- the uptime reads "Not reported" in the table, the side panel,
// the dashboard and the System tab, and matches no uptime filter, until a sample of
// the present connection arrives. A sample received as the connection started counts.
// PREVENTS: the uptime from before a reboot shown for the device that rebooted.
// MUTATION: startedAt without its test of Since, or with a test that refuses a
// sample received at Since.
func TestUptimeFromBeforeTheConnectionNotReported(t *testing.T) {
	back := testConnected(sampledBusy, "1.4.2", 10, 20)
	back.Latest.At = back.Connection.Since.Add(-time.Nanosecond)
	fresh := testConnected(sampledBusy, "1.4.2", 10, 20)
	fresh.Latest.At = fresh.Connection.Since

	places := func(t *testing.T, device Device) []string {
		t.Helper()
		request := dashboardRequest(t, newSampledSource(device), "/fleet/device/"+sampledBusy+"/system/")
		view, err := FindDevice(request.Snapshot.Views, sampledBusy)
		require.NoError(t, err)

		return []string{
			sampledText(sampledNow(t, sampledBusy, device)),
			sampledText(sampledCard(t, sampledBusy, cardQuickInfo, device)),
			sampledText(renderMarkup(t, identitySection(t.Context(), request, view))),
		}
	}

	assert.Contains(t, sampledUptime(t, sampledBusy, back), `title="Not reported"`)
	for _, place := range places(t, back) {
		assert.Contains(t, place, "Uptime Not reported")
	}
	assert.Empty(t, sampledFiltered(t, sampledViews(back), "uptime:>1h"))
	assert.Empty(t, sampledFiltered(t, sampledViews(back), "uptime:<100d"))

	assert.NotContains(t, sampledUptime(t, sampledBusy, fresh), `title="Not reported"`)
	for _, place := range places(t, fresh) {
		assert.NotContains(t, place, "Uptime Not reported")
	}
	assert.Equal(t, []string{sampledBusy}, sampledFiltered(t, sampledViews(fresh), "uptime:>1h"))
}
