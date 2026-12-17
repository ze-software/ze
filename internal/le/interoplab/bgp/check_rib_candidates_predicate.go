// Design: docs/architecture/testing/interop.md -- the IGP import-policy scenarios.
// Related: check_import_policy.go -- the checker bodies that query the lab and call these.
// Related: internal/component/sysrib/show_rib.go -- candidateRow and hiddenReasonOf, which produce the rows these decode.
package bgp

import (
	"encoding/json"
	"errors"
	"net/netip"
	"strconv"

	"github.com/ze-software/ze/internal/core/textbuf"
)

// zeShowRIBBest is Ze's selected Loc-RIB routes: bare show rib narrowed to the
// rows of each prefix's selected forwarding group. A path an import chain hid
// is a row of bare show rib, never of this view, so an absence check of a
// hidden prefix reads it.
const zeShowRIBBest = "show rib | best"

// ribCandidatesCommand is Ze's query for every Loc-RIB candidate path of one
// prefix: bare show rib, one flat row per path and per equal-cost next hop,
// narrowed to the exact prefix.
func ribCandidatesCommand(prefix netip.Prefix) []string {
	return zeCommand("show rib | limit exact " + prefix.String())
}

// ribCandidateRow is one row of Ze's `show rib | limit exact <p>` answer: the
// fields the import-policy checkers judge, under the keys the shared show rib
// row (internal/core/rib/ribrows) writes. Distance and HiddenReason are JSON
// null where the path holds no value, so each decodes to a pointer.
type ribCandidateRow struct {
	Prefix       netip.Prefix `json:"prefix"`
	Protocol     string       `json:"protocol"`
	NextHop      *string      `json:"next-hop"`
	Interface    *string      `json:"interface"`
	Distance     *int         `json:"distance"`
	Selected     bool         `json:"selected"`
	Hidden       bool         `json:"hidden"`
	HiddenReason *string      `json:"hidden-reason"`
	Attributes   struct {
		Instance *uint32 `json:"instance"`
		HiddenBy string  `json:"hidden-by"`
	} `json:"attributes"`
}

// ribCandidateWant is what one path of a prefix must be. A path matches only
// when every judged field is equal, so a field of one path can never satisfy
// the expectation of another (the failure the substring checks had).
type ribCandidateWant struct {
	source   string
	selected bool
	hidden   bool
	hiddenBy string
	chain    string
	// distanceJudged says whether distance is compared: the IS-IS paths are
	// judged on their verdict alone, the OSPF ones on the distance the modify
	// set, so a zero distance is never read as "not judged".
	distanceJudged bool
	distance       uint8
}

// hiddenReason is the hidden-reason a row of the wanted path carries: the
// chain's attachment where one hid it, else the chain role that hid it, and
// null (nil) on a path that is not hidden (hiddenReasonOf, show_rib.go).
func (want *ribCandidateWant) hiddenReason() *string {
	if want.chain != "" {
		return &want.chain
	}
	if want.hidden {
		return &want.hiddenBy
	}
	return nil
}

// ribCandidatePath is one path of the prefix: the rows that share its protocol
// and instance, one per next hop of the path.
type ribCandidatePath struct {
	rows []*ribCandidateRow
}

// ribCandidatesVerdict decides whether output, Ze's JSON answer to
// `show rib | limit exact <prefix>`, holds rows for prefix whose paths are
// exactly wants, one path for each want, in any order, every row of a path
// matching its want.
func ribCandidatesVerdict(output string, prefix netip.Prefix, wants []ribCandidateWant) error {
	var answer struct {
		Routes []ribCandidateRow `json:"routes"`
	}
	if err := json.Unmarshal([]byte(output), &answer); err != nil {
		var reason textbuf.Buffer
		reason.Str("decode Ze's show rib answer for ").Str(prefix.String()).Str(": ").Str(err.Error())
		return errors.New(reason.String())
	}
	if answer.Routes == nil {
		return errors.New("Ze's show rib answer for " + prefix.String() + " holds no routes list")
	}
	paths, err := ribCandidatePathsOf(answer.Routes, prefix)
	if err != nil {
		return err
	}
	if len(paths) == 0 {
		return errors.New("show rib holds no row for " + prefix.String())
	}
	if len(paths) != len(wants) {
		var reason textbuf.Buffer
		reason.Str("Ze holds ").Str(strconv.Itoa(len(paths))).Str(" paths for ").Str(prefix.String()).
			Str(", want ").Str(strconv.Itoa(len(wants))).Str(": ").Str(describeCandidatePaths(paths))
		return errors.New(reason.String())
	}
	used := make([]bool, len(paths))
	for w := range wants {
		matched := false
		for p := range paths {
			if used[p] {
				continue
			}
			if !candidatePathMatches(&paths[p], &wants[w]) {
				continue
			}
			used[p] = true
			matched = true
			break
		}
		if !matched {
			var reason textbuf.Buffer
			reason.Str("no path of ").Str(prefix.String()).Str(" is ").Str(describeCandidateWant(&wants[w])).
				Str("; Ze holds ").Str(describeCandidatePaths(paths))
			return errors.New(reason.String())
		}
	}
	return nil
}

// ribCandidatePathsOf groups the rows of prefix into paths: a Loc-RIB path is
// keyed by its protocol and instance, and show rib writes one row per next
// hop of it, so a next hop a path lists twice is refused. A row without an
// instance is a forwarding-group member the scan did not list, which no wanted
// path describes, so it is refused.
func ribCandidatePathsOf(rows []ribCandidateRow, prefix netip.Prefix) ([]ribCandidatePath, error) {
	var paths []ribCandidatePath
	for i := range rows {
		row := &rows[i]
		if row.Prefix != prefix {
			continue
		}
		if row.Attributes.Instance == nil {
			return nil, errors.New("show rib lists a " + row.Protocol + " row of " + prefix.String() + " with no instance")
		}
		index := -1
		for p := range paths {
			first := paths[p].rows[0]
			if first.Protocol != row.Protocol {
				continue
			}
			if *first.Attributes.Instance != *row.Attributes.Instance {
				continue
			}
			index = p
			break
		}
		if index < 0 {
			paths = append(paths, ribCandidatePath{})
			index = len(paths) - 1
		}
		for _, other := range paths[index].rows {
			if !sameOptionalText(other.NextHop, row.NextHop) {
				continue
			}
			if !sameOptionalText(other.Interface, row.Interface) {
				continue
			}
			return nil, errors.New("show rib lists the " + row.Protocol + " path of " + prefix.String() +
				" over next hop " + describeOptionalText(row.NextHop) + " twice")
		}
		paths[index].rows = append(paths[index].rows, row)
	}
	return paths, nil
}

// candidatePathMatches compares every field want judges, on every row of the
// path.
func candidatePathMatches(path *ribCandidatePath, want *ribCandidateWant) bool {
	for _, row := range path.rows {
		if !candidateRowMatches(row, want) {
			return false
		}
	}
	return true
}

// candidateRowMatches compares every field want judges on one row.
func candidateRowMatches(row *ribCandidateRow, want *ribCandidateWant) bool {
	if row.Protocol != want.source {
		return false
	}
	if row.Selected != want.selected {
		return false
	}
	if row.Hidden != want.hidden {
		return false
	}
	if row.Attributes.HiddenBy != want.hiddenBy {
		return false
	}
	if !sameOptionalText(row.HiddenReason, want.hiddenReason()) {
		return false
	}
	if want.distanceJudged {
		if row.Distance == nil {
			return false
		}
		return *row.Distance == int(want.distance)
	}
	return true
}

// sameOptionalText compares two texts that may be null.
func sameOptionalText(got, want *string) bool {
	if got == nil {
		return want == nil
	}
	if want == nil {
		return false
	}
	return *got == *want
}

func describeCandidateWant(want *ribCandidateWant) string {
	var text textbuf.Buffer
	text.Str("protocol=").Str(want.source).Str(" selected=").Str(strconv.FormatBool(want.selected)).
		Str(" hidden=").Str(strconv.FormatBool(want.hidden)).Str(" hidden-by=").Str(want.hiddenBy).
		Str(" hidden-reason=").Str(describeOptionalText(want.hiddenReason()))
	if want.distanceJudged {
		text.Str(" distance=").Str(strconv.Itoa(int(want.distance)))
	}
	return text.String()
}

func describeCandidatePaths(paths []ribCandidatePath) string {
	var text textbuf.Buffer
	for p := range paths {
		for r, row := range paths[p].rows {
			if p > 0 || r > 0 {
				text.Str("; ")
			}
			text.Str("protocol=").Str(row.Protocol).Str(" distance=")
			if row.Distance == nil {
				text.Str("null")
			} else {
				text.Str(strconv.Itoa(*row.Distance))
			}
			text.Str(" selected=").Str(strconv.FormatBool(row.Selected)).
				Str(" hidden=").Str(strconv.FormatBool(row.Hidden)).
				Str(" hidden-by=").Str(row.Attributes.HiddenBy).
				Str(" hidden-reason=").Str(describeOptionalText(row.HiddenReason))
		}
	}
	return text.String()
}

// describeOptionalText writes a text that may be null.
func describeOptionalText(text *string) string {
	if text == nil {
		return "null"
	}
	return *text
}

// frrRouteEntry is one route of FRR's `show ip route <prefix> json`: the
// protocol that installed it and its next hops.
type frrRouteEntry struct {
	Protocol string `json:"protocol"`
	Selected bool   `json:"selected"`
	NextHops []struct {
		IP string `json:"ip"`
	} `json:"nexthops"`
}

// frrISISRouteVerdict decides whether output, FRR's `show ip route <prefix>
// json`, holds a selected IS-IS route for prefix through nextHop. The next hop
// is what proves the route came through Ze: FRR-B has no other IS-IS neighbor.
func frrISISRouteVerdict(output string, prefix netip.Prefix, nextHop netip.Addr) error {
	var routes map[string][]frrRouteEntry
	if err := json.Unmarshal([]byte(output), &routes); err != nil {
		return errors.New("decode FRR's show ip route answer for " + prefix.String() + ": " + err.Error())
	}
	entries, ok := routes[prefix.String()]
	if !ok {
		return errors.New("FRR holds no route for " + prefix.String())
	}
	for i := range entries {
		if entries[i].Protocol != "isis" {
			continue
		}
		if !entries[i].Selected {
			continue
		}
		for _, hop := range entries[i].NextHops {
			if hop.IP == nextHop.String() {
				return nil
			}
		}
	}
	return errors.New("FRR holds no selected IS-IS route for " + prefix.String() + " through " + nextHop.String() + ": " + output)
}
