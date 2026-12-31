// Design: docs/architecture/fib/fib-depth-4-srv6.md -- VPP SRv6 policy and steering lifecycle.
// Related: srv6_state.go -- durable ownership and reconnect reconciliation.
// Related: tables.go -- the route table a VPP table holds, and a former main table.
// Related: fibvpp.go -- processEvent dispatches service routes to this backend.

package fibvpp

import (
	"errors"
	"fmt"
	"net/netip"
	"strings"
	"sync/atomic"

	"go.fd.io/govpp/api"
	"go.fd.io/govpp/binapi/ip_types"
	"go.fd.io/govpp/binapi/sr"
	"go.fd.io/govpp/binapi/sr_types"

	"github.com/ze-software/ze/internal/component/config/segmentrouting"
	"github.com/ze-software/ze/internal/core/bgp/routeaction"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	fixSetSRv6LocatorPrefix = "set segment-routing srv6 locator "
	fixSetSRv6LocatorSuffix = " prefix <ipv6-prefix>"
	fixSetFibVPPSRv6Locator = "set fib vpp srv6 locator <name>"
)

// srv6LocatorConfig is an immutable snapshot of the router's configured SRv6
// locators (from segment-routing/srv6) and fib-vpp's optional explicit locator
// selector (from fib/vpp/srv6/locator). Stored in an atomic.Pointer outside
// fibMu so live commits and rollbacks never block on VPP reconnects.
// Safe for concurrent use.
type srv6LocatorConfig struct {
	locators segmentrouting.LocatorSet
	selector string
}

// srv6LocatorError is the refusal to allocate a local SRv6 binding SID when no
// active locator can be resolved or the active locator prefix is exhausted.
// problem is its first line and fix is the exact remediation command, so the
// fib-vpp-srv6 doctor finding carries one clean fix without duplicating "fix:".
type srv6LocatorError struct {
	error
	problem string
	fix     string
}

func (e *srv6LocatorError) Unwrap() error { return e.error }

func newSRv6LocatorError(problem, why, fix string) *srv6LocatorError {
	return &srv6LocatorError{
		error:   opererr.New(problem, why, fix),
		problem: problem,
		fix:     fix,
	}
}

// resolveActiveLocator selects the one local SRv6 locator fib-vpp uses to
// allocate local binding SIDs, failing closed with *srv6LocatorError when no
// locator is configured, when multiple locators exist without an explicit
// fib vpp srv6 locator selector, or when the explicit selector names no
// configured locator.
func (cfg srv6LocatorConfig) resolveActiveLocator() (segmentrouting.Locator, error) {
	if cfg.selector != "" {
		if loc, ok := cfg.locators.Lookup(cfg.selector); ok {
			return loc, nil
		}
		if cfg.locators.Len() == 0 {
			var problem, fix textbuf.Buffer
			problem.Str("fib vpp srv6 locator ").Str(cfg.selector).
				Str(" is not configured under segment-routing srv6 locator")
			fix.Str(fixSetSRv6LocatorPrefix).Str(cfg.selector).Str(fixSetSRv6LocatorSuffix)
			return segmentrouting.Locator{}, newSRv6LocatorError(
				problem.String(),
				"VPP SRv6 service policies require a configured local locator prefix to allocate local binding SIDs",
				fix.String(),
			)
		}
		names := strings.Join(cfg.locators.Names(), ", ")
		var problem textbuf.Buffer
		problem.Str("fib vpp srv6 locator ").Str(cfg.selector).
			Str(" does not match any configured locator (").Str(names).Byte(')')
		return segmentrouting.Locator{}, newSRv6LocatorError(
			problem.String(),
			"fib vpp srv6 locator must name one of the configured segment-routing srv6 locators",
			fixSetFibVPPSRv6Locator,
		)
	}

	switch cfg.locators.Len() {
	case 0:
		return segmentrouting.Locator{}, newSRv6LocatorError(
			"no SRv6 locator is configured under segment-routing srv6 locator",
			"VPP SRv6 service policies require a configured local locator prefix to allocate local binding SIDs",
			fixSetSRv6LocatorPrefix+"<name>"+fixSetSRv6LocatorSuffix,
		)
	case 1:
		loc, _ := cfg.locators.Single()
		return loc, nil
	default:
		names := strings.Join(cfg.locators.Names(), ", ")
		var problem textbuf.Buffer
		problem.Str("multiple SRv6 locators are configured (").Str(names).
			Str(") and fib vpp srv6 locator is unset")
		return segmentrouting.Locator{}, newSRv6LocatorError(
			problem.String(),
			"fib-vpp does not pick an arbitrary locator when more than one segment-routing srv6 locator is defined",
			fixSetFibVPPSRv6Locator,
		)
	}
}

// srv6Backend extends fibVPP with SRv6 SR steering operations.
type srv6Backend interface {
	addSRv6Steer(prefix netip.Prefix, sid netip.Addr, tableID uint32) error
	delSRv6Steer(prefix netip.Prefix, tableID uint32) error
}

// processSRv6Change handles a single best-change entry with SRv6 SID, under the
// contract of applyChange. Caller MUST hold f.mu.
func (f *fibVPP) processSRv6Change(c *vppChange) error {
	if f.srv6Backend == nil {
		logger().Warn("fib-vpp: SRv6 change but no SRv6 backend configured", "prefix", c.Prefix, "code", codeSRv6Refused)
		return errNoSRv6Backend
	}
	key := c.key()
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
		delete(f.srv6Refusals, key)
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
			if !isNoSuchFIB(err) {
				return err
			}
			logger().Info("fib-vpp: ignoring NO_SUCH_FIB on SRv6 IP fallback withdrawal; table already removed",
				"prefix", key.prefix, "table", key.table)
		}
	}
	if f.mplsInstalled[key] {
		if f.mplsBackend == nil {
			return errors.New("SRv6 cleanup requires the previous MPLS backend")
		}
		if err := f.mplsBackend.delMPLSRoute(key.prefix, key.table); err != nil {
			if !isNoSuchFIB(err) {
				return err
			}
			logger().Info("fib-vpp: ignoring NO_SUCH_FIB on SRv6 MPLS fallback withdrawal; table already removed",
				"prefix", key.prefix, "table", key.table)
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
// for the route c is about.
func (f *fibVPP) hasSRv6Route(c *vppChange) bool {
	key := c.key()
	if backend, durable := f.srv6Backend.(*govppSRv6Backend); durable {
		if backend.fallbacks[key] != nil {
			return true
		}
	}
	return f.srv6Installed[key]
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
	locators  *atomic.Pointer[srv6LocatorConfig]
	ready     bool
	policies  map[netip.Addr]*srv6Policy
	bySID     map[netip.Addr]*srv6Policy
	routes    map[srv6RouteKey]*srv6Route
	fallbacks map[srv6RouteKey]*srv6Fallback
	// formerMain holds the prefixes whose main-table route has a record in
	// another VPP table than tableID (removeFormerMain).
	formerMain map[netip.Prefix]bool
}

func newGovppSRv6Backend(ch api.Channel, tableID uint32, store srv6StateStore, locators *atomic.Pointer[srv6LocatorConfig]) *govppSRv6Backend {
	return &govppSRv6Backend{ch: ch, tableID: tableID, store: store, locators: locators}
}

func (b *govppSRv6Backend) currentLocatorConfig() srv6LocatorConfig {
	if b.locators == nil {
		return srv6LocatorConfig{}
	}
	cfg := b.locators.Load()
	if cfg == nil {
		return srv6LocatorConfig{}
	}
	return *cfg
}

func (b *govppSRv6Backend) resolveActiveLocator() (segmentrouting.Locator, error) {
	return b.currentLocatorConfig().resolveActiveLocator()
}

// activePolicyForSID returns a confirmed owned policy for sid in b.tableID
// whose BSID lies inside active.Prefix(), if one exists. When live reload
// returned to a locator whose policy is still live in b.policies, it re-indexes
// that policy into b.bySID rather than creating a duplicate inside active.
func (b *govppSRv6Backend) activePolicyForSID(sid netip.Addr, active segmentrouting.Locator) *srv6Policy {
	prefix := active.Prefix()
	if policy := b.bySID[sid]; policy != nil {
		if policy.Table == b.tableID && prefix.Contains(policy.BSID) {
			return policy
		}
	}
	for bsid, policy := range b.policies {
		if !policy.Confirmed {
			continue
		}
		if policy.SID != sid {
			continue
		}
		if policy.Table != b.tableID {
			continue
		}
		if !prefix.Contains(bsid) {
			continue
		}
		b.bySID[sid] = policy
		return policy
	}
	return nil
}

// steeringMatchesCurrent reports whether previous already points to an active
// policy for sid in b.tableID. When an active locator is resolvable and does
// not contain previous.Current, it returns false so addSRv6Steer performs
// make-before-break migration onto the active locator.
func (b *govppSRv6Backend) steeringMatchesCurrent(previous *srv6Route, sid netip.Addr) bool {
	if previous == nil {
		return false
	}
	policy := b.policies[previous.Current]
	if policy == nil {
		return false
	}
	if policy.SID != sid {
		return false
	}
	if policy.Table != b.tableID {
		return false
	}
	active, err := b.resolveActiveLocator()
	// refuse-by-default: guards addSRv6Steer -- with no active locator resolved, keep confirmed forwarding instead of migrating
	if err != nil {
		return true
	}
	return active.Prefix().Contains(previous.Current)
}

// allocateBSID deterministically assigns the first free local binding SID
// inside loc.Prefix() starting at host offset 1 (reserving host offset 0),
// skipping sid, any owned policy in b.policies, and any live VPP policy in
// live. Scanning with netip.Addr.Next() handles all /16../126 prefixes without
// uint64 overflow and detects exact exhaustion before any durable write or VPP
// RPC.
func (b *govppSRv6Backend) allocateBSID(loc segmentrouting.Locator, sid netip.Addr, live map[ip_types.IP6Address]*sr.SrPoliciesDetails) (netip.Addr, error) {
	prefix := loc.Prefix()
	for candidate := prefix.Addr().Next(); candidate.IsValid() && prefix.Contains(candidate); candidate = candidate.Next() {
		if candidate == sid {
			continue
		}
		if b.policies[candidate] != nil {
			continue
		}
		if live[toIP6Address(candidate)] != nil {
			continue
		}
		return candidate, nil
	}
	var problem, fix textbuf.Buffer
	problem.Str("SRv6 locator ").Str(loc.Name()).Str(" (").Str(prefix.String()).
		Str(") has no free local binding SIDs")
	fix.Str(fixSetSRv6LocatorPrefix).Str(loc.Name()).Str(fixSetSRv6LocatorSuffix)
	return netip.Addr{}, newSRv6LocatorError(
		problem.String(),
		"every usable non-zero host address in the active locator prefix is occupied by an active policy or matches the remote Service SID",
		fix.String(),
	)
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
	if b.steeringMatchesCurrent(previous, sid) {
		return b.takeOverSteering(previous, routeTable)
	}
	if err := b.requireTable(key); err != nil {
		return err
	}
	if err := b.reserveState(b.steeringGrowth(key, sid)); err != nil {
		return err
	}
	policy, err := b.acquirePolicy(sid)
	if err != nil {
		if _, isLocator := errors.AsType[*srv6LocatorError](err); isLocator {
			return err
		}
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
// The table of key is a VPP table, so 0 is VPP table 0, which always exists and
// is not asked for.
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
		if key.table == b.tableID {
			return err
		}
		exists, tableErr := hasIPTable(b.ch, key.table)
		if tableErr != nil {
			return err
		}
		if exists {
			return err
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
	pending := *route
	pending.Pending = true
	if err := b.saveRoute(&pending); err != nil {
		return err
	}
	if err := b.steer(route, netip.Addr{}, true); err != nil {
		if !isNoSuchFIB(err) {
			return b.recoverError(err)
		}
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
	err := b.ch.SendRequest(req).ReceiveReply(reply)
	if err == nil {
		err = api.RetvalToVPPApiError(reply.Retval)
	}
	if err != nil {
		return fmt.Errorf("sr steering: %w", err)
	}
	return nil
}

// RFC 9252 Section 1: "The ingress PE encapsulates the payload in an outer IPv6
// header where the destination address is the SRv6 Service SID provided by the
// egress PE.".
func (b *govppSRv6Backend) acquirePolicy(sid netip.Addr) (*srv6Policy, error) {
	active, err := b.resolveActiveLocator()
	if err != nil {
		return nil, err
	}
	if policy := b.activePolicyForSID(sid, active); policy != nil {
		live, err := b.dumpPolicies()
		if err != nil {
			return nil, err
		}
		if actual, ok := live[toIP6Address(policy.BSID)]; !ok || !sameSRv6Policy(policy, actual) {
			return nil, fmt.Errorf("owned SRv6 policy %s changed before reuse", policy.BSID)
		}
		return policy, nil
	}
	live, err := b.dumpPolicies()
	if err != nil {
		return nil, err
	}
	bsid, err := b.allocateBSID(active, sid, live)
	if err != nil {
		return nil, err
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
	err = b.ch.SendRequest(req).ReceiveReply(reply)
	if err == nil {
		err = api.RetvalToVPPApiError(reply.Retval)
	}
	if refusal, refused := errors.AsType[api.VPPApiError](err); refused {
		// VPP refused creation; this record MUST NOT authorize later adoption
		// of a colliding foreign policy, even when its contents happen to match.
		return nil, errors.Join(fmt.Errorf("sr policy add retval=%d: %w", int32(refusal), err),
			b.store.RemoveKey(srv6PolicyStateKey(bsid)))
	}
	if err != nil {
		return nil, fmt.Errorf("sr policy add: %w", err)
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
