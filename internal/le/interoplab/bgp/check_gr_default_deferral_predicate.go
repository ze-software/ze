// Design: docs/architecture/testing/interop.md -- what a restarted Ze sends two neighbors when no update-delay is written.
// Related: check_gr_default_deferral.go -- the checker that collects the observations judged here.
// Related: check_gr_restart_state_predicate.go -- the sessions of a capture, on one clock.
// RFC: standards/rfc/short/rfc4724.md -- Section 4.1, the deferred route selection.
package bgp

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strings"
	"time"
)

// grDeferralNeighbor is one neighbor of Ze in the scenario, and the routes it has to be
// left with from Ze: the AS_PATH of each prefix.
type grDeferralNeighbor struct {
	name string
	host uint8
	as   string
	want map[netip.Prefix]string
}

// FRR and BIRD both announce 10.91.1.0/24 and 10.91.2.0/24. FRR prepends its AS to the
// first and BIRD to the second, so Ze has to choose BIRD for the first and FRR for the
// second. Each also announces one prefix alone: FRR 10.91.3.0/24, BIRD 10.91.4.0/24.
var (
	grDeferralFRR = grDeferralNeighbor{name: "FRR", host: frrHostNumber, as: "65002", want: map[netip.Prefix]string{
		netip.MustParsePrefix("10.91.1.0/24"): "65001 65003",
		netip.MustParsePrefix("10.91.4.0/24"): "65001 65003",
	}}
	grDeferralBIRD = grDeferralNeighbor{name: "BIRD", host: grRetentionBIRDHost, as: "65003", want: map[netip.Prefix]string{
		netip.MustParsePrefix("10.91.2.0/24"): grNotificationPath,
		netip.MustParsePrefix("10.91.3.0/24"): grNotificationPath,
	}}
)

// requireGRDeferralFirst requires that the neighbor sent its End-of-RIB, and that Ze sent
// it no UPDATE yet, so no End-of-RIB either.
func requireGRDeferralFirst(neighbor *grDeferralNeighbor, session *grStateSession) error {
	if _, _, err := session.neighborEOR(); err != nil {
		return fmt.Errorf("%s: %w", neighbor.name, err)
	}
	if at, sent := session.firstGRStateUpdate(); sent {
		return fmt.Errorf("ze sent %s an UPDATE at %s, while it still had to wait for another neighbor", neighbor.name, at)
	}
	return nil
}

// requireGRDeferral judges the sessions of both neighbors after the restart. Ze sent
// neither of them an UPDATE before both had sent their End-of-RIB. It then sent each one
// its final choice alone, and an End-of-RIB.
//
// RFC 4724 Section 4.1: "However, it MUST defer route selection for an address family until it either (a) receives the End-of-RIB marker from all its peers"
func requireGRDeferral(neighbors []*grDeferralNeighbor, sessions []grStateSession) error {
	if len(sessions) != len(neighbors) {
		return fmt.Errorf("%d sessions, want %d", len(sessions), len(neighbors))
	}
	var released time.Time
	var last string
	for index := range sessions {
		ended, _, err := sessions[index].neighborEOR()
		if err != nil {
			return fmt.Errorf("%s: %w", neighbors[index].name, err)
		}
		if ended.After(released) {
			released, last = ended, neighbors[index].name
		}
	}
	for index, neighbor := range neighbors {
		at, sent := sessions[index].firstGRStateUpdate()
		if !sent {
			return fmt.Errorf("ze sent %s no UPDATE", neighbor.name)
		}
		if at.Before(released) {
			return fmt.Errorf("ze sent %s an UPDATE %s before the End-of-RIB of %s", neighbor.name, released.Sub(at), last)
		}
		if err := requireGRDeferralChoice(neighbor, &sessions[index]); err != nil {
			return err
		}
	}
	return nil
}

// requireGRDeferralChoice requires that Ze announced to neighbor the routes that it has
// to be left with, no route that lost, and an End-of-RIB behind them.
func requireGRDeferralChoice(neighbor *grDeferralNeighbor, session *grStateSession) error {
	announced := make(map[netip.Prefix]string)
	marked := false
	for _, message := range session.ze {
		if message.kind != bgpUpdate {
			continue
		}
		if grMarkerIsEOR(message.body) {
			if len(announced) != len(neighbor.want) {
				return fmt.Errorf("ze sent %s its End-of-RIB after %d routes, want %d", neighbor.name, len(announced), len(neighbor.want))
			}
			marked = true
			continue
		}
		update, err := parsedEmptyMPUpdate(message.body)
		if err != nil {
			return err
		}
		if len(update.withdrawn) != 0 {
			return fmt.Errorf("ze withdrew a route from %s: %x", neighbor.name, update.withdrawn)
		}
		prefixes, err := grMarkerSection(update.nlri)
		if err != nil {
			return err
		}
		if len(prefixes) == 0 {
			return fmt.Errorf("ze sent %s an UPDATE with no IPv4 prefix that is no End-of-RIB: %x", neighbor.name, message.body)
		}
		path, err := grMarkerASPath(update.attributes)
		if err != nil {
			return err
		}
		if slices.Contains(strings.Fields(path), neighbor.as) {
			// A route of the neighbor itself, which it refuses as a loop (RFC 4271
			// Section 9.1.2). It is the choice of Ze, and no route of another one.
			continue
		}
		for _, prefix := range prefixes {
			if want := neighbor.want[prefix]; path != want {
				return fmt.Errorf("ze announced %s to %s with AS_PATH %q, want %q", prefix, neighbor.name, path, want)
			}
			announced[prefix] = path
		}
	}
	if !marked {
		return fmt.Errorf("ze sent %s no End-of-RIB after %d routes", neighbor.name, len(announced))
	}
	return nil
}

// requireGRDeferralTable requires that a neighbor holds from Ze the routes of its want,
// with their AS_PATH, and no other one.
func requireGRDeferralTable(neighbor *grDeferralNeighbor, held map[netip.Prefix]string) error {
	for prefix, want := range neighbor.want {
		if path, found := held[prefix]; !found {
			return fmt.Errorf("%s does not hold %s from ze", neighbor.name, prefix)
		} else if path != want {
			return fmt.Errorf("%s holds %s from ze with AS_PATH %q, want %q", neighbor.name, prefix, path, want)
		}
	}
	for prefix := range held {
		if _, wanted := neighbor.want[prefix]; !wanted {
			return fmt.Errorf("%s holds %s from ze, which is not the choice of ze", neighbor.name, prefix)
		}
	}
	return nil
}

// grDeferralFRRTable answers the AS_PATH of each route that FRR holds from ze, out of
// `show bgp ipv4 unicast json`. FRR lists its own path of the same prefix beside it.
func grDeferralFRRTable(output, ze string) (map[netip.Prefix]string, error) {
	var table struct {
		Routes map[string][]struct {
			PeerID string `json:"peerId"`
			Path   string `json:"path"`
		} `json:"routes"`
	}
	if err := json.Unmarshal([]byte(output), &table); err != nil {
		return nil, fmt.Errorf("decode the table of FRR: %w", err)
	}
	if table.Routes == nil {
		return nil, errors.New("FRR printed no route table")
	}
	held := make(map[netip.Prefix]string)
	for text, paths := range table.Routes {
		prefix, err := netip.ParsePrefix(text)
		if err != nil {
			return nil, fmt.Errorf("the table of FRR: %w", err)
		}
		for _, path := range paths {
			if path.PeerID == ze {
				held[prefix] = path.Path
			}
		}
	}
	return held, nil
}

// grDeferralBIRDTable answers the AS_PATH of each route that BIRD holds from its protocol
// for ze, out of `show route all`. BIRD prints the prefix in front of the first path of a
// network alone, the protocol of each path behind an opening bracket, and the attributes
// of the path on the lines after it.
func grDeferralBIRDTable(output, _ string) (map[netip.Prefix]string, error) {
	held := make(map[netip.Prefix]string)
	var prefix netip.Prefix
	fromZe := false
	for line := range strings.SplitSeq(output, "\n") {
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		if parsed, err := netip.ParsePrefix(fields[0]); err == nil {
			prefix = parsed
		}
		if slices.ContainsFunc(fields, func(field string) bool { return strings.HasPrefix(field, "[") }) {
			fromZe = slices.Contains(fields, "["+birdZeProtocol)
			continue
		}
		if !fromZe {
			continue
		}
		if fields[0] != birdASPathAttribute {
			continue
		}
		if !prefix.IsValid() {
			return nil, fmt.Errorf("BIRD printed a path before any prefix: %s", line)
		}
		held[prefix] = strings.Join(fields[1:], " ")
	}
	return held, nil
}
