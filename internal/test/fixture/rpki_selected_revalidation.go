// Design: docs/architecture/plugin/rib-storage-design.md -- validation changes rerun selection.
// Related: plugin_fixture_15_rpki.go -- deferred RTR synchronization and retained-byte checks.
// Related: docs/architecture/rib/unified-locrib.md -- bare show rib: every Loc-RIB path, and its | best view.
// Related: docs/architecture/core-design.md -- FIB Pipeline: what the system RIB publishes to its FIB writers.
package fixture

import (
	"context"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	rpkiSelectedSubject = "10.0.1.0/24"
	rpkiSelectedControl = "10.0.2.0/24"
	rpkiSelectedNextHop = "10.0.0.1"
	rpkiSelectedRelease = "rpki-selected-sync.release"
	rpkiSelectedLink    = "zerpkisel"
	rpkiSelectedAttrHex = "attr-hex"
	rpkiSelectedNHopHex = "nhop-hex"
	rpkiSelectedNLRIHex = "nlri-hex"
	cmdShowFIBDummy     = "show fib dummy"
)

func init() {
	Register("plugin/rpki-revalidate-selected-route", plugin15Observe("rpki-selected-revalidation-test", &sdk.Registration{}, rpkiSelectedRevalidation), StopsDaemon)
}

// rpkiSelectedRevalidation releases the first covering VRP only after both
// received routes are retained and selected through the real daemon. It then
// requires the Invalid route to leave BGP best, the authoritative Loc-RIB and
// what the system RIB forwards, without deleting its received bytes or the
// independently Valid control.
// This addition-only probe does not prove all of RFC 6811 Section 4.
func rpkiSelectedRevalidation(ctx context.Context, plugin *sdk.Plugin) error {
	if err := waitRIBWinner(ctx, plugin, "10.0.0.0/24", "connected"); err != nil {
		return fmt.Errorf("next-hop prerequisite: %w", err)
	}
	if _, err := waitCandidates(ctx, plugin, "10.0.0.0/24", func(row candidateRow) bool {
		path, found := candidatePathOf(row, "connected")
		return found && path.Selected && path.Interface == rpkiSelectedLink
	}); err != nil {
		return fmt.Errorf("connected namespace device prerequisite: %w", err)
	}
	before, err := rpkiSelectedRetained(ctx, plugin, "before synchronization", 2, false, 2)
	if err != nil {
		return err
	}
	if err := rpkiSelectedWait(ctx, plugin, true, "before synchronization"); err != nil {
		return err
	}
	if count := plugin15RPKICount(ctx, plugin); count != 0 {
		return fmt.Errorf("pre-sync VRP count is %v, want zero before releasing the mapping", count)
	}
	if err := os.WriteFile(rpkiSelectedRelease, nil, 0o600); err != nil {
		return fmt.Errorf("release the selected-route RTR synchronization: %w", err)
	}
	if !Poll(ctx, 40, 100*time.Millisecond, func() bool { return plugin15RPKICount(ctx, plugin) == 1 }) {
		return errors.New("the deferred RTR cache never published its one covering VRP")
	}
	after, err := rpkiSelectedRetained(ctx, plugin, "after synchronization", 3, true, 1)
	if err != nil {
		return err
	}
	for i, prefix := range []string{rpkiSelectedSubject, rpkiSelectedControl} {
		if after[i] != before[i] {
			return fmt.Errorf("revalidation changed received bytes for %s: before=%+v after=%+v", prefix, before[i], after[i])
		}
	}
	if err := rpkiSelectedWait(ctx, plugin, false, "after synchronization"); err != nil {
		return err
	}
	if err := plugin15WaitEOR(ctx, plugin, "peer1"); err != nil {
		return err
	}
	fmt.Fprintln(os.Stderr, "OK: VRP addition removes the retained Invalid route from BGP best and Loc-RIB while the Valid control stays selected")
	return nil
}

type rpkiSelectedWire struct {
	attributes string
	nextHop    string
	nlri       string
}

func rpkiSelectedFindRoute(data map[string]any, prefix string) map[string]any {
	rows, ok := data["routes"].([]any)
	if !ok {
		return nil
	}
	wantKey := "ipv4/unicast:" + prefix
	for _, item := range rows {
		row, isMap := item.(map[string]any)
		if !isMap {
			continue
		}
		attrs, isAttrs := row[fieldAttributes].(map[string]any)
		if !isAttrs {
			continue
		}
		if attrs[columnAddress] == addrLoopback && attrs["key"] == wantKey {
			return attrs
		}
	}
	return nil
}

func rpkiSelectedRouteMatches(route map[string]any, state int, ineligible bool) bool {
	if route == nil {
		return false
	}
	if plugin14Number(route["validation-state"]) != state {
		return false
	}
	if route["ineligible"] != ineligible {
		return false
	}
	return true
}

// rpkiSelectedRetained requires both exact verdicts and nonempty immutable
// wire fields. A missing route or a malformed command answer cannot pass.
func rpkiSelectedRetained(ctx context.Context, plugin *sdk.Plugin, phase string, subjectState int, subjectIneligible bool, controlState int) ([2]rpkiSelectedWire, error) {
	var snapshots [2]rpkiSelectedWire
	var last string
	if Poll(ctx, 80, 100*time.Millisecond, func() bool {
		raw, err := requireDone02(ctx, plugin, "show rib | limit protocol bgp | adj-rib-in")
		if err != nil {
			last = err.Error()
			return false
		}
		data, err := map02(raw)
		if err != nil {
			last = err.Error()
			return false
		}
		last = text02(raw)
		subjectRoute := rpkiSelectedFindRoute(data, rpkiSelectedSubject)
		if !rpkiSelectedRouteMatches(subjectRoute, subjectState, subjectIneligible) {
			return false
		}
		controlRoute := rpkiSelectedFindRoute(data, rpkiSelectedControl)
		if !rpkiSelectedRouteMatches(controlRoute, controlState, false) {
			return false
		}
		routes := [2]map[string]any{subjectRoute, controlRoute}
		for i, prefix := range []string{rpkiSelectedSubject, rpkiSelectedControl} {
			snapshots[i], err = rpkiSelectedRouteWire(routes[i])
			if err != nil {
				last = err.Error()
				return false
			}
			if snapshots[i].nextHop != "0a000001" {
				last = "received next-hop bytes do not name " + rpkiSelectedNextHop
				return false
			}
			wantNLRI := "180a0001"
			if prefix == rpkiSelectedControl {
				wantNLRI = "180a0002"
			}
			if snapshots[i].nlri != wantNLRI {
				last = "received NLRI bytes do not name " + prefix
				return false
			}
		}
		return true
	}) {
		return snapshots, nil
	}
	return snapshots, fmt.Errorf("%s: retained subject must have state=%d ineligible=%t and control state=%d ineligible=false: %s", phase, subjectState, subjectIneligible, controlState, last)
}

func rpkiSelectedRouteWire(route map[string]any) (rpkiSelectedWire, error) {
	var wire rpkiSelectedWire
	for key, target := range map[string]*string{rpkiSelectedAttrHex: &wire.attributes, rpkiSelectedNHopHex: &wire.nextHop, rpkiSelectedNLRIHex: &wire.nlri} {
		value, ok := route[key].(string)
		if !ok {
			return wire, fmt.Errorf("retained route has no string %s", key)
		}
		if value == "" {
			return wire, fmt.Errorf("retained route has empty %s", key)
		}
		*target = value
	}
	return wire, nil
}

// rpkiSelectedWait reads four independent selection surfaces. The positive
// control must remain selected in each, so a disconnected or empty RIB cannot
// satisfy the subject's negative phase.
func rpkiSelectedWait(ctx context.Context, plugin *sdk.Plugin, subjectSelected bool, phase string) error {
	last := errors.New("no complete selection snapshot read")
	if Poll(ctx, 80, 100*time.Millisecond, func() bool {
		if last = rpkiSelectedBest(ctx, plugin, subjectSelected); last != nil {
			return false
		}
		if last = rpkiSelectedCandidates(ctx, plugin, subjectSelected); last != nil {
			return false
		}
		if last = rpkiSelectedView(ctx, plugin, subjectSelected); last != nil {
			return false
		}
		last = rpkiSelectedForwarded(ctx, plugin, subjectSelected)
		return last == nil
	}) {
		return nil
	}
	return fmt.Errorf("%s: selected-route revalidation did not reach subject-selected=%t with its control still selected: %w", phase, subjectSelected, last)
}

func rpkiSelectedBest(ctx context.Context, plugin *sdk.Plugin, subjectSelected bool) error {
	const cmd = "show rib | limit protocol bgp | best"
	raw, err := requireDone02(ctx, plugin, cmd)
	if err != nil {
		return err
	}
	var answer struct {
		Routes []struct {
			Prefix     string `json:"prefix"`
			Selected   *bool  `json:"selected"`
			Attributes struct {
				Peer string `json:"peer"`
				Best *bool  `json:"best"`
			} `json:"attributes"`
		} `json:"routes"`
	}
	if err := decode02(raw, &answer); err != nil {
		return err
	}
	if answer.Routes == nil {
		return fmt.Errorf("%s has no routes list: %s", cmd, text02(raw))
	}
	subject, control := false, false
	for index, row := range answer.Routes {
		if row.Prefix == "" {
			return fmt.Errorf("%s row %d carries no prefix: %s", cmd, index, text02(raw))
		}
		if row.Selected == nil {
			return fmt.Errorf("%s row %d of %s carries no selected: %s", cmd, index, row.Prefix, text02(raw))
		}
		if row.Attributes.Peer == "" {
			return fmt.Errorf("%s row %d of %s carries no attributes.peer: %s", cmd, index, row.Prefix, text02(raw))
		}
		if row.Attributes.Best == nil {
			return fmt.Errorf("%s row %d of %s carries no attributes.best: %s", cmd, index, row.Prefix, text02(raw))
		}
		if row.Prefix == rpkiSelectedSubject {
			subject = true
			if !*row.Selected {
				return fmt.Errorf("subject BGP best row is not selected: %s", text02(raw))
			}
			if row.Attributes.Peer != addrLoopback {
				return fmt.Errorf("subject best peer is %q, want its actual ingress peer", row.Attributes.Peer)
			}
		}
		if row.Prefix == rpkiSelectedControl {
			if *row.Attributes.Best {
				if row.Attributes.Peer == addrLoopback {
					control = true
				}
			}
		}
	}
	if subject != subjectSelected {
		return fmt.Errorf("BGP best subject presence=%t, want %t: %s", subject, subjectSelected, text02(raw))
	}
	if !control {
		return fmt.Errorf("BGP best lost its accepted control: %s", text02(raw))
	}
	return nil
}

// rpkiSelectedCandidates reads every Loc-RIB path of both prefixes from one
// bare show rib answer, so the subject and the control come from the same
// snapshot of the authority.
func rpkiSelectedCandidates(ctx context.Context, plugin *sdk.Plugin, subjectSelected bool) error {
	raw, err := requireDone02(ctx, plugin, cmdShowRIB)
	if err != nil {
		return err
	}
	// ribCandidatesOf refuses an answer with no routes list, so an unreadable
	// answer is never read as the subject's absence.
	rows, err := ribCandidatesOf(cmdShowRIB, raw)
	if err != nil {
		return fmt.Errorf("%s: %w: %s", cmdShowRIB, err, text02(raw))
	}
	// A successful authority read and the selected control distinguish absence
	// from a failed lookup. Ineligible input may remain an unselected candidate.
	subject, control := false, false
	for _, row := range rows {
		path, found := candidatePathOf(row, importSourceBGP)
		if !found {
			continue
		}
		if row.Prefix != rpkiSelectedSubject {
			if row.Prefix != rpkiSelectedControl {
				continue
			}
		}
		if path.Selected {
			if path.Hidden {
				return fmt.Errorf("selected %s is hidden in Loc-RIB candidates", row.Prefix)
			}
			if path.NextHop != rpkiSelectedNextHop {
				return fmt.Errorf("selected %s next hop is %q, want %s", row.Prefix, path.NextHop, rpkiSelectedNextHop)
			}
		}
		if row.Prefix == rpkiSelectedSubject {
			subject = path.Selected
		}
		if row.Prefix == rpkiSelectedControl {
			control = path.Selected
		}
	}
	if subject != subjectSelected {
		return fmt.Errorf("authoritative Loc-RIB subject-selected=%t, want %t: %s", subject, subjectSelected, text02(raw))
	}
	if !control {
		return fmt.Errorf("authoritative Loc-RIB lost its selected control: %s", text02(raw))
	}
	return nil
}

// rpkiSelectedView reads show rib | best: a prefix is held only when the
// Loc-RIB's selected rows carry the priority the system RIB installed its
// winner at (ribWinnerRows). Its rows come from the Loc-RIB candidate scan, so
// it cannot show a system-RIB winner the Loc-RIB no longer selects
// (selectedGroupOf, internal/component/sysrib/show_rib.go); rpkiSelectedForwarded
// reads that.
func rpkiSelectedView(ctx context.Context, plugin *sdk.Plugin, subjectSelected bool) error {
	rows, raw, err := readRIBBest(ctx, plugin)
	if err != nil {
		return err
	}
	subject, err := rpkiSelectedHeld(rows, rpkiSelectedSubject)
	if err != nil {
		return fmt.Errorf("%w: %s", err, raw)
	}
	control, err := rpkiSelectedHeld(rows, rpkiSelectedControl)
	if err != nil {
		return fmt.Errorf("%w: %s", err, raw)
	}
	if subject != subjectSelected {
		return fmt.Errorf("system selected view subject presence=%t, want %t: %s", subject, subjectSelected, raw)
	}
	if !control {
		return fmt.Errorf("system selected view lost its accepted control: %s", raw)
	}
	return nil
}

// rpkiSelectedHeld answers whether the system RIB holds prefix, and refuses a
// held prefix whose rows are not the BGP path over the expected next hop.
func rpkiSelectedHeld(rows []ribRow, prefix string) (bool, error) {
	group := ribWinnerRows(rows, prefix)
	for i := range group {
		if group[i].Protocol != importSourceBGP {
			return false, fmt.Errorf("selected %s protocol is %q, want bgp", prefix, group[i].Protocol)
		}
		if group[i].NextHop == nil {
			return false, fmt.Errorf("selected %s has no next hop, want %s", prefix, rpkiSelectedNextHop)
		}
		if *group[i].NextHop != rpkiSelectedNextHop {
			return false, fmt.Errorf("selected %s next hop is %q, want %s", prefix, *group[i].NextHop, rpkiSelectedNextHop)
		}
	}
	return len(group) != 0, nil
}

// fibDummyRoute is one row of the show fib dummy answer: a route the system
// RIB published to its FIB writers, which fib-dummy holds.
type fibDummyRoute struct {
	Prefix   string `json:"prefix"`
	Protocol string `json:"protocol"`
	NextHop  string `json:"next-hop"`
}

// rpkiSelectedForwarded reads what the system RIB forwards, as fib-dummy holds
// it. It is the one surface whose rows are the system RIB's own published
// output rather than the Loc-RIB scan, so it catches a system-RIB winner left
// in forwarding after the Loc-RIB dropped the subject. A held row must be the
// BGP path over the expected next hop, and the control must stay held, so an
// empty table or a writer that never received the routes cannot satisfy the
// negative phase.
func rpkiSelectedForwarded(ctx context.Context, plugin *sdk.Plugin, subjectSelected bool) error {
	raw, err := requireDone02(ctx, plugin, cmdShowFIBDummy)
	if err != nil {
		return err
	}
	var routes []fibDummyRoute
	if err := decode02(raw, &routes); err != nil {
		return fmt.Errorf("%s: %w: %s", cmdShowFIBDummy, err, text02(raw))
	}
	subject, control := false, false
	for _, route := range routes {
		switch route.Prefix {
		case rpkiSelectedSubject:
			subject = true
		case rpkiSelectedControl:
			control = true
		default:
			continue
		}
		if route.Protocol != importSourceBGP {
			return fmt.Errorf("forwarded %s protocol is %q, want bgp: %s", route.Prefix, route.Protocol, text02(raw))
		}
		if route.NextHop != rpkiSelectedNextHop {
			return fmt.Errorf("forwarded %s next hop is %q, want %s: %s", route.Prefix, route.NextHop, rpkiSelectedNextHop, text02(raw))
		}
	}
	if subject != subjectSelected {
		return fmt.Errorf("system RIB forwarding subject presence=%t, want %t: %s", subject, subjectSelected, text02(raw))
	}
	if !control {
		return fmt.Errorf("system RIB forwarding lost its accepted control: %s", text02(raw))
	}
	return nil
}
