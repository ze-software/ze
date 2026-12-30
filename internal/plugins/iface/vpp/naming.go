// Design: docs/research/vpp-deployment-reference.md -- VPP interface naming and LCP TAP mapping
// Overview: ifacevpp.go -- VPP Backend implementation
// Related: query.go -- SwInterfaceDump consumers that feed populateNameMap
// Related: monitor.go -- async SwInterfaceEvent delivery that removes entries

package ifacevpp

import (
	"cmp"
	"maps"
	"slices"
	"strings"
	"sync"
)

// nameMap maintains a bidirectional mapping between ze short names (xe0, loop0)
// and VPP software interface indices (SwIfIndex). VPP's long names
// (TenGigabitEthernet3/0/0) are stored for display but lookup is by SwIfIndex.
type nameMap struct {
	mu       sync.RWMutex
	toIndex  map[string]uint32 // ze name -> SwIfIndex
	toName   map[uint32]string // SwIfIndex -> ze name
	vppNames map[uint32]string // SwIfIndex -> VPP long name
	released map[uint32]bool   // SwIfIndex Ze deleted, until VPP's event says so
}

func newNameMap() *nameMap {
	return &nameMap{
		toIndex:  make(map[string]uint32),
		toName:   make(map[uint32]string),
		vppNames: make(map[uint32]string),
		released: make(map[uint32]bool),
	}
}

// release drops the name of swIfIndex, an interface Ze itself deleted. VPP
// reports that deletion later, and can give the index to the next interface
// before it does. removeReported therefore ignores that one report.
func (m *nameMap) release(swIfIndex uint32) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.released[swIfIndex] = true
	m.drop(swIfIndex)
}

// consumeReleased reports whether swIfIndex was previously released by a
// Ze-initiated delete, consuming that one-shot marker when present.
func (m *nameMap) consumeReleased(swIfIndex uint32) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.released[swIfIndex] {
		return false
	}
	delete(m.released, swIfIndex)
	return true
}

// removeReported drops the name of swIfIndex, which VPP reports as deleted,
// unless the report is about an interface Ze deleted (release). It returns the
// removed name (empty when wasReleased is true or unknown) and whether the
// deletion matched a Ze-initiated release.
func (m *nameMap) removeReported(swIfIndex uint32) (name string, wasReleased bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.released[swIfIndex] {
		delete(m.released, swIfIndex)
		return "", true
	}
	name = m.toName[swIfIndex]
	m.drop(swIfIndex)
	return name, false
}

// evictNameOnly removes zeName from toIndex when it still maps to expectedIdx,
// and drops toName/vppNames for expectedIdx only when toName[expectedIdx]
// still points to zeName. A live new occupant at expectedIdx is preserved.
func (m *nameMap) evictNameOnly(zeName string, expectedIdx uint32) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if cur, ok := m.toIndex[zeName]; ok && cur == expectedIdx {
		delete(m.toIndex, zeName)
	}
	if curName, ok := m.toName[expectedIdx]; ok && curName == zeName {
		delete(m.toName, expectedIdx)
		delete(m.vppNames, expectedIdx)
	}
}

// namesAtIndex returns every zeName currently mapped to swIfIndex in toIndex
// (plus toName[swIfIndex] if distinct). Used to evict stale aliases when VPP
// reports a live new occupant at swIfIndex.
func (m *nameMap) namesAtIndex(swIfIndex uint32) []string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var out []string
	for name, idx := range m.toIndex {
		if idx == swIfIndex {
			out = append(out, name)
		}
	}
	if cur, ok := m.toName[swIfIndex]; ok && cur != "" {
		if !slices.Contains(out, cur) {
			out = append(out, cur)
		}
	}
	return out
}

// drop forgets swIfIndex. The caller MUST hold mu.
func (m *nameMap) drop(swIfIndex uint32) {
	name, known := m.toName[swIfIndex]
	if known && m.toIndex[name] == swIfIndex {
		delete(m.toIndex, name)
	}
	delete(m.toName, swIfIndex)
	delete(m.vppNames, swIfIndex)
}

// forgetReleased starts afresh for a monitor that starts now, which gets no
// report of an earlier deletion.
func (m *nameMap) forgetReleased() {
	m.mu.Lock()
	defer m.mu.Unlock()
	clear(m.released)
}

// hasPrefix reports whether a ze name starts with prefix.
func (m *nameMap) hasPrefix(prefix string) bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for name := range m.toIndex {
		if strings.HasPrefix(name, prefix) {
			return true
		}
	}
	return false
}

// Add registers a ze name to SwIfIndex mapping.
func (m *nameMap) Add(zeName string, swIfIndex uint32, vppName string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.toIndex[zeName] = swIfIndex
	m.toName[swIfIndex] = zeName
	m.vppNames[swIfIndex] = vppName
}

// Remove deletes a mapping by ze name.
func (m *nameMap) Remove(zeName string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	idx, ok := m.toIndex[zeName]
	if !ok {
		return
	}
	delete(m.toIndex, zeName)
	delete(m.toName, idx)
	delete(m.vppNames, idx)
}

// lookupIndex returns the SwIfIndex for a ze name, or false if not found.
func (m *nameMap) lookupIndex(zeName string) (uint32, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	idx, ok := m.toIndex[zeName]
	return idx, ok
}

// lookupName returns the ze name for a SwIfIndex, or false if not found.
func (m *nameMap) lookupName(swIfIndex uint32) (string, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	name, ok := m.toName[swIfIndex]
	return name, ok
}

// lookupVPPName returns the VPP long name for a SwIfIndex.
func (m *nameMap) lookupVPPName(swIfIndex uint32) (string, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	name, ok := m.vppNames[swIfIndex]
	return name, ok
}

// learnNativeName records the name VPP actually returned for an index. A
// configured logical reverse identity belongs to the monitor and is preserved;
// a newly discovered external device initially names itself in both views.
func (m *nameMap) learnNativeName(swIfIndex uint32, native string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.vppNames[swIfIndex] = native
	if _, registered := m.toName[swIfIndex]; registered {
		return
	}
	m.toIndex[native] = swIfIndex
	m.toName[swIfIndex] = native
}

// lookupNativeIndex reads the existing native-name view without acquiring a
// VPP channel. Only current bidirectional entries participate: a logical key
// remapped to another index cannot keep its previous native identity alive.
func (m *nameMap) lookupNativeIndex(native string) (uint32, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for index, candidate := range m.vppNames {
		if candidate != native {
			continue
		}
		logical, registered := m.toName[index]
		if !registered {
			continue
		}
		current, mapped := m.toIndex[logical]
		if !mapped {
			continue
		}
		if current != index {
			continue
		}
		return index, true
	}
	return 0, false
}

// All returns all ze name to SwIfIndex mappings.
func (m *nameMap) All() map[string]uint32 {
	m.mu.RLock()
	defer m.mu.RUnlock()
	result := make(map[string]uint32, len(m.toIndex))
	maps.Copy(result, m.toIndex)
	return result
}

// Len returns the number of mapped interfaces.
func (m *nameMap) Len() int {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return len(m.toIndex)
}

type namedIndex struct {
	index uint32
	name  string
}

// snapshot returns all mapped (SwIfIndex, zeName) pairs sorted by index then
// name without holding the map lock across caller work.
func (m *nameMap) snapshot() []namedIndex {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]namedIndex, 0, len(m.toIndex))
	for name, idx := range m.toIndex {
		out = append(out, namedIndex{index: idx, name: name})
	}
	slices.SortFunc(out, func(a, b namedIndex) int {
		if c := cmp.Compare(a.index, b.index); c != 0 {
			return c
		}
		return cmp.Compare(a.name, b.name)
	})
	return out
}
