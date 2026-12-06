// Design: docs/architecture/api/text-format.md -- unsplit MP NLRI nlri-error text rendering.
// Related: text_human.go -- appendFilterResultText, appendTextNLRIError, appendTextNLRIErrorReason.

package format

import (
	"bytes"
	"errors"
	"log/slog"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	bgpfilter "github.com/ze-software/ze/internal/component/bgp/filter"
	"github.com/ze-software/ze/internal/component/bgp/textparse"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/bgp/nlri"
	"github.com/ze-software/ze/internal/core/bgp/nlri/nlrisplit"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

type syncLogBuf struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncLogBuf) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncLogBuf) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func (b *syncLogBuf) Reset() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.buf.Reset()
}

func captureFormatLog(t *testing.T) *syncLogBuf {
	t.Helper()
	buf := &syncLogBuf{}
	lg := slog.New(slog.NewTextHandler(buf, &slog.HandlerOptions{Level: slog.LevelWarn}))
	override := func() *slog.Logger { return lg }
	prev := formatLoggerFunc.Swap(&override)
	t.Cleanup(func() {
		formatLoggerFunc.Store(prev)
	})
	return buf
}

// TestAppendFilterResultTextUnsplitMPNLRI verifies that an unsplit MP NLRI
// emits a top-level `nlri-error` section with a clean single-token reason and
// lowercase raw hex, logs a Warn with a registered doctor code, and preserves
// split `<nlri-section>` output untouched.
//
// VALIDATES: AC-6 of plan/release/fixes/spec-bgp-one-off-defects-1-bgp-engine.md.
// PREVENTS: appendFilterResultText silently dropping families with fam.SplitErr != nil.
func TestAppendFilterResultTextUnsplitMPNLRI(t *testing.T) {
	logs := captureFormatLog(t)
	peer := &plugin.PeerInfo{
		Address: netip.MustParseAddr("10.0.0.1"),
		PeerAS:  rpc.RemoteASOf(65001),
	}

	t.Run("announced_mp_reach_exact_example", func(t *testing.T) {
		logs.Reset()
		// AFI 2 (IPv6), SAFI 1 (unicast), next hop 2001:db8::1 (16 bytes),
		// reserved 0, NLRI [0x80 0x20 0x01 0x0d 0xb8] (128-bit prefix truncated to 4 bytes).
		mpReach := wireu.MPReachWire{
			0, 2, 1, 16,
			0x20, 0x01, 0x0d, 0xb8, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 1,
			0,
			0x80, 0x20, 0x01, 0x0d, 0xb8,
		}
		origin := attribute.OriginIGP
		result := bgpfilter.FilterResult{
			Attributes: map[attribute.AttributeCode]attribute.Attribute{
				attribute.AttrOrigin: origin,
			},
			MPReach: []wireu.MPReachWire{mpReach},
		}

		got := string(appendFilterResultText(nil, peer, result, 7, 0, 0, rpc.DirectionReceived, nil))
		want := "peer 10.0.0.1 remote as 65001 received update 7 origin igp next 2001:db8::1 nlri-error ipv6/unicast add truncated-prefix raw 8020010db8\n"
		require.Equal(t, want, got)

		logged := logs.String()
		assert.Contains(t, logged, "level=WARN")
		assert.Contains(t, logged, "code="+CodeDoctorBGPTextNLRIUnsplittable)
		assert.Contains(t, logged, "peer=10.0.0.1")
		assert.Contains(t, logged, "family=ipv6/unicast")
		assert.Contains(t, logged, "action=add")
	})

	t.Run("withdrawn_mp_unreach_omits_next", func(t *testing.T) {
		logs.Reset()
		// AFI 2, SAFI 1, withdrawn [0x40 0xfd 0xab] (64-bit prefix truncated to 2 bytes).
		mpUnreach := wireu.MPUnreachWire{0, 2, 1, 0x40, 0xfd, 0xab}
		result := bgpfilter.FilterResult{
			MPUnreach: []wireu.MPUnreachWire{mpUnreach},
		}

		got := string(appendFilterResultText(nil, peer, result, 8, 0, 0, rpc.DirectionReceived, nil))
		want := "peer 10.0.0.1 remote as 65001 received update 8 nlri-error ipv6/unicast del truncated-prefix raw 40fdab\n"
		require.Equal(t, want, got)

		logged := logs.String()
		assert.Contains(t, logged, "level=WARN")
		assert.Contains(t, logged, "code="+CodeDoctorBGPTextNLRIUnsplittable)
		assert.Contains(t, logged, "action=del")
	})

	t.Run("mixed_split_and_unsplit_preserves_nlri_section", func(t *testing.T) {
		logs.Reset()
		mpReach := wireu.MPReachWire{
			0, 2, 1, 16,
			0x20, 0x01, 0x0d, 0xb8, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 1,
			0,
			0x80, 0x20, 0x01, 0x0d, 0xb8,
		}
		mpUnreach := wireu.MPUnreachWire{0, 2, 1, 0x40, 0xfd, 0xab}
		result := bgpfilter.FilterResult{
			IPv4Announced: wireu.NewIPv4Reach([]byte{10, 0, 0, 1}, []byte{24, 192, 0, 2}),
			IPv4Withdrawn: wireu.NewIPv4Withdraw([]byte{16, 172, 16}),
			MPReach:       []wireu.MPReachWire{mpReach},
			MPUnreach:     []wireu.MPUnreachWire{mpUnreach},
		}

		got := string(appendFilterResultText(nil, peer, result, 9, 0, 0, rpc.DirectionReceived, nil))
		assert.Contains(t, got, "next 2001:db8::1 nlri-error ipv6/unicast add truncated-prefix raw 8020010db8")
		assert.Contains(t, got, "next 10.0.0.1 nlri ipv4/unicast add 192.0.2.0/24")
		assert.Contains(t, got, "nlri-error ipv6/unicast del truncated-prefix raw 40fdab")
		assert.Contains(t, got, "nlri ipv4/unicast del 172.16.0.0/16")
	})

	t.Run("reason_token_sanitization_and_doctor_registration", func(t *testing.T) {
		cases := []struct {
			name string
			err  error
			want string
		}{
			{"short_read", nlri.ErrShortRead, "truncated-prefix"},
			{"path_id_truncated", nlri.ErrPathIDTruncated, "truncated-path-id"},
			{"invalid_prefix", nlri.ErrInvalidPrefix, "invalid-prefix-length"},
			{"invalid_address", nlri.ErrInvalidAddress, "invalid-address"},
			{"unsupported_family", nlrisplit.ErrUnsupported, "unsupported-family"},
			{"generic_with_spaces", errors.New("nlrisplit: truncated EVPN at offset 3!"), "nlrisplit-truncated-evpn-at-offset-3"},
			{"keyword_collision_guard", errors.New("nlri"), "split-error"},
			{"punctuation_only", errors.New("   :::   "), "split-error"},
		}
		for _, tc := range cases {
			tok := string(appendTextNLRIErrorReason(nil, tc.err))
			assert.Equal(t, tc.want, tok, tc.name)
			assert.False(t, strings.ContainsAny(tok, " \t\r\n"), "reason token %q must have no whitespace", tok)
			assert.False(t, textparse.IsTopLevelKeyword(tok), "reason token %q must not collide with a top-level keyword", tok)
		}

		meta := diagnostic.Lookup(CodeDoctorBGPTextNLRIUnsplittable)
		require.NotNil(t, meta, "doctor code %s must be registered", CodeDoctorBGPTextNLRIUnsplittable)
		assert.NotEmpty(t, meta.Title)
		assert.NotEmpty(t, meta.Description)
		assert.True(t, slices.Contains(diagnostic.EventCodes(), CodeDoctorBGPTextNLRIUnsplittable),
			"doctor code %s must be registered as an event code", CodeDoctorBGPTextNLRIUnsplittable)
	})
}
