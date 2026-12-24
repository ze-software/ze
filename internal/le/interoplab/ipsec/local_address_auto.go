// Design: docs/architecture/testing/interop.md -- local-address auto prefers vpn ipsec interface over route source.
// Related: test/interop-ipsec/scenarios/local-address-auto-uses-interface -- peer configs.
// Related: checkers.go -- scenarioCheckers registers local-address-auto-uses-interface.
// Related: mobike.go -- shared strongSwan list-sas regexes and moved address constant.
package ipsec

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/le/interoplab"
)

const (
	localAddressAutoRouteSource = mobikeZeMoved
	localAddressAutoIKEPort     = "4500"
	localAddressAutoClearSA     = "clear vpn ipsec sa all"
)

type swanIKERecord struct {
	initiatorSPI string
	remoteAddr   string
	remotePort   string
}

// checkLocalAddressAutoUsesInterface proves AC-4: with both `vpn ipsec
// interface eth0` and `local-address auto` configured, Ze keeps dialing from
// eth0's first IPv4 address (172.28.0.2) even when a host route toward
// strongSwan prefers secondary address 172.28.0.8.
//
// Method, in order:
//
//  1. Establish with MOBIKE disabled on strongSwan and record the initial IKE
//     SA initiator SPI, verifying strongSwan sees Ze at 172.28.0.2[4500]
//     (Ze always offers MOBIKE in IKE_AUTH, so IKE floats to UDP 4500 even
//     when strongSwan refuses MOBIKE).
//  2. Add 172.28.0.8/24 to eth0 on Ze and replace the host route to
//     strongSwan with `src 172.28.0.8`.
//  3. Read `ip route get 172.28.0.3` on Ze and require `src 172.28.0.8`.
//  4. Clear the SA in Ze and wait for strongSwan to report an ESTABLISHED IKE
//     SA whose initiator SPI differs from step 1.
//  5. Require strongSwan's new IKE SA to report Ze at 172.28.0.2[4500], and
//     explicitly reject 172.28.0.8.
func checkLocalAddressAutoUsesInterface(ctx context.Context, lab *scenarioLab) error {
	if err := establish(ctx, lab); err != nil {
		return err
	}
	initialOut, err := lab.listSAs(ctx)
	if err != nil {
		return err
	}
	initial, err := parseLocalAddressAutoSwanSA(initialOut)
	if err != nil {
		return fmt.Errorf("initial SA: %w", err)
	}
	if err := requireSwanRemoteEndpoint(initial, zeIP, localAddressAutoIKEPort, initialOut); err != nil {
		return fmt.Errorf("initial SA: %w", err)
	}

	if err := lab.preferSecondaryRouteSource(ctx, localAddressAutoRouteSource); err != nil {
		return err
	}

	if _, err := lab.zeCLI(ctx, localAddressAutoClearSA); err != nil {
		return fmt.Errorf("clear Ze SA: %w", err)
	}
	newOut, _, err := interoplab.Wait(ctx, interoplab.WaitOptions{
		Timeout:     lab.timeout,
		Interval:    time.Second,
		Description: "re-established strongSwan IKE SA with a new initiator SPI",
	}, func(probe context.Context) (string, error) {
		return lab.listSAs(probe)
	}, func(output string) bool {
		return swanSAHasNewInitiatorSPI(output, initial.initiatorSPI)
	})
	if err != nil {
		return err
	}
	after, err := parseLocalAddressAutoSwanSA(newOut)
	if err != nil {
		return fmt.Errorf("re-established SA: %w", err)
	}
	if after.remoteAddr == localAddressAutoRouteSource {
		return interoplab.WithSearchedOutput(fmt.Errorf(
			"re-established SA used route-preferred source %s instead of %s address %s",
			localAddressAutoRouteSource, containerInterface, zeIP), newOut)
	}
	if err := requireSwanRemoteEndpoint(after, zeIP, localAddressAutoIKEPort, newOut); err != nil {
		return fmt.Errorf("re-established SA: %w", err)
	}
	return nil
}

func (l *scenarioLab) preferSecondaryRouteSource(ctx context.Context, source string) error {
	commands := [][]string{
		{"ip", ipObjectAddress, wordAdd, source + "/24", ipArgDev, containerInterface},
		{"ip", ipWordRoute, ipWordReplace, swanIP + "/32", ipArgDev, containerInterface, ipWordSrc, source},
	}
	for _, command := range commands {
		if _, err := l.exec(ctx, zePeer, command...); err != nil {
			return fmt.Errorf("configure route source %s on %s: %w", source, containerInterface, err)
		}
	}
	routeOut, err := l.exec(ctx, zePeer, "ip", ipWordRoute, "get", swanIP)
	if err != nil {
		return fmt.Errorf("query route to %s: %w", swanIP, err)
	}
	if !routeGetPrefersSource(routeOut, source) {
		return interoplab.WithSearchedOutput(fmt.Errorf(
			"route to %s does not prefer src %s", swanIP, source), routeOut)
	}
	return nil
}

func parseLocalAddressAutoSwanSA(answer string) (swanIKERecord, error) {
	ikeMatches := mobikeSwanIKE.FindAllStringSubmatch(answer, -1)
	if len(ikeMatches) != 1 {
		return swanIKERecord{}, interoplab.WithSearchedOutput(
			fmt.Errorf("expected exactly one established IKE SA, found %d", len(ikeMatches)), answer)
	}
	if ikeCount := strings.Count(answer, "IKEv2,"); ikeCount != 1 {
		return swanIKERecord{}, interoplab.WithSearchedOutput(
			fmt.Errorf("expected exactly one IKEv2 SA entry, found %d", ikeCount), answer)
	}
	remoteMatches := mobikeSwanRemote.FindAllStringSubmatch(answer, -1)
	if len(remoteMatches) != 1 {
		return swanIKERecord{}, interoplab.WithSearchedOutput(
			fmt.Errorf("expected exactly one remote IKE endpoint, found %d", len(remoteMatches)), answer)
	}
	return swanIKERecord{
		initiatorSPI: ikeMatches[0][1],
		remoteAddr:   remoteMatches[0][1],
		remotePort:   remoteMatches[0][2],
	}, nil
}

func swanSAHasNewInitiatorSPI(answer, initialInitiatorSPI string) bool {
	sa, err := parseLocalAddressAutoSwanSA(answer)
	if err != nil {
		return false
	}
	return sa.initiatorSPI != initialInitiatorSPI
}

func requireSwanRemoteEndpoint(sa swanIKERecord, wantAddr, wantPort, raw string) error {
	if sa.remoteAddr != wantAddr {
		return interoplab.WithSearchedOutput(fmt.Errorf(
			"strongSwan remote address is %s[%s], want %s[%s]",
			sa.remoteAddr, sa.remotePort, wantAddr, wantPort), raw)
	}
	if sa.remotePort != wantPort {
		return interoplab.WithSearchedOutput(fmt.Errorf(
			"strongSwan remote port is %s[%s], want %s[%s]",
			sa.remoteAddr, sa.remotePort, wantAddr, wantPort), raw)
	}
	return nil
}

func routeGetPrefersSource(output, want string) bool {
	fields := strings.Fields(output)
	for i := range len(fields) - 1 {
		if fields[i] == ipWordSrc && fields[i+1] == want {
			return true
		}
	}
	return false
}
