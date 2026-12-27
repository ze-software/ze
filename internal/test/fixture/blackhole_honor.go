// Design: docs/guide/configuration.md -- Blackhole Honoring (RFC 7999).
// Related: sysrib_forwarding_capture_fixture.go -- acknowledged SDK route installation.
// Related: rib_import_policy_fixture.go -- decodeShowRIB and ribCandidatesOf, the show rib readers this uses.
// Related: ../../../test/plugin/bgp-blackhole-honor.ci -- three unchanged wire announcements.

package fixture

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	blackholeHonorCover    = "1.1.1.0/24"
	blackholeHonorHop      = "1.1.1.1"
	blackholeHonorDevice   = "blackhole-fixture0"
	blackholeHonorInstance = 7999
	blackholeHonorInside   = "10.0.0.1/32"
	blackholeHonorOutside  = "192.0.2.1/32"
	blackholeHonorCustom   = "10.0.0.2/32"
)

func init() {
	Register("plugin/bgp-blackhole-honor", observer02("blackhole-honor-test", blackholeHonor), StopsDaemon)
}

// blackholeHonor supplies a real terminal path, not a BGP origination without
// a forwarding target. The named device is route metadata: this portable case
// checks the system RIB and makes no claim about a kernel device or FIB write.
func blackholeHonor(ctx context.Context, p *sdk.Plugin) error {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	if err := sysribInstall(ctx, p, rpc.RouteInstallEntry{TableID: networkinstance.DefaultTableID, Protocol: protocolStatic,
		Instance: blackholeHonorInstance, AFI: 1, SAFI: 1, Prefix: blackholeHonorCover,
		Interface: blackholeHonorDevice, RouteType: 1}); err != nil {
		return err
	}
	last := errors.New("terminal cover has not been observed")
	if !Poll(ctx, 100, 100*time.Millisecond, func() bool {
		last = blackholeHonorCoverState(ctx, p)
		return last == nil
	}) {
		return fmt.Errorf("blackhole next hop never acquired its terminal SDK cover: %w", last)
	}
	last = errors.New("the three wire routes have not been observed")
	if !Poll(ctx, 100, 100*time.Millisecond, func() bool {
		rows, err := blackholeHonorReadRIB(ctx, p)
		if err != nil {
			last = err
			return false
		}
		last = blackholeHonorRoutes(rows)
		return last == nil
	}) {
		return fmt.Errorf("BLACKHOLE agreement did not reach the system RIB: %w", last)
	}
	_, err := fmt.Fprintln(os.Stderr, "OK: BLACKHOLE and operator community discard inside the authorized block; outside route stays ordinary through the verified SDK cover")
	return err
}

// blackholeHonorCoverState checks the SDK cover through `show rib | limit
// exact`, whose shared reader refuses a row that omits its metric or its
// hidden state, then the next hop's resolution and the system RIB's selected
// state.
func blackholeHonorCoverState(ctx context.Context, p *sdk.Plugin) error {
	const command = cmdShowRIBExact + blackholeHonorCover
	status, raw, err := p.DispatchCommand(ctx, command)
	if err != nil {
		return err
	}
	if status != rpc.StatusDone {
		return fmt.Errorf("cover inspection answered %q instead of done", status)
	}
	candidates, err := ribCandidatesOf(command, raw)
	if err != nil {
		return fmt.Errorf("cover inspection: %w", err)
	}
	if len(candidates) != 1 {
		return fmt.Errorf("cover inspection returned %d prefixes, want one", len(candidates))
	}
	row := &candidates[0]
	if row.Prefix != blackholeHonorCover {
		return fmt.Errorf("cover inspection returned prefix %q", row.Prefix)
	}
	if row.Family != family.IPv4Unicast {
		return fmt.Errorf("cover inspection returned family %s", row.Family)
	}
	if len(row.Paths) != 1 {
		return fmt.Errorf("cover inspection returned %d paths, want one", len(row.Paths))
	}
	path := &row.Paths[0]
	if path.Source != protocolStatic {
		return fmt.Errorf("cover source is %q, want static", path.Source)
	}
	if path.Instance != blackholeHonorInstance {
		return fmt.Errorf("cover instance is %d, want %d", path.Instance, blackholeHonorInstance)
	}
	if path.Interface != blackholeHonorDevice {
		return fmt.Errorf("cover device is %q, want %s", path.Interface, blackholeHonorDevice)
	}
	if path.NextHop != "" {
		return errors.New("terminal cover unexpectedly names a gateway")
	}
	if path.Distance != 10 {
		return fmt.Errorf("cover distance is %d, want the configured static default 10", path.Distance)
	}
	if path.Metric != 0 {
		return fmt.Errorf("terminal cover metric is %d, want zero", path.Metric)
	}
	if !path.Selected {
		return errors.New("terminal cover is not selected")
	}
	if path.Hidden {
		return errors.New("terminal cover is hidden")
	}
	metrics, err := p.RouteMetrics(ctx, rpc.DefaultRouteTableID, []string{blackholeHonorHop})
	if err != nil {
		return err
	}
	if len(metrics.Distances) != 1 {
		return fmt.Errorf("next-hop inspection returned %d distances, want one", len(metrics.Distances))
	}
	if metrics.Distances[0] != (rpc.RouteMetric{Resolved: true}) {
		return fmt.Errorf("next hop %s has metric %+v, want resolved, nonrecursive and zero cost", blackholeHonorHop, metrics.Distances[0])
	}
	rows, err := blackholeHonorReadRIB(ctx, p)
	if err != nil {
		return err
	}
	return blackholeHonorCoverRIB(rows)
}

// blackholeHonorCoverRIB checks the cover the system RIB holds: a terminal
// route installed at the static distance, with no gateway, no equal-cost
// group and the unicast forwarding action its installation asked for.
func blackholeHonorCoverRIB(rows map[string]blackholeHonorRIBRow) error {
	cover, present := rows[blackholeHonorCover]
	if !present {
		return errors.New("system RIB omitted the SDK cover")
	}
	if *cover.Attributes.Priority != 10 {
		return fmt.Errorf("system cover priority is %d, want 10", *cover.Attributes.Priority)
	}
	if cover.NextHop != nil {
		return errors.New("system cover unexpectedly names a gateway")
	}
	if cover.ECMPPaths != nil {
		return errors.New("terminal system cover unexpectedly has ecmp-paths")
	}
	return blackholeHonorAction(&cover, "unicast")
}

// blackholeHonorRIBRow is one row of `show rib | best` with its forwarding
// action kept raw. The system RIB leaves the key out on a route that forwards,
// so an answer that writes it null is refused rather than read as one that
// forwards.
type blackholeHonorRIBRow struct {
	ribRow
	Action json.RawMessage
}

// blackholeHonorReadRIB reads `show rib | best` once and indexes the rows the
// system RIB's selected state holds.
func blackholeHonorReadRIB(ctx context.Context, p *sdk.Plugin) (map[string]blackholeHonorRIBRow, error) {
	raw, err := requireDone02(ctx, p, cmdShowRIBBest)
	if err != nil {
		return nil, err
	}
	rows, err := blackholeHonorRows(raw)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", cmdShowRIBBest, err)
	}
	return blackholeHonorIndex(rows)
}

// blackholeHonorRows decodes a `show rib | best` answer through the shared
// reader, which refuses an envelope or a row the system RIB did not shape,
// and pairs each row with its raw forwarding action.
func blackholeHonorRows(raw json.RawMessage) ([]blackholeHonorRIBRow, error) {
	rows, err := decodeShowRIB(cmdShowRIBBest, raw)
	if err != nil {
		return nil, err
	}
	var actions struct {
		Routes []struct {
			Attributes struct {
				ForwardingAction json.RawMessage `json:"forwarding-action"`
			} `json:"attributes"`
		} `json:"routes"`
	}
	if err := decode02(raw, &actions); err != nil {
		return nil, err
	}
	if len(actions.Routes) != len(rows) {
		return nil, fmt.Errorf("the answer decoded to %d rows and %d forwarding actions", len(rows), len(actions.Routes))
	}
	paired := make([]blackholeHonorRIBRow, len(rows))
	for i := range rows {
		paired[i] = blackholeHonorRIBRow{ribRow: rows[i], Action: actions.Routes[i].Attributes.ForwardingAction}
	}
	return paired, nil
}

// blackholeHonorIndex indexes by prefix the rows the system RIB's selected
// state holds: those carrying the priority their route was installed at
// (show_rib.go, winnerRowOf). A selected row with no priority is a path the
// Loc-RIB selected and the system RIB has not consumed yet, so it is left out
// and the caller's poll reads again. Every row, held or not, must be one of
// the scenario's prefixes from the protocol that offers it.
func blackholeHonorIndex(rows []blackholeHonorRIBRow) (map[string]blackholeHonorRIBRow, error) {
	indexed := make(map[string]blackholeHonorRIBRow, len(rows))
	for i := range rows {
		row := &rows[i]
		protocol := namespaceBGP
		switch row.Prefix {
		case blackholeHonorCover:
			protocol = protocolStatic
		case blackholeHonorInside, blackholeHonorOutside, blackholeHonorCustom:
		default:
			return nil, fmt.Errorf("system RIB returned unknown prefix %q", row.Prefix)
		}
		if row.Family != family.IPv4Unicast {
			return nil, fmt.Errorf("system RIB %s has family %s", row.Prefix, row.Family)
		}
		if row.Protocol != protocol {
			return nil, fmt.Errorf("system RIB %s has protocol %q, want %s", row.Prefix, row.Protocol, protocol)
		}
		if row.Attributes.Priority == nil {
			continue
		}
		if *row.Attributes.Priority < 0 {
			return nil, fmt.Errorf("system RIB %s has negative priority %d", row.Prefix, *row.Attributes.Priority)
		}
		if _, duplicate := indexed[row.Prefix]; duplicate {
			return nil, fmt.Errorf("system RIB duplicated %s", row.Prefix)
		}
		indexed[row.Prefix] = *row
	}
	return indexed, nil
}

// blackholeHonorRoutes checks the steady state: the cover and the three wire
// routes over the cover's next hop, the two inside the authorized block
// discarded and the outside one forwarding as an ordinary route.
func blackholeHonorRoutes(rows map[string]blackholeHonorRIBRow) error {
	if len(rows) != 4 {
		return fmt.Errorf("system RIB holds %d routes, want the cover and three wire routes", len(rows))
	}
	if err := blackholeHonorCoverRIB(rows); err != nil {
		return err
	}
	for _, prefix := range []string{blackholeHonorInside, blackholeHonorOutside, blackholeHonorCustom} {
		row, present := rows[prefix]
		if !present {
			return fmt.Errorf("system RIB holds no route for wire prefix %s", prefix)
		}
		if row.NextHop == nil {
			return fmt.Errorf("system RIB %s names no next hop, want %s", prefix, blackholeHonorHop)
		}
		if *row.NextHop != blackholeHonorHop {
			return fmt.Errorf("system RIB %s next hop is %q, want %s", prefix, *row.NextHop, blackholeHonorHop)
		}
		if prefix == blackholeHonorOutside {
			if len(row.Action) != 0 {
				return errors.New("outside BLACKHOLE route unexpectedly has forwarding-action")
			}
			if row.ECMPPaths != nil {
				return errors.New("outside BLACKHOLE route unexpectedly has ecmp-paths")
			}
			continue
		}
		if err := blackholeHonorAction(&row, "blackhole"); err != nil {
			return err
		}
	}
	return nil
}

// blackholeHonorAction requires row's forwarding action to be want. A missing
// or null action is refused, never read as an ordinary route.
func blackholeHonorAction(row *blackholeHonorRIBRow, want string) error {
	var got string
	if err := json.Unmarshal(row.Action, &got); err != nil {
		return fmt.Errorf("system RIB %s forwarding-action: %w", row.Prefix, err)
	}
	if got != want {
		return fmt.Errorf("system RIB %s has forwarding-action %q, want %s", row.Prefix, got, want)
	}
	return nil
}
