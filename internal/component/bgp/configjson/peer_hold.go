// Design: docs/architecture/config/syntax.md -- a route one peer cannot run keeps that peer down, not the daemon
// Related: section_parser.go -- the bgp section a plugin parses

package configjson

import (
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"sync"

	"github.com/ze-software/ze/internal/core/textbuf"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// PeerHold is one BGP peer a plugin's part of the configuration keeps down. A
// value the plugin cannot run for one peer then costs that peer, not the start
// of the daemon (docs/architecture/config/syntax.md, Design decisions,
// 2026-12-25).
type PeerHold struct {
	Peer   string // the peer's list key, unique across the bgp block
	Reason string // what is wrong, and which value to correct
	Plugin string // the plugin that holds the peer; PeerHolds sets it
}

// PeerHoldFunc answers the peers a plugin holds down in the sections Stage 2
// delivers. It MUST have no side effect: the start, a reload and the offline
// checks each call it. It returns an error when it cannot read the sections,
// and then holds no peer.
type PeerHoldFunc func(sections []sdk.ConfigSection) ([]PeerHold, error)

// PeerHoldReport logs to log that BGP does not start hold's peer, under a
// doctor code its plugin declares. The plugin writes the line because the code
// is its own.
type PeerHoldReport func(log *slog.Logger, hold PeerHold)

// peerHoldOwner is what one plugin registers.
type peerHoldOwner struct {
	find   PeerHoldFunc
	report PeerHoldReport
}

// peerHoldOwners is the registry of RegisterPeerHolds, by plugin name.
var peerHoldOwners = struct {
	mu     sync.RWMutex
	owners map[string]peerHoldOwner
}{owners: make(map[string]peerHoldOwner)}

var (
	errPeerHoldOwner = errors.New("peer holds: the plugin name is empty")
	errPeerHoldFunc  = errors.New("peer holds: a function is nil")
)

// RegisterPeerHolds makes BGP leave down the peers find names and run every
// other peer, and calls report for each one at the start. It MUST be called from init(). The plugin MUST refuse a
// configuration that holds a peer when it verifies a commit, so a hold reaches
// only a configuration the daemon starts on, and MUST report the hold from a
// doctor check of its own: the bgp-peer-complete check leaves a held peer to
// it. Safe for concurrent use.
func RegisterPeerHolds(plugin string, find PeerHoldFunc, report PeerHoldReport) error {
	if plugin == "" {
		return errPeerHoldOwner
	}
	if find == nil {
		return errPeerHoldFunc
	}
	if report == nil {
		return errPeerHoldFunc
	}
	peerHoldOwners.mu.Lock()
	defer peerHoldOwners.mu.Unlock()
	if _, taken := peerHoldOwners.owners[plugin]; taken {
		return errors.New(textbuf.New().Str("peer holds: ").Str(plugin).Str(" is already registered").String())
	}
	peerHoldOwners.owners[plugin] = peerHoldOwner{find: find, report: report}
	return nil
}

// PeerHolds answers every peer a registered plugin holds down in sections, by
// peer name. When two plugins hold one peer, the first in plugin name order
// gives the reason. The holds are complete for each plugin that could read the
// sections, and the error names each one that could not. Safe for concurrent
// use.
func PeerHolds(sections []sdk.ConfigSection) (map[string]PeerHold, error) {
	peerHoldOwners.mu.RLock()
	owners := maps.Clone(peerHoldOwners.owners)
	peerHoldOwners.mu.RUnlock()

	held := make(map[string]PeerHold)
	var unread []error
	for _, plugin := range slices.Sorted(maps.Keys(owners)) {
		holds, err := owners[plugin].find(sections)
		if err != nil {
			unread = append(unread, fmt.Errorf("%s: %w", plugin, err))
			continue
		}
		for _, hold := range holds {
			if _, exists := held[hold.Peer]; !exists {
				hold.Plugin = plugin
				held[hold.Peer] = hold
			}
		}
	}
	return held, errors.Join(unread...)
}

// ReportPeerHold has the plugin that holds hold's peer log it. It logs nothing
// for a hold that PeerHolds did not answer. Safe for concurrent use.
func ReportPeerHold(log *slog.Logger, hold PeerHold) {
	peerHoldOwners.mu.RLock()
	owner, ok := peerHoldOwners.owners[hold.Plugin]
	peerHoldOwners.mu.RUnlock()
	if ok {
		owner.report(log, hold)
	}
}
