package reactor

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	_ "github.com/ze-software/ze/internal/component/bgp/plugins/cmd/peer"
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/commandtest"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/bgp/capability"
)

// TestPeerPathsLimitOutputAbsence defends the operator distinction between an
// enforced maximum and no limit. Real negotiation is projected through the peer
// fact producer, the `show bgp peer` row and its `| capabilities` alias, and the
// standard text/JSON renderers. The positive, different-valued directions are exercised over live
// SSH by fixture plugin/paths-limit-live before its independent receiver exits.
func TestPeerPathsLimitOutputAbsence(t *testing.T) {
	for _, state := range []string{"absent", "zero", "disconnected"} {
		t.Run(state, func(t *testing.T) {
			caps := []capability.Capability{capIPv4(), capAddPathIPv4Both()}
			if state != "absent" {
				var limit uint16
				if state == "disconnected" {
					limit = 3
				}
				caps = append(caps, &capability.PathsLimit{Entries: []capability.PathsLimitEntry{{
					AFI: capability.AFIIPv4, SAFI: capability.SAFIUnicast, Limit: limit,
				}}})
			}
			p := NewPeer(negotiationSettings(caps...))
			p.negotiated.Store(NewNegotiatedCapabilities(capability.Negotiate(caps, caps, capability.PeerIdentity{LocalASN: 65001, PeerASN: 65002})))
			if state == "disconnected" {
				// The peer lifecycle clears this published snapshot on teardown.
				p.negotiated.Store(nil)
			}
			r := newTestReactor(t)
			r.peers[p.Settings().PeerKey()] = p
			srv, err := pluginserver.NewServer(&pluginserver.ServerConfig{}, &reactorAPIAdapter{r: r})
			require.NoError(t, err)
			ctx := &plugindispatch.CommandContext{Server: srv, Sender: plugin.OperatorSender()}

			// `show bgp peer` (ze-bgp:peers, handleBgpPeers) answers the selected
			// peer's row, whose capabilities branch carries negotiation-complete
			// and any paths-limit. The `| capabilities` alias is expanded by the
			// dispatcher into a `| select` over that row, so the handler answers
			// the same rows for both surfaces and the render applies the alias.
			var handler plugindispatch.Handler
			for _, reg := range plugindispatch.AllBuiltinRPCs() {
				if reg.WireMethod == "ze-bgp:peers" {
					handler = reg.Handler
					break
				}
			}
			require.NotNil(t, handler)
			args := commandtest.Args().WithPipeOperations([]command.PipeOperation{
				{Name: "limit", Args: []string{"ip", p.Settings().Address.String()}},
			})
			response, err := handler(ctx, args)
			require.NoError(t, err)
			require.Equal(t, plugin.StatusDone, response.Status)
			payload, err := json.Marshal(response.Data)
			require.NoError(t, err)

			for _, surface := range []struct {
				name  string
				pipes string
			}{
				{name: "capabilities", pipes: " | capabilities"},
				{name: "row", pipes: ""},
			} {
				t.Run(surface.name, func(t *testing.T) {
					for _, format := range []string{"json", "text"} {
						_, render, refusal := command.ProcessPipesDefaultFormatChecked(
							"show bgp peer | limit ip "+p.Settings().Address.String()+surface.pipes+" | "+format,
							"",
						)
						require.Empty(t, refusal)
						answer := render(string(payload))
						assert.NotContains(t, answer, "paths-limit", "%s must not look enforced in %s", state, format)
						if format == "json" {
							// `| limit` is a row-shaping step, so `| json` wraps the row
							// list as {"data": [...], "pipe": [...]} (injectPipeMeta,
							// internal/component/command/pipe.go).
							var envelope struct {
								Data []struct {
									Address      string         `json:"address"`
									Capabilities map[string]any `json:"capabilities"`
								} `json:"data"`
								Pipe []map[string]any `json:"pipe"`
							}
							require.NoError(t, json.Unmarshal([]byte(answer), &envelope))
							require.NotEmpty(t, envelope.Pipe, "the json answer must carry the pipe metadata of its row-shaping steps")
							rows := envelope.Data
							require.Len(t, rows, 1)
							assert.Equal(t, p.Settings().Address.String(), rows[0].Address)
							require.NotNil(t, rows[0].Capabilities, "the %s row holds no capabilities branch", surface.name)
							assert.Equal(t, state != "disconnected", rows[0].Capabilities["negotiation-complete"])
						}
					}
				})
			}
		})
	}
}
