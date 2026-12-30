package fleetui

import (
	"cmp"
	"context"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestCountByState counts the test estate by display state.
//
// VALIDATES: every state is listed in legend order, a state no device is in
// included, and the counts add up to the estate.
// PREVENTS: a donut whose legend changes shape when a state empties.
func TestCountByState(t *testing.T) {
	assert.Equal(t, []StateCount{
		{DisplayStateHealthy, 2},
		{DisplayStateDegraded, 1},
		{DisplayStateDown, 1},
		{DisplayStateOffline, 1},
		{DisplayStateDiverged, 1},
		{DisplayStateUnknown, 1},
	}, CountByState(testViews()))

	healthyOnly := CountByState(testViews()[:2])
	assert.Equal(t, StateCount{DisplayStateHealthy, 2}, healthyOnly[0])
	assert.Len(t, healthyOnly, 6)
	assert.Equal(t, StateCount{DisplayStateDown, 0}, healthyOnly[2])
}

// TestCountByStateEqualsItsFilter counts each display state and applies the
// filter its segment links to.
//
// VALIDATES: every count equals the number of rows the state filter keeps.
// PREVENTS: a card whose figure and whose link disagree.
func TestCountByStateEqualsItsFilter(t *testing.T) {
	for _, count := range CountByState(testViews()) {
		kept := filterNames(t, setFixedFilterTerm("", "state", count.State.Key()))

		assert.Len(t, kept, count.Count, count.State.String())
	}
}

// TestCountByConfig counts the test estate by configuration state.
//
// VALIDATES: every configuration state is listed in legend order with its
// count.
// PREVENTS: a device with a rejected configuration counted as in sync.
func TestCountByConfig(t *testing.T) {
	assert.Equal(t, []ConfigCount{
		{ConfigStateInSync, 3},
		{ConfigStatePending, 1},
		{ConfigStateRejected, 1},
		{ConfigStateDiverged, 1},
		{ConfigStateNeverFetched, 1},
	}, CountByConfig(testViews()))
}

// TestCountByVersion counts the test estate by software version.
//
// VALIDATES: versions are named newest first, and the devices that reported
// no version are counted on their own.
// PREVENTS: a device with no inventory counted under a version.
func TestCountByVersion(t *testing.T) {
	assert.Equal(t, []VersionCount{
		{Bucket: VersionBucketNamed, Versions: []string{"1.4.2"}, Count: 3},
		{Bucket: VersionBucketNamed, Versions: []string{"1.4.1"}, Count: 2},
		{Bucket: VersionBucketNamed, Versions: []string{"1.3.9"}, Count: 1},
		{Bucket: VersionBucketUnreported, Count: 1},
	}, CountByVersion(testViews()))
}

// TestCountByVersionGroupsTheOlderOnes counts an estate that runs six
// versions.
//
// VALIDATES: the newest four versions are named, compared as numbers so that
// 1.10.0 is newer than 1.9.0, and the others are counted together as older.
// PREVENTS: a Software card with one segment per version ever deployed.
func TestCountByVersionGroupsTheOlderOnes(t *testing.T) {
	versions := []string{"1.9.0", "1.10.0", "1.2.0", "1.10.1", "1.3.0", "1.2.0", "1.1.0"}

	devices := make([]Device, 0, len(versions))
	for index, version := range versions {
		devices = append(devices, testConnected("device-"+string(rune('a'+index)), version, 1, 1))
	}

	assert.Equal(t, []VersionCount{
		{Bucket: VersionBucketNamed, Versions: []string{"1.10.1"}, Count: 1},
		{Bucket: VersionBucketNamed, Versions: []string{"1.10.0"}, Count: 1},
		{Bucket: VersionBucketNamed, Versions: []string{"1.9.0"}, Count: 1},
		{Bucket: VersionBucketNamed, Versions: []string{"1.3.0"}, Count: 1},
		{Bucket: VersionBucketOlder, Versions: []string{"1.2.0", "1.1.0"}, Count: 3},
	}, CountByVersion(DeriveDevices(devices, Given([]Alarm{}), Given([]Task{}), testNow)))
}

// TestCompareVersions orders pairs of versions.
//
// VALIDATES: parts that are numbers compare as numbers, a longer version
// with the same start is newer, and equal versions are equal.
// PREVENTS: 1.4.10 sorted below 1.4.9.
func TestCompareVersions(t *testing.T) {
	assert.Negative(t, compareVersions("1.4.9", "1.4.10"))
	assert.Positive(t, compareVersions("2.0.0", "1.99.99"))
	assert.Negative(t, compareVersions("1.4", "1.4.1"))
	assert.Zero(t, compareVersions("1.4.2", "1.4.2"))
	assert.Negative(t, compareVersions("1.4.2-rc1", "1.4.2-rc2"))
}

// TestCompareVersionsIsATotalOrder orders versions that mix numeric parts and
// parts with text.
//
// VALIDATES: 1.2-rc1 sorts below 1.9 below 1.10, a pre-release sorts below
// its release, every pair answers opposite orders both ways, the order is
// transitive over every triple, zero only for the same text, and every
// order of the input sorts to the same answer.
// PREVENTS: 9 < 10 < 2a < 9, a cycle under which a sort of map keys, and the
// versions the Software card names, change between requests.
func TestCompareVersionsIsATotalOrder(t *testing.T) {
	assert.Negative(t, compareVersions("1.2-rc1", "1.9"))
	assert.Negative(t, compareVersions("1.9", "1.10"))
	assert.Negative(t, compareVersions("1.2-rc1", "1.10"))
	assert.Negative(t, compareVersions("1.4.2-rc1", "1.4.2"))
	assert.Negative(t, compareVersions("1.beta", "1.0"))
	assert.Negative(t, compareVersions("1.99999999999999999999", "1.100000000000000000000"))

	versions := []string{"1.9", "1.10", "1.2-rc1", "1.2a", "1.2", "1.01", "1.1", "1.beta", "2", "1.10.0", "1.x", "1.9b"}
	for _, a := range versions {
		for _, b := range versions {
			assert.Equal(t, -sign(compareVersions(b, a)), sign(compareVersions(a, b)), "%s against %s", a, b)
			assert.Equal(t, a == b, compareVersions(a, b) == 0, "%s against %s", a, b)
			for _, c := range versions {
				if compareVersions(a, b) < 0 && compareVersions(b, c) < 0 {
					assert.Negative(t, compareVersions(a, c), "%s < %s < %s", a, b, c)
				}
			}
		}
	}

	want := slices.SortedFunc(slices.Values(versions), compareVersions)
	reversed := slices.Clone(versions)
	slices.Reverse(reversed)
	assert.Equal(t, want, slices.SortedFunc(slices.Values(reversed), compareVersions))
}

// sign answers -1, 0 or 1 as order is negative, zero or positive.
func sign(order int) int {
	return cmp.Compare(order, 0)
}

// TestEstateFigures reads the figures of the Estate card over the test
// estate.
//
// VALIDATES: the devices, the connected devices, the distinct sites, the
// established peers over the configured ones, with the five devices whose last
// sample carries them, and the open alarms.
// PREVENTS: a device with no site counted as a site of its own, and a device
// with no sample counted among those the peers cover.
func TestEstateFigures(t *testing.T) {
	assert.Equal(t, EstateFigures{
		Devices: 7, Connected: 6, Sites: 2, AlarmsOpen: Given(3),
		Peers: Given(PeerFigures{Established: 10, Configured: 12, Devices: 5}),
	}, Figures(testViews(), Given(testAlarms()), "site"))
}

// TestEstateFiguresKeepMissingParts reads the figures while the activity part
// and the latest-sample part are left out, fail and refuse the account.
//
// VALIDATES: the open alarms and the peers hold the state of their own part, in
// the whole words of it, and the figures of the estate part stay.
// PREVENTS: a 0 beside "Open alarms" or "Peers up" that nobody counted.
func TestEstateFiguresKeepMissingParts(t *testing.T) {
	activity := map[string]ActivityPart{"left out": nil, "failing": failingActivity{}, "refusing": refusingActivity{}}
	activityWords := map[string]string{
		"left out": wordNotAvailable, "failing": failingActivityWords, "refusing": refusedActivityWords,
	}

	for _, tc := range withoutSamples {
		t.Run(tc.name, func(t *testing.T) {
			parts := partsOf(newTestSource())
			parts.ActivityPart, parts.LatestSamplePart = activity[tc.name], tc.part
			snapshot, err := ReadSnapshot(t.Context(), parts)
			require.NoError(t, err)

			figures := Figures(snapshot.Views, snapshot.Alarms, "site")
			assert.Equal(t, []int{7, 6, 2}, []int{figures.Devices, figures.Connected, figures.Sites})

			_, given := figures.AlarmsOpen.Value()
			assert.False(t, given, "nobody counted the alarms")
			require.NotNil(t, figures.AlarmsOpen.missing())
			assert.Contains(t, figures.AlarmsOpen.missing().Words(), activityWords[tc.name])

			_, given = figures.Peers.Value()
			assert.False(t, given, "nobody counted the peers")
			require.NotNil(t, figures.Peers.missing())
			assert.Contains(t, figures.Peers.missing().Words(), tc.words)
		})
	}
}

// TestNeedsAttention reads the lines of the Needs attention card over the
// test estate and one paused rollout.
//
// VALIDATES: one line per condition that holds, each with its count and the
// filter of its link: a paused rollout, a diverged device, a rejected
// configuration, a device offline for more than a day, a device more than
// one version behind.
// PREVENTS: a line that counts devices its link does not list.
func TestNeedsAttention(t *testing.T) {
	rollouts := []Rollout{
		{Name: "edge-refresh", State: RolloutStatePaused},
		{Name: "core-refresh", State: RolloutStateComplete},
	}

	lines, err := NeedsAttention(testViews(), Given(rollouts))
	require.NoError(t, err)

	assert.Equal(t, []AttentionLine{
		{Kind: AttentionRolloutPaused, Count: Given(1), Filter: "state:paused"},
		{Kind: AttentionDeviceDiverged, Count: Given(1), Filter: "state:diverged"},
		{Kind: AttentionConfigRejected, Count: Given(1), Filter: "config:rejected"},
		{Kind: AttentionOfflineLong, Count: Given(1), Filter: "state:offline last-seen:>24h"},
		{Kind: AttentionSoftwareBehind, Count: Given(1), Filter: "version:1.3.9"},
	}, lines)
}

// refusingRollouts is a rollout part that refuses the account the list.
type refusingRollouts struct{ RolloutPart }

func (refusingRollouts) Rollouts(context.Context) ([]Rollout, error) {
	return nil, refusingPart(refusedRolloutWords)
}

// refusedRolloutWords is the problem refusingRollouts answers.
const refusedRolloutWords = "Your authorization profile does not allow reading the rollouts."

// TestAttentionCardNamesPartsNotAsked draws the Needs attention card of the
// estate and of a group while the inventory-health part, the rollout part and
// both are left out, fail and refuse the account.
//
// VALIDATES: the card draws the lines it can count, then one line for each
// condition whose part gave no answer. That line names the condition, holds the
// whole state of the part, has no count and links to the whole table. A group
// that needs nothing else has that line in place of the good news, and does not
// name the rollouts, which no group has.
// PREVENTS: a card that loses its line about old software, or says that nothing
// needs attention, because nobody could read the versions, and a link the devices
// table refuses.
func TestAttentionCardNamesPartsNotAsked(t *testing.T) {
	const good = "Nothing needs attention"

	software, paused := AttentionSoftwareBehind.String(), AttentionRolloutPaused.String()
	counted := []string{
		"1 " + AttentionDeviceDiverged.String(), "1 " + AttentionConfigRejected.String(), "1 " + AttentionOfflineLong.String(),
	}

	whole := partsOf(newDashboardSource())
	full := sampledText(inventoryCard(t, whole, pathEstate, cardAttention))
	requireAll(t, full, append(counted, "1 "+paused, "1 "+software)...)
	require.Contains(t, inventoryCard(t, whole, pathDashboardGroup, cardAttention), good)

	rolloutParts := map[string]RolloutPart{"left out": nil, "failing": failingRollouts{}, "refusing": refusingRollouts{}}
	rolloutWords := map[string]string{
		"left out": "Not available on this hub yet.",
		"failing":  failingRolloutWords + " The store is closed. Fix: ze show doctor",
		"refusing": refusedRolloutWords + " The hub denied the command. Fix: ask an administrator",
	}

	for _, tc := range withoutInventory {
		softwareLine := software + " " + tc.words
		pausedLine := paused + " " + rolloutWords[tc.name]

		for _, set := range []struct {
			name                 string
			noVersions, noPaused bool
			counted, missing     []string
		}{
			{name: "inventory", noVersions: true, counted: []string{"1 " + paused}, missing: []string{softwareLine}},
			{name: "rollouts", noPaused: true, counted: []string{"1 " + software}, missing: []string{pausedLine}},
			{name: "both", noVersions: true, noPaused: true, missing: []string{pausedLine, softwareLine}},
		} {
			t.Run(tc.name+"/"+set.name, func(t *testing.T) {
				parts := partsOf(newDashboardSource())
				if set.noVersions {
					parts.InventoryHealthPart = tc.part
				}
				if set.noPaused {
					parts.RolloutPart = rolloutParts[tc.name]
				}

				body := inventoryCard(t, parts, pathEstate, cardAttention)
				text := sampledText(body)
				assert.NotContains(t, body, good)

				last := 0
				for _, line := range slices.Concat(counted, set.counted) {
					require.Contains(t, text, line)
					last = max(last, strings.Index(text, line))
				}
				for _, line := range set.missing {
					require.Contains(t, text, line)
					assert.Greater(t, strings.Index(text, line), last, "%q comes after every counted line", line)
				}
				assert.Equal(t, len(counted)+len(set.counted), strings.Count(body, "fleet-dashboard-line-count"),
					"a line nobody counted has no count")
				if set.noVersions {
					assert.Contains(t, body, tc.class)
					assert.NotContains(t, body, "version%3A", "the devices table refuses the term")
				}

				group := inventoryCard(t, parts, pathDashboardGroup, cardAttention)
				assert.NotContains(t, group, paused, "a group has no rollout")
				if !set.noVersions {
					assert.Contains(t, group, good)

					return
				}
				assert.NotContains(t, group, good)
				assert.Contains(t, sampledText(group), softwareLine)
				assert.NotContains(t, group, "fleet-dashboard-line-count")
				assert.NotContains(t, group, "version%3A")
			})
		}
	}
}

// TestAttentionGoodNewsOfAGroup draws the Needs attention card of a group that
// needs nothing, and of an estate that needs nothing.
//
// VALIDATES: the card of a group speaks of its devices only, and the card of the
// estate of the rollouts too.
// PREVENTS: a group whose card says that no rollout waits, which it never asked.
func TestAttentionGoodNewsOfAGroup(t *testing.T) {
	good := func(target string) string {
		scope := dashboardScopeFor(t, dashboardRequest(t, newDashboardSource(), target))

		return attentionCardView(scope, nil, CardView{Title: titleAttention}).Empty.Second
	}

	assert.Equal(t, "No device waits for an operator.", good(pathDashboardGroup))
	assert.Equal(t, "No device and no rollout waits for an operator.", good(pathEstate))
}

// TestDevicesKeptRefusesAMissingPart counts the devices a filter keeps while the
// inventory-health part gives no answer.
//
// VALIDATES: a term over the part is refused, and a term over another one is
// counted.
// PREVENTS: a line of the Needs attention card that reads a missing version as a
// match of nothing, and vanishes.
func TestDevicesKeptRefusesAMissingPart(t *testing.T) {
	kept, err := devicesKept(testViews(), "version:1.3.9")
	require.NoError(t, err)
	assert.Equal(t, 1, kept)

	for _, tc := range withoutInventory {
		t.Run(tc.name, func(t *testing.T) {
			parts := partsOf(newTestSource())
			parts.InventoryHealthPart = tc.part
			snapshot, err := ReadSnapshot(t.Context(), parts)
			require.NoError(t, err)

			_, err = devicesKept(snapshot.Views, "version:1.3.9")
			require.ErrorIs(t, err, ErrFilterRefused)

			kept, err := devicesKept(snapshot.Views, "state:diverged")
			require.NoError(t, err)
			assert.Equal(t, 1, kept)
		})
	}
}

// TestNeedsAttentionCountsEqualTheirFilters applies the filter of each device
// line to the estate.
//
// VALIDATES: the count of a line is the number of rows its filter keeps.
// PREVENTS: a Needs attention line that leads to a table of another length.
func TestNeedsAttentionCountsEqualTheirFilters(t *testing.T) {
	lines, err := NeedsAttention(testViews(), Given([]Rollout{}))
	require.NoError(t, err)
	require.Len(t, lines, 4)

	for _, line := range lines {
		count, given := line.Count.Value()
		require.True(t, given, line.Kind.String())
		assert.Len(t, filterNames(t, line.Filter), count, line.Kind.String())
	}
}

// viewsWithOldVersions answers one device for each of versions, after two that run
// newer ones, so each of versions is more than one version behind.
func viewsWithOldVersions(versions ...string) []DeviceView {
	names := append([]string{"9.2", "9.1"}, versions...)
	views := make([]DeviceView, 0, len(names))
	for _, version := range names {
		view := testViews()[0]
		view.Device.Inventory.SoftwareVersion = Given(version)
		views = append(views, view)
	}

	return views
}

// TestNeedsAttentionOverVersionsNoFilterHolds counts old software whose versions
// the filter grammar cannot carry, and more versions than one filter can name.
//
// VALIDATES: the line about old software counts its devices whatever text they
// report as a version. It has a filter only when the devices table accepts it, and
// the same holds for the links of the Software card.
// PREVENTS: one device whose version holds a space hiding the line for every other
// device, or one whose version reads as an unknown field taking the whole card
// away, and with it the diverged and the offline devices.
func TestNeedsAttentionOverVersionsNoFilterHolds(t *testing.T) {
	many := make([]string, 0, 60)
	for index := range 60 {
		many = append(many, "1."+strconv.Itoa(index)+"-build-20261228")
	}

	for _, tc := range []struct {
		name     string
		versions []string
		filter   string
	}{
		{"versions the grammar carries", []string{"1.2", "1.1"}, "version:1.2,1.1"},
		{"a space", []string{"1.2", "1.0 beta"}, ""},
		{"a space and a colon", []string{"1.2", "1.0 x:y"}, ""},
		{"a comma", []string{"1.2", "1.0,1.1"}, ""},
		{"more than one filter holds", many, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			views := viewsWithOldVersions(tc.versions...)

			lines, err := NeedsAttention(views, Given([]Rollout{}))
			require.NoError(t, err)
			assert.Equal(t, []AttentionLine{
				{Kind: AttentionSoftwareBehind, Count: Given(len(tc.versions)), Filter: tc.filter},
			}, lines)

			scope := &dashboardScope{object: Address{Kind: ObjectEstate}, views: views}
			for _, count := range CountByVersion(views) {
				href := softwareHref(scope, count)
				if href == "" {
					continue
				}
				link, err := url.Parse(href)
				require.NoError(t, err)
				kept, err := devicesKept(views, link.Query().Get(paramFilter))
				require.NoError(t, err)
				assert.Equal(t, count.Count, kept, href)
			}
		})
	}
}

// TestNeedsAttentionIsEmptyForAHealthyEstate reads the card over devices
// that need nothing.
//
// VALIDATES: a condition that holds for nothing has no line.
// PREVENTS: a card listing zero counts as things to do.
func TestNeedsAttentionIsEmptyForAHealthyEstate(t *testing.T) {
	lines, err := NeedsAttention(testViews()[:2], Given([]Rollout{}))
	require.NoError(t, err)

	assert.Empty(t, lines)
}

// TestOfflineLongBoundary derives a device offline for just under and just
// over a day.
//
// VALIDATES: a device offline for less than a day does not need attention,
// and one offline for longer does.
// PREVENTS: every device that drops its connection listed at once.
func TestOfflineLongBoundary(t *testing.T) {
	offlineFor := func(ago time.Duration) []DeviceView {
		device := testConnected("edge", "1.4.2", 1, 1)
		device.Connection = Connection{EverConnected: true, LastSeen: testNow.Add(-ago)}

		return DeriveDevices([]Device{device}, Given([]Alarm{}), Given([]Task{}), testNow)
	}

	recent, err := NeedsAttention(offlineFor(OfflineLongAfter-time.Minute), Given([]Rollout{}))
	require.NoError(t, err)
	assert.Empty(t, recent)

	long, err := NeedsAttention(offlineFor(OfflineLongAfter+time.Minute), Given([]Rollout{}))
	require.NoError(t, err)
	require.Len(t, long, 1)
	assert.Equal(t, AttentionOfflineLong, long[0].Kind)
}

// TestBusiest ranks the test estate by a figure of the last sample.
//
// VALIDATES: the devices come highest first, at most the limit, and a device
// that reported no sample is not ranked.
// PREVENTS: a device with no sample ranked as idle.
func TestBusiest(t *testing.T) {
	byCPU, err := Busiest(testViews(), MetricCPU, 3)
	require.NoError(t, err)
	assert.Equal(t, []Ranked{{coreLon01, 95}, {edgeLon01, 71}, {cpe0113, 30}}, byCPU)

	byMemory, err := Busiest(testViews(), MetricMemory, 10)
	require.NoError(t, err)
	assert.Len(t, byMemory, 5, "the two devices with no sample are not ranked")
	assert.Equal(t, Ranked{edgeLon02, 91}, byMemory[0])
}

// TestBusiestRefusesAMetricNoSampleHolds ranks by a metric that is a series
// of the estate.
//
// VALIDATES: the refusal names the metric and lists the metrics a ranking
// takes.
// PREVENTS: a ranking of zeros shown as a ranking.
func TestBusiestRefusesAMetricNoSampleHolds(t *testing.T) {
	_, err := Busiest(testViews(), MetricDevicesReporting, 5)

	refusal := requireRefusalOf(t, err, ErrRankRefused)
	assert.Contains(t, refusal.Problem(), `"devices-reporting"`)
	assert.Equal(t, "rank by one of: cpu, memory, storage, load, traffic-in, traffic-out, peers-established", refusal.Fix())
}

// TestRankRefusalStillNamesEveryMetric ranks an estate whose one sample lacks
// the CPU figure, and an estate with no device.
//
// VALIDATES: a metric that is no figure of a sample is refused with the full
// list of those that are, whatever the devices reported, while a metric no
// device carries is an empty ranking.
// PREVENTS: a figure nobody reported taken for a metric that cannot rank, which
// would refuse every ranking and name none.
func TestRankRefusalStillNamesEveryMetric(t *testing.T) {
	device := testConnected(edgeLon01, "1.4.2", 10, 20)
	device.Latest.CPUPercent = Fact[float64]{}
	views := DeriveDevices([]Device{device}, Given([]Alarm{}), Given([]Task{}), testNow)

	for _, scope := range [][]DeviceView{views, nil} {
		for _, metric := range []Metric{MetricUnspecified, MetricDevicesReporting} {
			_, err := Busiest(scope, metric, 5)

			refusal := requireRefusalOf(t, err, ErrRankRefused)
			assert.Equal(t, "rank by one of: cpu, memory, storage, load, traffic-in, traffic-out, peers-established", refusal.Fix())
		}

		ranked, err := Busiest(scope, MetricCPU, 5)
		require.NoError(t, err)
		assert.Empty(t, ranked)
	}
}

// TestTopAlarms orders the open alarms of the test estate.
//
// VALIDATES: the most severe come first, the oldest first among equals, and
// the answer holds at most the limit.
// PREVENTS: a warning shown above a critical alarm.
func TestTopAlarms(t *testing.T) {
	ids := func(alarms []Alarm) []string {
		found := make([]string, 0, len(alarms))
		for index := range alarms {
			found = append(found, alarms[index].ID)
		}

		return found
	}

	assert.Equal(t, []string{"a3", "a1", "a2"}, ids(TopAlarms(testAlarms(), 8)))
	assert.Equal(t, []string{"a3", "a1"}, ids(TopAlarms(testAlarms(), 2)))
	assert.Empty(t, TopAlarms(testAlarms(), 0))
}

// TestScopeAlarmsAndTasks scopes the alarms and the tasks of the estate to
// the devices of one site.
//
// VALIDATES: a group sees the alarms about its devices and the tasks that
// target at least one of them.
// PREVENTS: a group page listing the alarms of the whole estate.
func TestScopeAlarmsAndTasks(t *testing.T) {
	ams, err := GroupDevices(testViews(), []GroupLevel{{Key: "site", Value: "ams"}})
	require.NoError(t, err)

	alarms := ScopeAlarms(testAlarms(), ams)
	require.Len(t, alarms, 1)
	assert.Equal(t, "a3", alarms[0].ID)
	assert.Empty(t, ScopeTasks(testTasks(), ams))

	lon, err := GroupDevices(testViews(), []GroupLevel{{Key: "site", Value: "lon"}})
	require.NoError(t, err)
	assert.Len(t, ScopeAlarms(testAlarms(), lon), 2)
	assert.Len(t, ScopeTasks(testTasks(), lon), 2)
}

// TestLabelsInUse lists the labels of the test estate.
//
// VALIDATES: every key in use comes in text order, with its values in text
// order and the count of devices carrying each.
// PREVENTS: an assisted label menu offering a value no device carries.
func TestLabelsInUse(t *testing.T) {
	assert.Equal(t, []string{"role", "site"}, LabelKeys(testViews()))

	assert.Equal(t, []LabelUsage{
		{Key: "role", Values: []LabelValueCount{{"core", 2}, {"cpe", 2}, {"edge", 2}, {"route-server", 1}}},
		{Key: "site", Values: []LabelValueCount{{"ams", 2}, {"lon", 3}}},
	}, LabelsInUse(testViews()))
}

// minuteSeries builds one point per minute from start, with the given
// values. A negative value leaves the minute out, which is a gap.
func minuteSeries(start time.Time, values ...float64) []Point {
	points := make([]Point, 0, len(values))
	for index, value := range values {
		if value < 0 {
			continue
		}
		points = append(points, Point{At: start.Add(time.Duration(index) * time.Minute), Value: value})
	}

	return points
}

// TestReduceKeepsAverageAndMaximum reduces twelve samples to four points.
//
// VALIDATES: each bucket starts where its period starts and holds the count,
// the average and the maximum of its samples.
// PREVENTS: a traffic spike averaged away by the reduction.
func TestReduceKeepsAverageAndMaximum(t *testing.T) {
	start := testNow.Add(-12 * time.Minute)
	points := minuteSeries(start, 1, 2, 3, 10, 20, 90, 5, 5, 5, 0, 0, 3)

	buckets, err := Reduce(points, TimeSpan{From: start, To: testNow}, time.Minute, 4)
	require.NoError(t, err)

	assert.Equal(t, []Bucket{
		{At: start, End: start.Add(3 * time.Minute), Samples: 3, HasAverage: true, Average: 2, HasMaximum: true, Maximum: 3},
		{At: start.Add(3 * time.Minute), End: start.Add(6 * time.Minute), Samples: 3, HasAverage: true, Average: 40, HasMaximum: true, Maximum: 90},
		{At: start.Add(6 * time.Minute), End: start.Add(9 * time.Minute), Samples: 3, HasAverage: true, Average: 5, HasMaximum: true, Maximum: 5},
		{At: start.Add(9 * time.Minute), End: testNow, Samples: 3, HasAverage: true, Average: 1, HasMaximum: true, Maximum: 3},
	}, buckets)
}

// TestReducePreservesGaps reduces a series with a period that holds no
// sample.
//
// VALIDATES: a period with no sample is a bucket marked as a gap, between
// the buckets on either side, and a partly filled period averages what it
// holds.
// PREVENTS: a chart that joins the points on either side of an outage with a
// line.
func TestReducePreservesGaps(t *testing.T) {
	start := testNow.Add(-8 * time.Minute)
	points := minuteSeries(start, 4, 6, -1, -1, -1, 8, 2, 2)

	buckets, err := Reduce(points, TimeSpan{From: start, To: testNow}, time.Minute, 4)
	require.NoError(t, err)
	require.Len(t, buckets, 4)

	assert.False(t, buckets[0].Gap())
	assert.InDelta(t, 5, buckets[0].Average, 0)
	assert.True(t, buckets[1].Gap(), "minutes two and three hold no sample")
	assert.Equal(t, start.Add(2*time.Minute), buckets[1].At)
	assert.False(t, buckets[2].Gap())
	assert.Equal(t, 1, buckets[2].Samples, "minute four is missing, minute five is not")
	assert.InDelta(t, 8, buckets[2].Average, 0)
	assert.False(t, buckets[3].Gap())
}

// TestReduceNeverExceedsItsBudget reduces series of several lengths to
// several widths.
//
// VALIDATES: the answer never holds more points than the budget, and a
// series already within the budget keeps one bucket per sample.
// PREVENTS: a chart handed more points than it has pixels.
func TestReduceNeverExceedsItsBudget(t *testing.T) {
	week := TimeSpan{From: testNow.Add(-7 * 24 * time.Hour), To: testNow}

	for _, budget := range []int{1, 7, 300, 1000, ReduceBudgetMax} {
		buckets, err := Reduce(nil, week, time.Minute, budget)
		require.NoError(t, err)

		assert.LessOrEqual(t, len(buckets), budget, "budget %d", budget)
		assert.NotEmpty(t, buckets, "budget %d", budget)
	}

	hour := TimeSpan{From: testNow.Add(-time.Hour), To: testNow}
	buckets, err := Reduce(nil, hour, time.Minute, 300)
	require.NoError(t, err)
	assert.Len(t, buckets, 60, "a bucket is never shorter than the sample interval")
}

// TestReduceHandlesNegativeValues reduces samples below zero.
//
// VALIDATES: the maximum of a bucket of negative values is the largest of
// them, not zero.
// PREVENTS: a maximum that starts from the zero value of the bucket.
func TestReduceHandlesNegativeValues(t *testing.T) {
	start := testNow.Add(-2 * time.Minute)
	points := []Point{{At: start, Value: -5}, {At: start.Add(time.Minute), Value: -3}}

	buckets, err := Reduce(points, TimeSpan{From: start, To: testNow}, time.Minute, 1)
	require.NoError(t, err)
	require.Len(t, buckets, 1)

	assert.InDelta(t, -3, buckets[0].Maximum, 0)
	assert.InDelta(t, -4, buckets[0].Average, 0)
}

// TestReduceLeavesOutPointsOutsideTheSpan reduces a series that starts
// before the period and ends after it.
//
// VALIDATES: a point before the start and a point at or after the end are
// left out.
// PREVENTS: a sample of another period counted in the first or last bucket.
func TestReduceLeavesOutPointsOutsideTheSpan(t *testing.T) {
	start := testNow.Add(-2 * time.Minute)
	points := []Point{
		{At: start.Add(-time.Second), Value: 100},
		{At: start, Value: 1},
		{At: testNow.Add(-time.Second), Value: 3},
		{At: testNow, Value: 100},
	}

	buckets, err := Reduce(points, TimeSpan{From: start, To: testNow}, time.Minute, 1)
	require.NoError(t, err)
	require.Len(t, buckets, 1)

	assert.Equal(t, 2, buckets[0].Samples)
	assert.InDelta(t, 3, buckets[0].Maximum, 0)
}

// TestReduceRefusals asks for reductions that cannot be computed.
//
// VALIDATES: a budget below one or above the limit, an interval that is not
// positive and a period that does not end after it starts are each refused.
// PREVENTS: a division by zero, and an allocation a query parameter sizes.
func TestReduceRefusals(t *testing.T) {
	span := TimeSpan{From: testNow.Add(-time.Hour), To: testNow}

	_, err := Reduce(nil, span, time.Minute, 0)
	requireRefusal(t, err, ErrReduceRefused)

	_, err = Reduce(nil, span, time.Minute, ReduceBudgetMax+1)
	requireRefusal(t, err, ErrReduceRefused)

	_, err = Reduce(nil, span, 0, 100)
	requireRefusal(t, err, ErrReduceRefused)

	_, err = Reduce(nil, TimeSpan{From: testNow, To: testNow}, time.Minute, 100)
	requireRefusal(t, err, ErrReduceRefused)
}
