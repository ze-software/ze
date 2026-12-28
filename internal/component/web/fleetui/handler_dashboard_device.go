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

// dashPeersNotEstablished answers the state filter of the peers that are
// neither established nor administratively down: one negated term over both
// words. The grammar carries both words, so a refusal is a bug of this package.
func dashPeersNotEstablished() string {
	filter, carried := setFilterTerm("", fieldState, true, []string{dashPeerEstablished, dashStateAdminDown})
	if !carried {
		panic("BUG: fleetui: the filter grammar cannot carry the negated peer states")
	}

	return filter
}

// dashboardNoSample is the line of a card over the last sample of a device
// that has reported none.
const dashboardNoSample = "This device has not reported a sample yet."

// dashboardQuickInfoCard is the Quick info card of a device.
func dashboardQuickInfoCard(_ context.Context, _ *PageRequest, scope *dashboardScope, frame CardView) (templ.Component, error) {
	return QuickInfo(quickInfoView(scope, frame)), nil
}

// quickInfoView answers the Quick info card: the device's identity, state,
// software, configuration and reachability, each identifier with a copy
// control. An identity value the device has not reported is left empty, which
// the card draws as a dash. uptimeShown says what the uptime draws.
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
		seen = "never"
	}

	address := ""
	if facts.Inventory.ManagementAddr.IsValid() {
		address = facts.Inventory.ManagementAddr.String()
	}

	frame.TitleHref = scope.tab(tabDeviceSystem, "").String()

	return QuickInfoView{Card: frame, Items: []ValueView{
		{Label: devicesWordName, Text: Own(facts.Name), Mono: true, Copy: true},
		{Label: devicesWordState, Status: DisplayStatus(device.State)},
		{Label: devicesWordLabels, Text: Own(""), Tags: labels},
		{Label: devicesWordModel, Text: Own(facts.Inventory.Model)},
		{Label: devicesWordSerial, Text: Own(facts.Inventory.Serial), Mono: true, Copy: true},
		{Label: devicesWordSoftware, Text: Own(deviceVersion(device)), Mono: true},
		{Label: devicesWordUptime, Text: device.uptimeShown(durationWords)},
		{Label: wordConfigTitle, Status: ConfigStatus(facts.Config.State)},
		{Label: "Configuration version", Text: Own(facts.Config.HubVersion), Mono: true, Copy: true},
		{Label: devicesWordLastSeen, Text: Own(seen)},
		{Label: devicesWordAddress, Text: Own(address), Mono: true, Copy: true},
	}}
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
	config := &scope.device.Device.Config

	fetched := "never"
	if config.Fetched {
		fetched = RelativeTime(request.Snapshot.Now.Sub(config.LastFetch))
	}

	frame.TitleHref = scope.tab(dashTabConfig, "").String()

	return DashboardConfigView{Card: frame, Rows: []ValueView{
		{Label: devicesWordState, Status: ConfigStatus(config.State)},
		{Label: "Hub version", Text: Own(config.HubVersion), Mono: true},
		{Label: "Device version", Text: Own(config.DeviceVersion), Mono: true},
		{Label: "Template", Text: Own(config.Template)},
		{Label: "Last fetch", Text: Own(fetched)},
		{Label: "Fetch result", Text: Own(config.LastFetchResult)},
	}}
}

// divergenceCallout answers the banner of a device whose configuration was
// edited on the device.
func divergenceCallout(request *PageRequest, scope *dashboardScope, divergence *Divergence) *CalloutView {
	text := textbuf.New().
		Str("The device holds ").Str(changesText(divergence.Changes)).
		Str(" made on the device ").Str(RelativeTime(request.Snapshot.Now.Sub(divergence.EditedAt))).
		Str(", so its configuration is not the hub's.").Slice()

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

// dashboardPeersCard is the Peers card: the device's BGP peers by state in
// its last sample.
func dashboardPeersCard(_ context.Context, _ *PageRequest, scope *dashboardScope, frame CardView) (templ.Component, error) {
	latest := &scope.device.Device.Latest
	frame.TitleHref = scope.tab(dashTabRouting, "").String()
	if !latest.Reported {
		return dashboardNote(DashboardNoteView{Card: frame, Text: dashboardNoSample}), nil
	}

	routing := func(filter string) string {
		return scope.tab(dashTabRouting, filter).String()
	}

	total := latest.PeersEstablished + latest.PeersDown + latest.PeersAdminDown

	return DonutCard(DonutCardView{Card: frame, Donuts: []DonutView{{Icon: iconDevice, Total: OwnNumber(total), Segments: []DonutSegmentView{
		{Word: "Established", Href: routing(setFixedFilterTerm("", fieldState, dashPeerEstablished)), Count: OwnNumber(latest.PeersEstablished), Tone: ToneSuccess},
		// A peer that is not established is in whatever state the device
		// names, so the link asks for none of the other two segments' words.
		{Word: "Not established", Href: routing(dashPeersNotEstablished()), Count: OwnNumber(latest.PeersDown), Tone: ToneError},
		{Word: "Administratively down", Href: routing(setFixedFilterTerm("", fieldState, dashStateAdminDown)), Count: OwnNumber(latest.PeersAdminDown), Tone: ToneMuted},
	}}}}), nil
}

// dashboardInterfacesCard is the Interfaces card: the device's interfaces by
// state in its last sample.
func dashboardInterfacesCard(_ context.Context, _ *PageRequest, scope *dashboardScope, frame CardView) (templ.Component, error) {
	latest := &scope.device.Device.Latest
	frame.TitleHref = scope.tab(dashTabInterfaces, "").String()
	if !latest.Reported {
		return dashboardNote(DashboardNoteView{Card: frame, Text: dashboardNoSample}), nil
	}

	interfaces := func(state string) string {
		return scope.tab(dashTabInterfaces, setFixedFilterTerm("", fieldState, state)).String()
	}

	total := latest.InterfacesUp + latest.InterfacesDown + latest.InterfacesAdminDown

	return DonutCard(DonutCardView{Card: frame, Donuts: []DonutView{{Icon: iconDevice, Total: OwnNumber(total), Segments: []DonutSegmentView{
		{Word: "Up", Href: interfaces(dashInterfaceUp), Count: OwnNumber(latest.InterfacesUp), Tone: ToneSuccess},
		{Word: enumWordDown, Href: interfaces(dashStateDown), Count: OwnNumber(latest.InterfacesDown), Tone: ToneError},
		{Word: "Administratively down", Href: interfaces(dashStateAdminDown), Count: OwnNumber(latest.InterfacesAdminDown), Tone: ToneMuted},
	}}}}), nil
}

// dashboardMemoryCard is the Memory card: the use of the device's memory in
// its last sample, with used and total.
func dashboardMemoryCard(_ context.Context, _ *PageRequest, scope *dashboardScope, frame CardView) (templ.Component, error) {
	latest := &scope.device.Device.Latest

	return usageCard(scope, frame, latest.Reported, latest.MemoryPercent,
		bytesFigureView("Used", latest.MemoryUsedBytes), bytesFigureView("Total", latest.MemoryTotalBytes)), nil
}

// dashboardStorageCard is the Storage card: the use of the device's storage
// in its last sample, with used and total.
func dashboardStorageCard(_ context.Context, _ *PageRequest, scope *dashboardScope, frame CardView) (templ.Component, error) {
	latest := &scope.device.Device.Latest

	return usageCard(scope, frame, latest.Reported, latest.StoragePercent,
		bytesFigureView("Used", latest.StorageUsedBytes), bytesFigureView("Total", latest.StorageTotalBytes)), nil
}

// usageCard answers a card of one usage bar over the figures of its foot, or
// the line of a device that has reported no sample. The bar and each figure say
// on their own that the sample does not carry them: a total can arrive without
// the used figure.
func usageCard(scope *dashboardScope, frame CardView, reported bool, percent Fact[float64], foot ...FigureView) templ.Component {
	frame.TitleHref = scope.tab(tabDeviceSystem, "").String()
	if !reported {
		return dashboardNote(DashboardNoteView{Card: frame, Text: dashboardNoSample})
	}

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
