// Design: docs/plugin-development/handlers.md -- route filters, the one evaluator both transports call
// Related: fakefilter.go -- the plugin that serves this filter beside judge and session-judge

package fakefilter

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"time"

	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// GateFilterName is the export filter a chain references as fakefilter:gate. A
// test uses it to hold one route at a moment it names, or to leave one route
// without an answer.
const GateFilterName = "gate"

// The gate's keys. Each group is set whole or not at all.
const (
	EnvHoldPrefix      = "ze.fakefilter.hold.prefix"
	EnvHoldHeldFile    = "ze.fakefilter.hold.held.file"
	EnvHoldReleaseFile = "ze.fakefilter.hold.release.file"

	EnvFailPrefix     = "ze.fakefilter.fail.prefix"
	EnvFailWhileFile  = "ze.fakefilter.fail.while.file"
	EnvFailFailedFile = "ze.fakefilter.fail.failed.file"
)

// gateReleaseDelay is how often a held route looks for the release file.
const gateReleaseDelay = 20 * time.Millisecond

// GateTrigger is what a test asks of the gate. The zero value asks nothing, and
// the gate then accepts every route at once.
type GateTrigger struct {
	// A route that announces HoldPrefix is held: the gate creates HeldFile, and
	// accepts the route once ReleaseFile exists.
	HoldPrefix  string
	HeldFile    string
	ReleaseFile string
	// A route that announces FailPrefix gets an error for its answer while
	// FailWhileFile exists, and the gate creates FailedFile each time.
	FailPrefix    string
	FailWhileFile string
	FailedFile    string
}

// gateTriggerFrom reads the gate's keys through lookup. A group with some keys
// set and others not is refused: such a gate would hold a route that nobody can
// see held or release, or would never fail.
func gateTriggerFrom(lookup func(key string) string) (GateTrigger, error) {
	if err := wholeGroup(lookup, EnvHoldPrefix, EnvHoldHeldFile, EnvHoldReleaseFile); err != nil {
		return GateTrigger{}, err
	}
	if err := wholeGroup(lookup, EnvFailPrefix, EnvFailWhileFile, EnvFailFailedFile); err != nil {
		return GateTrigger{}, err
	}
	return GateTrigger{
		HoldPrefix:    lookup(EnvHoldPrefix),
		HeldFile:      lookup(EnvHoldHeldFile),
		ReleaseFile:   lookup(EnvHoldReleaseFile),
		FailPrefix:    lookup(EnvFailPrefix),
		FailWhileFile: lookup(EnvFailWhileFile),
		FailedFile:    lookup(EnvFailFailedFile),
	}, nil
}

// wholeGroup refuses keys of which some are set and some are not.
func wholeGroup(lookup func(key string) string, keys ...string) error {
	set, unset := "", ""
	for _, key := range keys {
		if lookup(key) == "" {
			unset = key
			continue
		}
		set = key
	}
	if set == "" {
		return nil
	}
	if unset == "" {
		return nil
	}
	return fmt.Errorf("%s is set and %s is not: set all of %v, or none", set, unset, keys)
}

// evaluate is the gate's evaluator. Safe for concurrent use: a held route blocks
// its own caller alone, and the gate keeps no state.
//
// A filter MUST NOT block (handlers.md, "The fast-path contract"). This one
// breaks that on purpose, for the one prefix a test names. Only an internal copy
// can hold a route longer than the 5 seconds Ze gives a forked filter. stopped
// answers whether the plugin was stopped, which ends a hold that nobody released.
func (g GateTrigger) evaluate(stopped func() bool, route *sdk.FilterRoute) (*sdk.FilterUpdateOutput, error) {
	fields, err := readFields(route)
	if err != nil {
		return nil, err
	}
	if routeCarries(fields, g.FailPrefix) {
		failing, err := fileExists(g.FailWhileFile)
		if err != nil {
			return nil, err
		}
		if failing {
			if err := os.WriteFile(g.FailedFile, nil, 0o600); err != nil {
				return nil, fmt.Errorf("fakefilter: report the route left without an answer: %w", err)
			}
			return nil, fmt.Errorf("fakefilter: no answer for %s while the file %s exists", g.FailPrefix, g.FailWhileFile)
		}
	}
	if routeCarries(fields, g.HoldPrefix) {
		if err := g.hold(stopped); err != nil {
			return nil, err
		}
	}
	return &sdk.FilterUpdateOutput{Action: sdk.FilterAccept}, nil
}

// engineClosed answers whether Ze stopped the plugin that p runs. A held route
// cannot learn it from Run or its context: Run joins every question it was asked
// before it returns, and the daemon keeps SIGTERM to itself (sdk.HostOwnsSignals).
// It asks Ze to decode an empty UPDATE body, which changes nothing, and reads
// whether the bridge still takes calls. Any other error means that it does.
func engineClosed(ctx context.Context, p *sdk.Plugin) bool {
	if ctx.Err() != nil {
		return true
	}
	_, err := p.DecodeUpdate(ctx, "00000000", false)
	return errors.Is(err, rpc.ErrBridgeClosed)
}

// hold reports the held route, then returns once the release file exists or the
// plugin was stopped. A route asked about after the release is not held again.
func (g GateTrigger) hold(stopped func() bool) error {
	released, err := fileExists(g.ReleaseFile)
	if err != nil {
		return err
	}
	if released {
		return nil
	}
	if err := os.WriteFile(g.HeldFile, nil, 0o600); err != nil {
		return fmt.Errorf("fakefilter: report the held route: %w", err)
	}
	ticker := time.NewTicker(gateReleaseDelay)
	defer ticker.Stop()
	// Bounded by the release file or the stop of the plugin, whichever is first.
	for range ticker.C {
		if stopped() {
			return nil
		}
		released, err := fileExists(g.ReleaseFile)
		if err != nil {
			return err
		}
		if released {
			return nil
		}
	}
	return errors.New("BUG: fakefilter: the ticker of a held route ended")
}

// fileExists answers whether path exists. A path it cannot read is an error,
// never an absent file.
func fileExists(path string) (bool, error) {
	_, err := os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("fakefilter: look for a file of the test: %w", err)
	}
	return true, nil
}
