// Design: docs/guide/command-reference.md -- operator display of peer FQDN
// (draft-walton-bgp-hostname-capability, code 73).
//
// VALIDATES: show bgp, show bgp peer | limit ip, and show bgp peer | capabilities
//            display a peer's advertised hostname and domain name when present and
//            omit those keys when absent.
// PREVENTS:  received code 73 FQDN values being dropped before operator display,
//            or emitting empty hostname/domain/fqdn keys for peers that did not
//            advertise code 73.

// RFC naming: untagged -- these cases show the display alone. The tagged tests of
// requirement 4-1 are in internal/component/bgp/reactor, internal/core/bgp/capability
// and test/plugin/bgp-peer-fqdn-display.ci.

package peer

import (
	"encoding/json"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/commandtest"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

func fqdnReactor(hostname, domain string) *mockReactor {
	return &mockReactor{
		peers: []plugin.PeerInfo{{
			Address:             netip.MustParseAddr("192.0.2.1"),
			Name:                "peer1",
			PeerAS:              rpc.RemoteASOf(65001),
			LocalAS:             65000,
			State:               plugin.PeerStateEstablished,
			NegotiationComplete: true,
			NegotiatedFamilies:  []family.Family{family.IPv4Unicast},
			PeerHostname:        hostname,
			PeerDomainName:      domain,
		}},
		stats: plugin.ReactorStats{PeerCount: 1, RouterID: 0x0a000001, LocalAS: 65000},
	}
}

// TestPeerShowCommandsDisplayFQDN reads the standard BGP show commands (show bgp,
// show bgp peer, and the `| capabilities` view of the peer row). They display the
// peer's advertised hostname and domain name for troubleshooting, and omit empty or
// absent fields.
func TestPeerShowCommandsDisplayFQDN(t *testing.T) {
	tests := []struct {
		name           string
		hostname       string
		domain         string
		wantHostname   bool
		wantDomain     bool
		wantFQDNObject bool
	}{
		{
			name:           "both_hostname_and_domain",
			hostname:       "spine-01",
			domain:         "dc1.example",
			wantHostname:   true,
			wantDomain:     true,
			wantFQDNObject: true,
		},
		{
			name:           "hostname_only",
			hostname:       "spine-01",
			domain:         "",
			wantHostname:   true,
			wantDomain:     false,
			wantFQDNObject: true,
		},
		{
			name:           "domain_only",
			hostname:       "",
			domain:         "dc1.example",
			wantHostname:   false,
			wantDomain:     true,
			wantFQDNObject: true,
		},
		{
			name:           "absent",
			hostname:       "",
			domain:         "",
			wantHostname:   false,
			wantDomain:     false,
			wantFQDNObject: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			reactor := fqdnReactor(tt.hostname, tt.domain)
			ctx := newTestContext(reactor)
			ctx.Peer = "192.0.2.1"

			// 1. show bgp (bare unified overview)
			sumResp, err := handleBgpOverview(ctx, commandtest.Args())
			require.NoError(t, err)
			require.Equal(t, plugin.StatusDone, sumResp.Status)
			sumRow := overviewPeerRow(t, sumResp)
			assertRowFQDN(t, "show bgp", sumRow, tt.hostname, tt.domain, tt.wantHostname, tt.wantDomain)
			sumCaps, ok := sumRow["capabilities"].(map[string]any)
			require.True(t, ok)
			assertCapFQDN(t, "show bgp capabilities", sumCaps, tt.hostname, tt.domain, tt.wantHostname, tt.wantDomain, tt.wantFQDNObject)

			// 2. show bgp peer | limit ip <address>
			listResp, err := handleBgpPeers(ctx, peerLimitArgs("192.0.2.1"))
			require.NoError(t, err)
			require.Equal(t, plugin.StatusDone, listResp.Status)
			listRow := firstPeerRow(t, listResp)
			assertRowFQDN(t, "show bgp peer | limit ip", listRow, tt.hostname, tt.domain, tt.wantHostname, tt.wantDomain)

			// 3. The peer row's capabilities: the detail the deleted `| extensive`
			// view added, which every row now carries.
			listCaps := peerBranch(t, listRow, fieldCapabilities)
			assertCapFQDN(t, "show bgp peer | limit ip capabilities", listCaps, tt.hostname, tt.domain, tt.wantHostname, tt.wantDomain, tt.wantFQDNObject)

			// 4. show bgp peer | limit ip <address> | capabilities: the registered
			// alias expansion applied to that answer.
			capsLine := cmdBgpPeer + " | limit ip 192.0.2.1 | capabilities | json compact"
			capsCommand, capsFormat, errMsg := command.ProcessPipesDefaultFormatChecked(capsLine, "")
			require.Empty(t, errMsg, "pipe chain %q must be accepted", capsLine)
			require.Equal(t, cmdBgpPeer, capsCommand)
			listRaw, err := json.Marshal(listResp.Data)
			require.NoError(t, err)
			capsRows := pipeAnswerRows(t, []byte(capsFormat(string(listRaw))))
			require.NotEmpty(t, capsRows)
			capsMap, ok := capsRows[0][fieldCapabilities].(map[string]any)
			require.True(t, ok, "show bgp peer | capabilities row holds no capabilities: %#v", capsRows[0])
			assertCapFQDN(t, "show bgp peer | capabilities", capsMap, tt.hostname, tt.domain, tt.wantHostname, tt.wantDomain, tt.wantFQDNObject)
		})
	}
}

func overviewPeerRow(t *testing.T, resp *plugin.Response) map[string]any {
	t.Helper()
	data, ok := resp.Data.(plugin.Map)
	require.True(t, ok, "expected plugin.Map response, got %T", resp.Data)
	rows, ok := data[fieldPeers].(plugin.Slice[plugin.Map])
	require.True(t, ok, "expected plugin.Slice[plugin.Map] under peers, got %T", data[fieldPeers])
	require.NotEmpty(t, rows, "peers array is empty")
	return rows[0]
}

func assertRowFQDN(t *testing.T, surface string, row map[string]any, host, domain string, wantHost, wantDomain bool) {
	t.Helper()
	gotHost, hasHost := row["hostname"]
	assert.Equal(t, wantHost, hasHost, "%s hostname presence", surface)
	if wantHost {
		assert.Equal(t, host, gotHost, "%s hostname value", surface)
	}
	gotDomain, hasDomain := row["domain"]
	assert.Equal(t, wantDomain, hasDomain, "%s domain presence", surface)
	if wantDomain {
		assert.Equal(t, domain, gotDomain, "%s domain value", surface)
	}
}

func assertCapFQDN(t *testing.T, surface string, capMap map[string]any, host, domain string, wantHost, wantDomain, wantObj bool) {
	t.Helper()
	rawFQDN, hasFQDN := capMap["fqdn"]
	assert.Equal(t, wantObj, hasFQDN, "%s fqdn presence", surface)
	if !wantObj {
		return
	}
	fqdn, ok := rawFQDN.(map[string]any)
	require.True(t, ok, "%s fqdn is not an object: %#v", surface, rawFQDN)
	assertRowFQDN(t, surface+".fqdn", fqdn, host, domain, wantHost, wantDomain)
}
