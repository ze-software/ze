package rib

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/storage"
	"github.com/ze-software/ze/internal/core/family"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// TestRIBJSONTerminalEqualsBareCommand proves that removing the RIB's `json`
// terminal word loses no route (A-11 and D-7 of
// spec-pipe-chain-honored-on-every-command-surface).
//
// METHOD: each subtest drains the source the removed terminal drained and
// builds the document that terminal built from it: one row per item, its peer
// and direction written by the test from the source item
// (removedTerminalDocument), under "routes", in source order. The command's
// answer is then compared with it. The first subtest names `| sent-received`,
// the scope holding both directions, because a line that names no scope reads
// the received routes alone (C-9 of spec-show-rib-5-bgp-rib). On that scope and
// on `| limit protocol` the two documents are equal, so `| json`, which the
// engine applies to the bare answer, renders what the word answered. On
// `| best` the comparison is the same family, prefix and winning peer per row.
func TestRIBJSONTerminalEqualsBareCommand(t *testing.T) {
	t.Run("request bgp rib query-routes", func(t *testing.T) {
		r := newTestRIBManager(t)
		seedShowRows(t, r, 3)
		setTestRibOutFamilyMap(&r.ribOut, 1, map[family.Family]map[string]*Route{
			family.IPv4Unicast: {
				"10.9.0.0/24": {Family: family.IPv4Unicast, Prefix: "10.9.0.0/24"},
			},
		})

		status, payload, err := r.handleCommand("request bgp rib query-routes", "*", nil, ribPipe(scopeSentReceived)...)
		require.NoError(t, err)
		require.Equal(t, statusDone, status)
		records, streaming := payload.(sdk.Records)
		require.True(t, streaming, "the bare command answers a walk, got %T", payload)

		source, release := r.newShowSource("*", scopeSentReceived, wholeTableRead{})
		want := removedTerminalDocument(t, source, release)
		require.Len(t, want["routes"], 4, "three received routes and one sent route were stored")
		assert.Equal(t, want, roundTrip(t, drainShowRecords(t, records)))
	})

	t.Run("show rib bmp", func(t *testing.T) {
		r := newTestRIBManager(t)
		attrBytes := concatBytes(testWireOriginIGP, testWireNextHop, testWireASPath65001)
		peerRIB := storage.NewPeerRIB("router1:peer1")
		peerRIB.Insert(family.IPv4Unicast, attrBytes, []byte{24, 10, 0, 1})
		peerRIB.Insert(family.IPv4Unicast, attrBytes, []byte{24, 10, 0, 2})
		r.ribInPool[bmpProtocolID]["router1:peer1"] = peerRIB

		status, payload, err := r.showProtocolPipeline("bmp", nil)
		require.NoError(t, err)
		require.Equal(t, statusDone, status)
		var bare map[string]any
		require.NoError(t, json.Unmarshal(mustMarshal(t, payload), &bare))

		r.peerMu.RLock()
		source := newProtocolInboundSource(r, bmpProtocolID, nil, wholeTableRead{})
		r.peerMu.RUnlock()
		want := removedTerminalDocument(t, source, source.release)
		require.Len(t, want["routes"], 2, "two protocol routes were stored")
		want["routes-total"] = float64(2)
		want["prefixes-total"] = float64(2)
		want["routes-selected"] = float64(0)
		assert.Equal(t, want, bare)
	})

	t.Run("show rib bgp | best", func(t *testing.T) {
		r := newTestRIBManager(t)
		seedBestPathFixture(t, r)

		status, payload, err := r.handleCommand(cmdShowRIB, "*", nil, sdk.PipeOperation{Name: pipeOpBest})
		require.NoError(t, err)
		require.Equal(t, statusDone, status)
		records, streaming := payload.(sdk.Records)
		require.True(t, streaming, "the bare command answers a walk, got %T", payload)

		source := newBestSource(r, "*", nil)
		var want []bestRowIdentity
		for {
			item, ok := source.Next()
			if !ok {
				break
			}
			want = append(want, bestRowIdentity{family: item.Family.String(), prefix: item.Prefix, peer: item.Peer})
		}
		source.release()
		require.Len(t, want, 2, "two prefixes were stored, so two best paths are elected")

		rows, isList := drainShowRecords(t, records)[showRowsEnvelopeKey].([]any)
		require.True(t, isList, "the bare command answers its best rows under routes")
		got := make([]bestRowIdentity, 0, len(rows))
		for _, raw := range rows {
			row, isRow := raw.(map[string]any)
			require.True(t, isRow)
			famName, _ := row["family"].(string)
			prefix, _ := row["prefix"].(string)
			attributes, _ := row[rowKeyAttributes].(map[string]any)
			peer, _ := attributes[rowKeyPeer].(string)
			got = append(got, bestRowIdentity{family: famName, prefix: prefix, peer: peer})
		}
		assert.Equal(t, want, got)
	})
}

// bestRowIdentity is what a best-path row and a route row of the removed
// terminal both say about one route: which family, which prefix, which peer won.
type bestRowIdentity struct {
	family string
	prefix string
	peer   string
}

// removedTerminalDocument builds, from source, the document the removed `json`
// terminal built, then gives the source back. It is the oracle of
// TestRIBJSONTerminalEqualsBareCommand and nothing else. It writes each row's
// peer and direction itself, from the source item, so a producer that answered
// either one wrongly differs from it.
func removedTerminalDocument(t *testing.T, source pipelineIterator, release func()) map[string]any {
	t.Helper()
	defer release()
	rows := make([]map[string]any, 0)
	for {
		item, ok := source.Next()
		if !ok {
			break
		}
		row := showRow(&item)
		attributes, isRecord := row[rowKeyAttributes].(map[string]any)
		require.True(t, isRecord, "a route row carries its attributes, got %v", row)
		attributes["peer"] = item.Peer
		attributes["direction"] = item.Direction.String()
		rows = append(rows, row)
	}
	return roundTrip(t, map[string]any{"routes": rows})
}

// roundTrip answers v as JSON decodes it, so two documents built from different
// Go types compare by what a caller reads.
func roundTrip(t *testing.T, v any) map[string]any {
	t.Helper()
	data, err := json.Marshal(v)
	require.NoError(t, err)
	var document map[string]any
	require.NoError(t, json.Unmarshal(data, &document))
	return document
}
