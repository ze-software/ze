package metrics

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// declareForOwner declares the feature of featureDeclaration under another about
// and owner.
func (f *subjectFixture) declareForOwner(t *testing.T, about, owner string) *Subject {
	t.Helper()
	declaration := featureDeclaration()
	declaration.About = about
	declaration.Owner = owner
	return f.declare(t, declaration)
}

// VALIDATES: AC-16 in the daemon, and AC-3 for one subject: a mark makes each
// object that is on unreadable and keeps the numbers. It reaches every subject
// of the owner and no other.
// PREVENTS: a plugin that died and whose states look healthy.
func TestMarkMakesObjectsUnreadable(t *testing.T) {
	f := newSubjectFixture(t)
	abouts := []string{"dhcp", "dhcpv6", "ospf"}
	subjects := map[string]*Subject{
		"dhcp":   f.declareForOwner(t, "dhcp", "interface"),
		"dhcpv6": f.declareForOwner(t, "dhcpv6", "interface"),
		"ospf":   f.declareForOwner(t, "ospf", "ospf"),
	}
	objects := append(used(UseOn, "wan0"), used(UseDisabled, "lan0")...)
	objects = append(objects, used(UseOff, "lan1")...)
	writeStates := func() {
		for _, about := range abouts {
			subjects[about].SetState(ObjectName{"wan0"}, featurePresent)
		}
	}
	for _, about := range abouts {
		subjects[about].Reconcile(objects)
		startEvents(t, subjects[about], "wan0", 6)
	}
	writeStates()

	check := func(want map[string]string) {
		t.Helper()
		lines := f.scrape(t)
		for _, about := range abouts {
			assert.Equal(t, want[about], stateOf(t, lines, about, "wan0"), about)
			assert.Equal(t, "disabled", stateOf(t, lines, about, "lan0"), about)
			assert.Equal(t, "not-configured", stateOf(t, lines, about, "lan1"), about)
			assert.Equal(t, "6", lines[`ze_interface_events_total{about="`+about+`",interface="wan0",result="started"}`], about)
		}
	}
	check(map[string]string{"dhcp": "present", "dhcpv6": "present", "ospf": "present"})
	subjects["dhcp"].MarkUnreadable()
	check(map[string]string{"dhcp": "unreadable", "dhcpv6": "present", "ospf": "present"})
	writeStates()
	check(map[string]string{"dhcp": "present", "dhcpv6": "present", "ospf": "present"})
	f.set.markUnreadable("interface")
	check(map[string]string{"dhcp": "unreadable", "dhcpv6": "unreadable", "ospf": "present"})
}

// VALIDATES: an owner that is removed takes its objects along, those of a
// listing too, and a listing that it still runs writes nothing.
// PREVENTS: metrics of a plugin that left the configuration.
func TestRemovedOwnerHasNoObjects(t *testing.T) {
	f := newSubjectFixture(t)
	gone := f.declareForOwner(t, "dhcp", "interface")
	stays := f.declareForOwner(t, "ospf", "ospf")
	for _, subject := range []*Subject{gone, stays} {
		subject.Reconcile(used(UseOn, "wan0"))
		subject.AddDevice(ObjectName{"lo"}, UseOn)
	}
	listing := gone.StartListing()
	f.set.removeObjects("interface")
	assert.False(t, listing.Reconcile(used(UseOn, "lo")))
	lines := f.scrape(t)
	for _, name := range []string{"wan0", "lo"} {
		assert.Empty(t, stateOf(t, lines, "dhcp", name))
		assert.Equal(t, "unreadable", stateOf(t, lines, "ospf", name))
	}
	assert.False(t, gone.Complete())
	assert.True(t, stays.Complete())
}

// VALIDATES: AC-25 in the daemon: what was held comes back with its uses,
// states and numbers, and "complete" is what it was. What the process wrote that
// a refused reload had started is gone.
// PREVENTS: a refused reload that leaves the objects of a plugin that is down
// again as if it ran, or that says of it that it has spoken.
func TestHeldObjectsArePutBack(t *testing.T) {
	for _, spoke := range []bool{true, false} {
		f := newSubjectFixture(t)
		subject := f.declare(t, featureDeclaration())
		objects := append(used(UseOn, "wan0"), used(UseDisabled, "lan0")...)
		objects = append(objects, used(UseOff, "lan1")...)
		if spoke {
			subject.Reconcile(objects)
		} else {
			subject.Extend(objects)
		}
		subject.AddDevice(ObjectName{"lo"}, UseOn)
		subject.SetState(ObjectName{"wan0"}, featureMissing)
		startEvents(t, subject, "wan0", 8)
		startEvents(t, subject, "lan0", 9)
		total, ok := subject.RawTotalOf(ObjectName{"wan0"}, "bytes_total", "in")
		require.True(t, ok)
		total.Read(100)
		total.Read(130)
		before := f.scrape(t)
		held := f.set.holdObjects(featureOwner)

		// The reload starts the plugin, which writes, and is then refused.
		subject.Reconcile(used(UseOn, "wan0", "lan2"))
		subject.SetState(ObjectName{"wan0"}, featurePresent)
		startEvents(t, subject, "wan0", 1)
		f.set.removeObjects(featureOwner)
		require.Empty(t, f.scrape(t))

		held.PutBack()
		assert.Equal(t, before, f.scrape(t))
		assert.Equal(t, spoke, subject.Complete())

		// A raw total counts on from its next reading.
		total, ok = subject.RawTotalOf(ObjectName{"wan0"}, "bytes_total", "in")
		require.True(t, ok)
		total.Read(5_000)
		total.Read(5_002)
		assert.Equal(t, "32", f.scrape(t)[bytesIn("wan0")])

		// The parts came back too: a listing takes only the device away.
		require.True(t, subject.StartListing().Reconcile(nil))
		lines := f.scrape(t)
		assert.Empty(t, stateOf(t, lines, featureAbout, "lo"))
		assert.Equal(t, "missing", stateOf(t, lines, featureAbout, "wan0"))
	}
}

// VALIDATES: the exported steps of an owner act on the subjects of the process.
// PREVENTS: a process manager that marks a set of subjects that nobody shows.
func TestOwnerStepsOfTheProcess(t *testing.T) {
	const owner = "metrics-owner-test"
	declaration := featureDeclaration()
	declaration.About = "metrics-owner-test"
	declaration.Owner = owner
	subject := MustDeclareSubject(declaration)
	t.Cleanup(func() {
		// The set of the process outlives this test, and its next run declares
		// the subject again.
		processSubjects.mu.Lock()
		defer processSubjects.mu.Unlock()
		processSubjects.subjects = processSubjects.subjects[:len(processSubjects.subjects)-1]
		clear(processSubjects.names)
	})
	wan0 := ObjectName{"wan0"}
	holds := func() State {
		subject.mu.Lock()
		defer subject.mu.Unlock()
		return subject.objects[wan0].state
	}
	subject.Reconcile(used(UseOn, "wan0"))
	subject.SetState(wan0, featurePresent)
	held := HoldSubjectObjects(owner)
	MarkSubjectsUnreadable(owner)
	assert.Equal(t, featureUnreadable, holds())
	RemoveSubjectObjects(owner)
	assert.False(t, subject.SetState(wan0, featurePresent))
	held.PutBack()
	assert.Equal(t, featurePresent, holds())
}
