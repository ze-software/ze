// Design: docs/plugin-development/metrics.md — the objects of a plugin whose own process ended, or that was removed
// Overview: subject_sent.go — the objects that another process sends
// Related: subject_owner.go — the same steps for an owner inside the daemon

package metrics

import "maps"

// MarkSentObjectsUnreadable marks each object that is on as unreadable, of those
// that the process of a plugin sent. block is the name of the plugin in the
// configuration. The process manager calls it when that process ended, and what
// the process sent before and arrives after it is refused.
func MarkSentObjectsUnreadable(block string) {
	processSubjects.markSentUnreadable(block)
}

// RemoveSentObjects takes away every object that the process of a plugin sent,
// and each subject that no other plugin declared, for a plugin that left the
// configuration.
func RemoveSentObjects(block string) {
	processSubjects.removeSent(block)
}

// HoldSentObjects is HoldSubjectObjects for a plugin in its own process. It
// holds what the plugin had declared too, and holding nothing is an answer:
// HeldObjects.PutBack then takes away what the next process sent.
func HoldSentObjects(block string) HeldObjects {
	return processSubjects.holdSent(block)
}

// heldBlock is what one plugin in its own process had sent.
type heldBlock struct {
	set      *subjectSet
	block    string
	names    map[sentKey]*sentName
	subjects []heldSent
}

type heldSent struct {
	subject  *Subject
	complete bool
	objects  map[ObjectName]*sentObject
}

// subjects answers each subject of the plugin once.
func (held *sentBlock) subjects() map[*Subject]struct{} {
	subjects := make(map[*Subject]struct{})
	for _, declared := range held.names {
		subjects[declared.subject] = struct{}{}
	}
	return subjects
}

func (set *subjectSet) markSentUnreadable(block string) {
	set.sentMu.Lock()
	defer set.sentMu.Unlock()
	held := set.blocks[block]
	if held == nil {
		return // It sent no subject.
	}
	held.current = nil
	for s := range held.subjects() {
		s.markSent(block)
	}
}

func (s *Subject) markSent(block string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, o := range s.sent {
		if o.sender.block != block {
			continue
		}
		if o.state == s.notConfigured {
			continue
		}
		if o.state == s.disabled {
			continue
		}
		o.state = s.unreadable
	}
}

func (set *subjectSet) removeSent(block string) {
	set.sentMu.Lock()
	defer set.sentMu.Unlock()
	set.removeSentLocked(block)
}

// removeSentLocked MUST be called with set.sentMu held.
func (set *subjectSet) removeSentLocked(block string) {
	held := set.blocks[block]
	if held == nil {
		return
	}
	for s := range held.subjects() {
		s.removeSent(block)
		if s.declaredBy != "" {
			set.leave(s)
		}
	}
	delete(set.blocks, block)
}

func (s *Subject) removeSent(block string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	maps.DeleteFunc(s.sent, func(_ ObjectName, o *sentObject) bool { return o.sender.block == block })
	delete(s.sentComplete, block)
}

func (set *subjectSet) holdSent(block string) HeldObjects {
	set.sentMu.RLock()
	defer set.sentMu.RUnlock()
	sent := &heldBlock{set: set, block: block}
	held := set.blocks[block]
	if held == nil {
		return HeldObjects{sent: sent}
	}
	sent.names = maps.Clone(held.names)
	for s := range held.subjects() {
		sent.subjects = append(sent.subjects, s.holdSent(block))
	}
	return HeldObjects{sent: sent}
}

func (s *Subject) holdSent(block string) heldSent {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, complete := s.sentComplete[block]
	held := heldSent{subject: s, complete: complete, objects: make(map[ObjectName]*sentObject)}
	for name, o := range s.sent {
		if o.sender.block == block {
			held.objects[name] = o.clone()
		}
	}
	return held
}

// clone copies what a message can change.
func (o *sentObject) clone() *sentObject {
	copied := *o
	copied.numbers = make(map[string]*sentNumber, len(o.numbers))
	for key, number := range o.numbers {
		value := *number
		copied.numbers[key] = &value
	}
	return &copied
}

// putBack makes what the plugin sent what it was when it was held. No process
// can change it before a new one starts.
func (h *heldBlock) putBack() {
	h.set.sentMu.Lock()
	defer h.set.sentMu.Unlock()
	h.set.removeSentLocked(h.block)
	names := maps.Clone(h.names)
	if names == nil {
		return // It had declared nothing.
	}
	held := &sentBlock{names: names}
	for i := range h.subjects {
		s := h.subjects[i].subject
		if s.declaredBy != "" {
			if err := h.set.comeBack(s); err != nil {
				// Another metric took its place in between, and keeps it. The next
				// process of the plugin is told why when it declares the subject.
				maps.DeleteFunc(names, func(_ sentKey, declared *sentName) bool { return declared.subject == s })
				continue
			}
		}
		s.putBackSent(&h.subjects[i], h.block, held)
	}
	h.set.blocks[h.block] = held
}

func (s *Subject) putBackSent(from *heldSent, block string, held *sentBlock) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if from.complete {
		s.sentComplete[block] = struct{}{}
	}
	for name, o := range from.objects {
		if s.sent[name] != nil {
			continue // Another plugin sent the same object in between.
		}
		s.sent[name] = o.clone()
		held.series += 1 + len(o.numbers)
		held.octets += o.octets
		for _, number := range o.numbers {
			held.octets += number.octets
		}
	}
}
