//go:build linux

// Design: docs/architecture/core-design.md -- Linux kernel next-table lwtunnel programming
// Related: nexthop_linux.go -- nextTableEncap, buildRichRoute, wrapNextTableInstallError

package fibkernel

import (
	"errors"
	"net/netip"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/component/sysrib/events"
	"github.com/ze-software/ze/internal/core/opererr"
)

type recordingNextTableNetlinkHandle struct {
	netlinkHandle
	added        []*netlink.Route
	replaced     []*netlink.Route
	listed       []netlink.Route
	addErr       error
	replaceErr   error
	addCalls     int
	replaceCalls int
}

func (f *recordingNextTableNetlinkHandle) RouteAdd(route *netlink.Route) error {
	f.addCalls++
	f.added = append(f.added, route)
	return f.addErr
}

func (f *recordingNextTableNetlinkHandle) RouteReplace(route *netlink.Route) error {
	f.replaceCalls++
	f.replaced = append(f.replaced, route)
	return f.replaceErr
}

func (f *recordingNextTableNetlinkHandle) RouteListFiltered(_ int, _ *netlink.Route, _ uint64) ([]netlink.Route, error) {
	return f.listed, nil
}

// withStubbedLoopbackIndex gives lo the index 1, which Linux gives it in every
// network namespace.
func withStubbedLoopbackIndex(t *testing.T) {
	t.Helper()
	orig := resolveLoopbackIndex
	resolveLoopbackIndex = func() (int, error) { return 1, nil }
	t.Cleanup(func() { resolveLoopbackIndex = orig })
}

// VALIDATES: nextTableEncap encodes/decodes LWT_NEXT_TABLE_ID cleanly,
// compares equal on matching TableID, and rejects zero or truncated inputs.
// PREVENTS: malformed netlink LWTUNNEL_ENCAP_NEXT_TABLE attributes on the wire.
func TestNextTableEncapRoundtripAndEquality(t *testing.T) {
	enc := &nextTableEncap{TableID: 254}
	assert.Equal(t, lwtunnelEncapNextTable, enc.Type())
	assert.Equal(t, "next-table 254", enc.String())

	raw, err := enc.Encode()
	require.NoError(t, err)

	var decoded nextTableEncap
	require.NoError(t, decoded.Decode(raw))
	assert.True(t, enc.Equal(&decoded))
	assert.False(t, enc.Equal(&nextTableEncap{TableID: 1001}))
	assert.False(t, enc.Equal(&netlink.SEG6Encap{}))

	var nilEnc, otherNil *nextTableEncap
	assert.False(t, nilEnc.Equal(enc))
	assert.False(t, enc.Equal(nilEnc))
	assert.True(t, nilEnc.Equal(otherNil))

	_, err = (&nextTableEncap{}).Encode()
	assert.Error(t, err)
	assert.Error(t, (&nextTableEncap{}).Decode(nil))
	assert.Error(t, (&nextTableEncap{}).Decode([]byte{1, 2}))
}

// VALIDATES: buildRichRoute attaches nextTableEncap, loopback LinkIndex, and
// SCOPE_UNIVERSE on IPv4 and IPv6 targetless unicast NextHopTableID routes,
// supports ECMP members carrying NextHopTableID, and leaves leaked routes
// carrying NextHop + Interface without nextTableEncap.
// PREVENTS: static next-table routes failing fib_check_nh_nongw or leaked
// routes mis-attaching LWTUNNEL_ENCAP_NEXT_TABLE.
func TestFIBKernelNextTableBuildRichRoute(t *testing.T) {
	withStubbedLoopbackIndex(t)

	for _, tc := range []struct {
		name           string
		prefix         string
		tableID        uint32
		nextHopTableID uint32
	}{
		{
			name:           "IPv4 surfprotect next-table default",
			prefix:         "192.0.2.0/24",
			tableID:        1001,
			nextHopTableID: 254,
		},
		{
			name:           "IPv6 default next-table red",
			prefix:         "2001:db8:1::/48",
			tableID:        254,
			nextHopTableID: 1002,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			built, err := buildRichRoute(RichRoute{
				Prefix:         netip.MustParsePrefix(tc.prefix),
				TableID:        tc.tableID,
				NextHopTableID: tc.nextHopTableID,
				RouteType:      events.RouteTypeUnicast,
			})
			require.NoError(t, err)
			assert.Equal(t, 1, built.LinkIndex)
			assert.Equal(t, netlink.SCOPE_UNIVERSE, built.Scope)
			assert.Nil(t, built.Gw)
			assert.Nil(t, built.Via)
			enc, ok := built.Encap.(*nextTableEncap)
			require.True(t, ok, "Encap = %T, want *nextTableEncap", built.Encap)
			assert.Equal(t, tc.nextHopTableID, enc.TableID)
		})
	}

	t.Run("ECMP member with NextHopTableID", func(t *testing.T) {
		built, err := buildRichRoute(RichRoute{
			Prefix:         netip.MustParsePrefix("10.2.0.0/24"),
			TableID:        254,
			NextHopTableID: 1001,
			RouteType:      events.RouteTypeUnicast,
			ECMPPaths: []events.ECMPPath{
				{NextHopTableID: 1002, Weight: 2},
			},
		})
		require.NoError(t, err)
		require.Len(t, built.MultiPath, 2)
		assert.Equal(t, netlink.SCOPE_UNIVERSE, built.Scope)
		for i, wantTable := range []uint32{1001, 1002} {
			assert.Equal(t, 1, built.MultiPath[i].LinkIndex)
			enc, ok := built.MultiPath[i].Encap.(*nextTableEncap)
			require.True(t, ok)
			assert.Equal(t, wantTable, enc.TableID)
		}
	})

	t.Run("leaked route with NextHop and NextHopTableID omits nextTableEncap", func(t *testing.T) {
		built, err := buildRichRoute(RichRoute{
			Prefix:         netip.MustParsePrefix("10.3.0.0/24"),
			TableID:        1001,
			NextHop:        netip.MustParseAddr("192.0.2.1"),
			NextHopTableID: 254,
			RouteType:      events.RouteTypeUnicast,
		})
		require.NoError(t, err)
		assert.Nil(t, built.Encap)
		assert.NotNil(t, built.Gw)
	})
}

// VALIDATES: EOPNOTSUPP on addRichRoute or replaceRichRoute carrying
// nextTableEncap wraps into an *opererr.Error naming the prefix,
// CONFIG_LWTUNNEL_NEXT_TABLE, "run Ze on Ze's own kernel (-ze)", and ze doctor.
// PREVENTS: an operator seeing a bare "operation not supported" without the
// kernel fix on a kernel lacking CONFIG_LWTUNNEL_NEXT_TABLE.
func TestNextTableInstallEOPNOTSUPPWrapsOperatorError(t *testing.T) {
	withStubbedLoopbackIndex(t)

	prefix := netip.MustParsePrefix("192.0.2.0/24")
	route := RichRoute{
		Prefix:         prefix,
		TableID:        1001,
		NextHopTableID: 254,
		RouteType:      events.RouteTypeUnicast,
	}

	assertWrapped := func(t *testing.T, err error) {
		t.Helper()
		require.Error(t, err)
		assert.True(t, errors.Is(err, unix.EOPNOTSUPP))
		opErr, ok := errors.AsType[*opererr.Error](err)
		require.True(t, ok, "err %T is not *opererr.Error", err)
		assert.Equal(t, "ze doctor", opErr.Fix())
		msg := err.Error()
		for _, want := range []string{
			prefix.String(),
			"CONFIG_LWTUNNEL_NEXT_TABLE",
			"run Ze on Ze's own kernel (-ze)",
			"ze doctor",
		} {
			assert.True(t, strings.Contains(msg, want), "error %q missing %q", msg, want)
		}
	}

	t.Run("addRichRoute EOPNOTSUPP", func(t *testing.T) {
		handle := &recordingNextTableNetlinkHandle{addErr: unix.EOPNOTSUPP}
		backend := &netlinkBackend{handle: handle}
		err := backend.addRichRoute(route)
		assertWrapped(t, err)
		require.Len(t, handle.added, 1)
	})

	t.Run("replaceRichRoute EOPNOTSUPP", func(t *testing.T) {
		handle := &recordingNextTableNetlinkHandle{
			replaceErr: unix.EOPNOTSUPP,
			listed:     []netlink.Route{{Protocol: rtprotZE, Priority: 0}},
		}
		backend := &netlinkBackend{handle: handle}
		err := backend.replaceRichRoute(route)
		assertWrapped(t, err)
		assert.Equal(t, 1, handle.replaceCalls)
	})

	t.Run("non-EOPNOTSUPP passes through unchanged", func(t *testing.T) {
		handle := &recordingNextTableNetlinkHandle{addErr: unix.EINVAL}
		backend := &netlinkBackend{handle: handle}
		err := backend.addRichRoute(route)
		require.ErrorIs(t, err, unix.EINVAL)
		_, isOper := errors.AsType[*opererr.Error](err)
		assert.False(t, isOper)
	})
}
