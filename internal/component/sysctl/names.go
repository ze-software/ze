// Design: docs/architecture/core-design.md -- the sysctl section, a kernel value with two names
// Related: sysctl.go -- the store, which keeps one entry for each kernel value
// Related: register.go -- verifySettings, which refuses two values for one of them

package sysctl

import (
	"maps"
	"slices"

	"github.com/ze-software/ze/internal/core/opererr"
	sysctlreg "github.com/ze-software/ze/internal/core/sysctl"
)

// claim is a value that a source asks for, and the name of the key that the source uses.
type claim struct {
	name, value string
	floor       bool
}

// oneNameEach picks one setting for each kernel value, by its canonical name. unused holds, by
// name, each setting that gives a kernel value another value than the picked one, and why it is
// left out. An equal setting under the other name is no loss, so it is in neither.
func oneNameEach(settings map[string]string) (wanted map[string]claim, unused map[string]string) {
	wanted, unused = make(map[string]claim, len(settings)), make(map[string]string)
	for _, name := range slices.Sorted(maps.Keys(settings)) {
		key, winner := sysctlreg.Canonical(name), claim{name: name, value: settings[name]}
		other, two := wanted[key]
		if !two {
			wanted[key] = winner
			continue
		}
		if goesBefore(other, winner) {
			winner, other = other, winner
		}
		wanted[key] = winner
		if !equalSettings(winner, other) {
			unused[other.name] = "the setting " + winner.name + " " + winner.value +
				" sets the same kernel value, and Ze uses that one"
		}
	}
	return wanted, unused
}

// goesBefore says which of two settings of one kernel value Ze uses, when a start finds two
// values. A value that Ze takes goes before one that it refuses, then a value that is not 0
// before 0, so that a router does not stop to forward for a config that says both.
func goesBefore(a, b claim) bool {
	validA, validB := sysctlreg.Validate(a.name, a.value) == nil, sysctlreg.Validate(b.name, b.value) == nil
	if validA != validB {
		return validA
	}
	zeroA, zeroB := sameValue(a.value, "0"), sameValue(b.value, "0")
	if zeroA != zeroB {
		return zeroB
	}
	return a.name == sysctlreg.Canonical(a.name)
}

// equalSettings reports whether two settings of one kernel value give it one value. Numbers in
// two units are not compared: Linux rounds them, and the size of a packet is its own.
func equalSettings(a, b claim) bool {
	for _, name := range []string{a.name, b.name} {
		if def, _ := sysctlreg.Definition(name); def.OtherUnit { // A key that is not registered has one name.
			return false
		}
	}
	return sameValue(a.value, b.value)
}

// refuseTwoNames refuses settings that give one kernel value two values. It accepts two that
// mayWait accepts. fix is the command that removes the setting of a name.
func refuseTwoNames(settings map[string]string, mayWait func(name, value string) bool, fix func(name string) string) error {
	wanted, unused := oneNameEach(settings)
	for _, name := range slices.Sorted(maps.Keys(unused)) {
		used, value := wanted[sysctlreg.Canonical(name)], settings[name]
		if mayWait(name, value) && mayWait(used.name, used.value) {
			continue
		}
		return opererr.New(
			"the sysctl settings "+used.name+" "+used.value+" and "+name+" "+value+" set the same kernel value",
			"Linux has one value under these two names, so only one of the settings can take effect",
			fix(name))
	}
	return nil
}

// noteUnused keeps the settings that a start leaves out, and those used in their place, for a
// transaction that brings this config back. Caller MUST hold s.mu (write lock).
func (s *store) noteUnused(settings map[string]string, wanted map[string]claim) {
	for name := range s.unused {
		s.started[name] = settings[name]
		if used, found := wanted[sysctlreg.Canonical(name)]; found {
			s.started[used.name] = used.value
		}
	}
}

// replaceUnused makes unused the settings that Ze leaves out, and takes back the warning of each
// former one that is not left out for the same reason. Caller MUST hold s.mu (write lock).
func (s *store) replaceUnused(unused map[string]string) {
	for name := range s.told {
		if s.unused[name] == unused[name] {
			continue
		}
		delete(s.told, name)
		s.clearNotApplied(name)
	}
	s.unused = unused
}

// tellUnused warns once of each setting that Ze leaves out. Caller MUST hold s.mu (write lock).
func (s *store) tellUnused() {
	for _, name := range slices.Sorted(maps.Keys(s.unused)) {
		if s.told[name] {
			continue
		}
		s.told[name] = true
		s.warnNotApplied(name, "the setting of "+name+" is not applied: "+s.unused[name])
	}
}
