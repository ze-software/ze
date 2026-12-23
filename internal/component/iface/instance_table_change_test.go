// Design: docs/architecture/iface/management.md -- a learned route follows the table of its instance
// Related: instance_route_test.go -- tableKernel, and a route that follows its interface to another instance

package iface

import "testing"

// VALIDATES: spec-vrf-3-linux-instances AC-11 -- the table of red changes from 1001 to 1003,
// which makes its VRF device again. The learned default route of a member is in 1003 after
// that, and 1001 holds none. The way back is the same.
// Method: a kernel that keeps the old route until Ze deletes it, so that the deletion is
// Ze's own and not a consequence of the interface that went down.
// PREVENTS: a route that is looked for by the name of its instance only, and that stays in a
// table which another instance can get.
//
// MUTATION: compare the instance name and not the table in settledRouter, by leaving
// `table == entry.table` out of same, and the route stays in 1001. Remove its
// removeRouterRoute call, and both tables hold it.
func TestLearnedRouteFollowsTheNewTableOfItsInstance(t *testing.T) {
	const otherTable = 1003
	k := newTableKernel(t, instanceLinks()...)
	k.join("dum0", "red")
	useRunningConfig(t, instancesConfig(t, instance("red", redTable, "dum0")))
	routers, priorities, log := map[routerKey]routerEntry{}, map[string]int{"dum0": learnedPriority}, discardLog()
	handleRouterDiscovered(routerEvent(t, "dum0"), routers, priorities, log)
	k.wantRoutes("learned", redTable, learnedRoute("dum0", learnedPriority))

	for _, table := range []uint32{otherTable, redTable} {
		k.addVRF("red", table, instanceAlias, LinkStateUp) // A device with another index.
		k.join("dum0", "red")
		runningConfig.Store(instancesConfig(t, instance("red", table, "dum0")))
		refreshRouterRoutes(routers, priorities, log)
		k.wantRoutes("the table of red changed", table, learnedRoute("dum0", learnedPriority))
	}
}
