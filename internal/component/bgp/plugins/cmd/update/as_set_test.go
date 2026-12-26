// Design: docs/architecture/api/commands.md -- update text AS_SET bridge grant gate.
// Related: update_text.go -- handleUpdateText, parseCommonAttributeText, errASSetNotAllowed.

package update

import (
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/component/plugin/process"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/opererr"
)

// TestUpdateTextASSetNeedsBridgeGrant proves AC-11's update-text gate.
//
// VALIDATES: update text accepts parenthesized AS_SET forms (`as-path [ 65001 ( 65002 65003 ) ]`,
// `as-path [ ( 3 4 ) ]`, and `as-path ( 3 4 )`) when ctx.Process is a verified
// `ze exabgp plugin` process, preserving the multi-segment AS_PATH (AS_SEQUENCE +
// AS_SET) in wire attributes and setting AllowASSet only on batches carrying an
// AS_SET; refuses the same inputs with an opererr naming RFC 9774 Section 3 when
// ctx.Process is nil, internal, or an arbitrary external plugin.
// PREVENTS: non-bridge callers originating AS_SET routes through update text, or
// flattening a bridge-originated AS_SET into an AS_SEQUENCE.
func TestUpdateTextASSetNeedsBridgeGrant(t *testing.T) {
	const (
		rfc9774Section3  = "RFC 9774 Section 3"
		mixedASSetLine   = "origin igp next-hop 192.0.2.1 as-path [ 65001 ( 65002 65003 ) ] nlri add 10.97.74.0/24"
		bracketedSetLine = "origin igp next-hop 192.0.2.1 as-path [ ( 3 4 ) ] nlri add 10.97.75.0/24"
		bareSetLine      = "origin igp next-hop 192.0.2.1 as-path ( 3 4 ) nlri add 10.97.76.0/24"
		plainSeqLine     = "origin igp next-hop 192.0.2.1 as-path [ 65001 65002 ] nlri add 10.97.77.0/24"
	)

	bridgeProc := process.NewProcess(plugin.PluginConfig{
		Name: "exabgp-compat",
		Run:  "ze exabgp plugin --family ipv4/unicast /bin/sh -c true",
	})
	require.True(t, bridgeProc.AllowsASSetOrigination())

	internalProc := process.NewProcess(plugin.PluginConfig{
		Name:     "bgp-rib",
		Internal: true,
	})
	require.False(t, internalProc.AllowsASSetOrigination())

	externalProc := process.NewProcess(plugin.PluginConfig{
		Name: "custom-plugin",
		Run:  "/usr/local/bin/custom-plugin --serve",
	})
	require.False(t, externalProc.AllowsASSetOrigination())

	t.Run("bridge process preserves multi-segment AS_SET and sets AllowASSet", func(t *testing.T) {
		cases := []struct {
			name     string
			line     string
			wantSegs []attribute.ASPathSegment
			wantFlag bool
		}{
			{
				name: "sequence followed by set",
				line: mixedASSetLine,
				wantSegs: []attribute.ASPathSegment{
					{Type: attribute.ASSequence, ASNs: []uint32{65001}},
					{Type: attribute.ASSet, ASNs: []uint32{65002, 65003}},
				},
				wantFlag: true,
			},
			{
				name: "bracketed set alone",
				line: bracketedSetLine,
				wantSegs: []attribute.ASPathSegment{
					{Type: attribute.ASSet, ASNs: []uint32{3, 4}},
				},
				wantFlag: true,
			},
			{
				name: "bare parenthesized set",
				line: bareSetLine,
				wantSegs: []attribute.ASPathSegment{
					{Type: attribute.ASSet, ASNs: []uint32{3, 4}},
				},
				wantFlag: true,
			},
			{
				name: "plain sequence leaves AllowASSet false",
				line: plainSeqLine,
				wantSegs: []attribute.ASPathSegment{
					{Type: attribute.ASSequence, ASNs: []uint32{65001, 65002}},
				},
				wantFlag: false,
			},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				reactor := &mockReactorBatch{}
				ctx := &plugindispatch.CommandContext{
					Server:  mustNewServer(&pluginserver.ServerConfig{}, reactor),
					Process: bridgeProc,
					Peer:    "*",
				}

				resp, err := handleUpdateText(ctx, strings.Fields(tc.line))
				require.NoError(t, err)
				require.NotNil(t, resp)
				assert.Equal(t, plugin.StatusDone, resp.Status)

				require.Len(t, reactor.announceCalls, 1)
				batch := reactor.announceCalls[0]
				assert.Equal(t, tc.wantFlag, batch.AllowASSet)
				require.NotNil(t, batch.Wire)

				_, _, rawASPath, found := attribute.AttrFind(batch.Wire.Packed(), attribute.AttrASPath)
				require.True(t, found, "AS_PATH attribute must be encoded in batch wire bytes")
				decoded, decErr := attribute.ParseASPath(rawASPath, true)
				require.NoError(t, decErr)
				assert.Equal(t, tc.wantSegs, decoded.Segments)
			})
		}
	})

	t.Run("non-bridge callers refused naming RFC 9774 Section 3", func(t *testing.T) {
		callers := []struct {
			name string
			proc *process.Process
		}{
			{name: "nil process (CLI or API)", proc: nil},
			{name: "internal plugin", proc: internalProc},
			{name: "arbitrary external plugin", proc: externalProc},
		}
		lines := []struct {
			name string
			line string
		}{
			{name: "sequence and set", line: mixedASSetLine},
			{name: "bracketed set", line: bracketedSetLine},
			{name: "bare set", line: bareSetLine},
		}

		for _, caller := range callers {
			for _, line := range lines {
				t.Run(caller.name+"/"+line.name, func(t *testing.T) {
					reactor := &mockReactorBatch{}
					ctx := &plugindispatch.CommandContext{
						Server:  mustNewServer(&pluginserver.ServerConfig{}, reactor),
						Process: caller.proc,
						Peer:    "*",
					}

					resp, err := handleUpdateText(ctx, strings.Fields(line.line))
					require.Error(t, err)
					require.NotNil(t, resp)
					assert.Equal(t, plugin.StatusError, resp.Status)
					assert.Empty(t, reactor.announceCalls, "refused AS_SET must never reach reactor")
					assert.Contains(t, err.Error(), rfc9774Section3)

					opErr, ok := errors.AsType[*opererr.Error](err)
					require.True(t, ok, "refusal must be an opererr.Error")
					assert.NotEmpty(t, opErr.Fix())
				})
			}
		}
	})
}
