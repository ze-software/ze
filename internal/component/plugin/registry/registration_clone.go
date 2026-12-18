// Design: docs/architecture/plugin/plugin-system.md -- registration fields, the seal after start-up
// Related: registry.go -- Register, Lookup, All, the paths that store and hand out clones
// Related: seal.go -- Seal, the other half of keeping the registry what init() made it

package registry

import (
	"reflect"
	"sync"

	"github.com/ze-software/ze/internal/component/config/yang/model"
)

// cloneRegistration answers a copy of reg that shares no slice, map or
// pointer with it, nested ones included (a CommandDecl's Columns, a
// FilterInsertion's Values, a DoctorCheckDef's Codes), so the holder of one
// copy cannot change what the holder of the other reads. Register stores a
// clone and Lookup and All hand one out, so nothing outside this package can
// change a stored registration. Function values are shared: a function value
// cannot be changed through a copy. Safe for concurrent use while nobody
// writes reg, which the registry guarantees by never writing a stored
// registration in place.
//
// The copy walks the type by reflection rather than naming each field, so a
// field added to Registration or to a type it holds is copied with no edit
// here; TestRegistrationCloneCoversEveryReferenceField proves it.
func cloneRegistration(reg *Registration) *Registration {
	clone := new(Registration)
	*clone = *reg
	detachReferences(reflect.ValueOf(clone).Elem())
	return clone
}

// cloneRegistrationWithoutYANG is cloneRegistration with the compiled YANG
// declaration dropped before it is copied.
func cloneRegistrationWithoutYANG(reg *Registration) *Registration {
	clone := new(Registration)
	*clone = *reg
	clone.YANG = nil
	detachReferences(reflect.ValueOf(clone).Elem())
	return clone
}

// cloneDoctorCheck answers a copy of check that shares no slice with it, for
// an accessor that hands one doctor check out without the whole registration.
// Safe for concurrent use under the same condition as cloneRegistration.
func cloneDoctorCheck(check *DoctorCheckDef) DoctorCheckDef {
	var clone DoctorCheckDef
	deepCopyInto(reflect.ValueOf(&clone).Elem(), reflect.ValueOf(check).Elem())
	return clone
}

// cloneYANGModule detaches one immutable compiled declaration for display
// callers that do not need the rest of the registration.
func cloneYANGModule(module *model.Module) *model.Module {
	clone := new(model.Module)
	deepCopyInto(reflect.ValueOf(clone).Elem(), reflect.ValueOf(module).Elem())
	return clone
}

// deepCopyInto writes a copy of source into target, which MUST be settable and
// of source's type. The copy shares what cloneRegistration says a clone
// shares, and nothing else.
func deepCopyInto(target, source reflect.Value) {
	target.Set(source)
	detachReferences(target)
}

// detachReferences replaces every slice, map and pointer value holds, at any
// depth, with a copy of its own. value MUST be settable, and is a plain copy of
// the original on entry: its scalars, strings and function values are already
// right, so the walk visits only the fields that can refer to something
// (referenceFields). One config validation copies every registration several
// times, and many of a registration's fields can refer to nothing.
//
// The recursion follows the populated references in the source. Compiled
// YANG nodes and types can nest recursively but declarations have no cycles.
// An interface, a channel or an unsafe pointer cannot be copied without
// sharing what it refers to, so a Registration that holds one is a Ze defect
// and panics.
func detachReferences(value reflect.Value) {
	switch value.Kind() {
	case reflect.Slice:
		if value.IsNil() {
			return
		}
		copied := reflect.MakeSlice(value.Type(), value.Len(), value.Len())
		reflect.Copy(copied, value)
		if holdsReference(value.Type().Elem()) {
			for i := range copied.Len() {
				detachReferences(copied.Index(i))
			}
		}
		value.Set(copied)
	case reflect.Map:
		if value.IsNil() {
			return
		}
		copied := reflect.MakeMapWithSize(value.Type(), value.Len())
		entries := value.MapRange()
		for entries.Next() {
			entry := reflect.New(value.Type().Elem()).Elem()
			deepCopyInto(entry, entries.Value())
			copied.SetMapIndex(entries.Key(), entry)
		}
		value.Set(copied)
	case reflect.Pointer:
		if value.IsNil() {
			return
		}
		copied := reflect.New(value.Type().Elem())
		deepCopyInto(copied.Elem(), value.Elem())
		value.Set(copied)
	case reflect.Struct:
		for _, i := range referenceFields(value.Type()) {
			detachReferences(value.Field(i))
		}
	case reflect.Array:
		if holdsReference(value.Type().Elem()) {
			for i := range value.Len() {
				detachReferences(value.Index(i))
			}
		}
	case reflect.Bool, reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr,
		reflect.Float32, reflect.Float64, reflect.Complex64, reflect.Complex128,
		reflect.String, reflect.Func:
		// A scalar, a string and a function value are copied by value already.
	case reflect.Interface, reflect.Chan, reflect.UnsafePointer, reflect.Invalid:
		panic("BUG: registry: a Registration holds a " + value.Kind().String() +
			", which cloneRegistration cannot copy without sharing")
	}
}

// holdsReference reports whether detachReferences has work to do in a value of
// type t: a slice, a map, a pointer, or a kind it refuses, in t itself or in a
// field or element t stores inline. The recursion stops at each reference, and
// a type cannot hold itself inline, so it is bounded by the type's own depth.
func holdsReference(t reflect.Type) bool {
	switch t.Kind() {
	case reflect.Slice, reflect.Map, reflect.Pointer,
		reflect.Interface, reflect.Chan, reflect.UnsafePointer, reflect.Invalid:
		return true
	case reflect.Struct:
		return len(referenceFields(t)) != 0
	case reflect.Array:
		return holdsReference(t.Elem())
	case reflect.Bool, reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr,
		reflect.Float32, reflect.Float64, reflect.Complex64, reflect.Complex128,
		reflect.String, reflect.Func:
		return false
	}
	panic("BUG: registry: unknown reflect kind " + t.Kind().String())
}

// referenceFieldIndexes holds referenceFields' answer for each struct type a
// Registration is built of: reflect.Type to []int. It is bounded by those
// types, and a type's fields never change. Safe for concurrent use.
var referenceFieldIndexes sync.Map

// referenceFields answers the index of each field of structType that can hold
// a reference (holdsReference), derived from the type, so a new field is
// covered with no edit here. The caller MUST NOT write the answer.
func referenceFields(structType reflect.Type) []int {
	if held, found := referenceFieldIndexes.Load(structType); found {
		fields, ok := held.([]int)
		if !ok {
			panic("BUG: registry: the reference fields of " + structType.String() + " are not field indexes")
		}
		return fields
	}
	fields := make([]int, 0, structType.NumField())
	for i := range structType.NumField() {
		if holdsReference(structType.Field(i).Type) {
			fields = append(fields, i)
		}
	}
	referenceFieldIndexes.Store(structType, fields)
	return fields
}
