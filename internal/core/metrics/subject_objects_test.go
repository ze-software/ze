package metrics

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// featureNumbers is how many lines the numbers of featureDeclaration have.
const featureNumbers = 5

// VALIDATES: AC-7 and AC-8: each row of the table of uses, for Extend and for
// Reconcile: the state and the numbers of an object after the step.
// PREVENTS: a commit that sets the state or the counters of an object back that
// it did not change, or that leaves numbers of a feature that is off.
func TestReconcileFollowsTheUse(t *testing.T) {
	const gone = ""
	for _, tc := range []struct {
		name          string
		before        Use // UseUnspecified: the object is new
		after         Use // UseUnspecified: the object is not in the list
		state         string
		events        string // of a counter that was 7 before, "" for no numbers
		reconcileOnly bool
	}{
		{"new off", UseUnspecified, UseOff, "not-configured", "", false},
		{"new disabled", UseUnspecified, UseDisabled, "disabled", "0", false},
		{"new on", UseUnspecified, UseOn, "unreadable", "0", false},
		{"stays off", UseOff, UseOff, "not-configured", "", false},
		{"stays disabled", UseDisabled, UseDisabled, "disabled", "7", false},
		{"stays on", UseOn, UseOn, "present", "7", false},
		{"off to on", UseOff, UseOn, "unreadable", "0", false},
		{"off to disabled", UseOff, UseDisabled, "disabled", "0", false},
		{"disabled to on", UseDisabled, UseOn, "unreadable", "7", false},
		{"on to disabled", UseOn, UseDisabled, "disabled", "7", true},
		{"on to off", UseOn, UseOff, "not-configured", "", true},
		{"disabled to off", UseDisabled, UseOff, "not-configured", "", true},
		{"off and not in the list", UseOff, UseUnspecified, gone, "", true},
		{"disabled and not in the list", UseDisabled, UseUnspecified, gone, "", true},
		{"on and not in the list", UseOn, UseUnspecified, gone, "", true},
	} {
		steps := map[string]func(*Subject, []ObjectUse){"Reconcile": (*Subject).Reconcile}
		if !tc.reconcileOnly {
			steps["Extend"] = (*Subject).Extend
		}
		for step, run := range steps {
			t.Run(tc.name+" by "+step, func(t *testing.T) {
				f := newSubjectFixture(t)
				subject := f.declare(t, featureDeclaration())
				if tc.before != UseUnspecified {
					subject.Reconcile(used(tc.before, "wan0"))
					require.True(t, subject.SetState(ObjectName{"wan0"}, featurePresent))
				}
				if tc.before > UseOff {
					startEvents(t, subject, "wan0", 7)
				}
				var wanted []ObjectUse
				if tc.after != UseUnspecified {
					wanted = used(tc.after, "wan0")
				}
				run(subject, wanted)

				lines := f.scrape(t)
				assert.Equal(t, tc.state, stateOf(t, lines, featureAbout, "wan0"))
				assert.Equal(t, tc.events, lines[eventsStarted("wan0")])
				numbers := 0
				if tc.events != "" {
					numbers = featureNumbers
				}
				assert.Equal(t, numbers, numberLines(lines, "wan0"))
			})
		}
	}
}

// VALIDATES: AC-23: Extend with a shorter list and with a lower use changes
// nothing of what was there.
// PREVENTS: an object that goes, or stops to count, while another plugin can
// still refuse the commit.
func TestExtendTakesNothingAway(t *testing.T) {
	f := newSubjectFixture(t)
	subject := f.declare(t, featureDeclaration())
	subject.Reconcile(used(UseOn, "wan0", "lan0"))
	subject.SetState(ObjectName{"wan0"}, featurePresent)
	subject.SetState(ObjectName{"lan0"}, featureMissing)
	startEvents(t, subject, "wan0", 3)
	startEvents(t, subject, "lan0", 4)

	subject.Extend(append(used(UseOff, "wan0"), used(UseOn, "lan1")...))
	lines := f.scrape(t)
	assert.Equal(t, "present", stateOf(t, lines, featureAbout, "wan0"))
	assert.Equal(t, "3", lines[eventsStarted("wan0")])
	assert.Equal(t, "missing", stateOf(t, lines, featureAbout, "lan0"))
	assert.Equal(t, "4", lines[eventsStarted("lan0")])
	assert.Equal(t, "0", lines[bytesIn("lan0")], "a number that was never read is there")
	assert.Equal(t, "unreadable", stateOf(t, lines, featureAbout, "lan1"))

	// The commit was refused: what it had added goes, and the rest never left.
	subject.Reconcile(used(UseOn, "wan0", "lan0"))
	lines = f.scrape(t)
	assert.Equal(t, "3", lines[eventsStarted("wan0")])
	assert.Equal(t, "4", lines[eventsStarted("lan0")])
	assert.Empty(t, stateOf(t, lines, featureAbout, "lan1"))
}

// VALIDATES: AC-30 in the daemon: the first Reconcile says that a subject is
// complete, also with no object, and it stays so when the owner dies.
// PREVENTS: an owner with no object that looks like one that has not spoken yet.
func TestFirstReconcileIsComplete(t *testing.T) {
	f := newSubjectFixture(t)
	subject := f.declare(t, featureDeclaration())
	assert.False(t, subject.Complete())

	subject.Extend(used(UseOn, "wan0"))
	assert.False(t, subject.Complete(), "Extend says it")
	subject.AddDevice(ObjectName{"lo"}, UseOn)
	assert.False(t, subject.Complete(), "a link event says it")
	require.True(t, subject.StartListing().Reconcile(used(UseOn, "lo")))
	assert.False(t, subject.Complete(), "a listing says it")

	subject.Reconcile(nil)
	assert.True(t, subject.Complete())
	f.set.markUnreadable(featureOwner)
	assert.True(t, subject.Complete(), "it goes when the owner dies")
	f.set.removeObjects(featureOwner)
	assert.False(t, subject.Complete(), "it stays when the owner is removed")
}

// VALIDATES: AC-12 and AC-7: an object stays as long as the configuration or a
// listing has it, and its use is the higher one of the two.
// PREVENTS: a listing that takes a configured interface away when its card is
// missing, and a commit that takes a device away.
func TestObjectStaysWhileOnePartHasIt(t *testing.T) {
	f := newSubjectFixture(t)
	subject := f.declare(t, featureDeclaration())
	state := func() string { return stateOf(t, f.scrape(t), featureAbout, "wan0") }

	subject.Reconcile(used(UseOn, "wan0"))
	subject.SetState(ObjectName{"wan0"}, featurePresent)
	require.True(t, subject.StartListing().Reconcile(nil))
	assert.Equal(t, "present", state(), "a listing without the device took it away")

	require.True(t, subject.StartListing().Reconcile(used(UseDisabled, "wan0")))
	assert.Equal(t, "present", state(), "the lower use of the device won")
	subject.Reconcile(nil)
	assert.Equal(t, "disabled", state(), "a commit took the device away")

	subject.Reconcile(used(UseOff, "wan0"))
	assert.Equal(t, "disabled", state(), "the lower use of the configuration won")
	require.True(t, subject.StartListing().Reconcile(nil))
	assert.Equal(t, "not-configured", state())
	subject.Reconcile(nil)
	assert.Empty(t, state())
}

// VALIDATES: a listing that began before a commit, before a link event added a
// device, or before the owner was removed, changes nothing and says so.
// PREVENTS: the device of an old configuration that appears after the commit,
// and a new device that goes again at once.
func TestListingFromBeforeAChangeChangesNothing(t *testing.T) {
	for name, change := range map[string]func(*Subject){
		"Extend":                       func(s *Subject) { s.Extend(used(UseOn, "wan0")) },
		"Reconcile":                    func(s *Subject) { s.Reconcile(used(UseOn, "wan0")) },
		"AddDevice":                    func(s *Subject) { s.AddDevice(ObjectName{"wan0"}, UseOn) },
		"Reconcile the same as before": func(s *Subject) { s.Reconcile(nil) },
	} {
		t.Run(name, func(t *testing.T) {
			f := newSubjectFixture(t)
			subject := f.declare(t, featureDeclaration())
			listing := subject.StartListing()
			change(subject)
			before := f.scrape(t)
			assert.False(t, listing.Reconcile(used(UseOn, "eth0")))
			assert.Equal(t, before, f.scrape(t))

			assert.True(t, subject.StartListing().Reconcile(used(UseOn, "eth0")), "the next listing is refused too")
			assert.Equal(t, "unreadable", stateOf(t, f.scrape(t), featureAbout, "eth0"))
		})
	}

	t.Run("a device that was there already", func(t *testing.T) {
		f := newSubjectFixture(t)
		subject := f.declare(t, featureDeclaration())
		subject.AddDevice(ObjectName{"eth0"}, UseOn)
		listing := subject.StartListing()
		subject.AddDevice(ObjectName{"eth0"}, UseOn)
		assert.True(t, listing.Reconcile(used(UseOn, "eth0")))
	})
}

// VALIDATES: AC-4: when the time of trust has passed since the last listing that
// worked, each object that is on is unreadable. One that is off or disabled
// keeps its state, and the numbers keep their last value.
// PREVENTS: a listing that hangs and leaves every interface looking healthy.
func TestStaleReadingIsUnreadable(t *testing.T) {
	const freshFor = 5 * time.Second
	f := newSubjectFixture(t)
	declaration := featureDeclaration()
	declaration.FreshFor = freshFor
	subject := f.declare(t, declaration)
	objects := append(used(UseOn, "wan0"), used(UseDisabled, "lan0")...)
	subject.Reconcile(append(objects, used(UseOff, "lan1")...))
	poll := func() {
		require.True(t, subject.StartListing().Reconcile(nil))
	}
	poll()
	subject.SetState(ObjectName{"wan0"}, featurePresent)
	startEvents(t, subject, "wan0", 3)

	f.clock.advance(freshFor - time.Nanosecond)
	assert.Equal(t, "present", stateOf(t, f.scrape(t), featureAbout, "wan0"))
	f.clock.advance(time.Nanosecond)
	lines := f.scrape(t)
	assert.Equal(t, "unreadable", stateOf(t, lines, featureAbout, "wan0"))
	assert.Equal(t, "3", lines[eventsStarted("wan0")])
	assert.Equal(t, "disabled", stateOf(t, lines, featureAbout, "lan0"))
	assert.Equal(t, "not-configured", stateOf(t, lines, featureAbout, "lan1"))

	// The listing works again. Until the owner has read the state, the one from
	// before the gap does not come back.
	poll()
	assert.Equal(t, "unreadable", stateOf(t, f.scrape(t), featureAbout, "wan0"))
	subject.SetState(ObjectName{"wan0"}, featurePresent)
	assert.Equal(t, "present", stateOf(t, f.scrape(t), featureAbout, "wan0"))

	// A listing that wrote nothing is none that worked.
	listing := subject.StartListing()
	subject.AddDevice(ObjectName{"eth0"}, UseOn)
	f.clock.advance(freshFor)
	require.False(t, listing.Reconcile(nil))
	assert.Equal(t, "unreadable", stateOf(t, f.scrape(t), featureAbout, "wan0"))
}

// VALIDATES: a use that the subject has no state for, and an object that its
// labels cannot name, are refused as defects of Ze.
// PREVENTS: an object with no state at 1, or two objects with the same lines.
func TestObjectOutsideTheDeclarationPanics(t *testing.T) {
	f := newSubjectFixture(t)
	declaration := featureDeclaration()
	declaration.States = []string{"present", "unreadable"}
	subject := f.declare(t, declaration)
	for want, object := range map[string]ObjectUse{
		"there is no state not-configured": {Name: ObjectName{"wan0"}, Use: UseOff},
		"there is no state disabled":       {Name: ObjectName{"wan0"}, Use: UseDisabled},
		"an object has no use":             {Name: ObjectName{"wan0"}},
		"an object has an unknown use":     {Name: ObjectName{"wan0"}, Use: UseOn + 1},
		"no value for its first label":     {Name: ObjectName{"", "100"}, Use: UseOn},
		"more values than there are":       {Name: ObjectName{"wan0", "100", "ipv4"}, Use: UseOn},
	} {
		for step, run := range map[string]func(){
			"Extend":    func() { subject.Extend([]ObjectUse{object}) },
			"Reconcile": func() { subject.Reconcile([]ObjectUse{object}) },
			"AddDevice": func() { subject.AddDevice(object.Name, object.Use) },
			"Listing":   func() { subject.StartListing().Reconcile([]ObjectUse{object}) },
		} {
			text := panicText(t, run)
			assert.Contains(t, text, want, step)
			assert.Contains(t, text, "subject \"feature\" of target \"interface\"", step)
		}
	}
	assert.Empty(t, f.scrape(t))
}

// VALIDATES: the boundary of the place of a state: 0 and the last one are
// accepted, and -1 and the number of states are not. The two states that the
// use of an object gives cannot be set.
// PREVENTS: an object with no state at 1, and one that says "disabled" while
// its configuration is on.
func TestStateOutsideTheListPanics(t *testing.T) {
	f := newSubjectFixture(t)
	subject := f.declare(t, featureDeclaration())
	subject.Reconcile(used(UseOn, "wan0"))
	wan0 := ObjectName{"wan0"}
	assert.True(t, subject.SetState(wan0, 0))
	assert.Equal(t, "present", stateOf(t, f.scrape(t), featureAbout, "wan0"))
	assert.True(t, subject.SetState(wan0, featureUnreadable))
	assert.Equal(t, "unreadable", stateOf(t, f.scrape(t), featureAbout, "wan0"))

	for state, want := range map[State]string{
		-1:                    "is below 0",
		featureUnreadable + 1: "is after the last state",
		featureNotConfigured:  "the state not-configured is set",
		featureDisabled:       "the state disabled is set",
	} {
		assert.Contains(t, panicText(t, func() { subject.SetState(wan0, state) }), want)
	}
	assert.Equal(t, "unreadable", stateOf(t, f.scrape(t), featureAbout, "wan0"))
}

// VALIDATES: the state of an object that is off or disabled comes from the
// configuration, and a late answer about an object that left is refused.
// PREVENTS: a listing that makes a disabled interface "present".
func TestSetStateFollowsTheUse(t *testing.T) {
	f := newSubjectFixture(t)
	subject := f.declare(t, featureDeclaration())
	subject.Reconcile(append(used(UseDisabled, "lan0"), used(UseOff, "lan1")...))
	assert.True(t, subject.SetState(ObjectName{"lan0"}, featurePresent))
	assert.True(t, subject.SetState(ObjectName{"lan1"}, featurePresent))
	assert.False(t, subject.SetState(ObjectName{"wan0"}, featurePresent))
	lines := f.scrape(t)
	assert.Equal(t, "disabled", stateOf(t, lines, featureAbout, "lan0"))
	assert.Equal(t, "not-configured", stateOf(t, lines, featureAbout, "lan1"))
	assert.Empty(t, stateOf(t, lines, featureAbout, "wan0"))
}

// VALIDATES: AC-22: a change of a state or of a number allocates nothing, and a
// number changes without the lock of the subject (R-3).
// PREVENTS: garbage for each packet that a feature counts, and a count that
// waits for a scrape.
func TestSetStateDoesNotAllocate(t *testing.T) {
	f := newSubjectFixture(t)
	subject := f.declare(t, featureDeclaration())
	name := ObjectName{"wan0", "100"}
	subject.Reconcile([]ObjectUse{{Name: name, Use: UseOn}})
	events, ok := subject.CounterOf(name, "events_total", "started")
	require.True(t, ok)
	total, ok := subject.RawTotalOf(name, "bytes_total", "in")
	require.True(t, ok)
	held, ok := subject.GaugeOf(name, "members")
	require.True(t, ok)

	assert.Zero(t, testing.AllocsPerRun(100, func() {
		subject.SetState(name, featurePresent)
		subject.SetState(name, featureMissing)
		subject.SetDevice(name, 2)
	}))

	// A number that took the lock would wait here for ever.
	subject.mu.Lock()
	defer subject.mu.Unlock()
	reading := uint64(0)
	assert.Zero(t, testing.AllocsPerRun(100, func() {
		reading += 10
		total.Read(reading)
		events.Inc()
		held.Set(3)
	}))
}
