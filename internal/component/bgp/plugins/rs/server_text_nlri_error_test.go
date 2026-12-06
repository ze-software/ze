// Design: docs/architecture/api/text-format.md -- lockstep parsing of <nlri-error> in bgp-rs.
// Related: server_text.go -- parseTextNLRIOps, parseTextUpdateFamilies, consumeTextNLRIError.

package rs

import (
	"encoding/binary"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/format"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/component/plugin"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/bgp/msgtype"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestParseTextNLRIOpsWithNLRIError verifies that parseTextNLRIOps and
// parseTextUpdateFamilies terminate preceding <nlri-section> entries cleanly at
// top-level `nlri-error`, consume its fields without misparsing them as
// prefixes, and continue parsing any subsequent <nlri-section>.
//
// VALIDATES: AC-6 of plan/release/fixes/spec-bgp-one-off-defects-1-bgp-engine.md.
// PREVENTS: `nlri-error` tokens leaking into preceding NLRI slices or breaking
// parsing of valid families on the same UPDATE line.
func TestParseTextNLRIOpsWithNLRIError(t *testing.T) {
	t.Parallel()

	t.Run("nlri_section_before_and_after_nlri_error_with_next", func(t *testing.T) {
		t.Parallel()
		line := "peer 10.0.0.1 remote as 65001 received update 7 origin igp " +
			"next 10.0.0.1 nlri ipv4/unicast add 10.0.0.0/24 " +
			"next 2001:db8::1 nlri-error ipv6/unicast add truncated-prefix raw 8020010db8 " +
			"nlri ipv4/unicast del 172.16.0.0/16\n"

		ops := parseTextNLRIOps(line)
		require.Len(t, ops, 1)
		v4Ops := ops["ipv4/unicast"]
		require.Len(t, v4Ops, 2)
		assert.Equal(t, actionAdd, v4Ops[0].Action)
		assert.Equal(t, []any{"10.0.0.0/24"}, v4Ops[0].NLRIs)
		assert.Equal(t, actionDel, v4Ops[1].Action)
		assert.Equal(t, []any{"172.16.0.0/16"}, v4Ops[1].NLRIs)

		fams := parseTextUpdateFamilies(line)
		assert.Equal(t, map[family.Family]bool{family.IPv4Unicast: true}, fams)
	})

	t.Run("nlri_error_immediately_terminates_nlri_section_without_next", func(t *testing.T) {
		t.Parallel()
		line := "peer 10.0.0.1 remote as 65001 received update 8 " +
			"nlri ipv4/unicast add 10.0.0.0/24 " +
			"nlri-error ipv6/unicast del truncated-prefix raw 40fdab " +
			"nlri ipv4/unicast del 192.0.2.0/24\n"

		ops := parseTextNLRIOps(line)
		require.Len(t, ops, 1)
		v4Ops := ops["ipv4/unicast"]
		require.Len(t, v4Ops, 2)
		assert.Equal(t, actionAdd, v4Ops[0].Action)
		assert.Equal(t, []any{"10.0.0.0/24"}, v4Ops[0].NLRIs)
		assert.Equal(t, actionDel, v4Ops[1].Action)
		assert.Equal(t, []any{"192.0.2.0/24"}, v4Ops[1].NLRIs)
	})

	t.Run("standalone_spec_example_yields_no_misparsed_ops", func(t *testing.T) {
		t.Parallel()
		line := "peer 10.0.0.1 remote as 65001 received update 7 origin igp " +
			"next 2001:db8::1 nlri-error ipv6/unicast add truncated-prefix raw 8020010db8\n"

		assert.Empty(t, parseTextNLRIOps(line))
		assert.Empty(t, parseTextUpdateFamilies(line))
	})

	t.Run("truncated_nlri_error_does_not_swallow_following_nlri_section", func(t *testing.T) {
		t.Parallel()
		line := "peer 10.0.0.1 remote as 65001 received update 9 " +
			"nlri-error ipv6/unicast add truncated-prefix " +
			"nlri ipv4/unicast add 192.0.2.0/24\n"

		ops := parseTextNLRIOps(line)
		require.Len(t, ops, 1)
		require.Len(t, ops["ipv4/unicast"], 1)
		assert.Equal(t, actionAdd, ops["ipv4/unicast"][0].Action)
		assert.Equal(t, []any{"192.0.2.0/24"}, ops["ipv4/unicast"][0].NLRIs)
	})

	t.Run("roundtrip_from_format_append_message", func(t *testing.T) {
		t.Parallel()
		// Wire UPDATE carrying valid IPv4 body NLRI (10.1.0.0/24) alongside an
		// unsplit IPv6 MP_REACH_NLRI (truncated 128-bit prefix) and an unsplit
		// IPv6 MP_UNREACH_NLRI.
		mpReachVal := []byte{
			0, 2, 1, 16,
			0x20, 0x01, 0x0d, 0xb8, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 1,
			0,
			0x80, 0x20, 0x01, 0x0d, 0xb8,
		}
		mpUnreachVal := []byte{0, 2, 1, 0x40, 0xfd, 0xab}
		attrs := []byte{
			0x40, 1, 1, 0, // ORIGIN: IGP
			0x40, 2, 0, // AS_PATH: empty
			0x40, 3, 4, 10, 0, 0, 1, // NEXT_HOP: 10.0.0.1
		}
		attrs = append(attrs, 0x80, 14, byte(len(mpReachVal)))
		attrs = append(attrs, mpReachVal...)
		attrs = append(attrs, 0x80, 15, byte(len(mpUnreachVal)))
		attrs = append(attrs, mpUnreachVal...)

		nlriBytes := []byte{24, 10, 1, 0} // 10.1.0.0/24
		body := make([]byte, 4+len(attrs)+len(nlriBytes))
		binary.BigEndian.PutUint16(body[2:4], uint16(len(attrs)))
		copy(body[4:], attrs)
		copy(body[4+len(attrs):], nlriBytes)

		ctxID, err := bgpctx.Registry.Register(bgpctx.EncodingContextForASN4(true))
		require.NoError(t, err)
		wu := wireu.NewWireUpdate(body, ctxID)
		aw, err := wu.Attrs()
		require.NoError(t, err)

		peer := &plugin.PeerInfo{
			Address: netip.MustParseAddr("10.0.0.1"),
			PeerAS:  rpc.RemoteASOf(65001),
		}
		msg := bgptypes.RawMessage{
			Type:       msgtype.TypeUPDATE,
			RawBytes:   body,
			AttrsWire:  aw,
			WireUpdate: wu,
			MessageID:  7,
			Direction:  rpc.DirectionReceived,
		}
		rendered := string(format.AppendMessage(nil, peer, &msg, bgptypes.ContentConfig{
			Encoding: plugin.EncodingText,
			Format:   plugin.FormatParsed,
		}))

		assert.Contains(t, rendered, "next 2001:db8::1 nlri-error ipv6/unicast add truncated-prefix raw 8020010db8")
		assert.Contains(t, rendered, "nlri-error ipv6/unicast del truncated-prefix raw 40fdab")
		assert.Contains(t, rendered, "next 10.0.0.1 nlri ipv4/unicast add 10.1.0.0/24")

		ops := parseTextNLRIOps(rendered)
		require.Len(t, ops, 1)
		require.Len(t, ops["ipv4/unicast"], 1)
		assert.Equal(t, actionAdd, ops["ipv4/unicast"][0].Action)
		assert.Equal(t, []any{"10.1.0.0/24"}, ops["ipv4/unicast"][0].NLRIs)

		fams := parseTextUpdateFamilies(rendered)
		assert.Equal(t, map[family.Family]bool{family.IPv4Unicast: true}, fams)
	})
}
