// Design: docs/architecture/testing/ci-format.md — the compiled observer API
// RFC: standards/rfc/short/rfc9494.md -- Section 4.3, LLGR_STALE stays on a route that is further advertised
// Related: register_gr_sender_facts.go -- registers this observer
// Related: reload_fixture_live_stages.go -- runLiveStage, which runs each step
// Related: plugin_fixture_filter_origin.go -- filterOriginFields, the declared fields of a filter

package fixture

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"sync/atomic"

	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// llgrSubject is the route of the source that enters its long-lived period.
const llgrSubject = "10.1.0.0/24"

// Steps of runLiveStage the LLGR observers share: bgp-rib holds the subject as
// sent, and the received subject is at stale level 2 with LLGR_STALE.
const (
	llgrStepAdvertised = `has show rib bgp | advertised => ` + llgrSubject
	llgrStepStale      = `has show rib | limit protocol bgp | limit prefix ` + llgrSubject +
		` | limit community 65535:6 | received => "stale-level":2`
)

// llgrPendingRestoreAnnounced brings the subject to the neighbor while policy
// permits it. Each marker file is written by the neighbor's test peer.
var llgrPendingRestoreAnnounced = [...]string{
	`has show bgp peer 127.0.0.2 | json => "state":"established"`,
	`has show bgp peer 127.0.0.1 | json => "state":"established"`,
	// The source announces the subject behind this route.
	`route 127.0.0.1 update text origin igp nhop 10.0.0.1 nlri add 192.0.2.0/24`,
	`await-file announced`,
	llgrStepAdvertised,
}

// llgrPendingRestoreHeld takes the subject to the state the test is about: its
// neighbor asked for its routes while policy denied it, so bgp-rib holds it as
// a route policy withdrew, and its source is in LLGR.
var llgrPendingRestoreHeld = [...]string{
	// Policy changed its answer, and nothing has judged the route again yet.
	llgrStepAdvertised,
	// The neighbor sends ROUTE-REFRESH behind this route.
	`route 127.0.0.2 update text med 1 nhop 2001:db8::ff mp ipv6/unicast add 2001:db8::ff00/128`,
	`await-file withdrawn`,
	`lacks show rib bgp | advertised => ` + llgrSubject,
	// The source closes TCP behind this route.
	`route 127.0.0.1 update text origin igp nhop 10.0.0.1 nlri add 198.51.100.0/24`,
	llgrStepStale,
}

// llgrPendingRestore is the neighbor's export policy and the scenario that
// changes its answer. The policy is a filter of this process and not a reload:
// a reload judges every received route again and withdraws the denied one
// itself, and bgp-rib then keeps no row to restore. A filter whose answer
// changed on its own is met only when bgp-rib sends its routes again.
func llgrPendingRestore(ctx context.Context, _ []string) error {
	var denied atomic.Bool
	registration := sdk.Registration{Filters: []sdk.FilterDecl{{
		Name:      "gate",
		Direction: sdk.FilterExport,
		Reads:     []string{filterOriginFieldPrefix},
		OnError:   sdk.OnErrorReject,
	}}}
	setup := func(p *sdk.Plugin) error {
		p.OnFilter(func(route *sdk.FilterRoute) (*sdk.FilterUpdateOutput, error) {
			raw, err := route.Fields()
			if err != nil {
				return nil, fmt.Errorf("read the declared fields: %w", err)
			}
			var fields filterOriginFields
			if err := json.Unmarshal(raw, &fields); err != nil {
				return nil, fmt.Errorf("decode the declared fields %s: %w", raw, err)
			}
			if denied.Load() {
				for _, announced := range fields.Prefix {
					if slices.Contains(announced, llgrSubject) {
						return &sdk.FilterUpdateOutput{Action: sdk.FilterReject}, nil
					}
				}
			}
			return &sdk.FilterUpdateOutput{Action: sdk.FilterAccept}, nil
		})
		return nil
	}
	return observeConfigured(ctx, "llgr-pending-restore-test", &registration, setup,
		func(ctx context.Context, p *sdk.Plugin) error {
			return llgrPendingRestoreScenario(ctx, p, &denied)
		})
}

// llgrPendingRestoreScenario denies the subject, permits it again once its
// source is in LLGR, then asks bgp-rib to send its routes again as bgp-gr does,
// and keeps the daemon up until the neighbor has read the restored route. The
// neighbor asserts the bytes. The replay goes to every neighbor but the named
// owner, and no neighbor has this one.
func llgrPendingRestoreScenario(ctx context.Context, p *sdk.Plugin, denied *atomic.Bool) error {
	if err := llgrPendingRestoreRun(ctx, p, llgrPendingRestoreAnnounced[:]); err != nil {
		return err
	}
	denied.Store(true)
	if err := llgrPendingRestoreRun(ctx, p, llgrPendingRestoreHeld[:]); err != nil {
		return err
	}
	denied.Store(false)
	replay := plugin15Dispatch(ctx, p, "clear bgp rib out-excluding-owner owner 18446744073709551615 family ipv4/unicast")
	if !plugin15Done(replay) {
		return fmt.Errorf("the replay of the permitted route was refused: %s", replay.text())
	}
	return llgrPendingRestoreRun(ctx, p, []string{"await-file restored"})
}

func llgrPendingRestoreRun(ctx context.Context, p *sdk.Plugin, steps []string) error {
	for _, step := range steps {
		if err := runLiveStage(ctx, p, step); err != nil {
			return fmt.Errorf("LLGR-PENDING-RESTORE %q: %w", step, err)
		}
	}
	return nil
}
