package vpp

import (
	"testing"

	"github.com/ze-software/ze/internal/core/diagnostic"
)

// TestEveryNewCodeIsDeclared verifies that all four new VPP NUMA, SMT, and
// DPDK queue diagnostic codes register via diagnostic.Register with complete
// operator metadata and host-verdict marking where appropriate.
//
// VALIDATES: AC-1, AC-2, AC-11, AC-12 -- every new doctor-vpp-* code resolves
// via diagnostic.Lookup for `ze show diagnostic <code>`.
// PREVENTS: doctor checks or logs emitting unregistered diagnostic codes.
func TestEveryNewCodeIsDeclared(t *testing.T) {
	cases := []struct {
		code        string
		hostVerdict bool
	}{
		{code: doctorVPPNUMAAlignmentCode, hostVerdict: false},
		{code: doctorVPPSMTSiblingsCode, hostVerdict: false},
		{code: doctorVPPDPDKQueuesUnreadableCode, hostVerdict: true},
		{code: doctorVPPDPDKQueuesSkippedCode, hostVerdict: true},
		{code: doctorVPPDPDKLeftBoundCode, hostVerdict: false},
		{code: doctorVPPStartMethodCode, hostVerdict: false},
		{code: doctorVPPRecoveryCode, hostVerdict: false},
		{code: doctorVPPPortAbsentCode, hostVerdict: false},
		{code: doctorVPPMemoryRefusedCode, hostVerdict: true},
		{code: doctorVPPMemoryShortCode, hostVerdict: true},
		{code: doctorVPPModuleMissingCode, hostVerdict: false},
		{code: doctorVPPNotCheckedCode, hostVerdict: false},
	}

	for _, tc := range cases {
		meta := diagnostic.Lookup(tc.code)
		if meta == nil {
			t.Fatalf("diagnostic.Lookup(%q) = nil, want registered code", tc.code)
		}
		if meta.Title == "" {
			t.Errorf("%s has empty Title", tc.code)
		}
		if meta.Description == "" {
			t.Errorf("%s has empty Description", tc.code)
		}
		if len(meta.Examples) == 0 {
			t.Errorf("%s has no Examples", tc.code)
		}
		if meta.HostVerdict != tc.hostVerdict {
			t.Errorf("%s HostVerdict = %v, want %v", tc.code, meta.HostVerdict, tc.hostVerdict)
		}
	}
}
