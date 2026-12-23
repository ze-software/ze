// Design: docs/architecture/api/process-protocol.md -- the direct part of an origin command split by Path Identifier.
// Related: origin_intake.go -- offerOriginBatch, originPathRail; origin_direct.go -- direct-path ownership.
package reactor

import (
	"context"

	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/bgp/nlri"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// writePathIDAnnounce writes, on the direct rail, the part of one command that
// offerOriginBatch kept out of origin intake: its NLRIs that carry an explicit
// Path Identifier, toward the peers originPathRail named (rails.pathDirect).
//
// RFC 7911 Section 5: "The Path Identifier specified in Section 3 can be used
// to advertise multiple paths for the same address prefix without subsequent
// advertisements replacing the previous ones."
//
// The part is one batch, so a peer still coming up queues it as one command
// and its drain never splits it. The direct writer sets Announced to the size
// of the batch it was given, so the part writes into its own answer and is
// merged into the command's after.
func (a *reactorAPIAdapter) writePathIDAnnounce(ctx context.Context, rails originRails, batch *bgptypes.NLRIBatch, sender plugin.Sender, attrs []attribute.Attribute, userASPath *attribute.ASPath, initialSource *Peer, initialGeneration uint64, initialState PeerState, output *rpc.UpdateRouteOutput, directOwner plugin.SelectedOwner, trackDirect bool) error {
	part := pathIDBatch(batch)
	var builds []*originBuildValue
	if trackDirect {
		builds = captureDirectOriginBuilds(&part)
	}
	var partOutput rpc.UpdateRouteOutput
	err := a.writeDirectAnnounceNLRIBatchWithFallback(ctx, rails.pathDirect, &part, sender, attrs, userASPath, initialSource, initialGeneration, initialState, &partOutput, directOwner, builds, nil, directResend{})
	output.Warnings = append(output.Warnings, partOutput.Warnings...)
	if partOutput.Announced != 0 {
		output.Announced = pathIDCountMerged(output.Announced, batch, rails.counted)
	}
	return err
}

// writePathIDWithdraw is writePathIDAnnounce for a withdrawal: the part that
// carries an explicit Path Identifier is withdrawn on the direct rail, which
// announced it, so the withdrawal removes the path the peer holds.
//
// RFC 7911 Section 5: "a new advertisement for a given address prefix and a
// given Path Identifier replaces a previous advertisement for the same address
// prefix and Path Identifier."
//
// originPathRail answers from the capability the Peer advertises, which does
// not change for the Peer's life, so this part reaches the rail its
// announcement took.
func (a *reactorAPIAdapter) writePathIDWithdraw(ctx context.Context, rails originRails, batch *bgptypes.NLRIBatch, sender plugin.Sender, output *rpc.UpdateRouteOutput) error {
	part := pathIDBatch(batch)
	var partOutput rpc.UpdateRouteOutput
	err := a.withdrawDirectWithOwnership(ctx, rails.pathDirect, &part, sender, &partOutput)
	output.Warnings = append(output.Warnings, partOutput.Warnings...)
	if partOutput.Withdrawn != 0 {
		output.Withdrawn = pathIDCountMerged(output.Withdrawn, batch, rails.counted)
	}
	return err
}

// nlrisWithoutPathID is the part of nlris that origin intake took for a peer
// in rails.pathDirect: every NLRI that carries no explicit Path Identifier.
func nlrisWithoutPathID(nlris []nlri.NLRI) []nlri.NLRI {
	kept := make([]nlri.NLRI, 0, len(nlris))
	for _, n := range nlris {
		if n == nil {
			kept = append(kept, n)
			continue
		}
		if nlri.HasPathID(n) {
			continue
		}
		kept = append(kept, n)
	}
	return kept
}
