// Design: docs/architecture/system-architecture.md -- daemon privilege dropping and capabilities without root
// Overview: drop.go -- privilege package
// Related: capabilities.go -- DaemonCapabilities, the set this masks and verifies
// Related: drop_linux.go -- Linux capability-retaining Drop, the caller of these helpers
// Related: check_linux.go -- CheckPrivileges, sharing /proc/self/status parsing
// Related: membership.go -- CapabilityRemedy, used in operator refusal errors

package privilege

import (
	"errors"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// selfStatusPath is the kernel status file reporting this process's capability
// masks (proc_pid_status(5)).
const selfStatusPath = "/proc/self/status"

// Field labels for the five capability lines in /proc/self/status.
const (
	statusFieldCapInh = "CapInh"
	statusFieldCapPrm = "CapPrm"
	statusFieldCapEff = "CapEff"
	statusFieldCapBnd = "CapBnd"
	statusFieldCapAmb = "CapAmb"
)

// Linux securebits flags from include/uapi/linux/securebits.h.
// golang.org/x/sys/unix does not declare these bitmasks, and keeping them
// platform-independent lets unit tests exercise securebit refusal on every OS.
const (
	secbitKeepCaps          = uintptr(1 << 4) // SECURE_KEEP_CAPS
	secbitKeepCapsLocked    = uintptr(1 << 5) // SECURE_KEEP_CAPS_LOCKED
	secbitNoCapAmbientRaise = uintptr(1 << 6) // SECURE_NO_CAP_AMBIENT_RAISE
)

const lowerHexDigits = "0123456789abcdef"

// statusCapabilities holds the five capability bitmasks parsed from
// /proc/self/status.
type statusCapabilities struct {
	inh uint64
	prm uint64
	eff uint64
	bnd uint64
	amb uint64
}

// parseStatusCapabilities parses CapInh, CapPrm, CapEff, CapBnd, and CapAmb
// from a /proc/<pid>/status body in a single pass. It returns an error when
// any of the five fields is missing or holds a malformed hexadecimal mask.
//
// The loop is bounded by the status snapshot bytes supplied by the caller.
func parseStatusCapabilities(data []byte) (statusCapabilities, error) {
	var caps statusCapabilities
	var sawInh, sawPrm, sawEff, sawBnd, sawAmb bool
	for line := range strings.SplitSeq(string(data), "\n") {
		key, val, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		switch key {
		case statusFieldCapInh:
			v, err := parseCapabilityHex(key, val)
			if err != nil {
				return statusCapabilities{}, err
			}
			caps.inh = v
			sawInh = true
		case statusFieldCapPrm:
			v, err := parseCapabilityHex(key, val)
			if err != nil {
				return statusCapabilities{}, err
			}
			caps.prm = v
			sawPrm = true
		case statusFieldCapEff:
			v, err := parseCapabilityHex(key, val)
			if err != nil {
				return statusCapabilities{}, err
			}
			caps.eff = v
			sawEff = true
		case statusFieldCapBnd:
			v, err := parseCapabilityHex(key, val)
			if err != nil {
				return statusCapabilities{}, err
			}
			caps.bnd = v
			sawBnd = true
		case statusFieldCapAmb:
			v, err := parseCapabilityHex(key, val)
			if err != nil {
				return statusCapabilities{}, err
			}
			caps.amb = v
			sawAmb = true
		}
	}
	missing := missingStatusCapabilityFields(sawInh, sawPrm, sawEff, sawBnd, sawAmb)
	if len(missing) > 0 {
		var tb textbuf.Buffer
		tb.Str(selfStatusPath).Str(" is missing capability fields: ")
		writeNames(&tb, missing)
		return statusCapabilities{}, errors.New(tb.String())
	}
	return caps, nil
}

// parseCapabilityHex parses one hexadecimal capability mask value from a
// /proc/<pid>/status line.
func parseCapabilityHex(field, val string) (uint64, error) {
	trimmed := strings.TrimSpace(val)
	if trimmed == "" {
		var tb textbuf.Buffer
		return 0, errors.New(tb.Str("empty ").Str(field).Str(" value in ").Str(selfStatusPath).String())
	}
	v, err := strconv.ParseUint(trimmed, 16, 64)
	if err != nil {
		var tb textbuf.Buffer
		return 0, errors.New(tb.Str("parse ").Str(field).Str(" value ").Quoted(trimmed).Str(" in ").Str(selfStatusPath).Str(": ").Err(err).String())
	}
	return v, nil
}

// missingStatusCapabilityFields returns the names of any required capability
// fields that were absent from /proc/self/status.
func missingStatusCapabilityFields(sawInh, sawPrm, sawEff, sawBnd, sawAmb bool) []string {
	missing := make([]string, 0, 5)
	if !sawInh {
		missing = append(missing, statusFieldCapInh)
	}
	if !sawPrm {
		missing = append(missing, statusFieldCapPrm)
	}
	if !sawEff {
		missing = append(missing, statusFieldCapEff)
	}
	if !sawBnd {
		missing = append(missing, statusFieldCapBnd)
	}
	if !sawAmb {
		missing = append(missing, statusFieldCapAmb)
	}
	return missing
}

// daemonCapabilityMask answers the 64-bit capability bitmask derived solely
// from daemonCapabilities.
func daemonCapabilityMask() uint64 {
	var mask uint64
	for _, c := range daemonCapabilities {
		mask |= uint64(1) << c.Bit
	}
	return mask
}

// capabilityMaskWords splits a 64-bit Linux capability mask into the two
// 32-bit words LINUX_CAPABILITY_VERSION_3 expects: low holds bits 0..31 and
// high holds bits 32..63 (placing CAP_BPF bit 39 at bit 7 of high).
func capabilityMaskWords(mask uint64) (low, high uint32) {
	return uint32(mask), uint32(mask >> 32)
}

// retainedDaemonCapabilityMask answers the subset of daemonCapabilities the
// launching process holds in CapPrm and may place into CapInh via capset(2)
// without requiring CAP_SETPCAP (Linux cap_capset requires new CapInh to be a
// subset of old CapInh | old CapBnd and, without CAP_SETPCAP, of old CapInh |
// old CapPrm).
func retainedDaemonCapabilityMask(pre statusCapabilities) uint64 {
	return daemonCapabilityMask() & pre.prm & (pre.bnd | pre.inh)
}

// capabilityNamesForMask answers the capability names from daemonCapabilities
// (in declared order) whose bits are set in mask.
func capabilityNamesForMask(mask uint64) []string {
	names := make([]string, 0, len(daemonCapabilities))
	for _, c := range daemonCapabilities {
		if mask&(uint64(1)<<c.Bit) != 0 {
			names = append(names, c.Name)
		}
	}
	return names
}

// checkDropSecurebits checks Linux PR_GET_SECUREBITS before setuid so locked
// policies that prevent keeping permitted capabilities or raising ambient
// capabilities fail before any irreversible user switch.
func checkDropSecurebits(secbits uintptr, wantMask uint64) error {
	if wantMask == 0 {
		return nil
	}
	keepCapsLocked := (secbits & secbitKeepCapsLocked) != 0
	keepCapsUnset := (secbits & secbitKeepCaps) == 0
	if keepCapsLocked && keepCapsUnset {
		names := capabilityNamesForMask(wantMask)
		return opererr.New(
			dropCapabilitiesProblem("cannot drop privileges while keeping", names, wantMask),
			"SECURE_KEEP_CAPS_LOCKED is set without SECURE_KEEP_CAPS, so Linux refuses PR_SET_KEEPCAPS and clears permitted capabilities across setuid",
			CapabilityRemedy(names...),
		)
	}
	if (secbits & secbitNoCapAmbientRaise) != 0 {
		names := capabilityNamesForMask(wantMask)
		return opererr.New(
			dropCapabilitiesProblem("cannot drop privileges while keeping", names, wantMask),
			"SECURE_NO_CAP_AMBIENT_RAISE is set, so Linux refuses raising ambient capabilities for the dropped daemon and forked plugins",
			CapabilityRemedy(names...),
		)
	}
	return nil
}

// verifyDroppedCapabilities verifies that all four post-drop capability sets
// (CapEff, CapPrm, CapInh, CapAmb) equal wantMask exactly, returning an
// operator error if any retained capability was lost or any extra capability
// survived.
func verifyDroppedCapabilities(got statusCapabilities, wantMask uint64) error {
	missing := (wantMask &^ got.eff) | (wantMask &^ got.prm) | (wantMask &^ got.inh) | (wantMask &^ got.amb)
	if missing != 0 {
		lostNames := capabilityNamesForMask(missing)
		mismatchedSets := mismatchedCapabilitySetNames(got, wantMask, true)
		var why textbuf.Buffer
		why.Str("post-drop ").Str(selfStatusPath).Str(" sets (")
		writeNames(&why, mismatchedSets)
		why.Str(") lost required capabilities from want=")
		writeMaskHex(&why, wantMask)
		writeCapabilitySetsSummary(&why, got)
		return opererr.New(
			dropCapabilitiesProblem("privilege drop lost", lostNames, missing),
			why.String(),
			CapabilityRemedy(lostNames...),
		)
	}

	extra := (got.eff &^ wantMask) | (got.prm &^ wantMask) | (got.inh &^ wantMask) | (got.amb &^ wantMask)
	if extra != 0 {
		extraSets := mismatchedCapabilitySetNames(got, wantMask, false)
		var problem textbuf.Buffer
		problem.Str("privilege drop retained unexpected capabilities ")
		writeMaskHex(&problem, extra)
		problem.Str(" outside the daemon set")

		var why textbuf.Buffer
		why.Str("post-drop ").Str(selfStatusPath).Str(" sets (")
		writeNames(&why, extraSets)
		why.Str(") hold bits outside want=")
		writeMaskHex(&why, wantMask)
		writeCapabilitySetsSummary(&why, got)

		wantNames := capabilityNamesForMask(wantMask)
		return opererr.New(
			problem.String(),
			why.String(),
			CapabilityRemedy(wantNames...),
		)
	}

	return nil
}

// dropCapabilitiesProblem formats a problem sentence naming the affected
// capabilities, falling back to a hex mask when mask holds bits outside
// daemonCapabilities.
func dropCapabilitiesProblem(prefix string, names []string, fallbackMask uint64) string {
	var tb textbuf.Buffer
	tb.Str(prefix).Byte(' ')
	if len(names) > 0 {
		writeNames(&tb, names)
		return tb.String()
	}
	if fallbackMask != 0 {
		tb.Str("capabilities ")
		writeMaskHex(&tb, fallbackMask)
		return tb.String()
	}
	tb.Str("the daemon capability set")
	return tb.String()
}

// mismatchedCapabilitySetNames lists which of CapEff, CapPrm, CapInh, CapAmb
// either lack bits from wantMask (checkMissing=true) or hold bits outside
// wantMask (checkMissing=false).
func mismatchedCapabilitySetNames(got statusCapabilities, wantMask uint64, checkMissing bool) []string {
	sets := [4]struct {
		name string
		val  uint64
	}{
		{name: statusFieldCapEff, val: got.eff},
		{name: statusFieldCapPrm, val: got.prm},
		{name: statusFieldCapInh, val: got.inh},
		{name: statusFieldCapAmb, val: got.amb},
	}
	out := make([]string, 0, len(sets))
	for _, s := range sets {
		if checkMissing {
			if (wantMask &^ s.val) != 0 {
				out = append(out, s.name)
			}
			continue
		}
		if (s.val &^ wantMask) != 0 {
			out = append(out, s.name)
		}
	}
	return out
}

// writeCapabilitySetsSummary appends formatted CapEff/CapPrm/CapInh/CapAmb
// hex masks to tb.
func writeCapabilitySetsSummary(tb *textbuf.Buffer, caps statusCapabilities) {
	tb.Str(": ").Str(statusFieldCapEff).Byte('=')
	writeMaskHex(tb, caps.eff)
	tb.Byte(' ').Str(statusFieldCapPrm).Byte('=')
	writeMaskHex(tb, caps.prm)
	tb.Byte(' ').Str(statusFieldCapInh).Byte('=')
	writeMaskHex(tb, caps.inh)
	tb.Byte(' ').Str(statusFieldCapAmb).Byte('=')
	writeMaskHex(tb, caps.amb)
}

// writeMaskHex writes mask as a 16-digit lowercase 0x-prefixed hex value.
func writeMaskHex(tb *textbuf.Buffer, mask uint64) {
	tb.Str("0x")
	for shift := 60; shift >= 0; shift -= 4 {
		tb.Byte(lowerHexDigits[(mask>>shift)&0xf])
	}
}
