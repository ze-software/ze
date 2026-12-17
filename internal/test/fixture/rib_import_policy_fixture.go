// Design: docs/guide/route-policy.md -- import chains hide paths from the Loc-RIB, and show rib lists them hidden
// Related: register_rib_import_policy.go -- registers the two drivers below
// Related: ../../component/sysrib/show_rib.go -- ShowRIB, the flat rows this reads
// Related: ../../core/rib/locrib/policy.go -- admit, which hides a rejected path and names the chain

package fixture

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/textbuf"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// The show rib lines the fixtures send. Bare show rib answers every Loc-RIB
// path, one flat row per path and per equal-cost next hop, in the routes
// envelope (internal/component/sysrib/show_rib.go).
const (
	cmdShowRIB      = "show rib"
	cmdShowRIBBest  = cmdShowRIB + " | best"         // The selected rows only.
	cmdShowRIBEcmp  = cmdShowRIB + " | ecmp"         // The equal-cost selected rows only.
	cmdShowRIBExact = cmdShowRIB + " | limit exact " // Followed by the prefix: that prefix's rows only.
	cmdShowRIBNHops = cmdShowRIB + " nexthop"        // The resolver's tracked next hops, under next-hops.
)

// ribRow is one row of show rib: one Loc-RIB path, or one equal-cost next hop
// of a path. A key the system RIB writes on every row is a pointer, so an
// answer that leaves it out is refused rather than read as its zero value.
type ribRow struct {
	Prefix       string           `json:"prefix"`
	Family       family.Family    `json:"family"`
	Protocol     string           `json:"protocol"`
	Selected     *bool            `json:"selected"`
	NextHop      *string          `json:"next-hop"`
	Interface    *string          `json:"interface"`
	Distance     *uint8           `json:"distance"`
	Metric       *uint64          `json:"metric"`
	Hidden       *bool            `json:"hidden"`
	HiddenReason *string          `json:"hidden-reason"`
	ECMPPaths    *int             `json:"ecmp-paths"`
	Attributes   ribRowAttributes `json:"attributes"`
}

// ribRowAttributes holds the system RIB's own fields of a row. Priority and
// ForwardingAction are the selected state's, on the row of the winner the
// system RIB installed and on each of its own equal-cost next hops.
type ribRowAttributes struct {
	Instance         *uint32 `json:"instance"`
	Tag              *uint32 `json:"tag"`
	HiddenBy         string  `json:"hidden-by"`
	ForwardingAction string  `json:"forwarding-action"`
	Priority         *int    `json:"priority"`
}

// ribPipeStep is one stage of the pipe metadata the engine adds to an answer
// a command-owned stage shaped (injectPipeMeta, internal/component/command/pipe.go).
type ribPipeStep struct {
	Op  string `json:"op"`
	Arg string `json:"arg"`
}

// ribAnswer is show rib's routes envelope.
type ribAnswer struct {
	Routes      []ribRow      `json:"routes"`
	RoutesTotal *int          `json:"routes-total"`
	Pipe        []ribPipeStep `json:"pipe"`
}

// decodeShowRIB decodes the answer of one of the show rib lines above and
// checks that the line shaped it: the bare line carries no pipe metadata,
// `| best` and `| ecmp` keep only selected rows, and `| limit exact` names its
// prefix and keeps only that prefix's rows. A missing or null routes list
// cannot prove that a path was withdrawn, so it is refused.
func decodeShowRIB(command string, raw json.RawMessage) ([]ribRow, error) {
	var answer ribAnswer
	if err := decode02(raw, &answer); err != nil {
		return nil, err
	}
	if answer.Routes == nil {
		return nil, errors.New("missing routes list")
	}
	if answer.RoutesTotal == nil {
		return nil, errors.New("missing routes-total")
	}
	if *answer.RoutesTotal != len(answer.Routes) {
		return nil, fmt.Errorf("routes-total %d does not count the %d rows", *answer.RoutesTotal, len(answer.Routes))
	}
	for i := range answer.Routes {
		if err := answer.Routes[i].complete(); err != nil {
			return nil, err
		}
	}
	if err := checkShowRIBLine(command, &answer); err != nil {
		return nil, err
	}
	return answer.Routes, nil
}

// checkShowRIBLine checks that the line command shaped answer.
func checkShowRIBLine(command string, answer *ribAnswer) error {
	switch command {
	case cmdShowRIB:
		if len(answer.Pipe) != 0 {
			return fmt.Errorf("bare show rib answered pipe metadata %v", answer.Pipe)
		}
		return nil
	case cmdShowRIBBest, cmdShowRIBEcmp:
		for i := range answer.Routes {
			if !*answer.Routes[i].Selected {
				return fmt.Errorf("%s kept the unselected row of %s from %s", command, answer.Routes[i].Prefix, answer.Routes[i].Protocol)
			}
		}
		return nil
	}
	prefix, ok := strings.CutPrefix(command, cmdShowRIBExact)
	if !ok {
		return fmt.Errorf("unexpected show rib line %q", command)
	}
	if len(answer.Pipe) != 1 {
		return fmt.Errorf("expected one show rib filter, got %d", len(answer.Pipe))
	}
	if answer.Pipe[0].Op != pipeLimit {
		return fmt.Errorf("expected limit, got %q", answer.Pipe[0].Op)
	}
	if answer.Pipe[0].Arg != "exact "+prefix {
		return fmt.Errorf("expected exact %s, got %q", prefix, answer.Pipe[0].Arg)
	}
	for i := range answer.Routes {
		if answer.Routes[i].Prefix != prefix {
			return fmt.Errorf("%s kept a row of %s", command, answer.Routes[i].Prefix)
		}
	}
	return nil
}

// complete refuses a row that leaves out a key the system RIB writes on every
// row it answers.
func (r *ribRow) complete() error {
	if r.Prefix == "" {
		return errors.New("a show rib row has no prefix")
	}
	if r.Protocol == "" {
		return errors.New("a show rib row of " + r.Prefix + " has no protocol")
	}
	if r.Selected == nil {
		return errors.New("a show rib row of " + r.Prefix + " omitted selected")
	}
	if r.Hidden == nil {
		return errors.New("a show rib row of " + r.Prefix + " omitted hidden")
	}
	if r.Metric == nil {
		return errors.New("a show rib row of " + r.Prefix + " omitted metric")
	}
	if r.Distance == nil {
		return errors.New("a show rib row of " + r.Prefix + " has no distance, which every Loc-RIB path is ranked at")
	}
	return nil
}

// ribWinnerRows answers the rows of prefix that the system RIB's selected
// state holds: the selected rows of the prefix, when one of them carries the
// priority the winner was installed at (show_rib.go, winnerRowOf). A prefix
// the Loc-RIB selected but the system RIB has not consumed yet carries no
// priority, so it answers none.
func ribWinnerRows(rows []ribRow, prefix string) []ribRow {
	var group []ribRow
	installed := false
	for i := range rows {
		if rows[i].Prefix != prefix {
			continue
		}
		if !*rows[i].Selected {
			continue
		}
		if rows[i].Attributes.Priority != nil {
			installed = true
		}
		group = append(group, rows[i])
	}
	if !installed {
		return nil
	}
	return group
}

// ribWinnerProtocol answers the protocol of the winner the system RIB holds
// for prefix among the selected rows, or "" when it holds none.
func ribWinnerProtocol(rows []ribRow, prefix string) string {
	winners := ribWinnerRows(rows, prefix)
	for i := range winners {
		if winners[i].Attributes.Priority != nil {
			return winners[i].Protocol
		}
	}
	return ""
}

// readRIBBest reads `show rib | best` once and answers its rows, or the
// reason the answer could not be read, with the raw answer for a failure
// message either way.
func readRIBBest(ctx context.Context, plugin *sdk.Plugin) (rows []ribRow, raw string, err error) {
	data, err := requireDone02(ctx, plugin, cmdShowRIBBest)
	if err != nil {
		return nil, "", err
	}
	raw = text02(data)
	rows, err = decodeShowRIB(cmdShowRIBBest, data)
	if err != nil {
		return nil, raw, fmt.Errorf("%s: %w", cmdShowRIBBest, err)
	}
	return rows, raw, nil
}

// ribHolds answers whether the system RIB's selected state holds prefix. A
// read that fails is an error, never an absence.
func ribHolds(ctx context.Context, plugin *sdk.Plugin, prefix string) (bool, error) {
	rows, _, err := readRIBBest(ctx, plugin)
	if err != nil {
		return false, err
	}
	return len(ribWinnerRows(rows, prefix)) != 0, nil
}

// candidateRow is one prefix of show rib, its rows gathered into the paths
// they belong to.
type candidateRow struct {
	Prefix string
	Family family.Family
	Paths  []candidateItem
}

// candidateItem is one Loc-RIB path of a candidateRow: the rows one protocol
// instance offered for the prefix, one per next hop. Selected holds when any
// of its rows is selected, which is the path the Loc-RIB selected or a member
// of the forwarding group the system RIB joins to it.
type candidateItem struct {
	Source    string
	Instance  uint32
	Distance  uint8
	Metric    uint64
	Tag       *uint32
	NextHop   string // the next hop of the path's first row, its own; "" for none
	Interface string // the interface of the path's first row; "" for none
	Selected  bool
	Hidden    bool
	HiddenBy  string
	// Chain is the attachment whose chain hid the path (hidden-reason), or ""
	// where no attachment is registered for the chain and hidden-reason names
	// only its role, as hidden-by does.
	Chain string
}

// ribCandidatesOf decodes the answer of a show rib line and gathers its rows
// into one candidateRow per prefix and one candidateItem per protocol
// instance.
func ribCandidatesOf(command string, raw json.RawMessage) ([]candidateRow, error) {
	rows, err := decodeShowRIB(command, raw)
	if err != nil {
		return nil, err
	}
	return ribCandidates(rows)
}

// ribCandidates gathers rows, whose prefixes are contiguous, into prefixes and
// paths. A row with no instance cannot be placed in a path, so it is refused:
// the system RIB omits the instance only on a forwarding-group member the
// candidate scan did not list.
func ribCandidates(rows []ribRow) ([]candidateRow, error) {
	var prefixes []candidateRow
	seen := make(map[string]bool)
	for i := range rows {
		row := &rows[i]
		if row.Attributes.Instance == nil {
			return nil, errors.New("the " + row.Protocol + " row of " + row.Prefix + " carries no instance, so its path cannot be told")
		}
		last := len(prefixes) - 1
		if last < 0 || prefixes[last].Prefix != row.Prefix {
			if seen[row.Prefix] {
				return nil, errors.New("the rows of " + row.Prefix + " are not contiguous")
			}
			seen[row.Prefix] = true
			prefixes = append(prefixes, candidateRow{Prefix: row.Prefix, Family: row.Family})
			last++
		}
		prefix := &prefixes[last]
		if j := candidateIndex(prefix.Paths, row.Protocol, *row.Attributes.Instance); j >= 0 {
			if *row.Selected {
				prefix.Paths[j].Selected = true
			}
			continue
		}
		prefix.Paths = append(prefix.Paths, candidateItemOf(row))
	}
	return prefixes, nil
}

// candidateIndex answers the index of the path of source and instance, or -1.
func candidateIndex(paths []candidateItem, source string, instance uint32) int {
	for j := range paths {
		if paths[j].Source != source {
			continue
		}
		if paths[j].Instance == instance {
			return j
		}
	}
	return -1
}

// candidateItemOf is the path of a row the caller checked complete and with
// an instance.
func candidateItemOf(row *ribRow) candidateItem {
	path := candidateItem{
		Source:   row.Protocol,
		Instance: *row.Attributes.Instance,
		Distance: *row.Distance,
		Metric:   *row.Metric,
		Tag:      row.Attributes.Tag,
		Selected: *row.Selected,
		Hidden:   *row.Hidden,
		HiddenBy: row.Attributes.HiddenBy,
	}
	if row.NextHop != nil {
		path.NextHop = *row.NextHop
	}
	if row.Interface != nil {
		path.Interface = *row.Interface
	}
	if row.HiddenReason != nil {
		if *row.HiddenReason != row.Attributes.HiddenBy {
			path.Chain = *row.HiddenReason
		}
	}
	return path
}

// The prefixes both scenarios use. Each judged prefix is offered by BGP (through
// `request bgp rib inject`) and by a static blackhole route, so a hidden path is
// read beside the path that won or beside its sibling hidden one.
const (
	importJudgedPrefix  = "192.0.2.0/24"
	importControlPrefix = "198.51.100.0/24"
	importBGPPrefix     = "203.0.113.0/24"
	importPollAttempts  = 100
	importPollDelay     = 100 * time.Millisecond
	importSourceBGP     = "bgp"
	importChainCentral  = "rib import"
	importChainStatic   = "static import"
	importHiddenCentral = "central"
	importHiddenSource  = "source"
)

// ribImportCentralBogons proves the central `rib filter import` chain hides a
// prefix from every source. BGP and static both offer 192.0.2.0/24 and the chain
// rejects it, so `show rib | best` does not list it and `show rib | limit exact`
// lists both paths hidden by the central chain. The control prefixes, one per
// source, are selected: the gate judged them and let them through.
func ribImportCentralBogons(ctx context.Context, plugin *sdk.Plugin) error {
	if err := injectImportRoutes(ctx, plugin, importJudgedPrefix, importBGPPrefix); err != nil {
		return err
	}
	if err := waitRIBWinner(ctx, plugin, importBGPPrefix, importSourceBGP); err != nil {
		return err
	}
	if err := waitRIBWinner(ctx, plugin, importControlPrefix, protocolStatic); err != nil {
		return err
	}
	if winner, raw := ribWinner02(ctx, plugin, importJudgedPrefix); winner != "" {
		return errors.New(cmdShowRIBBest + " lists " + importJudgedPrefix + " from " + winner + ", but the rib import chain rejects it: " + raw)
	}
	row, err := waitCandidates(ctx, plugin, importJudgedPrefix, func(row candidateRow) bool {
		return len(row.Paths) == 2
	})
	if err != nil {
		return err
	}
	for _, source := range []string{importSourceBGP, protocolStatic} {
		p, ok := candidatePathOf(row, source)
		if !ok {
			return errors.New(cmdShowRIBExact + importJudgedPrefix + " has no " + source + " path")
		}
		if err := requireHidden(p, importHiddenCentral, importChainCentral); err != nil {
			return err
		}
	}
	if err := requireSelectedCandidate(ctx, plugin, importControlPrefix, protocolStatic); err != nil {
		return err
	}
	var ok textbuf.Buffer
	ok.Str("OK: ").Str(importJudgedPrefix).Str(" is absent from show rib | best, and show rib lists its bgp and static paths hidden by the rib import chain\n")
	return ok.StdErr()
}

// staticImportFilterDistance proves the static `filter import` chain hides a
// static path and lets the next source win. Both prefixes are offered by BGP and
// by static. The chain rejects only 192.0.2.0/24, so BGP holds it and the static
// path is hidden by the source chain; 198.51.100.0/24 meets no reject, so static
// wins it on distance. The two prefixes differ only in the reject, so what the
// test proves is that the reject decides.
func staticImportFilterDistance(ctx context.Context, plugin *sdk.Plugin) error {
	if err := injectImportRoutes(ctx, plugin, importJudgedPrefix, importControlPrefix); err != nil {
		return err
	}
	if err := waitRIBWinner(ctx, plugin, importJudgedPrefix, importSourceBGP); err != nil {
		return err
	}
	if err := waitRIBWinner(ctx, plugin, importControlPrefix, protocolStatic); err != nil {
		return err
	}
	row, err := waitCandidates(ctx, plugin, importJudgedPrefix, func(row candidateRow) bool {
		return len(row.Paths) == 2
	})
	if err != nil {
		return err
	}
	hidden, ok := candidatePathOf(row, protocolStatic)
	if !ok {
		return errors.New(cmdShowRIBExact + importJudgedPrefix + " has no static path")
	}
	if err := requireHidden(hidden, importHiddenSource, importChainStatic); err != nil {
		return err
	}
	winner, ok := candidatePathOf(row, importSourceBGP)
	if !ok {
		return errors.New(cmdShowRIBExact + importJudgedPrefix + " has no bgp path")
	}
	if !winner.Selected {
		return errors.New(cmdShowRIBExact + importJudgedPrefix + ": the bgp path is not selected while the static one is hidden")
	}
	if err := requireSelectedCandidate(ctx, plugin, importControlPrefix, protocolStatic); err != nil {
		return err
	}
	var done textbuf.Buffer
	done.Str("OK: the static import chain hides static ").Str(importJudgedPrefix).Str(" so bgp holds it, and static wins ")
	done.Str(importControlPrefix).Str(" on distance\n")
	return done.StdErr()
}

// injectImportRoutes waits for the BGP RIB and injects one BGP route per prefix.
func injectImportRoutes(ctx context.Context, plugin *sdk.Plugin, prefixes ...string) error {
	if err := apiRIBReady02(ctx, plugin); err != nil {
		return err
	}
	for _, prefix := range prefixes {
		var inject textbuf.Buffer
		inject.Str("request bgp rib inject 10.0.0.99 ipv4/unicast ").Str(prefix)
		inject.Str(" origin igp aspath 64500 nexthop 198.51.100.1")
		if _, err := requireDone02(ctx, plugin, inject.String()); err != nil {
			return err
		}
	}
	return nil
}

// waitRIBWinner polls `show rib | best` until protocol holds prefix in the
// system RIB's selected state.
func waitRIBWinner(ctx context.Context, plugin *sdk.Plugin, prefix, protocol string) error {
	var winner, seen string
	if Poll(ctx, importPollAttempts, importPollDelay, func() bool {
		winner, seen = ribWinner02(ctx, plugin, prefix)
		return winner == protocol
	}) {
		return nil
	}
	var tb textbuf.Buffer
	tb.Str(prefix).Str(": system RIB winner is ").Str(winner).Str(", want ").Str(protocol)
	tb.Str("; ").Str(cmdShowRIBBest).Str(": ").Str(seen)
	return errors.New(tb.String())
}

// waitCandidates polls `show rib | limit exact` until ready holds for the
// prefix's paths.
func waitCandidates(ctx context.Context, plugin *sdk.Plugin, prefix string, ready func(candidateRow) bool) (candidateRow, error) {
	command := cmdShowRIBExact + prefix
	var row candidateRow
	var seen string
	if Poll(ctx, importPollAttempts, importPollDelay, func() bool {
		data, err := requireDone02(ctx, plugin, command)
		if err != nil {
			seen = err.Error()
			return false
		}
		seen = text02(data)
		rows, err := ribCandidatesOf(command, data)
		if err != nil {
			seen = err.Error()
			return false
		}
		if len(rows) != 1 {
			return false
		}
		if rows[0].Prefix != prefix {
			return false
		}
		row = rows[0]
		return ready(row)
	}) {
		return row, nil
	}
	return candidateRow{}, errors.New(command + ": the answer never held the expected paths: " + seen)
}

// requireSelectedCandidate reads the full bare `show rib` listing and requires
// prefix to carry a selected, unhidden path from source.
func requireSelectedCandidate(ctx context.Context, plugin *sdk.Plugin, prefix, source string) error {
	data, err := requireDone02(ctx, plugin, cmdShowRIB)
	if err != nil {
		return err
	}
	rows, err := ribCandidatesOf(cmdShowRIB, data)
	if err != nil {
		return errors.New(cmdShowRIB + ": " + err.Error() + ": " + text02(data))
	}
	for _, row := range rows {
		if row.Prefix != prefix {
			continue
		}
		p, ok := candidatePathOf(row, source)
		if !ok {
			return errors.New(cmdShowRIB + ": " + prefix + " has no " + source + " path: " + text02(data))
		}
		if p.Hidden {
			return errors.New(cmdShowRIB + ": the " + source + " path of " + prefix + " is hidden, but no chain rejects it")
		}
		if !p.Selected {
			return errors.New(cmdShowRIB + ": the " + source + " path of " + prefix + " is not selected")
		}
		return nil
	}
	return errors.New(cmdShowRIB + " does not list " + prefix + ": " + text02(data))
}

// candidatePathOf returns the path source offered in row.
func candidatePathOf(row candidateRow, source string) (candidateItem, bool) {
	for _, p := range row.Paths {
		if p.Source == source {
			return p, true
		}
	}
	return candidateItem{}, false
}

// requireHidden checks a path is hidden, unselected, and names the chain.
func requireHidden(p candidateItem, hiddenBy, chain string) error {
	if !p.Hidden {
		return errors.New("the " + p.Source + " path is not hidden")
	}
	if p.Selected {
		return errors.New("the " + p.Source + " path is hidden and selected")
	}
	if p.HiddenBy != hiddenBy {
		return errors.New("the " + p.Source + " path is hidden by " + p.HiddenBy + ", want " + hiddenBy)
	}
	if p.Chain != chain {
		return errors.New("the " + p.Source + " path names chain " + p.Chain + ", want " + chain)
	}
	return nil
}
