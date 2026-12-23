// Design: docs/architecture/web-interface.md -- the names of the self-signed certificate

package selfcert

import (
	"slices"
	"testing"

	"github.com/ze-software/ze/internal/core/vrfnet"
	"github.com/ze-software/ze/internal/test/userns"
	"github.com/ze-software/ze/internal/test/vrftest"
)

// VALIDATES: spec-vrf-3-linux-instances AC-20 -- the certificate of a listener on every
// address does not name the address of a member of a named instance. It names that of an
// interface with no master, and that in a VRF device Ze did not make.
// PREVENTS: a certificate that shows the addresses of an instance to each client of the
// default one.
//
// MUTATION: take the test of `inside` out of interfaceHosts.
func TestHostAddressReadersLeaveOutMembers(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	vrftest.AddHostAddresses(t, vrfnet.OwnedAliasPrefix+"test")
	hosts := WebCertHosts("0.0.0.0:443", nil)
	for address, want := range map[string]bool{
		vrftest.MemberAddress: false, vrftest.OutsideAddress: true, vrftest.HandMadeAddress: true,
	} {
		if got := slices.Contains(hosts, address); got != want {
			t.Errorf("the certificate names %s: %v, want %v (all: %v)", address, got, want, hosts)
		}
	}
}
