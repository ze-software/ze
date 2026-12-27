// Design: docs/architecture/core-design.md -- BGP redistribution consumer

package redistribute

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/component/bgp/textparse"
	"github.com/ze-software/ze/internal/component/config/redistribute"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const bgpConsumerName = "bgp"
const originIncomplete = "incomplete"
const originIGP = "igp"
const updateRouteTimeout = 10 * time.Second

// logger is the redistribution subsystem's logger. The bare default slog
// printed nothing under any ze.log key, so the consumer's lines were lost.
var logger = slogutil.LazyLoggerWithDesc("bgp.redistribute", "BGP route redistribution consumer")

// BGPConsumer implements redistribute.RedistConsumer for the BGP protocol.
// It translates redistributed routes into text-form update-route commands
// dispatched to the reactor via UpdateRoute, over the redistribute
// orchestrator's engine connection (register.go, the consumer factory).
type BGPConsumer struct {
	dispatcher redistribute.RouteUpdater
	accepted   *bgpAcceptedRecords
}

// instanceScopedUpdater is an optional narrow interface satisfied by a
// per-table scoped RouteUpdater carrying a named network instance.
type instanceScopedUpdater interface {
	NetworkInstance() string
}

// NewBGPConsumer creates a BGP redistribution consumer wrapping the given dispatcher.
func NewBGPConsumer(d redistribute.RouteUpdater) *BGPConsumer {
	var alloc admissionIDAllocator
	if a, ok := d.(admissionIDAllocator); ok {
		alloc = a
	}
	consumer := &BGPConsumer{dispatcher: d, accepted: newBGPAcceptedRecordsWithAllocator(alloc)}
	if d != nil {
		d.OnOriginAdmissionLookup(consumer.accepted.lookup)
	}
	return consumer
}

// networkInstance returns the named network instance this consumer serves, or
// "" for the default network instance.
func (c *BGPConsumer) networkInstance() string {
	if scoped, ok := c.dispatcher.(instanceScopedUpdater); ok {
		return scoped.NetworkInstance()
	}
	return ""
}

func (c *BGPConsumer) Name() string { return bgpConsumerName }

func (c *BGPConsumer) InjectRoute(ctx context.Context, fam family.Family, entry redistribute.RouteEntry) {
	release, err := c.accepted.begin(ctx)
	if err != nil {
		c.reportFailure(ctx, "announce", entry.Peer, entry.Prefix, fam, "", err)
		return
	}
	defer release()
	record, replaced, err := c.accepted.offer(fam, entry)
	if err != nil {
		c.reportFailure(ctx, "announce", entry.Peer, entry.Prefix, fam, "", err)
		return
	}
	cmd := formatAnnounce(fam.String(), &entry)
	// Peer targets a single peer (replay-on-peer-up); empty is the normal
	// fan-out to all peers.
	sel := entry.Peer
	if sel == "" {
		sel = "*"
	}
	logger().Debug("bgp consumer: injecting route", "command", cmd, "peer", sel)
	cctx, cancel := context.WithTimeout(ctx, updateRouteTimeout)
	defer cancel()
	result, err := c.dispatcher.UpdateRouteRequestResult(cctx, rpc.UpdateRouteInput{PeerSelector: sel, Command: cmd, OriginAdmissionID: record.id})
	if err != nil {
		c.reportFailure(ctx, "announce", sel, entry.Prefix, fam, cmd, err)
		return
	}
	if err := result.Err(); err != nil {
		c.reportFailure(ctx, "announce", sel, entry.Prefix, fam, cmd, err)
		return
	}
	// A retained loser is useful admission, although no NLRI was announced.
	// Bare zero counts and warnings do not establish that retained candidate.
	if result.Announced == 0 {
		if !result.Retained() {
			cause := errors.New("redistributed route reached no BGP peer")
			if len(result.Warnings) > 0 {
				cause = fmt.Errorf("%w: %s", cause, strings.Join(result.Warnings, ", "))
			}
			c.reportFailure(ctx, "announce", sel, entry.Prefix, fam, cmd, cause)
			return
		}
	}
	// Only a successful joined result retires this replacement's predecessors.
	// A failure may leave original admitted scopes that still need exact cleanup.
	c.accepted.finish(replaced)
	logger().Debug("bgp consumer: update-route ok", "added", result.Announced, "withdrawn", result.Withdrawn)
}

// WithdrawRoute withdraws every admitted scope of the exact source contribution
// and answers the joined failures. A scope whose withdrawal failed keeps its
// original admission ID as a withdraw-only record, so the next WithdrawRoute of
// the same contribution at this consumer retries it under that same ID. nil
// means every surviving scope was confirmed withdrawn, or none was admitted.
func (c *BGPConsumer) WithdrawRoute(ctx context.Context, fam family.Family, removal redistribute.RouteRemoval) error {
	release, err := c.accepted.begin(ctx)
	if err != nil {
		c.reportFailure(ctx, "withdraw", "*", removal.Prefix, fam, "", err)
		return err
	}
	defer release()
	records, err := c.accepted.retiring(fam, removal)
	if err != nil {
		c.reportFailure(ctx, "withdraw", "*", removal.Prefix, fam, "", err)
		return err
	}
	var failures []error
	// Only the actual admitted scopes of this exact source are withdrawn.
	for _, record := range records {
		peer := record.snapshot.Peer
		if peer == "" {
			peer = "*"
		}
		command := formatWithdraw(fam.String(), removal.Prefix)
		work, cancel := context.WithTimeout(ctx, updateRouteTimeout)
		output, err := c.dispatcher.UpdateRouteRequestResult(work, rpc.UpdateRouteInput{PeerSelector: peer, Command: command, OriginAdmissionID: record.id})
		cancel()
		if err == nil {
			err = output.Err()
		}
		if err != nil {
			c.reportFailure(ctx, "withdraw", peer, removal.Prefix, fam, command, err)
			failures = append(failures, err)
			continue
		}
		c.accepted.withdrawn(record)
	}
	return errors.Join(failures...)
}

// formatAnnounce builds the `update text ... add <prefix>` command. When
// originASN is nonzero the route is announced as a locally-originated virtual-
// router route (`origin igp origin-as <originASN>`): the reactor applies the
// normal export rule, so the AS_PATH is [originASN] to iBGP peers and
// [localAS, originASN] to eBGP peers (unlike a verbatim `as-path`). Otherwise it
// keeps `origin incomplete` with no AS_PATH. A non-empty community list adds `community [ ... ]`,
// and a metric the redistribute chain set adds `med <metric>`.
func formatAnnounce(fam string, entry *redistribute.RouteEntry) string {
	nextHop, prefix, originASN, community := entry.NextHop, entry.Prefix, entry.OriginASN, entry.Community
	// textbuf.Buffer (128B inline, no heap alloc for the common case) per
	// ai/rules/performance.md; grows automatically when a long community
	// list overruns the inline array, so no under-provisioned Grow hint.
	var b textbuf.Buffer
	b.Reset().Str("update text origin ")
	if originASN == 0 {
		b.Str(originIncomplete)
	} else {
		b.Str(originIGP).Str(" origin-as ").Uint32(originASN)
	}
	if len(community) > 0 {
		// Each uint32 renders as <asn>:<value> (high16:low16), which round-trips
		// through attribute.ParseCommunity for every value including well-known
		// ones (e.g. NO_EXPORT 0xFFFFFF01 -> 65535:65281).
		b.Str(" community [")
		for i, c := range community {
			if i > 0 {
				b.Byte(' ')
			}
			b.Uint(uint64(c >> 16)).Byte(':').Uint(uint64(c & 0xFFFF))
		}
		b.Byte(']')
	}
	// RFC 4271 is silent on how a redistributed route's MULTI_EXIT_DISC is
	// chosen, so Ze follows FRR. bgp_redistribute_add (bgpd/bgp_route.c) sets
	// the route's MED from the redistributed metric and lets the redistribute
	// metric replace it:
	//	bgp_attr_set_med(&attr, metric);
	//	...
	//	if (red->redist_metric_flag)
	//		attr_new.med = red->redist_metric;
	// Ze sends the metric only when a filter set it, the way BIRD sends a MED
	// only when an export filter sets bgp_med: a producer's own metric (an IGP
	// cost, a static route's zero) is not a figure a BGP neighbor can compare.
	if entry.HasMetric {
		b.Str(" med ").Uint32(entry.Metric)
	}
	b.Str(" nhop ")
	if nextHop == "" {
		b.Str("self")
	} else {
		// RFC 4271 Section 5.1.3: an IGP gateway is a candidate for an
		// internal neighbor; an external neighbor normally needs this speaker.
		// Preserve that choice until the destination session is known.
		b.Str("default ").Str(nextHop)
	}
	// RFC 4271 Section 4.3, RFC 4760 Section 2: the section keyword names the
	// UPDATE section the route travels in.
	// Default and self are late-bound, so the candidate's AFI does not decide
	// the wire section. The reactor chooses it from the resolved address.
	if textparse.LegacyNLRISection(fam, false) {
		b.Str(" nlri")
	} else {
		b.Str(" mp ").Str(fam)
	}
	b.Str(" add ").Str(prefix)
	return b.String()
}

func formatWithdraw(fam, prefix string) string {
	var b textbuf.Buffer
	// RFC 4271 Section 4.3: IPv4 unicast is withdrawn in the Withdrawn Routes field.
	b.Reset().Str("update text")
	if textparse.LegacyNLRISection(fam, false) {
		b.Str(" nlri")
	} else {
		b.Str(" mp ").Str(fam)
	}
	b.Str(" del ").Str(prefix)
	return b.String()
}
