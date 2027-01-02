// Design: docs/architecture/fib/fib-vpp-route-ownership.md -- the drift check of the routes and labels in VPP
// Related: drift_record.go -- what Ze records of each route it sent, and how two routes compare
// Related: register.go -- registers the check as the fib-vpp drift subsystem
// Related: routesource.go -- the dump of Ze's source, and the leftovers this check leaves out
// Related: mpls.go -- the dump of MPLS table 0
//
// The check reads the routes of Ze's FIB source in every IP table, and MPLS
// table 0, and compares them with what VPP acknowledged. It changes nothing in
// VPP. VPP stops forwarding while it lists an IP table, for as long as the table
// takes: ip_route_v2_dump holds the worker barrier.
//
// SRv6 steering is not under Ze's source, so it is neither checked nor taken for
// an unknown route.
package fibvpp

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/netip"
	"slices"

	"go.fd.io/govpp/api"
	"go.fd.io/govpp/binapi/ip"
	"go.fd.io/govpp/binapi/mpls"

	"github.com/ze-software/ze/internal/core/drift"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	// driftSubsystem is the name `show system drift` lists this check under.
	driftSubsystem = "fib-vpp"
	// driftManualReason explains why fib-vpp is excluded from automatic and
	// general drift sweeps until VPP stops taking the worker barrier on dumps.
	driftManualReason = "pauses VPP packet forwarding while dumping routes"
	// driftAbsent is what a finding says of the side that has no route.
	driftAbsent = "absent"
	// driftLongRead names the read for the alive test of the connection.
	driftLongRead = "fib-vpp-drift"
	// hiddenLookupsMax bounds the routes one check asks VPP for by their prefix,
	// one request each.
	hiddenLookupsMax = 1024
)

// answerDriftCheckWhile answers the drift check of f, the current writer, or says
// why there is nothing to compare. unreachable is why there is no writer. The caller
// MUST run one check at a time, whatever the writer: two would each stop VPP. The
// SDK does, because its drift-check worker serves one request after another.
//
// It runs beside every other callback of the plugin, so the caller MUST NOT hold the
// lifecycle lock. It holds no lock of f while it waits for VPP.
func answerDriftCheckWhile(ctx context.Context, f *fibVPP, unreachable error) rpc.DriftCheckOutput {
	if f == nil {
		if unreachable != nil {
			return driftUnavailable(unreachable.Error())
		}
		return driftUnavailable("fib-vpp has not opened its VPP writer yet")
	}
	return f.checkDriftWhile(ctx)
}

// driftUnavailable answers that nothing was compared, and why.
func driftUnavailable(why string) rpc.DriftCheckOutput {
	return rpc.DriftCheckOutput{
		Subsystem: driftSubsystem,
		Status:    string(drift.StatusUnavailable),
		Findings:  []rpc.DriftFinding{},
		Error:     why,
	}
}

// checkChannel is the channel of one check. It sends nothing once stopped answers
// an error. NOT safe for concurrent use.
type checkChannel struct {
	api.Channel
	stopped func() error
}

// SendRequest sends msg, or answers why the check stopped.
func (c checkChannel) SendRequest(msg api.Message) api.RequestCtx {
	if err := c.stopped(); err != nil {
		return stoppedRequest{err: err}
	}
	return c.Channel.SendRequest(msg)
}

// SendMultiRequest is SendRequest for a dump.
func (c checkChannel) SendMultiRequest(msg api.Message) api.MultiRequestCtx {
	if err := c.stopped(); err != nil {
		return stoppedDump{err: err}
	}
	return c.Channel.SendMultiRequest(msg)
}

// stoppedRequest answers a request that a stopped check did not send.
type stoppedRequest struct{ err error }

func (r stoppedRequest) ReceiveReply(api.Message) error { return r.err }

// stoppedDump answers a dump that a stopped check did not send.
type stoppedDump struct{ err error }

func (d stoppedDump) ReceiveReply(api.Message) (bool, error) { return false, d.err }

// checkDriftWhile compares the routes and labels VPP holds with what it
// acknowledged. It reads VPP through a channel of its own, so route programming
// goes on meanwhile: the writer's channel carries one request at a time. The caller
// MUST run one check at a time (answerDriftCheckWhile).
//
// A commit beside it is no drift. The record follows what VPP acknowledged and not
// the configuration, a route is noted as moving before it is sent, and a table that
// retireTables takes out makes the answer unavailable. A writer that is replaced is
// retired before the next one opens, so this record never judges the routes of the
// next one.
//
// It sends no further request once ctx has ended, and answers error then. The answer
// to a request that VPP has is read to its end: GoVPP logs an error for each reply
// to a closed channel, and VPP serves nobody else before the dump is done.
func (f *fibVPP) checkDriftWhile(ctx context.Context) rpc.DriftCheckOutput {
	// A writer over a mock backend holds no VPP to read.
	if f.openCheckChannel == nil {
		return driftUnavailable("the fib-vpp writer holds no VPP connection")
	}
	ch, err := f.openCheckChannel()
	if err != nil {
		return driftUnavailable(err.Error())
	}
	defer ch.Close()
	if ch.lost() {
		return driftUnavailable(errConnectionLost.Error())
	}
	if why := f.beginDriftCheck(); why != "" {
		return driftUnavailable(why)
	}
	defer f.routes.sent.end()
	defer f.routes.sentLabels.end()
	if f.beginLongRead != nil {
		defer f.beginLongRead(driftLongRead)()
	}

	found := driftFindings{}
	reader := checkChannel{Channel: ch, stopped: ctx.Err}
	checked, settled, err := f.compareWithVPP(reader, &found)
	var named []rpc.DriftFinding
	if err == nil {
		named, err = found.named(reader)
	}
	if ch.lost() {
		return driftUnavailable("the connection to VPP was lost during the check")
	}
	if f.isRetired() {
		return driftUnavailable("the fib-vpp writer was replaced during the check")
	}
	if err != nil {
		return rpc.DriftCheckOutput{
			Subsystem: driftSubsystem,
			Status:    string(drift.StatusError),
			Findings:  []rpc.DriftFinding{},
			Error:     err.Error(),
		}
	}
	if !settled {
		return driftUnavailable("too many routes changed during the check")
	}
	status := drift.StatusClean
	if found.total > 0 {
		status = drift.StatusDrifted
	}
	return rpc.DriftCheckOutput{
		Subsystem: driftSubsystem,
		Status:    string(status),
		Checked:   checked,
		Drifted:   found.total,
		Truncated: found.total > drift.MaxFindingsPerSubsystem,
		Findings:  named,
	}
}

// beginDriftCheck starts the check on both records, or answers why Ze's own view
// is not settled enough to compare. It leaves out what another report covers: a
// route that failed, and a label a previous run left. It also leaves out the IP
// route under a steered prefix, because steering is ahead of Ze's source and hides
// it from every dump. The caller MUST end both records after a check that began.
func (f *fibVPP) beginDriftCheck() string {
	f.mu.RLock()
	defer f.mu.RUnlock()
	if f.retired {
		return "the fib-vpp writer was replaced"
	}
	if f.routes == nil {
		return "the fib-vpp writer holds no VPP FIB source"
	}
	if !f.replayCompleted.Load() {
		return "the system RIB has not passed every route on yet"
	}
	if f.batcher.busy() {
		return "routes wait to be sent to VPP"
	}
	if !f.labelTableReady {
		return "MPLS table 0 was not created yet"
	}
	routes := make([]ipRouteKey, 0, len(f.routeFailures)+len(f.srv6Installed))
	for key := range f.routeFailures {
		routes = append(routes, ipRouteKey{table: key.table, prefix: key.prefix})
	}
	for key, steered := range f.srv6Installed {
		if steered {
			routes = append(routes, ipRouteKey{table: key.table, prefix: key.prefix})
		}
	}
	labels := slices.Clone(f.labelStale)
	for position := range f.labelSweepFailures {
		labels = append(labels, position)
	}
	f.routes.sent.begin(routes)
	f.routes.sentLabels.begin(labels)
	return ""
}

// compareWithVPP reads both tables from ch and collects what differs. Each route
// is judged as it arrives. Nothing here waits for the writer's lock or sends a
// request during a dump: GoVPP drops a reply that is not read within 100 ms, and a
// dropped one would look like a missing route.
func (f *fibVPP) compareWithVPP(ch api.Channel, found *driftFindings) (checked int, settled bool, err error) {
	routes := f.routes
	scratch := make([]byte, 0, 256)
	err = dumpSourceRoutes(ch, routes.id, func(key ipRouteKey, route *ip.IPRouteV2) {
		// VPP gives the paths of the source it prefers for the prefix, and those of
		// another one say nothing about Ze's. The route then counts as not listed,
		// and hiddenRoute finds the other source.
		if route.Src != routes.id {
			return
		}
		got := routeForm(scratch[:0], route.Paths)
		at := driftPosition{number: key.table, prefix: key.prefix}
		verdict, want := routes.sent.listed(key, got)
		switch verdict {
		case listedFine:
		case listedUnknown:
			if routes.leftover(key) {
				return
			}
			// The writer can have claimed the leftover between the two questions,
			// and it notes the route as moving before it does.
			if again, _ := routes.sent.listed(key, got); again == listedUnknown {
				found.add(at, drift.KindExtra, "", got)
			}
		case listedDiffers:
			found.add(at, drift.KindMismatch, want, got)
		case listedUnspecified:
			panic("BUG: a listed route was judged without a verdict")
		default:
			panic("BUG: unknown verdict of a listed route")
		}
	})
	if err != nil {
		return 0, false, err
	}
	err = dumpLabelTable(ch, func(position labelPosition, route *mpls.MplsRoute) {
		got := routeForm(scratch[:0], route.MrPaths)
		at := driftPosition{label: true, number: position.inLabel, eos: position.eos}
		verdict, want := routes.sentLabels.listed(position, got)
		switch verdict {
		case listedFine:
		case listedUnknown:
			found.add(at, drift.KindExtra, "", got)
		case listedDiffers:
			found.add(at, drift.KindMismatch, want, got)
		case listedUnspecified:
			panic("BUG: a listed label was judged without a verdict")
		default:
			panic("BUG: unknown verdict of a listed label")
		}
	})
	if err != nil {
		return 0, false, err
	}
	routesJudged, err := judgeUnlisted(ch, routes, found)
	if err != nil {
		return 0, false, err
	}
	labelsJudged := routes.sentLabels.finish(func(position labelPosition, want string) {
		at := driftPosition{label: true, number: position.inLabel, eos: position.eos}
		found.add(at, drift.KindMissing, want, nil)
	})
	settled = routes.sent.settled() && routes.sentLabels.settled()
	return routesJudged + labelsJudged, settled, nil
}

// unlistedRoute is a route Ze sent that VPP did not list under Ze's source.
type unlistedRoute struct {
	key  ipRouteKey
	want string
}

// judgeUnlisted reports each IP route VPP did not list as missing, unless another
// source hides it, and answers how many routes the check judged. A hidden route is
// not one of them: VPP does not say whether it holds it. More unlisted routes than
// hiddenLookupsMax are an outage, and all of them count as missing.
func judgeUnlisted(ch api.Channel, routes *routeSource, found *driftFindings) (judged int, err error) {
	missing := func(route unlistedRoute) {
		at := driftPosition{number: route.key.table, prefix: route.key.prefix}
		found.add(at, drift.KindMissing, route.want, nil)
	}
	var unlisted []unlistedRoute
	judged = routes.sent.finish(func(key ipRouteKey, want string) {
		route := unlistedRoute{key: key, want: want}
		if len(unlisted) > hiddenLookupsMax {
			missing(route)
			return
		}
		unlisted = append(unlisted, route)
	})
	if len(unlisted) == 0 {
		return judged, nil
	}
	if len(unlisted) > hiddenLookupsMax {
		for _, route := range unlisted {
			missing(route)
		}
		return judged, nil
	}
	priorities, err := fibSourcePriorities(ch)
	if err != nil {
		return 0, err
	}
	for _, route := range unlisted {
		hidden, err := hiddenRoute(ch, routes, route.key, priorities)
		if err != nil {
			return 0, err
		}
		// The writer notes a route before it changes it, so an answer that came
		// after a change is never taken for one about the route as it was sent.
		if routes.sent.movedSince(route.key) {
			hidden = true
		}
		if hidden {
			judged--
			continue
		}
		missing(route)
	}
	return judged, nil
}

// hiddenRoute reports whether another source than Ze's forwards exactly the prefix
// of key, so that VPP does not say whether Ze's route is there. VPP forwards by the
// source with the lowest priority: one behind Ze's proves that Ze's is gone. Such
// an entry is for example the one VPP keeps for a gateway that other routes use.
func hiddenRoute(ch api.Channel, routes *routeSource, key ipRouteKey, priorities map[uint8]uint8) (bool, error) {
	req := &ip.IPRouteLookupV2{TableID: key.table, Exact: 1, Prefix: toVPPPrefix(key.prefix)}
	reply := &ip.IPRouteLookupV2Reply{}
	if err := ch.SendRequest(req).ReceiveReply(reply); err != nil {
		if errors.Is(err, api.NO_SUCH_ENTRY) {
			return false, nil
		}
		if isNoSuchFIB(err) {
			return false, nil
		}
		return false, fmt.Errorf("ip_route_lookup_v2 %s table %d: %w", key.prefix, key.table, err)
	}
	if reply.Route.Src == routes.id {
		return false, nil
	}
	priority, known := priorities[reply.Route.Src]
	if !known {
		return false, fmt.Errorf("ip_route_lookup_v2 %s table %d: VPP answers with source %d, which fib_source_dump does not list",
			key.prefix, key.table, reply.Route.Src)
	}
	return priority <= routes.priority, nil
}

// driftPosition names one checked route: a prefix in the IP table number, or an
// in-label number at one value of the S bit.
type driftPosition struct {
	label  bool
	number uint32
	prefix netip.Prefix
	eos    uint8
}

// compare orders the IP routes by table and prefix, then the labels.
func (p driftPosition) compare(other driftPosition) int {
	if p.label != other.label {
		if other.label {
			return -1
		}
		return 1
	}
	return cmp.Or(cmp.Compare(p.number, other.number), p.prefix.Compare(other.prefix), cmp.Compare(p.eos, other.eos))
}

// subject names the route as an operator finds it in VPP.
func (p driftPosition) subject() string {
	var tb textbuf.Buffer
	if p.label {
		tb.Str("label ").Uint32(p.number).Str(" eos ").Uint32(uint32(p.eos))
	} else {
		tb.Str(p.prefix.String()).Str(" table ").Uint32(p.number)
	}
	return tb.String()
}

// driftItem is one divergence. want and got are forms: want is unset for an extra
// route, and got for a missing one.
type driftItem struct {
	at   driftPosition
	kind drift.Kind
	want string
	got  string
}

// driftFindings counts every divergence and keeps the first ones in order of
// position, so the same drift gives the same findings whatever order VPP lists
// its routes in. Each position is added once at most.
type driftFindings struct {
	total int
	kept  []driftItem // sorted, at most drift.MaxFindingsPerSubsystem
}

func (d *driftFindings) add(at driftPosition, kind drift.Kind, want string, got []byte) {
	d.total++
	index, _ := slices.BinarySearchFunc(d.kept, at, func(item driftItem, at driftPosition) int {
		return item.at.compare(at)
	})
	if index >= drift.MaxFindingsPerSubsystem {
		return
	}
	d.kept = slices.Insert(d.kept, index, driftItem{at: at, kind: kind, want: want, got: string(got)})
	if len(d.kept) > drift.MaxFindingsPerSubsystem {
		d.kept = d.kept[:drift.MaxFindingsPerSubsystem]
	}
}

// named words the kept findings. It asks ch for the interface names when a
// finding holds an interface.
func (d *driftFindings) named(ch api.Channel) ([]rpc.DriftFinding, error) {
	needsNames := false
	for i := range d.kept {
		for _, form := range [2]string{d.kept[i].want, d.kept[i].got} {
			for _, path := range formPaths(form) {
				if path.swIfIndex != noInterface {
					needsNames = true
				}
			}
		}
	}
	var names map[uint32]string
	if needsNames {
		var err error
		if names, err = listInterfaceNames(ch); err != nil {
			return nil, err
		}
	}
	findings := make([]rpc.DriftFinding, 0, len(d.kept))
	for i := range d.kept {
		item := &d.kept[i]
		finding := rpc.DriftFinding{
			Subject:  item.at.subject(),
			Kind:     string(item.kind),
			Expected: driftAbsent,
			Actual:   driftAbsent,
		}
		if item.kind != drift.KindExtra {
			finding.Expected = describeForm(item.want, names)
		}
		if item.kind != drift.KindMissing {
			finding.Actual = describeForm(item.got, names)
		}
		findings = append(findings, finding)
	}
	return findings, nil
}
