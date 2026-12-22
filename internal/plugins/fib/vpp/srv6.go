// Design: docs/architecture/fib/fib-depth-4-srv6.md -- VPP SRv6 policy and steering lifecycle.
// Related: srv6_state.go -- durable ownership and reconnect reconciliation.
// Related: tables.go -- the route table a VPP table holds, and a former main table.
// Related: fibvpp.go -- processEvent dispatches service routes to this backend.

package fibvpp

import (
	"crypto/rand"
	"errors"
	"fmt"
	"net/netip"

	"go.fd.io/govpp/api"
	"go.fd.io/govpp/binapi/ip_types"
	"go.fd.io/govpp/binapi/sr"
	"go.fd.io/govpp/binapi/sr_types"

	"github.com/ze-software/ze/internal/core/bgp/routeaction"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// srv6Backend extends fibVPP with SRv6 SR steering operations.
type srv6Backend interface {
	addSRv6Steer(prefix netip.Prefix, sid netip.Addr, tableID uint32) error
	delSRv6Steer(prefix netip.Prefix, tableID uint32) error
}

// processSRv6Change handles a single best-change entry with SRv6 SID, under the
// contract of applyChange. Caller MUST hold f.mu.
func (f *fibVPP) processSRv6Change(c *vppChange) error {
	if f.srv6Backend == nil {
		logger().Warn("fib-vpp: SRv6 change but no SRv6 backend configured", "prefix", c.Prefix)
		return errNoSRv6Backend
	}
	key, err := f.withdrawalKey(c)
	if err != nil {
		f.recordSRv6RefusalLocked(c.key(), c.SRv6SID, err)
		logger().Error("fib-vpp: SRv6 table selection failed", "prefix", c.Prefix, "error", err, "code", codeSRv6Refused)
		return err
	}
	defer f.syncSRv6Route(key)
	switch c.Action.Verb() {
	case routeaction.VerbInstall, routeaction.VerbReplace:
		if !c.SRv6SID.IsValid() {
			// Program the replacement before removing SR forwarding. A failed
			// replacement MUST leave the previous steering intact.
			if err := f.replaceSRv6WithIP(c, key); err != nil {
				f.recordSRv6RefusalLocked(key, c.SRv6SID, err)
				logger().Error("fib-vpp: SRv6 to IP replacement failed", "prefix", key.prefix, "table", key.table, "error", err, "code", codeSRv6Refused)
				return err
			}
			if err := f.srv6Backend.delSRv6Steer(key.prefix, key.table); err != nil {
				f.recordSRv6RefusalLocked(key, c.SRv6SID, err)
				logger().Error("fib-vpp: SRv6 to IP cleanup failed", "prefix", key.prefix, "table", key.table, "error", err, "code", codeSRv6Refused)
				return err
			}
			delete(f.srv6Installed, key)
			delete(f.srv6Refusals, key)
			return nil
		}
		if err := f.checkpointSRv6Fallback(key, c.SRv6SID); err != nil {
			f.recordSRv6RefusalLocked(key, c.SRv6SID, err)
			logger().Error("fib-vpp: IP to SRv6 ownership checkpoint failed", "prefix", key.prefix, "table", key.table, "sid", c.SRv6SID, "error", err, "code", codeSRv6Refused)
			return err
		}
		if err := f.srv6Backend.addSRv6Steer(key.prefix, c.SRv6SID, key.table); err != nil {
			f.recordSRv6RefusalLocked(key, c.SRv6SID, err)
			logger().Error("fib-vpp: SRv6 steer failed", "prefix", c.Prefix, "table", key.table, "sid", c.SRv6SID, "error", err, "code", codeSRv6Refused)
			return err
		}
		f.srv6Installed[key] = true
		if err := f.removeSRv6Fallback(key); err != nil {
			f.recordSRv6RefusalLocked(key, c.SRv6SID, err)
			logger().Error("fib-vpp: replaced IP cleanup failed", "prefix", key.prefix, "table", key.table, "sid", c.SRv6SID, "error", err, "code", codeSRv6Refused)
			return err
		}
		delete(f.srv6Refusals, key)
		if m := fibVPPMetricsPtr.Load(); m != nil {
			m.routeInstalls.Inc()
		}
		return nil
	case routeaction.VerbRemove:
		if err := f.removeSRv6Fallback(key); err != nil {
			f.recordSRv6RefusalLocked(key, c.SRv6SID, err)
			logger().Error("fib-vpp: withdrawal IP cleanup failed", "prefix", key.prefix, "table", key.table, "error", err, "code", codeSRv6Refused)
			return err
		}
		if err := f.srv6Backend.delSRv6Steer(key.prefix, key.table); err != nil {
			f.recordSRv6RefusalLocked(key, c.SRv6SID, err)
			logger().Error("fib-vpp: SRv6 steer del failed", "prefix", c.Prefix, "table", key.table, "error", err, "code", codeSRv6Refused)
			return err
		}
		delete(f.srv6Installed, key)
		f.clearSRv6RefusalOnWithdrawLocked(c.tableNamed, key)
		if m := fibVPPMetricsPtr.Load(); m != nil {
			m.routeRemovals.Inc()
		}
		return nil
	case routeaction.VerbSkip:
		// Unspecified and unknown actions do not change SRv6 forwarding.
		return errActionUnknown
	default:
		panic("BUG: invalid normalized route verb")
	}
}

// replaceSRv6WithIP MUST install ordinary forwarding before steering is
// removed. A labeled route and an IP route both go in the table of key. Labeled
// equal-cost paths are an IP route here: the push carries one path only.
func (f *fibVPP) replaceSRv6WithIP(c *vppChange, key srv6RouteKey) error {
	if c.singlePathPush() {
		if f.mplsBackend == nil {
			return errors.New("SRv6 replacement requires an MPLS backend")
		}
		var old *srv6Fallback
		if err := f.beginSRv6Fallback(c, key, &old); err != nil {
			return err
		}
		push := changeToLabeledPush(c)
		push.prefix = key.prefix
		if err := f.finishSRv6Fallback(key, old, f.mplsBackend.addMPLSRoute(push)); err != nil {
			return err
		}
		f.mplsInstalled[key] = true
		delete(f.installed, key)
		return nil
	}
	var old *srv6Fallback
	if err := f.beginSRv6Fallback(c, key, &old); err != nil {
		return err
	}
	route := changeToRichRoute(c)
	route.Prefix = key.prefix
	if err := f.finishSRv6Fallback(key, old, f.backend.replaceRichRoute(route)); err != nil {
		return err
	}
	f.installed[key] = installedRoute{nextHop: c.NextHop.String()}
	delete(f.mplsInstalled, key)
	return nil
}

// removeSRv6Fallback removes an older ordinary route hidden by SR steering.
// A withdrawal MUST remove it before removing steering, or stale IP forwarding
// would become visible again after the service route leaves.
func (f *fibVPP) removeSRv6Fallback(key srv6RouteKey) error {
	if _, found := f.installed[key]; found {
		if err := f.backend.delRichRoute(key.prefix, key.table); err != nil {
			return err
		}
	}
	if f.mplsInstalled[key] {
		if f.mplsBackend == nil {
			return errors.New("SRv6 cleanup requires the previous MPLS backend")
		}
		if err := f.mplsBackend.delMPLSRoute(key.prefix, key.table); err != nil {
			return err
		}
	}
	if backend, ok := f.srv6Backend.(*govppSRv6Backend); ok {
		if err := backend.removeFallback(key); err != nil {
			return err
		}
	}
	// Keep cleanup ownership until durable removal succeeds as well.
	delete(f.installed, key)
	delete(f.mplsInstalled, key)
	return nil
}

// hasSRv6Route reports whether this writer holds steering, or a fallback record,
// for the route c is about. A withdrawal that named no table matches the prefix
// in any table, and withdrawalKey then selects one.
func (f *fibVPP) hasSRv6Route(c *vppChange) bool {
	want := c.key()
	backend, durable := f.srv6Backend.(*govppSRv6Backend)
	if !c.searchesTable() {
		if durable && backend.fallbacks[want] != nil {
			return true
		}
		return f.srv6Installed[want]
	}
	if durable {
		for key := range backend.fallbacks {
			if key.prefix == want.prefix {
				return true
			}
		}
	}
	for key := range f.srv6Installed {
		if key.prefix == want.prefix {
			return true
		}
	}
	return false
}

// withdrawalKey answers the route c is about: the one of its prefix and VPP
// table, unless c is a withdrawal that named no table. For that one, a unique
// retained prefix gives the table; multiple tables are ambiguous and MUST NOT
// be guessed.
func (f *fibVPP) withdrawalKey(c *vppChange) (srv6RouteKey, error) {
	key, prefix := c.key(), c.Prefix
	if !c.searchesTable() {
		return key, nil
	}
	found := false
	for owned := range f.srv6Installed {
		if owned.prefix != key.prefix {
			continue
		}
		if found && owned != key {
			return key, fmt.Errorf("SRv6 prefix %s is installed in multiple tables; table is required", prefix)
		}
		key, found = owned, true
	}
	for owned := range f.installed {
		if owned.prefix != key.prefix {
			continue
		}
		if found && owned != key {
			return key, fmt.Errorf("VPP prefix %s is installed in multiple tables; table is required", prefix)
		}
		key, found = owned, true
	}
	if backend, ok := f.srv6Backend.(*govppSRv6Backend); ok {
		for owned := range backend.fallbacks {
			if owned.prefix != key.prefix {
				continue
			}
			if found && owned != key {
				return key, fmt.Errorf("VPP prefix %s is installed in multiple tables; table is required", prefix)
			}
			key, found = owned, true
		}
	}
	return key, nil
}

// restoreSRv6 imports durable-owned steering into the real consumer so a
// post-restart withdrawal without a SID reaches the same policy lifecycle.
func (f *fibVPP) restoreSRv6() error {
	backend, ok := f.srv6Backend.(*govppSRv6Backend)
	if !ok {
		return nil
	}
	if backend.ready {
		return nil
	}
	if err := backend.restore(); err != nil {
		return err
	}
	clear(f.srv6Installed)
	for key := range backend.routes {
		f.srv6Installed[key] = true
	}
	for key, fallback := range backend.fallbacks {
		if fallback.MPLS {
			f.mplsInstalled[key] = true
		} else {
			f.installed[key] = installedRoute{nextHop: fallback.NextHop}
		}
	}
	return nil
}

func (f *fibVPP) syncSRv6Route(key srv6RouteKey) {
	backend, ok := f.srv6Backend.(*govppSRv6Backend)
	if !ok {
		return
	}
	if !backend.ready {
		return
	}
	if backend.routes[key] != nil {
		f.srv6Installed[key] = true
	} else {
		delete(f.srv6Installed, key)
	}
}

// govppSRv6Backend owns policies and steering through durable state records.
// Not safe for concurrent use: callers MUST serialize operations with f.mu.
// A policy MUST outlive every steering reference; delSRv6Steer releases the
// policy only after its last steering entry has been removed.
type govppSRv6Backend struct {
	ch api.Channel
	// tableID is the VPP table of the main route table. Every new policy looks
	// its outer IPv6 header up there, whatever table it is steered from.
	tableID   uint32
	store     srv6StateStore
	ready     bool
	policies  map[netip.Addr]*srv6Policy
	bySID     map[netip.Addr]*srv6Policy
	routes    map[srv6RouteKey]*srv6Route
	fallbacks map[srv6RouteKey]*srv6Fallback
	// formerMain holds the prefixes whose main-table route has a record in
	// another VPP table than tableID (removeFormerMain).
	formerMain map[netip.Prefix]bool
}

func newGovppSRv6Backend(ch api.Channel, tableID uint32, store srv6StateStore) *govppSRv6Backend {
	return &govppSRv6Backend{ch: ch, tableID: tableID, store: store}
}

// addSRv6Steer steers prefix in VPP table tableID. It MUST acquire a policy
// before installing a steering reference.
// RFC 9252 Section 1: "The ingress PE encapsulates the payload in an outer IPv6
// header where the destination address is the SRv6 Service SID provided by the
// egress PE.".
func (b *govppSRv6Backend) addSRv6Steer(prefix netip.Prefix, sid netip.Addr, tableID uint32) error {
	if !prefix.IsValid() {
		return errors.New("SRv6 steering requires a valid prefix")
	}
	if !sid.Is6() {
		return errors.New("SRv6 service SID must be IPv6")
	}
	if sid.Is4In6() {
		return errors.New("SRv6 service SID must not be IPv4-mapped")
	}
	if !sid.IsGlobalUnicast() {
		return errors.New("SRv6 service SID must be unicast")
	}
	if sid.Zone() != "" {
		return errors.New("SRv6 service SID must not have a zone")
	}
	if err := b.restore(); err != nil {
		return err
	}
	key := srv6RouteKey{prefix: prefix.Masked(), table: tableID}
	routeTable := routeTableOf(tableID, b.tableID)
	previous := b.routes[key]
	if err := b.checkSteeringOwner(key, previous); err != nil {
		return err
	}
	if previous != nil {
		if b.policies[previous.Current].SID == sid && b.policies[previous.Current].Table == b.tableID {
			return b.takeOverSteering(previous, routeTable)
		}
	}
	if err := b.requireTable(key); err != nil {
		return err
	}
	if err := b.reserveState(b.steeringGrowth(key, sid)); err != nil {
		return err
	}
	policy, err := b.acquirePolicy(sid)
	if err != nil {
		return b.recoverError(err)
	}
	next := srv6Route{Prefix: key.prefix, Table: key.table, RouteTable: routeTable, Next: policy.BSID, Pending: true}
	if previous != nil {
		next.Current = previous.Current
	}
	if err := b.saveRoute(&next); err != nil {
		return b.recoverError(err)
	}
	if err := b.steer(&next, policy.BSID, false); err != nil {
		return b.recoverError(err)
	}
	next.Current, next.Next, next.Pending = policy.BSID, netip.Addr{}, false
	if err := b.saveRoute(&next); err != nil {
		return b.recoverError(err)
	}
	b.routes[key] = &next
	policy.refs++
	if previous != nil {
		old := b.policies[previous.Current]
		old.refs--
		if err := b.releasePolicy(old); err != nil {
			return b.recoverError(err)
		}
	}
	return nil
}

// takeOverSteering records routeTable as the owner of steering VPP already
// holds as the new route wants it. VPP is sent nothing. Without the record, a
// later clean-up for the previous owner would remove the new owner's steering.
func (b *govppSRv6Backend) takeOverSteering(route *srv6Route, routeTable uint32) error {
	if recordedRouteTable(route.RouteTable) == routeTable {
		return nil
	}
	next := *route
	next.RouteTable = routeTable
	if err := b.saveRoute(&next); err != nil {
		return b.recoverError(err)
	}
	*route = next
	return nil
}

// requireTable refuses to steer into a table VPP does not hold for the
// prefix's family. VPP does not check: it uses the failed lookup as an index.
// VPP always holds table 0, so that one is not asked for.
func (b *govppSRv6Backend) requireTable(key srv6RouteKey) error {
	if key.table == 0 {
		return nil
	}
	tables, err := listIPTables(b.ch)
	if err != nil {
		return err
	}
	isIP6 := key.prefix.Addr().Is6()
	for i := range tables {
		if tables[i].TableID == key.table && tables[i].IsIP6 == isIP6 {
			return nil
		}
	}
	family, create := "IPv4", "ip table add "
	if isIP6 {
		family, create = "IPv6", "ip6 table add "
	}
	// String empties its buffer, so each text is read once.
	var problemText, createText, fixText textbuf.Buffer
	problem := problemText.Str("VPP holds no ").Str(family).Str(" table ").Uint32(key.table).String()
	command := createText.Str("vppctl ").Str(create).Uint32(key.table).String()
	fix := fixText.Str("run '").Str(command).Str("', then restart Ze to program the route again").String()
	return &missingTableError{problem: problem, create: command, error: opererr.New(problem,
		"VPP does not check the table of an SRv6 steering request, so a missing one can crash it", fix)}
}

// missingTableError is the refusal to steer into a table VPP does not hold.
// problem is its first line and create the command that makes the table, both
// for the doctor finding, which words its own fix.
type missingTableError struct {
	error
	problem string
	create  string
}

func (e *missingTableError) Unwrap() error { return e.error }

// delSRv6Steer removes the steering of prefix from exactly tableID. It MUST
// remove steering before releasing the last policy reference.
// Unknown routes are not ours to delete, even if another writer uses the prefix.
func (b *govppSRv6Backend) delSRv6Steer(prefix netip.Prefix, tableID uint32) error {
	if err := b.restore(); err != nil {
		return err
	}
	key := srv6RouteKey{prefix: prefix.Masked(), table: tableID}
	route := b.routes[key]
	if route == nil {
		return nil
	}
	if err := b.checkSteeringOwner(key, route); err != nil {
		return err
	}
	pending := *route
	pending.Pending = true
	if err := b.saveRoute(&pending); err != nil {
		return err
	}
	if err := b.steer(route, netip.Addr{}, true); err != nil {
		return b.recoverError(err)
	}
	if err := b.store.RemoveKey(srv6RouteStateKey(key)); err != nil {
		return b.recoverError(fmt.Errorf("remove SRv6 steering state: %w", err))
	}
	delete(b.routes, key)
	policy := b.policies[route.Current]
	policy.refs--
	if err := b.releasePolicy(policy); err != nil {
		return b.recoverError(err)
	}
	return nil
}

func (b *govppSRv6Backend) steer(route *srv6Route, bsid netip.Addr, remove bool) error {
	req := &sr.SrSteeringAddDel{
		IsDel: remove, TableID: route.Table, Prefix: toVPPPrefix(route.Prefix),
		TrafficType: steerTypeForPrefix(route.Prefix),
	}
	if bsid.IsValid() {
		req.BsidAddr = toIP6Address(bsid)
	}
	reply := &sr.SrSteeringAddDelReply{}
	if err := b.ch.SendRequest(req).ReceiveReply(reply); err != nil {
		return fmt.Errorf("sr steering: %w", err)
	}
	if reply.Retval != 0 {
		return fmt.Errorf("sr steering retval=%d", reply.Retval)
	}
	return nil
}

// RFC 9252 Section 1: "The ingress PE encapsulates the payload in an outer IPv6
// header where the destination address is the SRv6 Service SID provided by the
// egress PE.".
func (b *govppSRv6Backend) acquirePolicy(sid netip.Addr) (*srv6Policy, error) {
	if policy := b.bySID[sid]; policy != nil {
		live, err := b.dumpPolicies()
		if err != nil {
			return nil, err
		}
		if actual, ok := live[toIP6Address(policy.BSID)]; !ok || !sameSRv6Policy(policy, actual) {
			return nil, fmt.Errorf("owned SRv6 policy %s changed before reuse", policy.BSID)
		}
		return policy, nil
	}
	var address [16]byte
	if _, err := rand.Read(address[:]); err != nil {
		return nil, fmt.Errorf("allocate SRv6 binding SID: %w", err)
	}
	address[0] = 0xfd
	bsid := netip.AddrFrom16(address)
	if bsid == sid {
		return nil, errors.New("SRv6 binding SID collided with service SID")
	}
	if b.policies[bsid] != nil {
		return nil, errors.New("SRv6 binding SID collided with an owned policy")
	}
	policy := &srv6Policy{BSID: bsid, SID: sid, Table: b.tableID}
	// A durable planned record MUST precede the API mutation. Only a successful
	// add followed by durable acknowledgement grants confirmed ownership.
	if err := b.savePolicy(policy); err != nil {
		return nil, err
	}
	req := &sr.SrPolicyAdd{
		BsidAddr: toIP6Address(bsid), Weight: 1, IsEncap: true, FibTable: b.tableID,
		Sids: sr.Srv6SidList{NumSids: 1, Weight: 1},
	}
	req.Sids.Sids[0] = toIP6Address(sid)
	reply := &sr.SrPolicyAddReply{}
	if err := b.ch.SendRequest(req).ReceiveReply(reply); err != nil {
		return nil, fmt.Errorf("sr policy add: %w", err)
	}
	if reply.Retval != 0 {
		// VPP refused creation; this record MUST NOT authorize later adoption
		// of a colliding foreign policy, even when its contents happen to match.
		err := b.store.RemoveKey(srv6PolicyStateKey(bsid))
		return nil, errors.Join(fmt.Errorf("sr policy add retval=%d", reply.Retval), err)
	}
	policy.Confirmed = true
	if err := b.savePolicy(policy); err != nil {
		return nil, err
	}
	b.policies[bsid], b.bySID[sid] = policy, policy
	return policy, nil
}

func (b *govppSRv6Backend) releasePolicy(policy *srv6Policy) error {
	if policy.refs != 0 {
		return nil
	}
	live, err := b.dumpPolicies()
	if err != nil {
		return err
	}
	if current := live[toIP6Address(policy.BSID)]; current != nil {
		if !sameSRv6Policy(policy, current) {
			return fmt.Errorf("SRv6 policy %s changed before cleanup", policy.BSID)
		}
	}
	routes, err := b.dumpRoutes()
	if err != nil {
		return err
	}
	for _, bsid := range routes {
		if bsid == policy.BSID {
			return fmt.Errorf("SRv6 policy %s still has live steering references", bsid)
		}
	}
	reply := &sr.SrPolicyDelReply{}
	req := &sr.SrPolicyDel{BsidAddr: toIP6Address(policy.BSID)}
	if err := b.ch.SendRequest(req).ReceiveReply(reply); err != nil {
		return fmt.Errorf("sr policy delete: %w", err)
	}
	if reply.Retval != 0 {
		return fmt.Errorf("sr policy delete retval=%d", reply.Retval)
	}
	if err := b.store.RemoveKey(srv6PolicyStateKey(policy.BSID)); err != nil {
		return fmt.Errorf("remove SRv6 policy state: %w", err)
	}
	delete(b.policies, policy.BSID)
	if b.bySID[policy.SID] == policy {
		delete(b.bySID, policy.SID)
	}
	return nil
}

// recoverError resolves ambiguous API outcomes before any cleanup. In
// particular, a lost successful replacement reply MUST NOT delete its policy.
func (b *govppSRv6Backend) recoverError(err error) error {
	b.ready = false
	return errors.Join(err, b.restore())
}

// checkSteeringOwner uses a live dump because the VPP API has no conditional
// steering replace/delete. Other writers MUST serialize their own changes with
// Ze; a concurrent CLI mutation cannot be made atomic by this API.
func (b *govppSRv6Backend) checkSteeringOwner(key srv6RouteKey, owned *srv6Route) error {
	routes, err := b.dumpRoutes()
	if err != nil {
		return err
	}
	actual := routes[key]
	if owned == nil {
		if actual.IsValid() {
			return fmt.Errorf("SRv6 prefix %s table %d is owned by another writer", key.prefix, key.table)
		}
		return nil
	}
	if actual != owned.Current {
		return fmt.Errorf("SRv6 prefix %s table %d changed outside Ze", key.prefix, key.table)
	}
	policies, err := b.dumpPolicies()
	if err != nil {
		return err
	}
	current := policies[toIP6Address(owned.Current)]
	if current == nil {
		return fmt.Errorf("SRv6 policy %s disappeared outside Ze", owned.Current)
	}
	if !sameSRv6Policy(b.policies[owned.Current], current) {
		return fmt.Errorf("SRv6 policy %s changed outside Ze", owned.Current)
	}
	return nil
}

func steerTypeForPrefix(prefix netip.Prefix) sr_types.SrSteer {
	if prefix.Addr().Is6() {
		return sr_types.SR_STEER_API_IPV6
	}
	return sr_types.SR_STEER_API_IPV4
}

func toIP6Address(addr netip.Addr) ip_types.IP6Address {
	a16 := addr.As16()
	var ip6 ip_types.IP6Address
	copy(ip6[:], a16[:])
	return ip6
}
