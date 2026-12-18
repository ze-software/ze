// Design: docs/architecture/testing/interop.md -- live RPKI policy reload observations.
package bgp

import (
	"fmt"
	"strings"
	"testing"
)

// rpkiReloadCheckerBranches rejects incomplete retention and cross-route evidence.
func rpkiReloadCheckerBranches(t *testing.T) {
	const control = "10.58.0.0/16 unicast [ze_peer 12:00:00] * (100)\n\tbgp_path: 65000 65001\n"
	const invalid = "9.58.0.0/24 unicast [ze_peer 12:00:00] * (100)\n\tbgp_path: 65000 65001\n"
	for _, test := range []struct {
		name     string
		output   string
		accepted bool
		valid    bool
	}{
		{"rejected", control, false, true},
		{"accepted", control + invalid, true, true},
		{"invalid leaked", control + invalid, false, false},
		{"invalid not exported", control, true, false},
		{"unanswered query", "", false, false},
		{"control lost", invalid, true, false},
		{"wrong invalid origin", control + strings.Replace(invalid, "65000 65001", "65000 65003", 1), true, false},
		{"prefix substring", control + strings.Replace(invalid, "9.58.0.0/24", "19.58.0.0/24", 1), true, false},
		{"covering route", control + strings.Replace(invalid, "9.58.0.0/24", "9.58.0.0/16", 1), true, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			err := requireRPKIReloadExport(test.output, test.accepted)
			if (err == nil) != test.valid {
				t.Fatalf("accepted=%t: export error=%v, want valid=%t", test.accepted, err, test.valid)
			}
		})
	}

	best := func(prefix, peer string, won bool) string {
		return fmt.Sprintf(`{"prefix":%q,"family":"ipv4/unicast","attributes":{"peer":%q,"direction":"received","best":%t}}`, prefix, peer, won)
	}
	firstTen := func(rows ...string) string {
		return zePipedRowsDocument(zeRIBRowsKey, zePipeFirst, `[`+strings.Join(rows, ",")+`]`)
	}
	winner := best(rpkiReloadControl, "172.30.0.3", true)
	sibling := best(rpkiReloadControl, "172.30.0.9", false)
	// The sibling follows the winner of its prefix and takes nothing from it.
	winners, err := rpkiReloadWinners(firstTen(winner, sibling, best(rpkiReloadInvalid, "172.30.0.3", true)))
	if err != nil {
		t.Fatalf("best rows refused: %v", err)
	}
	if len(winners) != 2 || winners[rpkiReloadControl] != "172.30.0.3" || winners[rpkiReloadInvalid] != "172.30.0.3" {
		t.Fatalf("winners = %v", winners)
	}
	if winners, err := rpkiReloadWinners(firstTen(sibling)); err != nil || len(winners) != 0 {
		t.Fatalf("a sibling alone answered winners %v, %v", winners, err)
	}
	for name, output := range map[string]string{
		"two winners":     firstTen(winner, best(rpkiReloadControl, "172.30.0.9", true)),
		"no best":         firstTen(strings.Replace(winner, `,"best":true`, "", 1)),
		"no peer":         firstTen(strings.Replace(winner, `"peer":"172.30.0.3",`, "", 1)),
		"no chain":        `{"routes":[` + winner + `]}`,
		"another command": zePipedRowsDocument(zeRIBRowsKey, zePipeReceived, `[`+winner+`]`),
	} {
		t.Run(name, func(t *testing.T) {
			if winners, err := rpkiReloadWinners(output); err == nil {
				t.Fatalf("%s answered winners %v", output, winners)
			}
		})
	}

	valid, invalidState := uint8(1), uint8(3)
	eligible, ineligible := false, true
	received := []rpkiReloadRoute{
		{Family: "ipv4/unicast", Attributes: rpkiReloadRouteAttrs{Key: "ipv4/unicast:" + rpkiReloadControl, Attributes: "40010100", NextHop: "ac1e0003", NLRI: "100a3a", State: &valid, Ineligible: &eligible}},
		{Family: "ipv4/unicast", Attributes: rpkiReloadRouteAttrs{Key: "ipv4/unicast:" + rpkiReloadInvalid, Attributes: "40010100", NextHop: "ac1e0003", NLRI: "18093a00", State: &invalidState, Ineligible: &ineligible}},
	}
	original, err := requireRPKIReloadRoutes(received, false, nil)
	if err != nil {
		t.Fatal(err)
	}
	received[1].Attributes.Ineligible = &eligible
	if _, err := requireRPKIReloadRoutes(received, true, original); err != nil {
		t.Fatalf("accepting the retained route failed: %v", err)
	}
	received[1].Attributes.Ineligible = &ineligible
	if _, err := requireRPKIReloadRoutes(received, false, original); err != nil {
		t.Fatalf("restoring rejection failed: %v", err)
	}
	for _, test := range []struct {
		name   string
		mutate func([]rpkiReloadRoute) []rpkiReloadRoute
	}{
		{"route removed", func(routes []rpkiReloadRoute) []rpkiReloadRoute { return routes[:1] }},
		{"duplicate path", func(routes []rpkiReloadRoute) []rpkiReloadRoute { return append(routes, routes[1]) }},
		{"eligible invalid", func(routes []rpkiReloadRoute) []rpkiReloadRoute {
			routes[1].Attributes.Ineligible = &eligible
			return routes
		}},
		{"missing eligibility", func(routes []rpkiReloadRoute) []rpkiReloadRoute { routes[1].Attributes.Ineligible = nil; return routes }},
		{"validation state lost", func(routes []rpkiReloadRoute) []rpkiReloadRoute { routes[1].Attributes.State = nil; return routes }},
		{"attributes rewritten", func(routes []rpkiReloadRoute) []rpkiReloadRoute {
			routes[1].Attributes.Attributes = "40010101"
			return routes
		}},
		{"next hop rewritten", func(routes []rpkiReloadRoute) []rpkiReloadRoute {
			routes[1].Attributes.NextHop = "ac1e0002"
			return routes
		}},
		{"NLRI rewritten", func(routes []rpkiReloadRoute) []rpkiReloadRoute {
			routes[1].Attributes.NLRI = "18093a01"
			return routes
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			routes := test.mutate(append([]rpkiReloadRoute(nil), received...))
			if _, err := requireRPKIReloadRoutes(routes, false, original); err == nil {
				t.Fatal("incorrect retained-route observation accepted")
			}
		})
	}
}
