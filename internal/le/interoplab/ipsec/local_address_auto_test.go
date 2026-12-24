// Design: docs/architecture/testing/interop.md -- fail-closed local-address auto interface preference checks.
// Related: local_address_auto.go -- scenario checker and strongSwan list-sas parsers.
package ipsec

import (
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/le/interoplab"
)

const (
	localAddressAutoInitialSA = "ze: #1, ESTABLISHED, IKEv2, 1111111111111111_i 2222222222222222_r*\n" +
		"  local  '172.28.0.3' @ 172.28.0.3[4500]\n" +
		"  remote '172.28.0.2' @ 172.28.0.2[4500]\n" +
		"  ze-child: #1, reqid 1, INSTALLED, TUNNEL, ESP:AES_GCM_16-256\n"
	localAddressAutoRenewedInterfaceSA = "ze: #2, ESTABLISHED, IKEv2, 3333333333333333_i 4444444444444444_r*\n" +
		"  local  '172.28.0.3' @ 172.28.0.3[4500]\n" +
		"  remote '172.28.0.2' @ 172.28.0.2[4500]\n" +
		"  ze-child: #2, reqid 1, INSTALLED, TUNNEL, ESP:AES_GCM_16-256\n"
	localAddressAutoRenewedRouteSA = "ze: #2, ESTABLISHED, IKEv2, 3333333333333333_i 4444444444444444_r*\n" +
		"  local  '172.28.0.3' @ 172.28.0.3[4500]\n" +
		"  remote '172.28.0.2' @ 172.28.0.8[4500]\n" +
		"  ze-child: #2, reqid 1, INSTALLED, TUNNEL, ESP:AES_GCM_16-256\n"
	localAddressAutoRoutePreferred = "172.28.0.3 dev eth0 src 172.28.0.8 uid 0\n    cache\n"
)

func localAddressAutoScriptedLab(routeOut string, listSAs ...string) *fakeCheckerLab {
	fake := scriptedLab()
	fake.answer(swanPeer, []string{"swanctl", "--list-sas"}, listSAs...)
	fake.answer(zePeer, []string{"ip", ipObjectAddress, wordAdd, localAddressAutoRouteSource + "/24", ipArgDev, containerInterface}, "")
	fake.answer(zePeer, []string{"ip", ipWordRoute, ipWordReplace, swanIP + "/32", ipArgDev, containerInterface, ipWordSrc, localAddressAutoRouteSource}, "")
	fake.answer(zePeer, []string{"ip", ipWordRoute, "get", swanIP}, routeOut)
	fake.answer(zePeer, interoplab.ZeCLICommand(localAddressAutoClearSA), "ok\n")
	return fake
}

// VALIDATES: The checker accepts a re-established IKE SA that still arrives
// from eth0's primary address even when the route prefers the secondary source.
// PREVENTS: False negatives when local-address auto properly follows interface.
func TestLocalAddressAutoUsesInterfacePasses(t *testing.T) {
	fake := localAddressAutoScriptedLab(
		localAddressAutoRoutePreferred,
		localAddressAutoInitialSA,
		localAddressAutoInitialSA,
		localAddressAutoInitialSA,
		localAddressAutoRenewedInterfaceSA,
	)
	if err := checkLocalAddressAutoUsesInterface(t.Context(), checkerFixture(fake)); err != nil {
		t.Fatalf("expected pass when route prefers %s and new SA uses %s: %v", localAddressAutoRouteSource, zeIP, err)
	}
}

// VALIDATES: The checker refuses a re-established IKE SA whose remote endpoint
// switched to the route-preferred secondary address.
// PREVENTS: AC-4 passing if local-address auto consulted the route before interface.
func TestLocalAddressAutoUsesInterfaceRejectsRouteSource(t *testing.T) {
	fake := localAddressAutoScriptedLab(
		localAddressAutoRoutePreferred,
		localAddressAutoInitialSA,
		localAddressAutoInitialSA,
		localAddressAutoInitialSA,
		localAddressAutoRenewedRouteSA,
	)
	err := checkLocalAddressAutoUsesInterface(t.Context(), checkerFixture(fake))
	if err == nil {
		t.Fatalf("accepted re-established SA using route source %s", localAddressAutoRouteSource)
	}
	if !strings.Contains(err.Error(), localAddressAutoRouteSource) || !strings.Contains(err.Error(), zeIP) {
		t.Fatalf("unexpected error: %v", err)
	}
}

// VALIDATES: The checker requires exact route preference for src 172.28.0.8
// before clearing the SA.
// PREVENTS: A vacuous pass when the route still preferred 172.28.0.2 or only
// matched a longer address sharing the 172.28.0.8 prefix.
func TestLocalAddressAutoUsesInterfaceRejectsUnpreferredRoute(t *testing.T) {
	for _, test := range []struct {
		name     string
		routeOut string
	}{
		{name: "primary address", routeOut: "172.28.0.3 dev eth0 src 172.28.0.2 uid 0\n"},
		{name: "prefix substring", routeOut: "172.28.0.3 dev eth0 src 172.28.0.80 uid 0\n"},
		{name: "missing src", routeOut: "172.28.0.3 dev eth0 uid 0\n"},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := localAddressAutoScriptedLab(
				test.routeOut,
				localAddressAutoInitialSA,
				localAddressAutoInitialSA,
				localAddressAutoInitialSA,
				localAddressAutoRenewedInterfaceSA,
			)
			err := checkLocalAddressAutoUsesInterface(t.Context(), checkerFixture(fake))
			if err == nil || !strings.Contains(err.Error(), "does not prefer src "+localAddressAutoRouteSource) {
				t.Fatalf("route %q verdict = %v; want preference error", test.routeOut, err)
			}
		})
	}
}

// VALIDATES: The checker fails when strongSwan never reports an IKE SA with a
// new initiator SPI after the clear.
// PREVENTS: The pre-clear SA satisfying the post-clear endpoint assertion.
func TestLocalAddressAutoUsesInterfaceRejectsUnchangedSPI(t *testing.T) {
	fake := localAddressAutoScriptedLab(
		localAddressAutoRoutePreferred,
		localAddressAutoInitialSA,
	)
	err := checkLocalAddressAutoUsesInterface(t.Context(), checkerFixture(fake))
	if err == nil || !strings.Contains(err.Error(), "new initiator SPI") {
		t.Fatalf("unchanged SPI verdict = %v; want new initiator SPI timeout", err)
	}
}
