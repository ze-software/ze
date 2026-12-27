// Design: docs/architecture/ike/ipsec-10-cli-diag.md -- show vpn ipsec handler tests

package cmd

import (
	"encoding/json"
	"errors"
	"net"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/commandtest"
	"github.com/ze-software/ze/internal/component/ike/crypto"
	"github.com/ze-software/ze/internal/component/ike/dataplane"
	"github.com/ze-software/ze/internal/component/ike/engine"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/opererr"
)

func TestShowIPsecSA_RegisteredWireMethods(t *testing.T) {
	byMethod := make(map[string]plugindispatch.RPCRegistration)
	for _, r := range plugindispatch.AllBuiltinRPCs() {
		byMethod[r.WireMethod] = r
	}
	r, seen := byMethod[wireShowVPNIPsec]
	require.True(t, seen, "%s not registered via pluginserver.RegisterRPCs", wireShowVPNIPsec)
	require.NotNil(t, r.Handler, "%s handler must not be nil", wireShowVPNIPsec)
	for _, retired := range []string{
		"ze-ike:show-vpn-ipsec-sa",
		"ze-ike:show-vpn-ipsec-status",
		"ze-ike:show-vpn-ipsec-peer",
	} {
		_, exists := byMethod[retired]
		require.False(t, exists, "retired %s must not be registered", retired)
	}
}

func TestShowIPsecSA_NoEngine(t *testing.T) {
	engine.SetActiveTableForTest(nil)
	resp, err := handleShowVPNIPsec(nil, commandtest.Args())
	require.NoError(t, err)
	require.NotNil(t, resp)
	assert.Equal(t, plugin.StatusError, resp.Status)
	assert.Nil(t, resp.Data)
	assert.Equal(t, ipsecEngineNotRunningResponse().Error, resp.Error)
	assert.Contains(t, resp.Error, msgIPsecEngineNotRunning)
	assert.Contains(t, resp.Error, whyIPsecEngineNotRunning)
	assert.True(t, strings.HasSuffix(resp.Error, "\nfix: "+fixShowVPNIPsecStatus))
}

func TestShowIPsecSA_WithSAs(t *testing.T) {
	table := engine.NewSATable()
	sa := &engine.SA{
		PeerName:      "test-peer",
		State:         engine.StateEstablished,
		IsInitiator:   true,
		CreatedAt:     time.Now().Add(-10 * time.Minute),
		EstablishedAt: time.Now().Add(-5 * time.Minute),
		Proposal: crypto.IKEProposal{
			Encryption: crypto.EncryptionTransform{ID: crypto.ENCR_AES_CBC},
			Integrity:  crypto.IntegrityTransform{ID: crypto.AUTH_HMAC_SHA2_256_128},
			DHGroup:    crypto.DHGroupTransform{ID: crypto.DH_ECP_256},
		},
	}
	sa.InitiatorSPI = [8]byte{1, 2, 3, 4, 5, 6, 7, 8}
	sa.ResponderSPI = [8]byte{8, 7, 6, 5, 4, 3, 2, 1}
	table.Insert(sa)
	engine.SetActiveTableForTest(table)
	engine.SetActivePeersForTest(map[string]*engine.PeerSession{})
	defer func() {
		engine.SetActiveTableForTest(nil)
		engine.SetActivePeersForTest(nil)
	}()

	resp, err := handleShowVPNIPsec(nil, commandtest.Args())
	require.NoError(t, err)
	require.NotNil(t, resp)
	assert.Equal(t, plugin.StatusDone, resp.Status)

	m, ok := resp.Data.(plugin.Map)
	require.True(t, ok)
	rows, _ := m[jsonKeySAs].([]map[string]any)
	require.Len(t, rows, 1)

	row := rows[0]
	assert.Equal(t, "test-peer", row["peer-name"])
	assert.Equal(t, "established", row["state"])
	assert.Equal(t, "0102030405060708", row["initiator-spi"])
	assert.Equal(t, "0807060504030201", row["responder-spi"])
	assert.Equal(t, true, row["is-initiator"])
	assert.Equal(t, "aes-cbc", row["encryption"])
	assert.Equal(t, "sha256", row["integrity"])
	assert.Equal(t, "ecp256", row["dh-group"])
	assert.Equal(t, false, row["nat-detected"])

	// No transport-mode selector set was read on this SA, so the two stored
	// pre-substitution addresses are absent. They answer null rather than "", because an
	// empty string reads as an address nobody holds.
	assert.Nil(t, row["original-tsi"])
	assert.Nil(t, row["original-tsr"])

	uptime, ok := row["uptime-seconds"].(float64)
	require.True(t, ok)
	assert.Greater(t, uptime, float64(0))
}

// TestShowIPsecSAReportsThePreSubstitutionSelectorAddresses drives the stored originals
// of RFC 7296 Section 2.23.1 through the show handler, which is the only entry point an
// operator has to them.
//
// VALIDATES: an SA carrying OriginalTSiAddr and OriginalTSrAddr reports both in the
// payload of `show vpn ipsec`, as text, beside the NAT verdict fields.
// PREVENTS: the two fields being written by the substitution and read by nothing, which
// leaves the operator with the programmed pair alone and no way to see what the peer put
// on the wire. Behind a NAT those are different addresses, which is the whole point of
// the section.
func TestShowIPsecSAReportsThePreSubstitutionSelectorAddresses(t *testing.T) {
	table := engine.NewSATable()
	sa := &engine.SA{
		PeerName:      "nat-peer",
		State:         engine.StateEstablished,
		IsInitiator:   true,
		CreatedAt:     time.Now().Add(-time.Minute),
		EstablishedAt: time.Now().Add(-time.Minute),
		NATDetected:   true,
		BehindNAT:     true,
		PeerBehindNAT: true,
		// The pair the peer answered with, in ITS address space. Neither address exists
		// on this node, which is why the substitution replaced them.
		OriginalTSiAddr: net.ParseIP("172.28.0.6"),
		OriginalTSrAddr: net.ParseIP("172.28.0.3"),
	}
	table.Insert(sa)
	engine.SetActiveTableForTest(table)
	engine.SetActivePeersForTest(map[string]*engine.PeerSession{})
	defer func() {
		engine.SetActiveTableForTest(nil)
		engine.SetActivePeersForTest(nil)
	}()

	resp, err := handleShowVPNIPsec(nil, commandtest.Args())
	require.NoError(t, err)
	require.NotNil(t, resp)
	m, ok := resp.Data.(plugin.Map)
	require.True(t, ok)
	rows, _ := m[jsonKeySAs].([]map[string]any)
	require.Len(t, rows, 1)

	row := rows[0]
	assert.Equal(t, true, row["behind-nat"])
	assert.Equal(t, true, row["peer-behind-nat"])
	assert.Equal(t, "172.28.0.6", row["original-tsi"])
	assert.Equal(t, "172.28.0.3", row["original-tsr"])
}

func TestShowIPsecStatus_WithSAs(t *testing.T) {
	table := engine.NewSATable()
	sa := &engine.SA{PeerName: "peer-a", State: engine.StateEstablished}
	sa.InitiatorSPI = [8]byte{1, 2, 3, 4, 5, 6, 7, 8}
	table.Insert(sa)
	engine.SetActiveTableForTest(table)
	engine.SetActivePeersForTest(map[string]*engine.PeerSession{})
	defer func() {
		engine.SetActiveTableForTest(nil)
		engine.SetActivePeersForTest(nil)
	}()

	statusArgs := commandtest.Args().WithPipeOperations([]command.PipeOperation{{Name: pipeOpStatus}})
	resp, err := handleShowVPNIPsec(nil, statusArgs)
	require.NoError(t, err)
	data, ok := resp.Data.(plugin.Map)
	require.True(t, ok)
	assert.Equal(t, true, data["engine-running"])
	assert.Equal(t, 1, data["active-ike-sas"])
	assert.Equal(t, 1, data["established-sas"])
}

func TestShowIPsecStatus_NoEngine(t *testing.T) {
	engine.SetActiveTableForTest(nil)
	engine.SetActivePeersForTest(nil)
	statusArgs := commandtest.Args().WithPipeOperations([]command.PipeOperation{{Name: pipeOpStatus}})
	resp, err := handleShowVPNIPsec(nil, statusArgs)
	require.NoError(t, err)
	require.NotNil(t, resp)
	assert.Equal(t, plugin.StatusDone, resp.Status)
	data, ok := resp.Data.(plugin.Map)
	require.True(t, ok)
	assert.Equal(t, false, data["engine-running"])
}

func TestShowIPsecPeer_Found(t *testing.T) {
	table := engine.NewSATable()
	sa := &engine.SA{PeerName: "mgmt-peer", State: engine.StateEstablished}
	sa.InitiatorSPI = [8]byte{0xaa, 0xbb, 0xcc, 0xdd, 0, 0, 0, 1}
	table.Insert(sa)
	engine.SetActiveTableForTest(table)
	engine.SetActivePeersForTest(map[string]*engine.PeerSession{})
	defer func() {
		engine.SetActiveTableForTest(nil)
		engine.SetActivePeersForTest(nil)
	}()

	args := commandtest.Args().WithPipeOperations([]command.PipeOperation{
		{Name: pipeOpLimit, Args: []string{limitKeyPeer, "mgmt-peer"}},
	})
	resp, err := handleShowVPNIPsec(nil, args)
	require.NoError(t, err)
	assert.Equal(t, plugin.StatusDone, resp.Status)
	data, ok := resp.Data.(plugin.Map)
	require.True(t, ok)
	assert.Equal(t, "mgmt-peer", data["peer-name"])
	sas, ok := data["ike-sas"].([]map[string]any)
	require.True(t, ok)
	require.Len(t, sas, 1)
}

func TestShowIPsecPeer_MissingArg(t *testing.T) {
	_, err := command.ReadDispatchLine("show vpn ipsec | limit peer")
	refusal, ok := errors.AsType[*opererr.Error](err)
	require.True(t, ok, "refusal is not an operator error: %v", err)
	assert.Equal(t, "missing name in | limit peer", refusal.Problem())
	assert.Equal(t, "show vpn ipsec | limit peer name1", refusal.Fix())

	// `show vpn ipsec peer <name>` is two words where the default selector
	// takes one, so the dispatcher refuses them before the handler runs with
	// the ordinary refusal and the `| limit peer` form (AC-9, AC-10; no former
	// spelling keeps a refusal of its own, the 2026-12-13 row of
	// docs/architecture/api/commands.md); moved from a handler call carrying
	// the words as tokens.
	_, err = command.CanonicalLine("show vpn ipsec peer mgmt-peer")
	require.Error(t, err)
	refusal, ok = errors.AsType[*opererr.Error](err)
	require.True(t, ok, "refusal is not an operator error: %v", err)
	assert.Contains(t, refusal.Why(), "show vpn ipsec declares no argument or view that takes them")
	assert.Equal(t, "show vpn ipsec | limit peer name1", refusal.Fix())
}

// VALIDATES: AC-9 and AC-11 on `show vpn ipsec`: one word is the value of
// `| limit peer`, `sa` and `peer` included, `status` and `summary` run their
// views, two words are refused with the `| limit peer` form, and the name
// kind refuses an empty peer and one over 255 bytes, which
// showVPNIPsecPeerDetail refused before the change.
// PREVENTS: a word keeping a meaning of its own beside the selector, a view
// word read as a peer, or a peer name the handler refused before reaching it
// now.
func TestShowVPNIPsecDispatcherJudgesWords(t *testing.T) {
	for _, tc := range []struct{ input, want string }{
		{"show vpn ipsec site-b", "show vpn ipsec | limit peer site-b"},
		{"show vpn ipsec status", "show vpn ipsec | status"},
		{"show vpn ipsec summary", "show vpn ipsec | summary"},
		// A word that names no view is the default selector's value, the
		// words of the former subcommands included: no former spelling
		// keeps a meaning of its own.
		{"show vpn ipsec sa", "show vpn ipsec | limit peer sa"},
		{"show vpn ipsec peer", "show vpn ipsec | limit peer peer"},
	} {
		got, err := command.CanonicalLine(tc.input)
		require.NoError(t, err, "CanonicalLine(%q)", tc.input)
		assert.Equal(t, tc.want, got, "CanonicalLine(%q)", tc.input)
	}
	for line, fix := range map[string]string{
		// Two words where the default selector takes one.
		"show vpn ipsec peer east":                                "show vpn ipsec | limit peer name1",
		"show vpn ipsec | limit peer " + strings.Repeat("p", 256): "show vpn ipsec | limit peer name1",
		// An empty peer is refused by the name kind, as the value of its key.
		`show vpn ipsec | limit peer ""`: "show vpn ipsec | limit peer name1",
	} {
		_, err := command.CanonicalLine(line)
		require.Error(t, err, "%q", line)
		refusal, ok := errors.AsType[*opererr.Error](err)
		require.True(t, ok, "refusal of %q is not an operator error: %v", line, err)
		assert.Equal(t, fix, refusal.Fix(), "fix of %q", line)
	}
}

func TestShowIPsecPeer_NoEngine(t *testing.T) {
	engine.SetActiveTableForTest(nil)
	args := commandtest.Args().WithPipeOperations([]command.PipeOperation{
		{Name: pipeOpLimit, Args: []string{limitKeyPeer, "test-peer"}},
	})
	resp, err := handleShowVPNIPsec(nil, args)
	require.NoError(t, err)
	require.NotNil(t, resp)
	assert.Equal(t, plugin.StatusError, resp.Status)
	assert.Nil(t, resp.Data)
	assert.Contains(t, resp.Error, "ipsec engine not running")
	assert.Contains(t, resp.Error, whyIPsecEngineNotRunning)
	assert.True(t, strings.HasSuffix(resp.Error, "\nfix: "+fixShowVPNIPsecStatus))
	assert.Equal(t, ipsecEngineNotRunningResponse().Error, resp.Error)
}

// VALIDATES: spec-ipsec-show-engine-down-reads-as-empty AC-5 -- `show vpn ipsec | status`
// and `show vpn ipsec | summary` report `engine-running: false` and zero counts
// when ActiveTable() is nil, even if a stale non-nil peer map were present.
// PREVENTS: status or summary reporting non-zero configured-peers alongside
// engine-running: false.
func TestShowIPsecStatusAndSummary_NoEngine(t *testing.T) {
	engine.SetActiveTableForTest(nil)
	engine.SetActivePeersForTest(map[string]*engine.PeerSession{"stale-peer": {}})
	t.Cleanup(func() {
		engine.SetActiveTableForTest(nil)
		engine.SetActivePeersForTest(nil)
	})

	statusArgs := commandtest.Args().WithPipeOperations([]command.PipeOperation{{Name: pipeOpStatus}})
	statusResp, err := handleShowVPNIPsec(nil, statusArgs)
	require.NoError(t, err)
	require.NotNil(t, statusResp)
	assert.Equal(t, plugin.StatusDone, statusResp.Status)
	statusData, ok := statusResp.Data.(plugin.Map)
	require.True(t, ok)
	assert.Equal(t, false, statusData["engine-running"])
	assert.Equal(t, 0, statusData["configured-peers"])
	assert.Equal(t, 0, statusData["active-ike-sas"])
	assert.Equal(t, 0, statusData["established-sas"])

	summaryArgs := commandtest.Args().WithPipeOperations([]command.PipeOperation{{Name: pipeOpSummary}})
	summaryResp, err := handleShowVPNIPsec(nil, summaryArgs)
	require.NoError(t, err)
	require.NotNil(t, summaryResp)
	assert.Equal(t, plugin.StatusDone, summaryResp.Status)
	summaryData, ok := summaryResp.Data.(plugin.Map)
	require.True(t, ok)
	assert.Equal(t, false, summaryData["engine-running"])
	assert.Equal(t, 0, summaryData["configured-peers"])
	assert.Equal(t, 0, summaryData["active-ike-sas"])
	assert.Equal(t, 0, summaryData["established-sas"])
	assert.Equal(t, 0, summaryData["child-sas"])
}

// VALIDATES: spec-ipsec-show-engine-down-reads-as-empty AC-7 -- `show vpn ipsec`,
// `clear vpn ipsec sa all`, and `clear vpn ipsec sa peer` declare the shared
// no-engine CommandFailure matching the runtime refusal verbatim, and child or
// sibling commands do not inherit it.
// PREVENTS: command failure documentation drifting from the runtime refusal or
// leaking onto dataplane/monitor commands.
func TestIPsecNoEngineFailuresDeclared(t *testing.T) {
	for _, path := range []string{cmdShowVPNIPsec, cmdClearVPNIPsecSAAll, cmdClearVPNIPsecSAPeer} {
		failures := command.FailuresForCommand(path)
		require.Contains(t, failures, ipsecEngineNotRunningFailure, "command %q missing no-engine failure declaration", path)
	}
	for _, unrelated := range []string{"show vpn ipsec dataplane sa", "monitor vpn ipsec"} {
		failures := command.FailuresForCommand(unrelated)
		assert.NotContains(t, failures, ipsecEngineNotRunningFailure, "command %q must not inherit no-engine failure declaration", unrelated)
	}
}

// The empty and the over-long peer name (TestShowIPsecPeer_InvalidName before
// the change) are refused by the name kind before the handler runs:
// TestShowVPNIPsecDispatcherJudgesWords.

// VALIDATES: the name-kind owner rule, a peer with no active IKE SA is refused
// naming the peers that hold one, each once.
// PREVENTS: an unknown peer answering no rows, or a refusal naming no peer.
func TestShowIPsecPeer_NotFound(t *testing.T) {
	table := engine.NewSATable()
	for i, name := range []string{"west", "east", "east"} {
		sa := &engine.SA{PeerName: name, State: engine.StateEstablished}
		sa.InitiatorSPI[0] = byte(i + 1)
		require.True(t, table.Insert(sa))
	}
	engine.SetActiveTableForTest(table)
	defer engine.SetActiveTableForTest(nil)

	args := commandtest.Args().WithPipeOperations([]command.PipeOperation{
		{Name: pipeOpLimit, Args: []string{limitKeyPeer, "nonexistent"}},
	})
	resp, err := handleShowVPNIPsec(nil, args)
	require.NoError(t, err)
	assert.Equal(t, plugin.StatusError, resp.Status)
	msg := resp.Error
	assert.Contains(t, msg, "peer not found")
	assert.Contains(t, msg, "the peers with one are east, west")
}

// VALIDATES: `show vpn ipsec` registers `| limit peer <name>`, `| status`, and
// `| summary`, lists all active SAs bare, narrows server-side to one peer on
// `| limit peer`, and refuses an unknown key.
// PREVENTS: Class K display-selector regressions on IPsec display.
func TestClassKDisplayCommandsLimitByKey(t *testing.T) {
	filters := command.PipeFiltersForCommand(cmdShowVPNIPsec)
	require.Len(t, filters, 3)
	var limitFilter *command.PipeFilter
	for i := range filters {
		if filters[i].Name == pipeOpLimit {
			limitFilter = &filters[i]
			break
		}
	}
	require.NotNil(t, limitFilter)
	assert.Equal(t, pipeOpLimit, limitFilter.Name)
	assert.Equal(t, command.ArgText, limitFilter.Argument)
	assert.Equal(t, []string{limitKeyPeer}, limitFilter.Keys)

	line, err := command.ReadDispatchLine("show vpn ipsec | limit peer east")
	require.NoError(t, err)
	require.Len(t, line.DeclaredOperations(), 1)
	assert.True(t, slices.Equal(line.DeclaredOperations()[0].Args, []string{limitKeyPeer, "east"}))

	badLine, err := command.ReadDispatchLine("show vpn ipsec | limit bogus east")
	require.NoError(t, err)
	require.Error(t, badLine.ResidualRefusal())

	table := engine.NewSATable()
	for i, name := range []string{"west", "east"} {
		sa := &engine.SA{PeerName: name, State: engine.StateEstablished}
		sa.InitiatorSPI[0] = byte(i + 1)
		require.True(t, table.Insert(sa))
	}
	engine.SetActiveTableForTest(table)
	engine.SetActivePeersForTest(map[string]*engine.PeerSession{})
	defer func() {
		engine.SetActiveTableForTest(nil)
		engine.SetActivePeersForTest(nil)
	}()

	bareResp, err := handleShowVPNIPsec(nil, commandtest.Args())
	require.NoError(t, err)
	require.Equal(t, plugin.StatusDone, bareResp.Status)
	bareMap, ok := bareResp.Data.(plugin.Map)
	require.True(t, ok)
	sas, ok := bareMap[jsonKeySAs].([]map[string]any)
	require.True(t, ok)
	require.Len(t, sas, 2)
	assert.Equal(t, "east", sas[0]["peer-name"])
	assert.Equal(t, "west", sas[1]["peer-name"])
}

// TestShowIPsecESN drives negotiated Child SA ESN state through `show vpn ipsec`
// (bare list, `| json`, `| recursive | text`, and `| limit peer`).
//
// VALIDATES: spec-ipsec-12-esn User Story 3 — `child-sa.esn` reports both true
// and false cleanly across structured JSON, text pipe rendering, and per-peer
// detail, while a childless IKE SA still omits `child-sa`.
// PREVENTS: negotiated ESN remaining invisible on `show vpn ipsec` or breaking
// payload-contract / pipe rendering.
func TestShowIPsecESN(t *testing.T) {
	const (
		peerESNOn   = "peer-esn-on"
		peerESNOff  = "peer-esn-off"
		peerNoChild = "peer-no-child"
		keyChildSA  = "child-sa"
	)

	table := engine.NewSATable()
	for i, name := range []string{peerESNOn, peerESNOff, peerNoChild} {
		sa := &engine.SA{
			PeerName:      name,
			State:         engine.StateEstablished,
			IsInitiator:   true,
			CreatedAt:     time.Now().Add(-2 * time.Minute),
			EstablishedAt: time.Now().Add(-time.Minute),
			Proposal: crypto.IKEProposal{
				Encryption: crypto.EncryptionTransform{ID: crypto.ENCR_AES_CBC},
				Integrity:  crypto.IntegrityTransform{ID: crypto.AUTH_HMAC_SHA2_256_128},
				DHGroup:    crypto.DHGroupTransform{ID: crypto.DH_ECP_256},
			},
		}
		sa.InitiatorSPI[0] = byte(i + 1)
		require.True(t, table.Insert(sa))
	}
	engine.SetActiveTableForTest(table)
	t.Cleanup(func() { engine.SetActiveTableForTest(nil) })

	useDataplane(t, &fakeDataplane{})
	usePeerInfo(t, map[string]engine.PeerInfo{
		peerESNOn: {
			PeerName:      peerESNOn,
			HasChild:      true,
			ChildInSPI:    101,
			ChildOutSPI:   202,
			ChildMode:     dataplane.ModeTunnel,
			ChildESN:      true,
			ESPEncryption: "aes256gcm",
			ESPIntegrity:  "none",
		},
		peerESNOff: {
			PeerName:      peerESNOff,
			HasChild:      true,
			ChildInSPI:    303,
			ChildOutSPI:   404,
			ChildMode:     dataplane.ModeTunnel,
			ChildESN:      false,
			ESPEncryption: "aes256",
			ESPIntegrity:  "sha256",
		},
		peerNoChild: {
			PeerName: peerNoChild,
			HasChild: false,
		},
	})

	resp, err := handleShowVPNIPsec(nil, commandtest.Args())
	require.NoError(t, err)
	require.Equal(t, plugin.StatusDone, resp.Status)

	rows := rowsOf(t, resp, jsonKeySAs)
	require.Len(t, rows, 3)

	// Sorted alphabetically by peer-name: peer-esn-off, peer-esn-on, peer-no-child.
	offChild, ok := rows[0][keyChildSA].(map[string]any)
	require.True(t, ok, "peer-esn-off missing child-sa")
	assert.Equal(t, false, offChild[jsonKeyESN])

	onChild, ok := rows[1][keyChildSA].(map[string]any)
	require.True(t, ok, "peer-esn-on missing child-sa")
	assert.Equal(t, true, onChild[jsonKeyESN])

	_, hasChild := rows[2][keyChildSA]
	assert.False(t, hasChild, "childless IKE SA must omit child-sa")

	payload, err := json.Marshal(resp.Data)
	require.NoError(t, err)
	commandtest.AssertCommandPayloadContract(t, cmdShowVPNIPsec, payload)

	// Verify `| json` pipe output carries boolean esn values on child-sa.
	_, renderJSON, errMsg := command.ProcessPipesDefaultFormatChecked("show vpn ipsec | json", "")
	require.Empty(t, errMsg)
	var jsonRows []map[string]any
	require.NoError(t, json.Unmarshal([]byte(renderJSON(string(payload))), &jsonRows))
	require.Len(t, jsonRows, 3)
	jsonOffChild, ok := jsonRows[0][keyChildSA].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, false, jsonOffChild[jsonKeyESN])
	jsonOnChild, ok := jsonRows[1][keyChildSA].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, true, jsonOnChild[jsonKeyESN])
	_, hasJSONChild := jsonRows[2][keyChildSA]
	assert.False(t, hasJSONChild)

	// Verify `| recursive | text` expands child-sa and renders esn true/false cleanly.
	_, renderText, errMsg := command.ProcessPipesDefaultFormatChecked("show vpn ipsec | recursive | text", "")
	require.Empty(t, errMsg)
	textOut := renderText(string(payload))
	assert.Contains(t, textOut, peerESNOn)
	assert.Contains(t, textOut, peerESNOff)
	assert.Contains(t, textOut, jsonKeyESN)
	assert.Contains(t, textOut, "true")
	assert.Contains(t, textOut, "false")

	// Verify `| limit peer <name>` preserves child-sa.esn for both true and false.
	for peer, wantESN := range map[string]bool{peerESNOn: true, peerESNOff: false} {
		args := commandtest.Args().WithPipeOperations([]command.PipeOperation{
			{Name: pipeOpLimit, Args: []string{limitKeyPeer, peer}},
		})
		detailResp, detailErr := handleShowVPNIPsec(nil, args)
		require.NoError(t, detailErr)
		require.Equal(t, plugin.StatusDone, detailResp.Status)
		detailSAs := rowsOf(t, detailResp, jsonKeyIKESAs)
		require.Len(t, detailSAs, 1)
		detailChild, ok := detailSAs[0][keyChildSA].(map[string]any)
		require.True(t, ok)
		assert.Equal(t, wantESN, detailChild[jsonKeyESN], "peer %s child-sa.esn", peer)
	}
}
