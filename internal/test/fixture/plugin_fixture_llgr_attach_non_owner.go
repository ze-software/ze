// Design: docs/architecture/testing/ci-format.md — the compiled observer API
// RFC: standards/rfc/short/rfc9494.md -- Section 4.6, NO_EXPORT on stale routes
// Related: register_gr_sender_facts.go -- registers this driver

package fixture

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync/atomic"
	"time"

	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// llgrAttachNonOwnerField is the forwarding treatment bgp-gr owns.
const llgrAttachNonOwnerField = "attach-no-export"

// llgrAttachNonOwner registers an export filter that sets a treatment another
// plugin owns, and keeps the daemon up until the filter has answered for the
// route and the peer that names it was sent the route. The .ci file asserts
// what the daemon logs and what that peer receives.
func llgrAttachNonOwner(ctx context.Context, args []string) error {
	if len(args) != 0 {
		return errors.New("llgr-attach-no-export-non-owner takes no arguments")
	}
	registration := sdk.Registration{Filters: []sdk.FilterDecl{{
		Name:      "set-attach",
		Direction: sdk.FilterExport,
		Reads:     []string{columnPrefix},
		Sets:      []string{llgrAttachNonOwnerField},
		OnError:   sdk.OnErrorAccept,
	}}}
	var answered atomic.Bool
	setup := func(plugin *sdk.Plugin) error {
		plugin.OnFilter(func(*sdk.FilterRoute) (*sdk.FilterUpdateOutput, error) {
			answered.Store(true)
			return &sdk.FilterUpdateOutput{Action: sdk.FilterModify, Sets: []rpc.FilterSet{{
				Field: llgrAttachNonOwnerField, Action: rpc.FilterSetActionSet, Value: json.RawMessage("true"),
			}}}, nil
		})
		return nil
	}
	scenario := func(ctx context.Context, p *sdk.Plugin) error {
		if !Poll(ctx, 60, 250*time.Millisecond, answered.Load) {
			return fmt.Errorf("the export filter was never asked about the route")
		}
		return llgrStalePreservedWait(ctx, p, "dest-refused", 1)
	}
	return observeConfigured(ctx, "attach-probe", &registration, setup, scenario)
}
