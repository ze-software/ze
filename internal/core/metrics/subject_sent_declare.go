// Design: docs/plugin-development/metrics.md — what a plugin in its own process declares, and each refusal
// Overview: subject_sent.go — the objects that another process sends
// Related: subject_declare.go — the same form for a subject of this process

package metrics

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
)

// errNameTakenByZe answers a plugin whose subject lost a name to Ze itself
// (subjectSet.takeRawName).
var errNameTakenByZe = errors.New("ze has a metric of its own under a name of this subject")

// DeclareStates declares a subject by its states: name is ze_<target>_state,
// labels name one object, and states is the closed list. A subject that Ze
// compiled in MUST have the same labels and states, and the plugin MUST own it.
// One that nobody declared is new, and belongs to this plugin until it is
// removed. A second declaration that is equal is no fault.
func (b *SubjectBatch) DeclareStates(name, about string, labels, states []string) error {
	target, isPrefixed := strings.CutPrefix(name, scrapePrefix)
	if !isPrefixed {
		return errors.New("the name does not start with ze_")
	}
	target, isState := strings.CutSuffix(target, "_"+labelState)
	if !isState {
		return errors.New("the name of a set of states does not end in _state")
	}
	declaration := SubjectDeclaration{Target: target, About: about, Labels: labels, States: states, Owner: b.sender.block}
	if err := declaration.check(); err != nil {
		return err
	}
	key := sentKey{name: name, about: about}
	declared := b.block.names[key]
	if declared != nil {
		if declared.subject.evicted.Load() {
			return errNameTakenByZe
		}
		return declared.subject.refuseDifferent(labels, states)
	}
	if err := b.takeName(); err != nil {
		return err
	}
	subject, err := b.sender.set.joinStates(&declaration, b.sender)
	if err != nil {
		return err
	}
	b.block.names[key] = &sentName{subject: subject}
	return nil
}

// DeclareNumber declares one number of a subject whose states the plugin has
// declared. labels are those of the object, and then the details.
func (b *SubjectBatch) DeclareNumber(name, about string, kind NumberKind, labels []string) error {
	subject := b.subjectOf(name, about, labels)
	if subject == nil {
		return errors.New("the plugin declared no states with this about whose labels this number starts with; declare them first")
	}
	if subject.evicted.Load() {
		return errNameTakenByZe
	}
	number := NumberDeclaration{Type: strings.TrimPrefix(name, scrapeName(subject.target, "")), Kind: kind}
	for _, label := range labels[len(subject.labels):] {
		number.Details = append(number.Details, DetailDeclaration{Label: label})
	}
	if err := number.checkShape(subject.labels); err != nil {
		return err
	}
	key := sentKey{name: name, about: about}
	declared := b.block.names[key]
	if declared != nil {
		if !slices.Equal(declared.details, labels[len(subject.labels):]) {
			return fmt.Errorf("declared before with the details %v and not %v", declared.details, labels[len(subject.labels):])
		}
		return nil // The end of the name decides the kind, and checkShape compared them.
	}
	if err := b.takeName(); err != nil {
		return err
	}
	desc, err := b.sender.set.joinNumber(subject, &number)
	if err != nil {
		return err
	}
	b.block.names[key] = &sentName{
		subject: subject,
		number:  number.Type,
		details: slices.Clone(labels[len(subject.labels):]),
		form:    cellForm{desc: desc.desc, counter: kind != NumberGauge},
	}
	return nil
}

func (b *SubjectBatch) takeName() error {
	if len(b.block.names) >= b.room.Names {
		return errors.New("the plugin declares the most metrics that one plugin may declare")
	}
	return nil
}

// subjectOf answers the subject of the plugin that a number belongs to, or nil.
// The labels of the object come first in those of the number. A target that
// exists once has none, so the longest target that the name starts with is
// taken.
func (b *SubjectBatch) subjectOf(name, about string, labels []string) *Subject {
	var found *Subject
	for key, declared := range b.block.names {
		if key.about != about {
			continue
		}
		if declared.number != "" {
			continue
		}
		s := declared.subject
		if !strings.HasPrefix(name, scrapeName(s.target, "")) {
			continue
		}
		if len(labels) < len(s.labels) {
			continue
		}
		if !slices.Equal(labels[:len(s.labels)], s.labels) {
			continue
		}
		if found != nil {
			if len(found.target) > len(s.target) {
				continue
			}
		}
		found = s
	}
	return found
}

// refuseDifferent compares a declaration with the subject as it is declared.
func (s *Subject) refuseDifferent(labels, states []string) error {
	if !slices.Equal(s.labels, labels) {
		return fmt.Errorf("the subject has the labels %v and not %v", s.labels, labels)
	}
	if !slices.Equal(s.states, states) {
		return fmt.Errorf("the subject has the states %v and not %v", s.states, states)
	}
	return nil
}

// joinStates answers the subject that a declaration from another process is
// about, and declares it when nobody has. set.sentMu MUST be held.
func (set *subjectSet) joinStates(d *SubjectDeclaration, sender *SubjectSender) (*Subject, error) {
	set.mu.Lock()
	defer set.mu.Unlock()
	for _, subject := range set.subjects {
		if subject.target != d.Target {
			continue
		}
		if subject.about != d.About {
			continue
		}
		if subject.declaredBy != "" {
			return nil, errors.New("the plugin " + subject.declaredBy + " declared this subject")
		}
		if subject.owner != sender.plugin {
			return nil, errors.New("this subject belongs to the plugin " + subject.owner + " of ze")
		}
		if err := subject.refuseDifferent(d.Labels, d.States); err != nil {
			return nil, err
		}
		return subject, nil
	}
	names, err := set.admit(d)
	if err != nil {
		return nil, err
	}
	maps.Copy(set.names, names)
	subject := newSubject(d, names, set.clock)
	subject.declaredBy = sender.block
	set.subjects = append(slices.Clip(set.subjects), subject)
	return subject, nil
}

// joinNumber answers the name of a number in the scrape. A subject that Ze
// compiled in MUST have that number, and another one gets it. set.sentMu MUST
// be held.
func (set *subjectSet) joinNumber(s *Subject, number *NumberDeclaration) (subjectName, error) {
	set.mu.Lock()
	defer set.mu.Unlock()
	name := scrapeName(s.target, number.Type)
	if s.declaredBy == "" {
		if err := s.refuseNumber(number); err != nil {
			return subjectName{}, err
		}
		return set.names[name], nil
	}
	wanted := scrapeNamesOf(&SubjectDeclaration{Target: s.target, Numbers: []NumberDeclaration{*number}})[name]
	admitted, err := set.admitName(name, wanted)
	if err != nil {
		return subjectName{}, err
	}
	set.names[name] = admitted
	s.names[name] = admitted
	return admitted, nil
}

// refuseNumber compares a number with the one that the compiled subject has. The
// details that it has here carry no options.
func (s *Subject) refuseNumber(number *NumberDeclaration) error {
	for i := range s.numbers {
		own := &s.numbers[i]
		if own.Type != number.Type {
			continue
		}
		sameDetails := slices.EqualFunc(own.Details, number.Details, func(a, b DetailDeclaration) bool { return a.Label == b.Label })
		if !sameDetails {
			return errors.New("the number has other details in the subject of ze")
		}
		return nil
	}
	return errors.New("the subject of ze has no such number")
}

// leave takes a subject that another process declared out of the set, with the
// names that no other subject has. set.sentMu MUST be held.
func (set *subjectSet) leave(s *Subject) {
	set.mu.Lock()
	defer set.mu.Unlock()
	set.leaveLocked(s)
}

// leaveLocked MUST be called with set.mu held.
func (set *subjectSet) leaveLocked(s *Subject) {
	// A new list: a scrape can read the old one now (list).
	left := make([]*Subject, 0, len(set.subjects))
	for _, other := range set.subjects {
		if other != s {
			left = append(left, other)
		}
	}
	set.subjects = left
	for name := range s.names {
		used := slices.ContainsFunc(left, func(other *Subject) bool {
			_, has := other.names[name]
			return has
		})
		if !used {
			delete(set.names, name)
		}
	}
}

// comeBack puts a subject into the set again after leave, or answers why it
// cannot. set.sentMu MUST be held.
func (set *subjectSet) comeBack(s *Subject) error {
	set.mu.Lock()
	defer set.mu.Unlock()
	if s.evicted.Load() {
		return errNameTakenByZe
	}
	for _, other := range set.subjects {
		if other.target != s.target {
			continue
		}
		if other.about == s.about {
			return errors.New("another plugin declared the subject in between")
		}
	}
	for name, wanted := range s.names {
		if _, err := set.admitName(name, wanted); err != nil {
			return err
		}
	}
	for name, wanted := range s.names {
		if _, taken := set.names[name]; !taken {
			set.names[name] = wanted
		}
	}
	set.subjects = append(slices.Clip(set.subjects), s)
	return nil
}

// evict MUST be called with set.mu held. Ze itself wants a metric under a name
// that only subjects of other processes have. They lose it, and everything that
// they show: a plugin outside Ze must not stop the daemon. It answers false
// when a subject of Ze has the name.
func (set *subjectSet) evict(name string) bool {
	var losers []*Subject
	for _, s := range set.subjects {
		if _, has := s.names[name]; !has {
			continue
		}
		if s.declaredBy == "" {
			return false
		}
		losers = append(losers, s)
	}
	for _, s := range losers {
		s.evicted.Store(true)
		set.leaveLocked(s)
	}
	return true
}
