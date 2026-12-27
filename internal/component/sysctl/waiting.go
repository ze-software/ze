// Design: docs/architecture/core-design.md -- the sysctl section, a setting whose key the kernel does not have
// Related: sysctl.go -- the store, whose applies start and end the wait
// Related: device_key.go -- which keys come with a device
// Related: devices.go -- the worker that hears of a device

package sysctl

import (
	"errors"
	"io/fs"
	"slices"

	"github.com/ze-software/ze/internal/component/plugin/issuequeue"
	sysctlreg "github.com/ze-software/ze/internal/core/sysctl"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// tableKeys are the keys of a neighbor table. Linux has them under `default` and under no
// device (Documentation/networking/ip-sysctl.rst, neigh/default/gc_*).
var tableKeys = []string{"gc_interval", "gc_thresh1", "gc_thresh2", "gc_thresh3"}

// comesWithDevice reports whether the kernel gives key to a device of that name when there is
// one. The kernel itself says which keys a device has: each one is under `default` too. So a
// typing error in the last part of a key is found while the device is absent.
func (s *store) comesWithDevice(key string) bool {
	split, found := ofOneDevice(key)
	if !found {
		return false
	}
	if split.prefix == mplsDevicePrefix {
		_, known := sysctlreg.MatchTemplate(key)
		return known
	}
	if slices.Contains(tableKeys, split.leaf) {
		return false
	}
	_, err := s.be.read(split.prefix + newDevices + "." + split.leaf)
	// refuse-by-default: guards applyConfigLayer -- false refuses the setting, and only a read that says "does not exist" does so
	return !errors.Is(err, fs.ErrNotExist)
}

// startWaiting records that Ze could not write the value a layer holds for e, and why. The
// operator is told once for each wait of a config setting, and only after the start or the
// commit has ended: an interface that the config makes can be missing before that.
// Caller MUST hold s.mu (write lock).
func (s *store) startWaiting(e *entry, why error) {
	absent := errors.Is(why, fs.ErrNotExist)
	if absent {
		e.forgetOriginal() // The next device of that name has a value of its own.
	}
	e.waiting = why
	setting := e.setting()
	if setting.value == "" {
		s.endWarning(e) // A default is not in the config, so the operator cannot correct it.
		return
	}
	if !s.ready {
		s.log.Info("sysctl: this setting is not written yet", "key", setting.name, "value", setting.value, "err", why)
		return
	}
	if e.warned == setting.name {
		return
	}
	s.endWarning(e)
	e.warned = setting.name
	if absent {
		s.warnNotApplied(setting.name, absentKeyText(setting.name))
		return
	}
	s.warnNotApplied(setting.name, "the setting of "+setting.name+" is not applied: "+why.Error())
}

// warnNotApplied tells the operator that Ze does not apply the setting name, in the log and on
// the report bus. clearNotApplied takes it back.
func (s *store) warnNotApplied(name, message string) {
	fix := deleteSettingFix(name)
	reportErr := s.issues.RaiseWarning(codeDoctorSysctlNotApplied, fitUTF8Bound(name, rpc.ReportSubjectMax),
		fitUTF8Bound(message, rpc.ReportMessageMax), fix, s.reportRefused(name))
	s.log.Warn("sysctl: "+message, "key", name, "fix", fix,
		"code", codeDoctorSysctlNotApplied, issuequeue.Outcome(reportErr))
}

func (s *store) clearNotApplied(name string) {
	failed := s.reportRefused(name)
	if err := s.issues.ClearWarning(codeDoctorSysctlNotApplied, fitUTF8Bound(name, rpc.ReportSubjectMax), failed); err != nil {
		failed(err)
	}
}

// stopWaiting ends the wait of e. Caller MUST hold s.mu (write lock).
func (s *store) stopWaiting(e *entry) {
	e.waiting = nil
	s.endWarning(e)
}

// endWarning takes the warning of e back. Caller MUST hold s.mu (write lock).
func (s *store) endWarning(e *entry) {
	if e.warned == "" {
		return
	}
	name := e.warned
	e.warned = ""
	s.clearNotApplied(name)
}

// reportRefused logs that the report bus did not take a report about key.
func (s *store) reportRefused(key string) func(error) {
	return func(err error) {
		s.log.Warn("sysctl: the daemon did not take a report about a setting that waits",
			"key", key, "err", err, "fix", showDoctorCommand, "code", codeDoctorSysctlNotApplied)
	}
}

// writeHeld writes the value a layer holds for e to a device that is new, or for a key that
// waits, and returns the applied payload. The value of that moment becomes the original.
// Caller MUST hold s.mu (write lock).
func (s *store) writeHeld(e *entry) string {
	want, l := e.effective()
	name := e.name()
	if l < 0 {
		return ""
	}
	// refuse-by-default: guards writeEach -- startWaiting keeps the error and reports it
	if err := sysctlreg.Validate(name, want); err != nil {
		s.startWaiting(e, err)
		return ""
	}
	now, err := s.be.read(name)
	// refuse-by-default: guards writeEach -- startWaiting keeps the error and reports it
	if err != nil {
		s.startWaiting(e, err)
		return ""
	}
	if e.satisfiesLayer(l, now, want) {
		if e.waiting != nil {
			s.saveOriginal(e)
			s.stopWaiting(e)
		}
		return ""
	}
	e.forgetOriginal()
	s.saveOriginal(e)
	// refuse-by-default: guards writeEach -- startWaiting keeps the error and reports it
	if err := s.write(name, want); err != nil {
		e.forgetOriginal()
		s.startWaiting(e, err)
		return ""
	}
	s.stopWaiting(e)
	s.log.Info("sysctl: wrote the value to an interface or a key that came", "key", name, "value", want)
	return appliedJSON(name, want, l.String())
}

// allStarted is for the moment when every plugin has started, or when a commit has ended, so
// when each interface of the config is there. It writes the settings that waited for one, and
// from now on a setting that waits is reported, and so is one that Ze leaves out. It returns the
// applied payloads. Safe for concurrent use.
func (s *store) allStarted() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ready = true
	s.tellUnused()
	return s.writeEach(func(e *entry) bool { return e.waiting != nil })
}

// deviceCreated gives a new device its values, and returns the applied payloads. The kernel
// makes a device with the values of `default`, also one that has the name of a former device.
// Safe for concurrent use.
func (s *store) deviceCreated(device string) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.writeEach(func(e *entry) bool { return isKeyOf(e.key, device) })
}

// deviceChanged is for a device that went up or down. A device that goes away is down first,
// and one that gets another name is announced under it by no other event. It returns the
// applied payloads. Safe for concurrent use.
func (s *store) deviceChanged(device string) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.writeEach(func(e *entry) bool {
		if !isKeyOf(e.key, device) {
			return false
		}
		if e.waiting != nil {
			return true
		}
		_, err := s.be.read(e.key)
		return errors.Is(err, fs.ErrNotExist)
	})
}

// writeEach runs writeHeld for each entry that choose accepts, in the order of an apply.
// Caller MUST hold s.mu (write lock).
func (s *store) writeEach(choose func(*entry) bool) []string {
	var chosen []*entry
	for _, e := range s.entries {
		if choose(e) {
			chosen = append(chosen, e)
		}
	}
	sortForSettle(chosen)
	var applied []string
	for _, e := range chosen {
		if payload := s.writeHeld(e); payload != "" {
			applied = append(applied, payload)
		}
	}
	return applied
}

func isKeyOf(key, device string) bool {
	split, found := ofOneDevice(key)
	return found && split.device == device
}
