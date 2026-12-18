// Design: docs/architecture/policyroute/policy-routing.md -- a reinstall moves ip rules by difference
// Related: register.go -- applyPolicies, the only caller
// Related: rules_linux.go -- linuxRuleManager, the kernel implementation of ruleInstaller

package policyroute

import (
	"errors"
	"fmt"
	"reflect"
	"slices"
)

// ruleInstaller is the part of the rule manager replaceRules drives. The
// kernel manager implements it (rules_linux.go); a test records the calls.
type ruleInstaller interface {
	applyAutoRoutes(routes []autoRouteSpec) error
	applyIPRules(rules []ipRuleSpec) error
	removeIPRules(rules []ipRuleSpec)
	removeAutoRoutes(routes []autoRouteSpec)
}

// policiesUnchanged reports whether installing next over the installed state
// would change nothing. installed is nil until a first install succeeded, and
// then nothing is installed to keep, so the answer is false. The policies
// carry their resolved policy-group matches and sets (PolicyMatch.Resolved),
// so a commit that changes a referenced group's membership is a change, and
// one that changes only a group no policy route names is not.
func policiesUnchanged(installed *translationResult, current, next []PolicyRoute) bool {
	if installed == nil {
		return false
	}
	if len(current) == 0 {
		if len(next) == 0 {
			return true
		}
	}
	return reflect.DeepEqual(current, next)
}

// replaceRules moves the kernel from old's ip rules and auto routes to next's.
// It installs what next holds and old does not, then removes what old holds and
// next does not, and leaves alone what both hold. The routes go in before the
// rules that steer into their tables, and come out after them.
//
// An auto table holds one route, so a next hop that changed and kept its table
// is replaced in place, and only the route of a table next does not use comes
// out.
//
// When an install fails, what this call added is removed again and old's state
// is put back, so the caller reports the failure over an unchanged kernel. The
// one exception is a route leftBehind answered: its next hop is unknown, so a
// route that replaced it stays. old is nil when nothing was installed before.
func replaceRules(rm ruleInstaller, old, next *translationResult) error {
	var oldRules []ipRuleSpec
	var oldRoutes []autoRouteSpec
	if old != nil {
		oldRules = old.IPRules
		oldRoutes = old.AutoRoutes
	}

	addRoutes := missing(next.AutoRoutes, oldRoutes)
	addRules := missing(next.IPRules, oldRules)

	if err := rm.applyAutoRoutes(addRoutes); err != nil {
		return errors.Join(err, undoAutoRoutes(rm, addRoutes, oldRoutes))
	}
	if err := rm.applyIPRules(addRules); err != nil {
		rm.removeIPRules(addRules)
		return errors.Join(err, undoAutoRoutes(rm, addRoutes, oldRoutes))
	}

	rm.removeIPRules(missing(oldRules, next.IPRules))
	rm.removeAutoRoutes(inOtherTables(oldRoutes, next.AutoRoutes))
	return nil
}

// undoAutoRoutes takes added back out of the kernel: a route in a table old does
// not use is removed, and one that replaced an old route gives it back.
func undoAutoRoutes(rm ruleInstaller, added, old []autoRouteSpec) error {
	rm.removeAutoRoutes(inOtherTables(added, old))
	var replaced []autoRouteSpec
	for _, route := range missing(old, inOtherTables(old, added)) {
		if route.NextHop.IsValid() {
			replaced = append(replaced, route)
		}
	}
	if err := rm.applyAutoRoutes(replaced); err != nil {
		return fmt.Errorf("put the previous next hop back: %w", err)
	}
	return nil
}

// inOtherTables returns the routes of from whose table no route of used is in.
func inOtherTables(from, used []autoRouteSpec) []autoRouteSpec {
	var out []autoRouteSpec
	for _, route := range from {
		if !slices.ContainsFunc(used, func(other autoRouteSpec) bool { return other.Table == route.Table }) {
			out = append(out, route)
		}
	}
	return out
}

// missing returns the members of from that keep does not hold, in from's
// order. Both lists are a few entries per policy rule, so the quadratic scan
// is bounded by the rule count the configuration holds.
func missing[T comparable](from, keep []T) []T {
	var out []T
	for _, item := range from {
		if !slices.Contains(keep, item) {
			out = append(out, item)
		}
	}
	return out
}
