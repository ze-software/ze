// Design: docs/architecture/api/commands.md — show bgp | status health rollup builder
// Detail: summary.go — the bare show bgp handler that serves | status

package peer

import (
	"github.com/ze-software/ze/internal/component/plugin"
)

// buildBgpStatusResponse builds the speaker health rollup and per-peer health
// rows for `show bgp | status`, over every configured peer entries holds. The
// administratively down peers are counted apart from the failed ones, so a
// peer an operator shut down does not make the speaker unhealthy, and
// "healthy" says that no configured peer is down for any other reason.
//
// Each row carries its IP under "address", its configured name under "name"
// when it has one, and "up-down", the time since the session last went up or
// down: a down peer's session uptime is 0s, which says nothing about how long
// it has been down.
func buildBgpStatusResponse(stats plugin.ReactorStats, entries []*sessionFactEntry) *plugin.Response {
	counts := countPeers(entries)
	rows := make(plugin.Slice[plugin.Map], 0, len(entries))
	for _, entry := range entries {
		if !entry.live {
			rows = append(rows, plugin.Map(buildConfiguredOnlyPeerRow(entry.applied)))
			continue
		}
		rows = append(rows, plugin.Map(buildStatusPeerRow(entry.peer)))
	}
	data := speakerFigures(stats)
	data[fieldPeersConfigured] = counts.configured
	data[fieldPeersEstablished] = counts.established
	data[fieldPeersDown] = counts.down()
	data[fieldPeersAdminDown] = counts.adminDown
	data["healthy"] = counts.down() == 0
	data[fieldCount] = len(rows)
	data[fieldPeers] = rows
	return &plugin.Response{Status: plugin.StatusDone, Data: data}
}

// buildStatusPeerRow is one live peer's health row: who it is, its state, how
// long since that state began, whether an operator shut it down, and the last
// error and the description where it has them.
func buildStatusPeerRow(p *plugin.PeerInfo) map[string]any {
	row := map[string]any{
		fieldAddress:                   p.Address.String(),
		summaryFieldUpDown:             peerUpDown(p),
		summaryFieldAdministrativeDown: p.AdministrativeDown,
	}
	if p.Name != "" {
		row[fieldName] = p.Name
	}
	if lastError := lastErrorString(p); lastError != "" {
		row[summaryFieldLastError] = lastError
	}
	if p.Description != "" {
		row[fieldDescription] = p.Description
	}
	addPeerStateFields(row, p)
	setRemoteAS(row, p)
	return row
}
