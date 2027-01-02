// Design: docs/plugin-development/metrics.md — the objects of an owner that died or was removed
// Overview: subject.go — the subject and its objects
// Related: subject_sent_owner.go — the same steps for a plugin in its own process

package metrics

// MarkSubjectsUnreadable marks each object that is on as unreadable, in every
// subject of an owner. The process manager calls it when the plugin died, which
// the plugin cannot do itself.
func MarkSubjectsUnreadable(owner string) {
	processSubjects.markUnreadable(owner)
}

// RemoveSubjectObjects takes away every object of every subject of an owner,
// for a plugin that left the configuration. No subject of it is complete then.
func RemoveSubjectObjects(owner string) {
	processSubjects.removeObjects(owner)
}

// HoldSubjectObjects copies every object of every subject of an owner, for a
// reload that starts a plugin that was down and can still be refused.
func HoldSubjectObjects(owner string) HeldObjects {
	return processSubjects.holdObjects(owner)
}

// HeldObjects are the objects of an owner as they were at one moment, and
// whether each of its subjects was complete. The zero value holds nothing.
type HeldObjects struct {
	subjects []heldSubject
	sent     *heldBlock // only from HoldSentObjects
}

type heldSubject struct {
	subject  *Subject
	complete bool
	objects  []heldObject
}

type heldObject struct {
	name    ObjectName
	uses    [objectParts]Use
	state   State
	numbers []float64
}

// PutBack makes the subjects what they were when they were held: the same
// objects with their uses, states and numbers, and no other. A handle from
// before does nothing, and a raw total counts from its next reading.
func (h HeldObjects) PutBack() {
	if h.sent != nil {
		h.sent.putBack()
	}
	for i := range h.subjects {
		held := &h.subjects[i]
		held.subject.replaceObjects(held.objects, held.complete)
	}
}

func (set *subjectSet) ownedBy(owner string) []*Subject {
	all := set.list()
	owned := make([]*Subject, 0, len(all))
	for _, subject := range all {
		if subject.owner == owner {
			owned = append(owned, subject)
		}
	}
	return owned
}

func (set *subjectSet) markUnreadable(owner string) {
	for _, subject := range set.ownedBy(owner) {
		subject.MarkUnreadable()
	}
}

func (set *subjectSet) removeObjects(owner string) {
	for _, subject := range set.ownedBy(owner) {
		subject.replaceObjects(nil, false)
	}
}

func (set *subjectSet) holdObjects(owner string) HeldObjects {
	owned := set.ownedBy(owner)
	held := HeldObjects{subjects: make([]heldSubject, 0, len(owned))}
	for _, subject := range owned {
		held.subjects = append(held.subjects, subject.hold())
	}
	return held
}

func (s *Subject) hold() heldSubject {
	s.mu.Lock()
	defer s.mu.Unlock()
	held := heldSubject{subject: s, complete: s.complete, objects: make([]heldObject, 0, len(s.objects))}
	for _, o := range s.objects {
		numbers := make([]float64, len(o.cells))
		for i := range o.cells {
			numbers[i] = o.cells[i].load()
		}
		held.objects = append(held.objects, heldObject{name: o.name, uses: o.uses, state: o.state, numbers: numbers})
	}
	return held
}

// replaceObjects drops every object and makes the given ones, in one step for a
// scrape. A listing that runs now writes nothing.
func (s *Subject) replaceObjects(objects []heldObject, complete bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.changes++
	s.replaced++
	s.complete = complete
	clear(s.objects)
	for i := range objects {
		held := &objects[i]
		o := s.obtain(held.name)
		o.uses = held.uses
		s.settle(o, UseUnspecified)
		o.state = held.state
		for place, value := range held.numbers {
			o.cells[place].store(value)
		}
	}
}
