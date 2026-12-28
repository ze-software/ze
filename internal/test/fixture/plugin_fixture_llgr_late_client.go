// Design: docs/architecture/testing/ci-format.md — the compiled observer API
// RFC: standards/rfc/short/rfc9494.md -- Section 4.3, the routes of a source in its long-lived period
// Related: register_gr_sender_facts.go -- registers this observer
// Related: reload_fixture_live_stages.go -- runLiveStage, which runs each step

package fixture

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// llgrLateWriteFile is the one step this observer adds to those of
// runLiveStage: it creates the file a test peer waits for before it dials.
const llgrLateWriteFile = "write-file "

// llgrLateQuiesce is the step that joins the replays under way.
const llgrLateQuiesce = "quiesce"

// llgrLateCover makes the next hops of both sources resolve. bgp-rib sends an
// external neighbor beside bgp-rr the selected routes, and a route is selected
// only when its next hop resolves. A client of bgp-rs or bgp-rr needs none.
const llgrLateCover = `cover 192.0.2.1 192.0.2.4`

// llgrLateClientSteps brings two clients up while the source of 10.1.0.0/24 is
// in its long-lived period and the source of 10.2.0.0/24 is up: 127.0.0.2 has
// LLGR, 127.0.0.3 is external and has not. Each connects for the first time,
// sends ROUTE-REFRESH, leaves, and connects again. Every file a step awaits is
// written by a test peer after it read the bytes it asserts.
var llgrLateClientSteps = [...]string{
	`has show bgp peer 127.0.0.4 | json => "state":"established"`,
	// The source announces 10.1.0.0/24 behind this route.
	`route 127.0.0.4 update text origin igp nhop 10.0.0.1 nlri add 192.0.2.0/24`,
	`has show rib | limit protocol bgp | received => 10.1.0.0/24`,
	// The source closes TCP behind this route.
	`route 127.0.0.4 update text origin igp nhop 10.0.0.1 nlri add 198.51.100.0/24`,
	llgrStepStale,
	// The live source dials behind this file.
	llgrLateWriteFile + `source-stale`,
	`has show rib | limit protocol bgp | received => 10.2.0.0/24`,
	// Both clients dial for the first time behind this file.
	llgrLateWriteFile + `routes-held`,
	`await-file client-first`,
	`await-file external-first`,
	// bgp-rib answers a ROUTE-REFRESH from the routes it recorded as sent.
	llgrStepAdvertised,
	`has show rib bgp | advertised => 10.2.0.0/24`,
	llgrLateQuiesce,
	// Each client sends ROUTE-REFRESH for ipv4/unicast behind this route.
	`route 127.0.0.2 update text med 1 nhop 2001:db8::ff mp ipv6/unicast add 2001:db8::ff00/128`,
	`route 127.0.0.3 update text med 1 nhop 2001:db8::ff mp ipv6/unicast add 2001:db8::ff00/128`,
	`await-file client-refreshed`,
	`await-file external-refreshed`,
	// Each client closes its first session behind this withdrawal.
	`route 127.0.0.2 update text mp ipv6/unicast del 2001:db8::ff00/128`,
	`route 127.0.0.3 update text mp ipv6/unicast del 2001:db8::ff00/128`,
	`lacks show bgp peer 127.0.0.2 | json => "state":"established"`,
	`lacks show bgp peer 127.0.0.3 | json => "state":"established"`,
	// Both clients dial again behind this file.
	llgrLateWriteFile + `first-sessions-over`,
	`await-file client-again`,
	`await-file external-again`,
	llgrLateQuiesce,
	// The period must have lasted to the end, or the last sessions proved nothing.
	llgrStepStale,
}

// llgrLateClient runs llgrLateClientSteps. The clients assert the bytes; this
// observer asserts that the source stayed in its long-lived period throughout,
// and joins the replays before it lets the daemon stop, so a route sent late
// still reaches the client that refuses it.
func llgrLateClient(ctx context.Context, p *sdk.Plugin) error {
	for _, step := range llgrLateClientSteps {
		if err := llgrLateClientStep(ctx, p, step); err != nil {
			return fmt.Errorf("LLGR-LATE-CLIENT %q: %w", step, err)
		}
	}
	return nil
}

// llgrLateClientCovered is llgrLateClient for a neighbor of the selected routes.
func llgrLateClientCovered(ctx context.Context, p *sdk.Plugin) error {
	if err := llgrLateClientStep(ctx, p, llgrLateCover); err != nil {
		return fmt.Errorf("LLGR-LATE-CLIENT %q: %w", llgrLateCover, err)
	}
	return llgrLateClient(ctx, p)
}

func llgrLateClientStep(ctx context.Context, p *sdk.Plugin, step string) error {
	if file, found := strings.CutPrefix(step, llgrLateWriteFile); found {
		return os.WriteFile(file, []byte("ok"), 0o600)
	}
	if step == llgrLateQuiesce {
		return requireDone13(step, command13(ctx, p, "request quiesce"))
	}
	return runLiveStage(ctx, p, step)
}
