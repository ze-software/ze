// Design: docs/functional-tests.md -- the show rib checks, the key of each monitored peer and feed
// Related: register_bmp_peer_keys.go -- the registration of this check
// Related: bmp_feeder_fixture.go -- the router whose peers this check reads
// Related: show_rib_answer.go -- the single `ze cli` runs it judges

package fixture

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	bmpPeerKeysCommand = "show bmp | peers | json compact"
	bmpPeerKeysFeed    = "adj-rib-in-post-policy"
)

// bmpMonitoredPeer is the part of a `show bmp | peers` row that names the RIB
// key of the peer's pre-policy routes and of each feed it sends.
type bmpMonitoredPeer struct {
	RIBPeer  string `json:"rib-peer"`
	RIBFeeds []struct {
		Feed    string `json:"feed"`
		RIBPeer string `json:"rib-peer"`
	} `json:"rib-feeds"`
}

// bmpPeerKeys implements `le test fixture plugin/bmp-peer-keys`, over the routes
// `client/bmp-feeder ... provider` sends. It takes the keys `show bmp | peers`
// prints and requires `show rib bmp | limit peer <key>` to answer exactly the
// routes of that peer and feed.
func bmpPeerKeys(ctx context.Context, args []string) error {
	if len(args) != 0 {
		return errors.New("usage: plugin/bmp-peer-keys")
	}
	checkCtx, cancel := showRIBCheckContext(ctx)
	defer cancel()
	var peers []bmpMonitoredPeer
	if err := showRIBCheck(checkCtx, bmpPeerKeysCommand, func(answer string) error {
		var err error
		peers, err = decodeMonitoredPeers(answer)
		return err
	}); err != nil {
		return err
	}
	peerA, err := findMonitoredPeer(peers, addrPeerOne)
	if err != nil {
		return err
	}
	peerB, err := findMonitoredPeer(peers, addrPeerTwo)
	if err != nil {
		return err
	}
	postPolicyA, err := peerA.feedKey(bmpPeerKeysFeed)
	if err != nil {
		return err
	}
	if err := requirePeerRoutes(checkCtx, peerA.RIBPeer, "10.1.0.0/24", "10.1.1.0/24", "2001:db8:1::/48"); err != nil {
		return err
	}
	if err := requirePeerRoutes(checkCtx, postPolicyA, "10.1.0.0/24"); err != nil {
		return err
	}
	if err := requirePeerRoutes(checkCtx, peerB.RIBPeer, "10.2.0.0/24"); err != nil {
		return err
	}
	var tb textbuf.Buffer
	return tb.Str("OK: show rib bmp | limit peer matched rib-peer and post-policy feed keys\n").StdOut()
}

// decodeMonitoredPeers decodes the answer of bmpPeerKeysCommand. The view holds
// one field, the peer rows, and `| json` prints such an answer as the bare list
// (applyJSON in internal/component/command/pipe.go), so any other document is
// refused. A JSON null decodes into a list without an error, so it is refused
// by name.
func decodeMonitoredPeers(answer string) ([]bmpMonitoredPeer, error) {
	var peers []bmpMonitoredPeer
	if err := json.Unmarshal([]byte(answer), &peers); err != nil {
		return nil, fmt.Errorf("the answer is not a JSON list of peer rows: %w", err)
	}
	if peers == nil {
		return nil, errors.New("the answer is not a JSON list of peer rows: it is null")
	}
	return peers, nil
}

// findMonitoredPeer answers the row of the peer at address. Its key ends in
// that address, after the router's own part.
func findMonitoredPeer(peers []bmpMonitoredPeer, address string) (*bmpMonitoredPeer, error) {
	for index := range peers {
		if strings.HasSuffix(peers[index].RIBPeer, ":"+address) {
			return &peers[index], nil
		}
	}
	return nil, fmt.Errorf("`%s` lists no peer %s: %+v", bmpPeerKeysCommand, address, peers)
}

// feedKey answers the RIB key of the peer's feed.
func (p *bmpMonitoredPeer) feedKey(feed string) (string, error) {
	for _, row := range p.RIBFeeds {
		if row.Feed != feed {
			continue
		}
		if row.RIBPeer == "" {
			return "", fmt.Errorf("peer %s has the feed %s with no key", p.RIBPeer, feed)
		}
		return row.RIBPeer, nil
	}
	return "", fmt.Errorf("peer %s has no feed %s: %+v", p.RIBPeer, feed, p.RIBFeeds)
}

// requirePeerRoutes requires `| limit peer <key>` to answer exactly want, which
// the caller gives in sorted order.
func requirePeerRoutes(ctx context.Context, key string, want ...string) error {
	var tb textbuf.Buffer
	command := tb.Str("show rib bmp | limit peer ").Str(key).Str(" | json compact").String()
	return showRIBCheck(ctx, command, func(answer string) error {
		return judgePeerRoutes(answer, want)
	})
}

func judgePeerRoutes(answer string, want []string) error {
	var document struct {
		Routes []struct {
			Prefix string `json:"prefix"`
		} `json:"routes"`
		RoutesTotal *int `json:"routes-total"`
	}
	if err := decodeShowRIBAnswer(answer, &document); err != nil {
		return err
	}
	prefixes := make([]string, 0, len(document.Routes))
	for _, route := range document.Routes {
		prefixes = append(prefixes, route.Prefix)
	}
	slices.Sort(prefixes)
	if !slices.Equal(prefixes, want) {
		return fmt.Errorf("got the prefixes %q, want %q", prefixes, want)
	}
	if !holdsValue(document.RoutesTotal, len(want)) {
		return fmt.Errorf("%s is not %d", showRIBKeyRoutesTotal, len(want))
	}
	return nil
}
