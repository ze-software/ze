// Design: docs/architecture/fleet-interface.md -- the cards of the device dashboard
// Related: handler_dashboard.go -- the card registry, the scope and the offline state
// Related: handler_dashboard_cards.go -- the cards the device dashboard shares with the estate's
// Related: page_dashboard.templ -- the markup of the cards no shared component draws
//
// Every card here but Quick info and the charts is live: it shows what the
// device reports now, so the dashboard of an offline device leaves it out.

package fleetui

import (
	"context"
	"math"
	"time"

	"github.com/a-h/templ"

	"github.com/ze-software/ze/internal/core/textbuf"
)

// The filter values of the peers and interfaces tables a donut segment of
// the device dashboard opens.
const (
	dashPeerEstablished = "established"
	dashStateDown       = "down"
	dashStateAdminDown  = "admin-down"
	dashInterfaceUp     = "up"
)

// dashStatesFilter answers the filter of the rows in one of states, or in none
// of them when negated is true. The grammar carries every state word this file
// names, so a refusal is a bug of this package.
func dashStatesFilter(negated bool, states ...string) string {
	filter, carried := setFilterTerm("", fieldState, negated, states)
	if !carried {
		panic("BUG: fleetui: the filter grammar cannot carry the states of a dashboard card")
	}

	return filter
}

// dashboardNoSample is the line of a card over the last sample of a device
// that has reported none. It is true only when the latest-sample part answered:
// dashboardSampleNote asks that first.
const dashboardNoSample = "This device has not reported a sample yet."

// dashboardSampleNote answers the card of a device with no last sample to draw,
// and true: the state of the part that gave no answer, or the line of a device
// that has reported none. It answers false for a device with a sample.
func dashboardSampleNote(latest *LatestSample, frame CardView) (templ.Component, bool) {
	// Every figure of a sample no part answered holds the state of the part.
	if missing := latest.StartedAt.unanswered(); missing != nil {
		return dashboardNote(DashboardNoteView{Card: frame, Missing: missing}), true
	}
	if !latest.Reported {
		return dashboardNote(DashboardNoteView{Card: frame, Text: dashboardNoSample}), true
	}

	return nil, false
}

// dashboardQuickInfoCard is the Quick info card of a device.
func dashboardQuickInfoCard(_ context.Context, _ *PageRequest, scope *dashboardScope, frame CardView) (templ.Component, error) {
	return QuickInfo(quickInfoView(scope, frame)), nil
}

const devicesWordLastReportedHealth = "Last reported health"

// quickInfoView answers the Quick info card: the device's identity, state,
// software, configuration and reachability, each identifier with a copy
// control. An identity value the device has not reported says so, and one nobody
// could read holds the state of the inventory-health part. uptimeShown says what
// the uptime draws.
func quickInfoView(scope *dashboardScope, frame CardView) QuickInfoView {
	device := scope.device
	facts := &device.Device

	labels := make([]TagView, 0, len(facts.Labels))
	for _, label := range facts.Labels {
		labels = append(labels, TagView{Key: label.Key, Value: Own(label.Value)})
	}

	var seen string
	switch {
	case facts.Connection.Connected:
		seen = "now"
	case device.SeenKnown:
		seen = RelativeTime(device.SeenAgo)
	default:
		seen = device.recorded("", wordNever)
	}

	inventory := &facts.Inventory
	frame.TitleHref = scope.tab(tabDeviceSystem, "").String()

	items := make([]ValueView, 0, 12)
	items = append(items,
		ValueView{Label: devicesWordName, Text: Own(facts.Name), Mono: true, Copy: true},
		ValueView{Label: devicesWordState, Status: DisplayStatus(device.State)},
	)
	if device.State == DisplayStateOffline || device.State == DisplayStateDiverged {
		if missing := deviceFromInventory.missingIn(scope.snapshot, scope.views); missing != nil {
			items = append(items, ValueView{Label: devicesWordLastReportedHealth, Text: *missing})
		} else if last := DeviceLastHealth(facts); last == HealthStateDegraded || last == HealthStateDown {
			items = append(items, ValueView{Label: devicesWordLastReportedHealth, Status: HealthStatus(last)})
		}
	}
	items = append(items,
		ValueView{Label: devicesWordLabels, Text: Own(""), Tags: labels},
		ValueView{Label: devicesWordModel, Text: inventory.Model.Shown(ownText)},
		ValueView{Label: devicesWordSerial, Text: inventory.Serial.Shown(ownText), Mono: true, Copy: true},
		ValueView{Label: devicesWordSoftware, Text: inventory.SoftwareVersion.Shown(ownText), Mono: true},
		ValueView{Label: devicesWordUptime, Text: device.uptimeShown(durationWords)},
		ValueView{Label: wordConfigTitle, Status: device.configStatus()},
		ValueView{Label: "Configuration version", Text: Own(facts.Config.HubVersion), Mono: true, Copy: true},
		ValueView{Label: devicesWordLastSeen, Text: Own(seen)},
		ValueView{Label: devicesWordAddress, Text: inventory.ManagementAddr.Shown(devicesAddress), Mono: true, Copy: true},
	)

	return QuickInfoView{Card: frame, Items: items}
}

// durationWords writes how long something has lasted in its largest whole
// unit: "41 days", "3 hours", "12 minutes", "less than a minute".
func durationWords(length time.Duration) string {
	switch {
	case length >= 24*time.Hour:
		return unitWords(int64(length/(24*time.Hour)), "day")
	case length >= time.Hour:
		return unitWords(int64(length/time.Hour), "hour")
	case length >= time.Minute:
		return unitWords(int64(length/time.Minute), "minute")
	default:
		return "less than a minute"
	}
}

// unitWords writes a count of one unit, plural beyond one.
func unitWords(count int64, unit string) string {
	text := textbuf.New().Int(count).Byte(' ').Str(unit)
	if count != 1 {
		text.Byte('s')
	}

	return text.Slice()
}

// dashboardDeviceConfigCard is the Configuration card of a device. A device
// that diverged carries the divergence callout, which asks the hub how many
// changes were made on the device. Only that second line of the callout is the
// divergence part's, so while the part is missing or fails the line holds its
// state, and the rest of the card stays.
func dashboardDeviceConfigCard(ctx context.Context, request *PageRequest, scope *dashboardScope, frame CardView) (templ.Component, error) {
	view := deviceConfigView(request, scope, frame)

	facts := &scope.device.Device
	if facts.Config.State != ConfigStateDiverged {
		return dashboardConfig(view), nil
	}

	held := partFact(ctx, request.Source.DivergencePart, partDivergence,
		func(part DivergencePart, ctx context.Context) (Divergence, error) {
			return part.Divergence(ctx, facts.Name)
		})
	if missing := held.missing(); missing != nil {
		view.Divergence = &CalloutView{Title: titleDivergedCallout, Missing: missing}
		return dashboardConfig(view), nil
	}

	divergence, _ := held.Value()
	view.Divergence = divergenceCallout(request, scope, &divergence)

	return dashboardConfig(view), nil
}

// titleDivergedCallout is the first line of the callout of a device whose
// configuration diverged.
const titleDivergedCallout = "Configuration diverged"

// deviceConfigView answers the Configuration card without its callout.
func deviceConfigView(request *PageRequest, scope *dashboardScope, frame CardView) DashboardConfigView {
	device := scope.device
	config := &device.Device.Config

	fetched := ""
	if config.Fetched {
		fetched = RelativeTime(request.Snapshot.Now.Sub(config.LastFetch))
	}

	frame.TitleHref = scope.tab(dashTabConfig, "").String()

	return DashboardConfigView{Card: frame, Rows: []ValueView{
		{Label: devicesWordState, Status: device.configStatus()},
		{Label: "Hub version", Text: Own(config.HubVersion), Mono: true},
		{Label: "Device version", Text: Own(device.recorded(config.DeviceVersion, "")), Mono: true},
		{Label: "Template", Text: config.Template.Shown(ownText)},
		{Label: "Last fetch", Text: Own(device.recorded(fetched, wordNever))},
		{Label: "Fetch result", Text: Own(device.recorded(config.LastFetchResult, ""))},
	}}
}

// divergenceCallout answers the banner of a device whose configuration was
// edited on the device. An unanswered edit count never renders as zero.
func divergenceCallout(request *PageRequest, scope *dashboardScope, divergence *Divergence) *CalloutView {
	text := "The number of changes is not known."
	if count, given := divergence.Changes.Value(); given {
		buf := textbuf.New().
			Str("The device holds ").Str(changesText(count)).
			Str(" made on the device")
		if !divergence.EditedAt.IsZero() {
			buf.Byte(' ').Str(RelativeTime(request.Snapshot.Now.Sub(divergence.EditedAt)))
		}
		buf.Str(", so its configuration is not the hub's.")
		text = buf.Slice()
	} else if divergence.DiffUnavailable != "" {
		text += " " + divergence.DiffUnavailable
	}

	return &CalloutView{
		Title: titleDivergedCallout,
		Text:  text,
		Link:  &LinkView{Label: "Compare the two", Href: scope.tab(dashTabConfig, "").String()},
	}
}

// changesText answers "1 change" or "3 changes".
func changesText(count int) string {
	return unitWords(int64(count), "change")
}

// sampleCounts is the counts one donut draws from a last sample: what is up,
// what is down, and what is administratively down.
type sampleCounts struct {
	up        Fact[int]
	down      Fact[int]
	adminDown Fact[int]
}

// reported reports whether the sample carries any of the counts.
func (counts *sampleCounts) reported() bool {
	_, up := counts.up.Value()
	_, down := counts.down.Value()
	_, adminDown := counts.adminDown.Value()

	return up || down || adminDown
}

// adminDownMixed reports whether the down count includes what is
// administratively down, because the sample does not count that apart.
func (counts *sampleCounts) adminDownMixed() bool {
	_, down := counts.down.Value()
	_, adminDown := counts.adminDown.Value()

	return down && !adminDown
}

// total answers how many the three counts are together. It is not reported while
// the up or the down count is missing. A missing administratively-down count
// leaves it known, because the down count then includes those.
func (counts *sampleCounts) total() ShownNumber {
	up, given := counts.up.Value()
	if !given {
		return countShown(counts.up)
	}
	down, given := counts.down.Value()
	if !given {
		return countShown(counts.down)
	}
	adminDown, _ := counts.adminDown.Value()

	return OwnNumber(up + down + adminDown)
}

// countShown answers one count of a donut, or the state of the missing one.
func countShown(count Fact[int]) ShownNumber {
	return Number(count, func(number int) int { return number })
}

func markDeviceSampleAge(request *PageRequest, latest *LatestSample, frame *CardView) {
	age, marked := SampleAge(latest, request.Snapshot.Now, requestSampleInterval(request))
	if !marked {
		return
	}
	frame.Figure = "Reported " + sampleAgeText(age)
	frame.FigureTone = ToneMuted
}

// dashboardPeersCard is the Peers card: the device's BGP peers by state in
// its last sample. A sample with no peer count says so: the device may run no
// BGP, and the card never says that it has no peer.
func dashboardPeersCard(_ context.Context, request *PageRequest, scope *dashboardScope, frame CardView) (templ.Component, error) {
	latest := &scope.device.Device.Latest
	frame.TitleHref = scope.tab(dashTabRouting, "").String()
	if note, without := dashboardSampleNote(latest, frame); without {
		return note, nil
	}

	counts := sampleCounts{up: latest.PeersEstablished, down: latest.PeersDown, adminDown: latest.PeersAdminDown}
	if !counts.reported() {
		return dashboardNote(DashboardNoteView{Card: frame, Text: wordNotReported}), nil
	}
	markDeviceSampleAge(request, latest, &frame)

	routing := func(filter string) string {
		return scope.tab(dashTabRouting, filter).String()
	}

	// A peer that is not established is in whatever state the device names, so
	// the link asks for none of the words of the segments counted apart.
	apart, info := []string{dashPeerEstablished, dashStateAdminDown}, ""
	if counts.adminDownMixed() {
		apart = []string{dashPeerEstablished}
		info = "Includes the peers that are administratively down, which this device does not report apart."
	}

	return DonutCard(DonutCardView{Card: frame, Donuts: []DonutView{{Icon: iconDevice, Total: counts.total(), Segments: []DonutSegmentView{
		{Word: "Established", Href: routing(setFixedFilterTerm("", fieldState, dashPeerEstablished)), Count: countShown(counts.up), Tone: ToneSuccess},
		{Word: "Not established", Href: routing(dashStatesFilter(true, apart...)), Info: info, Count: countShown(counts.down), Tone: ToneError},
		{Word: "Administratively down", Href: routing(setFixedFilterTerm("", fieldState, dashStateAdminDown)), Count: countShown(counts.adminDown), Tone: ToneMuted},
	}}}}), nil
}

// dashboardInterfacesCard is the Interfaces card: the device's interfaces by
// state in its last sample.
func dashboardInterfacesCard(_ context.Context, request *PageRequest, scope *dashboardScope, frame CardView) (templ.Component, error) {
	latest := &scope.device.Device.Latest
	frame.TitleHref = scope.tab(dashTabInterfaces, "").String()
	if note, without := dashboardSampleNote(latest, frame); without {
		return note, nil
	}

	counts := sampleCounts{up: latest.InterfacesUp, down: latest.InterfacesDown, adminDown: latest.InterfacesAdminDown}
	if !counts.reported() {
		return dashboardNote(DashboardNoteView{Card: frame, Text: wordNotReported}), nil
	}
	markDeviceSampleAge(request, latest, &frame)

	// A sample counts physical interfaces only, and the tab lists every one.
	interfaces := func(states ...string) string {
		filter := setFixedFilterTerm(dashStatesFilter(false, states...), filterFlagKey, flagPhysical)
		return scope.tab(dashTabInterfaces, filter).String()
	}

	down, info := []string{dashStateDown}, ""
	if counts.adminDownMixed() {
		down = []string{dashStateDown, dashStateAdminDown}
		info = "Includes the interfaces that are administratively down, which this device does not report apart."
	}

	return DonutCard(DonutCardView{Card: frame, Donuts: []DonutView{{Icon: iconDevice, Total: counts.total(), Segments: []DonutSegmentView{
		{Word: "Up", Href: interfaces(dashInterfaceUp), Count: countShown(counts.up), Tone: ToneSuccess},
		{Word: enumWordDown, Href: interfaces(down...), Info: info, Count: countShown(counts.down), Tone: ToneError},
		{Word: "Administratively down", Href: interfaces(dashStateAdminDown), Count: countShown(counts.adminDown), Tone: ToneMuted},
	}}}}), nil
}

// dashboardMemoryCard is the Memory card: the use of the device's memory in
// its last sample, with used and total.
func dashboardMemoryCard(_ context.Context, request *PageRequest, scope *dashboardScope, frame CardView) (templ.Component, error) {
	latest := &scope.device.Device.Latest

	return usageCard(request, scope, frame, latest, latest.MemoryPercent,
		bytesFigureView("Used", latest.MemoryUsedBytes), bytesFigureView("Total", latest.MemoryTotalBytes)), nil
}

// dashboardStorageCard is the Storage card: the use of the device's storage
// in its last sample, with used and total.
func dashboardStorageCard(_ context.Context, request *PageRequest, scope *dashboardScope, frame CardView) (templ.Component, error) {
	latest := &scope.device.Device.Latest

	return usageCard(request, scope, frame, latest, latest.StoragePercent,
		bytesFigureView("Used", latest.StorageUsedBytes), bytesFigureView("Total", latest.StorageTotalBytes)), nil
}

// usageCard answers a card of one usage bar over the figures of its foot, or
// the card of a device with no sample to draw (dashboardSampleNote). The bar and
// each figure say on their own that the sample does not carry them: a total can
// arrive without the used figure.
func usageCard(request *PageRequest, scope *dashboardScope, frame CardView, latest *LatestSample, percent Fact[float64], foot ...FigureView) templ.Component {
	frame.TitleHref = scope.tab(tabDeviceSystem, "").String()
	if note, without := dashboardSampleNote(latest, frame); without {
		return note
	}
	markDeviceSampleAge(request, latest, &frame)

	share := Number(percent, func(value float64) int { return int(math.Round(value)) })

	return UsageGroup(UsageGroupView{Card: frame, Columns: []UsageColumnView{{
		Bar:  UsageBarView{Name: "Used", Percent: share, Tall: true},
		Foot: foot,
	}}})
}

// bytesFigureView answers the figure of a size in bytes, or the state of the
// missing one.
func bytesFigureView(caption string, size Fact[uint64]) FigureView {
	octets, given := size.Value()
	if !given {
		return FigureView{Caption: caption, Value: *size.missing()}
	}
	value, unit := bytesFigure(octets)

	return FigureView{Caption: caption, Value: Own(value), Unit: unit}
}
