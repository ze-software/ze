// Design: docs/architecture/fleet-interface.md -- what an operator reads while a part behind one device is missing or fails
// Related: unavailable_test.go -- the same for the parts of the estate, and the test that runs the console and the stream
// Related: absent_walk_test.go -- the registry walk, which judges every place of a page
// Related: device_test.go -- the source of the device tabs

package fleetui

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/opererr"
)

// The problems the parts of these tests answer.
const (
	failingDeviceViewWords   = "The command relay cannot be reached."
	refusedDeviceViewWords   = "Your authorization profile does not allow commands on this device."
	failingDivergenceWords   = "The divergence cannot be read."
	failingDeviceConfigWords = "The configuration store cannot be read."
	failingEventsWords       = "The event feed is closed."
)

// failingPart answers the error of a part that fails with problem.
func failingPart(problem string) error {
	return opererr.New(problem, "The store is closed.", "ze show doctor")
}

// refusingDeviceView answers the error of a device view part that refuses the
// account.
func refusingDeviceView() error {
	return opererr.Wrap(ErrUnauthorized, refusedDeviceViewWords, "The hub denied the command.", "ask an administrator")
}

// failingDeviceView is a device view part that answers err to every question.
type failingDeviceView struct{ err error }

func (part failingDeviceView) DeviceSystem(context.Context, string) (DeviceSystem, error) {
	return DeviceSystem{}, part.err
}

func (part failingDeviceView) DeviceInterfaces(context.Context, string) ([]Interface, error) {
	return nil, part.err
}

func (part failingDeviceView) DevicePeers(context.Context, string) ([]Peer, error) {
	return nil, part.err
}

func (part failingDeviceView) DeviceFamilies(context.Context, string) ([]FamilySummary, error) {
	return nil, part.err
}

func (part failingDeviceView) DeviceAdjacencies(context.Context, string) ([]ProtocolAdjacencies, error) {
	return nil, part.err
}

func (part failingDeviceView) DeviceLogs(context.Context, string) ([]LogLine, error) {
	return nil, part.err
}

func (part failingDeviceView) Console(context.Context, string, string) (ConsoleAnswer, error) {
	return ConsoleAnswer{}, part.err
}

// failingFamilies is a device view part that fails for the BGP summary alone.
type failingFamilies struct{ DeviceViewPart }

func (failingFamilies) DeviceFamilies(context.Context, string) ([]FamilySummary, error) {
	return nil, failingPart(failingDeviceViewWords)
}

// failingDivergence is a divergence part that fails.
type failingDivergence struct{}

func (failingDivergence) Divergence(context.Context, string) (Divergence, error) {
	return Divergence{}, failingPart(failingDivergenceWords)
}

// failingDeviceConfig is a device-config part that fails.
type failingDeviceConfig struct{}

func (failingDeviceConfig) DeviceConfig(context.Context, string) (DeviceConfig, error) {
	return DeviceConfig{}, failingPart(failingDeviceConfigWords)
}

// failingEvents is an event part that refuses every subscription.
type failingEvents struct{}

func (failingEvents) Subscribe(context.Context) (*Subscription, error) {
	return nil, failingPart(failingEventsWords)
}

// consoleAnswerOver posts command to the console of edge-lon-01 over parts and
// answers the entry, after checking the status.
func consoleAnswerOver(t *testing.T, parts *Parts, command string) string {
	t.Helper()

	form := url.Values{consoleField: {command}}
	request := httptest.NewRequestWithContext(t.Context(), http.MethodPost, consoleURL(edgeLon01), strings.NewReader(form.Encode()))
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	recorder := httptest.NewRecorder()
	newConsoleHandler(parts).ServeHTTP(recorder, request)
	require.Equal(t, http.StatusOK, recorder.Code, "the terminal appends only an answer with a success status")

	return recorder.Body.String()
}

// consoleWithoutPart posts a command and opens the Console tab without the
// device view part, and posts a command over a part that fails and over one that
// refuses the account. Each entry holds the reason and no output of the device.
// TestAbsentPartOffThePages runs it.
func consoleWithoutPart(t *testing.T) {
	const command = "show version"

	source := newDeviceTestSource()
	require.Contains(t, consoleAnswerOver(t, partsOf(source), command), testVersionLine,
		"with the part, the entry holds the output of the device")

	t.Run("left out", func(t *testing.T) {
		parts := partsOf(source)
		parts.DeviceViewPart = nil

		// The empty command too: its help would invite the operator to type one.
		for _, typed := range []string{command, consoleHelp, ""} {
			entry := consoleAnswerOver(t, parts, typed)
			assert.Contains(t, entry, "The console is not available on this hub yet.", "%q", typed)
			assert.Contains(t, entry, "Try: upgrade the hub", "%q", typed)
			assert.NotContains(t, entry, "Type a command", "%q", typed)
			assert.NotContains(t, entry, testVersionLine, "%q", typed)
		}

		tab := getFleet(t, newFleetHandler(parts), deviceTarget(edgeLon01, tabDeviceConsole))
		require.Equal(t, http.StatusOK, tab.Code)
		assert.Contains(t, tab.Body.String(), "fleet-not-available-device-view")
		assert.Contains(t, tab.Body.String(), wordNotAvailable)
		assert.NotContains(t, tab.Body.String(), "data-terminal-url", "no terminal is drawn")
		assert.NotContains(t, tab.Body.String(), "Commands to try")

		offline := getFleet(t, newFleetHandler(parts), deviceTarget(coreAms01, tabDeviceConsole))
		assert.Contains(t, offline.Body.String(), "is offline, so it has no console.")
	})

	for _, tc := range []struct {
		name string
		err  error
		want []string
	}{
		{name: "failing", err: failingPart(failingDeviceViewWords), want: []string{failingDeviceViewWords, "Try: ze show doctor"}},
		{name: "refusing", err: refusingDeviceView(), want: []string{refusedDeviceViewWords, "Try: ask an administrator"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			parts := partsOf(source)
			parts.DeviceViewPart = failingDeviceView{err: tc.err}

			entry := consoleAnswerOver(t, parts, command)
			requireAll(t, entry, tc.want...)
			assert.NotContains(t, entry, testVersionLine)
		})
	}
}

// eventsWithoutPart opens the event stream and a page without the event part.
// Left out, the page names no stream, so its script opens none. A part that
// fails keeps the address: the script then says that the updates stopped.
// TestAbsentPartOffThePages runs it.
func eventsWithoutPart(t *testing.T) {
	const stream = `data-fleet-events="` + EventsPath + `"`

	for _, tc := range []struct {
		name  string
		part  EventPart
		words string
	}{
		{name: "left out", words: "The live update of a page is not available on this hub yet."},
		{name: "failing", part: failingEvents{}, words: failingEventsWords},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// The page of the estate asks for more than the shell does.
			parts := partsOf(newDashboardSource())
			parts.EventPart = tc.part

			opened := getFleet(t, newEventStream(parts), EventsPath+"?"+scopeParam+"="+url.QueryEscape(pathEstate))
			assert.Equal(t, http.StatusServiceUnavailable, opened.Code)
			assert.Contains(t, opened.Body.String(), tc.words)

			page := getFleet(t, newFleetHandler(parts), pathEstate)
			assert.Equal(t, http.StatusOK, page.Code, "the page works without live updates")
			if tc.part == nil {
				assert.NotContains(t, page.Body.String(), "data-fleet-events", "no stream to open")
			} else {
				assert.Contains(t, page.Body.String(), stream, "the script says that the updates stopped")
			}
		})
	}
}

// TestDeviceTabsWithoutDeviceView opens the tabs that show live state of a
// device while the device view part is left out, fails, and refuses the account.
//
// VALIDATES: each tab answers 200, says what became of the part, and shows no
// answer of it. The Logs tab does not say that it follows the log. The facts the
// hub holds stay on the System tab, and so does the hardware, which the
// inventory part holds: its section says nothing of the device view part.
// PREVENTS: a tab that panics, is blank or reads as a quiet device, an account
// that reads what its profile denies, and hardware the hub holds hidden behind
// the state of another part.
func TestDeviceTabsWithoutDeviceView(t *testing.T) {
	const hardware = "4 cores"

	tabs := []struct {
		tab  string
		live []string
	}{
		{tabDeviceSystem, []string{"2s ahead of the hub", "Load 1.5"}},
		{tabDeviceInterfaces, []string{"eth0", "3 of 3 interfaces"}},
		{tabDeviceRouting, []string{"transit-a", titleSummary, "OSPF"}},
		{tabDeviceLogs, []string{"Following", "health report sent to the hub"}},
	}
	for _, tab := range tabs {
		requireAll(t, getDevicePage(t, deviceTarget(edgeLon01, tab.tab)), tab.live...)
	}

	for _, tc := range []struct {
		name  string
		part  DeviceViewPart
		words string
	}{
		{name: "left out", words: wordNotAvailable},
		{name: "failing", part: failingDeviceView{err: failingPart(failingDeviceViewWords)}, words: failingDeviceViewWords},
		{name: "refusing", part: failingDeviceView{err: refusingDeviceView()}, words: refusedDeviceViewWords},
	} {
		t.Run(tc.name, func(t *testing.T) {
			parts := partsOf(newDeviceTestSource())
			parts.DeviceViewPart = tc.part

			for _, tab := range tabs {
				answer := getFleet(t, newFleetHandler(parts), deviceTarget(edgeLon01, tab.tab))
				require.Equal(t, http.StatusOK, answer.Code, "%s", tab.tab)

				body := answer.Body.String()
				assert.Contains(t, body, tc.words, "%s", tab.tab)
				for _, live := range tab.live {
					assert.NotContains(t, body, live, "%s", tab.tab)
				}
				if tab.tab == tabDeviceSystem {
					requireAll(t, body, "ZE1000-0001", testRelayProfile, hardware)
				}
			}

			section := getFleet(t, http.HandlerFunc(newFleetHandler(parts).serveFragment),
				FragmentLink(fragmentDeviceHardware, testAddress(t, deviceTarget(edgeLon01, tabDeviceSystem)), ""))
			require.Equal(t, http.StatusOK, section.Code)
			assert.Contains(t, section.Body.String(), hardware)
			assert.NotContains(t, section.Body.String(), tc.words, "the hardware is not of the device view part")

			if tc.part != nil {
				assert.Contains(t, consoleAnswerOver(t, parts, "show version"), tc.words)
			}
		})
	}
}

// The problems the inventory-health parts of these tests answer.
const (
	failingInventoryWords = "The inventory cannot be read."
	refusedInventoryWords = "Your authorization profile does not allow reading the inventory."
)

// answeringInventory is an inventory-health part that answers reports, or err
// when it is set.
type answeringInventory struct {
	reports map[string]InventoryHealth
	err     error
}

func (part answeringInventory) InventoryHealth(context.Context) (map[string]InventoryHealth, error) {
	return part.reports, part.err
}

func (part answeringInventory) InventoryHealthOf(_ context.Context, name string) (InventoryHealth, error) {
	return part.reports[name], part.err
}

// withoutInventory holds the three ways a set has no answer of the
// inventory-health part, and what a page draws for each.
var withoutInventory = []struct {
	name  string
	part  InventoryHealthPart
	class string
	words string
}{
	{name: "left out", class: "fleet-not-available-inventory-health", words: "Not available on this hub yet."},
	{
		name: "failing", part: answeringInventory{err: failingPart(failingInventoryWords)},
		class: "fleet-failed-inventory-health", words: failingInventoryWords + " The store is closed. Fix: ze show doctor",
	},
	{
		name: "refusing", part: answeringInventory{err: refusingPart(refusedInventoryWords)},
		class: "fleet-failed-inventory-health", words: refusedInventoryWords + " The hub denied the command. Fix: ask an administrator",
	},
}

// The labels of the values an inventory fills in the side panel and in the Quick
// info card, and in the Identity section of the System tab.
var (
	inventoryCardLabels    = []string{"Model", "Serial number", "Software version", "Management address"}
	inventorySectionLabels = []string{"Model", "Serial number", "Software version", "Build", "Kernel"}
)

// inventoryClaims are the sentences a page may say of a device only when the part
// answered.
var inventoryClaims = []string{
	"reported no hardware.", "has sent no health report yet.", "has not reported its inventory yet.",
}

// inventoryLink is the link the Management section of edge-lon-01 has with its
// address.
const inventoryLink = `href="https://192.0.2.1:443/"`

// inventoryVersionCell answers the markup of the Version cell of the device named
// name in the devices table over parts.
func inventoryVersionCell(t *testing.T, parts *Parts, name string) string {
	t.Helper()

	for _, row := range sampledRowMarkup.FindAllString(bodyOver(t, parts, devicesTestPath), -1) {
		if strings.Contains(row, `name="row" value="`+name+`"`) {
			cells := sampledCellMarkup.FindAllString(row, -1)
			require.Greater(t, len(cells), sampledUptimeCell)

			// The Config cell stands between the version and the uptime.
			return cells[sampledUptimeCell-2]
		}
	}
	require.Fail(t, "the devices table has no row", name)

	return ""
}

// inventoryPanel answers the markup of one section of the side panel of the
// device named name.
func inventoryPanel(t *testing.T, parts *Parts, name, title string) string {
	t.Helper()

	body := bodyOver(t, parts, devicesTestPath+"?id="+name)
	_, after, found := strings.Cut(body, `<section class="fleet-panel-card" aria-label="`+title+`">`)
	require.True(t, found, "the side panel has a section %s", title)
	section, _, _ := strings.Cut(after, "</section>")

	return section
}

// inventorySection answers one section of the System tab of the device named
// name, asked for alone.
func inventorySection(t *testing.T, parts *Parts, fragment, name string) string {
	t.Helper()

	return bodyOver(t, parts, FragmentLink(fragment, testAddress(t, deviceTarget(name, tabDeviceSystem)), ""))
}

// inventoryCard answers one card of the dashboard at page.
func inventoryCard(t *testing.T, parts *Parts, page, card string) string {
	t.Helper()

	return bodyOver(t, parts, FragmentLink(fragmentDashboardCard, testAddress(t, page), card))
}

// TestInventoryHealthMissing opens each place the inventory-health part feeds
// while that part is left out, fails, and refuses the account.
//
// VALIDATES: the Version cell of the devices table, the Identity and Health
// sections of the side panel, the Identity, Hardware, Health and Management
// sections of the System tab, and the Quick info card hold the state of the part.
// The name, the uptime, the clock and the relay profile stay, and the Management
// section has no link. An offline device shows the state with no note of when a
// value was reported. The explanation of Unknown says that the hub cannot tell.
// PREVENTS: a device said to have no hardware, no inventory or no health report
// because nobody could read them.
func TestInventoryHealthMissing(t *testing.T) {
	const reported = "These values were reported before it was last seen"

	whole := partsOf(newDeviceTestSource())
	require.Contains(t, inventoryVersionCell(t, whole, edgeLon01), "1.4.2")
	require.Contains(t, inventoryPanel(t, whole, edgeLon01, titleHealth), "bgp")
	require.Contains(t, inventorySection(t, whole, fragmentDeviceManagement, edgeLon01), inventoryLink)
	require.Contains(t, inventorySection(t, whole, fragmentDeviceIdentity, coreAms01), reported)

	for _, tc := range withoutInventory {
		t.Run(tc.name, func(t *testing.T) {
			parts := partsOf(newDeviceTestSource())
			parts.InventoryHealthPart = tc.part

			t.Run("devices table", func(t *testing.T) {
				for _, name := range []string{edgeLon01, coreAms01, cpe0200} {
					cell := inventoryVersionCell(t, parts, name)
					assert.Contains(t, cell, tc.class, "%s", name)
					assert.Contains(t, cell, tc.words, "%s", name)
				}
			})

			t.Run("side panel", func(t *testing.T) {
				identity := inventoryPanel(t, parts, edgeLon01, titleIdentity)
				for _, label := range inventoryCardLabels {
					assert.Contains(t, sampledText(identity), label+" "+tc.words)
				}
				assert.Equal(t, len(inventoryCardLabels), strings.Count(identity, tc.class), "no other row is of the part")
				assert.Contains(t, sampledText(identity), "Name "+edgeLon01)

				health := inventoryPanel(t, parts, edgeLon01, titleHealth)
				assert.Contains(t, sampledText(health), "Health "+tc.words)
				assert.NotContains(t, health, "bgp")
				assert.NotContains(t, health, "Not reported")
			})

			t.Run("System tab", func(t *testing.T) {
				for _, name := range []string{edgeLon01, cpe0200, coreAms01} {
					body := bodyOver(t, parts, deviceTarget(name, tabDeviceSystem))
					for _, claim := range inventoryClaims {
						assert.NotContains(t, body, claim, "%s", name)
					}
				}

				identity := inventorySection(t, parts, fragmentDeviceIdentity, edgeLon01)
				for _, label := range inventorySectionLabels {
					assert.Contains(t, sampledText(identity), label+" "+tc.words)
				}
				requireAll(t, sampledText(identity), "Name "+edgeLon01, "Uptime 41 days 0 hours", "Offset from the hub 2s ahead of the hub")

				for _, fragment := range []string{fragmentDeviceHardware, fragmentDeviceHealth} {
					section := inventorySection(t, parts, fragment, edgeLon01)
					assert.Contains(t, section, tc.class, "%s", fragment)
					assert.Contains(t, sampledText(section), tc.words, "%s", fragment)
				}

				management := inventorySection(t, parts, fragmentDeviceManagement, edgeLon01)
				assert.Contains(t, sampledText(management), "Management address "+tc.words)
				assert.Contains(t, management, testRelayProfile, "the grant is of another part")
				assert.NotContains(t, management, "https://")
				assert.NotContains(t, management, "own interface")
			})

			t.Run("System tab of an offline device", func(t *testing.T) {
				for _, fragment := range []string{fragmentDeviceIdentity, fragmentDeviceHealth} {
					section := inventorySection(t, parts, fragment, coreAms01)
					assert.Contains(t, section, tc.class, "%s", fragment)
					assert.Contains(t, sampledText(section), tc.words, "%s", fragment)
					assert.NotContains(t, section, reported, "%s: nothing is shown that was reported", fragment)
				}
			})

			t.Run("hardware without the device view part", func(t *testing.T) {
				neither := partsOf(newDeviceTestSource())
				neither.InventoryHealthPart, neither.DeviceViewPart = tc.part, nil
				section := inventorySection(t, neither, fragmentDeviceHardware, edgeLon01)
				assert.Contains(t, section, tc.class)
				assert.NotContains(t, section, inventoryClaims[0])
			})

			dashboard := partsOf(newDashboardSource())
			dashboard.InventoryHealthPart = tc.part

			t.Run("Quick info", func(t *testing.T) {
				for _, name := range []string{edgeLon01, coreAms01, cpe0200, rsAms01} {
					card := inventoryCard(t, dashboard, deviceTarget(name, TabDashboard), cardQuickInfo)
					for _, label := range inventoryCardLabels {
						assert.Contains(t, sampledText(card), label+" "+tc.words, "%s", name)
					}
					wantMissing := len(inventoryCardLabels)
					if name == coreAms01 || name == rsAms01 {
						assert.Contains(t, sampledText(card), "Last reported health "+tc.words, "%s", name)
						wantMissing++
					}
					assert.Equal(t, wantMissing, strings.Count(card, tc.class), "%s: no other row is of the part", name)
				}
			})

			t.Run("explanation of Unknown", func(t *testing.T) {
				for _, page := range []string{pathEstate, pathDashboardGroup} {
					card := inventoryCard(t, dashboard, page, cardDevices)
					assert.Contains(t, card, tc.class, "%s", page)
					assert.Contains(t, sampledText(card), "The hub cannot say whether the device is healthy. "+tc.words, "%s", page)
					assert.NotContains(t, card, "has not reported its health yet", "%s", page)
				}
			})
		})
	}
}

// TestSoftwareCardWithoutInventory draws the Software card of the estate and of a
// group while the inventory-health part answers, is left out, fails, and refuses
// the account.
//
// VALIDATES: without the part, the card keeps its title and holds the whole state
// of the part in place of the donut: no legend, no total, no device counted as
// not reported. Its one link opens the devices table with no filter.
// PREVENTS: a card that says every device reported no version because nobody
// could read them, and a legend link the devices table refuses.
func TestSoftwareCardWithoutInventory(t *testing.T) {
	const (
		legend = "fleet-legend"
		donut  = "fleet-donut"
		term   = "?q="
	)
	pages := map[string]string{pathEstate: devicesTestPath, pathDashboardGroup: "/fleet/group/site=lon/devices/"}

	for page := range pages {
		requireAll(t, inventoryCard(t, partsOf(newDashboardSource()), page, cardSoftware), legend, donut, term+"version%3A1.4.2")
	}

	for _, tc := range withoutInventory {
		t.Run(tc.name, func(t *testing.T) {
			parts := partsOf(newDashboardSource())
			parts.InventoryHealthPart = tc.part

			for page, devices := range pages {
				card := inventoryCard(t, parts, page, cardSoftware)
				assert.Contains(t, card, tc.class, "%s", page)
				assert.Equal(t, titleSoftware+" "+tc.words, sampledText(card), "%s", page)
				assert.Contains(t, card, `href="`+devices+`"`, "%s", page)
				for _, claim := range []string{legend, donut, term, "ot reported"} {
					assert.NotContains(t, card, claim, "%s", page)
				}
			}
		})
	}
}

// TestInventoryHealthNotReported opens the same places while the part answers: a
// report that lacks every text, one that gives them empty, and a device that
// reported nothing.
//
// VALIDATES: a text the report lacks and one it gives empty both read "Not
// reported", and an address like them leaves no link. A device that reported
// nothing is said to have reported nothing, and the explanation of Unknown says
// that it has not reported its health.
// PREVENTS: an empty text of a report drawn as a value known to be absent, and
// the state of a missing part drawn for a part that answered.
func TestInventoryHealthNotReported(t *testing.T) {
	const notReported = "Not reported"

	for name, inventory := range map[string]*Inventory{
		"the report lacks them": {Reported: true},
		"the report gives them empty": {
			Reported: true, Model: Given(""), Serial: Given(""), SoftwareVersion: Given(""),
			Build: Given(""), Kernel: Given(""), ManagementAddr: Given(netip.Addr{}),
		},
	} {
		t.Run(name, func(t *testing.T) {
			part := answeringInventory{reports: map[string]InventoryHealth{edgeLon01: {Inventory: *inventory}}}
			parts, dashboard := partsOf(newDeviceTestSource()), partsOf(newDashboardSource())
			parts.InventoryHealthPart, dashboard.InventoryHealthPart = part, part

			assert.Contains(t, inventoryVersionCell(t, parts, edgeLon01), `title="`+notReported+`"`)

			identity := sampledText(inventorySection(t, parts, fragmentDeviceIdentity, edgeLon01))
			for _, label := range inventorySectionLabels {
				assert.Contains(t, identity, label+" "+notReported)
			}
			panel := sampledText(inventoryPanel(t, parts, edgeLon01, titleIdentity))
			card := sampledText(inventoryCard(t, dashboard, deviceTarget(edgeLon01, TabDashboard), cardQuickInfo))
			for _, label := range inventoryCardLabels {
				assert.Contains(t, panel, label+" "+notReported)
				assert.Contains(t, card, label+" "+notReported)
			}

			management := inventorySection(t, parts, fragmentDeviceManagement, edgeLon01)
			assert.Contains(t, sampledText(management), "Management address "+notReported)
			assert.NotContains(t, management, "https://")
		})
	}

	t.Run("a device that reported nothing", func(t *testing.T) {
		source := newDeviceTestSource()
		source.hardware = nil
		parts, dashboard := partsOf(source), partsOf(newDashboardSource())

		assert.Contains(t, inventoryVersionCell(t, parts, cpe0200), `title="`+notReported+`"`)
		assert.Contains(t, sampledText(inventoryPanel(t, parts, cpe0200, titleHealth)), "Health "+notReported)

		body := bodyOver(t, parts, deviceTarget(cpe0200, tabDeviceSystem))
		for _, claim := range inventoryClaims {
			assert.Contains(t, body, cpe0200+" "+claim)
		}
		assert.NotContains(t, body, "inventory-health", "the part answered")

		card := sampledText(inventoryCard(t, dashboard, deviceTarget(cpe0200, TabDashboard), cardQuickInfo))
		for _, label := range inventoryCardLabels {
			assert.Contains(t, card, label+" "+notReported)
		}

		devices := inventoryCard(t, dashboard, pathEstate, cardDevices)
		assert.Contains(t, devices, unknownHealthWords)
		assert.NotContains(t, devices, "The hub cannot say")
	})
}

// unknownHealthWords is the explanation of the Unknown state while the
// inventory-health part answers.
const unknownHealthWords = "The device is connected but has not reported its health yet, or reported a state this hub does not know."

// TestUnknownHealthStateIsExplained opens the Devices card over a device that sent
// a health report with a state this hub does not know.
//
// VALIDATES: the device is Unknown though it reported its health, and the
// explanation of Unknown says that a device may have reported such a state.
// PREVENTS: a device running newer software said to have reported nothing.
func TestUnknownHealthStateIsExplained(t *testing.T) {
	const stateOfNewerSoftware = HealthState(200)

	parts := partsOf(newDashboardSource())
	parts.InventoryHealthPart = answeringInventory{reports: map[string]InventoryHealth{edgeLon01: {
		HealthReported: true, Health: []HealthComponent{{Name: "bgp", State: stateOfNewerSoftware}},
	}}}

	snapshot, err := ReadSnapshot(t.Context(), parts)
	require.NoError(t, err)
	view, err := FindDevice(snapshot.Views, edgeLon01)
	require.NoError(t, err)
	require.True(t, view.Device.HealthReported)
	require.Equal(t, DisplayStateUnknown, view.State)

	for _, page := range []string{pathEstate, pathDashboardGroup} {
		assert.Contains(t, sampledText(inventoryCard(t, parts, page, cardDevices)), unknownHealthWords, "%s", page)
	}
}

// TestMissingDeviceViewLeavesNoHalfAnswer opens the section of the Routing tab,
// the side panel of a peer and of an interface, and the Hardware section of an
// offline device without the device view part.
//
// VALIDATES: the Routing section is the state alone, whichever sub-tab the
// address names. The panel shows the name of the row and the state, with no
// icon. The hardware of an offline device says when it was reported.
// PREVENTS: a heading only the device can give, an icon with the mark of its
// state gone, and hardware last reported days ago that reads as current.
func TestMissingDeviceViewLeavesNoHalfAnswer(t *testing.T) {
	const (
		heading  = "<h2"
		icon     = "fleet-object-icon"
		reported = "These values were reported before it was last seen, 6 days ago"
	)
	routing := deviceTarget(edgeLon01, tabDeviceRouting)
	hardware := FragmentLink(fragmentDeviceHardware, testAddress(t, deviceTarget(coreAms01, tabDeviceSystem)), "")

	panels := map[string]string{
		"transit-a": routing + "?id=transit-a",
		"eth0":      deviceTarget(edgeLon01, tabDeviceInterfaces) + "?id=eth0",
	}

	assert.Contains(t, getDeviceFragment(t, FragmentLink(fragmentDeviceRouting, testAddress(t, routing), "")), heading)
	for row, target := range panels {
		requireAll(t, getDeviceFragment(t, FragmentLink(SidePanelFragment, testAddress(t, target), "")), row, icon)
	}

	parts := partsOf(newDeviceTestSource())
	ask := func(link string) string {
		answer := getFleet(t, http.HandlerFunc(newFleetHandler(parts).serveFragment), link)
		require.Equal(t, http.StatusOK, answer.Code, "%s", link)

		return answer.Body.String()
	}
	for _, tc := range []struct {
		name  string
		part  DeviceViewPart
		words string
	}{
		{name: "left out", words: wordNotAvailable},
		{name: "failing", part: failingDeviceView{err: failingPart(failingDeviceViewWords)}, words: failingDeviceViewWords},
	} {
		t.Run(tc.name, func(t *testing.T) {
			parts.DeviceViewPart = tc.part

			for _, sub := range []string{"", "?sub=" + subPeers, "?sub=" + subSummary, "?sub=ospf"} {
				section := ask(FragmentLink(fragmentDeviceRouting, testAddress(t, routing+sub), ""))
				assert.Contains(t, section, tc.words, "%q", sub)
				assert.NotContains(t, section, heading, "%q", sub)
			}

			requireAll(t, ask(hardware), "4 cores", reported)
		})
	}

	parts.DeviceViewPart = nil
	for row, target := range panels {
		panel := ask(FragmentLink(SidePanelFragment, testAddress(t, target), ""))
		requireAll(t, panel, row, wordNotAvailable)
		assert.NotContains(t, panel, icon, "%s", row)
	}
}

// TestRoutingKeepsItsSectionsWhenOneQuestionFails opens the Routing tab while
// the device view part fails for the BGP summary alone.
//
// VALIDATES: the peers and every sub-tab stay, and the summary shows the error.
// PREVENTS: one failed question taking the tab with it, or its sub-tab gone.
func TestRoutingKeepsItsSectionsWhenOneQuestionFails(t *testing.T) {
	source := newDeviceTestSource()
	parts := partsOf(source)
	parts.DeviceViewPart = failingFamilies{DeviceViewPart: source}
	target := deviceTarget(edgeLon01, tabDeviceRouting)

	peers := getFleet(t, newFleetHandler(parts), target)
	require.Equal(t, http.StatusOK, peers.Code)
	requireAll(t, peers.Body.String(), titlePeers, titleSummary, "OSPF", "transit-a")
	assert.NotContains(t, peers.Body.String(), failingDeviceViewWords)

	summary := getFleet(t, newFleetHandler(parts), target+"?sub="+subSummary)
	require.Equal(t, http.StatusOK, summary.Code)
	requireAll(t, summary.Body.String(), titlePeers, titleSummary, "OSPF", failingDeviceViewWords)
}

// TestDivergedDeviceWithoutDivergence opens the Config tab, its side panel and
// the dashboard of a diverged device while the divergence part is left out, and
// while it fails.
//
// VALIDATES: each says that the device diverged, holds the state of the part and
// keeps the rest of itself. Neither resolution can be chosen. For a device that
// did not diverge, the section and the side panel both say so, and neither shows
// the state of the part.
// PREVENTS: a divergence hidden because its two sides cannot be read, a count of
// 0 changes, and an edit discarded that nobody could see.
func TestDivergedDeviceWithoutDivergence(t *testing.T) {
	const (
		configTab = "/fleet/device/" + rsAms01 + "/config/"
		dashboard = "/fleet/device/" + rsAms01 + "/dashboard/"
		banner    = rsAms01 + " was edited locally while out of the fleet"
	)
	require.Contains(t, getFleet(t, manageHandler(), configTab).Body.String(), "3 changes")
	require.Contains(t, getFleet(t, dashboardHandler(newDashboardSource()), dashboard).Body.String(), "3 changes")

	for _, tc := range []struct {
		name  string
		part  DivergencePart
		class string
		words string
	}{
		{name: "left out", class: "fleet-not-available-divergence", words: wordNotAvailable},
		{name: "failing", part: failingDivergence{}, class: "fleet-failed-divergence", words: failingDivergenceWords},
	} {
		t.Run(tc.name, func(t *testing.T) {
			manage := manageHandler()
			manage.source.DivergencePart = tc.part

			for target, wanted := range map[string]string{
				configTab:                             manageSummaryNew,
				configTab + "?sub=" + divergenceSub:   manageSummaryNew,
				configTab + "?sub=divergence&id=both": "Divergence of " + rsAms01,
			} {
				answer := getFleet(t, manage, target)
				require.Equal(t, http.StatusOK, answer.Code, "%s", target)

				body := answer.Body.String()
				requireAll(t, body, banner, tc.class, tc.words, wanted, "The difference cannot be read")
				assert.NotContains(t, body, "Edited: ", "%s", target)
				assert.NotContains(t, body, "Review the difference", "%s", target)
			}

			cards := dashboardHandler(newDashboardSource())
			cards.source.DivergencePart = tc.part
			answer := getFleet(t, cards, dashboard)
			require.Equal(t, http.StatusOK, answer.Code)
			requireAll(t, answer.Body.String(), titleDivergedCallout, tc.class, tc.words, "Hub version")
			assert.NotContains(t, answer.Body.String(), "made on the device")

			const inSync = "/fleet/device/" + edgeLon01 + "/config/?sub=divergence&id=both"
			request := manageRequest(t, inSync)
			request.Source.DivergencePart = tc.part
			_, err := divergenceFragment(t.Context(), request, "")
			require.ErrorIs(t, err, ErrObjectUnknown)
			_, err = configPanel(t.Context(), request)
			require.ErrorIs(t, err, ErrObjectUnknown)

			answer = getFleet(t, manage, inSync)
			require.Equal(t, http.StatusOK, answer.Code)
			assert.Contains(t, answer.Body.String(), edgeLon01+" has not diverged.")
			assert.NotContains(t, answer.Body.String(), "Divergence of ")
			assert.NotContains(t, answer.Body.String(), tc.class)
		})
	}
}

// TestConfigTabWithoutDeviceConfig opens the Config tab while the device-config
// part is left out, and while it fails.
//
// VALIDATES: the configuration section says why it shows no text, and the
// history stays.
// PREVENTS: an empty configuration in place of one nobody could read.
func TestConfigTabWithoutDeviceConfig(t *testing.T) {
	const (
		target = "/fleet/device/" + rsAms01 + "/config/"
		code   = `aria-label="The configuration the hub holds, read-only"`
	)
	require.Contains(t, getFleet(t, manageHandler(), target).Body.String(), code)

	for _, tc := range []struct {
		name  string
		part  DeviceConfigPart
		words string
	}{
		{name: "left out", words: wordNotAvailable},
		{name: "failing", part: failingDeviceConfig{}, words: failingDeviceConfigWords},
	} {
		t.Run(tc.name, func(t *testing.T) {
			handler := manageHandler()
			handler.source.DeviceConfigPart = tc.part

			answer := getFleet(t, handler, target)
			require.Equal(t, http.StatusOK, answer.Code)
			requireAll(t, answer.Body.String(), tc.words, manageSummaryNew)
			assert.NotContains(t, answer.Body.String(), code)
		})
	}
}

// TestLabelEditDialogWithoutPart opens the devices table with and without the
// label edit part.
//
// VALIDATES: the controls of Add label and Remove label, and no other, carry the
// words and the class the confirm dialog shows in place of its detail.
// PREVENTS: a dialog that offers to stage a label edit this hub cannot stage.
func TestLabelEditDialogWithoutPart(t *testing.T) {
	const attribute = "data-confirm-missing"

	parts := partsOf(newTestSource())
	assert.NotContains(t, getFleet(t, newFleetHandler(parts), devicesTestPath).Body.String(), attribute)

	parts.LabelEditPart = nil
	answer := getFleet(t, newFleetHandler(parts), devicesTestPath)
	require.Equal(t, http.StatusOK, answer.Code)

	body := answer.Body.String()
	assert.Equal(t, 2, strings.Count(body, attribute+`="`+wordNotAvailable+`"`))
	assert.Equal(t, 2, strings.Count(body, attribute+`-class="fleet-not-available-label-edit"`))
	for _, control := range strings.Split(body, "<button")[1:] {
		tag, _, _ := strings.Cut(control, ">")
		labels := strings.Contains(tag, `value="label-add"`) || strings.Contains(tag, `value="label-remove"`)
		assert.Equal(t, labels, strings.Contains(tag, attribute), "%s", tag)
	}
}
