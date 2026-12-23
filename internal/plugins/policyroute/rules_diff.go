// Design: docs/architecture/policyroute/policy-routing.md -- a reinstall moves ip rules by difference
// Related: installer.go -- policyState.move, the only caller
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
	removeIPRules(rules []ipRuleSpec) error
	removeAutoRoutes(routes []autoRouteSpec) error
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

// replaceRules moves the kernel from old's ip rules and auto routes to next's, with the
// change of the nftables table between the two halves. What next holds and old does not
// goes in first: no packet has its marks yet. Then switchTables changes ze_pr, so a
// packet has an old mark before it and a new one after it. Then what old holds and next
// does not comes out. What both hold is left alone. The routes go in before the rules
// that steer into their tables, and come out after them.
//
// An auto table holds one route, so a next hop that changed and kept its table is
// replaced in place, and only the route of a table next does not use comes out. An
// install never asks for that: it gives a changed next hop a fresh table (allocator).
//
// When a step before the removals fails, what this call added is removed again and old's
// state is put back, so the caller reports the failure over an unchanged kernel. It all
// stays when switchTables answers errTablesUncertain or errTablesQueued. A removal that
// fails is logged and
// fails nothing: no mark leads there any more, and the next install finds it in the
// kernel and tries again. old is nil when nothing was installed before.
func replaceRules(rm ruleInstaller, old, next *translationResult, switchTables func() error) error {
	if old == nil {
		old = &translationResult{}
	}
	addRoutes := missing(next.AutoRoutes, old.AutoRoutes)
	addRules := missing(next.IPRules, old.IPRules)

	if err := rm.applyAutoRoutes(addRoutes); err != nil {
		return errors.Join(err, undoAutoRoutes(rm, addRoutes, old.AutoRoutes))
	}
	if err := rm.applyIPRules(addRules); err != nil {
		return errors.Join(err, rm.removeIPRules(addRules), undoAutoRoutes(rm, addRoutes, old.AutoRoutes))
	}
	if err := switchTables(); err != nil {
		if errors.Is(err, errTablesUncertain) {
			return err
		}
		if errors.Is(err, errTablesQueued) {
			return err
		}
		return errors.Join(err, rm.removeIPRules(addRules), undoAutoRoutes(rm, addRoutes, old.AutoRoutes))
	}
	removeOld(rm, old, next)
	return nil
}

// removeOld takes out the rules and routes that old holds and next does not.
func removeOld(rm ruleInstaller, old, next *translationResult) {
	if err := rm.removeIPRules(missing(old.IPRules, next.IPRules)); err != nil {
		logger().Warn("policy routing rules of the replaced configuration stay until the next change of a policy",
			"code", codePolicyRouteLeft, "error", err)
	}
	if err := rm.removeAutoRoutes(inOtherTables(old.AutoRoutes, next.AutoRoutes)); err != nil {
		logger().Warn("policy next-hop routes of the replaced configuration stay until the next change of a policy",
			"code", codePolicyRouteLeft, "error", err)
	}
}

// undoAutoRoutes takes added back out of the kernel: a route in a table old does
// not use is removed, and one that replaced an old route gives it back.
func undoAutoRoutes(rm ruleInstaller, added, old []autoRouteSpec) error {
	removed := rm.removeAutoRoutes(inOtherTables(added, old))
	var replaced []autoRouteSpec
	for _, route := range missing(old, inOtherTables(old, added)) {
		if route.NextHop.IsValid() {
			replaced = append(replaced, route)
		}
	}
	if err := rm.applyAutoRoutes(replaced); err != nil {
		return errors.Join(removed, fmt.Errorf("put the previous next hop back: %w", err))
	}
	return removed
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
// order.
func missing[T comparable](from, keep []T) []T {
	kept := make(map[T]bool, len(keep))
	for _, item := range keep {
		kept[item] = true
	}
	var out []T
	for _, item := range from {
		if !kept[item] {
			out = append(out, item)
		}
	}
	return out
}
