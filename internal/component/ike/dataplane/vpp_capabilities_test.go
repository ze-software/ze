//go:build ze_vpp

package dataplane

import (
	"errors"
	"slices"
	"testing"
)

// VALIDATES: spec-ipsec-dataplane-selector AC-1 / AC-4 and
// spec-ipsec-spd-final-discard-vpp-ospf AC-2 -- under ze_vpp builds, "vpp" is
// registered as a production backend alongside "kernel" and declares static
// BackendCapabilities matching vppBackend's runtime refusals (policy interface
// required, catch-all available on bound WAN SPD, SA counters unavailable,
// ICMPErrorCheck refused, DFSet refused, while DFCopy/DFClear and copy/fixed
// DSCP are accepted).
// PREVENTS: offline `ze config validate` and cross-backend reload verification
// diverging from VPP's runtime refusals.
func TestVPPBackendCapabilitiesStatic(t *testing.T) {
	got := RegisteredBackends()
	want := []string{"kernel", "vpp"}
	if !slices.Equal(got, want) {
		t.Errorf("RegisteredBackends() = %v, want %v", got, want)
	}

	if !BackendRequiresPolicyInterface("vpp") {
		t.Error("BackendRequiresPolicyInterface(\"vpp\") = false, want true")
	}
	if BackendRequiresPolicyInterface("kernel") {
		t.Error("BackendRequiresPolicyInterface(\"kernel\") = true, want false")
	}

	caps, ok := BackendCapabilitiesFor("vpp")
	if !ok {
		t.Fatal("BackendCapabilitiesFor(\"vpp\") ok = false, want true")
	}
	if !caps.PolicyInterfaceRequired {
		t.Error("vpp PolicyInterfaceRequired = false, want true")
	}
	if caps.CatchAllUnavailable {
		t.Error("vpp CatchAllUnavailable = true, want false")
	}
	if !caps.SACountersUnavailable {
		t.Error("vpp SACountersUnavailable = false, want true")
	}
	if caps.SAOptionsCheck == nil {
		t.Fatal("vpp SAOptionsCheck = nil, want non-nil")
	}

	fixed46, err := FixedOuterDSCP(46)
	if err != nil {
		t.Fatalf("FixedOuterDSCP(46): %v", err)
	}
	fixed0, err := FixedOuterDSCP(0)
	if err != nil {
		t.Fatalf("FixedOuterDSCP(0): %v", err)
	}

	live := &vppBackend{}
	cases := []struct {
		name    string
		opts    SAOptions
		wantErr bool
	}{
		{
			name:    "default copy DF and copy DSCP without ICMP check",
			opts:    SAOptions{DF: DFCopy, OuterDSCP: OuterDSCPCopy, ICMPErrorCheck: false},
			wantErr: false,
		},
		{
			name:    "DF clear with fixed DSCP 46",
			opts:    SAOptions{DF: DFClear, OuterDSCP: fixed46, ICMPErrorCheck: false},
			wantErr: false,
		},
		{
			name:    "DF copy with fixed DSCP 0",
			opts:    SAOptions{DF: DFCopy, OuterDSCP: fixed0, ICMPErrorCheck: false},
			wantErr: false,
		},
		{
			name:    "ICMP error check refused",
			opts:    SAOptions{DF: DFCopy, OuterDSCP: OuterDSCPCopy, ICMPErrorCheck: true},
			wantErr: true,
		},
		{
			name:    "DF set refused",
			opts:    SAOptions{DF: DFSet, OuterDSCP: OuterDSCPCopy, ICMPErrorCheck: false},
			wantErr: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			staticErr := caps.SAOptionsCheck(tc.opts)
			liveErr := live.SAOptionsSupported(tc.opts)
			if tc.wantErr {
				if !errors.Is(staticErr, ErrSAOptionRefused) {
					t.Errorf("static SAOptionsCheck(%+v) = %v, want ErrSAOptionRefused", tc.opts, staticErr)
				}
				if !errors.Is(liveErr, ErrSAOptionRefused) {
					t.Errorf("live SAOptionsSupported(%+v) = %v, want ErrSAOptionRefused", tc.opts, liveErr)
				}
				return
			}
			if staticErr != nil {
				t.Errorf("static SAOptionsCheck(%+v) = %v, want nil", tc.opts, staticErr)
			}
			if liveErr != nil {
				t.Errorf("live SAOptionsSupported(%+v) = %v, want nil", tc.opts, liveErr)
			}
		})
	}
}
