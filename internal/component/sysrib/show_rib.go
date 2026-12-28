// Design: docs/architecture/rib/unified-locrib.md -- bare show rib: every Loc-RIB candidate path as one flat row in the routes envelope
// Related: show_rib_pipes.go -- the `| limit` keys and views show rib declares
// Related: candidates.go -- candidateEntry, the per-prefix record the daemon scan renders
// Related: route_view_worker_operations.go -- routeViewClient.Candidates, the scan this answer reads
// Related: ecmp.go -- ecmpRIBGroup, the selected forwarding group each prefix's rows join

package sysrib

import (
	"context"
	"encoding/json"
	"slices"

	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/rib/ribrows"
	"github.com/ze-software/ze/internal/core/routingtable"
	"github.com/ze-software/ze/internal/core/textbuf"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// showRIBRow is one row of bare show rib: a Loc-RIB path, or one equal-cost
// next hop of a path, with the attributes the system RIB holds for it. The
// core keys, their null encoding and the views over them are the shared show
// rib row's (ribrows), which every protocol provider answers with too.
type showRIBRow = ribrows.Row[showRIBRowAttributes]

// showRIBRowAttributes holds what only some paths carry. Each field is
// omitted where the path holds no value.
type showRIBRowAttributes struct {
	// Instance is omitted only on a forwarding-group member the scan did not
	// list, whose instance the selected state does not keep.
	Instance *uint32 `json:"instance,omitempty"`
	Tag      *uint32 `json:"tag,omitempty"`
	// TableID is the number of the row's table, omitted for the main table. No
	// other table of the Loc-RIB has a name, so the row's table key is null and
	// this tells the row from one that is in no table.
	TableID  uint32 `json:"table-id,omitempty"`
	Level    uint8  `json:"level,omitempty"`
	HiddenBy string `json:"hidden-by,omitempty"`
	// ForwardingAction and Priority are the selected state's: the forwarding
	// action of a route that does not forward (blackhole, unreachable,
	// prohibit) and the effective administrative distance it was installed at.
	ForwardingAction string   `json:"forwarding-action,omitempty"`
	Priority         *int     `json:"priority,omitempty"`
	OnLink           bool     `json:"on-link,omitempty"`
	Weight           uint8    `json:"weight,omitempty"`
	Labels           []uint32 `json:"labels,omitempty"`
}

// keyOtherTablesTotal is the counter of show rib's envelope that says how many
// route tables other than the listed one hold a route.
const keyOtherTablesTotal = "other-tables-total"

// ShowRIB answers show rib: every Loc-RIB candidate path of one route table,
// main unless the line names another by number, as the daemon scans it,
// in both placements the route-view worker's, joined with this consumer's
// selected forwarding state, narrowed by the line's own pipe operations. A line
// that names a network instance lists the table of that instance.
func (client *routeViewClient) ShowRIB(ctx context.Context, instance sdk.CommandInstance, pipes []sdk.PipeOperation) (any, error) {
	query, err := parseShowRIBQuery(pipes)
	if err != nil {
		return nil, err
	}
	// A command line that names no table asks for the main table. The request to
	// the daemon names it.
	table := query.TableID()
	if instance.Name != "" {
		if table != 0 {
			if table != instance.TableID {
				return nil, otherTableRefusal(instance, table)
			}
		}
		table = instance.TableID
	}
	if table == 0 {
		table = networkinstance.DefaultTableID
	}
	scan, err := client.Candidates(ctx, candidateQuery{table: table, exact: query.Exact()})
	if err != nil {
		return nil, err
	}
	entries := make([]candidateEntry, len(scan.rows))
	for i := range scan.rows {
		if err := json.Unmarshal(scan.rows[i], &entries[i]); err != nil {
			return nil, opererr.Wrap(err, "The Loc-RIB scan returned a prefix the system RIB cannot read",
				"The daemon and the system RIB plugin disagree on the candidate record", "ze show rib")
		}
	}
	return client.rib.showRIBAnswer(entries, &query, scan.otherTables), nil
}

// otherTableRefusal refuses a line that names a network instance and the number
// of a table that is not its own.
func otherTableRefusal(instance sdk.CommandInstance, table uint32) error {
	var problem, why, fix textbuf.Buffer
	problem.Str("show rib cannot list table ").Uint32(table).Str(" in network instance ").Str(instance.Name)
	why.Str("The routes of the instance are in table ").Uint32(instance.TableID).Str(" only")
	fix.Str("ze show rib | limit table-id ").Uint32(table)
	return opererr.New(problem.String(), why.String(), fix.String())
}

// parseShowRIBQuery reads the operations the dispatcher handed show rib, only
// the command's own (showRIBPipeDecls), into the shared show rib query.
func parseShowRIBQuery(pipes []sdk.PipeOperation) (ribrows.Query, error) {
	var query ribrows.Query
	for _, op := range pipes {
		if err := query.Add(op.Name, op.Args); err != nil {
			return ribrows.Query{}, err
		}
	}
	return query, nil
}

// showRIBAnswer builds show rib's answer from the scanned entries, in scan
// order (family, then prefix). Each prefix's rows are built under one read of
// the selected state, so a prefix's rows agree with each other; the lock is
// released between prefixes so a long scan does not stall route changes.
// otherTables is the daemon's count of the other tables that hold a route.
func (s *sysRIB) showRIBAnswer(entries []candidateEntry, query *ribrows.Query, otherTables uint32) any {
	rows := make([]showRIBRow, 0, len(entries))
	var builder showRIBRowBuilder
	for i := range entries {
		s.mu.RLock()
		built := builder.prefixRows(s, &entries[i])
		s.mu.RUnlock()
		for j := range built {
			if query.Keeps(&built[j].Core) {
				rows = append(rows, built[j])
			}
		}
	}
	return ribrows.AnswerStating(rows, query, keyOtherTablesTotal, int(otherTables))
}

// showRIBGroup is the selected forwarding group a prefix's rows join: the
// winner the selected state holds and its equal-cost members (ecmpRIBGroup).
// The zero value joins nothing.
type showRIBGroup struct {
	winner  *protocolRoute
	members []forwardingPath
}

// size is the group's member count, the winner included, or 0 for a prefix
// that forwards over one path.
func (g *showRIBGroup) size() ribrows.MemberCount {
	if len(g.members) == 0 {
		return 0
	}
	return ribrows.MemberCount(len(g.members) + 1)
}

// match answers the first member not yet shown that names the target, in the
// table the target is looked up in, and belongs to source, or -1.
func (g *showRIBGroup) match(source string, target *candidateNextHop, matched []bool) int {
	for j := range g.members {
		if matched[j] {
			continue
		}
		member := &g.members[j]
		if member.protocol != source {
			continue
		}
		if member.NextHop != target.NextHop {
			continue
		}
		if member.Interface != target.Interface {
			continue
		}
		if member.NextHopTableID != target.NextHopTableID {
			continue
		}
		return j
	}
	return -1
}

// showRIBRowBuilder builds the rows of one prefix at a time into scratch it
// reuses across prefixes. NOT safe for concurrent use.
type showRIBRowBuilder struct {
	rows    []showRIBRow
	targets []candidateNextHop
	matched []bool
}

// prefixRows builds every row of one prefix: one per candidate path and per
// equal-cost next hop, each member of the selected forwarding group once. The
// answer is valid until the next call.
//
// REQUIRES: the caller holds s.mu for reading (ecmpRIBGroup).
func (b *showRIBRowBuilder) prefixRows(s *sysRIB, entry *candidateEntry) []showRIBRow {
	b.rows = b.rows[:0]
	best := selectedCandidate(entry)
	group := s.selectedGroupOf(entry, best)
	b.matched = slices.Grow(b.matched[:0], len(group.members))[:len(group.members)]
	clear(b.matched)
	winnerRow := -1
	for i := range entry.Paths {
		path := &entry.Paths[i]
		if path == best {
			if group.winner != nil {
				winnerRow = len(b.rows)
				b.rows = append(b.rows, winnerRowOf(entry, path, &group))
				continue
			}
		}
		b.appendCandidateRows(entry, path, path == best, &group)
	}
	for j := range group.members {
		if b.matched[j] {
			continue
		}
		b.rows = append(b.rows, b.unmatchedMemberRow(entry, best, winnerRow, &group, j))
	}
	return b.rows
}

// selectedCandidate answers the path the Loc-RIB selected for the prefix, or
// nil when every path is hidden or none is valid.
func selectedCandidate(entry *candidateEntry) *candidatePath {
	for i := range entry.Paths {
		if entry.Paths[i].Selected {
			return &entry.Paths[i]
		}
	}
	return nil
}

// selectedGroupOf answers the selected forwarding group the prefix's rows
// join. The scan and the selected state are two reads, so they can name
// different winners while a change is in flight: the scan's own mark then
// stands alone, and no protocol is credited with another's group.
//
// REQUIRES: the caller holds s.mu for reading.
func (s *sysRIB) selectedGroupOf(entry *candidateEntry, best *candidatePath) showRIBGroup {
	// refuse-by-default: guards prefixRows -- a prefix with no selected path has no forwarding group to join.
	if best == nil {
		return showRIBGroup{}
	}
	key := prefixKey{table: entry.TableID, family: entry.Family, prefix: entry.Prefix}
	winner := s.best[key]
	// refuse-by-default: guards prefixRows -- a prefix the selected state has not consumed yet joins no group.
	if winner == nil {
		return showRIBGroup{}
	}
	// refuse-by-default: guards prefixRows -- a state that names another winner would credit one protocol with another's group.
	if winner.protocol != best.Source {
		return showRIBGroup{}
	}
	return showRIBGroup{winner: winner, members: s.ecmpRIBGroup(s.routes[key], winner)}
}

// winnerRowOf is the row of the path the Loc-RIB selected, joined with the
// selected state: the group's member count, the forwarding action and the
// distance the route was installed at.
func winnerRowOf(entry *candidateEntry, path *candidatePath, group *showRIBGroup) showRIBRow {
	row := candidateRow(entry, path)
	row.Selected = true
	row.ECMPPaths = group.size()
	winner := group.winner
	if winner.routeType != 0 {
		row.Attributes.ForwardingAction = winner.routeType.String()
	}
	priority := winner.priority
	row.Attributes.Priority = &priority
	own := routePath(winner, winner.nextHop)
	row.Attributes.OnLink = own.OnLink
	row.Attributes.Weight = own.Weight
	row.Attributes.Labels = slices.Clone(own.Labels)
	return row
}

// appendCandidateRows appends one row per next hop of a path: its own next
// hop, then each of its own equal-cost next hops. A next hop that is a member
// of the selected forwarding group is shown as that member.
func (b *showRIBRowBuilder) appendCandidateRows(entry *candidateEntry, path *candidatePath, selected bool, group *showRIBGroup) {
	b.targets = candidateTargets(b.targets[:0], path)
	for k := range b.targets {
		target := &b.targets[k]
		row := candidateRow(entry, path)
		row.NextHop = ribrows.Address(target.NextHop)
		row.Interface = ribrows.Text(target.Interface)
		row.Selected = selected
		if len(b.targets) > 1 {
			row.ECMPPaths = ribrows.MemberCount(len(b.targets))
			row.Attributes.OnLink = target.OnLink
			row.Attributes.Weight = target.Weight
		}
		if !path.Hidden {
			if j := group.match(path.Source, target, b.matched); j >= 0 {
				b.matched[j] = true
				row.Selected = true
				row.ECMPPaths = group.size()
				memberAttributes(&row, &group.members[j])
			}
		}
		b.rows = append(b.rows, row)
	}
}

// candidateTargets answers a path's next hops: its own, then each of its own
// equal-cost next hops that is not that one. A path that names only an
// equal-cost set has no next hop of its own to list.
func candidateTargets(targets []candidateNextHop, path *candidatePath) []candidateNextHop {
	primary := candidateNextHop{NextHop: path.NextHop, Interface: path.Interface, NextHopTableID: path.NextHopTableID}
	if namesATarget(primary.NextHop, primary.Interface, primary.NextHopTableID) {
		targets = append(targets, primary)
	} else if len(path.ECMP) == 0 {
		// A path with no next hop at all, such as a discard, still has its row.
		targets = append(targets, primary)
	}
	for _, hop := range path.ECMP {
		if hop.NextHop == primary.NextHop && hop.Interface == primary.Interface && hop.NextHopTableID == primary.NextHopTableID {
			continue
		}
		targets = append(targets, hop)
	}
	return targets
}

// unmatchedMemberRow is the row of a group member no candidate row showed. A
// member of the winner's protocol is one of the winner's own equal-cost next
// hops (BGP multipath, a static route's next-hop set), shown as the winner's
// row over that next hop. A member of another protocol is a candidate the scan
// did not list, the scan and the selected state being two reads: its row
// carries what the selected state holds, the winner's distance and metric
// being the group's.
func (b *showRIBRowBuilder) unmatchedMemberRow(entry *candidateEntry, best *candidatePath, winnerRow int, group *showRIBGroup, j int) showRIBRow {
	member := &group.members[j]
	var row showRIBRow
	if member.protocol == best.Source {
		row = b.rows[winnerRow]
	} else {
		row = showRIBRow{
			Prefix: entry.Prefix, Family: entry.Family, Protocol: member.protocol, Selected: true,
			Distance: ribrows.DistanceOf(best.Distance), Metric: uint64(best.Metric),
		}
		placeRow(&row, entry.TableID)
	}
	row.NextHop = ribrows.Address(member.NextHop)
	row.Interface = ribrows.Text(member.Interface)
	row.ECMPPaths = group.size()
	memberAttributes(&row, member)
	return row
}

// memberAttributes writes a group member's own forwarding metadata.
func memberAttributes(row *showRIBRow, member *forwardingPath) {
	row.Attributes.OnLink = member.OnLink
	row.Attributes.Weight = member.Weight
	row.Attributes.Labels = slices.Clone(member.Labels)
}

// placeRow writes the table a row sits in. The main table has a name, and any
// other table of the Loc-RIB has a number alone.
func placeRow(row *showRIBRow, table uint32) {
	row.TableID = table
	if table == networkinstance.DefaultTableID {
		row.Table = ribrows.Text(routingtable.MainTableName)
		return
	}
	row.Attributes.TableID = table
}

// candidateRow is the row of one path over its own next hop, before any join.
func candidateRow(entry *candidateEntry, path *candidatePath) showRIBRow {
	row := showRIBRow{
		Prefix:    entry.Prefix,
		Family:    entry.Family,
		Protocol:  path.Source,
		NextHop:   ribrows.Address(path.NextHop),
		Interface: ribrows.Text(path.Interface),
		// Distance is the distance the Loc-RIB resolved for the path
		// (locrib.Path.AdminDistance), an import chain's override included.
		Distance:  ribrows.DistanceOf(path.Distance),
		Metric:    uint64(path.Metric),
		RouteType: ribrows.Text(path.RouteType),
		Hidden:    path.Hidden,
		Attributes: showRIBRowAttributes{
			Instance: &path.Instance,
			Tag:      path.Tag,
			Level:    path.Level,
			HiddenBy: path.HiddenBy,
		},
	}
	placeRow(&row, entry.TableID)
	if path.Hidden {
		row.HiddenReason = hiddenReasonOf(path)
	}
	return row
}

// hiddenReasonOf names what hid a path: the attachment whose chain hid it
// ("rib import"), or the chain's role where no attachment is registered for it.
func hiddenReasonOf(path *candidatePath) ribrows.Text {
	if path.Chain != "" {
		return ribrows.Text(path.Chain)
	}
	return ribrows.Text(path.HiddenBy)
}
