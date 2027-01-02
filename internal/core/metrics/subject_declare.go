// Design: docs/plugin-development/metrics.md — the one form of a metric, checked when a subject is declared
// Overview: subject.go — the subject and its objects

package metrics

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	dto "github.com/prometheus/client_model/go"

	"github.com/ze-software/ze/internal/core/clock"
)

// The words that the form gives a meaning of their own.
const (
	labelAbout         = "about"
	labelState         = "state"
	stateNotConfigured = "not-configured"
	stateDisabled      = "disabled"
	stateUnreadable    = "unreadable"
	totalSuffix        = "_total"
	scrapePrefix       = "ze_"
)

// NumberKind says how a number changes. The zero value is Unspecified, and a
// declaration that has it is refused.
type NumberKind uint8

const (
	NumberUnspecified NumberKind = iota
	// NumberCounter is what Ze counts itself. It only rises.
	NumberCounter
	// NumberRawTotal is what the kernel or VPP counts and can set back. The
	// scrape shows a counter of what Ze has seen it gain.
	NumberRawTotal
	// NumberGauge can fall.
	NumberGauge
)

// String names the kind for the text of a refusal.
func (k NumberKind) String() string {
	switch k {
	case NumberCounter:
		return "counter"
	case NumberRawTotal:
		return "raw total"
	case NumberGauge:
		return "gauge"
	case NumberUnspecified:
		return "number without a kind"
	}
	return "number of an unknown kind"
}

// SubjectDeclaration is what an owner says once about a subject. The names in
// the scrape come from it: ze_<target>_state, and ze_<target>_<type> for each
// number.
type SubjectDeclaration struct {
	// Target is the kind of thing that the subject is about, such as
	// "interface".
	Target string
	// About is the subject, in a word of the configuration, such as "dhcp".
	About string
	// Labels name one object. The first is the target. A target that exists
	// once has none.
	Labels []string
	// States is the closed list of states. It has "unreadable",
	// "not-configured" when an object can be without the feature, and
	// "disabled" when the configuration can turn the feature off.
	States []string
	// Numbers are the numbers of each object that uses the feature.
	Numbers []NumberDeclaration
	// Owner is the name under which the plugin is registered in whose process
	// the values are known.
	Owner string
	// FreshFor is how long the result of a listing can be trusted. It is 0 for
	// a subject that is told of each change.
	FreshFor time.Duration
}

// NumberDeclaration is one number of a subject.
type NumberDeclaration struct {
	// Type is the unit, such as "bytes_total".
	Type string
	Kind NumberKind
	// Details tell the lines of this number apart inside one object.
	Details []DetailDeclaration
}

// DetailDeclaration is a label of a number with its closed list of values.
type DetailDeclaration struct {
	Label   string
	Options []string
}

// subjectName is a name in the scrape that belongs to subjects. All of them
// share what the Prometheus client demands to be equal under one name: the help
// text, and the kind, which the end of the name decides (NumberDeclaration.check).
type subjectName struct {
	target string
	help   string
	desc   *prometheus.Desc
}

// numberForm is a declared number, with the place of its first cell.
type numberForm struct {
	NumberDeclaration
	first int
}

// cellForm is what one line of a number has in common for all objects.
type cellForm struct {
	desc    *prometheus.Desc
	counter bool
}

// MustDeclareSubject declares a subject of this process. An owner calls it
// once for each subject, from a package variable or from init(). A declaration
// outside the form, and a second one of the same target and about, is a defect
// of Ze: it panics, and stops the start and every test that links the package.
func MustDeclareSubject(declaration SubjectDeclaration) *Subject {
	subject, err := processSubjects.declare(&declaration)
	if err != nil {
		panic("BUG: " + err.Error())
	}
	return subject
}

// declare checks a declaration and adds its subject. The error names the
// target, the about and what is wrong.
func (set *subjectSet) declare(d *SubjectDeclaration) (*Subject, error) {
	if err := d.check(); err != nil {
		return nil, fmt.Errorf("metrics: subject %q of target %q: %w", d.About, d.Target, err)
	}
	set.mu.Lock()
	defer set.mu.Unlock()
	names, err := set.admit(d)
	if err != nil {
		return nil, fmt.Errorf("metrics: subject %q of target %q: %w", d.About, d.Target, err)
	}
	maps.Copy(set.names, names)
	subject := newSubject(d, names, set.clock)
	set.subjects = append(set.subjects, subject)
	return subject, nil
}

// admit MUST be called with set.mu held. It returns the names of the scrape
// that the subject needs, or why it cannot have them beside what is declared.
func (set *subjectSet) admit(d *SubjectDeclaration) (map[string]subjectName, error) {
	for _, other := range set.subjects {
		if other.target != d.Target {
			continue
		}
		if other.about == d.About {
			return nil, fmt.Errorf("it is declared already, by %q", other.owner)
		}
	}
	names := scrapeNamesOf(d)
	for name, wanted := range names {
		admitted, err := set.admitName(name, wanted)
		if err != nil {
			return nil, err
		}
		names[name] = admitted
	}
	return names, nil
}

// admitName MUST be called with set.mu held. It answers what stands under the
// name in the scrape, which is wanted when no subject has it yet.
func (set *subjectSet) admitName(name string, wanted subjectName) (subjectName, error) {
	if _, raw := set.rawNames[name]; raw {
		return subjectName{}, fmt.Errorf("the name %s belongs to a metric outside the subjects", name)
	}
	if held, taken := set.names[name]; taken {
		if held.target != wanted.target {
			return subjectName{}, fmt.Errorf("the name %s belongs to the target %q", name, held.target)
		}
		return held, nil
	}
	return wanted, nil
}

// scrapeNamesOf returns the names that a declaration needs. The help text comes
// from the name alone, so two subjects under one name have the same.
func scrapeNamesOf(d *SubjectDeclaration) map[string]subjectName {
	target := strings.ReplaceAll(d.Target, "_", " ")
	names := make(map[string]subjectName, 1+len(d.Numbers))
	add := func(dataType, help string) {
		name := scrapeName(d.Target, dataType)
		names[name] = subjectName{target: d.Target, help: help, desc: prometheus.NewDesc(name, help, nil, nil)}
	}
	add(labelState, "Which state each "+target+" is in, for each subject (about): 1 for the state that holds, 0 for the others.")
	for i := range d.Numbers {
		number := &d.Numbers[i]
		unit := strings.ReplaceAll(strings.TrimSuffix(number.Type, totalSuffix), "_", " ")
		if number.Kind == NumberGauge {
			add(number.Type, "Current "+unit+" of each "+target+", for each subject (about).")
			continue
		}
		add(number.Type, "Count of "+unit+" of each "+target+", for each subject (about).")
	}
	return names
}

func scrapeName(target, dataType string) string {
	return scrapePrefix + target + "_" + dataType
}

// takeRawName keeps a name for a metric outside the subjects, or answers why it
// cannot. One lock decides it, whichever of the two comes first. Subjects that
// only other processes declared give way (evict).
func (set *subjectSet) takeRawName(name string) error {
	set.mu.Lock()
	defer set.mu.Unlock()
	if !set.evict(name) {
		return fmt.Errorf("metrics: the name %s belongs to a subject, so no metric outside the subjects can have it", name)
	}
	set.rawNames[name] = struct{}{}
	return nil
}

// holds reports whether a name of the scrape belongs to subjects.
func (set *subjectSet) holds(name string) bool {
	set.mu.Lock()
	defer set.mu.Unlock()
	_, taken := set.names[name]
	return taken
}

// scrapeNames returns every name that belongs to subjects, also one under which
// no object stands yet.
func (set *subjectSet) scrapeNames() []string {
	set.mu.Lock()
	defer set.mu.Unlock()
	return slices.Collect(maps.Keys(set.names))
}

// newSubject builds a subject from a declaration that was checked. It copies
// each list, so the owner cannot change them afterwards.
func newSubject(d *SubjectDeclaration, names map[string]subjectName, source clock.Clock) *Subject {
	s := &Subject{
		target:        d.Target,
		about:         d.About,
		owner:         d.Owner,
		labels:        slices.Clone(d.Labels),
		states:        slices.Clone(d.States),
		freshFor:      d.FreshFor,
		notConfigured: statePlace(d.States, stateNotConfigured),
		disabled:      statePlace(d.States, stateDisabled),
		unreadable:    statePlace(d.States, stateUnreadable),
		clock:         source,
		aboutLabel:    labelPair(labelAbout, d.About),
		stateDesc:     names[scrapeName(d.Target, labelState)].desc,
		stateDetails:  detailChoices([]DetailDeclaration{{Label: labelState, Options: d.States}}),
		cellPlaces:    make(map[string]int),
		names:         names,
		objects:       make(map[ObjectName]*object),
		sent:          make(map[ObjectName]*sentObject),
		sentComplete:  make(map[string]struct{}),
	}
	for i := range d.Numbers {
		number := d.Numbers[i]
		number.Details = slices.Clone(number.Details)
		for at := range number.Details {
			number.Details[at].Options = slices.Clone(number.Details[at].Options)
		}
		s.numbers = append(s.numbers, numberForm{NumberDeclaration: number, first: len(s.cellForms)})
		form := cellForm{desc: names[scrapeName(d.Target, number.Type)].desc, counter: number.Kind != NumberGauge}
		choices := detailChoices(number.Details)
		s.cellDetails = append(s.cellDetails, choices...)
		for _, choice := range choices {
			options := make([]string, 0, len(choice))
			for _, label := range choice {
				options = append(options, label.GetValue())
			}
			s.cellPlaces[sentNumberKey(number.Type, options)] = len(s.cellForms)
			s.cellForms = append(s.cellForms, form)
		}
	}
	return s
}

func statePlace(states []string, state string) State {
	place := slices.Index(states, state)
	if place < 0 {
		return stateAbsent
	}
	return State(place)
}

// detailChoices returns the labels of each line of a number: one for each way
// to take an option of every detail. The last detail changes first, which is
// the order that Subject.cellPlace computes.
func detailChoices(details []DetailDeclaration) [][]*dto.LabelPair {
	choices := [][]*dto.LabelPair{nil}
	for i := range details {
		detail := &details[i]
		longer := make([][]*dto.LabelPair, 0, len(choices)*len(detail.Options))
		for _, choice := range choices {
			for _, option := range detail.Options {
				longer = append(longer, append(slices.Clone(choice), labelPair(detail.Label, option)))
			}
		}
		choices = longer
	}
	return choices
}

// check refuses a declaration outside the form, by what it says alone.
func (d *SubjectDeclaration) check() error {
	if !isLabelWord(d.Target) {
		return errors.New("the target is not a name in lower case letters, digits and '_' that starts with a letter")
	}
	if strings.HasPrefix(d.Target, "ze") {
		return errors.New("the target starts with \"ze\", which the name of the metric has already")
	}
	if !isConfigWord(d.About) {
		return errors.New("the about is not a word of the configuration: lower case letters, digits and '-'")
	}
	if d.Owner == "" {
		return errors.New("it has no owner")
	}
	if d.FreshFor < 0 {
		return errors.New("the time that a listing can be trusted is negative")
	}
	if err := d.checkLabels(); err != nil {
		return err
	}
	if err := d.checkStates(); err != nil {
		return err
	}
	for i := range d.Numbers {
		number := &d.Numbers[i]
		for earlier := range i {
			if d.Numbers[earlier].Type == number.Type {
				return fmt.Errorf("the number %q is there twice", number.Type)
			}
		}
		if err := number.check(d.Labels); err != nil {
			return fmt.Errorf("the number %q: %w", number.Type, err)
		}
	}
	return nil
}

func (d *SubjectDeclaration) checkLabels() error {
	if len(d.Labels) == 0 {
		return nil // A target that exists once.
	}
	if d.Labels[0] != d.Target {
		return fmt.Errorf("the first label is %q and not the target", d.Labels[0])
	}
	if len(d.Labels) > objectLabelsMax {
		return fmt.Errorf("it has %d labels, and an object can have %d", len(d.Labels), objectLabelsMax)
	}
	for i, label := range d.Labels {
		if err := checkLabel(label, d.Labels[:i]); err != nil {
			return err
		}
	}
	return nil
}

func (d *SubjectDeclaration) checkStates() error {
	if len(d.States) == 0 {
		return errors.New("it has no states")
	}
	for i, state := range d.States {
		if !isConfigWord(state) {
			return fmt.Errorf("the state %q is not a word in lower case letters, digits and '-'", state)
		}
		if slices.Contains(d.States[:i], state) {
			return fmt.Errorf("the state %q is there twice", state)
		}
	}
	if !slices.Contains(d.States, stateUnreadable) {
		return errors.New("it lacks the state \"unreadable\"")
	}
	return nil
}

// check refuses a number outside the form. labels are those of the object.
func (n *NumberDeclaration) check(labels []string) error {
	if err := n.checkShape(labels); err != nil {
		return err
	}
	for i := range n.Details {
		if err := n.Details[i].checkOptions(); err != nil {
			return err
		}
	}
	return nil
}

// checkShape is check without the options of the details, which the message of
// another process does not carry.
func (n *NumberDeclaration) checkShape(labels []string) error {
	if !isLabelWord(n.Type) {
		return errors.New("the type is not a name in lower case letters, digits and '_' that starts with a letter")
	}
	if n.Type == labelState {
		return errors.New("the type \"state\" is the name of the states")
	}
	total := strings.HasSuffix(n.Type, totalSuffix)
	switch n.Kind {
	case NumberCounter, NumberRawTotal:
		if !total {
			return fmt.Errorf("a %s must end in _total", n.Kind)
		}
	case NumberGauge:
		if total {
			return errors.New("a gauge must not end in _total")
		}
	case NumberUnspecified:
		return errors.New("it has no kind")
	default: // Any small number converts to a NumberKind.
		return errors.New("its kind is unknown")
	}
	taken := slices.Clone(labels)
	for i := range n.Details {
		detail := &n.Details[i]
		if err := checkLabel(detail.Label, taken); err != nil {
			return err
		}
		taken = append(taken, detail.Label)
	}
	return nil
}

func (d *DetailDeclaration) checkOptions() error {
	if len(d.Options) == 0 {
		return fmt.Errorf("the label %q has no options", d.Label)
	}
	for i, option := range d.Options {
		if option == "" {
			return fmt.Errorf("the label %q has an empty option", d.Label)
		}
		if strings.ContainsFunc(option, isOutsideOption) {
			return fmt.Errorf("the option %q of the label %q has a space or a character outside ASCII", option, d.Label)
		}
		if slices.Contains(d.Options[:i], option) {
			return fmt.Errorf("the option %q of the label %q is there twice", option, d.Label)
		}
	}
	return nil
}

// checkLabel refuses a label that is not a name, or that the same line has
// already.
func checkLabel(label string, taken []string) error {
	if !isLabelWord(label) {
		return fmt.Errorf("the label %q is not a name in lower case letters, digits and '_' that starts with a letter", label)
	}
	if label == labelAbout {
		return errors.New("the label \"about\" is that of the subject")
	}
	if label == labelState {
		return errors.New("the label \"state\" is that of the states")
	}
	if slices.Contains(taken, label) {
		return fmt.Errorf("the label %q is there twice", label)
	}
	return nil
}

// isOutsideOption reports a character that an option cannot have. An option
// can be more than a word of the configuration, such as "ipv4/unicast".
func isOutsideOption(r rune) bool { return r <= ' ' || r > '~' }

// isLabelWord reports whether text can be a label or a part of the name of a
// metric.
func isLabelWord(text string) bool {
	if text == "" {
		return false
	}
	if !isLowerLetter(rune(text[0])) {
		return false
	}
	return consistsOfWords(text, '_')
}

// isConfigWord reports whether text can be a word of the configuration.
func isConfigWord(text string) bool {
	if text == "" {
		return false
	}
	return consistsOfWords(text, '-')
}

// consistsOfWords reports whether text has only lower case letters, digits and
// the character that joins two words.
func consistsOfWords(text string, joiner rune) bool {
	return !strings.ContainsFunc(text, func(r rune) bool {
		return !isLowerLetter(r) && !isDigit(r) && r != joiner
	})
}

func isLowerLetter(r rune) bool { return 'a' <= r && r <= 'z' }

func isDigit(r rune) bool { return '0' <= r && r <= '9' }
