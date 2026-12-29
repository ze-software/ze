//go:build linux

// Design: docs/architecture/doctor-and-health-checks.md -- the readiness check this plugin owns
// Detail: doctor_linux.go -- checkKernelNexthop, askKernelNexthops

package fibkernel

import (
	"fmt"
	"strings"
	"testing"

	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/core/diagnostic"
)

// kernelNexthopsAnswer stands in a kernel that answers RTM_GETNEXTHOP with err.
func kernelNexthopsAnswer(t *testing.T, err error) {
	t.Helper()
	previous := askKernelNexthops
	askKernelNexthops = func() error { return err }
	t.Cleanup(func() { askKernelNexthops = previous })
}

// TestKernelNexthopCheckReadsTheKernelsAnswer drives the check over the three
// answers a kernel can give.
//
// VALIDATES: a kernel with nexthop objects draws no finding; one that answers
// EOPNOTSUPP draws a warning that says what Ze cannot install; any other failure
// draws a warning that says the check could not be made.
// PREVENTS: a warning on every kernel, from a /proc file no Linux has, and a
// failed question read as a kernel without the feature.
func TestKernelNexthopCheckReadsTheKernelsAnswer(t *testing.T) {
	cases := []struct {
		name   string
		answer error
		says   string
	}{
		{"supported", nil, ""},
		{"not supported", fmt.Errorf("dump nexthops: %w", unix.EOPNOTSUPP), "this kernel has no nexthop objects"},
		{"not answered", unix.ENOBUFS, "could not check whether the kernel has nexthop objects"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			kernelNexthopsAnswer(t, tc.answer)
			found := checkKernelNexthop(diagnostic.DoctorCheckContext{})
			if tc.says == "" {
				if len(found) != 0 {
					t.Fatalf("findings = %+v, want none", found)
				}
				return
			}
			if len(found) != 1 {
				t.Fatalf("findings = %+v, want one", found)
			}
			if found[0].Code != codeKernelNexthop || found[0].Severity != diagnostic.SeverityWarning {
				t.Fatalf("finding = %s/%s, want %s at warning", found[0].Code, found[0].Severity, codeKernelNexthop)
			}
			if !strings.Contains(found[0].Message, tc.says) {
				t.Fatalf("message = %q, want %q", found[0].Message, tc.says)
			}
			if found[0].Fix == "" {
				t.Fatal("the finding names no fix")
			}
		})
	}
}

// TestKernelNexthopCheckAsksThisKernel asks the kernel the test runs on, with no
// stand-in. Every kernel Ze is tested on is newer than Linux 5.3.
//
// VALIDATES: the real question gets a real answer, with no privilege.
// PREVENTS: a query that fails on every host, behind a stand-in that never does.
func TestKernelNexthopCheckAsksThisKernel(t *testing.T) {
	if found := checkKernelNexthop(diagnostic.DoctorCheckContext{}); len(found) != 0 {
		t.Fatalf("findings on this kernel = %+v, want none", found)
	}
}
