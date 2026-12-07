// Design: docs/architecture/api/json-format.md -- typed sent-receipt route-meta keys
// Related: text_update.go -- appendFullFromResult, AppendSentMessage

package format

import (
	"encoding/json"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/bgp/msgtype"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestAppendSentMessageTypedReceiptProvenanceAndSpoofRejection verifies that
// AppendSentMessage formats "config-static", "next-hop-self", and "selected"
// exclusively from the typed boolean fields on RawMessage, omits them when
// false, and ignores same-named entries placed in msg.Meta.
//
// VALIDATES: AC-6, AC-7 — zero-map internal sent-receipt scalars serialize as
// reserved kebab-case route-meta booleans at the full JSON boundary and cannot
// be spoofed through generic route metadata.
// PREVENTS: route policy spoofing config-static, next-hop-self, or selected, or
// external plugins missing those provenance flags over JSON.
func TestAppendSentMessageTypedReceiptProvenanceAndSpoofRejection(t *testing.T) {
	peer := plugin.PeerInfo{
		Address: netip.MustParseAddr("192.0.2.50"),
		PeerAS:  rpc.RemoteASOf(65001),
	}
	ctxID := testEncodingContext()
	body := buildTestUpdateBodyWithAttrs(netip.MustParsePrefix("203.0.113.0/24"), peer.Address, 0, 0, nil)
	wu := wireu.NewWireUpdate(body, ctxID)
	attrs, err := wu.Attrs()
	require.NoError(t, err)
	content := bgptypes.ContentConfig{Encoding: plugin.EncodingJSON, Format: plugin.FormatFull}

	baseMsg := bgptypes.RawMessage{
		Type:       msgtype.TypeUPDATE,
		Direction:  rpc.DirectionSent,
		MessageID:  99,
		RawBytes:   body,
		WireUpdate: wu,
		AttrsWire:  attrs,
	}

	t.Run("typed-fields-emitted-when-true", func(t *testing.T) {
		msg := baseMsg
		msg.SourceLocal = true
		msg.ConfigStatic = true
		msg.NextHopSelf = true
		msg.Selected = true
		msg.DirectOrigin = true

		encoded := AppendSentMessage(nil, &peer, &msg, content)
		var doc struct {
			BGP struct {
				RouteMeta map[string]any `json:"route-meta"`
			} `json:"bgp"`
		}
		require.NoError(t, json.Unmarshal(encoded, &doc))
		assert.Equal(t, true, doc.BGP.RouteMeta[bgptypes.SourceLocalMeta])
		assert.Equal(t, true, doc.BGP.RouteMeta[bgptypes.ConfigStaticMeta])
		assert.Equal(t, true, doc.BGP.RouteMeta[bgptypes.NextHopSelfMeta])
		assert.Equal(t, true, doc.BGP.RouteMeta[bgptypes.SelectedMeta])
		assert.Equal(t, true, doc.BGP.RouteMeta[bgptypes.DirectOriginMeta])
	})

	t.Run("omitted-when-false-and-spoofed-meta-ignored", func(t *testing.T) {
		msg := baseMsg
		msg.Meta = map[string]any{
			bgptypes.ConfigStaticMeta: true,
			bgptypes.NextHopSelfMeta:  true,
			bgptypes.SelectedMeta:     true,
			bgptypes.DirectOriginMeta: true,
			"tag.keep":                "ok",
		}

		encoded := AppendSentMessage(nil, &peer, &msg, content)
		var doc struct {
			BGP struct {
				RouteMeta map[string]any `json:"route-meta"`
			} `json:"bgp"`
		}
		require.NoError(t, json.Unmarshal(encoded, &doc))
		assert.NotContains(t, doc.BGP.RouteMeta, bgptypes.ConfigStaticMeta)
		assert.NotContains(t, doc.BGP.RouteMeta, bgptypes.NextHopSelfMeta)
		assert.NotContains(t, doc.BGP.RouteMeta, bgptypes.SelectedMeta)
		assert.NotContains(t, doc.BGP.RouteMeta, bgptypes.DirectOriginMeta)
		assert.Equal(t, "ok", doc.BGP.RouteMeta["tag.keep"])
	})
}
