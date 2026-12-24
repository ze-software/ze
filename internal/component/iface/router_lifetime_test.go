// Design: docs/architecture/iface/management.md -- When a router is lost
// Related: router_lifetime.go -- followRouters, learnRouters, followDueRouters
// Related: router_kernel_test.go -- the kernel that learns the routers

package iface

import (
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/rtproto"
)

const (
	otherRouter  = "fe80::2"
	halfAnHour   = 30 * time.Minute
	demotedByZe  = rtproto.DemotedRAMetric
	kernelMetric = 1024 // The metric of the kernel's own default route.
)

// followedLink is dum0 with route-priority 100, as the link worker sees it.
type followedLink struct {
	*routerKernel
	routers    map[routerKey]routerEntry
	priorities map[string]int
}

// newFollowedLink gives dum0 in the default network instance, with no router yet.
func newFollowedLink(t *testing.T) *followedLink {
	t.Helper()
	k := newRouterKernel(t, instanceLinks()...)
	useRunningConfig(t, instancesConfig(t, instance("red", redTable), instance("blue", blueTable)))
	return &followedLink{routerKernel: k, routers: map[routerKey]routerEntry{}, priorities: map[string]int{"dum0": learnedPriority}}
}

func (l *followedLink) apply(class linkEventClass, value linkEventValue) {
	applyLinkEvent(linkEventKey{class: class, ifaceName: "dum0"}, value, map[dhcpUnitKey]dhcpEntry{}, l.routers, l.priorities, discardLog())
}

func (l *followedLink) tell(router string, discovered bool, cause RouterLostCause) {
	l.t.Helper()
	data, err := json.Marshal(RouterEventPayload{Name: "dum0", RouterIP: router, Cause: cause})
	require.NoError(l.t, err)
	l.apply(linkEventRouter, linkEventValue{present: discovered, payload: string(data)})
}

// hear has the kernel learn router and announce it.
func (l *followedLink) hear(table uint32, router string, left time.Duration) {
	l.t.Helper()
	l.advertise(table, router, demotedByZe, left)
	l.tell(router, true, "")
}

// resync is one second of the link worker with the carrier up.
func (l *followedLink) resync() {
	l.apply(linkEventResync, linkEventValue{carrier: map[string]bool{"dum0": true}})
}

// endLifetime moves the end of the last lifetime read, and each promised reading, to now.
func (l *followedLink) endLifetime() {
	l.t.Helper()
	key := routerKey{ifaceName: "dum0", routerIP: learnedRouter}
	entry, tracked := l.routers[key]
	require.True(l.t, tracked)
	entry.until, entry.readAt = time.Now(), time.Now()
	l.routers[key] = entry
}

// through is the default route of Ze over dum0 through router.
func through(router string, metric int) routeCall {
	return routeCall{"dum0", defaultRouteV6, router, metric, rtproto.Iface}
}

// TestRouterThatSaysLifetimeZeroIsLeft has one of two routers advertise a Router Lifetime of 0:
// the kernel deletes its route through that one.
//
// VALIDATES: RFC 4861 Section 6.3.4 -- the route of Ze goes to the other router at once, and
// goes altogether with the second one.
// PREVENTS: packets sent to a router that said it is no default router.
//
// MUTATION: return true for `own && !e.unseen` in follow, and it is red. Leave the
// writeRemainingRouter call out of followRouters, and the first check is.
func TestRouterThatSaysLifetimeZeroIsLeft(t *testing.T) {
	l := newFollowedLink(t)
	l.hear(mainRouteTable, otherRouter, halfAnHour)
	l.hear(mainRouteTable, learnedRouter, halfAnHour)
	l.wantRoutes("two routers", mainRouteTable, through(learnedRouter, learnedPriority))

	l.forget(mainRouteTable, learnedRouter)
	l.tell(learnedRouter, false, RouterRouteDeleted)
	l.wantRoutes("the first left", mainRouteTable, through(otherRouter, learnedPriority))

	l.forget(mainRouteTable, otherRouter)
	l.tell(otherRouter, false, RouterRouteDeleted)
	l.wantRoutes("the second left", mainRouteTable)
	assert.Empty(t, l.routers)
}

// TestRouterLifetimeEnds reaches the end of the lifetime that was read last.
//
// VALIDATES: RFC 4861 Section 6.3.5 -- the route goes when the lifetime ended, although the
// kernel still has its own. A lifetime that an advertisement refreshed, which causes no event,
// keeps the route. A router that advertises again before the kernel deleted its route is used
// again, and that causes no event either.
// PREVENTS: a route through a router that is gone for up to half a minute more, and one that a
// living router loses.
//
// MUTATION: remove the followDueRouters call of applyLinkEvent, and "silent" is red. Set ended
// for each listed route in follow, and "refreshed" is. Leave readAt as it was for a route that
// ended, and "heard again" is.
func TestRouterLifetimeEnds(t *testing.T) {
	t.Run("silent", func(t *testing.T) {
		l := newFollowedLink(t)
		l.hear(mainRouteTable, learnedRouter, halfAnHour)
		l.advertise(mainRouteTable, learnedRouter, demotedByZe, -time.Second)
		l.endLifetime()
		l.resync()
		l.wantRoutes("ended", mainRouteTable)

		l.forget(mainRouteTable, learnedRouter)
		l.tell(learnedRouter, false, RouterRouteDeleted)
		assert.Empty(t, l.routers, "the kernel deleted its route")
	})
	t.Run("refreshed", func(t *testing.T) {
		l := newFollowedLink(t)
		l.hear(mainRouteTable, learnedRouter, halfAnHour)
		l.endLifetime()
		l.resync()
		l.wantRoutes("refreshed", mainRouteTable, through(learnedRouter, learnedPriority))
		until := l.routers[routerKey{ifaceName: "dum0", routerIP: learnedRouter}].until
		assert.Greater(t, time.Until(until), halfAnHour/2, "the new lifetime counts")

		reads := l.reads
		l.resync()
		assert.Equal(t, reads, l.reads, "a resync reads nothing while the lifetime runs")
	})
	t.Run("heard again", func(t *testing.T) {
		l := newFollowedLink(t)
		l.hear(mainRouteTable, learnedRouter, -time.Second)
		l.wantRoutes("ended before Ze saw it", mainRouteTable)
		l.advertise(mainRouteTable, learnedRouter, demotedByZe, halfAnHour)
		time.Sleep(routerReadAgain)
		l.resync()
		l.wantRoutes("heard again", mainRouteTable, through(learnedRouter, learnedPriority))
	})
}

// TestNewMetricOfTheKernelMovesNothing has the kernel write its route at the metric Ze asked
// for: it deletes the route and then adds it, and one reading comes between the two.
//
// VALIDATES: no route of Ze is removed or written.
// PREVENTS: a default route that is gone for a moment at the first advertisement after a commit.
//
// MUTATION: remove the second reading of followRouters, and it is red.
func TestNewMetricOfTheKernelMovesNothing(t *testing.T) {
	l := newFollowedLink(t)
	l.advertise(mainRouteTable, learnedRouter, kernelMetric, halfAnHour)
	l.tell(learnedRouter, true, "")
	l.wantRoutes("learned", mainRouteTable, through(learnedRouter, learnedPriority))

	l.forget(mainRouteTable, learnedRouter)
	before := l.reads
	l.onRead = func(n int) {
		if n == before+2 {
			l.advertise(mainRouteTable, learnedRouter, demotedByZe, halfAnHour)
		}
	}
	writes := l.writes
	l.tell(learnedRouter, false, RouterRouteDeleted)
	l.tell(learnedRouter, true, "")
	l.wantRoutes("new metric", mainRouteTable, through(learnedRouter, learnedPriority))
	assert.Equal(t, writes, l.writes, "the route was written again")
}

// TestKernelRouteThatWouldWinIsRemoved learns a router whose route the kernel wrote at its own
// metric, on an interface with a route-priority that loses to it or is equal.
//
// VALIDATES: the route of the kernel goes and that of Ze is there. The router then counts until
// the lifetime that was read ends. A route of the kernel that loses stays.
// PREVENTS: a route-priority that has no effect until the next advertisement.
//
// MUTATION: return at the start of displace, and the first two parts are red. Drop the metric
// test from it, and the last is. Leave `unseen` as it was there, and the first two are.
func TestKernelRouteThatWouldWinIsRemoved(t *testing.T) {
	for name, tc := range map[string]struct {
		priority int
		stays    bool
	}{
		"route-priority above": {2000, false},
		"route-priority equal": {kernelMetric, false},
		"route-priority below": {learnedPriority, true},
	} {
		t.Run(name, func(t *testing.T) {
			l := newFollowedLink(t)
			l.priorities["dum0"] = tc.priority
			l.advertise(mainRouteTable, learnedRouter, kernelMetric, halfAnHour)
			l.tell(learnedRouter, true, "")
			l.wantRoutes("learned", mainRouteTable, through(learnedRouter, tc.priority))
			assert.Equal(t, tc.stays, len(l.learnedRoutes[mainRouteTable]) == 1, "the route of the kernel")
			if tc.stays {
				return
			}

			l.tell(learnedRouter, false, RouterRouteDeleted) // The event of that removal.
			l.wantRoutes("removed by Ze", mainRouteTable, through(learnedRouter, tc.priority))
			l.endLifetime()
			l.resync()
			l.wantRoutes("the lifetime ended", mainRouteTable)
		})
	}
}

// TestBounceKeepsTheRouterForItsLifetime sets the link down and up. The kernel drops every
// route of it, and learns the router again at the next advertisement.
//
// VALIDATES: the route of Ze comes back with the link, whenever the worker hears of the routes
// that went, and stays no longer than the last lifetime read.
// PREVENTS: an uplink with no default route until the next advertisement, and a route that a
// router which left during the bounce keeps for ever.
//
// MUTATION: remove the doubtRouters call of applyLinkEvent, and "one event for down and up" is
// red. Remove the doubt calls of handleLinkDownIPv6 and handleLinkUpIPv6, and "told after the
// link is up" is. Answer true for a route that is not listed in follow, and "past the lifetime"
// is.
func TestBounceKeepsTheRouterForItsLifetime(t *testing.T) {
	bounceNow := func(l *followedLink) {
		l.bounce()
		l.addRouteErr = errors.New("netlink error: network is down")
		l.apply(linkEventCarrier, linkEventValue{})
	}
	up := func(l *followedLink) {
		l.addRouteErr = nil
		l.apply(linkEventCarrier, linkEventValue{present: true})
	}
	for name, run := range map[string]func(l *followedLink){
		"told while the link is down": func(l *followedLink) {
			bounceNow(l)
			l.tell(learnedRouter, false, RouterRouteDeleted)
			up(l)
		},
		"told after the link is up": func(l *followedLink) {
			bounceNow(l)
			up(l)
			l.tell(learnedRouter, false, RouterRouteDeleted)
		},
		"one event for down and up": func(l *followedLink) {
			l.bounce()
			l.apply(linkEventCarrier, linkEventValue{present: true, bounced: true})
			l.tell(learnedRouter, false, RouterRouteDeleted)
		},
	} {
		t.Run(name, func(t *testing.T) {
			l := newFollowedLink(t)
			l.hear(mainRouteTable, learnedRouter, halfAnHour)
			run(l)
			l.resync()
			l.wantRoutes("the link is back", mainRouteTable, through(learnedRouter, learnedPriority))

			l.hear(mainRouteTable, learnedRouter, halfAnHour)
			l.forget(mainRouteTable, learnedRouter)
			l.tell(learnedRouter, false, RouterRouteDeleted)
			l.wantRoutes("lifetime 0 after the bounce", mainRouteTable)
		})
	}
	t.Run("past the lifetime", func(t *testing.T) {
		l := newFollowedLink(t)
		l.hear(mainRouteTable, learnedRouter, halfAnHour)
		bounceNow(l)
		l.tell(learnedRouter, false, RouterRouteDeleted)
		up(l)
		l.endLifetime()
		l.resync()
		l.wantRoutes("no advertisement since", mainRouteTable)
		assert.Empty(t, l.routers)
	})
}

// TestMoveKeepsTheRouterForItsLifetime moves dum0 to an instance. The kernel drops its routes,
// and the event of that comes after the commit wrote the route of Ze in the new table.
//
// VALIDATES: the route is in the table of the instance, and the event does not remove it. A
// router that the kernel then has no route for there is lost when its lifetime ends.
// PREVENTS: a member with no default route until the next advertisement.
//
// MUTATION: remove the followRouters call of learnRouters, and it is red.
func TestMoveKeepsTheRouterForItsLifetime(t *testing.T) {
	l := newFollowedLink(t)
	l.hear(mainRouteTable, learnedRouter, halfAnHour)

	l.bounce()
	l.join("red")
	runningConfig.Store(instancesConfig(t, instance("red", redTable, "dum0"), instance("blue", blueTable)))
	refreshRouterRoutes(l.routers, l.priorities, discardLog())
	l.tell(learnedRouter, false, RouterRouteDeleted)
	l.resync()
	l.wantRoutes("moved", redTable, through(learnedRouter, learnedPriority))

	l.hear(redTable, learnedRouter, halfAnHour)
	l.resync()
	l.forget(redTable, learnedRouter)
	l.tell(learnedRouter, false, RouterRouteDeleted)
	l.wantRoutes("lifetime 0 in the instance", redTable)
}

// TestRouterThatDoesNotAnswer has one of two routers stop to answer. The kernel keeps its route.
//
// VALIDATES: the route goes to the other router, no reading brings the first one back, and the
// router is used again once it is heard and the other is gone.
// PREVENTS: an uplink that waits for the end of a lifetime while a second router is there.
//
// MUTATION: leave `silent` out of serves, and the second check is red. Do not clear it in
// handleRouterDiscovered, and the last is.
func TestRouterThatDoesNotAnswer(t *testing.T) {
	l := newFollowedLink(t)
	l.hear(mainRouteTable, otherRouter, halfAnHour)
	l.hear(mainRouteTable, learnedRouter, halfAnHour)
	l.tell(learnedRouter, false, RouterUnreachable)
	l.wantRoutes("the first is silent", mainRouteTable, through(otherRouter, learnedPriority))

	l.forget(mainRouteTable, otherRouter)
	l.tell(otherRouter, false, RouterRouteDeleted)
	l.wantRoutes("the second left", mainRouteTable)

	l.tell(learnedRouter, true, "")
	l.wantRoutes("the first is heard", mainRouteTable, through(learnedRouter, learnedPriority))
}

// TestRouterThatIsAHostNow has the monitor say that a router became a host, while the kernel
// still has its route through it.
//
// VALIDATES: RFC 4861 Section 7.3.3 -- the route of Ze goes, to another router when there is one,
// and the kernel keeps its own. No resync, no lifetime that the kernel refreshed and no commit
// brings the router back, also when its lifetime was never read. The next announcement does.
// PREVENTS: a host used as a router because the kernel still lists it, and an uplink with no
// route at all after a living router sent a Router Solicitation.
//
// MUTATION: leave silent as it was in handleRouterLost, and each part is red. Leave the readAt
// test out of hasEnd, and "lifetime not read" is. Do not clear silent in
// handleRouterDiscovered, and "alone" is.
func TestRouterThatIsAHostNow(t *testing.T) {
	commit := func(l *followedLink) { refreshRouterRoutes(l.routers, l.priorities, discardLog()) }
	t.Run("alone", func(t *testing.T) {
		l := newFollowedLink(t)
		l.hear(mainRouteTable, learnedRouter, halfAnHour)
		l.tell(learnedRouter, false, RouterBecameHost)
		l.wantRoutes("a host", mainRouteTable)
		assert.Len(t, l.learnedRoutes[mainRouteTable], 1, "the route of the kernel")

		l.advertise(mainRouteTable, learnedRouter, demotedByZe, halfAnHour)
		l.endLifetime()
		l.resync()
		l.wantRoutes("the list still has the router", mainRouteTable)
		commit(l)
		l.wantRoutes("a commit", mainRouteTable)

		l.tell(learnedRouter, true, "")
		l.wantRoutes("the flag is back", mainRouteTable, through(learnedRouter, learnedPriority))
	})
	t.Run("another router", func(t *testing.T) {
		l := newFollowedLink(t)
		l.hear(mainRouteTable, otherRouter, halfAnHour)
		l.hear(mainRouteTable, learnedRouter, halfAnHour)
		l.tell(learnedRouter, false, RouterBecameHost)
		l.wantRoutes("a host", mainRouteTable, through(otherRouter, learnedPriority))
		commit(l)
		l.wantRoutes("a commit", mainRouteTable, through(otherRouter, learnedPriority))
	})
	t.Run("lifetime not read", func(t *testing.T) {
		l := newFollowedLink(t)
		l.readErr = errors.New("netlink error: no buffer space available")
		l.hear(mainRouteTable, learnedRouter, halfAnHour)
		l.tell(learnedRouter, false, RouterBecameHost)
		l.readErr = nil
		commit(l)
		l.wantRoutes("a commit that reads the list", mainRouteTable)
	})
}

// TestRouterLostAfterAnAdminDown sets the link down and up, so Ze has a route through the router
// and the kernel has none, and then loses the router.
//
// VALIDATES: the route of Ze goes for a router that does not answer and for one that is a host,
// no commit or resync writes it again, and an advertisement brings it back.
// PREVENTS: a dead router, or a host, used until the last lifetime that Ze read ends.
//
// MUTATION: leave silent as it was in handleRouterLost, and both parts are red.
func TestRouterLostAfterAnAdminDown(t *testing.T) {
	for _, cause := range []RouterLostCause{RouterUnreachable, RouterBecameHost} {
		t.Run(string(cause), func(t *testing.T) {
			l := newFollowedLink(t)
			l.hear(mainRouteTable, learnedRouter, halfAnHour)
			l.bounce()
			l.apply(linkEventCarrier, linkEventValue{present: true, bounced: true})
			l.tell(learnedRouter, false, RouterRouteDeleted)
			l.resync()
			l.wantRoutes("the link is back", mainRouteTable, through(learnedRouter, learnedPriority))

			l.tell(learnedRouter, false, cause)
			l.wantRoutes("lost", mainRouteTable)
			refreshRouterRoutes(l.routers, l.priorities, discardLog())
			l.resync()
			l.wantRoutes("a commit later", mainRouteTable)
			l.hear(mainRouteTable, learnedRouter, halfAnHour)
			l.wantRoutes("it advertises again", mainRouteTable, through(learnedRouter, learnedPriority))
		})
	}
}

// TestRefusedRouteAtLinkUpIsTriedAgain refuses the route when the carrier comes back.
//
// VALIDATES: the next resync that can write it does.
// PREVENTS: an uplink with no default route until the lifetime of its router ends.
//
// MUTATION: remove the doubt call for a failed write in handleLinkUpIPv6, and it is red.
func TestRefusedRouteAtLinkUpIsTriedAgain(t *testing.T) {
	l := newFollowedLink(t)
	l.hear(mainRouteTable, learnedRouter, halfAnHour)
	l.apply(linkEventCarrier, linkEventValue{})
	// This does the reading that the link down asked for, so that none is open.
	l.apply(linkEventResync, linkEventValue{carrier: map[string]bool{"dum0": false}})
	l.wantRoutes("no carrier", mainRouteTable, through(learnedRouter, learnedPriority+deprioritizedMetric))

	l.addRouteErr = errors.New("netlink error: no buffer space available")
	l.apply(linkEventCarrier, linkEventValue{present: true})
	l.wantRoutes("refused", mainRouteTable)

	l.addRouteErr = nil
	l.resync()
	l.wantRoutes("tried again", mainRouteTable, through(learnedRouter, learnedPriority))
}

// TestRoutesThatCannotBeRead fails the reading for an event.
//
// VALIDATES: a new router gets its route at once, and the next resync that can read finds its
// lifetime. A lost one is left as the event says.
// PREVENTS: a router with no route, or a route with no end, after one failed reading.
//
// MUTATION: leave readAt out of the entry in handleRouterDiscovered, and it is red.
func TestRoutesThatCannotBeRead(t *testing.T) {
	l := newFollowedLink(t)
	l.readErr = errors.New("netlink error: no buffer space available")
	l.hear(mainRouteTable, learnedRouter, halfAnHour)
	l.wantRoutes("not read", mainRouteTable, through(learnedRouter, learnedPriority))

	l.readErr = nil
	time.Sleep(routerReadAgain)
	l.resync()
	entry := l.routers[routerKey{ifaceName: "dum0", routerIP: learnedRouter}]
	assert.False(t, entry.until.IsZero(), "the lifetime was read")

	l.readErr = errors.New("netlink error: no buffer space available")
	l.tell(learnedRouter, false, RouterRouteDeleted)
	l.wantRoutes("lost and not read", mainRouteTable)
}

// TestRefusedRouteIsWrittenLater refuses the route of a new router.
//
// VALIDATES: a later resync writes it.
// PREVENTS: an uplink with no default route: the kernel announces the route of a router once.
//
// MUTATION: remove the writeMissing call of followDueRouters, and it is red.
func TestRefusedRouteIsWrittenLater(t *testing.T) {
	l := newFollowedLink(t)
	l.addRouteErr = errors.New("netlink error: no route to host")
	l.hear(mainRouteTable, learnedRouter, halfAnHour)
	l.wantRoutes("refused", mainRouteTable)
	key := routerKey{ifaceName: "dum0", routerIP: learnedRouter}
	entry := l.routers[key]
	require.LessOrEqual(t, time.Until(entry.readAt), routerWriteAgain)

	l.addRouteErr = nil
	entry.readAt = time.Now()
	l.routers[key] = entry
	l.resync()
	l.wantRoutes("written", mainRouteTable, through(learnedRouter, learnedPriority))
}

// TestTakeoverKeepsTheLearnedRoute takes over an interface that has a route of an earlier Ze
// and one of the kernel.
//
// VALIDATES: the first goes, and the second stays: it says how long the router lives.
// PREVENTS: a takeover that hides a Router Lifetime of 0 until the next advertisement.
//
// MUTATION: remove the hasLearned test of cleanupStaleIPv6DefaultRoutes, and it is red.
func TestTakeoverKeepsTheLearnedRoute(t *testing.T) {
	l := newFollowedLink(t)
	l.advertise(mainRouteTable, learnedRouter, demotedByZe, halfAnHour)
	l.routes[mainRouteTable] = []routeCall{through(otherRouter, learnedPriority+deprioritizedMetric)}
	demoteKernelDefault("dum0", map[string]bool{}, &testEventBus{}, discardLog())
	l.wantRoutes("taken over", mainRouteTable)
	assert.Len(t, l.learnedRoutes[mainRouteTable], 1)
}

// TestRoutersOfAnInterfaceAreBounded has the kernel learn more routers than Ze uses.
//
// VALIDATES: Ze keeps routersPerInterface of them.
// PREVENTS: memory and work that a host causes by advertising from ever new addresses.
//
// MUTATION: remove the limit from admit, and it is red.
func TestRoutersOfAnInterfaceAreBounded(t *testing.T) {
	l := newFollowedLink(t)
	for i := range routersPerInterface + 5 {
		l.advertise(mainRouteTable, "fe80::a:"+string(rune('a'+i)), demotedByZe, halfAnHour)
	}
	learnRouters("dum0", learnedPriority, l.routers, discardLog())
	assert.Len(t, l.routers, routersPerInterface)
}
