// Design: docs/plugin-development/metrics.md — numbers of a subject, and raw totals that can be set back
// Overview: subject.go — the subject and its objects

package metrics

import (
	"math"
	"slices"
	"sync"
	"sync/atomic"
)

// Device tells one device from another behind the same object, such as the
// index that the kernel gave an interface. It MUST be another value when
// another device takes the place, and the same value for as long as it is the
// same one. Where an index can be 0, as in VPP, the owner adds 1.
type Device uint64

// NoDevice says that the device of an object is missing.
const NoDevice Device = 0

// cell holds one number of one object. A handle writes it with no lock of the
// subject. When the object leaves or its use goes off, the subject drops its
// cells, so what a late handle writes is in no scrape.
type cell struct {
	value atomic.Uint64 // math.Float64bits of the number

	// Only for a raw total: the last reading, and the start of the object that
	// it belongs to.
	readMu sync.Mutex
	start  uint64
	last   uint64
}

func (c *cell) load() float64 { return math.Float64frombits(c.value.Load()) }

func (c *cell) store(value float64) { c.value.Store(math.Float64bits(value)) }

func (c *cell) add(amount float64) {
	// It ends when no other writer came between the two steps.
	for {
		before := c.value.Load()
		after := math.Float64bits(math.Float64frombits(before) + amount)
		if c.value.CompareAndSwap(before, after) {
			return
		}
	}
}

// subjectCounter is the handle of a counter.
type subjectCounter struct{ cell *cell }

func (c subjectCounter) Inc() { c.cell.add(1) }

// Add panics for an amount below 0, as a counter of the Prometheus client does.
func (c subjectCounter) Add(amount float64) {
	if amount >= 0 {
		c.cell.add(amount)
		return
	}
	panic("BUG: metrics: a counter of a subject is made lower")
}

// subjectGauge is the handle of a gauge.
type subjectGauge struct{ cell *cell }

func (g subjectGauge) Set(value float64)  { g.cell.store(value) }
func (g subjectGauge) Inc()               { g.cell.add(1) }
func (g subjectGauge) Dec()               { g.cell.add(-1) }
func (g subjectGauge) Add(amount float64) { g.cell.add(amount) }

// RawTotal is the handle of a raw total: a count of the kernel or of VPP, which
// can set it back. The scrape shows what Ze has seen it gain, so the number is
// there at 0 before the first reading and never falls. The zero value does
// nothing. Safe for concurrent use, and the readings of one total MUST come in
// the order in which they were made.
type RawTotal struct {
	cell  *cell
	start *atomic.Uint64
}

// Read takes one reading of the count.
//
// The first reading of an object, and the first after Subject.SetDevice named
// another device or none, adds nothing: Ze counts from there. A later one adds
// the difference. One that is lower than the last adds all of it, because the
// count began again at 0.
func (t RawTotal) Read(reading uint64) {
	if t.cell == nil {
		return
	}
	t.cell.readMu.Lock()
	defer t.cell.readMu.Unlock()
	last := t.cell.last
	t.cell.last = reading
	start := t.start.Load()
	if t.cell.start != start {
		t.cell.start = start
		return
	}
	if reading < last {
		t.cell.add(float64(reading))
		return
	}
	t.cell.add(float64(reading - last))
}

// SetDevice says from which device the next readings of the raw totals of an
// object come. An owner MUST call it before the readings of each listing, with
// NoDevice when the listing does not have the device. It answers false when the
// object is not there.
func (s *Subject) SetDevice(name ObjectName, device Device) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	o := s.objects[name.printable()]
	if o == nil {
		return false
	}
	if o.device != device {
		o.device = device
		o.start.Add(1)
	}
	return true
}

// CounterOf returns the handle of a counter of one object. options are the values
// of its details, in the order of the declaration. An owner takes a handle once
// and keeps it. It MUST take it again after a step that can have removed the
// object or turned its use off, because the old one then does nothing.
//
// It answers false when the object is not there or is off, so it has no
// numbers. The handle then does nothing. A number that the subject did not
// declare is a defect of Ze and panics.
func (s *Subject) CounterOf(name ObjectName, numberType string, options ...string) (Counter, bool) {
	c, _ := s.cellOf(name, s.cellPlace(NumberCounter, numberType, options))
	if c == nil {
		return nopCounter{}, false
	}
	return subjectCounter{cell: c}, true
}

// GaugeOf returns the handle of a gauge of one object, as CounterOf does.
func (s *Subject) GaugeOf(name ObjectName, numberType string, options ...string) (Gauge, bool) {
	c, _ := s.cellOf(name, s.cellPlace(NumberGauge, numberType, options))
	if c == nil {
		return nopGauge{}, false
	}
	return subjectGauge{cell: c}, true
}

// RawTotalOf returns the handle of a raw total of one object, as CounterOf does.
func (s *Subject) RawTotalOf(name ObjectName, numberType string, options ...string) (RawTotal, bool) {
	c, start := s.cellOf(name, s.cellPlace(NumberRawTotal, numberType, options))
	if c == nil {
		return RawTotal{}, false
	}
	return RawTotal{cell: c, start: start}, true
}

// cellOf returns the cell of an object at a place, and the start of the object.
// The cell is nil when the object is not there or has no numbers.
func (s *Subject) cellOf(name ObjectName, place int) (*cell, *atomic.Uint64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	o := s.objects[name.printable()]
	if o == nil {
		return nil, nil
	}
	if o.cells == nil {
		return nil, nil
	}
	return &o.cells[place], &o.start
}

// cellPlace returns the place of a number with its options among the cells of
// an object, in the order of detailChoices.
func (s *Subject) cellPlace(kind NumberKind, numberType string, options []string) int {
	for i := range s.numbers {
		number := &s.numbers[i]
		if number.Type != numberType {
			continue
		}
		if number.Kind != kind {
			panic("BUG: metrics: the number \"" + numberType + "\" is a " + number.Kind.String() +
				" and is asked for as a " + kind.String() + ": " + s.title())
		}
		if len(options) != len(number.Details) {
			panic("BUG: metrics: the number \"" + numberType + "\" is asked for without one option for each detail: " + s.title())
		}
		place := 0
		for at, option := range options {
			choices := number.Details[at].Options
			chosen := slices.Index(choices, option)
			if chosen < 0 {
				panic("BUG: metrics: the number \"" + numberType + "\" has no option \"" + option + "\": " + s.title())
			}
			place = place*len(choices) + chosen
		}
		return number.first + place
	}
	panic("BUG: metrics: there is no number \"" + numberType + "\": " + s.title())
}
