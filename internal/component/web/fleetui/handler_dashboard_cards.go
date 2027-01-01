// Design: docs/architecture/fleet-interface.md -- the cards of the estate and group dashboards
// Related: handler_dashboard.go -- the card registry and the scope every card counts
// Related: summary.go -- the counts, rankings and lines these cards show
// Related: page_dashboard.templ -- the markup of the cards no shared component draws
//
// Every count a card shows is a link to the rows it counts. A count is taken
// with the functions of summary.go on the value a filter field reads, and
// its link carries that field's term, so the count and the rows behind the
// link cannot differ.

package fleetui

import (
	"context"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/a-h/templ"

	"github.com/ze-software/ze/internal/core/textbuf"
)

// The bounds of the cards.
const (
	// dashboardAlarmsMax is how many open alarms the Alarms card lists.
	dashboardAlarmsMax = 8
	// dashboardChangesMax is how many audit entries Recent changes lists.
	dashboardChangesMax = 8
	// dashboardRolloutsMax is how many rollouts the Rollouts card lists.
	dashboardRolloutsMax = 5
	// dashboardBusiestMax is how many devices Busiest devices ranks.
	dashboardBusiestMax = 5
)

// dashboardSiteKey is the label key whose values are the sites the Estate
// and Group cards count. The interface has no setting naming another one.
const dashboardSiteKey = "site"

// dashboardMetricDefault is what Busiest devices ranks by when the address
// names nothing.
const dashboardMetricDefault = MetricCPU

// dashboardRankMetrics are the choices of the Busiest devices card, in the
// order its links show them.
var dashboardRankMetrics = []Metric{MetricCPU, MetricMemory, MetricTrafficIn, MetricTrafficOut}

// The words a card shows for a segment that is not a state.
const (
	wordVersionOlder      = "Older"
	wordVersionUnreported = wordNotReported
)

// dashboardDevicesCard is the Devices card: a donut of the scope's devices by
// display state.
func dashboardDevicesCard(_ context.Context, _ *PageRequest, scope *dashboardScope, frame CardView) (templ.Component, error) {
	return DonutCard(devicesCardView(scope, frame)), nil
}

// devicesCardView answers the Devices card. Every state is a segment, a
// state with no device included, so the legend keeps its shape. While nobody can
// read the health reports, a connected device is Unknown for that reason, so the
// explanation of Unknown holds the state of their part.
func devicesCardView(scope *dashboardScope, frame CardView) DonutCardView {
	counts := CountByState(scope.views)
	unread := deviceFromInventory.missingIn(scope.snapshot, scope.views)

	var segDegraded, segDown int
	segments := make([]DonutSegmentView, 0, len(counts))
	for _, count := range counts {
		if count.State == DisplayStateDegraded {
			segDegraded = count.Count
		}
		if count.State == DisplayStateDown {
			segDown = count.Count
		}
		segment := DonutSegmentView{
			Word:  count.State.String(),
			Href:  scope.devicesWith(fieldState, false, count.State.Key()),
			Info:  displayStateInfo(count.State),
			Count: OwnNumber(count.Count),
			Tone:  DisplayStatus(count.State).Tone,
		}
		if unread != nil && count.State == DisplayStateUnknown {
			segment.Info = "The hub cannot say whether the device is healthy. " + unread.Words()
			segment.InfoMissing = unread
		}
		segments = append(segments, segment)
	}

	notes := devicesHealthNotes(scope, unread, segDegraded, segDown)
	frame.TitleHref = scope.tab(dashTabDevices, "").String()

	return DonutCardView{Card: frame, Donuts: []DonutView{{
		Icon: iconDevice, Total: OwnNumber(DonutTotal(segments)), Segments: segments, Notes: notes,
	}}}
}

// devicesHealthNotes answers the last-reported degraded and down lines below
// the Devices legend when an offline or diverged device shifts either count
// away from its display-state segment, or holding the inventory-health part
// state while that part gave no answer.
func devicesHealthNotes(scope *dashboardScope, unread *Shown, segDegraded, segDown int) []DonutNoteView {
	if unread != nil {
		missing := ShownNumber{state: *unread}
		return []DonutNoteView{
			{Word: "Last reported degraded", Count: missing},
			{Word: "Last reported down", Count: missing},
		}
	}

	var notes []DonutNoteView
	if last := LastHealthCount(scope.views, HealthStateDegraded); last != segDegraded {
		notes = append(notes, DonutNoteView{
			Word:  "Last reported degraded",
			Href:  scope.devicesWith(fieldHealth, false, HealthStateDegraded.Key()),
			Count: OwnNumber(last),
		})
	}
	if last := LastHealthCount(scope.views, HealthStateDown); last != segDown {
		notes = append(notes, DonutNoteView{
			Word:  "Last reported down",
			Href:  scope.devicesWith(fieldHealth, false, HealthStateDown.Key()),
			Count: OwnNumber(last),
		})
	}

	return notes
}

// displayStateInfo answers what the information mark of a display state
// says, or nothing for a state its word explains. What it says of Unknown is true
// only when the inventory-health part answered: devicesCardView asks that.
func displayStateInfo(state DisplayState) string {
	switch state {
	case DisplayStateDiverged:
		return "The device runs a configuration edited on the device, which differs from the hub's."
	case DisplayStateUnknown:
		return "The device is connected but has not reported its health yet, or reported a state this hub does not know."
	case DisplayStateOffline:
		return "The device is not connected to the hub."
	case DisplayStateHealthy, DisplayStateDegraded, DisplayStateDown, DisplayStateUnspecified:
		return ""
	}

	return ""
}

// dashboardConfigCard is the Configuration card: a donut of the scope's
// devices by configuration state.
func dashboardConfigCard(_ context.Context, _ *PageRequest, scope *dashboardScope, frame CardView) (templ.Component, error) {
	return DonutCard(configCardView(scope, frame)), nil
}

// configCardView answers the Configuration card.
func configCardView(scope *dashboardScope, frame CardView) DonutCardView {
	counts := CountByConfig(scope.views)

	segments := make([]DonutSegmentView, 0, len(counts))
	for _, count := range counts {
		segments = append(segments, DonutSegmentView{
			Word:  count.State.String(),
			Href:  scope.devicesWith(fieldConfig, false, count.State.Key()),
			Info:  configStateInfo(count.State),
			Count: OwnNumber(count.Count),
			Tone:  ConfigStatus(count.State).Tone,
		})
	}

	frame.TitleHref = scope.tab(dashTabDevices, "").String()

	return DonutCardView{Card: frame, Donuts: []DonutView{{Icon: iconAdmin, Total: OwnNumber(DonutTotal(segments)), Segments: segments}}}
}

// configStateInfo answers what the information mark of a configuration
// state says, or nothing for a state its word explains.
func configStateInfo(state ConfigState) string {
	switch state {
	case ConfigStatePending:
		return "The hub holds a configuration the device has not applied yet."
	case ConfigStateRejected:
		return "The device refused the configuration the hub sent."
	case ConfigStateDiverged:
		return "The device's configuration was edited on the device."
	case ConfigStateNeverFetched:
		return "The hub has never fetched the device's configuration."
	case ConfigStateInSync, ConfigStateUnspecified:
		return ""
	}

	return ""
}

// dashboardSoftwareCard is the Software card: a donut of the scope's devices
// by software version. While the inventory-health part gives no answer, the card
// holds its state in place of the donut, so it counts no device as not reported
// and links to no version, a filter the devices table would refuse.
func dashboardSoftwareCard(_ context.Context, _ *PageRequest, scope *dashboardScope, frame CardView) (templ.Component, error) {
	if missing := deviceFromInventory.missingIn(scope.snapshot, scope.views); missing != nil {
		frame.TitleHref = scope.tab(dashTabDevices, "").String()

		return dashboardNote(DashboardNoteView{Card: frame, Missing: missing}), nil
	}

	return DonutCard(softwareCardView(scope, frame)), nil
}

// softwareCardView answers the Software card: the newest versions each on
// their own, then the older ones together, then the devices that reported
// none. A version segment has a chart color, as a version is not a state. The
// inventory-health part MUST have answered, which dashboardSoftwareCard asks.
func softwareCardView(scope *dashboardScope, frame CardView) DonutCardView {
	counts := CountByVersion(scope.views)

	segments := make([]DonutSegmentView, 0, len(counts))
	for index, count := range counts {
		segment := DonutSegmentView{Count: OwnNumber(count.Count), Href: softwareHref(scope, count)}
		switch count.Bucket {
		case VersionBucketNamed:
			segment.Word = count.Versions[0]
			segment.Color = index + 1
		case VersionBucketOlder:
			segment.Word = wordVersionOlder
			segment.Color = VersionsNamedMax + 1
		case VersionBucketUnreported:
			segment.Word = wordVersionUnreported
			segment.Tone = ToneMuted
		case VersionBucketUnspecified:
			panic("BUG: fleetui: CountByVersion answered a segment that is no bucket")
		}
		segments = append(segments, segment)
	}

	frame.TitleHref = scope.tab(dashTabDevices, "").String()

	return DonutCardView{Card: frame, Donuts: []DonutView{{Icon: iconDevice, Total: OwnNumber(DonutTotal(segments)), Segments: segments}}}
}

// softwareHref answers the devices one segment of the Software card counts:
// the devices of its versions, or for the devices that reported none, the
// devices of no reported version.
func softwareHref(scope *dashboardScope, count VersionCount) string {
	if count.Bucket != VersionBucketUnreported {
		return scope.devicesWith(fieldVersion, false, count.Versions...)
	}

	reported := Versions(scope.views)
	// No device reported a version, so every device is in the segment, and
	// a negated term with no value is not a filter.
	if len(reported) == 0 {
		return scope.tab(dashTabDevices, "").String()
	}

	return scope.devicesWith(fieldVersion, true, reported...)
}

// dashboardEstateCard is the Estate card: the figures of the estate.
func dashboardEstateCard(_ context.Context, request *PageRequest, scope *dashboardScope, frame CardView) (templ.Component, error) {
	frame.TitleHref = scope.tab(dashTabDevices, "").String()

	return FiguresCard(FiguresCardView{Card: frame, Figures: estateFigures(request, scope)}), nil
}

// estateFigures answers the figures of the Estate card and of the Group
// card: devices, sites, BGP peers up (established) of those configured, and
// open alarms. The caption is short so it holds on one line and the two by
// two grid keeps its baselines. The peers live on each device's routing tab, so
// their figure links nowhere. A figure whose part gave no answer holds the state
// of the part.
func estateFigures(request *PageRequest, scope *dashboardScope) []FigureView {
	figures := figuresIn(scope.snapshot, scope.views, scope.alarms, dashboardSiteKey)
	labels := Address{Kind: ObjectAdmin, Tab: dashTabLabels, View: linkView(request)}

	alarms := FigureView{Caption: wordOpenAlarms, Value: figures.AlarmsOpen.Shown(strconv.Itoa), Href: scope.alarmsHref()}
	if degraded, _ := alarmsDegraded(request); degraded {
		alarms.Info = alarmsIncompleteDetail
	}

	return []FigureView{
		{Caption: titleDevices, Value: Own(strconv.Itoa(figures.Devices)), Href: scope.tab(dashTabDevices, "").String()},
		{Caption: "Sites", Value: Own(strconv.Itoa(figures.Sites)), Href: labels.String()},
		peersUpFigure(&figures, PeerOldReadings(scope.views, request.Snapshot.Now, requestSampleInterval(request))),
		alarms,
	}
}

// peersUpFigure answers the BGP peers that are up, of those configured. Where some
// devices are offline or their last samples do not carry the counts, it says how
// many devices it covers, where one does not count its administratively-down
// peers apart it says that too, and where any reading is old it states the count
// and oldest age. It is not reported when no last sample of a connected device
// carries the counts, and holds the state of the latest-sample part when that
// gave no answer.
func peersUpFigure(figures *EstateFigures, old OldReadings) FigureView {
	view := FigureView{Caption: "Peers up"}
	peers, given := figures.Peers.Value()
	if !given {
		view.Value = *figures.Peers.missing()
		return view
	}

	info := make([]string, 0, 3)
	if peers.Devices < figures.Devices {
		info = append(info, textbuf.New().
			Str("Covers ").Int(int64(peers.Devices)).
			Str(" of ").Int(int64(figures.Devices)).Str(" devices.").Slice())
	}
	if peers.AdminDownMixed {
		info = append(info, "Peers that are administratively down are counted too, and are not reported apart.")
	}
	if old.Count > 0 {
		word := "readings are"
		if old.Count == 1 {
			word = "reading is"
		}
		info = append(info, textbuf.New().
			Int(int64(old.Count)).Byte(' ').Str(word).
			Str(" old, oldest ").Str(sampleAgeText(old.Oldest)).Byte('.').Slice())
	}

	view.Value = Own(strconv.Itoa(peers.Established))
	view.Unit = "of " + strconv.Itoa(peers.Configured)
	view.Info = strings.Join(info, " ")

	return view
}

// dashTabLabels is the administration page listing the label values in use,
// sites among them.
const dashTabLabels = "labels"

// dashboardGroupCard is the Group card: the label values that define the
// node, then its figures.
func dashboardGroupCard(_ context.Context, request *PageRequest, scope *dashboardScope, frame CardView) (templ.Component, error) {
	return dashboardGroup(groupCardView(request, scope, frame)), nil
}

// groupCardView answers the Group card. The tag of a level whose part gave no
// answer holds the state of the part, and "(none)" says that the part answered.
func groupCardView(request *PageRequest, scope *dashboardScope, frame CardView) DashboardGroupView {
	labels := make([]TagView, 0, len(scope.object.Group))
	for _, level := range scope.object.Group {
		tag := TagView{Key: level.Key, Value: Own(level.Value)}
		if level.Missing {
			tag.Value = Own("(none)")
		}
		treeLevel := levelOf(level.Key)
		if missing := treeLevel.part.missingIn(request.Snapshot, request.Snapshot.Views); missing != nil {
			tag.Value = *missing
		}
		labels = append(labels, tag)
	}

	frame.TitleHref = scope.tab(dashTabDevices, "").String()

	return DashboardGroupView{Card: frame, Labels: labels, Figures: estateFigures(request, scope)}
}

// alarmsHref answers the alarms the scope counts: the object's alarms tab.
func (scope *dashboardScope) alarmsHref() string {
	return scope.tab(dashTabAlarms, "").String()
}

// hiddenAlarmsHref answers the object's alarms tab filtered to hidden alarms.
func (scope *dashboardScope) hiddenAlarmsHref() string {
	return scope.tab(dashTabAlarms, filterFlagKey+filterFieldSeparator+activityFlagCause).String()
}

// dashboardAlarmsCard is the Alarms card: the most severe open alarms of
// the scope, with their count beside the title.
func dashboardAlarmsCard(_ context.Context, request *PageRequest, scope *dashboardScope, frame CardView) (templ.Component, error) {
	return dashboardAlarms(alarmsCardView(request, scope, frame)), nil
}

// alarmsCardView answers the Alarms card. While the alarms are missing, the card
// holds their state and its title carries no count.
func alarmsCardView(request *PageRequest, scope *dashboardScope, frame CardView) DashboardAlarmsView {
	now := request.Snapshot.Now
	alarms, given := scope.alarms.Value()
	shown := shownAlarms(alarms)
	hidden := hiddenAlarms(alarms)
	top := TopAlarms(shown, dashboardAlarmsMax)

	rows := make([]AlarmRowView, 0, len(top))
	for index := range top {
		alarm := &top[index]
		summary := alarm.Summary
		if summary == "" {
			summary = alarm.Kind
		}
		device := alarm.Device
		deviceHref := ""
		if device == "" {
			device = alarmsHubDeviceName
		} else {
			deviceHref = deviceAddress(request, alarm.Device).String()
		}
		rows = append(rows, AlarmRowView{
			Device:     device,
			DeviceHref: deviceHref,
			Summary:    summary,
			Since:      RelativeTime(now.Sub(alarm.Since)),
			SinceExact: dashboardClock(alarm.Since),
			Severity:   AlarmStatus(alarm.Severity),
		})
	}

	href := scope.alarmsHref()
	frame.TitleHref = href
	frame.Counted = given
	frame.Count = len(shown)
	frame.Link = &LinkView{Label: wordSeeAll, Href: href}

	alarmsList, hasAlarmsList := request.Snapshot.AlarmsList.Value()
	degraded := hasAlarmsList && alarmsList.Degraded
	degradedNote, degradedReason := "", ""
	empty := GoodNewsView{First: "No open alarms.", Second: "Every device is quiet."}
	if degraded {
		degradedNote = alarmsDegradedNote
		degradedReason = alarmsList.DegradedReason
		empty = GoodNewsView{First: "No open alarm is listed.", Second: alarmsIncompleteDetail}
	}

	return DashboardAlarmsView{
		Card: frame,
		List: AlarmListView{
			Rows:           rows,
			Missing:        scope.alarms.missing(),
			Empty:          empty,
			HiddenCount:    len(hidden),
			HiddenText:     countText(len(hidden)) + " hidden behind their cause",
			HiddenHref:     scope.hiddenAlarmsHref(),
			Degraded:       degraded,
			DegradedNote:   degradedNote,
			DegradedReason: degradedReason,
		},
	}
}

// dashboardAttentionCard is the Needs attention card. The estate counts the
// paused rollouts too; a rollout belongs to no group, so a group counts its
// devices only. A condition whose part gave no answer has a line that names it
// and holds the state of the part, after the lines that are counted.
func dashboardAttentionCard(ctx context.Context, request *PageRequest, scope *dashboardScope, frame CardView) (templ.Component, error) {
	rollouts := Given([]Rollout{})
	if scope.object.Kind == ObjectEstate {
		rollouts = partFact(ctx, request.Source.RolloutPart, partRollout, RolloutPart.Rollouts)
	}

	lines, err := needsAttentionIn(scope.snapshot, scope.views, rollouts)
	if err != nil {
		return nil, err
	}

	return dashboardAttention(attentionCardView(scope, lines, frame)), nil
}

// attentionCardView answers the Needs attention card: each line links to the
// view its filter keeps, the rollouts table for the paused rollouts and the
// devices table of the scope for the others. A line with no filter links to
// the whole table: it has no count, or no filter can hold what it counts. The
// good news of a group says nothing of rollouts, because its card does not ask
// for them.
func attentionCardView(scope *dashboardScope, lines []AttentionLine, frame CardView) DashboardAttentionView {
	views := make([]DashboardLineView, 0, len(lines))
	for index := range lines {
		line := &lines[index]
		href := scope.tab(dashTabDevices, line.Filter).String()
		if line.Kind == AttentionRolloutPaused {
			href = scope.tab(dashTabRollouts, line.Filter).String()
		}
		count, _ := line.Count.Value()
		views = append(views, DashboardLineView{Count: count, Text: line.Kind.String(), Href: href, Missing: line.Count.missing()})
	}

	frame.TitleHref = scope.tab(dashTabDevices, "").String()

	waits := "No device waits for an operator."
	if scope.object.Kind == ObjectEstate {
		waits = "No device and no rollout waits for an operator."
	}

	return DashboardAttentionView{
		Card:  frame,
		Lines: views,
		Empty: GoodNewsView{First: "Nothing needs attention.", Second: waits},
	}
}

// dashboardRolloutsCard is the Rollouts card of the estate. On a hub without the
// rollout part it holds that state.
func dashboardRolloutsCard(ctx context.Context, request *PageRequest, scope *dashboardScope, frame CardView) (templ.Component, error) {
	held, err := partCard(ctx, request.Source.RolloutPart, partRollout, RolloutPart.Rollouts)
	if err != nil {
		return nil, err
	}
	rollouts, _ := held.Value()

	ordered := slices.Clone(rollouts)
	slices.SortStableFunc(ordered, func(a, b Rollout) int {
		if activeA, activeB := rolloutActive(a.State), rolloutActive(b.State); activeA != activeB {
			if activeA {
				return -1
			}
			return 1
		}

		return b.Started.Compare(a.Started)
	})
	ordered = ordered[:min(len(ordered), dashboardRolloutsMax)]

	rows := make([]DashboardRolloutView, 0, len(ordered))
	for index := range ordered {
		rollout := &ordered[index]
		target := scope.tab(dashTabRollouts, "")
		target.View.Row = rollout.Name
		rows = append(rows, DashboardRolloutView{
			Name:     rollout.Name,
			Href:     target.String(),
			Progress: textbuf.New().Int(int64(rollout.BatchesDone)).Str(" of ").Int(int64(rollout.BatchesTotal)).Str(" batches").Slice(),
			Actor:    rollout.Actor,
			Status:   rolloutStatus(rollout.State),
		})
	}

	frame.TitleHref = scope.tab(dashTabRollouts, "").String()

	return dashboardRollouts(DashboardRolloutsView{
		Card: frame, Rows: rows, Missing: held.missing(), Empty: "No rollout has run yet.",
	}), nil
}

// rolloutActive reports whether a rollout has not finished.
func rolloutActive(state RolloutState) bool {
	switch state {
	case RolloutStatePending, RolloutStateRolling, RolloutStatePaused:
		return true
	case RolloutStateComplete, RolloutStateFailed, RolloutStateAborted, RolloutStateUnspecified:
		return false
	}

	return false
}

// rolloutStatus answers how a rollout state is drawn.
func rolloutStatus(state RolloutState) Status {
	tone := ToneNeutral
	switch state {
	case RolloutStatePending:
		tone = ToneAccent
	case RolloutStateRolling:
		tone = ToneProgress
	case RolloutStatePaused:
		tone = ToneWarning
	case RolloutStateComplete:
		tone = ToneSuccess
	case RolloutStateFailed:
		tone = ToneError
	case RolloutStateAborted:
		tone = ToneMuted
	case RolloutStateUnspecified:
		tone = ToneNeutral
	}

	return Status{Tone: tone, Word: state.String()}
}

// dashboardChangesCard is the Recent changes card of the estate: the last
// audit entries, the newest first. On a hub without the config-history part it
// holds that state.
func dashboardChangesCard(ctx context.Context, request *PageRequest, _ *dashboardScope, frame CardView) (templ.Component, error) {
	held, err := partCard(ctx, request.Source.ConfigHistoryPart, partConfigHistory,
		func(part ConfigHistoryPart, ctx context.Context) (AuditPage, error) {
			return part.AuditEntries(ctx, AuditQuery{Limit: dashboardChangesMax})
		})
	if err != nil {
		return nil, err
	}
	auditPage, _ := held.Value()
	entries := auditPage.Entries

	ordered := slices.Clone(entries)
	slices.SortStableFunc(ordered, func(a, b AuditEntry) int { return b.At.Compare(a.At) })
	ordered = ordered[:min(len(ordered), dashboardChangesMax)]

	now := request.Snapshot.Now
	audit := Address{Kind: ObjectAdmin, Tab: dashTabAudit, View: linkView(request)}

	rows := make([]DashboardChangeView, 0, len(ordered))
	for index := range ordered {
		entry := &ordered[index]
		target := audit
		target.View.Row = entry.ID
		what := entry.Summary
		if what == "" {
			what = textbuf.New().Str(entry.Event).Byte(' ').Str(entry.Target).Slice()
		}
		rows = append(rows, DashboardChangeView{
			When:    RelativeTime(now.Sub(entry.At)),
			Exact:   dashboardClock(entry.At),
			Actor:   entry.Actor,
			What:    what,
			Devices: dashboardDevicesText(entry.Devices),
			Href:    target.String(),
		})
	}

	frame.TitleHref = audit.String()

	return dashboardChanges(DashboardChangesView{
		Card: frame, Rows: rows, Missing: held.missing(), Empty: "Nothing has changed yet.",
	}), nil
}

// dashboardDevicesText answers "1 device" or "4 devices".
func dashboardDevicesText(count int) string {
	if count == 1 {
		return "1 device"
	}

	return textbuf.New().Int(int64(count)).Str(" devices").Slice()
}

// dashboardBusiestCard is the Busiest devices card. What it ranks by is the
// sort parameter of the dashboard's address, so the choice is in the
// address; a metric that is no figure of a last sample is refused, and the card
// shows the refusal. A figure no connected device reported leaves nothing to rank,
// and the card says that it is not reported. Without an answer of the latest-sample
// part it shows the state of the part, in each choice and in place of the ranking.
func dashboardBusiestCard(_ context.Context, request *PageRequest, scope *dashboardScope, frame CardView) (templ.Component, error) {
	view, err := busiestCardView(request, scope, frame)
	if err != nil {
		return nil, err
	}

	return dashboardBusiest(view), nil
}

// busiestMetric answers the metric the address ranks by. An unknown name is
// the invalid metric, which Busiest refuses with the list of the valid ones.
func busiestMetric(request *PageRequest) Metric {
	key := request.Address.View.Sort.Column
	if key == "" {
		return dashboardMetricDefault
	}

	metric, known := ParseMetric(key)
	if !known {
		return MetricUnspecified
	}

	return metric
}

// busiestCardView answers the Busiest devices card. Every metric it ranks by is a
// figure of a last sample, so without an answer of that part no choice is a link.
func busiestCardView(request *PageRequest, scope *dashboardScope, frame CardView) (DashboardBusiestView, error) {
	metric := busiestMetric(request)

	ranked, err := Busiest(scope.views, metric, dashboardBusiestMax)
	if err != nil {
		return DashboardBusiestView{}, err
	}

	missing := deviceFromSamples.missingIn(scope.snapshot, scope.views)

	choices := make([]DashboardChoiceView, 0, len(dashboardRankMetrics))
	for _, choice := range dashboardRankMetrics {
		if missing != nil {
			choices = append(choices, DashboardChoiceView{Label: choice.String(), Missing: missing, Current: choice == metric})
			continue
		}
		target := request.Address
		target.View.Sort = SortSpec{Column: choice.Key()}
		if choice == dashboardMetricDefault {
			target.View.Sort = SortSpec{}
		}
		choices = append(choices, DashboardChoiceView{Label: choice.String(), Href: target.String(), Current: choice == metric})
	}

	top := 0.0
	if len(ranked) > 0 {
		top = ranked[0].Value
	}

	interval := requestSampleInterval(request)
	latestByDevice := make(map[string]*LatestSample, len(scope.views))
	for index := range scope.views {
		view := &scope.views[index]
		latestByDevice[view.Device.Name] = &view.Device.Latest
	}

	rows := make([]DashboardBusyView, 0, len(ranked))
	for _, entry := range ranked {
		row := busyView(request, metric, entry, top)
		if latest := latestByDevice[entry.Device]; latest != nil {
			if age, marked := SampleAge(latest, request.Snapshot.Now, interval); marked {
				row.Age = sampleAgeText(age)
			}
		}
		rows = append(rows, row)
	}

	frame.TitleHref = busiestHref(scope, metric)

	return DashboardBusiestView{
		Card: frame, Choices: choices, Rows: rows, Missing: missing, Empty: wordNotReported,
	}, nil
}

// busyView answers one device of the ranking. A percentage is drawn as it
// is; any other figure is drawn as its share of the busiest device's, with
// the figure itself beside the bar.
func busyView(request *PageRequest, metric Metric, entry Ranked, top float64) DashboardBusyView {
	view := DashboardBusyView{Device: entry.Device, Href: deviceAddress(request, entry.Device).String()}
	view.Bar = UsageBarView{Name: metric.String()}

	if metric.Unit() == "%" {
		view.Bar.Percent = OwnNumber(int(math.Round(entry.Value)))

		return view
	}

	// Every ranked device has the figure, so its share of a busiest 0 is 0.
	share, _ := Percent(entry.Value, top)
	view.Bar.Percent = OwnNumber(share)
	view.Value = metricValueText(metric, entry.Value)

	return view
}

// busiestHref answers the devices table sorted by the ranked metric, the
// busiest first, when the table can sort by that column, and unsorted otherwise:
// for a metric with no column, and while the part of the column gave no answer.
func busiestHref(scope *dashboardScope, metric Metric) string {
	target := scope.tab(dashTabDevices, "")
	if slices.Contains(DeviceColumns().answered(scope.views), metric.Key()) {
		target.View.Sort = SortSpec{Column: metric.Key(), Descending: true}
	}

	return target.String()
}

// metricValueText writes a value of metric with its unit: a rate in the
// largest unit that keeps it above one, any other value as a number.
func metricValueText(metric Metric, value float64) string {
	if metric.Unit() != metricUnitRate {
		text := textbuf.New().Float(value, 1)
		if unit := metric.Unit(); unit != "" {
			text.Byte(' ').Str(unit)
		}

		return text.Slice()
	}

	return rateText(value)
}

// metricUnitRate is the unit of a traffic metric.
const metricUnitRate = "bit/s"

// wordSeeAll labels the link from a card to the whole list it shows the top of.
const wordSeeAll = "See all"

// rateUnits are the units of a rate, each a thousand times the last.
var rateUnits = []string{metricUnitRate, "kbit/s", "Mbit/s", "Gbit/s", "Tbit/s"}

// rateText writes a rate in bits per second in the largest unit that keeps
// it at one or above.
func rateText(bps float64) string {
	unit := 0
	for bps >= 1000 && unit < len(rateUnits)-1 {
		bps /= 1000
		unit++
	}

	return textbuf.New().Float(bps, 1).Byte(' ').Str(rateUnits[unit]).Slice()
}

// byteUnits are the units of a size, each 1024 times the last.
var byteUnits = []string{"B", "KiB", "MiB", "GiB", "TiB", "PiB"}

// bytesFigure answers a size as a figure and its unit, in the largest unit
// that keeps it at one or above: 2.3 and TiB.
func bytesFigure(size uint64) (value, unit string) {
	figure := float64(size)
	index := 0
	for figure >= 1024 && index < len(byteUnits)-1 {
		figure /= 1024
		index++
	}

	return textbuf.New().Float(figure, 1).Slice(), byteUnits[index]
}

// SizeText writes a size as the cards do, with its unit: "2.3 TiB". A part that
// describes hardware in words writes its sizes with it.
func SizeText(size uint64) string {
	value, unit := bytesFigure(size)

	return value + " " + unit
}

// dashboardClock writes a time as a card shows it beside a relative age.
func dashboardClock(at time.Time) string {
	return at.UTC().Format(dashboardClockLayout) + " UTC"
}

// dashboardClockLayout is the layout of dashboardClock.
const dashboardClockLayout = "2006-01-02 15:04"
