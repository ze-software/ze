// Design: docs/architecture/core-design.md -- the sysctl section, a default whose caller waits for the result
// Overview: sysctl.go -- the store, whose setDefault this call shares with the event
// Related: waiting.go -- writeHeld, which writes the value in effect to a new device
// Related: register.go -- the plugin run that serves the call

package sysctl

import (
	"fmt"
	"sync"

	"github.com/ze-software/ze/internal/core/diagnostic"
	sysctlreg "github.com/ze-software/ze/internal/core/sysctl"
)

// setDefaultNow is setDefault for a caller that must know whether the kernel has the value in
// effect: value, or the one of the operator's layer that wins over it. It returns the applied
// event payload when it wrote.
//
// A write that the kernel refused leaves the layer as it was. When the device is absent, or the
// kernel keeps another value, the default stays set, as after the event, until its source is
// cleared.
func (s *store) setDefaultNow(key, value, source string) (appliedPayload string, err error) {
	return s.setDefaultNowWithFloor(key, value, source, false)
}

// setFloorDefaultNow is setFloorDefault for a caller that must know whether
// the kernel holds at least the requested floor (or the overriding operator
// layer's value).
func (s *store) setFloorDefaultNow(key, value, source string) (appliedPayload string, err error) {
	return s.setDefaultNowWithFloor(key, value, source, true)
}

func (s *store) setDefaultNowWithFloor(key, value, source string, floor bool) (appliedPayload string, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	applied, err := s.setDefaultLocked(key, value, source, floor)
	if err != nil {
		return "", err
	}
	e := s.getOrCreate(key)
	if applied == "" {
		// setDefaultLocked wrote nothing. The device can be a new one that no event told of
		// yet, and then the kernel does not have the operator's value either.
		applied = s.writeHeld(e)
	}
	name := e.name()
	if e.waiting != nil {
		return "", fmt.Errorf("sysctl: %s is not set: %w", name, e.waiting)
	}
	want, l := e.effective()
	now, err := s.be.read(name)
	if err != nil {
		return "", fmt.Errorf("sysctl: %s cannot be read back: %w", name, err)
	}
	if floor && l == layerDefault && e.defaultFloor {
		if floorSatisfiedString(now, want) {
			return applied, nil
		}
		return "", fmt.Errorf("sysctl: the kernel has %s at %q below required floor %q", name, now, want)
	}
	if !sameValue(now, want) {
		return "", fmt.Errorf("sysctl: the kernel has %s at %q after a write of %q", name, now, want)
	}
	return applied, nil
}

// serveDefaultNow lets the other components of this process set a default,
// request a floor default, or clear source defaults synchronously and get the
// error back (sysctlreg.SetDefaultNow, SetFloorDefaultNow,
// ClearSourceDefaultsNow). emit tells the subscribers about each written value.
// The caller MUST call stop once, before the store gives the originals back.
func serveDefaultNow(s *store, emit func(applied []string)) (stop func()) {
	stopDefault, err := sysctlreg.RegisterDefaultNow(func(key, value, source string) error {
		applied, err := s.setDefaultNow(key, value, source)
		if err != nil {
			return err
		}
		if applied != "" {
			emit([]string{applied})
		}
		return nil
	})
	if err != nil {
		// Only one sysctl plugin runs in a process, so this is a defect. The settings of the
		// config and the events do not need the registration.
		s.log.Error("sysctl: another sysctl plugin already serves the components that wait for a kernel setting",
			"err", err, "fix", showErrorsCommand, "code", diagnostic.CodeDoctorInternalDefect)
		return func() {}
	}
	stopFloor, err := sysctlreg.RegisterFloorDefaultNow(func(key, value, source string) error {
		applied, err := s.setFloorDefaultNow(key, value, source)
		if err != nil {
			return err
		}
		if applied != "" {
			emit([]string{applied})
		}
		return nil
	})
	if err != nil {
		stopDefault()
		s.log.Error("sysctl: another sysctl plugin already serves floor default requests",
			"err", err, "fix", showErrorsCommand, "code", diagnostic.CodeDoctorInternalDefect)
		return func() {}
	}
	stopClear, err := sysctlreg.RegisterClearSourceDefaultsNow(func(source string) error {
		applied, err := s.clearSourceDefaultsResult(source)
		if len(applied) > 0 {
			emit(applied)
		}
		return err
	})
	if err != nil {
		stopFloor()
		stopDefault()
		s.log.Error("sysctl: another sysctl plugin already serves source-default clear requests",
			"err", err, "fix", showErrorsCommand, "code", diagnostic.CodeDoctorInternalDefect)
		return func() {}
	}
	return sync.OnceFunc(func() {
		stopClear()
		stopFloor()
		stopDefault()
	})
}
