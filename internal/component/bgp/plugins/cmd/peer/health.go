// Design: docs/architecture/api/commands.md — show bgp | status health rollup builder
// Detail: summary.go — the unified show bgp overview handler that serves | status

package peer

import (
	"time"

	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/bgp/asn"
	"github.com/ze-software/ze/internal/core/family"
)

// buildBgpStatusResponse builds the speaker health rollup and per-peer health
// rows for `show bgp | status` (absorbing the retired `show bgp health`
// command). Every peer row carries its IP under "address" and its configured
// peer name under "peer" when present.
func buildBgpStatusResponse(
	stats plugin.ReactorStats,
	peersConfigured int,
	peers []plugin.PeerInfo,
	selected family.Family,
) *plugin.Response {
	rows := make([]map[string]any, 0, len(peers))
	established := 0
	notEstablished := 0
	for i := range peers {
		p := &peers[i]
		if p.State == plugin.PeerStateEstablished {
			established++
		} else {
			notEstablished++
		}
		row := map[string]any{
			fieldAddress: p.Address.String(),
			fieldUptime:  p.Uptime.Truncate(time.Second).String(),
		}
		if p.Name != "" {
			row[fieldPeer] = p.Name
		}
		addPeerStateFields(row, p)
		setRemoteAS(row, p)
		rows = append(rows, row)
	}
	data := plugin.Map{
		fieldRouterID:            ipv4FromUint32(stats.RouterID),
		fieldLocalAS:             asn.Of(stats.LocalAS),
		fieldUptime:              stats.Uptime.Truncate(time.Second).String(),
		fieldPeersConfigured:     peersConfigured,
		fieldPeersEstablished:    established,
		fieldPeersNotEstablished: notEstablished,
		"healthy":                notEstablished == 0,
		fieldCount:               len(rows),
		fieldPeers:               rows,
	}
	if selected != (family.Family{}) {
		data[fieldFamily] = selected.String()
		data["peers-in-family"] = len(rows)
	}
	return &plugin.Response{
		Status: plugin.StatusDone,
		Data:   data,
	}
}
