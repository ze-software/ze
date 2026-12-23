// Design: docs/architecture/core-design.md -- the sysctl section, a key whose write the kernel copies
// Overview: sysctl.go -- the store, whose layers say what to write
// Related: device_key.go -- copyTemplates, the keys that Linux writes too

package sysctl

import (
	"errors"
	"fmt"
	"io/fs"
	"slices"

	sysctlreg "github.com/ze-software/ze/internal/core/sysctl"
)

// write sets one key in the kernel to the value of a layer. It writes nothing when the kernel has
// that value: a write of 0 to net.ipv6.conf.all.forwarding stops the forced forwarding of
// every device each time, also when nothing changes, and a restart of Ze must not do that.
//
// Then it re-applies the keys this store manages that Linux rewrites with it. Linux copies a
// write of net.ipv6.conf.all.forwarding into every device's forwarding. The copy
// stands on every device the store does not manage, as with FRR and VyOS: the
// kernel then forwards IPv6 arriving there, so the device takes the router
// role too. A device whose forwarding the store holds (a unit with ipv6
// forwarding false, a config value) gets that value back.
//
// After an error the kernel has the value from before. Caller MUST hold s.mu (write lock).
func (s *store) write(name, value string) error { return s.put(name, value, false) }

// giveBack is write for a value from before Ze. Nobody asked for the other effects of such a
// write, so every device keeps the value that a write of 0 clears.
// Caller MUST hold s.mu (write lock).
func (s *store) giveBack(name, value string) error { return s.put(name, value, true) }

func (s *store) put(name, value string, givenBack bool) error {
	before, err := s.be.read(name)
	if errors.Is(err, fs.ErrNotExist) {
		return err
	}
	readable := err == nil // Some keys can only be written.
	if readable && sameValue(before, value) {
		return nil
	}
	key := sysctlreg.Canonical(name)
	def, _ := sysctlreg.Lookup(key) // A key that is not registered declares no other effect.
	cleared, err := s.clearedDevices(def, value, givenBack)
	if err != nil {
		return err
	}
	err = s.be.write(name, value)
	if err == nil {
		err = s.writeAgain(cleared)
	}
	if err != nil && readable {
		err = s.takeBack(name, before, err)
	}
	for _, pattern := range slices.Concat(copyTemplates(key), def.AlsoWrites, def.Inverts) {
		s.reapplyManaged(key, pattern)
	}
	return err
}

// takeBack puts before back after a write that failed, and returns that failure. Linux stores
// the numbers of a value one by one, so those before the refused one are in the kernel
// (kernel/sysctl.c do_proc_vec).
func (s *store) takeBack(name, before string, failed error) error {
	now, err := s.be.read(name)
	if err != nil {
		return errors.Join(failed, err)
	}
	if sameValue(now, before) {
		return failed
	}
	if err := s.be.write(name, before); err != nil {
		return fmt.Errorf("%w; the kernel keeps %s at %s: %w", failed, name, now, err)
	}
	return failed
}

// clearedDevices returns the device keys, with their values, that a write of value to the key of
// def sets to 0 and that must keep their value: all of them when a value from before Ze is
// given back, and else only while Ze manages the `all` key and that one is on. An operator who
// turns the switch off with no such setting gets what Linux does.
// Caller MUST hold s.mu.
func (s *store) clearedDevices(def sysctlreg.KeyDef, value string, givenBack bool) (map[string]string, error) {
	if def.ZeroClears == "" {
		return map[string]string{}, nil
	}
	if !sameValue(value, "0") {
		return map[string]string{}, nil
	}
	if !givenBack && !s.managesOn(def.ZeroClears) {
		return map[string]string{}, nil
	}
	return s.deviceValues(def.ZeroClears, func(value string) bool { return !sameValue(value, "0") })
}

// managesOn reports whether Ze manages key and the kernel has another value than 0 for it.
// Caller MUST hold s.mu.
func (s *store) managesOn(key string) bool {
	e, known := s.entries[key]
	if !known {
		return false
	}
	if !e.hasSaved && !e.held() {
		return false
	}
	now, err := s.be.read(key)
	return err == nil && !sameValue(now, "0")
}

// deviceValues reads the keys into which Linux copies the `all` key, and returns those whose
// value choose accepts. Caller MUST hold s.mu.
func (s *store) deviceValues(key string, choose func(value string) bool) (map[string]string, error) {
	values := make(map[string]string)
	for _, template := range copyTemplates(key) {
		instances, err := s.be.instances(template)
		if err != nil {
			return nil, err
		}
		for _, instance := range instances {
			value, err := s.be.read(instance)
			if errors.Is(err, fs.ErrNotExist) {
				continue // The device went away.
			}
			if err != nil {
				return nil, err
			}
			if choose(value) {
				values[instance] = value
			}
		}
	}
	return values, nil
}

// writeAgain writes values, and returns every failure but that of a device that went away.
func (s *store) writeAgain(values map[string]string) error {
	var errs []error
	for key, value := range values {
		if err := s.be.write(key, value); err != nil && !errors.Is(err, fs.ErrNotExist) {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// fillDevices gives the value of e to each device that has 0, when e is a key that another one
// clears there (KeyDef.ZeroClears). Linux copies such a key only when its own value changes
// (net/ipv6/addrconf.c addrconf_sysctl_force_forwarding), so a kernel can have it at 1 and
// every device at 0. It writes the key of the device: a 0 in the `all` key would stop the
// forwarding of every other one. A device key that Ze holds keeps its value.
// Caller MUST hold s.mu (write lock).
func (s *store) fillDevices(e *entry) {
	value, l := e.effective()
	if l < 0 {
		return
	}
	if e.waiting != nil {
		return
	}
	if sameValue(value, "0") {
		return
	}
	if !slices.ContainsFunc(sysctlreg.All(), func(def sysctlreg.KeyDef) bool { return def.ZeroClears == e.key }) {
		return
	}
	empty, err := s.deviceValues(e.key, func(value string) bool { return sameValue(value, "0") })
	for key := range empty {
		if held, known := s.entries[key]; known && held.held() {
			delete(empty, key)
			continue
		}
		empty[key] = value
	}
	if err == nil {
		err = s.writeAgain(empty)
	}
	if err != nil {
		s.log.Warn("sysctl: cannot give an interface the value that is set for all of them",
			"key", e.key, "value", value, "err", err, "fix", "ze show sysctl", "code", codeDoctorSysctlNotApplied)
	}
}
