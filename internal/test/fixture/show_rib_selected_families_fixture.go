// Design: docs/functional-tests.md -- the show rib checks, the winner of every family
// Related: register_show_rib_selected_families.go -- the registration of this check
// Related: show_rib_answer.go -- the single `ze cli` runs it judges

package fixture

import (
	"context"
	"errors"
	"fmt"

	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	// showRIBWinnerPeer announces each route with LOCAL_PREF 200.
	showRIBWinnerPeer = addrLoopback
	// showRIBLoserPeer announces the same routes with LOCAL_PREF 100.
	showRIBLoserPeer = addrLoopbackSecond
)

// showRIBSelectedFamilies are the families both peers announce one route of.
// enumeration: exempt (these are the families test/plugin/show-rib-bgp-selected-every-family.ci configures on both peers and announces one route in; a family the registry gains is not announced there)
var showRIBSelectedFamilies = [...]string{familyIPv4Unicast, "ipv4/mpls-vpn", familyL2VPNEVPN, familyIPv4Flow}

// showRIBSelectedRoute is the part of one `show rib bgp` row that says who
// announced it and whether it won.
type showRIBSelectedRoute struct {
	Selected   *bool `json:"selected"`
	Attributes struct {
		Peer string `json:"peer"`
		Best *bool  `json:"best"`
	} `json:"attributes"`
}

// showRIBSelectedAnswer is the envelope those rows come in.
type showRIBSelectedAnswer struct {
	Routes         []showRIBSelectedRoute `json:"routes"`
	RoutesTotal    *int                   `json:"routes-total"`
	RoutesSelected *int                   `json:"routes-selected"`
}

// showRIBSelectedEveryFamily implements `le test fixture
// plugin/show-rib-selected-families`. For each family it requires that the
// received rows and `| candidates` hold both peers' routes with the winner
// alone marked, and that `| best` holds the winner's route alone.
func showRIBSelectedEveryFamily(ctx context.Context, args []string) error {
	if len(args) != 0 {
		return errors.New("usage: plugin/show-rib-selected-families")
	}
	checkCtx, cancel := showRIBCheckContext(ctx)
	defer cancel()
	for _, family := range showRIBSelectedFamilies {
		var tb textbuf.Buffer
		scope := tb.Str("show rib bgp | limit family ").Str(family).String()
		if err := showRIBCheck(checkCtx, scope+" | json compact", judgeBothPaths); err != nil {
			return err
		}
		if err := showRIBCheck(checkCtx, scope+" | candidates | json compact", judgeBothPaths); err != nil {
			return err
		}
		if err := showRIBCheck(checkCtx, scope+" | best | json compact", judgeWinnerAlone); err != nil {
			return err
		}
	}
	var tb textbuf.Buffer
	return tb.Str("OK: selected and attributes.best verified across ipv4/unicast, ipv4/mpls-vpn, l2vpn/evpn, and ipv4/flow\n").StdOut()
}

// readSelectedAnswer decodes an answer that must hold want routes, one of them
// selected.
func readSelectedAnswer(answer string, want int) ([]showRIBSelectedRoute, error) {
	var document showRIBSelectedAnswer
	if err := decodeShowRIBAnswer(answer, &document); err != nil {
		return nil, err
	}
	if len(document.Routes) != want {
		return nil, fmt.Errorf("got %d routes, want %d", len(document.Routes), want)
	}
	if !holdsValue(document.RoutesTotal, want) {
		return nil, fmt.Errorf("%s is not %d", showRIBKeyRoutesTotal, want)
	}
	if !holdsValue(document.RoutesSelected, 1) {
		return nil, fmt.Errorf("%s is not 1", showRIBKeyRoutesSelected)
	}
	return document.Routes, nil
}

// judgeBothPaths requires one route of each peer: the winner's marked selected
// and best, the loser's marked neither.
func judgeBothPaths(answer string) error {
	routes, err := readSelectedAnswer(answer, 2)
	if err != nil {
		return err
	}
	byPeer := make(map[string]*showRIBSelectedRoute, len(routes))
	for index := range routes {
		byPeer[routes[index].Attributes.Peer] = &routes[index]
	}
	for _, path := range []struct {
		peer string
		won  bool
	}{{showRIBWinnerPeer, true}, {showRIBLoserPeer, false}} {
		route, held := byPeer[path.peer]
		if !held {
			return fmt.Errorf("no route of peer %s", path.peer)
		}
		if err := judgeMarks(route, path.won); err != nil {
			return err
		}
	}
	return nil
}

// judgeWinnerAlone requires the winner's route and no other.
func judgeWinnerAlone(answer string) error {
	routes, err := readSelectedAnswer(answer, 1)
	if err != nil {
		return err
	}
	if peer := routes[0].Attributes.Peer; peer != showRIBWinnerPeer {
		return fmt.Errorf("the winner is the route of peer %s, want %s", peer, showRIBWinnerPeer)
	}
	return judgeMarks(&routes[0], true)
}

// judgeMarks requires both marks of a route to say won. A mark the row lacks is
// neither true nor false, so it fails.
func judgeMarks(route *showRIBSelectedRoute, won bool) error {
	if !holdsValue(route.Selected, won) {
		return fmt.Errorf("the route of peer %s does not have selected=%t", route.Attributes.Peer, won)
	}
	if !holdsValue(route.Attributes.Best, won) {
		return fmt.Errorf("the route of peer %s does not have attributes.best=%t", route.Attributes.Peer, won)
	}
	return nil
}
