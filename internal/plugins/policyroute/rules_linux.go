// Design: docs/architecture/policyroute/policy-routing.md -- netlink route and ip rule management

package policyroute

import (
	"errors"
	"fmt"
	"net"
	"reflect"

	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/core/iprule"
	"github.com/ze-software/ze/internal/core/rtproto"
)

type linuxRuleManager struct {
	handle *netlink.Handle
}

func newRuleManager() (*linuxRuleManager, error) {
	h, err := netlink.NewHandle(unix.NETLINK_ROUTE)
	if err != nil {
		return nil, fmt.Errorf("policyroute: netlink handle: %w", err)
	}
	return &linuxRuleManager{handle: h}, nil
}

func (rm *linuxRuleManager) close() {
	if rm.handle != nil {
		rm.handle.Close()
	}
}

func encodeIPRule(r ipRuleSpec) (*netlink.Rule, error) {
	rule, err := r.markRule().Rule()
	if err != nil {
		return nil, err
	}
	if r.IsV6 {
		rule.Family = unix.AF_INET6
	}
	return rule, nil
}

// applyIPRules installs the fwmark rules for each required address family. The
// base encoding, and why it starts from netlink.NewRule(), lives in
// internal/core/iprule (Mark.Rule).
func (rm *linuxRuleManager) applyIPRules(rules []ipRuleSpec) error {
	for _, r := range rules {
		rule, err := encodeIPRule(r)
		if err != nil {
			return fmt.Errorf("ip rule add (mark 0x%x table %d): %w", r.Mark, r.Table, err)
		}
		if err := rm.handle.RuleAdd(rule); err != nil {
			return fmt.Errorf("ip rule add (mark 0x%x table %d): %w", r.Mark, r.Table, err)
		}
	}
	return nil
}

func (rm *linuxRuleManager) removeIPRules(rules []ipRuleSpec) {
	for _, r := range rules {
		rule, err := encodeIPRule(r)
		if err != nil {
			// Cleanup is best-effort, but say so: a rule we could not encode
			// was never installed, so there is nothing to delete.
			logger().Warn("policyroute: skipping ip rule delete", "mark", r.Mark, "table", r.Table, "error", err)
			continue
		}
		_ = rm.handle.RuleDel(rule)
	}
}

// applyAutoRoutes makes each next hop the default route of its auto table. It
// replaces rather than adds, because the table can already hold one: an earlier
// process left it there, or the next hop of a policy changed and kept its table.
// Each route MUST carry a next hop.
func (rm *linuxRuleManager) applyAutoRoutes(routes []autoRouteSpec) error {
	for _, r := range routes {
		gw := r.NextHop.As4()
		route := &netlink.Route{
			Gw:       gw[:],
			Table:    int(r.Table),
			Protocol: rtproto.PolicyRoute,
		}
		if err := rm.handle.RouteReplace(route); err != nil {
			return fmt.Errorf("route replace (table %d via %s): %w", r.Table, r.NextHop, err)
		}
	}
	return nil
}

// removeAutoRoutes deletes the default route policy routing put in each table. A
// route with no next hop, as leftBehind answers it, matches whatever next hop
// the table's route has.
func (rm *linuxRuleManager) removeAutoRoutes(routes []autoRouteSpec) {
	for _, r := range routes {
		route := &netlink.Route{
			Dst:      &net.IPNet{IP: net.IPv4zero, Mask: net.CIDRMask(0, 32)},
			Table:    int(r.Table),
			Protocol: rtproto.PolicyRoute,
		}
		if r.NextHop.IsValid() {
			gw := r.NextHop.As4()
			route.Gw = gw[:]
		}
		_ = rm.handle.RouteDel(route)
	}
}

// ruleDumpAttempts bounds how often leftBehind asks for the rule list again. The
// kernel marks a dump interrupted when another program changed a rule under it,
// and an interrupted list can miss a rule.
const ruleDumpAttempts = 5

// leftBehind answers the ip rules and auto tables an earlier ze process left in
// the kernel, for the first install of this one to move from. A crash leaves
// them, and so does a stop under `flush-on-shutdown false`. Both lists are empty
// when nothing was left.
//
// The kernel refuses to add a rule it already holds, so an install that ignored
// them would fail. One that only tolerated them would keep a rule of the old
// configuration, whose mark the new one can give to another table.
func (rm *linuxRuleManager) leftBehind() (*translationResult, error) {
	var rules []netlink.Rule
	var err error
	for range ruleDumpAttempts {
		rules, err = rm.handle.RuleList(netlink.FAMILY_ALL)
		if !errors.Is(err, netlink.ErrDumpInterrupted) {
			break
		}
	}
	if err != nil {
		return nil, fmt.Errorf("list the ip rules an earlier run left: %w", err)
	}

	left := &translationResult{}
	tables := make(map[uint32]bool)
	for i := range rules {
		spec, ours := policyIPRule(&rules[i])
		if !ours {
			continue
		}
		left.IPRules = append(left.IPRules, spec)
		if !iprule.PolicyRouteAutoTables.Contains(spec.Table) {
			continue
		}
		if tables[spec.Table] {
			continue
		}
		tables[spec.Table] = true
		left.AutoRoutes = append(left.AutoRoutes, autoRouteSpec{Table: spec.Table})
	}
	return left, nil
}

// policyIPRule answers the spec a kernel rule was installed from, and false for
// a rule policy routing did not install. Ours is exactly what encodeIPRule
// builds for a mark in the range reserved for policy routing: a rule with any
// other selector is somebody else's, whatever its mark.
func policyIPRule(rule *netlink.Rule) (ipRuleSpec, bool) {
	if rule.Mark < fwmarkBase {
		return ipRuleSpec{}, false
	}
	if rule.Mark > fwmarkMax {
		return ipRuleSpec{}, false
	}
	if rule.Mask == nil {
		return ipRuleSpec{}, false
	}
	if rule.Table <= 0 {
		return ipRuleSpec{}, false
	}
	spec := ipRuleSpec{
		Priority: rule.Priority,
		Mark:     rule.Mark,
		Mask:     *rule.Mask,
		Table:    uint32(rule.Table),
		IsV6:     rule.Family == unix.AF_INET6,
	}
	built, err := encodeIPRule(spec)
	// refuse-by-default: guards leftBehind -- a rule this build cannot encode is not one it installed
	if err != nil {
		return ipRuleSpec{}, false
	}
	return spec, reflect.DeepEqual(rule, built)
}

func (rm *linuxRuleManager) removeAll(result *translationResult) {
	rm.removeIPRules(result.IPRules)
	rm.removeAutoRoutes(result.AutoRoutes)
}
