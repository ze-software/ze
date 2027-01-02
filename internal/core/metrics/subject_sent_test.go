package metrics

import (
	"math"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	sentBlockName = "probe-block"
	sentAbout     = "probe"
	sentStateName = "ze_interface_state"
	sentCountName = "ze_interface_probes_total"
	sentGaugeName = "ze_interface_delay"
)

var (
	sentStates = []string{"up", "down", "not-configured", "disabled", "unreadable"}
	plenty     = SeriesRoom{Names: 100, Series: 1000, Octets: 10_000}
)

// message applies one message of a process, which MUST be one that may send.
func message(t *testing.T, sender *SubjectSender, room SeriesRoom, apply func(*SubjectBatch)) {
	t.Helper()
	batch, err := sender.Begin(room)
	require.NoError(t, err)
	defer batch.End()
	apply(batch)
}

// declareProbe declares a subject that this program does not have.
func declareProbe(t *testing.T, batch *SubjectBatch) {
	t.Helper()
	require.NoError(t, batch.DeclareStates(sentStateName, sentAbout, []string{"interface"}, sentStates))
	require.NoError(t, batch.DeclareNumber(sentCountName, sentAbout, NumberCounter, []string{"interface", "result"}))
	require.NoError(t, batch.DeclareNumber(sentGaugeName, sentAbout, NumberGauge, []string{"interface"}))
}

func sendProbe(t *testing.T, batch *SubjectBatch, name string, place, probes float64) {
	t.Helper()
	require.NoError(t, batch.Update(sentStateName, sentAbout, []string{name}, place))
	require.NoError(t, batch.Update(sentCountName, sentAbout, []string{name, "ok"}, probes))
	require.NoError(t, batch.Update(sentGaugeName, sentAbout, []string{name}, probes/2))
}

func probesOK(name string) string {
	return `ze_interface_probes_total{about="probe",interface="` + name + `",result="ok"}`
}

// VALIDATES: AC-17 and AC-30 in the daemon: the objects of a dead process stay,
// unreadable, until the next one says "complete". Then what it did not send goes,
// and a number goes on from its value. A subject with no object is complete too.
// PREVENTS: an object that left while its plugin was dead and stays for ever, and
// one that is absent for a moment while the plugin comes back.
//
// MUTATION: let SubjectBatch.Complete keep the objects of another process, or let
// SubjectBatch.SetState drop the numbers of an object that it has.
func TestCompleteRemovesWhatWasNotSent(t *testing.T) {
	f := newSubjectFixture(t)
	first := f.set.newSender(sentBlockName, "")
	message(t, first, plenty, func(b *SubjectBatch) {
		declareProbe(t, b)
		sendProbe(t, b, "wan0", 0, 5)
		sendProbe(t, b, "wan1", 1, 7)
		require.NoError(t, b.Update(sentStateName, sentAbout, []string{"lan0"}, 2))
	})
	subject := f.set.list()[0]
	assert.False(t, subject.Complete())
	lines := f.scrape(t)
	assert.Equal(t, "up", stateOf(t, lines, sentAbout, "wan0"))
	assert.Equal(t, "5", lines[probesOK("wan0")])
	assert.Equal(t, "2.5", lines[`ze_interface_delay{about="probe",interface="wan0"}`])

	f.set.markSentUnreadable(sentBlockName)
	lines = f.scrape(t)
	assert.Equal(t, "unreadable", stateOf(t, lines, sentAbout, "wan0"))
	assert.Equal(t, "unreadable", stateOf(t, lines, sentAbout, "wan1"))
	assert.Equal(t, "not-configured", stateOf(t, lines, sentAbout, "lan0"), "the configuration says it, not the process")
	assert.Equal(t, "5", lines[probesOK("wan0")])

	second := f.set.newSender(sentBlockName, "")
	message(t, second, plenty, func(b *SubjectBatch) {
		declareProbe(t, b)
		sendProbe(t, b, "wan0", 0, 2)
	})
	lines = f.scrape(t)
	assert.Equal(t, "up", stateOf(t, lines, sentAbout, "wan0"))
	assert.Equal(t, "unreadable", stateOf(t, lines, sentAbout, "wan1"), "the process has not said that it is through")
	assert.False(t, subject.Complete())

	message(t, second, plenty, func(b *SubjectBatch) { require.NoError(t, b.Complete("interface", sentAbout)) })
	lines = f.scrape(t)
	assert.Empty(t, stateOf(t, lines, sentAbout, "wan1"))
	assert.Empty(t, stateOf(t, lines, sentAbout, "lan0"))
	assert.Equal(t, "7", lines[probesOK("wan0")])
	assert.True(t, subject.Complete())
	assert.Equal(t, SeriesUse{Names: 3, Series: 3, Octets: 3*len("wan0") + len("ok")}, second.Use())

	message(t, second, plenty, func(b *SubjectBatch) { require.NoError(t, b.Remove(sentStateName, sentAbout, []string{"wan0"})) })
	assert.Empty(t, f.scrape(t))
	assert.True(t, subject.Complete(), "a subject with no object is complete")
	assert.Equal(t, SeriesUse{Names: 3}, second.Use())
}

// VALIDATES: the place of a state at both ends of the list, and that nothing of a
// message makes the daemon panic.
// PREVENTS: a plugin that stops Ze with one number.
//
// MUTATION: drop one comparison of SubjectBatch.Update.
func TestSentValuesAreNotTrusted(t *testing.T) {
	f := newSubjectFixture(t)
	wan0 := []string{"wan0"}
	message(t, f.set.newSender(sentBlockName, ""), plenty, func(b *SubjectBatch) {
		declareProbe(t, b)
		sendProbe(t, b, "wan0", 0, 1)
		require.NoError(t, b.Update(sentStateName, sentAbout, wan0, float64(len(sentStates)-1)))
		for _, place := range []float64{-1, float64(len(sentStates)), 1.5, math.NaN(), math.Inf(1), math.MaxFloat64} {
			assert.Error(t, b.Update(sentStateName, sentAbout, wan0, place), "%v", place)
		}
		assert.Error(t, b.Update(sentStateName, sentAbout, nil, 0))
		assert.Error(t, b.Update(sentStateName, sentAbout, []string{""}, 0))
		assert.Error(t, b.Update(sentStateName, sentAbout, []string{"wan0", "1", "2", "3", "4", "5", "6", "7"}, 0))
		assert.Error(t, b.Update(sentStateName, "other", wan0, 0))
		assert.Error(t, b.Update(sentCountName, sentAbout, []string{"wan0", "ok"}, -1))
		assert.Error(t, b.Update(sentCountName, sentAbout, []string{"wan0", ""}, 1))
		assert.Error(t, b.Update(sentCountName, sentAbout, []string{"wan0", "a b"}, 1))
		assert.Error(t, b.Update(sentCountName, sentAbout, []string{"wan9", "ok"}, 1), "it has no state")
		assert.Error(t, b.Remove(sentCountName, sentAbout, []string{"wan0", "ok"}))
		assert.Error(t, b.Complete("interface", "other"))
		for _, name := range []string{"interface_state", "ze_interface", "ze_state", "ze_Interface_state", "ze_ze_state"} {
			assert.Error(t, b.DeclareStates(name, sentAbout, nil, sentStates), name)
		}
		assert.Error(t, b.DeclareStates("ze_probe_state", sentAbout, []string{"other"}, sentStates))
		assert.Error(t, b.DeclareStates("ze_probe_state", sentAbout, []string{"probe"}, []string{"up"}), "it lacks unreadable")
		assert.Error(t, b.DeclareNumber("ze_interface_other", sentAbout, NumberCounter, []string{"interface"}), "a counter ends in _total")
		assert.Error(t, b.DeclareNumber("ze_probe_runs_total", sentAbout, NumberCounter, []string{"probe"}), "it has no states")
	})
	assert.Equal(t, "unreadable", stateOf(t, f.scrape(t), sentAbout, "wan0"))
}

// VALIDATES: the limits of one plugin at the last value that fits and at the next,
// and that what a plugin holds can still change at the limit.
// PREVENTS: a plugin that fills the memory of the daemon.
//
// MUTATION: turn >= into > in SubjectBatch.take or SubjectBatch.takeName.
func TestSentLimits(t *testing.T) {
	f := newSubjectFixture(t)
	sender := f.set.newSender(sentBlockName, "")
	message(t, sender, SeriesRoom{Names: 3, Series: 3, Octets: 100}, func(b *SubjectBatch) {
		declareProbe(t, b)
		assert.Error(t, b.DeclareNumber("ze_interface_loss", sentAbout, NumberGauge, []string{"interface"}), "a fourth name")
		sendProbe(t, b, "wan0", 0, 1)
		assert.Error(t, b.Update(sentStateName, sentAbout, []string{"wan1"}, 0), "a fourth series")
		assert.Error(t, b.Update(sentCountName, sentAbout, []string{"wan0", "failed"}, 1), "a fourth series")
		require.NoError(t, b.Update(sentCountName, sentAbout, []string{"wan0", "ok"}, 1))
		// An object that no longer uses the subject gives back two of them.
		require.NoError(t, b.Update(sentStateName, sentAbout, []string{"wan0"}, 2))
		require.NoError(t, b.Update(sentStateName, sentAbout, []string{"wan1"}, 0))
	})
	message(t, sender, SeriesRoom{Names: 3, Series: 100, Octets: 12}, func(b *SubjectBatch) {
		assert.Error(t, b.Update(sentStateName, sentAbout, []string{"wan22"}, 0), "the 13th octet")
		require.NoError(t, b.Update(sentStateName, sentAbout, []string{"wan2"}, 0))
	})
}

// VALIDATES: a subject of Ze takes objects only from the plugin that owns it, in
// the form that Ze declared, and a subject or an object of one plugin stays its
// own.
// PREVENTS: an external program that writes the state of an interface because it
// gave itself the name of the interface plugin.
//
// MUTATION: drop the comparison of owner and plugin from subjectSet.joinStates.
func TestSubjectOfZeTakesOnlyItsOwner(t *testing.T) {
	f := newSubjectFixture(t)
	feature := featureDeclaration()
	subject := f.declare(t, feature)
	bytes := []string{"interface", "unit", "direction"}

	message(t, f.set.newSender(featureOwner, ""), plenty, func(b *SubjectBatch) {
		assert.ErrorContains(t, b.DeclareStates(sentStateName, featureAbout, feature.Labels, feature.States), "belongs to the plugin")
	})
	message(t, f.set.newSender("my-interfaces", featureOwner), plenty, func(b *SubjectBatch) {
		assert.Error(t, b.DeclareStates(sentStateName, featureAbout, feature.Labels[:1], feature.States))
		assert.Error(t, b.DeclareStates(sentStateName, featureAbout, feature.Labels, feature.States[1:]))
		require.NoError(t, b.DeclareStates(sentStateName, featureAbout, feature.Labels, feature.States))
		require.NoError(t, b.DeclareNumber("ze_interface_bytes_total", featureAbout, NumberCounter, bytes))
		assert.Error(t, b.DeclareNumber("ze_interface_events_total", featureAbout, NumberCounter, bytes), "other details")
		assert.Error(t, b.DeclareNumber("ze_interface_other_total", featureAbout, NumberCounter, bytes), "no such number")
		require.NoError(t, b.Update(sentStateName, featureAbout, []string{"wan0", ""}, 0))
		require.NoError(t, b.Update("ze_interface_bytes_total", featureAbout, []string{"wan0", "", "in"}, 9))
		assert.Error(t, b.Update("ze_interface_bytes_total", featureAbout, []string{"wan0", "", "sideways"}, 9))
	})
	lines := f.scrape(t)
	assert.Equal(t, "present", stateOf(t, lines, featureAbout, "wan0"))
	assert.Equal(t, "9", lines[bytesIn("wan0")])

	// The owner inside Ze has the last word on a name, and no line is there twice.
	subject.Reconcile(used(UseOn, "wan0"))
	assert.Equal(t, "unreadable", stateOf(t, f.scrape(t), featureAbout, "wan0"))

	message(t, f.set.newSender(sentBlockName, ""), plenty, func(b *SubjectBatch) { declareProbe(t, b) })
	message(t, f.set.newSender("other-block", ""), plenty, func(b *SubjectBatch) {
		assert.ErrorContains(t, b.DeclareStates(sentStateName, sentAbout, []string{"interface"}, sentStates), sentBlockName)
	})
}

// VALIDATES: a name that Ze itself wants is taken from the subject of a plugin
// outside it. The registry does not panic, and the plugin is told.
// PREVENTS: a program outside Ze that stops the daemon by declaring a name that
// Ze uses later.
//
// MUTATION: let subjectSet.evict answer false for a subject that a process
// declared.
func TestNameOfZeIsTakenFromASentSubject(t *testing.T) {
	f := newSubjectFixture(t)
	sender := f.set.newSender(sentBlockName, "")
	message(t, sender, plenty, func(b *SubjectBatch) {
		declareProbe(t, b)
		sendProbe(t, b, "wan0", 0, 1)
	})
	f.reg.Gauge(sentGaugeName, "A metric of Ze.").Set(3)
	assert.Equal(t, map[string]string{sentGaugeName: "3"}, f.scrape(t))
	message(t, sender, plenty, func(b *SubjectBatch) {
		assert.ErrorIs(t, b.Update(sentStateName, sentAbout, []string{"wan0"}, 0), errNameTakenByZe)
		assert.ErrorIs(t, b.DeclareStates(sentStateName, sentAbout, []string{"interface"}, sentStates), errNameTakenByZe)
	})
}

// VALIDATES: AC-25 for a plugin in its own process: what was held comes back with
// its states, its numbers and its declarations, and "complete" is what it was. A
// message of a process that ended changes nothing.
// PREVENTS: a refused reload that leaves the states of the process that it
// started, and a late message that makes a dead plugin look healthy.
//
// MUTATION: drop the line that clears current from markSentUnreadable, or the one
// that sets sentComplete from putBackSent.
func TestSentObjectsArePutBack(t *testing.T) {
	for _, spoke := range []bool{true, false} {
		f := newSubjectFixture(t)
		sender := f.set.newSender(sentBlockName, "")
		message(t, sender, plenty, func(b *SubjectBatch) {
			declareProbe(t, b)
			sendProbe(t, b, "wan0", 0, 5)
			if spoke {
				require.NoError(t, b.Complete("interface", sentAbout))
			}
		})
		subject := f.set.list()[0]
		f.set.markSentUnreadable(sentBlockName)
		_, err := sender.Begin(plenty)
		require.ErrorIs(t, err, errSenderEnded)
		before := f.scrape(t)
		held := f.set.holdSent(sentBlockName)

		started := f.set.newSender(sentBlockName, "")
		message(t, started, plenty, func(b *SubjectBatch) {
			declareProbe(t, b)
			sendProbe(t, b, "wan0", 0, 1)
			sendProbe(t, b, "wan1", 0, 1)
			require.NoError(t, b.Complete("interface", sentAbout))
		})
		f.set.removeSent(sentBlockName)
		require.Empty(t, f.scrape(t))
		assert.Empty(t, f.set.names, "the names are free again")

		held.PutBack()
		held.PutBack() // A second time changes nothing.
		assert.Equal(t, before, f.scrape(t))
		assert.Equal(t, spoke, subject.Complete())
		assert.Equal(t, SeriesUse{Names: 3, Series: 3, Octets: 3*len("wan0") + len("ok")}, started.Use())
		_, err = started.Begin(plenty)
		require.ErrorIs(t, err, errSenderEnded)
	}
}

// VALIDATES: a plugin that had sent nothing before a refused reload has sent
// nothing after it.
// PREVENTS: objects of a plugin that is down and that nobody removes.
//
// MUTATION: let holdSent answer the zero HeldObjects for a plugin it does not know.
func TestHeldNothingTakesAwayWhatCameLater(t *testing.T) {
	f := newSubjectFixture(t)
	held := f.set.holdSent(sentBlockName)
	message(t, f.set.newSender(sentBlockName, ""), plenty, func(b *SubjectBatch) {
		declareProbe(t, b)
		sendProbe(t, b, "wan0", 0, 5)
	})
	held.PutBack()
	assert.Empty(t, f.scrape(t))
}

// VALIDATES: what a process reads of its own subject to send it: the form of each
// name, one value for each line in the order of the form, and another life for
// another object with the same name.
// PREVENTS: a number sent under the options of its neighbor.
//
// MUTATION: count object.life only once, or let detailChoices turn its first
// detail first.
func TestReadGivesWhatAScrapeShows(t *testing.T) {
	f := newSubjectFixture(t)
	subject := f.declare(t, featureDeclaration())
	subject.Reconcile(used(UseOn, "wan0"))
	startEvents(t, subject, "wan0", 4)

	form := subject.Form()
	assert.Equal(t, sentStateName, form.StateName)
	assert.NotEmpty(t, form.StateHelp)
	require.Len(t, form.Numbers, 3)
	assert.True(t, form.Numbers[0].Counter, "a raw total is a counter in the scrape")
	assert.Equal(t, [][]string{{"started"}, {"refused"}}, form.Numbers[1].Lines)

	reading := subject.Read()
	assert.True(t, reading.Complete)
	require.Len(t, reading.Objects, 1)
	assert.Equal(t, featureUnreadable, reading.Objects[0].State)
	assert.Equal(t, []float64{0, 0, 4, 0, 0}, reading.Objects[0].Numbers)
	assert.True(t, strings.HasSuffix(form.Numbers[1].Name, totalSuffix))

	subject.Reconcile(nil)
	subject.Reconcile(used(UseOn, "wan0"))
	assert.NotEqual(t, reading.Objects[0].Life, subject.Read().Objects[0].Life)
}
