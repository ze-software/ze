package metrics

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// VALIDATES: AC-11: each rule of the form refuses a declaration that breaks it,
// with a text that names the target, the about and what is wrong.
// PREVENTS: a metric outside the form that reaches an operator, or a scrape that
// the Prometheus client refuses whole.
func TestDeclarationOutsideTheFormIsRefused(t *testing.T) {
	detail := func(details ...DetailDeclaration) []NumberDeclaration {
		return []NumberDeclaration{{Type: "events_total", Kind: NumberCounter, Details: details}}
	}
	number := func(numberType string, kind NumberKind) []NumberDeclaration {
		return []NumberDeclaration{{Type: numberType, Kind: kind}}
	}
	for _, tc := range []struct {
		name   string
		change func(d *SubjectDeclaration)
		want   string
	}{
		{"target empty", func(d *SubjectDeclaration) { d.Target = "" }, "the target is not a name"},
		{"target upper case", func(d *SubjectDeclaration) { d.Target = "Interface" }, "the target is not a name"},
		{"target with a hyphen", func(d *SubjectDeclaration) { d.Target = "network-instance" }, "the target is not a name"},
		{"target starts with a digit", func(d *SubjectDeclaration) { d.Target = "4in6" }, "the target is not a name"},
		{"target starts with ze", func(d *SubjectDeclaration) { d.Target = "ze_interface" }, "starts with \"ze\""},
		{"about empty", func(d *SubjectDeclaration) { d.About = "" }, "the about is not a word of the configuration"},
		{"about with a space", func(d *SubjectDeclaration) { d.About = "delegated prefix" }, "the about is not a word of the configuration"},
		{"about with an underscore", func(d *SubjectDeclaration) { d.About = "delegated_prefix" }, "the about is not a word of the configuration"},
		{"owner empty", func(d *SubjectDeclaration) { d.Owner = "" }, "it has no owner"},
		{"fresh for negative", func(d *SubjectDeclaration) { d.FreshFor = -time.Second }, "is negative"},

		{"first label is not the target", func(d *SubjectDeclaration) { d.Labels = []string{"unit", "interface"} }, "the first label is \"unit\""},
		{"label twice", func(d *SubjectDeclaration) { d.Labels = []string{"interface", "interface"} }, "the label \"interface\" is there twice"},
		{"label with a hyphen", func(d *SubjectDeclaration) { d.Labels = []string{"interface", "instance-id"} }, "the label \"instance-id\" is not a name"},
		{"label about", func(d *SubjectDeclaration) { d.Labels = []string{"interface", "about"} }, "the label \"about\""},
		{"label state", func(d *SubjectDeclaration) { d.Labels = []string{"interface", "state"} }, "the label \"state\""},
		{"too many labels", func(d *SubjectDeclaration) { d.Labels = []string{"interface", "a", "b", "c", "d", "e", "f"} }, "it has 7 labels"},

		{"no states", func(d *SubjectDeclaration) { d.States = nil }, "it has no states"},
		{"no unreadable", func(d *SubjectDeclaration) { d.States = []string{"up", "down"} }, "it lacks the state \"unreadable\""},
		{"state twice", func(d *SubjectDeclaration) { d.States = []string{"up", "up", "unreadable"} }, "the state \"up\" is there twice"},
		{"state empty", func(d *SubjectDeclaration) { d.States = []string{"", "unreadable"} }, "the state \"\" is not a word"},
		{"state with a space", func(d *SubjectDeclaration) { d.States = []string{"not up", "unreadable"} }, "the state \"not up\" is not a word"},

		{"number without a kind", func(d *SubjectDeclaration) { d.Numbers = number("events_total", NumberUnspecified) }, "it has no kind"},
		{"number of an unknown kind", func(d *SubjectDeclaration) { d.Numbers = number("events_total", NumberGauge+1) }, "its kind is unknown"},
		{"counter without total", func(d *SubjectDeclaration) { d.Numbers = number("events", NumberCounter) }, "a counter must end in _total"},
		{"raw total without total", func(d *SubjectDeclaration) { d.Numbers = number("bytes", NumberRawTotal) }, "a raw total must end in _total"},
		{"gauge with total", func(d *SubjectDeclaration) { d.Numbers = number("events_total", NumberGauge) }, "a gauge must not end in _total"},
		{"number named state", func(d *SubjectDeclaration) { d.Numbers = number("state", NumberGauge) }, "is the name of the states"},
		{"number with a hyphen", func(d *SubjectDeclaration) { d.Numbers = number("link-events_total", NumberCounter) }, "the type is not a name"},
		{"number twice", func(d *SubjectDeclaration) {
			d.Numbers = append(number("events_total", NumberCounter), number("events_total", NumberRawTotal)...)
		}, "the number \"events_total\" is there twice"},

		{"detail is a label of the object", func(d *SubjectDeclaration) {
			d.Numbers = detail(DetailDeclaration{Label: "unit", Options: []string{"in"}})
		}, "the label \"unit\" is there twice"},
		{"detail twice", func(d *SubjectDeclaration) {
			d.Numbers = detail(DetailDeclaration{Label: "result", Options: []string{"a"}}, DetailDeclaration{Label: "result", Options: []string{"b"}})
		}, "the label \"result\" is there twice"},
		{"detail about", func(d *SubjectDeclaration) {
			d.Numbers = detail(DetailDeclaration{Label: "about", Options: []string{"in"}})
		}, "the label \"about\""},
		{"detail without options", func(d *SubjectDeclaration) { d.Numbers = detail(DetailDeclaration{Label: "result"}) }, "has no options"},
		{"option empty", func(d *SubjectDeclaration) {
			d.Numbers = detail(DetailDeclaration{Label: "result", Options: []string{""}})
		}, "has an empty option"},
		{"option twice", func(d *SubjectDeclaration) {
			d.Numbers = detail(DetailDeclaration{Label: "result", Options: []string{"in", "in"}})
		}, "the option \"in\" of the label \"result\" is there twice"},
		{"option with a space", func(d *SubjectDeclaration) {
			d.Numbers = detail(DetailDeclaration{Label: "result", Options: []string{"not in"}})
		}, "has a space"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newSubjectFixture(t)
			declaration := featureDeclaration()
			tc.change(&declaration)
			subject, err := f.set.declare(&declaration)
			require.Error(t, err)
			assert.Nil(t, subject)
			assert.ErrorContains(t, err, tc.want)
			assert.ErrorContains(t, err, "subject \""+declaration.About+"\" of target \""+declaration.Target+"\"")
			assert.Empty(t, f.set.list())
		})
	}
}

// VALIDATES: AC-11: a target and an about have one owner, and a second about
// under one target is normal.
// PREVENTS: two owners that write one object, whose lines would be there twice.
func TestSecondDeclarationIsRefused(t *testing.T) {
	f := newSubjectFixture(t)
	f.declare(t, featureDeclaration())

	second := featureDeclaration()
	second.Owner = "ospf"
	_, err := f.set.declare(&second)
	require.ErrorContains(t, err, "it is declared already, by \"interface\"")

	second.About = "ospf"
	f.declare(t, second)
}

// VALIDATES: one name has one kind in the scrape: a counter and a raw total can
// share it, and a name that another target has already is refused.
// PREVENTS: a scrape that the client answers with an error, because one name
// has two kinds or two help texts.
func TestOneNameHasOneKind(t *testing.T) {
	f := newSubjectFixture(t)
	raw := featureDeclaration()
	raw.Numbers = []NumberDeclaration{{Type: "packets_total", Kind: NumberRawTotal}}
	counted := featureDeclaration()
	counted.About = "ospf"
	counted.Numbers = []NumberDeclaration{{Type: "packets_total", Kind: NumberCounter}}
	f.declare(t, raw).Reconcile(used(UseOn, "wan0"))
	f.declare(t, counted).Reconcile(used(UseOn, "wan0"))
	lines := f.scrape(t)
	assert.Equal(t, "0", lines[`ze_interface_packets_total{about="feature",interface="wan0"}`])
	assert.Equal(t, "0", lines[`ze_interface_packets_total{about="ospf",interface="wan0"}`])

	// A gauge cannot have the name of a counter: the end of the name says which
	// of the two it is.
	gauge := featureDeclaration()
	gauge.About = "isis"
	gauge.Numbers = []NumberDeclaration{{Type: "packets_total", Kind: NumberGauge}}
	_, err := f.set.declare(&gauge)
	require.ErrorContains(t, err, "a gauge must not end in _total")

	// ze_interface_bond_ports is the "ports" of a target "interface_bond", and the
	// "bond_ports" of a target "interface". The two would have two help texts.
	other := featureDeclaration()
	other.Target = "interface_bond"
	other.Labels = []string{"interface_bond"}
	other.Numbers = []NumberDeclaration{{Type: "ports", Kind: NumberGauge}}
	f.declare(t, other)
	clash := featureDeclaration()
	clash.About = "clash"
	clash.Numbers = []NumberDeclaration{{Type: "bond_ports", Kind: NumberGauge}}
	_, err = f.set.declare(&clash)
	require.ErrorContains(t, err, "the name ze_interface_bond_ports belongs to the target \"interface_bond\"")
}

// VALIDATES: AC-11: a wrong declaration stops the start with a panic that names
// the target, the about and what is wrong.
// PREVENTS: a declaration whose refusal nobody reads.
func TestMustDeclareSubjectStopsTheStart(t *testing.T) {
	before := len(processSubjects.list())
	declaration := featureDeclaration()
	declaration.States = nil
	text := panicText(t, func() { MustDeclareSubject(declaration) })
	assert.Equal(t, "BUG: metrics: subject \"feature\" of target \"interface\": it has no states", text)
	assert.Len(t, processSubjects.list(), before)
}

// VALIDATES: the declaration is copied.
// PREVENTS: an owner that changes its list later and gives a state another word.
func TestDeclarationIsCopied(t *testing.T) {
	f := newSubjectFixture(t)
	declaration := featureDeclaration()
	subject := f.declare(t, declaration)
	declaration.Labels[0] = "changed"
	declaration.States[featurePresent] = "changed"
	declaration.Numbers[1].Details[0].Options[0] = "changed"
	subject.Reconcile(used(UseOn, "wan0"))
	subject.SetState(ObjectName{"wan0"}, featurePresent)
	startEvents(t, subject, "wan0", 2)
	lines := f.scrape(t)
	assert.Equal(t, "present", stateOf(t, lines, featureAbout, "wan0"))
	assert.Equal(t, "2", lines[eventsStarted("wan0")])
}
