// Design: docs/contributing/gh-pages.md -- the looking glass replay: tour subjects
// Related: ../replay/tour.go -- Step, Tour, Resolve

package sitelgreplaycmd

import (
	"errors"
	"fmt"
	"net/netip"
	"strings"

	chaosscenario "github.com/ze-software/ze/internal/chaos/scenario"
	"github.com/ze-software/ze/internal/core/textbuf"
	sitelgreplay "github.com/ze-software/ze/internal/le/site/lgreplay/replay"
)

// subjects answers the values the tour's braces stand for, read from the
// model of the running network. The prefix is the first one whose trace from
// some router crosses TraceRouters routers of the AS and that an external
// neighbor announces, so the trace the tour shows passes through the core
// and the peer the tour opens holds the route.
func subjects(topology *chaosscenario.Topology) (*strings.Replacer, error) {
	prefixes := topology.Prefixes()
	if len(prefixes) == 0 {
		return nil, errors.New("the simulated network announces no prefix, so the tour has nothing to ask about")
	}
	for _, prefix := range prefixes {
		router, crossed := tracedRouter(topology, prefix)
		if !crossed {
			continue
		}
		announcer, origin, hasAnnouncer := externalAnnouncer(topology, prefix)
		if !hasAnnouncer {
			continue
		}
		var originBuf textbuf.Buffer
		return strings.NewReplacer(
			"{peer}", announcer.String(),
			"{announcer}", announcer.String(),
			"{prefix}", prefix.String(),
			"{address}", prefix.Addr().Next().String(),
			"{origin}", originBuf.Uint(uint64(origin)).String(),
			"{router}", router.String(),
		), nil
	}
	return nil, fmt.Errorf("no prefix of the simulated network is announced by an external neighbor and traced across %d routers of the AS, so the tour has no trace to show", sitelgreplay.TraceRouters)
}

// tracedRouter answers the first router of the AS whose trace of prefix
// crosses at least TraceRouters routers.
func tracedRouter(topology *chaosscenario.Topology, prefix netip.Prefix) (netip.Addr, bool) {
	for _, speaker := range topology.Speakers() {
		if speaker.AS != topology.LocalAS() {
			continue
		}
		trace, err := topology.Trace(speaker.Address, prefix)
		if err != nil {
			// The model traces only a router that holds a route for the
			// prefix. This one does not, so it is not the tour's start.
			continue
		}
		if len(trace.Routers) >= sitelgreplay.TraceRouters {
			return speaker.Address, true
		}
	}
	return netip.Addr{}, false
}

// externalAnnouncer answers the first external neighbor announcing prefix and
// the AS that originates the route it announces.
func externalAnnouncer(topology *chaosscenario.Topology, prefix netip.Prefix) (netip.Addr, uint32, bool) {
	for _, speaker := range topology.Speakers() {
		if speaker.AS == topology.LocalAS() {
			continue
		}
		for _, announcement := range speaker.Announcements {
			if announcement.Prefix != prefix {
				continue
			}
			if len(announcement.ASPath) == 0 {
				continue
			}
			return speaker.Address, announcement.ASPath[len(announcement.ASPath)-1], true
		}
	}
	return netip.Addr{}, 0, false
}
