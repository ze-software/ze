//go:build linux

// Design: docs/architecture/mpls/mpls-kernel.md -- strict reverse path filtering drops an egress pop
// Detail: doctor_egresspop_linux.go -- checkEgressPopFilter and its registration

package fibkernel

import (
	"errors"
	"io/fs"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/diagnostic"
)

// reversePathAnswer is what the stand-in kernel answers for one key.
type reversePathAnswer struct {
	value string
	err   error
}

// withReversePathFilter stands in the kernel's answers for the two rp_filter
// keys for the life of one test, and counts the reads so a test can prove the
// check never looked.
func withReversePathFilter(t *testing.T, all, lo reversePathAnswer) *int {
	t.Helper()
	reads := 0
	previous := egressPopFilterRead
	egressPopFilterRead = func(key string) (string, error) {
		reads++
		switch key {
		case "net.ipv4.conf.all.rp_filter":
			return all.value, all.err
		case "net.ipv4.conf.lo.rp_filter":
			return lo.value, lo.err
		}
		t.Errorf("read key %q, want the rp_filter key of all or lo", key)
		return "", errors.New("unexpected key")
	}
	t.Cleanup(func() { egressPopFilterRead = previous })
	return &reads
}

// TestCheckEgressPopFilterFollowsTheHigherValue walks every pair of values the
// kernel defines.
//
// VALIDATES: a warning under doctor-mpls-egress-pop-filtered exactly when the
// higher of the two values is 1, with both values in the message, and no
// finding for any other pair.
// PREVENTS: a check that reads one key only, which would miss strict filtering
// set on the other, or would report a router whose lo is loose.
func TestCheckEgressPopFilterFollowsTheHigherValue(t *testing.T) {
	cases := []struct {
		all, lo string
		strict  bool
	}{
		{"0", "0", false},
		{"0", "1", true},
		{"0", "2", false},
		{"1", "0", true},
		{"1", "1", true},
		{"1", "2", false},
		{"2", "0", false},
		{"2", "1", false},
		{"2", "2", false},
	}
	for _, tc := range cases {
		t.Run("all "+tc.all+" lo "+tc.lo, func(t *testing.T) {
			withReversePathFilter(t, reversePathAnswer{value: tc.all}, reversePathAnswer{value: tc.lo})

			diags := checkEgressPopFilter(diagnostic.DoctorCheckContext{Tree: labelWorkOnKernelFIB()})
			if !tc.strict {
				if len(diags) != 0 {
					t.Fatalf("diagnostics = %d, want 0: %+v", len(diags), diags)
				}
				return
			}
			if len(diags) != 1 {
				t.Fatalf("diagnostics = %d, want 1: %+v", len(diags), diags)
			}
			d := diags[0]
			if d.Code != codeDoctorMPLSEgressPopFiltered || d.Severity != diagnostic.SeverityWarning {
				t.Fatalf("diagnostic = %s/%s, want %s at warning", d.Code, d.Severity, codeDoctorMPLSEgressPopFiltered)
			}
			for _, want := range []string{
				"net.ipv4.conf.all.rp_filter is " + tc.all,
				"net.ipv4.conf.lo.rp_filter is " + tc.lo,
				"A label path that does not end on this router loses nothing",
			} {
				if !strings.Contains(d.Message, want) {
					t.Errorf("message %q does not say %q", d.Message, want)
				}
			}
			if d.Fix != "sysctl -w net.ipv4.conf.lo.rp_filter=2" {
				t.Errorf("fix = %q, want the command that makes lo alone loose", d.Fix)
			}
		})
	}
}

// TestCheckEgressPopFilterReportsNoAnswer covers a key the check could not
// read and a value outside 0, 1 and 2, on each of the two keys. The other key
// holds 2 or 0, so a check that ignored the bad one would answer a pass.
//
// VALIDATES: a warning under doctor-mpls-egress-pop-filter-unknown that names
// the key and the cause, with the fix for that cause.
// PREVENTS: an unreadable or unknown value taken as "the packets arrive".
func TestCheckEgressPopFilterReportsNoAnswer(t *testing.T) {
	refused := errors.New("permission denied")
	cases := []struct {
		name    string
		all, lo reversePathAnswer
		key     string
		cause   string
		fix     string
	}{
		{
			"all absent",
			reversePathAnswer{err: fs.ErrNotExist},
			reversePathAnswer{value: "2"},
			"net.ipv4.conf.all.rp_filter", fs.ErrNotExist.Error(), "sudo mount -t proc proc /proc",
		},
		{
			"lo refused",
			reversePathAnswer{value: "0"},
			reversePathAnswer{err: refused},
			"net.ipv4.conf.lo.rp_filter", refused.Error(), "sudo ze doctor",
		},
		{
			"all unexpected",
			reversePathAnswer{value: "3"},
			reversePathAnswer{value: "2"},
			"net.ipv4.conf.all.rp_filter", `"3"`, "sysctl -w net.ipv4.conf.all.rp_filter=2",
		},
		{
			"lo empty",
			reversePathAnswer{value: "0"},
			reversePathAnswer{value: ""},
			"net.ipv4.conf.lo.rp_filter", `""`, "sysctl -w net.ipv4.conf.lo.rp_filter=2",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			withReversePathFilter(t, tc.all, tc.lo)

			diags := checkEgressPopFilter(diagnostic.DoctorCheckContext{Tree: labelWorkOnKernelFIB()})
			if len(diags) != 1 {
				t.Fatalf("diagnostics = %d, want 1: %+v", len(diags), diags)
			}
			d := diags[0]
			if d.Code != codeDoctorMPLSEgressPopFilterUnknown || d.Severity != diagnostic.SeverityWarning {
				t.Fatalf("diagnostic = %s/%s, want %s at warning", d.Code, d.Severity, codeDoctorMPLSEgressPopFilterUnknown)
			}
			for _, want := range []string{tc.key, tc.cause} {
				if !strings.Contains(d.Message, want) {
					t.Errorf("message %q does not carry %q", d.Message, want)
				}
			}
			if d.Fix != tc.fix {
				t.Errorf("fix = %q, want %q", d.Fix, tc.fix)
			}
		})
	}
}

// TestCheckEgressPopFilterQuietWithoutKernelLabelWork covers every config
// under which fib-kernel pops no label, on a host with strict filtering.
//
// VALIDATES: no diagnostic and no read when no label work is configured, when
// the label work runs on another data plane (`fib { vpp { } }`), and
// when no config was parsed.
// PREVENTS: a warning on every host with strict filtering and no MPLS.
func TestCheckEgressPopFilterQuietWithoutKernelLabelWork(t *testing.T) {
	kernelOnly := config.NewTree()
	kernelOnly.GetOrCreateContainer("fib").GetOrCreateContainer("kernel")
	otherPlane := config.NewTree()
	otherPlane.GetOrCreateContainer("fib").GetOrCreateContainer("vpp")
	otherPlane.GetOrCreateContainer("ldp")

	cases := []struct {
		name string
		tree any
	}{
		{"no label work", kernelOnly},
		{"label work on another data plane", otherPlane},
		{"no config", nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			strict := reversePathAnswer{value: "1"}
			reads := withReversePathFilter(t, strict, strict)

			if diags := checkEgressPopFilter(diagnostic.DoctorCheckContext{Tree: tc.tree}); len(diags) != 0 {
				t.Fatalf("diagnostics = %d, want 0: %+v", len(diags), diags)
			}
			if *reads != 0 {
				t.Fatalf("reads = %d, want 0", *reads)
			}
		})
	}
}

// TestEgressPopFilterDoctorCheckRegistered asks the registry the doctor runner
// reads whether it holds this check at its declared phase and order, and
// whether both codes resolve for `ze show diagnostic`.
//
// VALIDATES: the init() in register_linux.go installed the check.
// PREVENTS: a check that `ze doctor` never runs while its unit tests pass.
func TestEgressPopFilterDoctorCheckRegistered(t *testing.T) {
	want := egressPopFilterDoctorCheck
	var found *diagnostic.DoctorCheck
	checks := diagnostic.DoctorChecksForPhase(want.Phase)
	for i := range checks {
		if checks[i].Name == want.Name {
			found = &checks[i]
			break
		}
	}
	if found == nil {
		t.Fatalf("doctor check %q is not registered for phase %q", want.Name, want.Phase)
	}
	if found.Order != want.Order || found.Component != pluginName {
		t.Fatalf("registered %d/%q, want %d/%q", found.Order, found.Component, want.Order, pluginName)
	}

	diagnostic.RegisterBuiltinCodes()
	for _, code := range want.Codes {
		if diagnostic.Lookup(code) == nil {
			t.Errorf("diagnostic code %q is not registered", code)
		}
	}
}
