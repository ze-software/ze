// Design: docs/architecture/fleet-interface.md -- the last sample each device reported
// Overview: facts.go -- asks a command for every device or for one, and reads its rows
// Related: register.go -- registers the part
//
// The row is the public JSON contract of show fleet sample latest. A sample
// carries only the figures the device measured, so a figure the row lacks is
// left alone and reads as not reported. It is never 0.

package estate

import (
	"context"
	"fmt"
	"math"
	"time"

	"github.com/ze-software/ze/internal/component/web/fleetui"
	"github.com/ze-software/ze/pkg/fleet"
)

// samplesCommand is the command the part runs.
const samplesCommand = "show fleet sample latest"

var samples = factQuestion[sampleRow, fleetui.LatestSample]{
	command: samplesCommand, filter: " | limit device ", read: (*sampleRow).fact,
}

// samplesPart is the latest-sample part of a hub (fleetui.LatestSamplePart).
// Safe for concurrent use.
type samplesPart struct{}

// LatestSamples answers the last sample of every declared device the viewer may
// see, by name. A device that sent none is absent.
func (samplesPart) LatestSamples(ctx context.Context) (map[string]fleetui.LatestSample, error) {
	viewer, err := fleetui.ViewerOf(ctx)
	if err != nil {
		return nil, err
	}

	return samples.all(ctx, viewer)
}

// LatestSampleOf answers the last sample of one device. The zero value is a
// device that sent none.
func (samplesPart) LatestSampleOf(ctx context.Context, name string) (fleetui.LatestSample, error) {
	viewer, err := fleetui.ViewerOf(ctx)
	if err != nil {
		return fleetui.LatestSample{}, err
	}

	return samples.of(ctx, viewer, name)
}

// sampleRow is what this package reads of one row of the latest samples. Its
// device-time is not read: a page measures every age on the hub's clock.
type sampleRow struct {
	Device     field[string]      `json:"device"`
	Declared   field[bool]        `json:"declared"`
	HasReport  field[bool]        `json:"has-report"`
	ReceivedAt field[string]      `json:"received-at"`
	Figures    map[string]float64 `json:"figures"`
}

// fact answers the sample the row holds. A device whose release sends no sample
// has no report, though its row can hold a received-at.
func (row *sampleRow) fact() (deviceFact[fleetui.LatestSample], error) {
	none := deviceFact[fleetui.LatestSample]{name: row.Device.value}
	if err := requireKeys(row.Device, rowKey{"declared", row.Declared.held}, rowKey{"has-report", row.HasReport.held}); err != nil {
		return none, err
	}
	if !row.Declared.value {
		return none, nil
	}
	if !row.HasReport.value {
		return none, nil
	}

	received, err := readTime("received-at", row.ReceivedAt.value)
	if err != nil {
		return none, fmt.Errorf("the device %q: %w", none.name, err)
	}
	if received.IsZero() {
		return none, fmt.Errorf("the device %q has a sample and no \"received-at\"", none.name)
	}

	return deviceFact[fleetui.LatestSample]{name: none.name, held: true, value: row.sample(received)}, nil
}

// sample fills the figures the row holds. No sample counts apart what is
// administratively down, so neither of those counts is ever given.
func (row *sampleRow) sample(received time.Time) fleetui.LatestSample {
	return fleetui.LatestSample{
		Reported: true, At: received, StartedAt: row.startedAt(received),

		CPUPercent:        row.figure(fleet.FigureCPUUsed),
		MemoryPercent:     row.share(fleet.FigureMemoryUsed, fleet.FigureMemoryTotal),
		StoragePercent:    row.share(fleet.FigureStorageUsed, fleet.FigureStorageTotal),
		Load:              row.figure(fleet.FigureLoad1m),
		MemoryUsedBytes:   row.whole(fleet.FigureMemoryUsed),
		MemoryTotalBytes:  row.whole(fleet.FigureMemoryTotal),
		StorageUsedBytes:  row.whole(fleet.FigureStorageUsed),
		StorageTotalBytes: row.whole(fleet.FigureStorageTotal),
		TrafficInBps:      row.whole(fleet.FigureTrafficIn),
		TrafficOutBps:     row.whole(fleet.FigureTrafficOut),

		PeersEstablished: row.count(fleet.FigureBGPPeersEstablished),
		PeersDown:        row.rest(fleet.FigureBGPPeersConfigured, fleet.FigureBGPPeersEstablished),
		InterfacesUp:     row.count(fleet.FigureInterfacesUp),
		InterfacesDown:   row.rest(fleet.FigureInterfacesConfigured, fleet.FigureInterfacesUp),
	}
}

// measured answers value when the sample carries it. Every figure the sample lacks
// goes through here, so none is ever answered as 0.
func measured[T any](value T, held bool) fleetui.Fact[T] {
	// refuse-by-default: guards measured -- the zero Fact of a figure the sample lacks is "not reported", which every page writes in words
	if !held {
		return fleetui.Fact[T]{}
	}

	return fleetui.Given(value)
}

// figure answers one figure as the device measured it.
func (row *sampleRow) figure(name string) fleetui.Fact[float64] {
	value, held := row.Figures[name]

	return measured(value, held)
}

// share answers how much of the figure total the figure used is, in percent. It
// is not reported without both, or when the total is 0.
func (row *sampleRow) share(used, total string) fleetui.Fact[float64] {
	pct, known := row.sharePercent(used, total)

	return measured(pct, known)
}

func (row *sampleRow) sharePercent(used, total string) (float64, bool) {
	part, partHeld := row.Figures[used]
	if !partHeld {
		return 0, false
	}
	// A total the sample lacks reads 0 here, and nothing is a share of 0.
	ratio, known := fleet.SampleRatioValue(part, row.Figures[total])
	if !known {
		return 0, false
	}

	return ratio * 100, true
}

// The first values a uint64, an int32 and a time.Duration of whole seconds do
// not hold. A device can send any finite figure, so a larger one is not
// reported: it is no measurement, and one device must not hide the others.
const (
	wholeEnd   = float64(1 << 64)
	countEnd   = float64(1 << 31)
	secondsEnd = float64(math.MaxInt64 / int64(time.Second))
)

// inRange answers a figure from 0 up to end, end excluded, and whether the sample
// carries one. The figure means nothing when it does not.
func (row *sampleRow) inRange(name string, end float64) (figure float64, held bool) {
	value, held := row.Figures[name]
	if !held {
		return 0, false
	}
	if math.IsNaN(value) {
		return 0, false
	}
	if value < 0 {
		return 0, false
	}
	if value >= end {
		return 0, false
	}

	return value, true
}

// whole answers a figure of bytes or of bits a second.
func (row *sampleRow) whole(name string) fleetui.Fact[uint64] {
	value, held := row.inRange(name, wholeEnd)

	return measured(uint64(value), held)
}

// count answers a figure that counts peers or interfaces.
func (row *sampleRow) count(name string) fleetui.Fact[int] {
	value, held := row.inRange(name, countEnd)

	return measured(int(value), held)
}

// rest answers how many of the figure all are not in the figure working. It is
// not reported without both, or when a device says that more work than it has.
func (row *sampleRow) rest(all, working string) fleetui.Fact[int] {
	diff, known := row.restCount(all, working)

	return measured(diff, known)
}

func (row *sampleRow) restCount(all, working string) (int, bool) {
	total, totalHeld := row.count(all).Value()
	if !totalHeld {
		return 0, false
	}
	up, upHeld := row.count(working).Value()
	if !upHeld {
		return 0, false
	}
	if up > total {
		return 0, false
	}

	return total - up, true
}

// startedAt answers when the host of the device started: its uptime, counted
// back from when the hub received the sample.
func (row *sampleRow) startedAt(received time.Time) fleetui.Fact[time.Time] {
	uptime, held := row.inRange(fleet.FigureUptime, secondsEnd)

	return measured(received.Add(-time.Duration(uptime*float64(time.Second))), held)
}
