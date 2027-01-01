// Design: docs/architecture/memory/lifetime-contracts.md -- how long borrowed octets are good
// RFC naming: untagged -- tests what the readers of the store see while routes change, not a requirement of one RFC
// Related: rib_commands.go -- admitsAttributes and endWalkLocked, the verdicts of one walk
// Related: compact_wiring_test.go -- wiredSource, which delivers the UPDATEs

package adj_rib_in

import (
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"net/netip"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/retention"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/memguard"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// reuseNLRI is 10.<source>.<number>/32, and reuseAttributes are attributes that
// name the same two numbers in their first community and the number in their MED.
// So a reader can tell from a route alone whether its attributes are its own. The
// attributes of every route have one size, which is what lets a freed place be used
// again.
func reuseNLRI(source byte, number uint16) []byte {
	return []byte{32, 10, source, byte(number >> 8), byte(number)}
}

func reuseAttributes(source byte, number uint16, more ...uint32) []byte {
	med := uint32(number)
	own := (65000+uint32(source))<<16 | uint32(number)
	return wireAttrsSpec11(0, []uint32{65001}, "192.0.2.1", &med, append([]uint32{own}, more...))
}

// checkReused reports attributes that are not those reuseAttributes gave nlri.
func checkReused(attributes, nlri []byte) error {
	if len(nlri) != 5 {
		return fmt.Errorf("the NLRI %x is none that the test sent", nlri)
	}
	source, number := nlri[2], binary.BigEndian.Uint16(nlri[3:])
	_, _, communities, found := attribute.AttrFind(attributes, attribute.AttrCommunity)
	if !found {
		return fmt.Errorf("route %x has the attributes %x, without a community", nlri, attributes)
	}
	if len(communities) < 4 {
		return fmt.Errorf("route %x has the communities %x", nlri, communities)
	}
	if want := (65000+uint32(source))<<16 | uint32(number); binary.BigEndian.Uint32(communities) != want {
		return fmt.Errorf("route %x has the communities %x of another route", nlri, communities)
	}
	_, _, med, found := attribute.AttrFind(attributes, attribute.AttrMED)
	if !found {
		return fmt.Errorf("route %x has the attributes %x, without a MED", nlri, attributes)
	}
	if binary.BigEndian.Uint32(med) != uint32(number) {
		return fmt.Errorf("route %x has the MED %x of another route", nlri, med)
	}
	return nil
}

// TestFilterAnswerEndsWithItsWalk runs one filter twice. Between the two walks the
// only route that it admits is withdrawn, its attributes are freed, and a route
// with other attributes gets their place. Many other routes stay, so the memory
// around that place stays in use and the place is given out again.
//
// VALIDATES: AC-10: the second walk judges the attributes that are in the place now.
// PREVENTS: a verdict that outlives the lock admitting a route of another UPDATE.
//
// MUTATION: make endWalkLocked do nothing.
func TestFilterAnswerEndsWithItsWalk(t *testing.T) {
	if memguard.Enabled {
		t.Skip("a debug build gives no place to a second value")
	}
	host := newWiredHost(t)
	r := host.forInstance("")
	others := newWiredSource(t, host, "10.0.0.2", 2)
	for number := range uint16(512) {
		others.receive(wiredBody(reuseAttributes(2, number), reuseNLRI(2, number)))
	}
	source := newWiredSource(t, host, "10.0.0.1", 1)
	source.receive(wiredBody(reuseAttributes(1, 0), reuseNLRI(1, 0)))
	placeOf := func(number uint16) attributesRef {
		key := routeKeyFromStrings(family.IPv4Unicast, netip.AddrFrom4([4]byte(reuseNLRI(1, number)[1:])).String()+"/32", 0)
		r.mu.RLock()
		defer r.mu.RUnlock()
		route, stored := r.store.table(receivedPeer{address: source.address, owner: source.owner}).lookup(key)
		require.True(t, stored)
		return route.attributesID()
	}

	filter, err := parseAdjRIBInQueryPipes("*", []sdk.PipeOperation{{Name: pipeOpLimit, Args: []string{"community", "65001:0"}}}, nil)
	require.NoError(t, err)
	admitted := func() any {
		t.Helper()
		answer, err := r.statusWithError(&filter)
		require.NoError(t, err)
		status, ok := answer.(map[string]any)
		require.True(t, ok)
		return status["total-routes"]
	}
	require.Equal(t, 1, admitted())

	place := placeOf(0)
	source.receive(wiredWithdrawal(reuseNLRI(1, 0)))
	require.Zero(t, host.shared.group.DrainForTest())
	reused := false
	for number := uint16(1); number < 8192; number++ {
		source.receive(wiredBody(reuseAttributes(1, number), reuseNLRI(1, number)))
		if placeOf(number) == place {
			reused = true
			break
		}
	}
	require.True(t, reused, "no later route got the place of the withdrawn one, so the test shows nothing")
	require.Equal(t, 0, admitted(), "no route has the community any more")
}

// TestReadersUnderAttributeReuse withdraws and announces the routes of one neighbor
// over and over, and frees what they held, while every reader of the plugin runs:
// both forms of a replay page, the replay that the plugin relays itself, the
// received routes of a show command, and the cleanup that looks for NO_LLGR. The
// routes of two other neighbors stay, so that freed places are used again.
//
// VALIDATES: AC-10: each route that a reader gives has its own attributes, in a page
// that is read after the lock was released too, and the race detector finds nothing.
// PREVENTS: a route relayed or shown with the attributes of another one.
//
// MUTATION: in replayOctets.copyOctets, return octets itself.
func TestReadersUnderAttributeReuse(t *testing.T) {
	const (
		target = "10.0.0.9"
		churn  = uint16(16)
		rounds = 12 // each change waits for the readers, so more of them take minutes
	)
	host := newWiredHost(t)
	r := host.forInstance("")
	changing := newWiredSource(t, host, "10.0.0.1", 1)
	staying := newWiredSource(t, host, "10.0.0.2", 2)
	retained := newWiredSource(t, host, "10.0.0.3", 3)
	for _, source := range []*wiredSource{changing, staying, retained} {
		source.state(rpc.SessionStateUp)
	}
	for number := range uint16(512) {
		staying.receive(wiredBody(reuseAttributes(2, number), reuseNLRI(2, number)))
	}
	for number := range churn {
		marker := uint32(65000<<16 | 1)
		if number%2 == 0 {
			marker = uint32(attribute.CommunityNoLLGR)
		}
		retained.receive(wiredBody(reuseAttributes(3, number, marker), reuseNLRI(3, number)))
	}
	payload, err := retention.Encode(3, wiredConnection, "10.0.0.3", []family.Family{family.IPv4Unicast})
	require.NoError(t, err)
	require.NoError(t, host.handleJSONEvent(retainedAdjEnvelope(t, retention.EventType, payload)))
	retained.state(rpc.SessionStateDown)
	payload, err = retention.EncodeCleanup(3, wiredConnection, "10.0.0.3", []family.Family{family.IPv4Unicast}, true)
	require.NoError(t, err)
	cleanup := retainedAdjEnvelope(t, retention.CleanupEventType, payload)

	checkRoutes := func(routes []rpc.StoredRoute) error {
		if len(routes) < 512 {
			return fmt.Errorf("%d routes, and 512 never change", len(routes))
		}
		for i := range routes {
			if err := checkReused(routes[i].Attr, routes[i].NLRI); err != nil {
				return err
			}
		}
		return nil
	}
	r.routeRelayer = func(_ string, routes []rpc.StoredRoute) error { return checkRoutes(routes) }
	page := func(arguments ...string) error {
		_, answer, err := r.handleCommand(ribevents.ReplayRoutesCommand, append([]string{target, "0"}, arguments...), "")
		if err != nil {
			return err
		}
		routes, ok := answer.(ribevents.ReplayPage)
		if !ok {
			return fmt.Errorf("the answer is a %T", answer)
		}
		return checkRoutes(routes.Routes)
	}
	readers := map[string]func() error{
		"replay page":        func() error { return page() },
		"family replay page": func() error { return page(ribevents.ReplayFamilyArgument, "ipv4/unicast") },
		"own replay": func() error {
			_, _, err := r.handleCommand("request bgp adj-rib-in replay peer", []string{target}, "")
			return err
		},
		"show": func() error {
			_, answer, err := r.handleCommand(cmdAdjRIBInQueryRoutes, nil, "*")
			if err != nil {
				return err
			}
			return checkShownRoutes(answer)
		},
	}

	var stop atomic.Bool
	var running sync.WaitGroup
	// Registered after the host's cleanup, so it runs before it when a require ends the test.
	t.Cleanup(func() { stop.Store(true); running.Wait() })
	for name, read := range readers {
		running.Go(func() {
			for {
				if !assert.NoError(t, read(), name) {
					return
				}
				if stop.Load() {
					return
				}
			}
		})
	}
	running.Go(func() { assert.NoError(t, host.handleJSONEvent(cleanup), "NO_LLGR cleanup") })

	for round := range uint16(rounds) {
		for number := range churn {
			changing.receive(wiredWithdrawal(reuseNLRI(1, number)))
		}
		host.shared.group.DrainForTest()
		// Other routes each round, so that a freed place gets other octets.
		for number := range churn {
			changing.receive(wiredBody(reuseAttributes(1, number), reuseNLRI(1, number)))
			extra := churn + round*churn + number
			changing.receive(wiredBody(reuseAttributes(1, extra), reuseNLRI(1, extra)))
			changing.receive(wiredWithdrawal(reuseNLRI(1, extra)))
		}
	}
	stop.Store(true)
	running.Wait()

	r.mu.RLock()
	defer r.mu.RUnlock()
	require.Equal(t, int(churn)/2, r.store.table(receivedPeer{address: retained.address, owner: retained.owner}).length(),
		"the cleanup takes the routes with NO_LLGR and no other")
	require.Equal(t, int(churn), r.store.table(receivedPeer{address: changing.address, owner: changing.owner}).length())
}

// checkShownRoutes is checkReused for each row of a show answer.
func checkShownRoutes(answer any) error {
	document, ok := answer.(map[string]any)
	if !ok {
		return fmt.Errorf("the answer is a %T", answer)
	}
	rows, ok := document["routes"].([]map[string]any)
	if !ok {
		return errors.New("the answer has no rows")
	}
	if len(rows) < 512 {
		return fmt.Errorf("%d rows, and 512 routes never change", len(rows))
	}
	for _, row := range rows {
		shown, ok := row[routeKeyAttributes].(map[string]any)
		if !ok {
			return errors.New("a row has no attributes")
		}
		octets := make([][]byte, 0, 2)
		for _, key := range []string{routeKeyAttrHex, routeKeyNLRIHex} {
			text, ok := shown[key].(string)
			if !ok {
				return errors.New("a row has no " + key)
			}
			value, err := hex.DecodeString(text)
			if err != nil {
				return err
			}
			octets = append(octets, value)
		}
		if err := checkReused(octets[0], octets[1]); err != nil {
			return err
		}
	}
	return nil
}
