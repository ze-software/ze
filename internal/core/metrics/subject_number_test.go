package metrics

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// VALIDATES: AC-29 and AC-31: each row of the table of readings, in the daemon.
// PREVENTS: a counter that jumps to the count of the kernel with the first
// reading, that falls when the kernel sets its count back, or that takes over
// what another card had counted.
func TestRawTotalCountsWhatWasGained(t *testing.T) {
	f := newSubjectFixture(t)
	subject := f.declare(t, featureDeclaration())
	wan0 := ObjectName{"wan0"}
	subject.Reconcile(used(UseOn, "wan0"))
	total, ok := subject.RawTotalOf(wan0, "bytes_total", "in")
	require.True(t, ok)
	read := func(device Device, reading uint64) {
		require.True(t, subject.SetDevice(wan0, device))
		total.Read(reading)
	}
	shown := func() string { return f.scrape(t)[bytesIn("wan0")] }
	assert.Equal(t, "0", shown(), "before the first reading")

	read(2, 10_000)
	assert.Equal(t, "0", shown(), "the first reading is where Ze starts")
	read(2, 10_700)
	assert.Equal(t, "700", shown(), "a higher reading adds the difference")
	read(2, 10_700)
	assert.Equal(t, "700", shown(), "the same reading adds nothing")
	read(2, 50)
	assert.Equal(t, "750", shown(), "a lower reading adds all of it")

	require.True(t, subject.SetDevice(wan0, NoDevice))
	assert.Equal(t, "750", shown(), "a missing device changes nothing")
	read(2, 9_000)
	assert.Equal(t, "750", shown(), "the first reading after the device was missing")
	read(2, 9_001)
	assert.Equal(t, "751", shown())

	read(3, 30_000)
	assert.Equal(t, "751", shown(), "the first reading of another device")
	read(3, 30_009)
	assert.Equal(t, "760", shown())

	lines := f.scrape(t)
	assert.Equal(t, "0", lines[`ze_interface_bytes_total{about="feature",direction="out",interface="wan0"}`], "the other direction")
	assert.False(t, subject.SetDevice(ObjectName{"lan0"}, 2), "an object that is not there")
}

// VALIDATES: each handle changes the line of its own options, also with more
// than one detail.
// PREVENTS: a number that stands under the options of another one.
func TestHandleChangesTheLineOfItsOptions(t *testing.T) {
	f := newSubjectFixture(t)
	declaration := featureDeclaration()
	declaration.Numbers = append(declaration.Numbers, NumberDeclaration{
		Type: "packets_total", Kind: NumberCounter,
		Details: []DetailDeclaration{
			{Label: "type", Options: []string{"hello", "update", "ack"}},
			{Label: "direction", Options: []string{"in", "out"}},
		},
	})
	subject := f.declare(t, declaration)
	wan0 := ObjectName{"wan0"}
	subject.Reconcile(used(UseOn, "wan0"))
	amount := 0.0
	want := make(map[string]string)
	for at, packet := range []string{"hello", "update", "ack"} {
		for way, direction := range []string{"in", "out"} {
			amount++
			packets, ok := subject.CounterOf(wan0, "packets_total", packet, direction)
			require.True(t, ok)
			packets.Add(amount)
			want[`ze_interface_packets_total{about="feature",direction="`+direction+`",interface="wan0",type="`+packet+`"}`] =
				string(rune('1' + at*2 + way))
		}
	}
	held, ok := subject.GaugeOf(wan0, "members")
	require.True(t, ok)
	held.Set(9)
	held.Add(3)
	held.Dec()
	held.Inc()
	held.Add(-5)
	want[members("wan0")] = "7"

	lines := f.scrape(t)
	for line, value := range want {
		assert.Equal(t, value, lines[line], line)
	}
	assert.Equal(t, "0", lines[eventsStarted("wan0")])

	assert.Contains(t, panicText(t, func() {
		packets, _ := subject.CounterOf(wan0, "packets_total", "ack", "in")
		packets.Add(-1)
	}), "a counter of a subject is made lower")
}

// VALIDATES: the handle of an object that left, or whose use went off, does
// nothing, also after the object came back.
// PREVENTS: a late count that brings the object back, or that lands in the new
// object of the same name.
func TestHandleOfARemovedObjectDoesNothing(t *testing.T) {
	for name, without := range map[string][]ObjectUse{
		"the object left": nil,
		"the use is off":  used(UseOff, "wan0"),
	} {
		t.Run(name, func(t *testing.T) {
			f := newSubjectFixture(t)
			subject := f.declare(t, featureDeclaration())
			wan0 := ObjectName{"wan0"}
			subject.Reconcile(used(UseOn, "wan0"))
			events, ok := subject.CounterOf(wan0, "events_total", "started")
			require.True(t, ok)
			total, ok := subject.RawTotalOf(wan0, "bytes_total", "in")
			require.True(t, ok)
			held, ok := subject.GaugeOf(wan0, "members")
			require.True(t, ok)
			total.Read(1)
			write := func() {
				events.Add(5)
				total.Read(1_000)
				held.Set(5)
			}

			subject.Reconcile(without)
			write()
			assert.Zero(t, numberLines(f.scrape(t), "wan0"))

			// A handle that is taken now says that there is no number, and is
			// safe to use.
			events2, ok := subject.CounterOf(wan0, "events_total", "started")
			assert.False(t, ok)
			events2.Inc()
			total2, ok := subject.RawTotalOf(wan0, "bytes_total", "in")
			assert.False(t, ok)
			total2.Read(1)
			held2, ok := subject.GaugeOf(wan0, "members")
			assert.False(t, ok)
			held2.Set(1)

			subject.Reconcile(used(UseOn, "wan0"))
			write()
			lines := f.scrape(t)
			assert.Equal(t, "0", lines[eventsStarted("wan0")])
			assert.Equal(t, "0", lines[bytesIn("wan0")])
			assert.Equal(t, "0", lines[members("wan0")])
		})
	}
}

// VALIDATES: a number that the subject did not declare is a defect of Ze.
// PREVENTS: a count that goes nowhere because of a wrong word.
func TestUndeclaredNumberPanics(t *testing.T) {
	f := newSubjectFixture(t)
	subject := f.declare(t, featureDeclaration())
	wan0 := ObjectName{"wan0"}
	for want, ask := range map[string]func(){
		"there is no number \"frames_total\"":             func() { subject.CounterOf(wan0, "frames_total") },
		"is a raw total and is asked for as a counter":    func() { subject.CounterOf(wan0, "bytes_total", "in") },
		"has no option \"up\"":                            func() { subject.RawTotalOf(wan0, "bytes_total", "up") },
		"is asked for without one option for each detail": func() { subject.RawTotalOf(wan0, "bytes_total") },
		"is a gauge and is asked for as a raw total":      func() { subject.RawTotalOf(wan0, "members") },
		"is a counter and is asked for as a gauge: subject \"feature\" of target \"interface\"": func() {
			subject.GaugeOf(wan0, "events_total", "started")
		},
	} {
		assert.Contains(t, panicText(t, ask), want)
	}
}
