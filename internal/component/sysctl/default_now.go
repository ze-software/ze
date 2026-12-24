// Design: docs/architecture/core-design.md -- the sysctl section, a default whose caller waits for the result
// Overview: sysctl.go -- the store, whose setDefault this call shares with the event
// Related: waiting.go -- writeHeld, which writes the value in effect to a new device
// Related: register.go -- the plugin run that serves the call

package sysctl

import (
	"fmt"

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
	s.mu.Lock()
	defer s.mu.Unlock()

	applied, err := s.setDefaultLocked(key, value, source)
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
	want, _ := e.effective()
	now, err := s.be.read(name)
	if err != nil {
		return "", fmt.Errorf("sysctl: %s cannot be read back: %w", name, err)
	}
	if !sameValue(now, want) {
		return "", fmt.Errorf("sysctl: the kernel has %s at %q after a write of %q", name, now, want)
	}
	return applied, nil
}

// serveDefaultNow lets the other components of this process set a default and get the error back
// (sysctlreg.SetDefaultNow). emit tells the subscribers about each written value. The caller MUST
// call stop once, before the store gives the originals back.
func serveDefaultNow(s *store, emit func(applied []string)) (stop func()) {
	stop, err := sysctlreg.RegisterDefaultNow(func(key, value, source string) error {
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
	return stop
}
