// VALIDATES: standalone refusal by name, API 4/6 show-neighbor parsing, profile
// and mode selection, exact 5.0.15/6.0 byte rendering, selector evaluation,
// secret-free configuration allowlist, and batch/ACK ordering.
// PREVENTS: standalone bridge fabricating peer data, profile or column drift,
// secret leakage in configuration replies, prefix/local-address selector leaks,
// or out-of-order batch/ACK replies.

package bridge

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"log/slog"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/diagnostic"
)

// TestStandaloneShowNeighborRefusesByName proves that the standalone stdin/stdout
// runner refuses both API 4 `show neighbor summary` and API 6 `peer show` by
// name, names the bus endpoint remedy in its warning log, writes nothing to
// zeOut, and writes the `error` marker to the script's stdin.
func TestStandaloneShowNeighborRefusesByName(t *testing.T) {
	for _, tc := range []struct {
		name string
		line string
	}{
		{name: "api4-show-neighbor-summary", line: "show neighbor summary\n"},
		{name: "api6-peer-show", line: "peer show\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var logBuf bytes.Buffer
			prev := slog.Default()
			slog.SetDefault(slog.New(slog.NewTextHandler(&logBuf, &slog.HandlerOptions{Level: slog.LevelWarn})))
			t.Cleanup(func() { slog.SetDefault(prev) })

			var zeBuf strings.Builder
			var pluginBuf strings.Builder
			zeOut := &syncWriter{w: &zeBuf}
			pending := newPendingResponses()

			b := NewBridge([]string{"echo"})
			b.running = true
			b.pluginToZebgp(context.Background(), strings.NewReader(tc.line), &pluginBuf, zeOut, pending)

			assert.Empty(t, zeBuf.String(), "standalone refusal must not dispatch anything to ze")
			assert.Equal(t, "error\n", pluginBuf.String(), "script stdin must receive the error marker")
			assert.Contains(t, logBuf.String(), strconv.Quote(errShowNeighborStandalone.Error()), "log must carry the named standalone refusal and bus endpoint remedy")
			assert.Contains(t, logBuf.String(), diagnostic.CodeDoctorPluginRequestRefused, "log must carry the refusal doctor code")
		})
	}
}

// TestShowNeighborParsingAndProfiles checks API 4 and API 6 translation,
// profile/mode precedence, exact IP and qualified bracket selectors,
// bypass of route-scoping (`NoPeers: true`), empty matches, and malformed input
// rejection.
func TestShowNeighborParsingAndProfiles(t *testing.T) {
	tr := Translator{NoPeers: true}

	t.Run("api4-summary-bypasses-route-scope", func(t *testing.T) {
		assert.Equal(t, APIV4, CommandAPIVersion("show neighbor summary"))
		got, err := tr.Line("show neighbor summary")
		require.NoError(t, err)
		assert.Equal(t, LocalShowNeighbor, got.Local)
		require.NotNil(t, got.ShowNeighbor)
		assert.False(t, got.ShowNeighbor.API6)
		assert.Equal(t, ShowNeighborModeSummary, got.ShowNeighbor.Mode)
		assert.False(t, got.ShowNeighbor.JSON)
		assert.False(t, got.ShowNeighbor.UsageOnly)
		assert.Equal(t, "show bgp peer | session-facts", ShowNeighborCommand(got.ShowNeighbor))
	})

	t.Run("api4-json-anywhere-and-mode-precedence", func(t *testing.T) {
		for _, tc := range []struct {
			line     string
			wantMode ShowNeighborMode
			wantJSON bool
			wantAddr string
		}{
			{"show neighbor json", ShowNeighborModeNone, true, ""},
			{"show neighbor 192.0.2.1 json", ShowNeighborModeNone, true, "192.0.2.1"},
			{"show neighbor json summary", ShowNeighborModeSummary, true, ""},
			{"show neighbor 192.0.2.1 extensive summary json", ShowNeighborModeSummary, true, "192.0.2.1"},
			{"show neighbor configuration extensive", ShowNeighborModeExtensive, false, ""},
			{"show neighbor configuration extensive summary", ShowNeighborModeSummary, false, ""},
			{"show neighbor configuration", ShowNeighborModeConfiguration, false, ""},
		} {
			got, err := tr.Line(tc.line)
			require.NoError(t, err, tc.line)
			require.NotNil(t, got.ShowNeighbor, tc.line)
			assert.Equal(t, tc.wantMode, got.ShowNeighbor.Mode, tc.line)
			assert.Equal(t, tc.wantJSON, got.ShowNeighbor.JSON, tc.line)
			assert.False(t, got.ShowNeighbor.UsageOnly, tc.line)
			if tc.wantAddr == "" {
				assert.Empty(t, got.ShowNeighbor.Selectors, tc.line)
				assert.Equal(t, "show bgp peer | session-facts", ShowNeighborCommand(got.ShowNeighbor), tc.line)
			} else {
				require.Len(t, got.ShowNeighbor.Selectors, 1, tc.line)
				assert.Equal(t, netip.MustParseAddr(tc.wantAddr), got.ShowNeighbor.Selectors[0].Address, tc.line)
				assert.Equal(t, "show bgp peer | limit ip "+tc.wantAddr+" | session-facts", ShowNeighborCommand(got.ShowNeighbor), tc.line)
			}
		}
	})

	t.Run("api4-usage-only", func(t *testing.T) {
		for _, line := range []string{"show neighbor", "show neighbor 192.0.2.1"} {
			got, err := tr.Line(line)
			require.NoError(t, err, line)
			assert.Equal(t, LocalShowNeighbor, got.Local, line)
			require.NotNil(t, got.ShowNeighbor, line)
			assert.True(t, got.ShowNeighbor.UsageOnly, line)
			assert.Equal(t, ShowNeighborModeNone, got.ShowNeighbor.Mode, line)
			reply, err := ShowNeighborReply(APIV4, got.ShowNeighbor, nil)
			require.NoError(t, err, line)
			assert.Equal(t, showUsageReply, string(reply), line)
		}
	})

	t.Run("api6-bare-and-text-stays-json", func(t *testing.T) {
		for _, line := range []string{
			"peer show",
			"peer show summary",
			"peer show extensive",
			"peer show configuration text",
			"peer * show summary text",
		} {
			assert.Equal(t, APIV6, CommandAPIVersion(line), line)
			got, err := tr.Line(line)
			require.NoError(t, err, line)
			assert.Equal(t, LocalShowNeighbor, got.Local, line)
			require.NotNil(t, got.ShowNeighbor, line)
			assert.True(t, got.ShowNeighbor.API6, line)
			assert.True(t, got.ShowNeighbor.JSON, line)
			assert.Equal(t, "show bgp peer | session-facts", ShowNeighborCommand(got.ShowNeighbor), line)
		}
	})

	t.Run("api6-bracket-and-qualifiers-union-dedup", func(t *testing.T) {
		got, err := tr.Line("peer [ 192.0.2.1 local-as 65000 peer-as 65001 router-id 192.0.2.100 local-ip 192.0.2.100 family-allowed in-open, 192.0.2.1, 192.0.2.10 local-address 192.0.2.100 ] show extensive")
		require.NoError(t, err)
		require.NotNil(t, got.ShowNeighbor)
		assert.True(t, got.ShowNeighbor.API6)
		require.Len(t, got.ShowNeighbor.Selectors, 3)

		peers := sampleTwoLivePeers(t)
		reply, err := ShowNeighborReply(APIV6, got.ShowNeighbor, peers)
		require.NoError(t, err)
		var decoded []map[string]any
		require.NoError(t, json.Unmarshal(reply, &decoded))
		require.Len(t, decoded, 2, "overlapping bracket entries must deduplicate by peer identity in deterministic order")
		peer0, ok := decoded[0]["peer"].(map[string]any)
		require.True(t, ok)
		peer1, ok := decoded[1]["peer"].(map[string]any)
		require.True(t, ok)
		assert.Equal(t, "192.0.2.1", peer0["address"])
		assert.Equal(t, "192.0.2.10", peer1["address"])
	})

	t.Run("api6-asdot-selector-qualifiers", func(t *testing.T) {
		got, err := tr.Line("peer 192.0.2.1 local-as 0.65000 peer-as 1.1 show")
		require.NoError(t, err)
		require.NotNil(t, got.ShowNeighbor)
		require.Len(t, got.ShowNeighbor.Selectors, 1)
		assert.True(t, got.ShowNeighbor.Selectors[0].HasLocalAS)
		assert.Equal(t, uint32(65000), got.ShowNeighbor.Selectors[0].LocalAS)
		assert.True(t, got.ShowNeighbor.Selectors[0].HasPeerAS)
		assert.Equal(t, uint32(65537), got.ShowNeighbor.Selectors[0].PeerAS)
	})

	t.Run("exact-ip-never-matches-prefix-or-local-address", func(t *testing.T) {
		peers := sampleTwoLivePeers(t)
		// 192.0.2.1 must NOT match 192.0.2.10 in any view (check distinct peer 2 AS 65002
		// and exact remote-address tokens so local-address 192.0.2.100 is not a false substring hit).
		for _, mode := range []string{"summary", "extensive", "configuration", "json"} {
			got, err := tr.Line("show neighbor 192.0.2.1 " + mode)
			require.NoError(t, err)
			reply, err := ShowNeighborReply(APIV4, got.ShowNeighbor, peers)
			require.NoError(t, err)
			text := string(reply)
			assert.Contains(t, text, "192.0.2.1", mode)
			assert.Contains(t, text, "65001", mode)
			assert.NotContains(t, text, "65002", mode)
			assert.NotContains(t, text, "192.0.2.10 ", mode)
			assert.NotContains(t, text, "\"192.0.2.10\"", mode)
			assert.NotContains(t, text, "Neighbor 192.0.2.10\n", mode)
			assert.NotContains(t, text, "neighbor 192.0.2.10 {", mode)
		}
		// Local address 192.0.2.100 must match NO peer by remote address.
		gotLocal, err := tr.Line("show neighbor 192.0.2.100 json")
		require.NoError(t, err)
		replyLocal, err := ShowNeighborReply(APIV4, gotLocal.ShowNeighbor, peers)
		require.NoError(t, err)
		assert.Equal(t, "[]\n", string(replyLocal))

		// Qualified family-allowed != in-open matches no Ze peer.
		gotBadFam, err := tr.Line("peer 192.0.2.1 family-allowed ipv4-unicast show")
		require.NoError(t, err)
		_, err = ShowNeighborReply(APIV6, gotBadFam.ShowNeighbor, peers)
		require.ErrorIs(t, err, errSelectorMatchesNoPeer)
	})

	t.Run("empty-match-api6-error-vs-legacy-empty", func(t *testing.T) {
		peers := sampleTwoLivePeers(t)

		gotV6Miss, err := tr.Line("peer 192.0.2.99 show")
		require.NoError(t, err)
		_, err = ShowNeighborReply(APIV6, gotV6Miss.ShowNeighbor, peers)
		require.ErrorIs(t, err, errSelectorMatchesNoPeer)

		gotV6QualMiss, err := tr.Line("peer * peer-as 65999 show")
		require.NoError(t, err)
		_, err = ShowNeighborReply(APIV6, gotV6QualMiss.ShowNeighbor, peers)
		require.ErrorIs(t, err, errSelectorMatchesNoPeer)

		gotV6Bare, err := tr.Line("peer show")
		require.NoError(t, err)
		replyBare, err := ShowNeighborReply(APIV6, gotV6Bare.ShowNeighbor, nil)
		require.NoError(t, err)
		assert.Equal(t, "[]\n", string(replyBare))

		gotV4JSON, err := tr.Line("show neighbor 192.0.2.99 json")
		require.NoError(t, err)
		replyV4JSON, err := ShowNeighborReply(APIV4, gotV4JSON.ShowNeighbor, peers)
		require.NoError(t, err)
		assert.Equal(t, "[]\n", string(replyV4JSON))

		gotV4Summary, err := tr.Line("show neighbor 192.0.2.99 summary")
		require.NoError(t, err)
		replyV4Summary, err := ShowNeighborReply(APIV4, gotV4Summary.ShowNeighbor, peers)
		require.NoError(t, err)
		assert.Equal(t, showSummaryHeader, string(replyV4Summary))

		for _, mode := range []string{"extensive", "configuration"} {
			gotV4Text, err := tr.Line("show neighbor 192.0.2.99 " + mode)
			require.NoError(t, err)
			replyV4Text, err := ShowNeighborReply(APIV4, gotV4Text.ShowNeighbor, peers)
			require.NoError(t, err)
			assert.Empty(t, string(replyV4Text), mode)
		}
	})

	t.Run("rejects-malformed-inputs", func(t *testing.T) {
		for _, bad := range []string{
			"show neighbor not-an-ip summary",
			"show neighbor 192.0.2.1/24 summary",
			"show neighbor 192.0.2.1 bogus",
			"peer not-an-ip show",
			"peer 999.999.999.999 show",
			"peer 192.0.2.1/24 show",
			"peer 192.0.2.1 local-as nope show",
			"peer 192.0.2.1 local-as show",
			"peer 192.0.2.1 router-id ::1 show",
			"peer [ 192.0.2.1 show",
			"peer [] show",
			"peer * show bogus",
		} {
			_, err := tr.Line(bad)
			require.ErrorIs(t, err, errInvalidShowNeighbor, bad)
		}
	})
}

// TestShowNeighborReplyBytes checks exact 5.0.15 and 6.0 rendering across
// summary, extensive, configuration (allowlist & zero secrets), and JSON views,
// covering SHA-256 reference fixtures, FSM states (ESTABLISHED, IDLE, DISABLED),
// configured-only rows, distinct local/remote OPEN offers, ADD-PATH directions,
// prefixes, duration notation, and both text/JSON event encoders.
func TestShowNeighborReplyBytes(t *testing.T) {
	t.Run("5.0.15-summary-and-json-match-pinned-sha256", func(t *testing.T) {
		peers := sampleTwoLivePeers(t)

		// 5.0.15 summary reference fixture (spec SHA-256).
		sumReply, err := ShowNeighborReply(APIV4, &ShowNeighborQuery{Mode: ShowNeighborModeSummary}, peers)
		require.NoError(t, err)
		wantSummary := "" +
			"Peer            AS        up/down state       |     #sent     #recvd\n" +
			"192.0.2.1       65001     0:01:01 established           7          2\n" +
			"192.0.2.10      65002        down idle                  0          0\n"
		assert.Equal(t, wantSummary, string(sumReply))
		assert.Equal(t,
			"5119d2cefbf38f647ce23dd85676efbb8989867cffd907cae8a8041f00464d7c",
			sha256Hex(string(sumReply)+"done\n"),
		)

		// 5.0.15 JSON reference fixture (spec SHA-256).
		jsonReply, err := ShowNeighborReply(APIV4, &ShowNeighborQuery{JSON: true}, peers)
		require.NoError(t, err)
		assert.Equal(t,
			"fece6774e5f6e5422a071722cc3dddd1a86c9f73448f3378fc106d4340d0cb60",
			sha256Hex(string(jsonReply)+"done\n"),
		)
		assert.NotContains(t, string(jsonReply), `"prefixes"`)
	})

	t.Run("5.0.15-extensive-sections-and-fsm-never-disabled", func(t *testing.T) {
		peers := sampleRichPeers(t)
		reply, err := ShowNeighborReply(APIV4, &ShowNeighborQuery{Mode: ShowNeighborModeExtensive}, peers)
		require.NoError(t, err)
		text := string(reply)

		// Live peers present; configured-only peer omitted.
		assert.Contains(t, text, "Neighbor 192.0.2.1\n")
		assert.Contains(t, text, "Neighbor 192.0.2.10\n")
		assert.Contains(t, text, "Neighbor 192.0.2.11\n")
		assert.NotContains(t, text, "Neighbor 192.0.2.20\n", "configured-only peer must be omitted from extensive")

		// API 4 never renders DISABLED even for operator-shutdown peer.
		assert.NotContains(t, text, "DISABLED")

		// Exact section order for first peer.
		p1End := strings.Index(text, "Neighbor 192.0.2.10")
		require.Greater(t, p1End, 0)
		p1 := text[:p1End]
		secOrder := []string{
			"    Session                         Local\n",
			"    Setup                           Local          Remote\n",
			"    Capability                      Local          Remote\n",
			"    Families                        Local          Remote        Add-Path\n",
			"    Message Statistic                Sent        Received\n",
		}
		prevIdx := -1
		for _, sec := range secOrder {
			idx := strings.Index(p1, sec)
			require.Greater(t, idx, prevIdx, "section %q out of order in:\n%s", sec, p1)
			prevIdx = idx
		}

		// Distinct OPEN identities, capability order, families, ADD-PATH, messages.
		assert.Contains(t, p1, "    ID                           10.0.0.1        10.0.0.2\n")
		assert.Contains(t, p1, "    Hold-time                         180              90\n")
		assert.Contains(t, p1, "    AS4                           enabled         enabled\n")
		assert.Contains(t, p1, "    Route Refresh                 enabled        disabled\n")
		assert.Contains(t, p1, "    Multi Session                disabled        disabled\n")
		assert.Contains(t, p1, "    Operational                  disabled        disabled\n")
		assert.Contains(t, p1, "    ADD-PATH                 send/receive            send\n")
		assert.Contains(t, p1, "    Extended Message              enabled        disabled\n")
		assert.Contains(t, p1, "    Graceful Restart                  120        disabled\n")
		assert.Contains(t, p1, "    ipv4 unicast                  enabled         enabled         receive\n")
		assert.Contains(t, p1, "    ipv6 unicast                  enabled        disabled        disabled\n")
		assert.Contains(t, p1, "    ipv4 nlri-mpls                enabled         enabled        disabled\n")
		assert.Contains(t, p1, "    open                                1               1\n")
		assert.Contains(t, p1, "    notification                        0               0\n")
		assert.Contains(t, p1, "    keepalive                           3               3\n")
		assert.Contains(t, p1, "    update                              7               2\n")
		assert.Contains(t, p1, "    refresh                             1               0\n")
		assert.Contains(t, p1, "    total                              12               6\n")
	})

	t.Run("5.0.15-configuration-allowlist-and-zero-secrets", func(t *testing.T) {
		rawJSON := `{
			"peers": [
				{
					"live": true,
					"canonical-path": "/bgp/peer/p1",
					"address": "192.0.2.1",
					"configured-port": 179,
					"state": "established",
					"state-reason": "none",
					"uptime-seconds": 61,
					"local-address": "192.0.2.100",
					"configured-local-address": "192.0.2.100",
					"local-as": 65000,
					"peer-as": 65001,
					"router-id": "10.0.0.1",
					"local-hold-time": 180,
					"passive": true,
					"ttl": 255,
					"gtsm-min-ttl": 254,
					"md5-password": "SUPER-SECRET-KEY-999",
					"tcp-ao-key": "TCPAO-SECRET-KEY-999",
					"api": {"processes": ["other-script"]},
					"local-capabilities": {
						"as4": true,
						"route-refresh": true,
						"extended-message": true,
						"graceful-restart": true,
						"graceful-restart-time": 120
					},
					"configured-families": ["ipv4/unicast", "ipv4/mvpn"],
					"add-path": {
						"configured": {
							"ipv4/unicast": {"send": true, "receive": true}
						}
					}
				},
				{
					"live": false,
					"canonical-path": "/bgp/peer/cfgonly",
					"address": "192.0.2.20",
					"configured-port": 179,
					"local-as": 65000,
					"peer-as": 65020,
					"router-id": "10.0.0.1",
					"local-hold-time": 90,
					"local-capabilities": {
						"as4": true,
						"extended-message": false
					},
					"configured-families": ["ipv6/unicast"]
				}
			]
		}`
		peers, err := ParseShowNeighborPeers([]byte(rawJSON))
		require.NoError(t, err)
		require.Len(t, peers, 2)

		reply, err := ShowNeighborReply(APIV4, &ShowNeighborQuery{Mode: ShowNeighborModeConfiguration}, peers)
		require.NoError(t, err)
		text := string(reply)

		// Must NEVER leak credentials or other scripts' API config.
		assert.NotContains(t, text, "SUPER-SECRET-KEY-999")
		assert.NotContains(t, text, "TCPAO-SECRET-KEY-999")
		assert.NotContains(t, text, "md5")
		assert.NotContains(t, text, "other-script")

		want := "" +
			"neighbor 192.0.2.1 {\n" +
			"    router-id 10.0.0.1;\n" +
			"    local-address 192.0.2.100;\n" +
			"    local-as 65000;\n" +
			"    peer-as 65001;\n" +
			"    hold-time 180;\n" +
			"    passive true;\n" +
			"    outgoing-ttl 255;\n" +
			"    incoming-ttl 254;\n" +
			"    capability {\n" +
			"        asn4 enable;\n" +
			"        route-refresh enable;\n" +
			"        extended-message enable;\n" +
			"        graceful-restart 120;\n" +
			"        add-path send/receive;\n" +
			"    }\n" +
			"    family {\n" +
			"        ipv4 unicast;\n" +
			"        ipv4 mcast-vpn;\n" +
			"    }\n" +
			"}\n" +
			"neighbor 192.0.2.20 {\n" +
			"    router-id 10.0.0.1;\n" +
			"    local-address auto;\n" +
			"    local-as 65000;\n" +
			"    peer-as 65020;\n" +
			"    hold-time 90;\n" +
			"    capability {\n" +
			"        asn4 enable;\n" +
			"        route-refresh disable;\n" +
			"        extended-message disable;\n" +
			"        graceful-restart disable;\n" +
			"        add-path disable;\n" +
			"    }\n" +
			"    family {\n" +
			"        ipv6 unicast;\n" +
			"    }\n" +
			"}\n"
		assert.Equal(t, want, text)
	})

	t.Run("6.0-json-vs-5.0-json-distinct-opens-fsm-configured-only-and-caps-rule", func(t *testing.T) {
		peers := sampleRichPeers(t)

		// API 6 JSON includes all 4 rows (3 live + 1 configured-only).
		v6Reply, err := ShowNeighborReply(APIV6, &ShowNeighborQuery{API6: true, JSON: true}, peers)
		require.NoError(t, err)
		v6Text := string(v6Reply)
		assert.True(t, strings.HasSuffix(v6Text, "]\n"))

		// Verify exact key order on live row 0 and Python-style separators.
		var v6Rows []map[string]any
		require.NoError(t, json.Unmarshal(v6Reply, &v6Rows))
		require.Len(t, v6Rows, 4)

		// Row 0: Established with distinct OPENs, ADD-PATH, and prefixes.
		assert.Equal(t, "up", v6Rows[0]["state"])
		assert.Equal(t, float64(61), v6Rows[0]["duration"])
		assert.Equal(t, "ESTABLISHED", v6Rows[0]["fsm"])
		assert.Equal(t, map[string]any{"received": float64(8), "withdrawn": float64(3)}, v6Rows[0]["prefixes"])
		// API 6 capabilities aggregate requires BOTH sides enabled:
		// local has asn4, route-refresh, add-path, extended-message, graceful-restart;
		// remote has asn4, add-path (send) -> intersection is ["asn4", "add-path"].
		assert.Equal(t, []any{"asn4", "add-path"}, v6Rows[0]["capabilities"])
		assert.Equal(t, []any{"ipv4 unicast", "ipv4 nlri-mpls"}, v6Rows[0]["families"])
		assert.Equal(t, map[string]any{
			"ipv4 unicast":   "receive",
			"ipv6 unicast":   "disabled",
			"ipv4 nlri-mpls": "disabled",
		}, v6Rows[0]["add-path"])
		// Verify top-level key order in raw bytes of row 0.
		row0Prefix := `[{"state": "up", "duration": 61, "fsm": "ESTABLISHED", "local": {"capabilities": {"asn4": true, "route-refresh": true, "multi-session": false, "operational": false, "add-path": "send/receive", "extended-message": true, "graceful-restart": 120}, "families": {"ipv4 unicast": true, "ipv6 unicast": true, "ipv4 nlri-mpls": true}, "add-path": {"ipv4 unicast": false, "ipv6 unicast": false, "ipv4 nlri-mpls": false}, "address": "192.0.2.100", "as": 65000, "id": "10.0.0.1", "hold": 180}, "peer": {"capabilities": {"asn4": true, "route-refresh": false, "multi-session": false, "operational": false, "add-path": "send", "extended-message": false, "graceful-restart": false}, "families": {"ipv4 unicast": true, "ipv6 unicast": false, "ipv4 nlri-mpls": true}, "add-path": {"ipv4 unicast": true, "ipv6 unicast": false, "ipv4 nlri-mpls": false}, "address": "192.0.2.1", "as": 65001, "id": "10.0.0.2", "hold": 90}, "messages": {"sent": {"open": 1, "notification": 0, "keepalive": 3, "update": 7, "refresh": 1, "total": 12}, "received": {"open": 1, "notification": 0, "keepalive": 3, "update": 2, "refresh": 0, "total": 6}}, "capabilities": ["asn4", "add-path"], "families": ["ipv4 unicast", "ipv4 nlri-mpls"], "add-path": {"ipv4 unicast": "receive", "ipv6 unicast": "disabled", "ipv4 nlri-mpls": "disabled"}, "prefixes": {"received": 8, "withdrawn": 3}}`
		assert.True(t, strings.HasPrefix(v6Text, row0Prefix), "row 0 bytes mismatch:\ngot:  %s\nwant: %s", v6Text, row0Prefix)

		// Row 1: Ordinary Idle after prior establish -> duration = downtime-seconds, fsm = IDLE, pre-OPEN nulls.
		assert.Equal(t, "down", v6Rows[1]["state"])
		assert.Equal(t, float64(42), v6Rows[1]["duration"])
		assert.Equal(t, "IDLE", v6Rows[1]["fsm"])
		// Configured ADD-PATH before OPEN -> null in local/peer/top-level add-path.
		row1AddPath, ok := v6Rows[1]["add-path"].(map[string]any)
		require.True(t, ok)
		assert.Nil(t, row1AddPath["ipv4 unicast"])
		row1Local, ok := v6Rows[1]["local"].(map[string]any)
		require.True(t, ok)
		row1LocalAddPath, ok := row1Local["add-path"].(map[string]any)
		require.True(t, ok)
		assert.Nil(t, row1LocalAddPath["ipv4 unicast"])
		row1Peer, ok := v6Rows[1]["peer"].(map[string]any)
		require.True(t, ok)
		row1PeerAddPath, ok := row1Peer["add-path"].(map[string]any)
		require.True(t, ok)
		assert.Nil(t, row1PeerAddPath["ipv4 unicast"])

		// Row 2: Operator-shutdown Idle (never established) -> duration = 0, fsm = DISABLED in API 6.
		assert.Equal(t, "down", v6Rows[2]["state"])
		assert.Equal(t, float64(0), v6Rows[2]["duration"])
		assert.Equal(t, "DISABLED", v6Rows[2]["fsm"])

		// Row 3: Configured-only peer -> exact 4-field flat object in API 6.
		wantCfgOnly := `{"peer-address": "192.0.2.20", "local-address": null, "peer-as": 65020, "local-as": 65000}]` + "\n"
		assert.True(t, strings.HasSuffix(v6Text, wantCfgOnly), "configured-only row mismatch:\ngot:  %s", v6Text)

		// API 4 JSON omits configured-only row, omits prefixes, uses IDLE for operator-shutdown,
		// and includes remote-enabled capabilities even when local is disabled.
		// Give peer 0 remote graceful-restart while local graceful-restart is disabled to verify the 5.0.15 aggregate rule.
		peers[0].LocalCapabilities.GracefulRestart = false
		peers[0].RemoteCapabilities.GracefulRestart = true
		peers[0].RemoteCapabilities.GracefulRestartTime = 90
		v4Reply, err := ShowNeighborReply(APIV4, &ShowNeighborQuery{JSON: true}, peers)
		require.NoError(t, err)
		var v4Rows []map[string]any
		require.NoError(t, json.Unmarshal(v4Reply, &v4Rows))
		require.Len(t, v4Rows, 3, "API 4 JSON must omit configured-only rows")
		assert.NotContains(t, v4Rows[0], "prefixes")
		assert.Equal(t, []any{"asn4", "add-path", "graceful-restart"}, v4Rows[0]["capabilities"], "API 4 aggregate includes remote-enabled capabilities")
		assert.Equal(t, "IDLE", v4Rows[2]["fsm"], "API 4 must render IDLE, never DISABLED")

		// Verify API 6 aggregate excludes remote-only graceful-restart.
		v6Check, err := ShowNeighborReply(APIV6, &ShowNeighborQuery{API6: true, JSON: true}, peers)
		require.NoError(t, err)
		var v6CheckRows []map[string]any
		require.NoError(t, json.Unmarshal(v6Check, &v6CheckRows))
		assert.Equal(t, []any{"asn4", "add-path"}, v6CheckRows[0]["capabilities"], "API 6 aggregate requires both sides enabled")
	})

	t.Run("duration-day-hour-minute-second-notation", func(t *testing.T) {
		assert.Equal(t, "0:00:00", formatShowNeighborDuration(0))
		assert.Equal(t, "0:01:01", formatShowNeighborDuration(61))
		assert.Equal(t, "1:01:01", formatShowNeighborDuration(3661))
		assert.Equal(t, "1 day, 1:01:01", formatShowNeighborDuration(86400+3661))
		assert.Equal(t, "2 days, 1:01:01", formatShowNeighborDuration(2*86400+3661))
	})

	t.Run("both-event-encoders-keep-command-reply-profile", func(t *testing.T) {
		peers := sampleTwoLivePeers(t)
		for _, enc := range []Encoder{EncoderText, EncoderJSON} {
			for _, tc := range []struct {
				name       string
				line       string
				wantPrefix string
			}{
				{"api4-summary", "show neighbor summary", "Peer            AS"},
				{"api4-json", "show neighbor json", `[{"state": "up"`},
				{"api6-bare", "peer show", `[{"state": "up"`},
				{"api6-summary-text", "peer show summary text", `[{"state": "up"`},
			} {
				t.Run(enc.String()+"-"+tc.name, func(t *testing.T) {
					var setting atomic.Uint32
					setting.Store(uint32(APIVersionAuto))
					log := slog.New(slog.DiscardHandler)
					ack := AckMode{enabled: true}
					var group Group
					lines := ScriptLines{
						Name:  "enc-check",
						Log:   log,
						API:   NewScriptVersion("enc-check", log, enc, &setting),
						Ack:   &ack,
						Group: &group,
					}
					runner := &replyRenderingRunner{peers: peers}
					var out bytes.Buffer
					lines.Batch(context.Background(), runner, &out, []string{tc.line})
					assert.True(t, strings.HasPrefix(out.String(), tc.wantPrefix), "got %q", out.String())
					assert.True(t, strings.HasSuffix(out.String(), "\ndone\n"), "got %q", out.String())
				})
			}
		}
	})

	t.Run("unreadable-session-facts-never-echoes-raw-bytes", func(t *testing.T) {
		_, err := ParseShowNeighborPeers([]byte(`{"peers":"SECRET-PAYLOAD-MARKER"}`))
		require.ErrorIs(t, err, errShowNeighborDetail)
		assert.NotContains(t, err.Error(), "SECRET-PAYLOAD-MARKER")
	})
}

type orderRecordingRunner struct {
	events   []string
	peers    []ShowNeighborPeer
	failShow bool
}

func (r *orderRecordingRunner) Dispatch(_ context.Context, command string) error {
	r.events = append(r.events, "dispatch:"+command)
	return nil
}

func (r *orderRecordingRunner) Flush(_ context.Context, selector string) error {
	r.events = append(r.events, "flush:"+selector)
	return nil
}

func (r *orderRecordingRunner) Status(context.Context, bool) ([]byte, BatchAnswer) {
	return nil, BatchAnswer{}
}

func (r *orderRecordingRunner) ShowNeighbor(_ context.Context, version APIVersion, query *ShowNeighborQuery) ([]byte, BatchAnswer) {
	r.events = append(r.events, "show:"+ShowNeighborCommand(query))
	if r.failShow {
		return nil, BatchAnswer{Failed: true, Error: errSelectorMatchesNoPeer.Error()}
	}
	reply, err := ShowNeighborReply(version, query, r.peers)
	if err != nil {
		return nil, BatchAnswer{Failed: true, Error: err.Error()}
	}
	return reply, BatchAnswer{}
}

type replyRenderingRunner struct {
	peers []ShowNeighborPeer
}

func (r *replyRenderingRunner) Dispatch(context.Context, string) error { return nil }
func (r *replyRenderingRunner) Flush(context.Context, string) error    { return nil }
func (r *replyRenderingRunner) Status(context.Context, bool) ([]byte, BatchAnswer) {
	return nil, BatchAnswer{}
}
func (r *replyRenderingRunner) ShowNeighbor(_ context.Context, version APIVersion, query *ShowNeighborQuery) ([]byte, BatchAnswer) {
	reply, err := ShowNeighborReply(version, query, r.peers)
	if err != nil {
		return nil, BatchAnswer{Failed: true, Error: err.Error()}
	}
	return reply, BatchAnswer{}
}

// TestShowNeighborBatchOrder verifies that ScriptLines.Batch settles all
// earlier commands before executing LocalShowNeighbor, writes reply bytes ahead
// of enabled ACKs, preserves full replies when acknowledgments are disabled
// (`disable-ack` and `silence-ack`), dispatches adjacent commands normally, and
// retains untranslated refusals for unknown commands.
func TestShowNeighborBatchOrder(t *testing.T) {
	t.Run("mixed-batch-order-and-reply-before-ack", func(t *testing.T) {
		var setting atomic.Uint32
		setting.Store(uint32(APIVersionAuto))
		log := slog.New(slog.DiscardHandler)
		ack := AckMode{enabled: true}
		var group Group

		lines := ScriptLines{
			Name:  "order",
			Log:   log,
			API:   NewScriptVersion("order", log, EncoderText, &setting),
			Ack:   &ack,
			Group: &group,
		}

		runner := &orderRecordingRunner{}
		var out bytes.Buffer
		lines.Batch(context.Background(), runner, &out, []string{
			"announce route 10.0.0.0/24 next-hop 192.0.2.1",
			"show neighbor json",
			"announce route 10.0.1.0/24 next-hop 192.0.2.1",
		})

		wantEvents := []string{
			"dispatch:send bgp * update text nhop 192.0.2.1 nlri add 10.0.0.0/24",
			"flush:*",
			"show:show bgp peer | session-facts",
			"dispatch:send bgp * update text nhop 192.0.2.1 nlri add 10.0.1.0/24",
			"flush:*",
		}
		assert.True(t, slices.Equal(wantEvents, runner.events), "got %v, want %v", runner.events, wantEvents)
		assert.Equal(t, "done\n[]\ndone\ndone\n", out.String())
	})

	t.Run("ack-disabled-still-emits-complete-payload", func(t *testing.T) {
		for _, tc := range []struct {
			name        string
			disableLine string
			wantPrefix  string
		}{
			{"disable-ack", "disable-ack", "done\n"},
			{"silence-ack", "silence-ack", ""},
		} {
			t.Run(tc.name, func(t *testing.T) {
				var setting atomic.Uint32
				setting.Store(uint32(APIVersionAuto))
				log := slog.New(slog.DiscardHandler)
				ack := AckMode{enabled: true}
				var group Group
				lines := ScriptLines{
					Name:  "noack",
					Log:   log,
					API:   NewScriptVersion("noack", log, EncoderText, &setting),
					Ack:   &ack,
					Group: &group,
				}
				runner := &orderRecordingRunner{peers: sampleTwoLivePeers(t)}
				var out bytes.Buffer
				lines.Batch(context.Background(), runner, &out, []string{
					tc.disableLine,
					"show neighbor summary",
					"announce route 10.0.2.0/24 next-hop 192.0.2.1",
				})
				wantSummary := "" +
					"Peer            AS        up/down state       |     #sent     #recvd\n" +
					"192.0.2.1       65001     0:01:01 established           7          2\n" +
					"192.0.2.10      65002        down idle                  0          0\n"
				assert.Equal(t, tc.wantPrefix+wantSummary, out.String())
				assert.Contains(t, runner.events, "dispatch:send bgp * update text nhop 192.0.2.1 nlri add 10.0.2.0/24")
			})
		}
	})

	t.Run("failed-query-and-unknown-command-preserve-adjacent-commands", func(t *testing.T) {
		var setting atomic.Uint32
		setting.Store(uint32(APIVersionAuto))
		log := slog.New(slog.DiscardHandler)
		ack := AckMode{enabled: true}
		var group Group
		lines := ScriptLines{
			Name:  "adjacent",
			Log:   log,
			API:   NewScriptVersion("adjacent", log, EncoderJSON, &setting),
			Ack:   &ack,
			Group: &group,
		}
		runner := &orderRecordingRunner{peers: sampleTwoLivePeers(t)}
		var out bytes.Buffer
		lines.Batch(context.Background(), runner, &out, []string{
			"peer 192.0.2.99 show",
			"peer * announce route 10.0.3.0/24 next-hop 192.0.2.1",
			"peer * frobnicate-unknown",
		})
		assert.Equal(t, []string{
			"show:show bgp peer | limit ip 192.0.2.99 | session-facts",
			"dispatch:send bgp * update text nhop 192.0.2.1 nlri add 10.0.3.0/24",
			"flush:*",
		}, runner.events)
		gotLines := strings.Split(strings.TrimSuffix(out.String(), "\n"), "\n")
		require.Len(t, gotLines, 4)
		assert.Equal(t, "error", gotLines[0])
		assert.Equal(t, "done", gotLines[1])
		assert.Contains(t, gotLines[2], `"error":`)
		assert.Equal(t, "error", gotLines[3])
	})
}

func sha256Hex(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

// sampleTwoLivePeers matches the spec's two-peer 5.0.15 synthetic fixture:
// 192.0.2.1 (AS 65001, Established 61s, 7 sent / 2 received UPDATEs) and
// 192.0.2.10 (AS 65002, Idle, never established), local 192.0.2.100 AS 65000.
func sampleTwoLivePeers(t *testing.T) []ShowNeighborPeer {
	t.Helper()
	raw := `{
		"peers": [
			{
				"live": true,
				"canonical-path": "/bgp/peer/p1",
				"address": "192.0.2.1",
				"configured-port": 179,
				"state": "established",
				"state-reason": "none",
				"uptime-seconds": 61,
				"downtime-seconds": 0,
				"has-established": true,
				"local-address": "192.0.2.100",
				"configured-local-address": "192.0.2.100",
				"local-as": 65000,
				"peer-as": 65001,
				"router-id": "192.0.2.100",
				"local-hold-time": 180,
				"remote-open-received": false,
				"local-capabilities": {
					"as4": true,
					"route-refresh": false,
					"extended-message": true,
					"graceful-restart": false
				},
				"configured-families": ["ipv4/unicast"],
				"session-messages": {
					"sent": {"open": 0, "notification": 0, "keepalive": 0, "update": 7, "refresh": 0, "total": 7},
					"received": {"open": 0, "notification": 0, "keepalive": 0, "update": 2, "refresh": 0, "total": 2}
				},
				"session-prefixes": {"received": 8, "withdrawn": 0}
			},
			{
				"live": true,
				"canonical-path": "/bgp/peer/p2",
				"address": "192.0.2.10",
				"configured-port": 179,
				"state": "idle",
				"state-reason": "none",
				"uptime-seconds": 0,
				"downtime-seconds": 0,
				"has-established": false,
				"local-address": "192.0.2.100",
				"configured-local-address": "192.0.2.100",
				"local-as": 65000,
				"peer-as": 65002,
				"router-id": "192.0.2.100",
				"local-hold-time": 180,
				"remote-open-received": false,
				"local-capabilities": {
					"as4": true,
					"route-refresh": false,
					"extended-message": true,
					"graceful-restart": false
				},
				"configured-families": ["ipv4/unicast"],
				"session-messages": {
					"sent": {"open": 0, "notification": 0, "keepalive": 0, "update": 0, "refresh": 0, "total": 0},
					"received": {"open": 0, "notification": 0, "keepalive": 0, "update": 0, "refresh": 0, "total": 0}
				},
				"session-prefixes": {"received": 0, "withdrawn": 0}
			}
		]
	}`
	peers, err := ParseShowNeighborPeers([]byte(raw))
	require.NoError(t, err)
	return peers
}

// TestBridgeNeighborFilterDataWait answers show neighbor for a peer that an
// import filter holds back.
//
// VALIDATES: the peer reads IDLE on both API versions.
// PREVENTS: an ExaBGP script reading DISABLED, which means the operator shut the
// peer down.
func TestBridgeNeighborFilterDataWait(t *testing.T) {
	for _, version := range []APIVersion{APIV4, APIV6} {
		peers := sampleRichPeers(t)
		peers[2].StateReason = "filter-data-wait"
		reply, err := ShowNeighborReply(version, &ShowNeighborQuery{API6: version == APIV6, JSON: true}, peers)
		require.NoError(t, err)
		var rows []map[string]any
		require.NoError(t, json.Unmarshal(reply, &rows))
		assert.Equal(t, "IDLE", rows[2]["fsm"], "API version %v", version)
	}
}

// TestBridgeNeighborAddressWait answers show neighbor for a peer whose local
// address is on no interface.
//
// VALIDATES: the peer reads IDLE on both API versions.
// PREVENTS: an ExaBGP script reading DISABLED, which means the operator shut the
// peer down.
//
// MUTATION: answer showValDisabledFSM for every idle peer, and the row reads
// DISABLED.
func TestBridgeNeighborAddressWait(t *testing.T) {
	for _, version := range []APIVersion{APIV4, APIV6} {
		peers := sampleRichPeers(t)
		peers[2].StateReason = "address-wait"
		reply, err := ShowNeighborReply(version, &ShowNeighborQuery{API6: version == APIV6, JSON: true}, peers)
		require.NoError(t, err)
		var rows []map[string]any
		require.NoError(t, json.Unmarshal(reply, &rows))
		assert.Equal(t, "IDLE", rows[2]["fsm"], "API version %v", version)
	}
}

// sampleRichPeers exercises all 4 peer kinds:
// 0: Established with distinct OPENs, ADD-PATH, prefixes, SAFI translation.
// 1: Ordinary Idle after prior establishment (downtime 42s) with configured ADD-PATH pre-OPEN.
// 2: Operator-shutdown Idle (never established).
// 3: Configured-only static peer (live=false).
func sampleRichPeers(t *testing.T) []ShowNeighborPeer {
	t.Helper()
	raw := `{
		"peers": [
			{
				"live": true,
				"canonical-path": "/bgp/peer/p1",
				"address": "192.0.2.1",
				"configured-port": 179,
				"state": "established",
				"state-reason": "none",
				"uptime-seconds": 61,
				"downtime-seconds": 0,
				"has-established": true,
				"local-address": "192.0.2.100",
				"configured-local-address": "192.0.2.100",
				"local-as": 65000,
				"peer-as": 65001,
				"router-id": "10.0.0.1",
				"remote-router-id": "10.0.0.2",
				"local-hold-time": 180,
				"remote-open-received": true,
				"remote-hold-time": 90,
				"local-capabilities": {
					"as4": true,
					"route-refresh": true,
					"extended-message": true,
					"graceful-restart": true,
					"graceful-restart-time": 120
				},
				"remote-capabilities": {
					"as4": true,
					"route-refresh": false,
					"extended-message": false,
					"graceful-restart": false
				},
				"negotiated-capabilities": {
					"complete": true,
					"as4": true,
					"route-refresh": false,
					"extended-message": false,
					"graceful-restart": false
				},
				"configured-families": ["ipv4/unicast", "ipv6/unicast", "ipv4/mpls-label"],
				"remote-families": ["ipv4/unicast", "ipv4/mpls-label"],
				"negotiated-families": ["ipv4/unicast", "ipv4/mpls-label"],
				"add-path": {
					"configured": {
						"ipv4/unicast": {"send": true, "receive": true}
					},
					"remote": {
						"ipv4/unicast": {"send": true, "receive": false}
					},
					"negotiated": {
						"ipv4/unicast": {"send": false, "receive": true}
					}
				},
				"session-messages": {
					"sent": {"open": 1, "notification": 0, "keepalive": 3, "update": 7, "refresh": 1, "total": 12},
					"received": {"open": 1, "notification": 0, "keepalive": 3, "update": 2, "refresh": 0, "total": 6}
				},
				"session-prefixes": {"received": 8, "withdrawn": 3}
			},
			{
				"live": true,
				"canonical-path": "/bgp/peer/p2",
				"address": "192.0.2.10",
				"configured-port": 179,
				"state": "idle",
				"state-reason": "connect-refused",
				"uptime-seconds": 0,
				"downtime-seconds": 42,
				"has-established": true,
				"local-address": "192.0.2.100",
				"configured-local-address": "192.0.2.100",
				"local-as": 65000,
				"peer-as": 65002,
				"router-id": "10.0.0.1",
				"local-hold-time": 180,
				"remote-open-received": false,
				"local-capabilities": {
					"as4": true,
					"extended-message": true
				},
				"configured-families": ["ipv4/unicast"],
				"add-path": {
					"configured": {
						"ipv4/unicast": {"send": true, "receive": false}
					}
				},
				"session-messages": {
					"sent": {"open": 0, "notification": 0, "keepalive": 0, "update": 0, "refresh": 0, "total": 0},
					"received": {"open": 0, "notification": 0, "keepalive": 0, "update": 0, "refresh": 0, "total": 0}
				},
				"session-prefixes": {"received": 0, "withdrawn": 0}
			},
			{
				"live": true,
				"canonical-path": "/bgp/peer/p3",
				"address": "192.0.2.11",
				"configured-port": 179,
				"state": "idle",
				"state-reason": "operator-shutdown",
				"uptime-seconds": 0,
				"downtime-seconds": 15,
				"has-established": false,
				"local-address": "192.0.2.100",
				"configured-local-address": "192.0.2.100",
				"local-as": 65000,
				"peer-as": 65003,
				"router-id": "10.0.0.1",
				"local-hold-time": 180,
				"remote-open-received": false,
				"local-capabilities": {
					"as4": true,
					"extended-message": true
				},
				"configured-families": ["ipv4/unicast"],
				"session-messages": {
					"sent": {"open": 0, "notification": 0, "keepalive": 0, "update": 0, "refresh": 0, "total": 0},
					"received": {"open": 0, "notification": 0, "keepalive": 0, "update": 0, "refresh": 0, "total": 0}
				},
				"session-prefixes": {"received": 0, "withdrawn": 0}
			},
			{
				"live": false,
				"canonical-path": "/bgp/peer/cfgonly",
				"address": "192.0.2.20",
				"configured-port": 179,
				"local-as": 65000,
				"peer-as": 65020,
				"router-id": "10.0.0.1",
				"local-hold-time": 90,
				"configured-families": ["ipv6/unicast"]
			}
		]
	}`
	peers, err := ParseShowNeighborPeers([]byte(raw))
	require.NoError(t, err)
	return peers
}
