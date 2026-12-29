package estate

import (
	"context"
	"html"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/component/web/fleetui"
	"github.com/ze-software/ze/pkg/fleet"
)

// The keys of the report rows and of the sample rows the tests change.
const (
	keyReported   = "reported"
	keyComponents = "components"
	keyStatus     = "status"
	keyDevice     = "device"
	keyDeclared   = "declared"
	keyHasReport  = "has-report"
	keyReceivedAt = "received-at"
	keyFigures    = "figures"
	keyData       = "data"

	filterReports = " | limit name "
	filterSamples = " | limit device "
)

// The figures of a sample the tests change, as the command names them.
const (
	figureCPU           = "cpu-used"
	figureMemoryUsed    = "memory-used"
	figureMemoryTotal   = "memory-total"
	figureTrafficIn     = "traffic-in"
	figureTrafficOut    = "traffic-out"
	figurePeersUp       = "bgp-peers-established"
	figurePeers         = "bgp-peers-configured"
	figureInterfacesUp  = "interfaces-up"
	figureInterfacesAll = "interfaces-configured"
	figureUptime        = "uptime"
)

// notReportedMark is how a cell draws a value nobody reported.
const notReportedMark = `title="Not reported"`

// silentReport is the row of a device that sent no report, of either command.
func silentReport(name string) row {
	return row{
		keyName: name, keyConnected: false, keyReported: false, keyStatus: "not-reported",
		keyReceivedAt: "", keyComponents: []row{}, keyRemoved: false,
	}
}

// inventoryReport is the inventory row of a connected device.
func inventoryReport(name string) row {
	return row{
		keyName: name, keyConnected: true, keyReported: true, keyStatus: keyReported, keyRemoved: false,
		keyReceivedAt: textFetch, "collected-at": textSince, "software-version": "1.4.2",
		"model": "box-9", "serial": "S-77",
		"cpu":     row{"available": true, "logical-cpus": 8, "model": "a processor"},
		"nic":     row{"available": true, "count": 2, "drivers": []string{"virtio_net", "e1000e"}},
		"memory":  row{"available": true, "total-bytes": 4 << 30, "ecc": row{"correctable-errors": 3, "uncorrectable-errors": 0}},
		"storage": row{"available": true, "device-count": 1, "total-bytes": 1 << 40},
		"dmi":     row{"available": true, "model": "box-9", "serial": "S-77"},
	}
}

// component is one component of a health row.
func component(name, status, reason string) row {
	return row{keyName: name, keyStatus: status, "reason": reason, "checked-at": textSince}
}

// healthReport is the health row of a connected device with components.
func healthReport(name string, components ...row) row {
	return row{
		keyName: name, keyConnected: true, keyReported: true, keyStatus: "degraded",
		keyReceivedAt: textFetch, "checked-at": textSince,
		keyComponents: append([]row{}, components...), keyRemoved: false,
	}
}

// fullFigures holds every figure a device can send. Two of them are a measured
// 0.
func fullFigures() row {
	return row{
		figureCPU: 12.5, figureMemoryUsed: 1 << 30, figureMemoryTotal: 4 << 30,
		"storage-used": 0, "storage-total": 1 << 40, "load-1m": 0.5, figureUptime: 3600,
		figureInterfacesUp: 2, figureInterfacesAll: 4, figureTrafficIn: 4000000, figureTrafficOut: 0,
		figurePeersUp: 2, figurePeers: 3, "routes-held": 10, "subscriber-sessions": 5,
	}
}

// latestRow is the row of a connected device whose last sample carries figures.
// The clock of the device is five days ahead of the hub's.
func latestRow(name string, figures row) row {
	return row{
		keyDevice: name, keyDeclared: true, keyConnected: true, keyHasReport: true, keyStatus: "ok",
		keyReceivedAt: textFetch, "age-seconds": 3, "device-time": "2026-12-25T08:00:05Z", keyFigures: figures,
	}
}

// noSample is the row of a device that sent no sample.
func noSample(name string) row {
	return row{keyDevice: name, keyDeclared: true, keyConnected: true, keyHasReport: false, keyStatus: "no-reports"}
}

// selected is the answer of a command that a filter follows.
func selected(rows ...row) row {
	return row{keyData: append([]row{}, rows...), "pipe": []string{"limit"}}
}

// give makes hub answer command with rows, and the same command about one device
// with the row of that device, which names it under key.
func (hub *scriptedHub) give(t *testing.T, command, filter, key string, rows ...row) {
	t.Helper()
	hub.answers[command] = hubAnswer{response: jsonAnswer(t, append([]row{}, rows...))}
	for _, held := range rows {
		name, named := held[key].(string)
		require.True(t, named)
		hub.answers[command+filter+name] = hubAnswer{response: jsonAnswer(t, selected(held))}
	}
}

// TestInventoryHealthPartMapsReports reads a device that reported both, one that
// disconnected since, one that sent a health report alone, one that sent nothing
// and one the configuration no longer declares.
//
// VALIDATES: AC-16 and AC-17. Each fact of the two rows stands in its field, a
// disconnected device keeps what it last reported, and a device that reported
// nothing is absent. The question about one device answers the same facts, and
// nothing for a name the hub does not hold.
// PREVENTS: an inventory value the device could not read shown as a blank, and a
// removed device that comes back through its old report.
// MUTATION: joinReports leaving the health out, or either fact reading connected
// in place of reported.
func TestInventoryHealthPartMapsReports(t *testing.T) {
	const deviceHalf, deviceGone = "half-01", "gone-01"
	bare := inventoryReport(deviceCore).with(keyConnected, false).without("model").without("serial")
	for _, kind := range []string{"cpu", "nic", "memory", "storage", "dmi"} {
		bare[kind] = row{"available": false}
	}

	hub := listing(t, connected(deviceEdge), connected(deviceCore), connected(deviceHalf), connected(deviceAbsent))
	hub.give(t, inventoryCommand, filterReports, keyName, inventoryReport(deviceEdge), bare,
		silentReport(deviceHalf), silentReport(deviceAbsent), inventoryReport(deviceGone).with(keyRemoved, true))
	hub.give(t, healthCommand, filterReports, keyName,
		healthReport(deviceEdge, component("bgp", "degraded", "two peers are down"), component("iface", "healthy", ""), component("fib", "down", "no kernel")),
		healthReport(deviceCore).with(keyConnected, false), healthReport(deviceHalf, component("bgp", "healthy", "")),
		silentReport(deviceAbsent), healthReport(deviceGone).with(keyRemoved, true))

	reports, err := allReports(t.Context(), hub)
	require.NoError(t, err)
	assert.Equal(t, map[string]fleetui.InventoryHealth{
		deviceEdge: {
			Inventory: fleetui.Inventory{
				Reported: true, Model: fleetui.Given("box-9"), Serial: fleetui.Given("S-77"),
				SoftwareVersion: fleetui.Given("1.4.2"),
			},
			HealthReported: true,
			Health: []fleetui.HealthComponent{
				{Name: "bgp", State: fleetui.HealthStateDegraded, Detail: "two peers are down"},
				{Name: "iface", State: fleetui.HealthStateHealthy},
				{Name: "fib", State: fleetui.HealthStateDown, Detail: "no kernel"},
			},
			Hardware: []fleetui.HardwareItem{
				{Kind: "processor", Description: "a processor", Detail: "8 logical processors"},
				{Kind: "memory", Description: "4.0 GiB", Detail: "ECC: 3 corrected, 0 uncorrected errors"},
				{Kind: "network interface", Description: "2 physical interfaces", Detail: "drivers: virtio_net, e1000e"},
				{Kind: "storage", Description: "1 drive", Detail: "1.0 TiB in total"},
			},
		},
		deviceCore: {
			Inventory:      fleetui.Inventory{Reported: true, SoftwareVersion: fleetui.Given("1.4.2")},
			HealthReported: true, Health: []fleetui.HealthComponent{}, Hardware: []fleetui.HardwareItem{},
		},
		deviceHalf: {
			HealthReported: true,
			Health:         []fleetui.HealthComponent{{Name: "bgp", State: fleetui.HealthStateHealthy}},
		},
	}, reports)

	for _, name := range []string{deviceEdge, deviceCore, deviceHalf, deviceAbsent, deviceGone} {
		one, err := reportsOf(t.Context(), hub, name)
		require.NoError(t, err, name)
		assert.Equal(t, reports[name], one, name)
	}

	const stranger = "stranger-01"
	for _, command := range []string{inventoryCommand, healthCommand} {
		hub.answers[command+filterReports+stranger] = hubAnswer{response: refusedAnswer("any words at all")}
	}
	unknown, err := reportsOf(t.Context(), hub, stranger)
	require.NoError(t, err)
	assert.Equal(t, fleetui.InventoryHealth{}, unknown)
}

// TestHealthComponentsMaxAgreesWithTheReport compares the bound of the pages
// with the bound of a report, then reads a report at the bound and one over it.
//
// VALIDATES: AC-17. Every report the hub accepts is shown whole.
// PREVENTS: a device with many components that hides the reports of every other.
// MUTATION: another HealthComponentsMax in fleetui.
func TestHealthComponentsMaxAgreesWithTheReport(t *testing.T) {
	assert.Equal(t, fleet.HealthComponentsMax, fleetui.HealthComponentsMax)

	components := make([]row, 0, fleetui.HealthComponentsMax+1)
	for index := range fleetui.HealthComponentsMax {
		components = append(components, component("component-"+strconv.Itoa(index), "healthy", ""))
	}
	hub := listing(t)
	hub.give(t, healthCommand, filterReports, keyName, healthReport(deviceEdge, components...))
	health, err := healthReports.all(t.Context(), hub)
	require.NoError(t, err)
	assert.Len(t, health[deviceEdge], fleetui.HealthComponentsMax)

	hub.give(t, healthCommand, filterReports, keyName, healthReport(deviceEdge, append(components, component("more", "healthy", ""))...))
	_, err = healthReports.all(t.Context(), hub)
	assert.Contains(t, requireOperatorError(t, err).Error(), "129 components")
}

// TestLatestSamplePartMapsSamples reads the last sample of devices that measured
// every figure, all but those of a first tick, and none of BGP. Beside them stand
// a device with no sample, one whose release sends none, one no longer declared,
// and one whose figures are no measurement.
//
// VALIDATES: AC-17 and AC-19. The part answers the figures the row holds, a
// measured 0 included, and every other figure is not reported. At is when the hub
// received the sample, whatever the clock of the device says. No count of what is
// administratively down is ever given. The question about one device answers the
// same.
// PREVENTS: a figure nobody measured shown as 0, and an age taken from the clock
// of a device.
// MUTATION: measured answering Given for a figure the row lacks, or At read from
// device-time.
func TestLatestSamplePartMapsSamples(t *testing.T) {
	const (
		deviceFirst, deviceNoBGP, deviceIdle = "first-01", "nobgp-01", "idle-01"
		deviceOld, deviceGone, deviceOdd     = "old-01", "gone-01", "odd-01"
	)
	received := at(t, textFetch)
	full := fleetui.LatestSample{
		Reported: true, At: received, StartedAt: fleetui.Given(received.Add(-time.Hour)),
		CPUPercent: fleetui.Given(12.5), MemoryPercent: fleetui.Given(25.0), StoragePercent: fleetui.Given(0.0),
		Load:            fleetui.Given(0.5),
		MemoryUsedBytes: fleetui.Given(uint64(1 << 30)), MemoryTotalBytes: fleetui.Given(uint64(4 << 30)),
		StorageUsedBytes: fleetui.Given(uint64(0)), StorageTotalBytes: fleetui.Given(uint64(1 << 40)),
		TrafficInBps: fleetui.Given(uint64(4000000)), TrafficOutBps: fleetui.Given(uint64(0)),
		PeersEstablished: fleetui.Given(2), PeersDown: fleetui.Given(1),
		InterfacesUp: fleetui.Given(2), InterfacesDown: fleetui.Given(2),
	}
	first := full
	first.CPUPercent = fleetui.Fact[float64]{}
	first.TrafficInBps, first.TrafficOutBps = fleetui.Fact[uint64]{}, fleetui.Fact[uint64]{}
	noBGP := full
	noBGP.PeersEstablished, noBGP.PeersDown = fleetui.Fact[int]{}, fleetui.Fact[int]{}
	idle := full
	idle.PeersEstablished, idle.PeersDown = fleetui.Given(0), fleetui.Given(0)
	odd := full
	odd.StartedAt = fleetui.Fact[time.Time]{}
	odd.MemoryPercent, odd.MemoryTotalBytes = fleetui.Fact[float64]{}, fleetui.Given(uint64(0))
	odd.TrafficInBps = fleetui.Fact[uint64]{}
	odd.PeersEstablished, odd.PeersDown = fleetui.Given(5), fleetui.Fact[int]{}
	odd.InterfacesUp, odd.InterfacesDown = fleetui.Fact[int]{}, fleetui.Fact[int]{}

	unsupported := noSample(deviceOld).with("unsupported", true).with(keyStatus, "unsupported").with(keyReceivedAt, textFetch)
	hub := listing(t)
	hub.give(t, samplesCommand, filterSamples, keyDevice,
		latestRow(deviceEdge, fullFigures()),
		latestRow(deviceFirst, fullFigures().without(figureCPU).without(figureTrafficIn).without(figureTrafficOut)),
		latestRow(deviceNoBGP, fullFigures().without(figurePeersUp).without(figurePeers)).with(keyConnected, false),
		latestRow(deviceIdle, fullFigures().with(figurePeersUp, 0).with(figurePeers, 0)),
		noSample(deviceAbsent), unsupported, latestRow(deviceGone, fullFigures()).with(keyDeclared, false),
		latestRow(deviceOdd, fullFigures().with(figureUptime, 1e300).with(figureMemoryTotal, 0).with(figureTrafficIn, 1e300).
			with(figurePeersUp, 5).with(figureInterfacesUp, 1e300)),
		latestRow(deviceCore, row{}).without(keyFigures))

	latest, err := samples.all(t.Context(), hub)
	require.NoError(t, err)
	assert.Equal(t, map[string]fleetui.LatestSample{
		deviceEdge: full, deviceFirst: first, deviceNoBGP: noBGP, deviceIdle: idle, deviceOdd: odd,
		deviceCore: {Reported: true, At: received},
	}, latest)

	for _, name := range []string{
		deviceEdge, deviceFirst, deviceNoBGP, deviceIdle, deviceAbsent, deviceOld, deviceGone, deviceOdd, deviceCore,
	} {
		one, err := samples.of(t.Context(), hub, name)
		require.NoError(t, err, name)
		assert.Equal(t, latest[name], one, name)
	}

	// The hub answers no row at all for a device with no history.
	hub.answers[samplesCommand+filterSamples+deviceEdge] = hubAnswer{response: jsonAnswer(t, selected())}
	none, err := samples.of(t.Context(), hub, deviceEdge)
	require.NoError(t, err)
	assert.Equal(t, fleetui.LatestSample{}, none)
}

// TestDeviceFactPartsRefuse asks both parts while the hub refuses, and while it
// answers what this release cannot read.
//
// VALIDATES: AC-17. Each is an operator error and no fact, for every device and
// for one. A failure about a device the hub does declare keeps the hub's words.
// PREVENTS: "has not reported" about a device whose report nobody could read.
// MUTATION: any of these answers read as a device with no report.
func TestDeviceFactPartsRefuse(t *testing.T) {
	refused := hubAnswer{response: refusedAnswer("the registry is closed")}
	raw := func(text string) hubAnswer {
		return hubAnswer{response: plugin.NewResponse(plugin.StatusDone, plugin.RawJSON(text))}
	}
	silent := selected(silentReport(deviceEdge))

	for _, tc := range []struct {
		name string
		// command is the one whose answer is wrong. The others answer a device
		// that reported nothing.
		command string
		all     hubAnswer
		one     hubAnswer
		words   string
	}{
		{"inventory refused", inventoryCommand, refused, refused, "the registry is closed"},
		{"health refused", healthCommand, refused, refused, "the registry is closed"},
		{"samples refused", samplesCommand, refused, refused, "the registry is closed"},
		{"a null list", inventoryCommand, raw("null"), raw(`{"data":null}`), "cannot read the answer"},
		{"no document", healthCommand, raw(`"x"`), raw(`"x"`), "cannot read the answer"},
		{
			"a row with no name", samplesCommand,
			hubAnswer{response: jsonAnswer(t, []row{noSample(deviceEdge).without(keyDevice)})},
			hubAnswer{response: jsonAnswer(t, selected(noSample(deviceEdge).without(keyDevice)))}, "names no device",
		},
		{
			"a report without reported", inventoryCommand,
			hubAnswer{response: jsonAnswer(t, []row{inventoryReport(deviceEdge).without(keyReported)})},
			hubAnswer{response: jsonAnswer(t, selected(inventoryReport(deviceEdge).without(keyReported)))}, `has no "reported"`,
		},
		{
			"a report without removed", healthCommand,
			hubAnswer{response: jsonAnswer(t, []row{healthReport(deviceEdge).without(keyRemoved)})},
			hubAnswer{response: jsonAnswer(t, selected(healthReport(deviceEdge).without(keyRemoved)))}, `has no "removed"`,
		},
		{
			"health without components", healthCommand,
			hubAnswer{response: jsonAnswer(t, []row{healthReport(deviceEdge).without(keyComponents)})},
			hubAnswer{response: jsonAnswer(t, selected(healthReport(deviceEdge).without(keyComponents)))}, `has no "components"`,
		},
		{
			"an unknown status", healthCommand,
			hubAnswer{response: jsonAnswer(t, []row{healthReport(deviceEdge, component("bgp", "sideways", ""))})},
			hubAnswer{response: jsonAnswer(t, selected(healthReport(deviceEdge, component("bgp", "sideways", ""))))}, "sideways",
		},
		{
			"a sample received at no time", samplesCommand,
			hubAnswer{response: jsonAnswer(t, []row{latestRow(deviceEdge, fullFigures()).without(keyReceivedAt)})},
			hubAnswer{response: jsonAnswer(t, selected(latestRow(deviceEdge, fullFigures()).without(keyReceivedAt)))}, keyReceivedAt,
		},
		{
			"a sample without has-report", samplesCommand,
			hubAnswer{response: jsonAnswer(t, []row{latestRow(deviceEdge, fullFigures()).without(keyHasReport)})},
			hubAnswer{response: jsonAnswer(t, selected(latestRow(deviceEdge, fullFigures()).without(keyHasReport)))}, `has no "has-report"`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			hub := listing(t, connected(deviceEdge))
			hub.give(t, inventoryCommand, filterReports, keyName, silentReport(deviceEdge))
			hub.give(t, healthCommand, filterReports, keyName, silentReport(deviceEdge))
			hub.give(t, samplesCommand, filterSamples, keyDevice, noSample(deviceEdge))
			filter := filterReports
			if tc.command == samplesCommand {
				filter = filterSamples
			}
			hub.answers[tc.command] = tc.all
			hub.answers[tc.command+filter+deviceEdge] = tc.one

			ask := func(ctx context.Context) (all, one error) {
				if tc.command == samplesCommand {
					_, all = samples.all(ctx, hub)
					_, one = samples.of(ctx, hub, deviceEdge)
					return all, one
				}
				_, all = allReports(ctx, hub)
				_, one = reportsOf(ctx, hub, deviceEdge)
				return all, one
			}
			all, one := ask(t.Context())
			assert.Contains(t, requireOperatorError(t, all).Error(), tc.words)
			assert.Contains(t, requireOperatorError(t, one).Error(), tc.words)
		})
	}

	line := inventoryCommand + filterReports + deviceEdge
	for name, answer := range map[string]row{
		"two rows for one device": selected(inventoryReport(deviceEdge), inventoryReport(deviceCore)),
		"another device":          selected(inventoryReport(deviceCore)),
		"no data":                 silent.without(keyData),
	} {
		t.Run(name, func(t *testing.T) {
			hub := listing(t, connected(deviceEdge))
			hub.answers[line] = hubAnswer{response: jsonAnswer(t, answer)}
			_, err := inventories.of(t.Context(), hub, deviceEdge)
			assert.Contains(t, requireOperatorError(t, err).Problem(), "cannot read the answer")
		})
	}
}

// TestDeviceFactPartsBoundTheDevices reads as many samples as the interface shows
// devices, then one more.
//
// VALIDATES: the bound itself is answered, and one more is an operator error.
// PREVENTS: a batch cut short with nothing said.
// MUTATION: a bound that stops the loop in place of refusing.
func TestDeviceFactPartsBoundTheDevices(t *testing.T) {
	rows := make([]row, 0, fleetui.DevicesMax+1)
	for index := range fleetui.DevicesMax {
		rows = append(rows, latestRow("device-"+strconv.Itoa(index), row{}))
	}
	hub := listing(t)
	hub.answers[samplesCommand] = hubAnswer{response: jsonAnswer(t, rows)}
	latest, err := samples.all(t.Context(), hub)
	require.NoError(t, err)
	assert.Len(t, latest, fleetui.DevicesMax)

	hub.answers[samplesCommand] = hubAnswer{response: jsonAnswer(t, append(rows, latestRow("one-more", row{})))}
	latest, err = samples.all(t.Context(), hub)
	assert.Contains(t, requireOperatorError(t, err).Problem(), "more than 4096 devices")
	assert.Nil(t, latest)
}

// TestDeviceFactPartsWithoutViewerRefuse asks both parts with a context that
// belongs to no request.
//
// VALIDATES: each question refuses in place of asking the hub under no account.
// MUTATION: a part that answers an empty batch without a viewer.
func TestDeviceFactPartsWithoutViewerRefuse(t *testing.T) {
	_, all := reportsPart{}.InventoryHealth(t.Context())
	_, one := reportsPart{}.InventoryHealthOf(t.Context(), deviceEdge)
	_, allSamples := samplesPart{}.LatestSamples(t.Context())
	_, oneSample := samplesPart{}.LatestSampleOf(t.Context(), deviceEdge)
	for name, err := range map[string]error{
		"reports": all, "one report": one, "samples": allSamples, "one sample": oneSample,
	} {
		require.ErrorIs(t, err, fleetui.ErrUnauthorized, name)
	}
}

// The markup the page tests read.
var (
	tableRow  = regexp.MustCompile(`(?s)<tr[ >].*?</tr>`)
	panelCard = regexp.MustCompile(`(?s)<section class="fleet-panel-card" aria-label="([^"]*)">.*?</section>`)
	anyTag    = regexp.MustCompile(`<[^>]*>`)
)

// textOf answers the text of markup, one space between two words.
func textOf(markup string) string {
	return html.UnescapeString(strings.Join(strings.Fields(anyTag.ReplaceAllString(markup, " ")), " "))
}

// rowOf answers the markup of the row of device in the devices table.
func rowOf(t *testing.T, page, device string) string {
	t.Helper()
	for _, held := range tableRow.FindAllString(page, -1) {
		if strings.Contains(held, `name="row" value="`+device+`"`) {
			return held
		}
	}
	require.Fail(t, "the devices table has no row", device)

	return ""
}

// cardOf answers the text of the card title in the side panel of page.
func cardOf(t *testing.T, page, title string) string {
	t.Helper()
	for _, held := range panelCard.FindAllStringSubmatch(page, -1) {
		if held[1] == title {
			return textOf(held[0])
		}
	}
	require.Fail(t, "the side panel has no card", title)

	return ""
}

// servedHub is the fleet pages over a hub that answers what hub was given, for an
// account whose profile denies every command that starts with one of denied.
func servedHub(t *testing.T, hub *scriptedHub, denied ...string) http.Handler {
	t.Helper()

	return servedFleet(t, func(ctx context.Context, _ plugin.CallerIdentity, line string) (*plugin.Response, error) {
		for _, command := range denied {
			if strings.HasPrefix(line, command) {
				return &plugin.Response{Status: plugin.StatusError, Error: plugindispatch.UnauthorizedError(line)}, plugindispatch.ErrUnauthorized
			}
		}

		return hub.Dispatch(ctx, line)
	})
}

// openPage answers the body of the page at target, which must be served.
func openPage(t *testing.T, handler http.Handler, target string) string {
	t.Helper()
	answer := getPage(t, handler, "operator", target)
	require.Equal(t, http.StatusOK, answer.Code, answer.Body.String())

	return answer.Body.String()
}

// TestReportsShownOnPages opens the devices table and the side panel of a device
// that reported, beside a device that did not.
//
// VALIDATES: AC-16 over the registered part. The table shows the version and the
// state the health gives. The side panel shows the identity, and each component
// with its state word. The other device reads "Not reported".
// PREVENTS: a report the hub holds and no page shows.
// MUTATION: register.go without the inventory-health part.
func TestReportsShownOnPages(t *testing.T) {
	hub := listing(t, connected(deviceEdge), connected(deviceCore))
	hub.give(t, inventoryCommand, filterReports, keyName, inventoryReport(deviceEdge), silentReport(deviceCore))
	hub.give(t, healthCommand, filterReports, keyName,
		healthReport(deviceEdge, component("bgp", "degraded", "two peers are down"), component("iface", "healthy", "")),
		silentReport(deviceCore))
	hub.give(t, samplesCommand, filterSamples, keyDevice, latestRow(deviceEdge, fullFigures()), latestRow(deviceCore, fullFigures()))
	handler := servedHub(t, hub)

	table := openPage(t, handler, devicesPage)
	reported, silent := rowOf(t, table, deviceEdge), rowOf(t, table, deviceCore)
	assert.Contains(t, textOf(reported), "1.4.2")
	assert.Contains(t, textOf(reported), "Degraded")
	assert.NotContains(t, reported, notReportedMark)
	assert.NotContains(t, textOf(silent), "1.4.2")
	assert.Contains(t, textOf(silent), "Unknown")
	assert.Equal(t, 1, strings.Count(silent, notReportedMark), "the Version cell")

	panel := openPage(t, handler, devicesPage+"?id="+deviceEdge)
	identity := cardOf(t, panel, "Identity")
	for _, words := range []string{"Model box-9", "Serial number S-77", "Software version 1.4.2"} {
		assert.Contains(t, identity, words)
	}
	assert.Equal(t, "Health bgp Degraded iface Healthy", cardOf(t, panel, "Health"))

	other := openPage(t, handler, devicesPage+"?id="+deviceCore)
	assert.Equal(t, "Health Health Not reported", cardOf(t, other, "Health"))
	assert.Contains(t, cardOf(t, other, "Identity"), "Software version Not reported")
}

// TestPartialSampleShownOnPages opens the devices table, the dashboard of two
// devices and the estate dashboard, where one device sent its first sample and the
// other runs no BGP.
//
// VALIDATES: AC-19 over the registered part. Each figure a sample lacks reads "Not
// reported", and each it carries is shown. "Peers up" says how many devices it
// covers.
// PREVENTS: a page that turns a missing figure of a real answer into a 0.
// MUTATION: register.go without the latest-sample part, or measured answering
// Given for a figure the row lacks.
func TestPartialSampleShownOnPages(t *testing.T) {
	devices := []row{connected(deviceEdge), connected(deviceCore)}
	reportsFrom := func(hub *scriptedHub, names ...string) {
		inventory, health := []row{}, []row{}
		for _, name := range names {
			inventory = append(inventory, inventoryReport(name))
			health = append(health, healthReport(name))
		}
		hub.give(t, inventoryCommand, filterReports, keyName, inventory...)
		hub.give(t, healthCommand, filterReports, keyName, health...)
	}
	noBGP := latestRow(deviceCore, fullFigures().without(figurePeersUp).without(figurePeers))

	hub := listing(t, devices...)
	reportsFrom(hub, deviceEdge, deviceCore)
	hub.give(t, samplesCommand, filterSamples, keyDevice,
		latestRow(deviceEdge, fullFigures().without(figureCPU).without(figureTrafficIn).without(figureTrafficOut)), noBGP)
	handler := servedHub(t, hub)

	table := openPage(t, handler, devicesPage)
	assert.Equal(t, 1, strings.Count(rowOf(t, table, deviceEdge), notReportedMark), "the CPU cell")
	assert.Contains(t, textOf(rowOf(t, table, deviceEdge)), "25%")
	assert.NotContains(t, rowOf(t, table, deviceCore), notReportedMark)

	card := func(device, item string) string {
		return textOf(openPage(t, handler, "/fleet/fragment/dashboard-card/device/"+device+"/dashboard/?item="+item))
	}
	assert.Contains(t, card(deviceEdge, "peers"), "Established 2")
	assert.Contains(t, card(deviceEdge, "interfaces"), "Up 2 Down 2")
	assert.Equal(t, "Peers Not reported", card(deviceCore, "peers"))

	assert.Contains(t, textOf(openPage(t, handler, fleetPrefix)), "Peers up 2 of 3 Covers 1 of 2 devices.")

	alone := listing(t, connected(deviceCore))
	reportsFrom(alone, deviceCore)
	alone.give(t, samplesCommand, filterSamples, keyDevice, noBGP)
	assert.Contains(t, textOf(openPage(t, servedHub(t, alone), fleetPrefix)), "Peers up Not reported")
}

// TestDeniedFactsShownOnPages opens the devices table as an account whose profile
// allows the device list alone.
//
// VALIDATES: the page lists the devices, and says in the place of each fact that
// the profile does not allow the command that holds it.
// PREVENTS: a refusal shown as an empty estate, or as devices that reported
// nothing.
// MUTATION: a part that answers an empty batch for a refused command.
func TestDeniedFactsShownOnPages(t *testing.T) {
	handler := servedHub(t, listing(t, connected(deviceEdge)), inventoryCommand, healthCommand, samplesCommand)

	held := rowOf(t, openPage(t, handler, devicesPage), deviceEdge)
	assert.NotContains(t, held, notReportedMark)
	for part, command := range map[string]string{"inventory-health": inventoryCommand, "latest-sample": samplesCommand} {
		assert.Contains(t, held, "fleet-failed-"+part)
		assert.Contains(t, held, "does not allow the command "+command)
	}
}

// TestOneDeniedReportShownOnPages opens the devices table and the side panel as an
// account whose profile denies one of the two report commands and allows the
// other.
//
// VALIDATES: one part answers both reports, so a denied command is the answer of
// the part: the version and the health each say which command is denied. The
// device stays listed, and its last sample is shown.
// PREVENTS: a denied health read as "Not reported", which blames the device.
// MUTATION: allReports going on with an empty batch when one command is refused.
func TestOneDeniedReportShownOnPages(t *testing.T) {
	for _, denied := range []string{inventoryCommand, healthCommand} {
		t.Run(denied, func(t *testing.T) {
			hub := listing(t, connected(deviceEdge))
			hub.give(t, inventoryCommand, filterReports, keyName, inventoryReport(deviceEdge))
			hub.give(t, healthCommand, filterReports, keyName, healthReport(deviceEdge, component("bgp", "healthy", "")))
			hub.give(t, samplesCommand, filterSamples, keyDevice, latestRow(deviceEdge, fullFigures()))
			page := openPage(t, servedHub(t, hub, denied), devicesPage+"?id="+deviceEdge)
			refusal := "does not allow the command " + denied

			held := rowOf(t, page, deviceEdge)
			assert.Contains(t, held, "fleet-failed-inventory-health")
			assert.Contains(t, held, refusal)
			assert.NotContains(t, held, notReportedMark)
			assert.NotContains(t, held, "fleet-failed-latest-sample")
			assert.Contains(t, textOf(held), "25%")

			for _, title := range []string{"Identity", "Health"} {
				card := cardOf(t, page, title)
				assert.Contains(t, card, refusal, title)
				assert.NotContains(t, card, "Not reported", title)
			}
		})
	}
}

// TestReportsOfUnknownDeviceStopsAfterFirstCheck verifies that reportsOf
// returns zero without dispatching show fleet device health or a second
// show fleet devices when inventories.ofChecked proves the device unknown.
//
// VALIDATES: eliminating redundant health and declaredDevices RPC amplification
// on unknown-device InventoryHealthOf calls.
// PREVENTS: calling healthReports.of and declaredDevices a second time for an
// already-confirmed unknown device.
func TestReportsOfUnknownDeviceStopsAfterFirstCheck(t *testing.T) {
	hub := listing(t, connected(deviceEdge))
	hub.answers[inventoryCommand+filterReports+"no-such-device"] = hubAnswer{response: refusedAnswer("unknown device no-such-device")}

	got, err := reportsOf(t.Context(), hub, "no-such-device")
	require.NoError(t, err)
	assert.Zero(t, got.Inventory.Reported)
	assert.False(t, got.HealthReported)
	assert.Equal(t, []string{
		inventoryCommand + reportFilter + "no-such-device",
		devicesCommand,
	}, hub.asked)
}
