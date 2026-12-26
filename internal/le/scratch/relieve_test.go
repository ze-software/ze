package scratch

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

// TestRelieveStopsAtTheFirstStepThatIsEnough proves the order of the steps and
// when each runs.
//
// VALIDATES: a device with room runs no step; each step runs only while the
// device is still short after the one before it; a full empty refused for a
// running build exits 0 and says it will be tried again, while one refused
// because the process table could not be read exits 1 and never says the caches
// are gone; caches too small to matter are left alone, and a failed step 2 rules
// nothing out; under 20G free, a refusal for a running build is
// followed by the urgent removal of exactly what is missing; a device still short after every step exits 1; a failed reading stops the relief.
// PREVENTS: a schedule emptying a cache that a cheaper step had already made
// room beside, and a relief that ran out of things to remove reading as done.
func TestRelieveStopsAtTheFirstStepThatIsEnough(t *testing.T) {
	const below = 30 << 30
	busy := CleanReport{Refusal: "a build runs", Users: []CacheUser{{PID: 7, Command: "go build"}}}
	blind := CleanReport{Refusal: "the process table could not be read"}
	for _, tc := range []struct {
		name   string
		free   []uint64 // one reading in GiB each time the device is read
		young  int64    // what step 2 keeps in the caches, in GiB
		failed bool     // step 2 fails
		empty  CleanReport
		steps  []string
		code   int
		short  string
		need   int64 // what the urgent step is asked for, in GiB
	}{
		{name: "room", free: []uint64{30}},
		{name: "the trim is enough", free: []uint64{29, 30}, steps: []string{"trim"}},
		{name: "old entries are enough", free: []uint64{5, 10, 31}, steps: []string{"trim", "old"}},
		{name: "the empty is enough", free: []uint64{5, 6, 7, 40}, young: 23, steps: []string{"trim", "old", everythingMode}},
		{name: "a build runs", free: []uint64{20, 20, 20}, young: 33, empty: busy, steps: []string{"trim", "old", everythingMode}, short: "next run"},
		{name: "a build runs and the disk is almost full", free: []uint64{20, 20, 19, 31}, young: 33, empty: busy, steps: []string{"trim", "old", everythingMode, "urgent"}, need: 11},
		{name: "still short after the urgent step", free: []uint64{20, 20, 19, 25}, young: 33, empty: busy, steps: []string{"trim", "old", everythingMode, "urgent"}, need: 11, short: "next run"},
		{name: "processes unreadable", free: []uint64{5, 6, 7, 7}, young: 33, empty: blind, steps: []string{"trim", "old", everythingMode}, code: 1, short: "not all emptied"},
		{name: "nothing left", free: []uint64{5, 6, 7, 15}, young: 8, steps: []string{"trim", "old", everythingMode}, code: 1, short: "nothing left"},
		{name: "caches too small to matter", free: []uint64{5, 6, 7}, young: 6, steps: []string{"trim", "old"}, code: 1, short: "too little"},
		{name: "a failed step 2 sizes nothing", free: []uint64{5, 6, 7, 31}, failed: true, steps: []string{"trim", "old", everythingMode}, code: 1},
		{name: "device unreadable", code: 1},
		{name: "device unreadable after the trim", free: []uint64{5}, steps: []string{"trim"}, code: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			readings := tc.free
			var steps []string
			report, code := relieve("/cache", below, reliefPass{
				free: func(string) (uint64, error) {
					if len(readings) == 0 {
						return 0, errors.New("statfs failed")
					}
					reading := readings[0]
					readings = readings[1:]
					return reading << 30, nil
				},
				trim: func() (trimReport, int) {
					steps = append(steps, "trim")
					return trimReport{}, 0
				},
				clean: func(mode cleanMode) (CleanReport, int) {
					if mode == cleanEverything {
						steps = append(steps, everythingMode)
						return tc.empty, tc.empty.verdict()
					}
					steps = append(steps, "old")
					kept := CleanReport{Caches: []CacheClean{{Name: checkoutCache, KeptYoung: tc.young << 30}}}
					if tc.failed {
						kept.Caches[0].Error = "walk failed"
					}
					return kept, kept.verdict()
				},
				urgent: func(need int64) UrgentTrim {
					steps = append(steps, "urgent")
					if need != tc.need<<30 {
						t.Errorf("asked to remove %d bytes, want %d GiB", need, tc.need)
					}
					return UrgentTrim{}
				},
			})
			if !slices.Equal(steps, tc.steps) {
				t.Errorf("steps = %v, want %v", steps, tc.steps)
			}
			if code != tc.code {
				t.Errorf("exit = %d, want %d: %s", code, tc.code, report.Text())
			}
			if tc.short == "" && report.Short != "" {
				t.Errorf("short = %q, want none", report.Short)
			}
			if !strings.Contains(report.Text(), tc.short) {
				t.Errorf("text does not say %q:\n%s", tc.short, report.Text())
			}
		})
	}
}
