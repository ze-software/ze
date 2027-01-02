// Design: docs/plugin-development/metrics.md — when an object of a subject comes and when it goes
// Overview: subject.go — the subject and its objects

package metrics

import "time"

// Extend adds each object of the configuration that is not there, and raises
// the use of one that is. It takes nothing away and lowers no use, so an owner
// can call it as soon as its own part of a commit worked, while another plugin
// can still refuse the commit. The owner MUST call Reconcile when the whole
// reload has ended, accepted or refused.
func (s *Subject) Extend(objects []ObjectUse) {
	s.checkObjects(objects)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.changes++
	for i := range objects {
		s.raise(&objects[i], partConfigured)
	}
}

// Reconcile makes the configured part exactly the given objects, in one step
// for a scrape. An object that is not in the list goes, unless a listing found
// it as a device. One that stays keeps its state and its numbers where its use
// did not change. objects MUST be every object of the configuration that Ze
// publishes. The first call also says that the subject is complete, so an owner
// MUST call it for each subject that it declares, with no object too.
func (s *Subject) Reconcile(objects []ObjectUse) {
	s.checkObjects(objects)
	s.mu.Lock()
	defer s.mu.Unlock()
	// Also when the list is that of before: the configuration can have given a
	// name to another device, and a running listing read the old one.
	s.changes++
	s.reconcile(partConfigured, objects)
	s.complete = true
}

// AddDevice adds one device of the system, for a link event that names it
// before any listing had it. It answers whether the device was new, or had a
// lower use. Otherwise nothing changed, and it allocated nothing.
//
// An owner that gives the devices of an earlier listing to Listing.Reconcile
// again MUST add a new device to them, or that listing takes it away.
func (s *Subject) AddDevice(name ObjectName, use Use) bool {
	device := ObjectUse{Name: name, Use: use}
	s.checkObject(&device)
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.raise(&device, partDevice) {
		return false
	}
	s.changes++
	return true
}

// Listing is one listing of the devices of the system that runs now. Only
// Subject.StartListing makes one.
type Listing struct {
	subject *Subject
	changes uint64
}

// StartListing notes what the configuration and the link events have said so
// far. An owner MUST call it before it asks the system for its devices, and
// Listing.Reconcile after that.
func (s *Subject) StartListing() Listing {
	s.mu.Lock()
	defer s.mu.Unlock()
	return Listing{subject: s, changes: s.changes}
}

// Reconcile ends a listing that worked: it makes the device part exactly the
// given devices, and starts the time of SubjectDeclaration.FreshFor again. A
// subject whose objects are only in the configuration gives no device.
//
// It answers false when the configuration changed or a link event added a
// device since StartListing. The listing can then have the device of an old
// configuration for a name, so nothing changed here, and the owner MUST NOT
// write a state or a number from it either. The next listing does.
func (l Listing) Reconcile(devices []ObjectUse) bool {
	s := l.subject
	s.checkObjects(devices)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.changes != l.changes {
		return false
	}
	now := s.clock.Now()
	if s.stale(now) {
		// The states are from before the gap. Without this, a scrape could
		// show them as new until the owner has set each one.
		s.markUnreadable()
	}
	s.polledAt = now
	s.reconcile(partDevice, devices)
	return true
}

// stale MUST be called with s.mu held. It reports that the last listing that
// worked ended too long ago for its states to be trusted.
func (s *Subject) stale(now time.Time) bool {
	if s.freshFor == 0 {
		return false
	}
	return now.Sub(s.polledAt) >= s.freshFor
}

// raise MUST be called with s.mu held. It gives a part of an object at least
// the wanted use, and reports whether that changed the part.
func (s *Subject) raise(wanted *ObjectUse, part objectPart) bool {
	o := s.obtain(wanted.Name)
	if o.uses[part] >= wanted.Use {
		return false
	}
	before := o.use()
	o.uses[part] = wanted.Use
	s.settle(o, before)
	return true
}

// reconcile MUST be called with s.mu held. An object that is in the list twice
// gets the higher use.
func (s *Subject) reconcile(part objectPart, objects []ObjectUse) {
	for i := range objects {
		o := s.obtain(objects[i].Name)
		o.given = max(o.given, objects[i].Use)
	}
	for _, o := range s.objects {
		before := o.use()
		o.uses[part] = o.given
		o.given = UseUnspecified
		s.settle(o, before)
	}
}

// obtain MUST be called with s.mu held. It returns the object of a name, and
// makes one that no part has yet. The caller MUST give that one a part and
// settle it before it lets go of the lock.
func (s *Subject) obtain(name ObjectName) *object {
	name = name.printable()
	o := s.objects[name]
	if o != nil {
		return o
	}
	o = &object{name: name, stateLabels: lineLabels(s.objectLabels(name), s.stateDetails)}
	// A cell that was never read has the start 0, so its first reading adds
	// nothing.
	o.start.Store(1)
	s.lives++
	o.life = s.lives
	s.objects[name] = o
	return o
}

// settle MUST be called with s.mu held, after a part of o changed. before is
// the use that o had. A state and a number change here only when the use of the
// object does, so an object that stays as it is keeps both.
func (s *Subject) settle(o *object, before Use) {
	after := o.use()
	if after == before {
		return
	}
	switch after {
	case UseUnspecified:
		delete(s.objects, o.name)
	case UseOff:
		o.state = s.notConfigured
		o.cells = nil
		o.cellLabels = nil
	case UseDisabled:
		o.state = s.disabled
		s.startNumbers(o)
	case UseOn:
		o.state = s.unreadable
		s.startNumbers(o)
	}
}

// startNumbers MUST be called with s.mu held. It gives an object all its
// numbers at 0, unless it has them.
func (s *Subject) startNumbers(o *object) {
	if o.cells != nil {
		return
	}
	s.lives++
	o.numbersLife = s.lives
	o.cells = make([]cell, len(s.cellForms))
	o.cellLabels = lineLabels(s.objectLabels(o.name), s.cellDetails)
}

func (s *Subject) checkObjects(objects []ObjectUse) {
	for i := range objects {
		s.checkObject(&objects[i])
	}
}

// checkObject panics for an object that this subject cannot have. Each case is
// a defect of its owner, and none comes from a name: the configuration and the
// system give no interface an empty one.
func (s *Subject) checkObject(wanted *ObjectUse) {
	for _, value := range wanted.Name[len(s.labels):] {
		if value != "" {
			panic("BUG: metrics: an object has more values than there are labels: " + s.title())
		}
	}
	if len(s.labels) > 0 {
		if wanted.Name[0] == "" {
			panic("BUG: metrics: an object has no value for its first label: " + s.title())
		}
	}
	switch wanted.Use {
	case UseOff:
		if s.notConfigured == stateAbsent {
			panic("BUG: metrics: an object is off, and there is no state not-configured: " + s.title())
		}
	case UseDisabled:
		if s.disabled == stateAbsent {
			panic("BUG: metrics: an object is disabled, and there is no state disabled: " + s.title())
		}
	case UseOn:
		return
	case UseUnspecified:
		panic("BUG: metrics: an object has no use: " + s.title())
	default:
		panic("BUG: metrics: an object has an unknown use: " + s.title())
	}
}
