// Design: docs/architecture/cli/output-and-pipes.md -- show bmp structured tree and pipe views
// Related: cmd_show_view.go -- handleCommand, parseBMPShowPipe, refuseBMPPositionalArgs

package bmp

import (
	"encoding/json"
	"net"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command/commandtest"
	"github.com/ze-software/ze/internal/core/family"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// bmpBranchPipe is the declared chain `| get <branch>`, which each branch
// alias (`| sessions`, `| peers`, `| collectors`, `| rib`) expands to.
func bmpBranchPipe(branch string) []sdk.PipeOperation {
	return []sdk.PipeOperation{{Name: pipeOpGet, Args: []string{branch}}}
}

// showBMPFixture is a plugin with one receiver session, two monitored peers
// (one up, one down) and two collectors (one connected).
func showBMPFixture(t *testing.T) *bmpPlugin {
	t.Helper()
	st := newBMPState()
	st.addRouter("192.0.2.1:11019")
	st.setRouterInfo("192.0.2.1:11019", "edge-1", "Ze router", []string{"init-info"})
	var up, down PeerHeader
	up.PeerAS, up.PeerBGPID = 65001, 0xc0000202
	up.Address[12], up.Address[13], up.Address[14], up.Address[15] = 192, 0, 2, 2
	down.PeerAS, down.PeerBGPID = 65002, 0xc0000203
	down.Address[12], down.Address[13], down.Address[14], down.Address[15] = 192, 0, 2, 3
	st.peerUp("192.0.2.1:11019", up, []family.Family{family.IPv4Unicast}, []string{"up"})
	st.peerUp("192.0.2.1:11019", down, []family.Family{family.IPv4Unicast}, nil)
	st.peerDown("192.0.2.1:11019", down, PeerDownTLVData)
	local, remote := net.Pipe()
	t.Cleanup(func() { _ = local.Close(); _ = remote.Close() })
	connected := &senderSession{name: "col-1", address: "198.51.100.10", port: 11019, conn: local}
	idle := &senderSession{name: "col-2", address: "198.51.100.11", port: 11019}
	return &bmpPlugin{state: st, stopCh: make(chan struct{}), senders: []*senderSession{connected, idle}}
}

func decodeShowBMP(t *testing.T, data any) map[string]any {
	t.Helper()
	raw, err := json.Marshal(data)
	require.NoError(t, err)
	var out map[string]any
	require.NoError(t, json.Unmarshal(raw, &out))
	return out
}

// VALIDATES: bare `show bmp` answers the totals beside the session, peer and
// collector rows in one named envelope, satisfying its declared metadata, and
// leaves the RIB branch lazy.
// PREVENTS: a bare JSON array, or the bare subject serializing the BMP RIB.
func TestShowBMPOverview(t *testing.T) {
	registerBMPDeclarationsForTest(t)
	bp := showBMPFixture(t)
	status, data, err := bp.handleCommand(cmdShowBMP, nil, nil)
	require.NoError(t, err)
	assert.Equal(t, statusDone, status)
	out := decodeShowBMP(t, data)
	assert.InDelta(t, 1, out["sessions-total"], 0)
	assert.InDelta(t, 2, out["peers-total"], 0)
	assert.InDelta(t, 1, out["peers-up"], 0)
	assert.InDelta(t, 2, out["collectors-total"], 0)
	assert.InDelta(t, 1, out["collectors-connected"], 0)
	assert.Len(t, out[branchSessions], 1)
	assert.Len(t, out[branchPeers], 2)
	assert.Len(t, out[branchCollectors], 2)
	assert.NotContains(t, out, branchRIB, "the RIB branch is materialized only when selected")

	raw, err := json.Marshal(data)
	require.NoError(t, err)
	commandtest.AssertCommandPayloadContract(t, cmdShowBMP, raw)
}

// VALIDATES: `| status` reports health from the collector connections, and
// `| summary` answers the totals with no rows.
func TestShowBMPStatusAndSummary(t *testing.T) {
	bp := showBMPFixture(t)
	_, data, err := bp.handleCommand(cmdShowBMP, nil, []sdk.PipeOperation{{Name: pipeOpStatus}})
	require.NoError(t, err)
	out := decodeShowBMP(t, data)
	assert.Equal(t, false, out["healthy"], "one of two collectors is down")
	assert.Len(t, out[branchCollectors], 2)
	assert.NotContains(t, out, branchPeers)

	_, data, err = bp.handleCommand(cmdShowBMP, nil, []sdk.PipeOperation{{Name: pipeOpSummary}})
	require.NoError(t, err)
	out = decodeShowBMP(t, data)
	assert.InDelta(t, 2, out["peers-total"], 0)
	for _, branch := range []string{branchSessions, branchPeers, branchCollectors, "healthy"} {
		assert.NotContains(t, out, branch, "summary carries totals only")
	}

	healthy := &bmpPlugin{state: newBMPState(), stopCh: make(chan struct{})}
	_, data, err = healthy.handleCommand(cmdShowBMP, nil, []sdk.PipeOperation{{Name: pipeOpStatus}})
	require.NoError(t, err)
	assert.Equal(t, true, decodeShowBMP(t, data)["healthy"], "no collector configured is healthy")
}

// VALIDATES: `| get <branch>` (and so each branch alias) answers that branch
// alone, in the envelope the retired subcommand answered.
func TestShowBMPBranches(t *testing.T) {
	bp := showBMPFixture(t)
	for branch, rows := range map[string]int{branchSessions: 1, branchPeers: 2, branchCollectors: 2} {
		t.Run(branch, func(t *testing.T) {
			_, data, err := bp.handleCommand(cmdShowBMP, nil, bmpBranchPipe(branch))
			require.NoError(t, err)
			out := decodeShowBMP(t, data)
			assert.Len(t, out, 1, "a branch answers only its own list")
			assert.Len(t, out[branch], rows)
		})
	}

	status, _, err := bp.handleCommand(cmdShowBMP, nil, bmpBranchPipe(branchRIB))
	assert.Equal(t, statusError, status)
	assert.ErrorIs(t, err, errPluginNotInitialized, "the rib branch asks the RIB plugin, which a bare test plugin cannot reach")
}

// VALIDATES: every branch alias expands to `get <branch>` on `show bmp`.
func TestShowBMPBranchAliasesExpandToGet(t *testing.T) {
	aliases := map[string]string{}
	for _, decl := range pipeDecls() {
		assert.Equal(t, cmdShowBMP, decl.Command)
		if decl.Expansion != "" {
			aliases[decl.Name] = decl.Expansion
		}
	}
	assert.Equal(t, map[string]string{
		branchSessions:   "get sessions",
		branchPeers:      "get peers",
		branchCollectors: "get collectors",
		branchRIB:        "get rib",
	}, aliases)
}

// VALIDATES: the plugin refuses two views at once, an unknown branch, a
// positional word, and a command it does not serve.
// PREVENTS: a silently ignored pipe or word answering the bare tree.
func TestShowBMPRefusals(t *testing.T) {
	bp := showBMPFixture(t)
	cases := []struct {
		name    string
		command string
		args    []string
		pipes   []sdk.PipeOperation
		want    string
	}{
		{"status and summary", cmdShowBMP, nil, []sdk.PipeOperation{{Name: pipeOpStatus}, {Name: pipeOpSummary}}, "one view at a time"},
		{"branch and status", cmdShowBMP, nil, append(bmpBranchPipe(branchPeers), sdk.PipeOperation{Name: pipeOpStatus}), "one view at a time"},
		{"unknown branch", cmdShowBMP, nil, bmpBranchPipe("routes"), "takes one branch name"},
		{"dotted branch", cmdShowBMP, nil, bmpBranchPipe("peers.0"), "takes one branch name"},
		{"retired peers", cmdShowBMP, []string{"peers"}, nil, `"show bmp peers" is retired`},
		{"retired rib", cmdShowBMP, []string{"rib"}, nil, "show bmp | rib"},
		{"unknown word", cmdShowBMP, []string{"x"}, nil, "takes no positional arguments"},
		{"unknown command", "bmp unknown", nil, nil, "serves show bmp only"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			status, _, err := bp.handleCommand(tc.command, tc.args, tc.pipes)
			assert.Equal(t, statusError, status)
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.want)
		})
	}
}
