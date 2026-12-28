// Design: docs/architecture/fleet-interface.md -- what an operator reads while a part behind one device is missing or fails
// Related: unavailable_test.go -- the same for the parts of the estate, and the test that runs the console and the stream
// Related: absent_walk_test.go -- the registry walk, which judges every place of a page
// Related: device_test.go -- the source of the device tabs

package fleetui

import (
	"context"
	"net/http"
	"net/http/httptest"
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
