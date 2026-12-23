// Related: commit.go -- a refused group does not end the commit

package rib

import (
	"errors"
	"fmt"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/bgp/nlri"
	"github.com/ze-software/ze/internal/core/family"
)

var errCommitTestSession = errors.New("the session ended")

// refusingSender answers each UPDATE with the error its first NLRI octets name,
// and records what it was asked to send and to withdraw.
type refusingSender struct {
	refuse    map[string]error
	attempted []string
	withdrawn []nlri.NLRI
}

func (s *refusingSender) SendUpdate(u *message.Update) error {
	key := string(u.NLRI)
	s.attempted = append(s.attempted, key)
	return s.refuse[key]
}

func (s *refusingSender) WithdrawUnbuiltRoutes(_ family.Family, routes []nlri.NLRI) error {
	s.withdrawn = append(s.withdrawn, routes...)
	return nil
}

// commitTestRoutes returns three routes that the commit sends in this order,
// grouped or not. The second has no next hop when unbuildable is set, so it does
// not build.
func commitTestRoutes(unbuildable bool) (routes []*Route, wire []string) {
	middle := netip.MustParseAddr("5.5.5.5")
	if unbuildable {
		middle = netip.Addr{}
	}
	attrs := []attribute.Attribute{attribute.Communities{1}}
	return []*Route{
		NewRouteWithASPath(newIPv4NLRI("10.1.0.0/24"), netip.MustParseAddr("1.1.1.1"), attrs, nil),
		NewRouteWithASPath(newIPv4NLRI("10.2.0.0/24"), middle, attrs, nil),
		NewRouteWithASPath(newIPv4NLRI("10.3.0.0/24"), netip.MustParseAddr("10.9.9.9"), attrs, nil),
	}, []string{"\x18\x0a\x01\x00", "\x18\x0a\x02\x00", "\x18\x0a\x03\x00"}
}

// TestCommitGoesOnAfterARefusedGroup commits three groups and refuses the second.
//
// VALIDATES: the third group is sent, the counts name the two that left, and the
// caller gets the refusal. A group that did not build is given to the sender to
// withdraw. One whose send was refused is not: the sender has settled it.
// PREVENTS: one route that does not fit holding back every later route.
func TestCommitGoesOnAfterARefusedGroup(t *testing.T) {
	for _, grouped := range []bool{true, false} {
		for _, unbuildable := range []bool{true, false} {
			t.Run(fmt.Sprintf("grouped=%t/unbuildable=%t", grouped, unbuildable), func(t *testing.T) {
				routes, wire := commitTestRoutes(unbuildable)
				sender := &refusingSender{refuse: map[string]error{}}
				want, attempted := attribute.ErrUnencodableNextHop, []string{wire[0], wire[2]}
				if !unbuildable {
					want, attempted = message.ErrAttributesTooLarge, wire
					sender.refuse[wire[1]] = message.ErrAttributesTooLarge
				}

				stats, err := NewCommitService(sender, testContext(65000, 65001, true), grouped).Commit(routes, CommitOptions{})

				require.ErrorIs(t, err, want)
				assert.Equal(t, attempted, sender.attempted)
				assert.Equal(t, 2, stats.UpdatesSent)
				assert.Equal(t, 2, stats.RoutesAnnounced)
				if unbuildable {
					assert.Equal(t, []nlri.NLRI{routes[1].NLRI()}, sender.withdrawn)
				} else {
					assert.Empty(t, sender.withdrawn)
				}
			})
		}
	}
}

// TestCommitStopsOnASessionError refuses the first group and ends the session at
// the second.
//
// VALIDATES: the third group is not attempted, and errors.Is finds both the
// refusal and the error that ended the commit.
// PREVENTS: a commit that writes on after its session ended, or one that forgets
// an earlier refusal when it stops.
func TestCommitStopsOnASessionError(t *testing.T) {
	for _, grouped := range []bool{true, false} {
		t.Run(fmt.Sprintf("grouped=%t", grouped), func(t *testing.T) {
			routes, wire := commitTestRoutes(false)
			sender := &refusingSender{refuse: map[string]error{
				wire[0]: message.ErrAttributesTooLarge,
				wire[1]: errCommitTestSession,
			}}

			stats, err := NewCommitService(sender, testContext(65000, 65001, true), grouped).Commit(routes, CommitOptions{})

			require.ErrorIs(t, err, errCommitTestSession)
			require.ErrorIs(t, err, message.ErrAttributesTooLarge)
			assert.Equal(t, wire[:2], sender.attempted)
			assert.Zero(t, stats.RoutesAnnounced)
		})
	}
}

// TestCommitRefusalsStaySmall refuses each of a thousand routes.
//
// VALIDATES: the answer names the first refusal and counts the others.
// PREVENTS: an error that grows with the commit.
func TestCommitRefusalsStaySmall(t *testing.T) {
	routes := make([]*Route, 1000)
	for i := range routes {
		prefix := netip.PrefixFrom(netip.AddrFrom4([4]byte{10, byte(i >> 8), byte(i), 0}), 24)
		routes[i] = NewRouteWithASPath(newIPv4NLRI(prefix.String()), netip.Addr{}, nil, nil)
	}
	sender := &refusingSender{}

	_, err := NewCommitService(sender, testContext(65000, 65001, true), false).Commit(routes, CommitOptions{})

	require.ErrorIs(t, err, attribute.ErrUnencodableNextHop)
	require.ErrorContains(t, err, "999 more refused")
	require.Less(t, len(err.Error()), 400)
	require.Len(t, sender.withdrawn, 1000)
}
