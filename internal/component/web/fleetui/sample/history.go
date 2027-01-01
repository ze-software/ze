// Design: docs/architecture/fleet-interface.md -- the generated history of the sample estate
// Overview: source.go -- the sample data source
// Related: estate.go -- the rows and roles the figures are drawn from
// Related: views.go -- the peers and interfaces a sample counts
//
// No sample is stored. A figure is a function of the device, the metric and
// the time, measured from the start of the source, so every start draws the
// same charts: a daily pattern, one traffic spike two days back, and a gap
// wherever the device was offline. The only randomness is a hash of a fixed
// seed, the device's name, the metric and the sample's position, computed
// here: no shared generator, and no state.
//
// Each request generates only what it asks for, and at most historyPointsMax
// points per series: a longer period is answered at a wider interval, as a
// history that thins its older samples does.

package sample

import (
	"cmp"
	"math"
	"slices"
	"strconv"
	"time"

	"github.com/ze-software/ze/internal/component/web/fleetui"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/fleet"
)

// The shape of the generated history.
const (
	// historyRetention is how far back the history goes.
	historyRetention = 7 * 24 * time.Hour
	// sampleInterval is the time between two samples of the last hours.
	sampleInterval = 30 * time.Second
	// historyPointsMax bounds the points of one generated series, and so the
	// work of one request: a request over n devices computes at most
	// n times historyPointsMax figures.
	historyPointsMax = 360
	// historySeed is what every hash starts from.
	historySeed = "ze-fleet-sample-1"
	// historyCapBytes is the cap of the sample hub's history.
	historyCapBytes = 256 * mebibyte

	day = 24 * time.Hour
	// dailyPeakAge is how long before the start the daily peak fell.
	dailyPeakAge = 2 * time.Hour
	// spikeAge is how long before the start the traffic spike peaked, and
	// spikeHalfWidth half of how long it lasted.
	spikeAge       = 52 * time.Hour
	spikeHalfWidth = 25 * time.Minute

	// loneSampleDevice holds one isolated sample in the middle of an outage so
	// AC-16 has a single-sample dot between two gaps in the sample history.
	loneSampleDevice = deviceCpeFra02
	loneGapFrom      = 6 * time.Hour
	loneGapTo        = 4*time.Hour + 30*time.Minute
	loneSampleAt     = 5*time.Hour + 15*time.Minute

	// sampleBusyVersion is the version node whose first set query answers busy
	// once with a shorter 3-second wait so AC-26 can be seen and browser-tested.
	sampleBusyVersion      = "1.3.9"
	sampleBusyRetrySeconds = 3
)

// historyIntervals holds the sample intervals a series is answered at, the
// finest first. A period uses the first that fits it in historyPointsMax
// points, and the last fits the whole retention.
var historyIntervals = []time.Duration{sampleInterval, 5 * time.Minute, 30 * time.Minute}

// memoryBases names the devices whose memory use differs from their role's.
var memoryBases = map[string]float64{
	scriptAlarmDevice: 88,
}

// The constants of the 64-bit FNV-1a hash, and of the mixing step that
// spreads its last bytes over the whole word.
const (
	hashOffset uint64 = 14695981039346656037
	hashPrime  uint64 = 1099511628211
	mixFirst   uint64 = 0xbf58476d1ce4e5b9
	mixSecond  uint64 = 0x94d049bb133111eb
	// unitBits is how many bits of a hash make a fraction.
	unitBits = 53
)

// hashText folds text into sum.
func hashText(sum uint64, text string) uint64 {
	for at := range len(text) {
		sum ^= uint64(text[at])
		sum *= hashPrime
	}

	return sum
}

// hashBytes folds raw into sum.
func hashBytes(sum uint64, raw []byte) uint64 {
	for _, value := range raw {
		sum ^= uint64(value)
		sum *= hashPrime
	}

	return sum
}

// unit answers a fraction in [0, 1) drawn from sum.
func unit(sum uint64) float64 {
	sum ^= sum >> 30
	sum *= mixFirst
	sum ^= sum >> 27
	sum *= mixSecond
	sum ^= sum >> 31

	return float64(sum>>(64-unitBits)) / float64(uint64(1)<<unitBits)
}

// bias answers a fraction in [-1, 1) that belongs to the device and to what
// names the use, the same at every time. It is what makes two devices of one
// role differ.
func bias(name, use string) float64 {
	sum := hashText(hashText(hashText(hashOffset, historySeed), name), use)

	return 2*unit(sum) - 1
}

// jitter answers a fraction in [-1, 1) that belongs to one sample: the
// device, the metric and the sample's position counted from the start.
func jitter(name string, metric fleetui.Metric, offset time.Duration) float64 {
	var scratch [24]byte

	sum := hashText(hashText(hashOffset, historySeed), name)
	sum = hashBytes(sum, []byte{uint8(metric)})
	sum = hashBytes(sum, strconv.AppendInt(scratch[:0], int64(offset/sampleInterval), 10))

	return 2*unit(sum) - 1
}

// daily answers where offset falls in the daily pattern, from 0 in the night
// to 1 at the peak.
func daily(offset time.Duration) float64 {
	phase := 2 * math.Pi * float64(offset+dailyPeakAge) / float64(day)

	return 0.5 + 0.5*math.Cos(phase)
}

// spike answers how much of the traffic spike offset holds, from 0 outside
// it to 1 at its peak.
func spike(offset time.Duration) float64 {
	distance := (offset + spikeAge).Abs()
	if distance >= spikeHalfWidth {
		return 0
	}

	return 1 - float64(distance)/float64(spikeHalfWidth)
}

// figure answers the value of one metric of one device at offset from the
// start, and true. It answers false for a metric that is not a device's.
func figure(row *deviceRow, metric fleetui.Metric, offset time.Duration) (float64, bool) {
	facts := &roleTable[row.role]
	noise := jitter(row.name, metric, offset)

	switch metric {
	case fleetui.MetricCPU:
		return cpuFigure(row, offset, noise), true
	case fleetui.MetricMemory:
		base, special := memoryBases[row.name]
		if !special {
			base = facts.memoryBase + 6*bias(row.name, "memory")
		}

		return clampPercent(base + 3*daily(offset) + 0.8*noise), true
	case fleetui.MetricStorage:
		grown := 0.4 * float64(offset) / float64(day)

		return clampPercent(facts.storageBase + 8*bias(row.name, "storage") + grown), true
	case fleetui.MetricLoad:
		return cpuFigure(row, offset, noise) / 100 * float64(facts.cores), true
	case fleetui.MetricTrafficIn:
		return trafficFigure(row, offset, noise), true
	case fleetui.MetricTrafficOut:
		return 0.62 * trafficFigure(row, offset, noise), true
	case fleetui.MetricPeersEstablished:
		return float64(peersEstablishedAt(row, offset)), true
	case fleetui.MetricDevicesReporting, fleetui.MetricUnspecified:
		return 0, false
	}

	return 0, false
}

// cpuFigure answers the processor use of a device, in percent.
func cpuFigure(row *deviceRow, offset time.Duration, noise float64) float64 {
	base := roleTable[row.role].cpuBase + 5*bias(row.name, "cpu")

	return clampPercent(base + 22*daily(offset) + 25*spike(offset) + 4*noise)
}

// trafficFigure answers the traffic a device receives, in bits per second.
func trafficFigure(row *deviceRow, offset time.Duration, noise float64) float64 {
	peak := roleTable[row.role].trafficPeakBps * (1 + 0.3*bias(row.name, "traffic"))

	return peak * (0.25 + 0.75*daily(offset)) * (1 + 2*spike(offset)) * (1 + 0.06*noise)
}

// clampPercent keeps a percentage between 1 and 99.
func clampPercent(value float64) float64 {
	return min(max(value, 1), 99)
}

// reported reports whether the device sent a sample at offset from the start.
// It did not while it was offline, and the newcomer did not before it first
// connected.
func reported(row *deviceRow, snap *snapshot, offset time.Duration) bool {
	if away, offline := offlineFor[row.name]; offline {
		if offset > -away {
			return false
		}
	}
	if row.name == newcomerName {
		if offset < -newcomerConnectedFor {
			return false
		}
	}
	if outage, held := pastOutages[row.name]; held {
		if offset > -outage.from {
			if offset <= -outage.to {
				return false
			}
		}
	}
	if row.name == loneSampleDevice {
		if offset > -loneGapFrom {
			if offset <= -loneGapTo {
				return offset == -loneSampleAt
			}
		}
	}
	if row.name != scriptDevice {
		return true
	}

	at := snap.start.Add(offset)
	for index := range snap.script.outages {
		if inOutage(&snap.script.outages[index], at) {
			return false
		}
	}

	return true
}

// inOutage reports whether at falls inside the outage.
func inOutage(period *outage, at time.Time) bool {
	if at.Before(period.from) {
		return false
	}
	if period.open {
		return true
	}

	return at.Before(period.to)
}

// floorTo answers the multiple of interval at or below offset.
func floorTo(offset, interval time.Duration) time.Duration {
	steps := offset / interval
	if steps*interval > offset {
		steps--
	}

	return steps * interval
}

// ceilTo answers the multiple of interval at or above offset.
func ceilTo(offset, interval time.Duration) time.Duration {
	steps := offset / interval
	if steps*interval < offset {
		steps++
	}

	return steps * interval
}

// latestOffset answers the offset of the last sample a device reported: the
// last sample position at the snapshot, or the last one before the device
// went offline.
func latestOffset(row *deviceRow, snap *snapshot) time.Duration {
	offset := floorTo(snap.now.Sub(snap.start), sampleInterval)

	if seen, offline := lastSeen(row, snap); offline {
		offset = floorTo(seen.Sub(snap.start), sampleInterval) - sampleInterval
	}

	return offset
}

// carried answers a figure of the last sample of a sample device. latestAt
// gives every one of them, so a missing one is a defect of this package.
func carried[T any](fact fleetui.Fact[T]) T {
	value, given := fact.Value()
	if !given {
		panic("BUG: fleetui/sample: the last sample of a sample device lacks a figure")
	}

	return value
}

// latestAt answers the last sample of a device at the snapshot. It is the
// last point of the device's series, with the counts of the device's peers
// and interfaces at that time. It carries every figure. A page still says that
// the uptime was not reported of a device that has just come back, until the next
// point of its series, because this sample is from before the connection.
func latestAt(row *deviceRow, snap *snapshot) fleetui.LatestSample {
	facts := &roleTable[row.role]
	offset := latestOffset(row, snap)

	cpu, _ := figure(row, fleetui.MetricCPU, offset)
	memory, _ := figure(row, fleetui.MetricMemory, offset)
	storage, _ := figure(row, fleetui.MetricStorage, offset)
	load, _ := figure(row, fleetui.MetricLoad, offset)
	trafficIn, _ := figure(row, fleetui.MetricTrafficIn, offset)
	trafficOut, _ := figure(row, fleetui.MetricTrafficOut, offset)

	if row.name == scriptAlarmDevice {
		if snap.script.alarmOpen {
			memory = scriptAlarmMemory
		}
	}

	peers := peerCountsAt(row, offset)
	links := interfaceCounts(row, offset)

	return fleetui.LatestSample{
		Reported:            true,
		At:                  snap.start.Add(offset),
		StartedAt:           fleetui.Given(startedAt(row, snap)),
		CPUPercent:          fleetui.Given(cpu),
		MemoryPercent:       fleetui.Given(memory),
		StoragePercent:      fleetui.Given(storage),
		Load:                fleetui.Given(load),
		MemoryUsedBytes:     fleetui.Given(uint64(memory / 100 * float64(facts.memoryBytes))),
		MemoryTotalBytes:    fleetui.Given(facts.memoryBytes),
		StorageUsedBytes:    fleetui.Given(uint64(storage / 100 * float64(facts.storageBytes))),
		StorageTotalBytes:   fleetui.Given(facts.storageBytes),
		TrafficInBps:        fleetui.Given(uint64(trafficIn)),
		TrafficOutBps:       fleetui.Given(uint64(trafficOut)),
		PeersEstablished:    fleetui.Given(peers.established),
		PeersDown:           fleetui.Given(peers.down),
		PeersAdminDown:      fleetui.Given(0),
		InterfacesUp:        fleetui.Given(links.up),
		InterfacesDown:      fleetui.Given(links.down),
		InterfacesAdminDown: fleetui.Given(links.adminDown),
	}
}

// seriesGrid is the sample positions of one answer: every multiple of
// interval from first, below end, all offsets from the start.
type seriesGrid struct {
	interval time.Duration
	first    time.Duration
	end      time.Duration
}

// gridFor answers the sample positions inside span, cut to the retention and
// to the snapshot's clock.
func gridFor(snap *snapshot, span fleetui.TimeSpan) seriesGrid {
	newest := snap.now.Sub(snap.start)
	oldest := newest - historyRetention

	from := max(span.From.Sub(snap.start), oldest)
	// A sample taken at the snapshot's own moment is in the answer.
	to := min(span.To.Sub(snap.start), newest+1)

	interval := historyIntervals[len(historyIntervals)-1]
	for _, candidate := range historyIntervals {
		if (to-from)/candidate <= historyPointsMax {
			interval = candidate
			break
		}
	}

	return seriesGrid{interval: interval, first: ceilTo(from, interval), end: to}
}

// seriesRefused is the refusal of a metric a series cannot be made of.
func seriesRefused(metric fleetui.Metric, scope string) error {
	problem := textbuf.New().Str("The history holds no ").Str(metric.String()).Str(" series for ").Str(scope).Str(".").Slice()

	return opererr.New(problem,
		"That metric is not one this kind of chart can draw, so there is no series to answer.",
		"open /fleet/")
}

func sampleHistoryBusyError() error {
	return opererr.Wrap(
		fleetui.HistoryBusyRetryError{Seconds: sampleBusyRetrySeconds},
		fleet.SampleHistoryBusyProblem,
		"The hub already runs two set history queries at once.",
		"wait 3 seconds; the chart asks again by itself",
	)
}

// clampChartBudget bounds the bucket budget requested from the sample source.
func clampChartBudget(maxPoints int) int {
	if maxPoints <= 0 {
		return 300
	}

	return min(maxPoints, fleetui.ReduceBudgetMax)
}

// deviceSeries answers the reduced buckets of one metric of one device inside span.
func deviceSeries(
	snap *snapshot, device string, metric fleetui.Metric, span fleetui.TimeSpan, maxPoints int,
) (fleetui.Series, error) {
	row, err := findRow(device)
	if err != nil {
		return fleetui.Series{}, err
	}
	if _, drawn := figure(row, metric, 0); !drawn {
		return fleetui.Series{}, seriesRefused(metric, "one device")
	}

	grid := gridFor(snap, span)
	points := make([]fleetui.Point, 0, historyPointsMax)

	for offset := grid.first; offset < grid.end; offset += grid.interval {
		if len(points) == historyPointsMax {
			break
		}
		if !reported(row, snap, offset) {
			continue
		}

		value, _ := figure(row, metric, offset)
		points = append(points, fleetui.Point{At: snap.start.Add(offset), Value: value})
	}
	if len(points) == 0 {
		return fleetui.Series{Metric: metric, Interval: grid.interval}, nil
	}

	buckets, err := fleetui.Reduce(points, span, grid.interval, clampChartBudget(maxPoints))
	if err != nil {
		return fleetui.Series{}, err
	}

	return fleetui.Series{Metric: metric, Interval: grid.interval, Buckets: buckets}, nil
}

// matchingSetRows answers the sample devices selected by set.
func matchingSetRows(set fleetui.DeviceSet) []*deviceRow {
	rows := make([]*deviceRow, 0, len(deviceRows))
	for at := range deviceRows {
		row := &deviceRows[at]
		if !rowMatchesSet(row, set) {
			continue
		}
		rows = append(rows, row)
	}

	return rows
}

func rowMatchesSet(row *deviceRow, set fleetui.DeviceSet) bool {
	if set.Version != "" && releaseTable[row.release].version != set.Version {
		return false
	}
	if len(set.Labels) == 0 && len(set.LabelsAbsent) == 0 {
		return true
	}
	labels := labelsOf(row)
	for _, want := range set.Labels {
		if !slices.Contains(labels, want) {
			return false
		}
	}
	for _, absent := range set.LabelsAbsent {
		if slices.ContainsFunc(labels, func(label fleetui.Label) bool { return label.Key == absent }) {
			return false
		}
	}

	return true
}

// setSeries answers one metric reduced over set inside span, counting for each
// period how many devices reported for the whole period, for a part of it, and
// not at all.
func setSeries(
	snap *snapshot, set fleetui.DeviceSet, metric fleetui.Metric, span fleetui.TimeSpan, maxPoints int,
) (fleetui.Series, error) {
	if metric == fleetui.MetricUnspecified {
		return fleetui.Series{}, seriesRefused(metric, "the estate")
	}

	rows := matchingSetRows(set)
	grid := gridFor(snap, span)
	budget := clampChartBudget(maxPoints)
	buckets, err := fleetui.Reduce(nil, span, grid.interval, budget)
	if err != nil {
		return fleetui.Series{}, err
	}
	if len(rows) == 0 {
		return fleetui.Series{Metric: metric, Interval: grid.interval}, nil
	}

	var raw []fleetui.Point
	if metric != fleetui.MetricDevicesReporting {
		raw = make([]fleetui.Point, 0, historyPointsMax)
	}
	slotEnd := min(grid.end, grid.first+time.Duration(historyPointsMax)*grid.interval)

	for bucketIdx := range buckets {
		bucket := &buckets[bucketIdx]
		fromOffset := bucket.At.Sub(snap.start)
		toOffset := bucket.End.Sub(snap.start)
		firstSlot := max(grid.first, ceilTo(fromOffset, grid.interval))
		endSlot := min(slotEnd, toOffset)

		slotsInBucket := 0
		rowHits := make([]int, len(rows))
		slotReporting := make([]int, 0, 8)

		for offset := firstSlot; offset < endSlot; offset += grid.interval {
			slotsInBucket++
			reporting := 0
			total := 0.0
			for rowIdx, row := range rows {
				if !reported(row, snap, offset) {
					continue
				}
				reporting++
				rowHits[rowIdx]++
				if metric != fleetui.MetricDevicesReporting {
					value, _ := figure(row, metric, offset)
					total += value
				}
			}
			if reporting > 0 {
				slotReporting = append(slotReporting, reporting)
				if metric != fleetui.MetricDevicesReporting {
					raw = append(raw, fleetui.Point{At: snap.start.Add(offset), Value: total})
				}
			}
		}

		whole, part, missing := 0, 0, 0
		for _, hits := range rowHits {
			switch {
			case hits == 0:
				missing++
			case slotsInBucket <= 1 || hits >= slotsInBucket-1:
				whole++
			default:
				part++
			}
		}
		contributors := whole + part
		bucket.Whole, bucket.Part, bucket.Missing = whole, part, missing

		if contributors == 0 {
			continue
		}
		if metric == fleetui.MetricDevicesReporting {
			bucket.HasAverage = true
			bucket.Average = float64(contributors)
			bucket.HasMaximum = false
			continue
		}

		allPresentInEveryActiveSlot := true
		for _, r := range slotReporting {
			if r != contributors {
				allPresentInEveryActiveSlot = false
				break
			}
		}
		bucket.HasMaximum = allPresentInEveryActiveSlot
	}

	if metric != fleetui.MetricDevicesReporting {
		reduced, err := fleetui.Reduce(raw, span, grid.interval, budget)
		if err != nil {
			return fleetui.Series{}, err
		}
		for index := range min(len(buckets), len(reduced)) {
			if reduced[index].Gap() {
				continue
			}
			buckets[index].Samples = reduced[index].Samples
			buckets[index].HasAverage = reduced[index].HasAverage
			buckets[index].Average = reduced[index].Average
			buckets[index].Maximum = reduced[index].Maximum
			if !buckets[index].HasMaximum {
				buckets[index].Maximum = 0
			}
		}
	}

	return fleetui.Series{Metric: metric, Interval: grid.interval, Buckets: buckets}, nil
}

// historyUsage answers how much the history of the sample estate would hold.
func historyUsage(snap *snapshot) fleetui.HistoryUsage {
	usage := fleetui.HistoryUsage{
		Retention: historyRetention,
		CapBytes:  historyCapBytes,
		WholeHub:  true,
		Oldest:    snap.now.Add(-historyRetention),
		Largest:   make([]fleetui.HistoryDeviceUsage, 0, len(deviceRows)),
	}

	for at := range deviceRows {
		row := &deviceRows[at]
		size := roleTable[row.role].historyBytes + 8192*uint64(row.host)

		usage.SizeBytes += size
		usage.Largest = append(usage.Largest, fleetui.HistoryDeviceUsage{Device: row.name, SizeBytes: size})
	}

	slices.SortStableFunc(usage.Largest, func(a, b fleetui.HistoryDeviceUsage) int {
		return cmp.Compare(b.SizeBytes, a.SizeBytes)
	})
	usage.Largest = usage.Largest[:fleetui.HistoryDevicesMax]

	return usage
}
