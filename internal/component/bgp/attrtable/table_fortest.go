// Design: docs/architecture/pool-architecture.md -- what the tests of a plugin ask of its tables
// Related: lists.go -- Lists
// Related: values.go -- Values

package attrtable

// ReferencesForTest counts the references to a list, 0 for a list that is not
// stored. Only a test calls it: the count can change as soon as it is read.
func (l *Lists[L]) ReferencesForTest(ref ListRef[L]) uint32 {
	if ref.IsNone() {
		return 0
	}
	i, at := ref.split()
	l.sections[i].mu.Lock()
	defer l.sections[i].mu.Unlock()
	it := l.item(i, at)
	if it.count == nil {
		return 0
	}
	return *it.count & itemReferences
}

// FillForTest makes the table refuse each value that needs a new chunk, as a
// full one does, until the test calls the function it answers with. A value of
// a size that no stored value has needs one. No other test may store into the
// table meanwhile.
func (v *Values[K]) FillForTest() (empty func()) {
	limits := v.cells.limitForTest(0)
	return func() { v.cells.limitForTest(limits) }
}

// limitForTest sets how many positions each size class of a section can have,
// and answers with what it was. It is the same for all of them.
func (v *cells) limitForTest(limit uint32) uint32 {
	var before uint32
	for i := range v.classes {
		v.sections[i].mu.Lock()
		for class := range v.classes[i] {
			before = v.classes[i][class].limit
			v.classes[i][class].limit = limit
		}
		v.sections[i].mu.Unlock()
	}
	return before
}

// SettleForTest shortens every queue to its length at rest, as the worker does
// before it sleeps, and answers false when a reader keeps one longer. Each queue
// still holds up to queueRest entries then, as in a router.
func (g *Group) SettleForTest() bool {
	taken, _, long := g.round(queueRest)
	for long {
		if came, _ := g.move(); came == epochHeld {
			if taken == 0 {
				break
			}
		}
		taken, _, long = g.round(queueRest)
	}
	return !long
}
