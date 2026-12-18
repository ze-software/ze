// Design: docs/guide/rpki.md -- an Invalid route stays in Adj-RIB-In, ineligible for selection
// Related: scenarios_routing.go -- requireRPKITransit reads the live answer this file judges.

package siteterminaldemo

import (
	"encoding/json"
	"fmt"
)

// The validation states bgp-adj-rib-in reports in its `validation-state`
// field. They copy ValidationValid, ValidationNotFound and ValidationInvalid in
// internal/component/bgp/plugins/adj_rib_in/rib_validation.go, because le does
// not import a plugin package; TestRPKIDemoStatesAgreeWithAdjRIBIn compares them.
const (
	rpkiDemoStateValid    = 1
	rpkiDemoStateNotFound = 2
	rpkiDemoStateInvalid  = 3
)

// showAdjRIBIn reads the Adj-RIB-In of every lab peer. bgp-adj-rib-in answers it
// in the unified show rib row shape (queryRoutes, internal/component/bgp/plugins/adj_rib_in),
// with the store's address, key and validation facts under attributes.
const showAdjRIBIn = "show rib bgp | adj-rib-in | json | no-more"

// rpkiDemoRoute is one Adj-RIB-In row of the rpki demo: the store's route key,
// RFC 6811 state bgp-rpki gave it, and whether that state made the path
// ineligible for the decision process, carried under attributes.
type rpkiDemoRoute struct {
	Attributes rpkiDemoRouteAttrs `json:"attributes"`
}

type rpkiDemoRouteAttrs struct {
	Address         string `json:"address"`
	Key             string `json:"key"`
	ValidationState int    `json:"validation-state"`
	Ineligible      bool   `json:"ineligible"`
}

// rpkiDemoRoutesExpected is what the demo's RTR cache and its policy
// (`invalid reject`, `not-found accept`) produce for the three prefixes the
// peer announces in demos/terminal/showcase-lab/transit.msg. `reject` keeps the Invalid
// route in Adj-RIB-In and marks it ineligible; it does not drop it.
var rpkiDemoRoutesExpected = []rpkiDemoRouteAttrs{
	{Key: "ipv4/unicast:9.43.0.0/24", ValidationState: rpkiDemoStateValid, Ineligible: false},
	{Key: "ipv4/unicast:10.43.0.0/24", ValidationState: rpkiDemoStateInvalid, Ineligible: true},
	{Key: "ipv4/unicast:11.43.0.0/24", ValidationState: rpkiDemoStateNotFound, Ineligible: false},
}

// checkRPKIDemoAdjRIBIn judges the JSON answer of showAdjRIBIn
// for the transit peer (loopbackPeerAddress) of the shared lab, whose other
// peers hold routes of their own. It reads that peer's rows alone and
// answers nil only when that peer holds exactly the expected routes. Once
// RPKI is committed (validated), each route also carries its expected state
// and eligibility; before the commit no route may be ineligible yet. It names
// the first route that differs otherwise.
func checkRPKIDemoAdjRIBIn(document string, validated bool) error {
	const peer = loopbackPeerAddress
	var answer struct {
		Routes []rpkiDemoRoute `json:"routes"`
	}
	if err := json.Unmarshal([]byte(document), &answer); err != nil {
		return fmt.Errorf("validation failed: adj-rib-in answer is not JSON: %w\n%s", err, document)
	}
	var routes []rpkiDemoRouteAttrs
	held := make(map[string]rpkiDemoRouteAttrs, len(answer.Routes))
	for _, route := range answer.Routes {
		if route.Attributes.Address != peer {
			continue
		}
		routes = append(routes, route.Attributes)
		held[route.Attributes.Key] = route.Attributes
	}
	for _, expected := range rpkiDemoRoutesExpected {
		route, found := held[expected.Key]
		if !found {
			return fmt.Errorf("validation failed: Adj-RIB-In of %s holds no %s\n%s", peer, expected.Key, document)
		}
		if !validated {
			if route.Ineligible {
				return fmt.Errorf("validation failed: %s is ineligible before RPKI is committed\n%s", expected.Key, document)
			}
			continue
		}
		if route.ValidationState != expected.ValidationState {
			return fmt.Errorf("validation failed: %s has validation-state %d and ineligible %t, expected %d and %t\n%s",
				expected.Key, route.ValidationState, route.Ineligible,
				expected.ValidationState, expected.Ineligible, document)
		}
		if route.Ineligible != expected.Ineligible {
			return fmt.Errorf("validation failed: %s has validation-state %d and ineligible %t, expected %d and %t\n%s",
				expected.Key, route.ValidationState, route.Ineligible,
				expected.ValidationState, expected.Ineligible, document)
		}
	}
	// The row count, not the key count: a key announced twice is one route too many.
	if len(routes) != len(rpkiDemoRoutesExpected) {
		return fmt.Errorf("validation failed: Adj-RIB-In of %s holds %d routes, expected %d\n%s",
			peer, len(routes), len(rpkiDemoRoutesExpected), document)
	}
	return nil
}
