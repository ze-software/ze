// Design: docs/architecture/system-architecture.md -- daemon privilege dropping and capabilities without root
// Related: drop_caps.go -- capability mask, status parser, securebits pre-check, and post-drop verification

package privilege

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/core/opererr"
)

// TestDaemonCapabilityMaskWords verifies that daemonCapabilityMask and
// capabilityMaskWords encode every capability declared in DaemonCapabilities
// into the two 32-bit words expected by LINUX_CAPABILITY_VERSION_3 capset(2).
//
// VALIDATES: all four DaemonCapabilities bits (including CAP_BPF bit 39 in
// word 1 bit 7) are set with zero extra bits, and capabilityNamesForMask
// returns them in declared order.
// PREVENTS: silently truncating bit 39 (CAP_BPF) into a single 32-bit word or
// drifting from privilege.DaemonCapabilities.
func TestDaemonCapabilityMaskWords(t *testing.T) {
	mask := daemonCapabilityMask()
	low, high := capabilityMaskWords(mask)

	var wantLow, wantHigh uint32
	var wantNames []string
	for _, c := range DaemonCapabilities() {
		wantNames = append(wantNames, c.Name)
		if c.Bit < 32 {
			wantLow |= uint32(1) << c.Bit
		} else {
			wantHigh |= uint32(1) << (c.Bit - 32)
		}
	}

	if low != wantLow {
		t.Errorf("low word = %#08x, want %#08x", low, wantLow)
	}
	if high != wantHigh {
		t.Errorf("high word = %#08x, want %#08x", high, wantHigh)
	}
	// Explicitly assert CAP_BPF (bit 39) sits at bit 7 of the high word.
	if high != uint32(1)<<(39-32) {
		t.Errorf("high word = %#08x, want CAP_BPF bit 39 at bit 7 (%#08x)", high, uint32(1)<<(39-32))
	}
	if recombined := uint64(low) | (uint64(high) << 32); recombined != mask {
		t.Errorf("recombined mask = %#016x, want %#016x", recombined, mask)
	}

	gotNames := capabilityNamesForMask(mask)
	if !slices.Equal(gotNames, wantNames) {
		t.Errorf("capabilityNamesForMask(daemonMask) = %v, want %v", gotNames, wantNames)
	}
	if empty := capabilityNamesForMask(0); len(empty) != 0 {
		t.Errorf("capabilityNamesForMask(0) = %v, want empty", empty)
	}
}

// TestParseStatusCapabilities verifies parsing of the five Linux capability
// fields from /proc/self/status text and rejection of missing or malformed
// lines.
//
// VALIDATES: parseStatusCapabilities parses CapInh, CapPrm, CapEff, CapBnd,
// and CapAmb in one pass (including 64-bit masks with CAP_BPF bit 39) and
// returns an error when any required field is absent, empty, or invalid hex.
// PREVENTS: silently reading zero for an absent or corrupt capability line.
func TestParseStatusCapabilities(t *testing.T) {
	validBody := strings.Join([]string{
		"Name:\tze",
		"Uid:\t0\t0\t0\t0",
		"Gid:\t0\t0\t0\t0",
		"CapInh:\t0000000000001000",
		"CapPrm:\t0000008000003400",
		"CapEff:\t0000008000003400",
		"CapBnd:\t000001ffffffffff",
		"CapAmb:\t0000008000001000",
		"NoNewPrivs:\t0",
	}, "\n") + "\n"

	got, err := parseStatusCapabilities([]byte(validBody))
	if err != nil {
		t.Fatalf("parseStatusCapabilities(valid) error: %v", err)
	}
	if got.inh != 0x0000000000001000 {
		t.Errorf("inh = %#016x, want 0x0000000000001000", got.inh)
	}
	if got.prm != 0x0000008000003400 {
		t.Errorf("prm = %#016x, want 0x0000008000003400", got.prm)
	}
	if got.eff != 0x0000008000003400 {
		t.Errorf("eff = %#016x, want 0x0000008000003400", got.eff)
	}
	if got.bnd != 0x000001ffffffffff {
		t.Errorf("bnd = %#016x, want 0x000001ffffffffff", got.bnd)
	}
	if got.amb != 0x0000008000001000 {
		t.Errorf("amb = %#016x, want 0x0000008000001000", got.amb)
	}

	missingCases := []struct {
		name  string
		field string
	}{
		{name: "missing CapInh", field: statusFieldCapInh},
		{name: "missing CapPrm", field: statusFieldCapPrm},
		{name: "missing CapEff", field: statusFieldCapEff},
		{name: "missing CapBnd", field: statusFieldCapBnd},
		{name: "missing CapAmb", field: statusFieldCapAmb},
	}
	for _, tc := range missingCases {
		t.Run(tc.name, func(t *testing.T) {
			var lines []string
			for line := range strings.SplitSeq(validBody, "\n") {
				if strings.HasPrefix(line, tc.field+":") {
					continue
				}
				lines = append(lines, line)
			}
			_, parseErr := parseStatusCapabilities([]byte(strings.Join(lines, "\n")))
			if parseErr == nil {
				t.Fatalf("expected error when %s is missing", tc.field)
			}
			if !strings.Contains(parseErr.Error(), tc.field) {
				t.Errorf("error %q does not name missing field %s", parseErr.Error(), tc.field)
			}
		})
	}

	malformedCases := []struct {
		name  string
		field string
		value string
	}{
		{name: "non-hex CapEff", field: statusFieldCapEff, value: "not-hex"},
		{name: "empty CapPrm", field: statusFieldCapPrm, value: ""},
		{name: "overflow CapAmb", field: statusFieldCapAmb, value: "10000000000000000"},
	}
	for _, tc := range malformedCases {
		t.Run(tc.name, func(t *testing.T) {
			var lines []string
			for line := range strings.SplitSeq(validBody, "\n") {
				if strings.HasPrefix(line, tc.field+":") {
					lines = append(lines, tc.field+":\t"+tc.value)
					continue
				}
				lines = append(lines, line)
			}
			_, parseErr := parseStatusCapabilities([]byte(strings.Join(lines, "\n")))
			if parseErr == nil {
				t.Fatalf("expected error for malformed %s=%q", tc.field, tc.value)
			}
			if !strings.Contains(parseErr.Error(), tc.field) {
				t.Errorf("error %q does not name malformed field %s", parseErr.Error(), tc.field)
			}
		})
	}
}

// TestRetainedDaemonCapabilityMask verifies computation of
// wantMask = daemonMask & pre.prm & (pre.bnd | pre.inh).
//
// VALIDATES: full root keeps all four daemon capabilities, restricted root
// keeps only its held retainable subset (such as CAP_NET_ADMIN alone or all
// except CAP_BPF), non-daemon root capabilities are always shed, and zero held
// capabilities yields 0.
// PREVENTS: requesting bits cap_capset refuses without CAP_SETPCAP or keeping
// non-daemon root capabilities such as CAP_SYS_ADMIN.
func TestRetainedDaemonCapabilityMask(t *testing.T) {
	allDaemon := daemonCapabilityMask()
	capNetAdmin := uint64(1) << 12
	capBPF := uint64(1) << 39
	capSysAdmin := uint64(1) << 21
	capSetUID := uint64(1) << 7

	cases := []struct {
		name string
		pre  statusCapabilities
		want uint64
	}{
		{
			name: "full root keeps all four daemon capabilities and sheds others",
			pre: statusCapabilities{
				prm: ^uint64(0),
				bnd: ^uint64(0),
			},
			want: allDaemon,
		},
		{
			name: "restricted root holding CAP_NET_ADMIN alone",
			pre: statusCapabilities{
				prm: capNetAdmin | capSetUID,
				bnd: capNetAdmin | capSetUID,
			},
			want: capNetAdmin,
		},
		{
			name: "CAP_BPF dropped from CapBnd and CapInh keeps other three",
			pre: statusCapabilities{
				prm: allDaemon | capSysAdmin,
				bnd: allDaemon &^ capBPF,
				inh: 0,
			},
			want: allDaemon &^ capBPF,
		},
		{
			name: "CAP_BPF kept when absent from CapBnd but already in CapInh and CapPrm",
			pre: statusCapabilities{
				prm: allDaemon,
				bnd: allDaemon &^ capBPF,
				inh: capBPF,
			},
			want: allDaemon,
		},
		{
			name: "only non-daemon capabilities held yields zero",
			pre: statusCapabilities{
				prm: capSysAdmin | capSetUID,
				bnd: ^uint64(0),
				inh: capSysAdmin,
			},
			want: 0,
		},
		{
			name: "zero held capabilities yields zero",
			pre:  statusCapabilities{bnd: ^uint64(0)},
			want: 0,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := retainedDaemonCapabilityMask(tc.pre)
			if got != tc.want {
				t.Errorf("retainedDaemonCapabilityMask() = %#016x, want %#016x", got, tc.want)
			}
		})
	}
}

// TestCheckDropSecurebitsRefusal verifies pre-setuid refusal when Linux
// securebits prevent keeping permitted capabilities or raising ambient
// capabilities.
//
// VALIDATES: SECURE_KEEP_CAPS_LOCKED without SECURE_KEEP_CAPS and
// SECURE_NO_CAP_AMBIENT_RAISE return *opererr.Error naming every affected
// capability and CapabilityRemedy; SECURE_KEEP_CAPS_LOCKED with
// SECURE_KEEP_CAPS already set is accepted; wantMask == 0 is accepted.
// PREVENTS: switching UID irreversibly before discovering capabilities cannot
// be kept, or refusing a host that already locked SECURE_KEEP_CAPS on.
func TestCheckDropSecurebitsRefusal(t *testing.T) {
	t.Cleanup(SetServiceMembershipForTest(MembershipOther, nil))

	allDaemon := daemonCapabilityMask()
	allNames := capabilityNamesForMask(allDaemon)
	wantFix := CapabilityRemedy(allNames...)

	t.Run("keep-caps-locked without keep-caps refuses", func(t *testing.T) {
		err := checkDropSecurebits(secbitKeepCapsLocked, allDaemon)
		if err == nil {
			t.Fatal("expected refusal error for secbitKeepCapsLocked without secbitKeepCaps")
		}
		opErr, ok := errors.AsType[*opererr.Error](err)
		if !ok {
			t.Fatalf("error type = %T, want *opererr.Error", err)
		}
		text := opErr.Error()
		for _, name := range allNames {
			if !strings.Contains(text, name) {
				t.Errorf("error does not name affected capability %s:\n%s", name, text)
			}
		}
		if !strings.Contains(text, "SECURE_KEEP_CAPS_LOCKED") {
			t.Errorf("error does not explain SECURE_KEEP_CAPS_LOCKED:\n%s", text)
		}
		if opErr.Fix() != wantFix {
			t.Errorf("Fix() = %q, want %q", opErr.Fix(), wantFix)
		}
	})

	t.Run("keep-caps-locked with keep-caps already set is allowed", func(t *testing.T) {
		if err := checkDropSecurebits(secbitKeepCapsLocked|secbitKeepCaps, allDaemon); err != nil {
			t.Fatalf("unexpected error when SECURE_KEEP_CAPS is already enabled and locked: %v", err)
		}
	})

	t.Run("no-cap-ambient-raise refuses", func(t *testing.T) {
		err := checkDropSecurebits(secbitNoCapAmbientRaise, allDaemon)
		if err == nil {
			t.Fatal("expected refusal error for secbitNoCapAmbientRaise")
		}
		opErr, ok := errors.AsType[*opererr.Error](err)
		if !ok {
			t.Fatalf("error type = %T, want *opererr.Error", err)
		}
		text := opErr.Error()
		for _, name := range allNames {
			if !strings.Contains(text, name) {
				t.Errorf("error does not name affected capability %s:\n%s", name, text)
			}
		}
		if !strings.Contains(text, "SECURE_NO_CAP_AMBIENT_RAISE") {
			t.Errorf("error does not explain SECURE_NO_CAP_AMBIENT_RAISE:\n%s", text)
		}
		if opErr.Fix() != wantFix {
			t.Errorf("Fix() = %q, want %q", opErr.Fix(), wantFix)
		}
	})

	t.Run("wantMask zero is allowed under locked securebits", func(t *testing.T) {
		if err := checkDropSecurebits(secbitKeepCapsLocked|secbitNoCapAmbientRaise, 0); err != nil {
			t.Fatalf("unexpected error when wantMask is 0: %v", err)
		}
	})

	t.Run("clean securebits is allowed", func(t *testing.T) {
		if err := checkDropSecurebits(0, allDaemon); err != nil {
			t.Fatalf("unexpected error when securebits is 0: %v", err)
		}
	})
}

// TestVerifyDroppedCapabilities verifies post-drop validation of CapEff,
// CapPrm, CapInh, and CapAmb against wantMask.
//
// VALIDATES: exact match passes; losing any wanted bit in any of the four sets
// returns *opererr.Error naming the lost capability, the mismatched set, and
// CapabilityRemedy; retaining any extra bit outside wantMask in any of the four
// sets returns *opererr.Error naming the unexpected leftover mask and
// CapabilityRemedy.
// PREVENTS: accepting a partial drop that lost a daemon capability or leaked a
// non-daemon root capability in CapEff, CapPrm, CapInh, or CapAmb.
func TestVerifyDroppedCapabilities(t *testing.T) {
	t.Cleanup(SetServiceMembershipForTest(MembershipOther, nil))

	allDaemon := daemonCapabilityMask()
	allNames := capabilityNamesForMask(allDaemon)
	capBPF := uint64(1) << 39
	capSysAdmin := uint64(1) << 21

	t.Run("exact match succeeds", func(t *testing.T) {
		got := statusCapabilities{
			inh: allDaemon,
			prm: allDaemon,
			eff: allDaemon,
			bnd: ^uint64(0),
			amb: allDaemon,
		}
		if err := verifyDroppedCapabilities(got, allDaemon); err != nil {
			t.Fatalf("verifyDroppedCapabilities(exact) error: %v", err)
		}
	})

	t.Run("zero wantMask with zero sets succeeds", func(t *testing.T) {
		got := statusCapabilities{bnd: ^uint64(0)}
		if err := verifyDroppedCapabilities(got, 0); err != nil {
			t.Fatalf("verifyDroppedCapabilities(zero) error: %v", err)
		}
	})

	lostCases := []struct {
		name     string
		setName  string
		mutateFn func(*statusCapabilities)
	}{
		{name: "lost in CapEff", setName: statusFieldCapEff, mutateFn: func(s *statusCapabilities) { s.eff &^= capBPF }},
		{name: "lost in CapPrm", setName: statusFieldCapPrm, mutateFn: func(s *statusCapabilities) { s.prm &^= capBPF }},
		{name: "lost in CapInh", setName: statusFieldCapInh, mutateFn: func(s *statusCapabilities) { s.inh &^= capBPF }},
		{name: "lost in CapAmb", setName: statusFieldCapAmb, mutateFn: func(s *statusCapabilities) { s.amb &^= capBPF }},
	}
	wantBPFFix := CapabilityRemedy("CAP_BPF")
	for _, tc := range lostCases {
		t.Run(tc.name, func(t *testing.T) {
			got := statusCapabilities{
				inh: allDaemon,
				prm: allDaemon,
				eff: allDaemon,
				bnd: ^uint64(0),
				amb: allDaemon,
			}
			tc.mutateFn(&got)
			err := verifyDroppedCapabilities(got, allDaemon)
			if err == nil {
				t.Fatalf("expected error when CAP_BPF is missing from %s", tc.setName)
			}
			opErr, ok := errors.AsType[*opererr.Error](err)
			if !ok {
				t.Fatalf("error type = %T, want *opererr.Error", err)
			}
			text := opErr.Error()
			if !strings.Contains(text, "CAP_BPF") {
				t.Errorf("error does not name lost CAP_BPF:\n%s", text)
			}
			if !strings.Contains(text, tc.setName) {
				t.Errorf("error does not name mismatched set %s:\n%s", tc.setName, text)
			}
			if opErr.Fix() != wantBPFFix {
				t.Errorf("Fix() = %q, want %q", opErr.Fix(), wantBPFFix)
			}
		})
	}

	extraCases := []struct {
		name     string
		setName  string
		mutateFn func(*statusCapabilities)
	}{
		{name: "extra in CapEff", setName: statusFieldCapEff, mutateFn: func(s *statusCapabilities) { s.eff |= capSysAdmin }},
		{name: "extra in CapPrm", setName: statusFieldCapPrm, mutateFn: func(s *statusCapabilities) { s.prm |= capSysAdmin }},
		{name: "extra in CapInh", setName: statusFieldCapInh, mutateFn: func(s *statusCapabilities) { s.inh |= capSysAdmin }},
		{name: "extra in CapAmb", setName: statusFieldCapAmb, mutateFn: func(s *statusCapabilities) { s.amb |= capSysAdmin }},
	}
	wantAllFix := CapabilityRemedy(allNames...)
	for _, tc := range extraCases {
		t.Run(tc.name, func(t *testing.T) {
			got := statusCapabilities{
				inh: allDaemon,
				prm: allDaemon,
				eff: allDaemon,
				bnd: ^uint64(0),
				amb: allDaemon,
			}
			tc.mutateFn(&got)
			err := verifyDroppedCapabilities(got, allDaemon)
			if err == nil {
				t.Fatalf("expected error when extra capability survives in %s", tc.setName)
			}
			opErr, ok := errors.AsType[*opererr.Error](err)
			if !ok {
				t.Fatalf("error type = %T, want *opererr.Error", err)
			}
			text := opErr.Error()
			if !strings.Contains(text, "0x0000000000200000") {
				t.Errorf("error does not report unexpected leftover mask 0x0000000000200000:\n%s", text)
			}
			if !strings.Contains(text, tc.setName) {
				t.Errorf("error does not name mismatched set %s:\n%s", tc.setName, text)
			}
			if opErr.Fix() != wantAllFix {
				t.Errorf("Fix() = %q, want %q", opErr.Fix(), wantAllFix)
			}
		})
	}

	t.Run("extra bit when wantMask is zero refuses with non-empty fix", func(t *testing.T) {
		got := statusCapabilities{prm: capSysAdmin}
		err := verifyDroppedCapabilities(got, 0)
		if err == nil {
			t.Fatal("expected error when extra capability survives with wantMask == 0")
		}
		opErr, ok := errors.AsType[*opererr.Error](err)
		if !ok {
			t.Fatalf("error type = %T, want *opererr.Error", err)
		}
		if opErr.Fix() != CapabilityRemedy() {
			t.Errorf("Fix() = %q, want %q", opErr.Fix(), CapabilityRemedy())
		}
	})
}
