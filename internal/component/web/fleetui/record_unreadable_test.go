// VALIDATES: every place that says a device never connected or never fetched
// says instead that its record cannot be read, when the hub cannot read it.
// PREVENTS: "The hub has never seen it" about a device whose history the hub
// holds and cannot read, which sends the operator to the device and not to the
// damaged record.

package fleetui

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// valuesText answers what rows draw, one line for each row, with its label.
func valuesText(rows []ValueView) string {
	lines := make([]string, 0, len(rows))
	for index := range rows {
		text, _ := rows[index].Text.Value()
		lines = append(lines, rows[index].Label+": "+text+rows[index].Status.Word)
	}

	return strings.Join(lines, "\n")
}

// recordPlace is one place that draws a fact out of the hub's record.
type recordPlace struct {
	name string
	draw func(request *PageRequest, view *DeviceView) string
	// never is what the place says of a device the hub never saw, and unread
	// what it says of one whose record it cannot read.
	never, unread []string
}

// recordPlaces answers every place that says "never" of a device.
func recordPlaces(t *testing.T) []recordPlace {
	t.Helper()

	neverFetched := ConfigStatus(ConfigStateNeverFetched).Word
	sentence := []string{sentenceRecordUnreadable}
	scopeOf := func(view *DeviceView) *dashboardScope {
		return &dashboardScope{
			object: Address{Kind: ObjectDevice, Device: view.Device.Name},
			views:  []DeviceView{*view}, device: view,
		}
	}

	return []recordPlace{
		{
			name:  "the banner of the Config tab",
			draw:  func(request *PageRequest, view *DeviceView) string { return offlineBanner(request, view).Text },
			never: []string{"The hub has never seen it."}, unread: sentence,
		},
		{
			name: "the state line of the Config tab",
			draw: func(request *PageRequest, view *DeviceView) string { return valuesText(configStateRows(request, view)) },
			never: []string{
				wordConfigTitle + ": " + neverFetched, "Device runs: " + versionText(""), "Last fetch: " + wordNever,
			},
			unread: []string{
				wordConfigTitle + ": " + wordRecordUnreadable, "Device runs: " + wordRecordUnreadable, "Last fetch: " + wordRecordUnreadable,
			},
		},
		{
			name: "the offline state of the dashboard",
			draw: func(request *PageRequest, view *DeviceView) string {
				return renderMarkup(t, dashboardOfflineSlot(request, scopeOf(view)))
			},
			never: []string{"It has never connected, so it has reported nothing."}, unread: sentence,
		},
		{
			name: "the Quick info card",
			draw: func(_ *PageRequest, view *DeviceView) string {
				return valuesText(quickInfoView(scopeOf(view), CardView{}).Items)
			},
			never:  []string{wordConfigTitle + ": " + neverFetched, devicesWordLastSeen + ": " + wordNever},
			unread: []string{wordConfigTitle + ": " + wordRecordUnreadable, devicesWordLastSeen + ": " + wordRecordUnreadable},
		},
		{
			name: "the Configuration card",
			draw: func(request *PageRequest, view *DeviceView) string {
				return valuesText(deviceConfigView(request, scopeOf(view), CardView{}).Rows)
			},
			never: []string{devicesWordState + ": " + neverFetched, "Last fetch: " + wordNever},
			unread: []string{
				devicesWordState + ": " + wordRecordUnreadable, "Device version: " + wordRecordUnreadable,
				"Last fetch: " + wordRecordUnreadable, "Fetch result: " + wordRecordUnreadable,
			},
		},
		{
			name:  "the Console tab",
			draw:  func(request *PageRequest, view *DeviceView) string { return consoleOfflineHero(request, view).Detail },
			never: []string{"The hub has never seen it, so there is no console to open."}, unread: sentence,
		},
		{
			name:  "the Management section",
			draw:  connectedText,
			never: []string{"Never connected"}, unread: []string{wordRecordUnreadable},
		},
		{
			name:  "the note of a section",
			draw:  reportedNote,
			never: []string{"was never seen"}, unread: sentence,
		},
		{
			name: "the row of the devices table",
			draw: func(request *PageRequest, view *DeviceView) string {
				seen, _ := devicesSeenCell(request, view).Text.Value()

				return "seen: " + seen + "\nconfig: " + devicesCells(request, view)[4].Status.Word
			},
			never:  []string{"seen: \n", "config: " + neverFetched},
			unread: []string{"seen: " + wordRecordUnreadable, "config: " + wordRecordUnreadable},
		},
		{
			name: "the side panel of the devices table",
			draw: func(request *PageRequest, view *DeviceView) string {
				return valuesText(devicesConnectionRows(request, view))
			},
			never: []string{devicesWordLastSeen + ": \n", wordConfigTitle + ": " + neverFetched},
			unread: []string{
				devicesWordLastSeen + ": " + wordRecordUnreadable, "Last configuration fetch: " + wordRecordUnreadable,
				"Fetch result: " + wordRecordUnreadable, wordConfigTitle + ": " + wordRecordUnreadable,
			},
		},
	}
}

// recordRequest answers a request on the dashboard of the device named name.
func recordRequest(name string) *PageRequest {
	return &PageRequest{
		Address:  Address{Kind: ObjectDevice, Device: name},
		Source:   partsOf(newTestSource()),
		Username: testUser,
		Snapshot: &Snapshot{Now: testNow},
	}
}

// TestUnreadableRecordIsNotNever draws, in every place that says "never", a
// device the hub never saw and one whose record it cannot read.
//
// VALIDATES: the first keeps the words of a device that never connected. The
// second is said to have a record that cannot be read, and never to have never
// connected.
// MUTATION: any one place writing its "never" words without asking whether the
// record can be read.
func TestUnreadableRecordIsNotNever(t *testing.T) {
	const name = "edge-lost-01"
	unseen := Device{Name: name, Config: ConfigFacts{State: ConfigStateNeverFetched, HubVersion: "v-hub"}}
	lost := unseen
	lost.RecordUnreadable = true
	views := DeriveDevices([]Device{unseen, lost}, Given([]Alarm{}), Given([]Task{}), testNow)
	require.Len(t, views, 2)

	for _, place := range recordPlaces(t) {
		t.Run(place.name, func(t *testing.T) {
			of := place.draw(recordRequest(name), &views[0])
			for _, words := range place.never {
				assert.Contains(t, of, words)
			}
			for _, words := range place.unread {
				assert.NotContains(t, of, words)
			}

			of = place.draw(recordRequest(name), &views[1])
			for _, words := range place.unread {
				assert.Contains(t, of, words)
			}
			for _, words := range place.never {
				assert.NotContains(t, of, words)
			}
		})
	}
}

// TestUnreadableRecordKeepsWhatTheHubHolds draws a device that connected and
// fetched since the hub failed to read its record, while the record could not
// be written again either.
//
// VALIDATES: a fact the hub holds is drawn, whatever the state of the record.
// PREVENTS: a connected device in sync hidden behind its damaged history.
// MUTATION: a place that asks only whether the record can be read.
func TestUnreadableRecordKeepsWhatTheHubHolds(t *testing.T) {
	const name = "edge-back-01"
	device := Device{
		Name: name, RecordUnreadable: true,
		Connection: Connection{EverConnected: true, LastSeen: testNow.Add(-time.Hour)},
		Config: ConfigFacts{
			State: ConfigStateInSync, HubVersion: "v-hub", DeviceVersion: "v-hub",
			Fetched: true, LastFetch: testNow.Add(-time.Hour), LastFetchResult: "served",
		},
	}
	views := DeriveDevices([]Device{device}, Given([]Alarm{}), Given([]Task{}), testNow)
	require.Len(t, views, 1)

	for _, place := range recordPlaces(t) {
		t.Run(place.name, func(t *testing.T) {
			drawn := place.draw(recordRequest(name), &views[0])
			assert.NotContains(t, drawn, wordRecordUnreadable)
			assert.NotContains(t, drawn, sentenceRecordUnreadable)
		})
	}
}

// TestFetchedDeviceWithNoVersionIsNotReported draws the state line of a device
// that fetched and whose running version the hub does not hold.
//
// VALIDATES: the version reads "Not reported", and "none" is kept for a device
// that never fetched.
// MUTATION: drop the test of Fetched in configStateRows.
func TestFetchedDeviceWithNoVersionIsNotReported(t *testing.T) {

	request := recordRequest("edge-01")
	view := &DeviceView{Device: Device{Name: "edge-01", Config: ConfigFacts{
		State: ConfigStateInSync, HubVersion: "v-hub", Fetched: true, LastFetch: testNow.Add(-time.Hour),
	}}}

	assert.Contains(t, valuesText(configStateRows(request, view)), "Device runs: "+wordNotReported)
}
