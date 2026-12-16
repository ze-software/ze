// Design: docs/architecture/testing/interop.md -- the IS-IS checkers read Ze's
// IS-IS route table, the isis provider of show rib, as rows.
// Related: check_isis.go -- checkISISMaxLinkMetric reads it for an absence.
// Related: check_isis_narrow.go -- checkISISNarrowMetric waits for a prefix in it.
// Related: check_import_policy.go -- checkISISImportPolicy requires both prefixes in it.
// Related: check_import_policy_reload.go -- the reload checker requires both prefixes in it.
package bgp

import (
	"context"
	"encoding/json"
	"errors"
	"net/netip"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/le/interoplab"
)

// zeShowRIBISIS is Ze's IS-IS route table: the isis provider of show rib,
// which answers IS-IS's SPF result, the routes the Loc-RIB import chain runs
// after and never filters.
const zeShowRIBISIS = "show rib isis"

// zeIPv6Unicast is the canonical name of the IPv6 unicast family, the one
// spelling a show rib row carries.
const zeIPv6Unicast = "ipv6/unicast"

// isisRIBAnswer is the part of Ze's show rib isis answer the checkers read.
// Routes is a pointer so an answer with no routes list is told apart from an
// empty table.
type isisRIBAnswer struct {
	Routes *[]isisRIBRow `json:"routes"`
}

// isisRIBRow is one row of the answer: one next hop of one computed IS-IS
// route.
type isisRIBRow struct {
	Prefix   netip.Prefix `json:"prefix"`
	Family   string       `json:"family"`
	Protocol string       `json:"protocol"`
}

// isisRIBPrefixes reads Ze's show rib isis answer into the set of prefixes its
// rows hold. It refuses an answer it cannot read as that table rather than
// read it as one holding no route, which an absence check would pass on:
// output that is not JSON, an answer with no routes list, a row of another
// protocol, a row with no prefix, and a row whose family is not the canonical
// family of its prefix, the shorthand ipv4 and ipv6 included.
func isisRIBPrefixes(output string) (map[netip.Prefix]bool, error) {
	var answer isisRIBAnswer
	if err := json.Unmarshal([]byte(output), &answer); err != nil {
		return nil, errors.New("decode the " + zeShowRIBISIS + " answer: " + err.Error())
	}
	if answer.Routes == nil {
		return nil, errors.New("the " + zeShowRIBISIS + " answer holds no routes list: " + strings.TrimSpace(output))
	}
	prefixes := make(map[netip.Prefix]bool, len(*answer.Routes))
	for _, row := range *answer.Routes {
		if err := isisRIBRowVerdict(row); err != nil {
			return nil, err
		}
		prefixes[row.Prefix] = true
	}
	return prefixes, nil
}

// isisRIBRowVerdict refuses a row that is not an IS-IS route of its prefix's
// canonical family, and answers nil for one that is.
func isisRIBRowVerdict(row isisRIBRow) error {
	if row.Protocol != sourceISIS {
		var reason textbuf.Buffer
		reason.Str("the ").Str(zeShowRIBISIS).Str(" answer holds a row of the protocol ").Quoted(row.Protocol).
			Str(" for ").Str(row.Prefix.String()).Str(", want ").Str(sourceISIS)
		return errors.New(reason.String())
	}
	if !row.Prefix.IsValid() {
		return errors.New("the " + zeShowRIBISIS + " answer holds a row with no prefix")
	}
	want := zeIPv4Unicast
	if row.Prefix.Addr().Is6() {
		want = zeIPv6Unicast
	}
	if row.Family != want {
		var reason textbuf.Buffer
		reason.Str("the ").Str(zeShowRIBISIS).Str(" answer holds ").Str(row.Prefix.String()).
			Str(" under the family ").Quoted(row.Family).Str(", want ").Str(want)
		return errors.New(reason.String())
	}
	return nil
}

// queryISISRIB reads Ze's IS-IS route table once.
func queryISISRIB(ctx context.Context, lab interoplab.CheckerLab) (string, error) {
	command := zeCommand(zeShowRIBISIS)
	return lab.Query(ctx, "ze", command, queryEnvironment("ze", command))
}

// requireISISRIBPrefixes reads Ze's IS-IS route table once and requires a row
// for every one of prefixes in it.
func requireISISRIBPrefixes(ctx context.Context, lab interoplab.CheckerLab, prefixes ...netip.Prefix) error {
	output, err := queryISISRIB(ctx, lab)
	if err != nil {
		return err
	}
	held, err := isisRIBPrefixes(output)
	if err != nil {
		return err
	}
	for _, prefix := range prefixes {
		if !held[prefix] {
			return errors.New("Ze's IS-IS route table (" + zeShowRIBISIS + ") holds no row for " + prefix.String() + ": " + strings.TrimSpace(output))
		}
	}
	return nil
}

// waitISISRIBPrefix waits until Ze's IS-IS route table holds a row for
// prefix, and reports the last verdict and reply when it never does.
func waitISISRIBPrefix(ctx context.Context, lab interoplab.CheckerLab, prefix netip.Prefix, timeout time.Duration) error {
	var last string
	var verdict error
	_, _, err := interoplab.Wait(ctx, interoplab.WaitOptions{
		Timeout:     timeout,
		Interval:    2 * time.Second,
		Description: prefix.String() + " in Ze's IS-IS route table",
	}, func(probeCtx context.Context) (string, error) {
		output, queryErr := queryISISRIB(probeCtx, lab)
		last = output
		return output, queryErr
	}, func(output string) bool {
		held, readErr := isisRIBPrefixes(output)
		if readErr != nil {
			verdict = readErr
			return false
		}
		if !held[prefix] {
			verdict = errors.New("no row for " + prefix.String())
			return false
		}
		verdict = nil
		return true
	})
	if err != nil {
		return errors.Join(err, verdict, errors.New("last reply: "+strings.TrimSpace(last)))
	}
	return nil
}
