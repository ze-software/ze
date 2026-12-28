// Design: docs/architecture/fleet-interface.md -- the System tab of a device
// Related: register_device_pages.go -- registers the page and one fragment per section
// Related: page_device.templ -- deviceTab, deviceSection and deviceFacts, which draw it
// Related: source_views.go -- DeviceSystem, the relayed part of the tab
//
// The System tab says what the device is. Identity, Health, Labels and group
// and Management come from the facts the hub holds, so they still show for
// an offline device, marked with when they were reported. Resources and the
// device's clock are asked of the device through the relay, and the hardware
// of its inventory comes in the same answer (Parts.DeviceSystem), so each of
// the three shows its own state when the device cannot answer. While the device
// view part is missing, fails or refuses the account, the resources and the
// clock say so, and the hardware, which the inventory-health part holds, still
// shows. While the inventory-health part gives no answer, the identity, the
// health, the hardware and the management address say so, and the configuration
// group says so of the assignment part.

package fleetui

import (
	"context"
	"net/netip"
	"slices"
	"strings"
	"time"

	"github.com/a-h/templ"

	"github.com/ze-software/ze/internal/core/textbuf"
)

// The titles of the System tab's sections.
const (
	titleIdentity   = "Identity"
	titleHardware   = "Hardware"
	titleResources  = "Resources"
	titleHealth     = "Health"
	titleLabels     = "Labels and group"
	titleManagement = "Management"
)

// httpsPort is the port of the device's own web interface.
const httpsPort = 443

// systemSection is one section of the System tab: its fragment, its title,
// the interval it is fetched again at, and how its content is built. build
// always answers a component: a section that cannot show its data shows the
// state that says why.
type systemSection struct {
	fragment string
	title    string
	every    string
	wide     bool
	build    func(ctx context.Context, request *PageRequest, view *DeviceView) templ.Component
}

// systemSections are the sections of the System tab, in the order it shows
// them.
var systemSections = []systemSection{
	{fragment: fragmentDeviceIdentity, title: titleIdentity, build: identitySection},
	{fragment: fragmentDeviceHardware, title: titleHardware, build: hardwareSection},
	{fragment: fragmentDeviceResources, title: titleResources, every: everyResources, wide: true, build: resourcesSection},
	{fragment: fragmentDeviceHealth, title: titleHealth, build: healthSection},
	{fragment: fragmentDeviceLabels, title: titleLabels, build: labelsSection},
	{fragment: fragmentDeviceManagement, title: titleManagement, build: managementSection},
}

// systemContent builds the System tab: every section, each with its own
// state.
func systemContent(ctx context.Context, request *PageRequest) (templ.Component, error) {
	view, err := deviceOf(request)
	if err != nil {
		return nil, err
	}

	sections := make([]DeviceSectionView, 0, len(systemSections))
	for _, section := range systemSections {
		sections = append(sections, DeviceSectionView{
			Title: section.title,
			URL:   sectionLink(request, section.fragment),
			Every: section.every,
			Wide:  section.wide,
			Body:  section.build(ctx, request, view),
		})
	}

	return deviceTab(DeviceTabView{Label: "System of " + view.Device.Name, Sections: sections}), nil
}

// systemFragment answers the fragment builder of one section.
func systemFragment(section systemSection) FragmentBuilder {
	return func(ctx context.Context, request *PageRequest, _ string) (templ.Component, error) {
		view, err := deviceOf(request)
		if err != nil {
			return nil, err
		}

		return section.build(ctx, request, view), nil
	}
}

// consolePrimary is the System tab's primary action: the device's console.
func consolePrimary(request *PageRequest) (ActionView, bool) {
	target := deviceTabAddress(request, tabDeviceConsole)

	return ActionView{Label: devicesWordOpenConsole, Icon: glyphTerminal, Href: target.String()}, true
}

// identitySection shows what the device is, from its reported inventory, how
// long its daemon has run, from its last sample, and its clock against the
// hub's, asked through the relay. While the inventory-health part gives no
// answer, each row of the inventory holds its state and the others stay. An
// offline device then has no uptime and no clock either, so the state stands in
// place of the rows, with no note of when they were reported.
func identitySection(ctx context.Context, request *PageRequest, view *DeviceView) templ.Component {
	device := &view.Device
	inventory := &device.Inventory
	missing := inventory.unanswered()
	if missing == nil && !inventory.Reported {
		return sectionEmpty(titleIdentity, device.Name+" has not reported its inventory yet.")
	}
	if missing != nil && !device.Connection.Connected {
		return deviceFacts(DeviceFactsView{Title: titleIdentity, Missing: missing})
	}

	rows := slices.Concat([]ValueView{
		{Label: devicesWordName, Text: Own(device.Name), Mono: true, Copy: true},
		{Label: devicesWordModel, Text: inventory.Model.Shown(ownText)},
		{Label: devicesWordSerial, Text: inventory.Serial.Shown(ownText), Mono: true, Copy: true},
		{Label: devicesWordSoftware, Text: inventory.SoftwareVersion.Shown(ownText), Mono: true},
		{Label: "Build", Text: inventory.Build.Shown(ownText), Mono: true, Copy: true},
		{Label: "Kernel", Text: inventory.Kernel.Shown(ownText), Mono: true},
		{Label: devicesWordUptime, Text: view.uptimeShown(uptimeText)},
	}, clockRows(ctx, request, device.Name))

	return deviceFacts(DeviceFactsView{Title: titleIdentity, Reported: reportedNote(request, view), Rows: rows})
}

// systemAnswer is what the source answered for the system of one device.
type systemAnswer struct {
	device string
	system Fact[DeviceSystem]
}

// deviceSystem answers the system of the device named name, or the state of the
// device view part, which holds the device's reason for not answering. It asks
// the source once per request, so the sections of one page agree. That question
// asks the device once, and the inventory part once about this device, beside
// the batch the snapshot already asked it for.
func (request *PageRequest) deviceSystem(ctx context.Context, name string) Fact[DeviceSystem] {
	if request.system == nil || request.system.device != name {
		// The set and not the part is asked, because the set joins the hardware.
		system := partFact(ctx, request.Source.DeviceViewPart, partDeviceView,
			func(_ DeviceViewPart, ctx context.Context) (DeviceSystem, error) {
				return request.Source.DeviceSystem(ctx, name)
			})
		request.system = &systemAnswer{device: name, system: system}
	}

	return request.system.system
}

// clockRows answers the device's clock and its offset from the hub's. A device
// that cannot answer gives its reason once, in place of the clock. While the
// device view part is missing or fails, both rows hold its state.
func clockRows(ctx context.Context, request *PageRequest, name string) []ValueView {
	const wordClock = "System time"

	answer := request.deviceSystem(ctx, name)
	if err := answer.failed(); err != nil && deviceCannotAnswer(err) {
		return []ValueView{{Label: wordClock, Text: Own(activityRefusalText(err))}}
	}

	clock := factOf(answer, func(system DeviceSystem) time.Time { return system.Time })

	return []ValueView{
		{Label: wordClock, Text: clock.Shown(exactTime), Mono: true},
		{Label: "Offset from the hub", Text: clock.Shown(func(at time.Time) string {
			return offsetText(at.Sub(request.Snapshot.Now))
		})},
	}
}

// systemOffsetNone is the word written for a clock that agrees with the hub's.
const systemOffsetNone = "none"

// offsetText writes how far the device's clock is from the hub's.
func offsetText(offset time.Duration) string {
	offset = offset.Round(time.Millisecond)
	if offset == 0 {
		return systemOffsetNone
	}
	if offset > 0 {
		return offset.String() + " ahead of the hub"
	}

	return (-offset).String() + " behind the hub"
}

// uptimeText writes a long duration in its two largest units, such as
// "41 days 3 hours" or "12 minutes".
func uptimeText(duration time.Duration) string {
	days := int64(duration / (24 * time.Hour))
	hours := int64(duration % (24 * time.Hour) / time.Hour)
	minutes := int64(duration % time.Hour / time.Minute)

	text := textbuf.New()
	switch {
	case days > 0:
		unitCount(text, days, "day").Byte(' ')
		unitCount(text, hours, "hour")
	case hours > 0:
		unitCount(text, hours, "hour").Byte(' ')
		unitCount(text, minutes, "minute")
	default:
		unitCount(text, minutes, "minute")
	}

	return text.String()
}

// unitCount writes a count of one unit, plural but for one.
func unitCount(text *textbuf.Buffer, count int64, unit string) *textbuf.Buffer {
	text.Int(count).Byte(' ').Str(unit)
	if count != 1 {
		text.Byte('s')
	}

	return text
}

// hardwareSection shows the hardware of the device's inventory. It comes with
// what the device answers through the relay, so a device that cannot answer
// shows its reason here. A device view part that is missing, that failed or that
// refuses the account says nothing of the hardware, which the inventory part is
// then asked for alone. Nothing then says that the device answered, so for an
// offline device the section says when the hardware was reported. While the
// inventory part gives no answer either way, the section holds its state: only a
// part that answered can say that a device reported no hardware.
func hardwareSection(ctx context.Context, request *PageRequest, view *DeviceView) templ.Component {
	name := view.Device.Name

	answer := request.deviceSystem(ctx, name)
	if err := answer.failed(); err != nil && deviceCannotAnswer(err) {
		return sectionState(request, titleHardware, err)
	}

	system, given := answer.Value()
	hardware, reported := system.Hardware, ""
	if !given {
		report := joinFactOf(ctx, request.Source.InventoryHealthPart, joinedInventory, name, InventoryHealthPart.InventoryHealthOf)
		hardware, reported = joinedHardware(&report), reportedNote(request, view)
	}
	if missing := hardware.missing(); missing != nil {
		return deviceFacts(DeviceFactsView{Title: titleHardware, Missing: missing})
	}

	items, _ := hardware.Value()
	if len(items) == 0 {
		return sectionEmpty(titleHardware, name+" reported no hardware.")
	}

	shown := items[:min(len(items), HardwareItemsMax)]
	rows := make([]ValueView, 0, len(shown))
	for _, item := range shown {
		text := textbuf.New().Str(item.Description)
		if item.Detail != "" {
			text.Str(", ").Str(item.Detail)
		}
		rows = append(rows, ValueView{Label: item.Kind, Text: Own(text.String())})
	}

	return deviceFacts(DeviceFactsView{Title: titleHardware, Reported: reported, Rows: rows})
}

// resourcesSection shows the device's resource use now as usage bars, asked
// through the relay. A figure the answer does not carry reads "Not reported".
// The section is fetched again every ten seconds.
func resourcesSection(ctx context.Context, request *PageRequest, view *DeviceView) templ.Component {
	answer := request.deviceSystem(ctx, view.Device.Name)
	if without := sectionWithout(request, titleResources, answer); without != nil {
		return without
	}

	system, _ := answer.Value()
	resources := &system.Resources
	cpu := Number(resources.CPUPercent, func(value float64) int {
		share, _ := Percent(value, widthPercentMax)
		return share
	})
	load := resources.Load.Shown(func(value float64) string { return textbuf.New().Float(value, 2).String() })

	return UsageGroup(UsageGroupView{
		Card: CardView{Title: titleResources},
		Columns: []UsageColumnView{
			{
				Title: devicesWordCPU, Subtitle: "Load " + strings.ToLower(load.Words()),
				Bar:  UsageBarView{Name: devicesWordCPU, Percent: cpu, Tall: true},
				Foot: []FigureView{{Caption: "LOAD", Value: load}},
			},
			usageColumn("Memory", resources.MemoryUsedBytes, resources.MemoryTotalBytes),
			usageColumn("Storage", resources.StorageUsedBytes, resources.StorageTotalBytes),
		},
	})
}

// usageColumn answers the column of one resource measured in bytes. The used
// and the total size are each shown when the device reported them. The share and
// the size available take both, so they are not reported while either is missing.
func usageColumn(title string, used, total Fact[uint64]) UsageColumnView {
	subtitle := wordNotReported
	var share ShownNumber
	var available Shown

	usedBytes, usedGiven := used.Value()
	totalBytes, totalGiven := total.Value()
	if usedGiven && totalGiven {
		subtitle = bytesText(usedBytes) + " of " + bytesText(totalBytes)
		share = usagePercent(Percent(float64(usedBytes), float64(totalBytes)))
		available = Own(bytesText(totalBytes - min(usedBytes, totalBytes)))
	}

	return UsageColumnView{
		Title:    title,
		Subtitle: subtitle,
		Bar:      UsageBarView{Name: title, Percent: share, Tall: true},
		Foot: []FigureView{
			{Caption: "USED", Value: used.Shown(bytesText)},
			{Caption: "AVAILABLE", Value: available},
			{Caption: "TOTAL", Value: total.Shown(bytesText)},
		},
	}
}

// healthSection shows the device's health report: one row per component
// with its state word and detail, or the state of the inventory-health part when
// that gave no answer.
func healthSection(_ context.Context, request *PageRequest, view *DeviceView) templ.Component {
	device := &view.Device
	if missing := device.Inventory.unanswered(); missing != nil {
		return deviceFacts(DeviceFactsView{Title: titleHealth, Missing: missing})
	}
	if !device.HealthReported {
		return sectionEmpty(titleHealth, device.Name+" has sent no health report yet.")
	}

	rows := make([]RowView, 0, len(device.Health))
	for _, component := range device.Health {
		rows = append(rows, RowView{
			ID:   component.Name,
			Name: component.Name,
			Cells: []CellView{
				MonoCell(Own(component.Name)), StatusCell(HealthStatus(component.State)), TextCell(Own(component.Detail)),
			},
		})
	}

	table := &TableView{
		Name: "Health of " + device.Name,
		Headers: []ColumnHeaderView{
			{Label: "Component", Kind: ColumnKindText},
			{Label: columnWordState, Kind: ColumnKindState},
			{Label: wordDetail, Kind: ColumnKindText},
		},
		Rows: rows,
	}

	return deviceFacts(DeviceFactsView{Title: titleHealth, Reported: reportedNote(request, view), Table: table})
}

// labelsSection shows the device's labels as tags and its configuration
// group, or the state of the assignment part when that gave no answer.
func labelsSection(_ context.Context, _ *PageRequest, view *DeviceView) templ.Component {
	device := &view.Device

	tags := make([]TagView, 0, len(device.Labels))
	for _, label := range device.Labels {
		tags = append(tags, TagView{Key: label.Key, Value: Own(label.Value)})
	}

	return deviceFacts(DeviceFactsView{Title: titleLabels, Rows: []ValueView{
		{Label: devicesWordLabels, Text: Own(""), Tags: tags},
		{Label: "Configuration group", Text: device.Group.Shown(ownText), Mono: true},
	}})
}

// managementSection shows how the hub reaches the device: its management
// address with a link to its own interface, its connection, and the profile
// it grants to relayed commands. There is no link without the address.
func managementSection(_ context.Context, request *PageRequest, view *DeviceView) templ.Component {
	device := &view.Device
	connection := &device.Connection

	var external *LinkView
	if managed, _ := device.Inventory.ManagementAddr.Value(); managed.IsValid() {
		external = &LinkView{
			Label: "Open the device's own interface",
			Href:  "https://" + netip.AddrPortFrom(managed, httpsPort).String() + "/",
		}
	}

	source := ""
	if connection.SourceAddr.IsValid() {
		source = connection.SourceAddr.String()
	}

	return deviceFacts(DeviceFactsView{
		Title: titleManagement,
		Rows: []ValueView{
			{Label: devicesWordAddress, Text: device.Inventory.ManagementAddr.Shown(devicesAddress), Mono: true, Copy: true},
			{Label: "Connected since", Text: Own(connectedText(request, view))},
			{Label: "Connection from", Text: Own(source), Mono: true, Copy: true},
			relayProfileRow(connection),
		},
		External: external,
	})
}

// relayProfileRow answers the row of the profile a device grants to relayed
// commands, for the Management section and for the side panel of a devices table.
// A profile is an identifier, and every other text of the row is words.
func relayProfileRow(connection *Connection) ValueView {
	// The profile is empty for a missing grant, and for one that names none.
	profile, _ := connection.RelayProfile.Value()

	return ValueView{
		Label: "Relay profile granted",
		Text:  connection.relayProfileShown("None: the device refuses relayed commands"),
		Mono:  profile != "",
	}
}

// connectedText writes since when the device is connected, or when it was
// last seen.
func connectedText(request *PageRequest, view *DeviceView) string {
	now, connection := request.Snapshot.Now, &view.Device.Connection
	if connection.Connected {
		return RelativeTime(now.Sub(connection.Since)) + " (" + exactTime(connection.Since) + ")"
	}
	if connection.LastSeen.IsZero() {
		return view.recorded("", "Never connected")
	}

	return "Offline, last seen " + RelativeTime(now.Sub(connection.LastSeen)) + " (" + exactTime(connection.LastSeen) + ")"
}
