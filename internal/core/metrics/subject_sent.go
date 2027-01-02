// Design: docs/plugin-development/metrics.md — subjects of a plugin that runs in its own process
// Overview: subject.go — the subject and its objects
// Detail: subject_sent_declare.go — what such a process declares, and each refusal
// Detail: subject_sent_owner.go — what happens to the objects when the process ends or the plugin is removed
// Related: subject_publish.go — what the process reads to send its subjects

package metrics

import (
	"errors"
	"math"
	"strings"

	dto "github.com/prometheus/client_model/go"
)

// SubjectSender is one process of a plugin that sends its subjects to this
// daemon. Nothing that it sends is trusted. Only NewSubjectSender makes one.
// Safe for concurrent use.
type SubjectSender struct {
	set *subjectSet
	// block is the name of the plugin in the configuration.
	block string
	// plugin is the name under which the plugin is registered, and empty for a
	// program that Ze did not compile in.
	plugin string
}

// SeriesRoom is how much the subjects of one plugin may hold: the limits of a
// plugin, less what its metrics outside the subjects hold. A set of states
// counts as one series.
type SeriesRoom struct {
	Names  int
	Series int
	Octets int // of all label values
}

// SeriesUse is how much the subjects of one plugin hold.
type SeriesUse struct {
	Names  int
	Series int
	Octets int // of all label values
}

// sentBlock is what the daemon holds for one plugin in its own process. It
// outlives the process, and goes with RemoveSentObjects. Guarded by
// subjectSet.sentMu.
type sentBlock struct {
	// current is the process that may send. It is nil once that one ended.
	current *SubjectSender
	names   map[sentKey]*sentName
	series  int
	octets  int
}

// sentKey finds a declared name. Several subjects can stand under one name.
type sentKey struct{ name, about string }

// sentName is a name that a process declared. Nothing changes it.
type sentName struct {
	subject *Subject
	form    cellForm
	// number is the type of a number, and empty for the states.
	number string
	// details are the labels of a number that follow those of the object.
	details []string
}

// sentObject is one object of a subject that another process sent. It is apart
// from Subject.objects, so no step of an owner inside the daemon touches it.
// Guarded by Subject.mu.
type sentObject struct {
	sender      *SubjectSender // the process that gave its state last
	state       State
	stateLabels [][]*dto.LabelPair
	numbers     map[string]*sentNumber // by sentNumberKey
	octets      int                    // of the values that name it
}

// sentNumber is one line of a number.
type sentNumber struct {
	form   cellForm
	labels []*dto.LabelPair
	value  float64
	octets int // of all its label values
}

// SubjectBatch applies one message of a process. A scrape shows all of the
// message or nothing of it. Only SubjectSender.Begin makes one. NOT safe for
// concurrent use.
type SubjectBatch struct {
	sender *SubjectSender
	block  *sentBlock
	room   SeriesRoom
}

var errSenderEnded = errors.New("ze recorded already that this process of the plugin ended")

// NewSubjectSender says that a new process of a plugin can send its subjects. A
// process of the same plugin from before no longer can. block is the name of
// the plugin in the configuration. plugin is the name under which it is
// registered, and MUST be empty for a program that Ze did not compile in.
func NewSubjectSender(block, plugin string) *SubjectSender {
	return processSubjects.newSender(block, plugin)
}

func (set *subjectSet) newSender(block, plugin string) *SubjectSender {
	set.sentMu.Lock()
	defer set.sentMu.Unlock()
	sender := &SubjectSender{set: set, block: block, plugin: plugin}
	held := set.blocks[block]
	if held == nil {
		held = &sentBlock{names: make(map[sentKey]*sentName)}
		set.blocks[block] = held
	}
	held.current = sender
	return sender
}

// Use answers what the subjects of the plugin hold, whichever of its processes
// sent it.
func (p *SubjectSender) Use() SeriesUse {
	p.set.sentMu.RLock()
	defer p.set.sentMu.RUnlock()
	var use SeriesUse
	if held := p.set.blocks[p.block]; held != nil { // Nothing is held for a plugin that was removed.
		use = SeriesUse{Names: len(held.names), Series: held.series, Octets: held.octets}
	}
	return use
}

// Begin starts to apply one message. The caller MUST call SubjectBatch.End when
// it gets a batch, and MUST NOT use a registry before that. It answers an error
// when the process ended or another one took its place: what comes late changes
// nothing.
func (p *SubjectSender) Begin(room SeriesRoom) (*SubjectBatch, error) {
	p.set.sentMu.Lock()
	held := p.set.blocks[p.block]
	if held != nil {
		if held.current == p {
			return &SubjectBatch{sender: p, block: held, room: room}, nil
		}
	}
	p.set.sentMu.Unlock()
	return nil, errSenderEnded
}

// End lets a scrape see what the message changed. It MUST be called once, after
// SubjectSender.Begin.
func (b *SubjectBatch) End() { b.sender.set.sentMu.Unlock() }

// Update changes what one series shows. For a set of states, value is the place
// of the state that holds (SetState). For a number it is the amount of a counter
// or the value of a gauge (SetNumber).
func (b *SubjectBatch) Update(name, about string, values []string, value float64) error {
	declared, err := b.declared(name, about)
	if err != nil {
		return err
	}
	if declared.number != "" {
		return b.SetNumber(name, about, values, value)
	}
	if value != math.Trunc(value) {
		return errors.New("the place of the state is not a whole number")
	}
	// Compared as it came: a large number does not fit into an int.
	if value >= float64(len(declared.subject.states)) {
		return errors.New("the place of the state is after the last state")
	}
	if value < 0 {
		return errors.New("the place of the state is below 0")
	}
	return b.SetState(name, about, values, int(value))
}

// SetState gives an object its state, by the place in the declared list, and
// makes the object when it is not there. The state also says how the
// configuration uses the subject there: an object that goes to
// "not-configured" loses its numbers.
func (b *SubjectBatch) SetState(name, about string, values []string, place int) error {
	declared, object, err := b.find(name, about, values)
	if err != nil {
		return err
	}
	if declared.number != "" {
		return errors.New("this name is a number and not a set of states")
	}
	s := declared.subject
	if place < 0 {
		return errors.New("the place of the state is below 0")
	}
	if place >= len(s.states) {
		return errors.New("the place of the state is after the last state")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := b.refuseOther(s, object); err != nil {
		return err
	}
	o := s.sent[object]
	if o == nil {
		o = &sentObject{
			stateLabels: lineLabels(s.objectLabels(object), s.stateDetails),
			numbers:     make(map[string]*sentNumber),
			octets:      octetsOf(values),
		}
		if err := b.take(o.octets); err != nil {
			return err
		}
		s.sent[object] = o
	}
	o.sender = b.sender
	o.state = State(place)
	if o.state == s.notConfigured {
		b.block.dropNumbers(o)
	}
	return nil
}

// SetNumber changes one number of an object: it adds value to a counter, and a
// gauge becomes value. The same process MUST have sent the state of the object
// before.
func (b *SubjectBatch) SetNumber(name, about string, values []string, value float64) error {
	declared, object, err := b.find(name, about, values)
	if err != nil {
		return err
	}
	if declared.number == "" {
		return errors.New("this name is a set of states and not a number")
	}
	s := declared.subject
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := b.refuseOther(s, object); err != nil {
		return err
	}
	o := s.sent[object]
	if o == nil {
		return errors.New("the object is not there; send its state first")
	}
	if o.sender != b.sender {
		return errors.New("this process has not sent the state of the object; send it first")
	}
	if o.state == s.notConfigured {
		return errors.New("the object does not use the subject, so it has no numbers")
	}
	options := values[len(s.labels):]
	key := sentNumberKey(declared.number, options)
	number, held := o.numbers[key]
	if !held {
		number, err = s.newSentNumber(declared, key, object, options)
		if err != nil {
			return err
		}
	}
	next := value
	if declared.form.counter {
		if value < 0 {
			return errors.New("a counter cannot decrease")
		}
		next = number.value + value
		if math.IsInf(next, 0) {
			return errors.New("the counter would no longer be a finite number")
		}
	}
	if !held {
		if err := b.take(number.octets); err != nil {
			return err
		}
		o.numbers[key] = number
	}
	number.value = next
	return nil
}

// newSentNumber MUST be called with s.mu held. It builds one line of a number,
// and refuses an option that the subject cannot have. Only a subject that Ze
// compiled in has a closed list of options here: the message carries none.
func (s *Subject) newSentNumber(declared *sentName, key string, object ObjectName, options []string) (*sentNumber, error) {
	number := &sentNumber{form: declared.form, octets: octetsOf(object[:]) + octetsOf(options)}
	if s.declaredBy == "" {
		place, known := s.cellPlaces[key]
		if !known {
			return nil, errors.New("the subject has no such option")
		}
		number.labels = lineLabels(s.objectLabels(object), s.cellDetails[place:place+1])[0]
		return number, nil
	}
	details := make([]*dto.LabelPair, 0, len(options))
	for i, option := range options {
		if option == "" {
			return nil, errors.New("an option is empty")
		}
		if strings.ContainsFunc(option, isOutsideOption) {
			return nil, errors.New("an option has a space or a character outside ASCII")
		}
		details = append(details, labelPair(declared.details[i], option))
	}
	number.labels = lineLabels(s.objectLabels(object), [][]*dto.LabelPair{details})[0]
	return number, nil
}

// Remove takes an object away with its states and its numbers. name MUST be
// that of the states. An object that is not there is no fault.
func (b *SubjectBatch) Remove(name, about string, values []string) error {
	declared, object, err := b.find(name, about, values)
	if err != nil {
		return err
	}
	if declared.number != "" {
		return errors.New("a number goes with its object; delete the series of the states")
	}
	s := declared.subject
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := b.refuseOther(s, object); err != nil {
		return err
	}
	if o := s.sent[object]; o != nil {
		b.block.drop(o)
		delete(s.sent, object)
	}
	return nil
}

// Complete says that this process has sent every object of a subject that its
// configuration names. An object that only a process before it had sent goes in
// the same step.
func (b *SubjectBatch) Complete(target, about string) error {
	declared, err := b.declared(scrapeName(target, labelState), about)
	if err != nil {
		return err
	}
	s := declared.subject
	s.mu.Lock()
	defer s.mu.Unlock()
	for name, o := range s.sent {
		if o.sender.block != b.sender.block {
			continue
		}
		if o.sender != b.sender {
			b.block.drop(o)
			delete(s.sent, name)
		}
	}
	s.sentComplete[b.sender.block] = struct{}{}
	return nil
}

// declared answers a name that the plugin declared.
func (b *SubjectBatch) declared(name, about string) (*sentName, error) {
	declared := b.block.names[sentKey{name: name, about: about}]
	if declared == nil {
		return nil, errors.New("the plugin has not declared this metric")
	}
	if declared.subject.evicted.Load() {
		return nil, errNameTakenByZe
	}
	return declared, nil
}

// find answers a declared name, and the object that the first values name.
func (b *SubjectBatch) find(name, about string, values []string) (*sentName, ObjectName, error) {
	declared, err := b.declared(name, about)
	if err != nil {
		return nil, ObjectName{}, err
	}
	labels := len(declared.subject.labels)
	if len(values) != labels+len(declared.details) {
		return nil, ObjectName{}, errors.New("it does not have one value for each label")
	}
	var object ObjectName
	copy(object[:], values[:labels])
	if labels > 0 {
		if object[0] == "" {
			return nil, ObjectName{}, errors.New("the value of its first label is empty")
		}
	}
	return declared, object, nil
}

// refuseOther MUST be called with s.mu held. It refuses an object that is not
// the plugin's.
func (b *SubjectBatch) refuseOther(s *Subject, name ObjectName) error {
	if s.objects[name] != nil {
		return errors.New("the same plugin inside ze has this object")
	}
	if o := s.sent[name]; o != nil {
		if o.sender.block != b.sender.block {
			return errors.New("the plugin " + o.sender.block + " has this object")
		}
	}
	return nil
}

// take counts one more series, or refuses it at a limit of the plugin.
func (b *SubjectBatch) take(octets int) error {
	if b.block.series >= b.room.Series {
		return errors.New("the plugin holds the most labeled series that one plugin may hold")
	}
	if b.block.octets+octets > b.room.Octets {
		return errors.New("the label values of the plugin would be longer than those of one plugin may be")
	}
	b.block.series++
	b.block.octets += octets
	return nil
}

// drop gives back what an object counted for. The caller takes the object out
// of its subject.
func (held *sentBlock) drop(o *sentObject) {
	held.dropNumbers(o)
	held.series--
	held.octets -= o.octets
}

func (held *sentBlock) dropNumbers(o *sentObject) {
	for _, number := range o.numbers {
		held.series--
		held.octets -= number.octets
	}
	clear(o.numbers)
}

func octetsOf(values []string) int {
	octets := 0
	for _, value := range values {
		octets += len(value)
	}
	return octets
}

// sentNumberKey finds a line of a number inside one object. No option has the
// octet that parts them, because it is never in valid UTF-8.
func sentNumberKey(number string, options []string) string {
	if len(options) == 0 {
		return number
	}
	return number + "\xff" + strings.Join(options, "\xff")
}

// scrapeSent MUST be called with s.mu held. It adds the lines of each object
// that another process sent. Their states need no end of trust here: the
// process that sends them judges it.
func (s *Subject) scrapeSent(lines []scrapedLine) []scrapedLine {
	for name, o := range s.sent {
		if s.objects[name] != nil {
			continue // The same line twice fails the whole scrape.
		}
		for place, labels := range o.stateLabels {
			line := scrapedLine{desc: s.stateDesc, labels: labels}
			if State(place) == o.state {
				line.value = 1
			}
			lines = append(lines, line)
		}
		for _, number := range o.numbers {
			lines = append(lines, scrapedLine{
				desc: number.form.desc, labels: number.labels, value: number.value, counter: number.form.counter,
			})
		}
	}
	return lines
}
