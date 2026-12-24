package sysctl

import (
	"errors"
	"testing"
)

// VALIDATES: a caller can tell "no sysctl component in this process" from a failure to set the
// value, before a component registers and after it stops.
// PREVENTS: a kernel setting that nobody wrote and that the caller takes for written.
// MUTATION: returning nil for a missing setter in SetDefaultNow.
func TestDefaultNowWithoutSysctlComponent(t *testing.T) {
	if err := SetDefaultNow("k", "0", "test"); !errors.Is(err, ErrDefaultNowNotRegistered) {
		t.Fatalf("before a registration: got %v", err)
	}
	refused := errors.New("the kernel refused the write")
	remove, err := RegisterDefaultNow(func(string, string, string) error { return refused })
	if err != nil {
		t.Fatal(err)
	}
	err = SetDefaultNow("k", "0", "test")
	if !errors.Is(err, refused) {
		t.Errorf("the error of the component is lost: got %v", err)
	}
	if errors.Is(err, ErrDefaultNowNotRegistered) {
		t.Errorf("a refused write reads as a missing component: %v", err)
	}
	remove()
	if err := SetDefaultNow("k", "0", "test"); !errors.Is(err, ErrDefaultNowNotRegistered) {
		t.Errorf("after the removal: got %v", err)
	}
}

// VALIDATES: the registry refuses a nil function and a second one, and keeps the first.
// PREVENTS: two stores that both write kernel values, or a panic at the first call.
// MUTATION: removing either guard of RegisterDefaultNow.
func TestDefaultNowTakesOneSetter(t *testing.T) {
	if _, err := RegisterDefaultNow(nil); !errors.Is(err, errDefaultNowNil) {
		t.Errorf("nil function: got %v", err)
	}
	first := errors.New("first")
	remove, err := RegisterDefaultNow(func(string, string, string) error { return first })
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(remove)
	if _, err := RegisterDefaultNow(func(string, string, string) error { return nil }); !errors.Is(err, errDefaultNowDuplicate) {
		t.Errorf("second function: got %v", err)
	}
	if err := SetDefaultNow("k", "0", "test"); !errors.Is(err, first) {
		t.Errorf("the first function was replaced: got %v", err)
	}
}
