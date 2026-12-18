package engine

import (
	"testing"

	"github.com/ze-software/ze/internal/component/ike/dataplane"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/diagnostic"
)

// TestIPsecDoctorCodesRegistered reads the doctor checks this package's init()
// registered and looks up every code they declare.
//
// The codes come from the registration rather than from a list here, so a check
// added, removed, or given another code is judged without an edit to this file.
//
// VALIDATES: `ze show diagnostic <code>` resolves every code an IPsec readiness check
// reports.
// PREVENTS: a diagnostic an operator cannot look up.
func TestIPsecDoctorCodesRegistered(t *testing.T) {
	diagnostic.RegisterBuiltinCodes()

	checks, codes := 0, 0
	for _, check := range registry.PluginDoctorChecks() {
		if check.PluginName != "ike" {
			continue
		}
		checks++
		for _, code := range check.Codes {
			codes++
			if diagnostic.Lookup(code) == nil {
				t.Errorf("doctor check %q declares code %q, which the code registry does not hold", check.Name, code)
			}
		}
	}
	if checks == 0 || codes == 0 {
		t.Fatalf("the ike registration answered %d doctor checks and %d codes, so nothing was judged", checks, codes)
	}
	if diagnostic.Lookup(codeDoctorIPsecChildHardLifetimeExpired) == nil {
		t.Errorf("event doctor code %q is not registered in diagnostic.Lookup", codeDoctorIPsecChildHardLifetimeExpired)
	}
	// The peer-removal fixture reads the same constant, so only this literal
	// holds the published spelling.
	if dataplane.CodeDoctorIPsecESPFormTUN != "doctor-ipsec-esp-form-tun" {
		t.Errorf("the TUN device code is spelled %q, the guide names doctor-ipsec-esp-form-tun", dataplane.CodeDoctorIPsecESPFormTUN)
	}
}
